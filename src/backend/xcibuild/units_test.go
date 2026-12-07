package xcibuild

import (
	"bytes"
	"crypto/aes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	xts "github.com/trembon/switch-library-manager/backend/switchfs/_crypto"
)

func TestXTSKnownVectorAndCrossCheck(t *testing.T) {
	// IEEE P1619 XTS-AES-128 vector 1: zero keys, sector 0, zero plaintext.
	x, err := newXTS(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, 0x200)
	if err := x.crypt(out, make([]byte, 0x200), 0, true); err != nil {
		t.Fatal(err)
	}
	want, _ := hex.DecodeString("917cf69ebd68b2ec9b9fe9a3eadda692cd43d2f59598ed858c02c2652fbf922e")
	if !bytes.Equal(out[:32], want) {
		t.Fatalf("vector 1 mismatch: %x", out[:32])
	}
	// Cross-check the Nintendo tweak against switchfs/_crypto on sector 3.
	key := randBytes(t, 32)
	x, _ = newXTS(key)
	plain := randBytes(t, 0x400)
	enc := make([]byte, 0x400)
	if err := x.crypt(enc, plain, 3, true); err != nil {
		t.Fatal(err)
	}
	c, _ := xts.NewCipher(aes.NewCipher, key)
	for s := 0; s < 2; s++ {
		var tw [16]byte
		tw[15] = byte(3 + s)
		dec := make([]byte, 0x200)
		c.Decrypt(dec, enc[s*0x200:(s+1)*0x200], &tw)
		if !bytes.Equal(dec, plain[s*0x200:(s+1)*0x200]) {
			t.Fatalf("sector %d does not match _crypto", s)
		}
	}
	back := make([]byte, 0x400)
	if err := x.crypt(back, enc, 3, false); err != nil || !bytes.Equal(back, plain) {
		t.Fatal("round trip failed")
	}
	if err := x.crypt(back, enc[:0x100], 0, true); err == nil {
		t.Fatal("expected partial-sector error")
	}
	if _, err := newXTS(make([]byte, 16)); err == nil {
		t.Fatal("expected key size error")
	}
}

func TestECB(t *testing.T) {
	key, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f")
	pt, _ := hex.DecodeString("00112233445566778899aabbccddeeff")
	ct, err := ecb(key, pt, true)
	if err != nil || hex.EncodeToString(ct) != "69c4e0d86a7b0430d8cdb78070b4c55a" {
		t.Fatalf("FIPS-197 vector: %x %v", ct, err)
	}
	for _, c := range []struct{ k, d []byte }{{key[:8], pt}, {key, pt[:5]}, {key, nil}} {
		if _, err := ecb(c.k, c.d, false); err == nil {
			t.Fatal("expected ECB input error")
		}
	}
}

// TestTitleKeyConversionInverse checks the key derivation algebra with fake
// keys: KAEK-decrypt(slot2) == titlekek-decrypt(ticket key) for every revision.
func TestTitleKeyConversionInverse(t *testing.T) {
	keys := fakeKeys(t)
	for _, gens := range [][2]byte{{0, 0}, {0, 1}, {2, 0}, {0, 3}, {2, 0x0B}, {0, 0x11}} {
		titleKey := randBytes(t, 16)
		var r [16]byte
		r[0] = 1
		n := makeNCA(t, keys, ncaSpec{keyGen: gens[1], rightsID: r, contentKey: titleKey})
		h, err := decryptNcaHeader(keys.Key("header_key"), n.data)
		if err != nil {
			t.Fatal(err)
		}
		h.plain[ncaKeyGenOldOff] = gens[0]
		rev := h.masterKeyRevision()
		g := gens[0]
		if gens[1] > g {
			g = gens[1]
		}
		if (g == 0 && rev != 0) || (g > 0 && rev != int(g)-1) {
			t.Fatalf("gens %v rev %d", gens, rev)
		}
		var tk ticket
		tk.RightsID = r
		enc, _ := ecb(keys.Key(keyName("titlekek", rev)), titleKey, true)
		copy(tk.TitleKey[:], enc)
		newHead, err := convertNcaHeader(h, map[[16]byte]ticket{r: tk}, keys, keys.Key("header_key"), ConvertOptions{})
		if err != nil {
			t.Fatal(err)
		}
		full := append(append([]byte(nil), newHead...), n.data[0x400:ncaHeaderSize]...)
		h2, err := decryptNcaHeader(keys.Key("header_key"), full)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := ecb(keys.Key(keyName("key_area_key_application", rev)), h2.plain[0x320:0x330], false)
		if !bytes.Equal(got, titleKey) || h2.hasRightsID() {
			t.Fatalf("gens %v: key area does not hold the title key", gens)
		}
	}
}

