package xcibuild

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/pipeline"
	xts "github.com/trembon/switch-library-manager/backend/switchfs/_crypto"
	"github.com/trembon/switch-library-manager/backend/xcitool"
)

var _ pipeline.Builder = (*Builder)(nil)

// decryptHeaderIndependent decrypts an NCA header with the repository's
// existing XTS implementation (switchfs/_crypto), not this package's.
func decryptHeaderIndependent(t *testing.T, headerKey, enc []byte) []byte {
	t.Helper()
	c, err := xts.NewCipher(aes.NewCipher, headerKey)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, ncaHeaderSize)
	for s := 0; s < ncaHeaderSize/0x200; s++ {
		var tweak [16]byte
		tweak[15] = byte(s)
		c.Decrypt(out[s*0x200:(s+1)*0x200], enc[s*0x200:(s+1)*0x200], &tweak)
	}
	return out
}

// standardSection decrypts section 0 through the standard key-area path:
// key_area_key_application_<rev> -> slot 2 -> AES-CTR.
func standardSection(t *testing.T, keys Keys, nca []byte) []byte {
	t.Helper()
	h := decryptHeaderIndependent(t, keys.Key("header_key"), nca)
	if !bytes.Equal(h[0x230:0x240], make([]byte, 16)) {
		t.Fatal("rights ID is not cleared")
	}
	if h[0x207] != 0 {
		t.Fatalf("key area index = %d, want 0", h[0x207])
	}
	g := h[0x206]
	if h[0x220] > g {
		g = h[0x220]
	}
	rev := 0
	if g > 0 {
		rev = int(g) - 1
	}
	ck, err := ecb(keys.Key(fmt.Sprintf("key_area_key_application_%02x", rev)), h[0x320:0x330], false)
	if err != nil {
		t.Fatal(err)
	}
	start := int(binary.LittleEndian.Uint32(h[0x240:])) * 0x200
	end := int(binary.LittleEndian.Uint32(h[0x244:])) * 0x200
	out := make([]byte, end-start)
	blk, _ := aes.NewCipher(ck)
	cipher.NewCTR(blk, ctrIV(h[0x400:0x600], start)).XORKeyStream(out, nca[start:end])
	return out
}

type rawEntry struct {
	name       string
	off, size  uint64
	hashedSize uint32
	hash       [32]byte
}

func parseRawHfs0(t *testing.T, b []byte, at uint64) (hdrLen uint64, entries []rawEntry) {
	t.Helper()
	h, err := xcitool.ReadHfs0(bytes.NewReader(b), int64(at))
	if err != nil {
		t.Fatalf("ReadHfs0 at %#x: %v", at, err)
	}
	for i, e := range h.Entries {
		raw := b[at+0x10+uint64(i)*0x40:]
		var r rawEntry
		r.name, r.off, r.size = e.Name, e.Offset, e.Size
		r.hashedSize = binary.LittleEndian.Uint32(raw[20:24])
		copy(r.hash[:], raw[0x20:0x40])
		entries = append(entries, r)
	}
	if h.HeaderSize%0x200 != 0 {
		t.Fatalf("HFS0 header size %#x is not 0x200-aligned", h.HeaderSize)
	}
	return h.HeaderSize, entries
}

