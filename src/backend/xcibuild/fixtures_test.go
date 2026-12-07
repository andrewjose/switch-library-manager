package xcibuild

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// All keys and files here are random and synthetic. Nothing is a real key.

func randBytes(t testing.TB, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func fakeKeys(t testing.TB) Keys {
	k := Keys{"header_key": randBytes(t, 32)}
	for rev := 0; rev < 0x12; rev++ {
		k[fmt.Sprintf("titlekek_%02x", rev)] = randBytes(t, 16)
		k[fmt.Sprintf("key_area_key_application_%02x", rev)] = randBytes(t, 16)
	}
	return k
}

type ncaSpec struct {
	keyGen      byte     // NCA KeyGeneration (0x220)
	rightsID    [16]byte // zero = standard crypto
	contentKey  []byte   // plaintext AES-CTR key (= title key for rights-ID NCAs)
	sectionSize int      // multiple of 0x200
	contentType byte
}

type fakeNCA struct {
	data      []byte // encrypted NCA as stored in the NSP
	plainSect []byte // plaintext of section 0
	spec      ncaSpec
}

func ctrIV(fsHeader []byte, offset int) []byte {
	iv := make([]byte, 16)
	copy(iv[:8], fsHeader[0x140:0x148])
	binary.BigEndian.PutUint64(iv[8:], uint64(offset/16))
	return iv
}

func makeNCA(t testing.TB, keys Keys, s ncaSpec) fakeNCA {
	t.Helper()
	if s.contentKey == nil {
		s.contentKey = randBytes(t, 16)
	}
	if s.sectionSize == 0 {
		s.sectionSize = 0x600
	}
	total := ncaHeaderSize + s.sectionSize
	h := make([]byte, ncaHeaderSize)
	copy(h[0x200:], "NCA3")
	h[0x205] = s.contentType
	h[0x220] = s.keyGen
	binary.LittleEndian.PutUint64(h[0x208:], uint64(total))
	binary.LittleEndian.PutUint64(h[0x210:], 0x0100000000010000)
	copy(h[0x230:], s.rightsID[:])
	binary.LittleEndian.PutUint32(h[0x240:], ncaHeaderSize/0x200)
	binary.LittleEndian.PutUint32(h[0x244:], uint32(total/0x200))
	fs := h[0x400:0x600]
	fs[0] = 2
	fs[4] = 3 // AesCtr
	copy(fs[0x140:0x148], randBytes(t, 8))
	rev := 0
	if s.keyGen > 0 {
		rev = int(s.keyGen) - 1
	}
	if s.rightsID == ([16]byte{}) {
		copy(h[0x300:0x320], randBytes(t, 0x20))
		slot, err := ecb(keys.Key(fmt.Sprintf("key_area_key_application_%02x", rev)), s.contentKey, true)
		if err != nil {
			t.Fatal(err)
		}
		copy(h[0x320:0x330], slot)
	}
	x, err := newXTS(keys.Key("header_key"))
	if err != nil {
		t.Fatal(err)
	}
	enc := make([]byte, total)
	if err := x.crypt(enc[:ncaHeaderSize], h, 0, true); err != nil {
		t.Fatal(err)
	}
	plain := randBytes(t, s.sectionSize)
	blk, _ := aes.NewCipher(s.contentKey)
	cipher.NewCTR(blk, ctrIV(fs, ncaHeaderSize)).XORKeyStream(enc[ncaHeaderSize:], plain)
	return fakeNCA{data: enc, plainSect: plain, spec: s}
}

// encTitleKey returns the ticket form of a title key.
func encTitleKey(t testing.TB, keys Keys, keyGen byte, titleKey []byte) []byte {
	rev := 0
	if keyGen > 0 {
		rev = int(keyGen) - 1
	}
	b, err := ecb(keys.Key(fmt.Sprintf("titlekek_%02x", rev)), titleKey, true)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func makeTicket(rightsID [16]byte, encKey []byte, keyType byte) []byte {
	b := make([]byte, 4+0x100+0x3C+0x2C0)
	binary.LittleEndian.PutUint32(b, 0x010004)
	d := b[4+0x100+0x3C:]
	copy(d, "Root-CA00000003-XS00000020")
	copy(d[0x40:], encKey)
	d[0x140] = 2
	d[0x141] = keyType
	copy(d[0x160:], rightsID[:])
	return b
}

type nspFile struct {
	name string
	data []byte
}

func buildNSP(files []nspFile) []byte {
	var names []byte
	var data []byte
	table := make([]byte, len(files)*pfs0EntrySize)
	for i, f := range files {
		e := table[i*pfs0EntrySize:]
		binary.LittleEndian.PutUint64(e[0:], uint64(len(data)))
		binary.LittleEndian.PutUint64(e[8:], uint64(len(f.data)))
		binary.LittleEndian.PutUint32(e[16:], uint32(len(names)))
		names = append(names, f.name...)
		names = append(names, 0)
		data = append(data, f.data...)
	}
	for len(names)%0x20 != 0 {
		names = append(names, 0)
	}
	head := make([]byte, 0x10)
	copy(head, "PFS0")
	binary.LittleEndian.PutUint32(head[4:], uint32(len(files)))
	binary.LittleEndian.PutUint32(head[8:], uint32(len(names)))
	out := append(head, table...)
	out = append(out, names...)
	return append(out, data...)
}

func writeFile(t testing.TB, dir, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// gameFixture is a base game, an update and a DLC, with title-key and
// standard-crypto NCAs, tickets, certs and XML.
type gameFixture struct {
	keys    Keys
	sources []string
	ncas    map[string]fakeNCA // by file name
	dir     string
}

func rid(b byte) [16]byte {
	var r [16]byte
	for i := range r {
		r[i] = b + byte(i)
	}
	r[15] = 0x0a
	return r
}

func newGameFixture(t testing.TB) *gameFixture {
	t.Helper()
	keys := fakeKeys(t)
	g := &gameFixture{keys: keys, ncas: map[string]fakeNCA{}, dir: t.TempDir()}
	add := func(name string, s ncaSpec) nspFile {
		n := makeNCA(t, keys, s)
		g.ncas[name] = n
		return nspFile{name, n.data}
	}
	baseKey, updKey, dlcKey := randBytes(t, 16), randBytes(t, 16), randBytes(t, 16)
	r1, r2, r3 := rid(0x10), rid(0x20), rid(0x30)
	base := buildNSP([]nspFile{
		add("aaaa0000000000000000000000000001.nca", ncaSpec{keyGen: 0x0B, rightsID: r1, contentKey: baseKey, sectionSize: 0x1000}),
		add("aaaa0000000000000000000000000002.cnmt.nca", ncaSpec{keyGen: 0, contentType: 1}),
		{"aaaa0000000000000000000000000002.cnmt.xml", []byte("<ContentMeta/>")},
		{fmt.Sprintf("%x.tik", r1[:]), makeTicket(r1, encTitleKey(t, keys, 0x0B, baseKey), 0)},
		{fmt.Sprintf("%x.cert", r1[:]), randBytes(t, 0x700)},
	})
	upd := buildNSP([]nspFile{
		add("bbbb0000000000000000000000000001.nca", ncaSpec{keyGen: 0x11, rightsID: r2, contentKey: updKey, sectionSize: 0x800}),
		add("bbbb0000000000000000000000000002.cnmt.nca", ncaSpec{keyGen: 0x11, contentType: 1}),
		{fmt.Sprintf("%x.tik", r2[:]), makeTicket(r2, encTitleKey(t, keys, 0x11, updKey), 0)},
	})
	dlc := buildNSP([]nspFile{
		add("cccc0000000000000000000000000001.nca", ncaSpec{keyGen: 1, rightsID: r3, contentKey: dlcKey, contentType: 4}),
		add("cccc0000000000000000000000000002.cnmt.nca", ncaSpec{keyGen: 1, contentType: 1, sectionSize: 0x200}),
		{fmt.Sprintf("%x.tik", r3[:]), makeTicket(r3, encTitleKey(t, keys, 1, dlcKey), 0)},
	})
	g.sources = []string{
		writeFile(t, g.dir, "Game [0100000000010000][v0].nsp", base),
		writeFile(t, g.dir, "Game [0100000000010800][v65536].nsp", upd),
		writeFile(t, g.dir, "Game DLC [0100000000011001][v0].nsp", dlc),
	}
	return g
}