func keyName(prefix string, rev int) string {
	return prefix + "_" + hex.EncodeToString([]byte{byte(rev)})
}

func TestConvertUnchangedReturnsNil(t *testing.T) {
	keys := fakeKeys(t)
	n := makeNCA(t, keys, ncaSpec{})
	h, err := decryptNcaHeader(keys.Key("header_key"), n.data)
	if err != nil {
		t.Fatal(err)
	}
	out, err := convertNcaHeader(h, nil, keys, keys.Key("header_key"), ConvertOptions{})
	if err != nil || out != nil {
		t.Fatalf("standard NCA should be untouched: %v %v", out, err)
	}
	if _, err := decryptNcaHeader(keys.Key("header_key"), n.data[:0x100]); err == nil {
		t.Fatal("expected truncated error")
	}
	if _, err := decryptNcaHeader(make([]byte, 5), n.data); err == nil {
		t.Fatal("expected key error")
	}
	if _, err := h.encryptFirstSectors(make([]byte, 5)); err == nil {
		t.Fatal("expected key error")
	}
	// Old format magic.
	x, _ := newXTS(keys.Key("header_key"))
	h.plain[0x203] = '2'
	enc := make([]byte, ncaHeaderSize)
	_ = x.crypt(enc, h.plain, 0, true)
	if _, err := decryptNcaHeader(keys.Key("header_key"), enc); err == nil || !strings.Contains(err.Error(), "NCA2") {
		t.Fatalf("expected NCA2 error, got %v", err)
	}
}