func TestBuildRoundTrip(t *testing.T) {
	for _, gc := range []bool{false, true} {
		t.Run(fmt.Sprintf("gamecard=%v", gc), func(t *testing.T) {
			g := newGameFixture(t)
			out := filepath.Join(g.dir, "out.xci")
			b := &Builder{Keys: g.keys, Options: ConvertOptions{GameCardDistribution: gc}}
			if err := b.Build(g.sources, out); err != nil {
				t.Fatal(err)
			}
			x, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}

			info, err := xcitool.Inspect(bytes.NewReader(x), int64(len(x)))
			if err != nil {
				t.Fatal(err)
			}
			if !info.IsTrimmed() || info.TrimmedSize != int64(len(x)) || info.Base != 0 {
				t.Fatalf("not a trimmed XCI: %+v", info)
			}
			if len(x)%0x200 != 0 {
				t.Fatal("size not page aligned")
			}

			// Card header.
			le := binary.LittleEndian
			if string(x[0x100:0x104]) != "HEAD" || le.Uint64(x[0x130:]) != RootOffset {
				t.Fatal("bad card header")
			}
			if got := le.Uint32(x[0x118:]); uint64(got) != uint64(len(x))/0x200-1 {
				t.Fatalf("ValidDataEnd = %#x", got)
			}
			if x[0x10D] != 0xFA {
				t.Fatalf("rom size code %#x", x[0x10D])
			}
			rootLen, root := parseRawHfs0(t, x, RootOffset)
			if le.Uint64(x[0x138:]) != rootLen {
				t.Fatal("root header size field mismatch")
			}
			if sha := sha256.Sum256(x[RootOffset : RootOffset+rootLen]); !bytes.Equal(sha[:], x[0x140:0x160]) {
				t.Fatal("root header hash mismatch")
			}
			for i := 0x7000; i < RootOffset; i++ {
				if x[i] != 0xFF {
					t.Fatalf("cert area not 0xFF at %#x", i)
				}
			}
			names := []string{root[0].name, root[1].name, root[2].name}
			if strings.Join(names, ",") != "update,normal,secure" || len(root) != 3 {
				t.Fatalf("root partitions %v", names)
			}
			var secureAt uint64
			for _, p := range root {
				at := RootOffset + rootLen + p.off
				subLen, sub := parseRawHfs0(t, x, at)
				if uint64(p.hashedSize) != subLen {
					t.Fatalf("%s hashed size %#x, header %#x", p.name, p.hashedSize, subLen)
				}
				if sha256.Sum256(x[at:at+subLen]) != p.hash {
					t.Fatalf("%s partition hash mismatch", p.name)
				}
				if p.name != "secure" && (len(sub) != 0 || p.size != 0x200) {
					t.Fatalf("%s partition should be empty", p.name)
				}
				if p.name == "secure" {
					secureAt = at
				}
			}
			if le.Uint32(x[0x104:]) != uint32(secureAt/0x200) || le.Uint32(x[0x18C:]) != uint32(secureAt/0x200) {
				t.Fatal("RomAreaStart / LimArea mismatch")
			}

			secLen, sec := parseRawHfs0(t, x, secureAt)
			var got []string
			for _, e := range sec {
				got = append(got, e.name)
				data := x[secureAt+secLen+e.off : secureAt+secLen+e.off+e.size]
				if (secureAt+secLen+e.off)%0x200 != 0 {
					t.Fatalf("%s not aligned", e.name)
				}
				if e.hashedSize != 0x200 || sha256.Sum256(data[:0x200]) != e.hash {
					t.Fatalf("%s hash mismatch", e.name)
				}
				src := g.ncas[e.name]
				if uint64(len(src.data)) != e.size {
					t.Fatalf("%s size %d want %d", e.name, e.size, len(src.data))
				}
				converted := src.spec.rightsID != ([16]byte{}) || gc
				if !converted {
					if !bytes.Equal(data, src.data) {
						t.Fatalf("%s should be byte-identical", e.name)
					}
					continue
				}
				if bytes.Equal(data[:0x400], src.data[:0x400]) {
					t.Fatalf("%s header was not converted", e.name)
				}
				if !bytes.Equal(data[0x400:], src.data[0x400:]) {
					t.Fatalf("%s changed outside the first 0x400 bytes", e.name)
				}
				if !bytes.Equal(standardSection(t, g.keys, data), src.plainSect) {
					t.Fatalf("%s section does not decrypt through the key area", e.name)
				}
				h := decryptHeaderIndependent(t, g.keys.Key("header_key"), data)
				o := decryptHeaderIndependent(t, g.keys.Key("header_key"), src.data)
				want := byte(0)
				if gc {
					want = 1
				}
				if h[0x204] != want {
					t.Fatalf("%s distribution %d", e.name, h[0x204])
				}
				// Only rights ID, key area slot 2, key-area index and distribution may change.
				for i := 0x200; i < ncaHeaderSize; i++ {
					if h[i] != o[i] && i != 0x204 && i != 0x207 && !(i >= 0x230 && i < 0x240) && !(i >= 0x320 && i < 0x330) {
						t.Fatalf("%s: unexpected header change at %#x", e.name, i)
					}
				}
			}
			var want []string
			for n := range g.ncas {
				want = append(want, n)
			}
			sort.Strings(want)
			sort.Strings(got)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("secure files %v want %v", got, want)
			}

			// Not overwritten.
			before, _ := os.ReadFile(out)
			if err := b.Build(g.sources, out); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
				t.Fatalf("expected overwrite refusal, got %v", err)
			}
			after, _ := os.ReadFile(out)
			if !bytes.Equal(before, after) {
				t.Fatal("existing output was modified")
			}
		})
	}
}

func TestPrepareSkipsAndOrder(t *testing.T) {
	g := newGameFixture(t)
	im, err := Prepare(g.sources, g.keys, ConvertOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	conv := 0
	for _, f := range im.Files {
		names = append(names, f.Name)
		if f.Converted {
			conv++
		}
	}
	if names[0] != "aaaa0000000000000000000000000001.nca" || names[len(names)-1] != "cccc0000000000000000000000000002.cnmt.nca" {
		t.Fatalf("order %v", names)
	}
	if conv != 3 {
		t.Fatalf("converted %d, want 3", conv)
	}
	if len(im.Skipped) != 5 { // xml, cert, 3 tickets
		t.Fatalf("skipped %v", im.Skipped)
	}
}

func TestDuplicateNCA(t *testing.T) {
	keys := fakeKeys(t)
	dir := t.TempDir()
	meta := makeNCA(t, keys, ncaSpec{contentType: 1})
	a := writeFile(t, dir, "a.nsp", buildNSP([]nspFile{{"m.cnmt.nca", meta.data}}))
	b := writeFile(t, dir, "b.nsp", buildNSP([]nspFile{{"M.cnmt.nca", meta.data}}))
	im, err := Prepare([]string{a, b}, keys, ConvertOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(im.Files) != 1 || len(im.Skipped) != 1 {
		t.Fatalf("files %d skipped %v", len(im.Files), im.Skipped)
	}
	other := makeNCA(t, keys, ncaSpec{contentType: 1})
	c := writeFile(t, dir, "c.nsp", buildNSP([]nspFile{{"m.cnmt.nca", other.data}}))
	if _, err := Prepare([]string{a, c}, keys, ConvertOptions{}); err == nil {
		t.Fatal("expected conflict error")
	}
}

func TestPrepareErrors(t *testing.T) {
	keys := fakeKeys(t)
	dir := t.TempDir()
	meta := makeNCA(t, keys, ncaSpec{contentType: 1})
	r := rid(0x40)
	tk := randBytes(t, 16)
	rights := makeNCA(t, keys, ncaSpec{keyGen: 3, rightsID: r, contentKey: tk})
	goodTik := makeTicket(r, encTitleKey(t, keys, 3, tk), 0)

	sizeMismatch := append([]byte(nil), meta.data...)
	sizeMismatch = append(sizeMismatch, make([]byte, 0x200)...)

	shortTik := goodTik[:0x200]
	badSig := append([]byte(nil), goodTik...)
	badSig[0] = 0x99
	emptyRid := makeTicket([16]byte{}, tk, 0)
	other := makeTicket(r, randBytes(t, 16), 0)

	without := func(name string) Keys {
		k := Keys{}
		for n, v := range keys {
			if n != name {
				k[n] = v
			}
		}
		return k
	}

	cases := []struct {
		name  string
		files [][]nspFile
		raw   []byte // used instead of files when set
		keys  KeyProvider
		want  string
	}{
		{"not an nsp", nil, []byte("this is not a PFS0 file at all"), keys, "PFS0 magic"},
		{"tiny file", nil, []byte("PF"), keys, "too small"},
		{"truncated header", nil, []byte("PFS0\x05\x00\x00\x00\x00\x01\x00\x00\x00\x00\x00\x00"), keys, "truncated"},
		{"missing header key", [][]nspFile{{{"m.cnmt.nca", meta.data}}}, nil, without("header_key"), "missing key header_key"},
		{"nil keys", [][]nspFile{{{"m.cnmt.nca", meta.data}}}, nil, nil, "no key provider"},
		{"short header key", [][]nspFile{{{"m.cnmt.nca", meta.data}}}, nil, Keys{"header_key": make([]byte, 16)}, "want 32"},
		{"wrong header key", [][]nspFile{{{"m.cnmt.nca", meta.data}}}, nil, fakeKeys(t), "invalid NCA magic"},
		{"no ncas", [][]nspFile{{{"x.cnmt.xml", []byte("x")}}}, nil, keys, "no NCA"},
		{"no cnmt", [][]nspFile{{{"a.nca", meta.data}}}, nil, keys, "no .cnmt.nca"},
		{"ncz", [][]nspFile{{{"a.ncz", meta.data}}}, nil, keys, "NCZ"},
		{"nca too small", [][]nspFile{{{"a.cnmt.nca", meta.data[:0x100]}}}, nil, keys, "too small"},
		{"size mismatch", [][]nspFile{{{"a.cnmt.nca", sizeMismatch}}}, nil, keys, "does not match"},
		{"missing ticket", [][]nspFile{{{"m.cnmt.nca", meta.data}, {"p.nca", rights.data}}}, nil, keys, "no ticket"},
		{"personalized", [][]nspFile{{{"m.cnmt.nca", meta.data}, {"p.nca", rights.data}, {"x.tik", makeTicket(r, tk, 1)}}}, nil, keys, "personalized"},
		{"short ticket", [][]nspFile{{{"x.tik", shortTik}}}, nil, keys, "truncated"},
		{"tiny ticket", [][]nspFile{{{"x.tik", []byte{1}}}}, nil, keys, "truncated"},
		{"bad sig type", [][]nspFile{{{"x.tik", badSig}}}, nil, keys, "signature type"},
		{"empty rights id", [][]nspFile{{{"x.tik", emptyRid}}}, nil, keys, "empty rights ID"},
		{"huge ticket", [][]nspFile{{{"x.tik", make([]byte, maxTicketSize+1)}}}, nil, keys, "too large"},
		{"conflicting tickets", [][]nspFile{{{"x.tik", goodTik}}, {{"y.tik", other}}}, nil, keys, "conflicting"},
		{"missing titlekek", [][]nspFile{{{"m.cnmt.nca", meta.data}, {"p.nca", rights.data}, {"x.tik", goodTik}}}, nil, without("titlekek_02"), "titlekek_02"},
		{"missing kaek", [][]nspFile{{{"m.cnmt.nca", meta.data}, {"p.nca", rights.data}, {"x.tik", goodTik}}}, nil, without("key_area_key_application_02"), "key_area_key_application_02"},
		{"bad name", [][]nspFile{{{"a/b.cnmt.nca", meta.data}}}, nil, keys, "invalid HFS0 file name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var srcs []string
			if c.raw != nil {
				srcs = []string{writeFile(t, dir, c.name+".nsp", c.raw)}
			}
			for i, f := range c.files {
				srcs = append(srcs, writeFile(t, dir, fmt.Sprintf("%s-%d.nsp", c.name, i), buildNSP(f)))
			}
			out := filepath.Join(dir, c.name+".xci")
			err := (&Builder{Keys: c.keys}).Build(srcs, out)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if _, statErr := os.Stat(out); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatal("failed build left an output file")
			}
		})
	}
	if _, err := Prepare(nil, keys, ConvertOptions{}); err == nil {
		t.Fatal("expected error for no sources")
	}
	if _, err := Prepare([]string{filepath.Join(dir, "missing.nsp")}, keys, ConvertOptions{}); err == nil {
		t.Fatal("expected error for missing source")
	}
	if _, err := Prepare([]string{dir}, keys, ConvertOptions{}); err == nil {
		t.Fatal("expected error for directory source")
	}
	g := newGameFixture(t)
	if err := (&Builder{Keys: g.keys}).Build(g.sources, filepath.Join(dir, "no-such-dir", "o.xci")); err == nil {
		t.Fatal("expected create error")
	}
	if err := (*Builder)(nil).Build(nil, "x"); err == nil {
		t.Fatal("expected nil builder error")
	}
	if _, err := (&Image{}).WriteTo(&bytes.Buffer{}); err == nil {
		t.Fatal("expected error for unprepared image")
	}
}