func TestParseKeys(t *testing.T) {
	in := "# comment\n; other\n\nHeader_Key = 00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff\ntitlekek_00=000102030405060708090a0b0c0d0e0f\n"
	k, err := ParseKeys(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(k.Key("header_key")) != 32 || len(k.Key("TITLEKEK_00")) != 16 || k.Key("nope") != nil {
		t.Fatalf("parsed %v", k)
	}
	for _, bad := range []string{"novalue\n", " = 00\n", "a = xyz\n", "a = \n"} {
		_, err := ParseKeys(strings.NewReader(bad))
		if err == nil {
			t.Fatalf("expected error for %q", bad)
		}
		if strings.Contains(err.Error(), "xyz") {
			t.Fatal("error leaks the key value")
		}
	}
	p := filepath.Join(t.TempDir(), "prod.keys")
	if err := os.WriteFile(p, []byte(in), 0o600); err != nil {
		t.Fatal(err)
	}
	if k, err := LoadKeys(p); err != nil || len(k) != 2 {
		t.Fatalf("LoadKeys: %v %v", k, err)
	}
	if err := os.WriteFile(p, []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKeys(p); err == nil {
		t.Fatal("expected parse error")
	}
	if _, err := LoadKeys(p + ".missing"); err == nil {
		t.Fatal("expected open error")
	}
}

type hexSrc map[string]string

func (h hexSrc) GetKey(n string) string { return h[n] }

func TestHexKeys(t *testing.T) {
	h := HexKeys{Source: hexSrc{"header_key": "0011", "bad": "zz"}}
	if !bytes.Equal(h.Key("HEADER_KEY"), []byte{0, 0x11}) || h.Key("bad") != nil || h.Key("none") != nil {
		t.Fatal("HexKeys mismatch")
	}
	if (HexKeys{}).Key("x") != nil {
		t.Fatal("nil source should return nil")
	}
}

func TestRomSizeAndCardHeader(t *testing.T) {
	cases := []struct {
		size uint64
		code byte
		err  bool
	}{
		{0x200, 0xFA, false}, {1 << 30, 0xFA, false}, {1<<30 + 1, 0xF8, false},
		{3 << 30, 0xF0, false}, {5 << 30, 0xE0, false}, {9 << 30, 0xE1, false},
		{17 << 30, 0xE2, false}, {33 << 30, 0, true},
	}
	for _, c := range cases {
		code, err := romSizeCode(c.size)
		if (err != nil) != c.err || code != c.code {
			t.Fatalf("size %#x: code %#x err %v", c.size, code, err)
		}
	}
	if _, err := cardHeader(nil, 0x100, 0x200); err == nil {
		t.Fatal("expected alignment error")
	}
	if _, err := cardHeader(nil, 0x200, 33<<30); err == nil {
		t.Fatal("expected size error")
	}
}

func TestBuildHfs0(t *testing.T) {
	empty, err := buildHfs0(nil)
	if err != nil || len(empty.Header) != 0x200 || empty.TotalSize != 0x200 {
		t.Fatalf("empty HFS0: %v %v", empty, err)
	}
	l, err := buildHfs0([]hfsFile{{Name: "a", Size: 0x201}, {Name: "b", Size: 1}})
	if err != nil || l.Offsets[1] != 0x400 || l.TotalSize != 0x200+0x400+0x200 {
		t.Fatalf("layout %+v %v", l, err)
	}
	for _, f := range []hfsFile{{Name: ""}, {Name: "a\x00"}, {Name: "a\\b"}, {Name: strings.Repeat("x", maxNameLen+1)}, {Name: "a", Size: 1, HashedSize: 2}} {
		if _, err := buildHfs0([]hfsFile{f}); err == nil {
			t.Fatalf("expected error for %+v", f)
		}
	}
	if _, err := buildHfs0([]hfsFile{{Name: "a", Size: ^uint64(0)}}); err == nil {
		t.Fatal("expected overflow error")
	}
	if _, err := buildHfs0([]hfsFile{{Name: "a", Size: 1 << 63}, {Name: "b", Size: 1 << 63}}); err == nil {
		t.Fatal("expected overflow error")
	}
}

func TestReadPfs0Bounds(t *testing.T) {
	good := buildNSP([]nspFile{{"a", []byte("hello")}})
	if e, err := readPfs0(bytes.NewReader(good), int64(len(good))); err != nil || e[0].Name != "a" || e[0].Size != 5 {
		t.Fatalf("%v %v", e, err)
	}
	bad := append([]byte(nil), good...)
	bad[0x10+16] = 0xF0 // name offset
	if _, err := readPfs0(bytes.NewReader(bad), int64(len(bad))); err == nil {
		t.Fatal("expected name offset error")
	}
	bad = append([]byte(nil), good...)
	bad[0x10+8] = 0xFF // size
	if _, err := readPfs0(bytes.NewReader(bad), int64(len(bad))); err == nil {
		t.Fatal("expected range error")
	}
	for _, h := range []string{"PFS0\xff\xff\xff\xff\x00\x00\x00\x00\x00\x00\x00\x00", "PFS0\x01\x00\x00\x00\xff\xff\xff\xff\x00\x00\x00\x00"} {
		if _, err := readPfs0(bytes.NewReader([]byte(h)), 0x10); err == nil {
			t.Fatal("expected limit error")
		}
	}
	// Size claims more than the reader holds.
	if _, err := readPfs0(bytes.NewReader(good[:0x10]), int64(len(good))); err == nil {
		t.Fatal("expected short read error")
	}
}

func TestMissingGenerationKeyExplainsOldKeysFile(t *testing.T) {
	_, err := key(Keys{}, "key_area_key_application_0c", 16)
	if err == nil || !strings.Contains(err.Error(), "missing key key_area_key_application_0c") ||
		!strings.Contains(err.Error(), "prod.keys is too old") {
		t.Fatalf("unhelpful error: %v", err)
	}
	if _, err := key(Keys{}, "header_key", 32); err == nil || strings.Contains(err.Error(), "too old") {
		t.Fatalf("header_key is not generation-specific: %v", err)
	}
}