// TestMalformedInputsDoNotPanic truncates and corrupts a valid NSP.
func TestMalformedInputsDoNotPanic(t *testing.T) {
	g := newGameFixture(t)
	orig, err := os.ReadFile(g.sources[0])
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "m.nsp")
	try := func(b []byte) {
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		im, err := Prepare([]string{p}, g.keys, ConvertOptions{})
		if err == nil {
			_, _ = im.WriteTo(&bytes.Buffer{})
		}
	}
	for n := 0; n < len(orig); n += 7 {
		try(orig[:n])
	}
	for i := 0; i < 0x200 && i < len(orig); i++ {
		for _, v := range []byte{0x00, 0xFF, 0x80} {
			b := append([]byte(nil), orig...)
			b[i] = v
			try(b)
		}
	}
}

func TestSourceChangedBetweenPrepareAndWrite(t *testing.T) {
	g := newGameFixture(t)
	im, err := Prepare(g.sources, g.keys, ConvertOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(g.sources[1])
	f := im.Files[3] // first NCA of the update
	b[f.Offset+5] ^= 0xFF
	if err := os.WriteFile(g.sources[1], b, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := im.WriteTo(&bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("expected changed-source error, got %v", err)
	}
	// Truncated body.
	g2 := newGameFixture(t)
	im2, err := Prepare(g2.sources, g2.keys, ConvertOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := os.ReadFile(g2.sources[2])
	last := im2.Files[len(im2.Files)-1]
	if err := os.WriteFile(g2.sources[2], b2[:last.Offset+last.Size-0x100], 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := im2.WriteTo(&bytes.Buffer{}); err == nil {
		t.Fatal("expected truncated-source error")
	}
	if err := os.Remove(g2.sources[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := im2.WriteTo(&bytes.Buffer{}); err == nil {
		t.Fatal("expected missing-source error")
	}
}

func TestPipelineExecuteWithBuilder(t *testing.T) {
	g := newGameFixture(t)
	out := filepath.Join(g.dir, "Game [0100000000010000].xci")
	plan := pipeline.Plan{Actions: []pipeline.Action{{ID: 1, Kind: pipeline.ActionMerge, Sources: g.sources, Output: out}}}
	res := pipeline.Execute(plan, pipeline.ExecOptions{TrashDir: filepath.Join(g.dir, "_to_delete"), Builder: &Builder{Keys: g.keys}})
	if len(res) != 1 || res[0].Err != nil {
		t.Fatalf("execute: %+v", res)
	}
	if _, err := os.Stat(out + ".part"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(".part file left behind")
	}
	if _, err := xcitool.Trim(out, xcitool.TrimOptions{DryRun: true}); err != nil {
		t.Fatal(err)
	}
}

type failWriter struct{ after int }

func (f *failWriter) Write(p []byte) (int, error) {
	if f.after <= 0 {
		return 0, errors.New("disk full")
	}
	f.after--
	return len(p), nil
}

func TestWriteErrorsPropagate(t *testing.T) {
	g := newGameFixture(t)
	im, err := Prepare(g.sources, g.keys, ConvertOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cnt := &failWriter{after: 1 << 30}
	if _, err := im.WriteTo(cnt); err != nil {
		t.Fatal(err)
	}
	total := 1<<30 - cnt.after
	for n := 0; n < total; n++ {
		if _, err := im.WriteTo(&failWriter{after: n}); err == nil {
			t.Fatalf("write failure after %d writes was not reported", n)
		}
	}
}
