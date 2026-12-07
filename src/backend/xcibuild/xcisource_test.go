package xcibuild

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/xcitool"
)

// Synthetic fixtures with content meta NCAs laid out like real ones (PFS0 in
// section 0, HierarchicalSha256, AES-CTR with the counter from FS header
// 0x140), so the builder can read title IDs and versions. Random keys only.

const (
	tidBase = 0x0100000000010000
	tidUpd  = 0x0100000000010800
	tidDLC  = 0x0100000000011001
)

type metaOpts struct {
	encType  byte // default AES-CTR
	hashType byte // default 2
	noCnmt   bool // PFS0 without a .cnmt file
}

// makeMetaNCA builds an encrypted .cnmt.nca for (title, version, type) that
// lists the given NCA IDs.
func makeMetaNCA(t testing.TB, keys Keys, keyGen byte, title uint64, version uint32, typ byte, ids [][16]byte, o metaOpts) []byte {
	t.Helper()
	if o.encType == 0 {
		o.encType = encryptionAesCtr
	}
	if o.hashType == 0 {
		o.hashType = 2
	}
	cnmt := make([]byte, cnmtHeaderSize+0x10+len(ids)*cnmtRecordSize)
	binary.LittleEndian.PutUint64(cnmt[0:], title)
	binary.LittleEndian.PutUint32(cnmt[8:], version)
	cnmt[0xC] = typ
	binary.LittleEndian.PutUint16(cnmt[0xE:], 0x10)
	binary.LittleEndian.PutUint16(cnmt[0x10:], uint16(len(ids)))
	for i, id := range ids {
		rec := cnmt[cnmtHeaderSize+0x10+i*cnmtRecordSize:]
		copy(rec[0x20:0x30], id[:])
		rec[0x36] = 1
	}
	name := fmt.Sprintf("Patch_%016x.cnmt", title)
	if o.noCnmt {
		name = "readme.txt"
	}
	pfs := buildNSP([]nspFile{{name, cnmt}})
	plain := make([]byte, 0x200, 0x200+len(pfs)+0x200)
	plain = append(plain, pfs...)
	for len(plain)%0x200 != 0 {
		plain = append(plain, 0)
	}
	total := ncaHeaderSize + len(plain)
	h := make([]byte, ncaHeaderSize)
	copy(h[0x200:], "NCA3")
	h[0x205] = 1 // meta
	h[0x220] = keyGen
	binary.LittleEndian.PutUint64(h[0x208:], uint64(total))
	binary.LittleEndian.PutUint64(h[0x210:], title)
	binary.LittleEndian.PutUint32(h[0x240:], ncaHeaderSize/0x200)
	binary.LittleEndian.PutUint32(h[0x244:], uint32(total/0x200))
	fs := h[0x400:0x600]
	fs[2], fs[3], fs[4] = 1, o.hashType, o.encType
	pfsOffField := 0x40
	if o.hashType == 3 {
		pfsOffField = 0x90
	}
	binary.LittleEndian.PutUint64(fs[pfsOffField:], 0x200)
	copy(fs[0x140:0x148], randBytes(t, 8))
	sum := sha256.Sum256(fs)
	copy(h[0x280:], sum[:])
	rev := 0
	if keyGen > 0 {
		rev = int(keyGen) - 1
	}
	ck := randBytes(t, 16)
	slot, err := ecb(keys.Key(fmt.Sprintf("key_area_key_application_%02x", rev)), ck, true)
	if err != nil {
		t.Fatal(err)
	}
	copy(h[0x320:0x330], slot)
	x, err := newXTS(keys.Key("header_key"))
	if err != nil {
		t.Fatal(err)
	}
	enc := make([]byte, total)
	if err := x.crypt(enc[:ncaHeaderSize], h, 0, true); err != nil {
		t.Fatal(err)
	}
	if o.encType == encryptionAesCtr {
		iv := make([]byte, 16)
		binary.BigEndian.PutUint64(iv, binary.LittleEndian.Uint64(fs[0x140:0x148]))
		binary.BigEndian.PutUint64(iv[8:], ncaHeaderSize/16)
		blk, _ := aes.NewCipher(ck)
		cipher.NewCTR(blk, iv).XORKeyStream(enc[ncaHeaderSize:], plain)
	} else {
		copy(enc[ncaHeaderSize:], plain)
	}
	return enc
}

func randID(t testing.TB) [16]byte {
	var id [16]byte
	copy(id[:], randBytes(t, 16))
	return id
}

// titleNSP builds an NSP holding one title: nProgram standard-crypto NCAs
// plus its content meta NCA. It returns the path and the NCA names.
func titleNSP(t testing.TB, keys Keys, dir, file string, title uint64, version uint32, typ byte, nProgram int) (string, []string, map[string][]byte) {
	t.Helper()
	var ids [][16]byte
	var files []nspFile
	data := map[string][]byte{}
	var names []string
	for i := 0; i < nProgram; i++ {
		id := randID(t)
		ids = append(ids, id)
		n := makeNCA(t, keys, ncaSpec{keyGen: 0x0B, sectionSize: 0x400 * (i + 1)})
		name := hex.EncodeToString(id[:]) + ".nca"
		files = append(files, nspFile{name, n.data})
		data[name] = n.data
		names = append(names, name)
	}
	metaID := randID(t)
	meta := makeMetaNCA(t, keys, 0x0B, title, version, typ, ids, metaOpts{})
	mname := hex.EncodeToString(metaID[:]) + ".cnmt.nca"
	files = append(files, nspFile{mname, meta}, nspFile{"x.cnmt.xml", []byte("<x/>")})
	data[mname] = meta
	names = append(names, mname)
	return writeFile(t, dir, file, buildNSP(files)), names, data
}

type xciFixture struct {
	keys                    Keys
	dir                     string
	xci, dlc, upd2          string
	base, upd1, dlcN, upd2N []string
	data                    map[string][]byte
}

func newXciFixture(t *testing.T) *xciFixture {
	t.Helper()
	f := &xciFixture{keys: fakeKeys(t), dir: t.TempDir(), data: map[string][]byte{}}
	merge := func(m map[string][]byte) {
		for k, v := range m {
			f.data[k] = v
		}
	}
	var base, upd1 string
	var d map[string][]byte
	base, f.base, d = titleNSP(t, f.keys, f.dir, "base.nsp", tidBase, 0, 0x80, 2)
	merge(d)
	upd1, f.upd1, d = titleNSP(t, f.keys, f.dir, "upd1.nsp", tidUpd, 65536, cnmtTypePatch, 1)
	merge(d)
	f.dlc, f.dlcN, d = titleNSP(t, f.keys, f.dir, "dlc.nsp", tidDLC, 0, 0x82, 1)
	merge(d)
	f.upd2, f.upd2N, d = titleNSP(t, f.keys, f.dir, "upd2.nsp", tidUpd, 131072, cnmtTypePatch, 1)
	merge(d)
	f.xci = filepath.Join(f.dir, "game.xci")
	if err := (&Builder{Keys: f.keys}).Build([]string{base, upd1}, f.xci); err != nil {
		t.Fatal(err)
	}
	return f
}

// secureNames re-parses an XCI and returns its secure-partition files.
func secureFiles(t *testing.T, path string) map[string][]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := xcitool.Inspect(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := readXciSecure(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	_ = info
	out := map[string][]byte{}
	for _, e := range entries {
		if _, dup := out[e.Name]; dup {
			t.Fatalf("duplicate name %s", e.Name)
		}
		out[e.Name] = b[e.Offset : e.Offset+e.Size]
	}
	return out
}

func sortedKeys(m map[string][]byte) []string {
	var k []string
	for n := range m {
		k = append(k, n)
	}
	sort.Strings(k)
	return k
}

func names(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	sort.Strings(out)
	return out
}

func TestXciPlusDLCAndNewerUpdate(t *testing.T) {
	f := newXciFixture(t)
	if got := sortedKeys(secureFiles(t, f.xci)); strings.Join(got, ",") != strings.Join(names(f.base, f.upd1), ",") {
		t.Fatalf("base XCI holds %v", got)
	}
	im, err := Prepare([]string{f.xci, f.dlc, f.upd2}, f.keys, ConvertOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(im.Warnings) != 0 {
		t.Fatalf("warnings: %v", im.Warnings)
	}
	for _, sf := range im.Files {
		if sf.Converted {
			t.Errorf("%s converted", sf.Name)
		}
		if sf.Source == f.xci && !contains(names(f.base, f.upd1), sf.Name) {
			t.Errorf("%s attributed to the XCI", sf.Name)
		}
	}
	superseded := 0
	for _, s := range im.Skipped {
		if strings.Contains(s, "superseded: title 0100000000010800 v65536 replaced by v131072") {
			superseded++
		}
	}
	if superseded != len(f.upd1) {
		t.Fatalf("skipped %v", im.Skipped)
	}

	out := filepath.Join(f.dir, "new.xci")
	var warned []string
	if err := (&Builder{Keys: f.keys, Warn: func(m string) { warned = append(warned, m) }}).Build([]string{f.xci, f.dlc, f.upd2}, out); err != nil {
		t.Fatal(err)
	}
	got := secureFiles(t, out)
	want := names(f.base, f.dlcN, f.upd2N)
	if strings.Join(sortedKeys(got), ",") != strings.Join(want, ",") {
		t.Fatalf("new XCI holds %v, want %v", sortedKeys(got), want)
	}
	for n, b := range got {
		if !bytes.Equal(b, f.data[n]) {
			t.Errorf("%s is not byte-identical", n)
		}
	}
	if len(warned) != 0 {
		t.Fatalf("warned %v", warned)
	}
	// The new XCI can itself be extended again (re-parse check).
	if _, err := Prepare([]string{out}, f.keys, ConvertOptions{}); err != nil {
		t.Fatal(err)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestXciWithKeyAreaPrefixAndPadding(t *testing.T) {
	f := newXciFixture(t)
	raw, err := os.ReadFile(f.xci)
	if err != nil {
		t.Fatal(err)
	}
	b := append(make([]byte, 0x1000), raw...)
	b = append(b, bytes.Repeat([]byte{0xFF}, 0x8000)...)
	odd := writeFile(t, f.dir, "Prefixed.XCI", b)
	info, err := xcitool.Inspect(bytes.NewReader(b), int64(len(b)))
	if err != nil || info.Base != 0x1000 || info.IsTrimmed() {
		t.Fatalf("fixture: %+v %v", info, err)
	}
	out := filepath.Join(f.dir, "out.xci")
	if err := (&Builder{Keys: f.keys}).Build([]string{odd, f.dlc}, out); err != nil {
		t.Fatal(err)
	}
	got := secureFiles(t, out)
	want := names(f.base, f.upd1, f.dlcN)
	if strings.Join(sortedKeys(got), ",") != strings.Join(want, ",") {
		t.Fatalf("got %v want %v", sortedKeys(got), want)
	}
	for n, d := range got {
		if !bytes.Equal(d, f.data[n]) {
			t.Errorf("%s differs", n)
		}
	}
}

func TestXciDuplicateNCAsWrittenOnce(t *testing.T) {
	f := newXciFixture(t)
	base := filepath.Join(f.dir, "base.nsp")
	im, err := Prepare([]string{f.xci, base}, f.keys, ConvertOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(im.Files) != len(f.base)+len(f.upd1) {
		t.Fatalf("files %d", len(im.Files))
	}
	dups := 0
	for _, s := range im.Skipped {
		if strings.HasSuffix(s, "(duplicate)") {
			dups++
		}
	}
	if dups != len(f.base) {
		t.Fatalf("skipped %v", im.Skipped)
	}
}

func TestUnreadableContentMetaKeepsBothUpdates(t *testing.T) {
	f := newXciFixture(t)
	keys := Keys{"header_key": f.keys["header_key"]} // no key area keys
	var warned []string
	out := filepath.Join(f.dir, "out.xci")
	b := &Builder{Keys: keys, Warn: func(m string) { warned = append(warned, m) }}
	if err := b.Build([]string{f.xci, f.upd2}, out); err != nil {
		t.Fatal(err)
	}
	if len(warned) != 3 || !strings.Contains(warned[0], "missing key key_area_key_application_0a") {
		t.Fatalf("warnings %v", warned)
	}
	got := secureFiles(t, out)
	want := names(f.base, f.upd1, f.upd2N)
	if strings.Join(sortedKeys(got), ",") != strings.Join(want, ",") {
		t.Fatalf("got %v want %v", sortedKeys(got), want)
	}
}

func TestXciSourceErrors(t *testing.T) {
	f := newXciFixture(t)
	raw, err := os.ReadFile(f.xci)
	if err != nil {
		t.Fatal(err)
	}
	info, err := xcitool.Inspect(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	secStart, _, err := info.PartitionOffset("secure")
	if err != nil {
		t.Fatal(err)
	}

	noSecure := append([]byte(nil), raw...)
	root := noSecure[info.RootOffset : info.RootOffset+info.RootHeaderSize]
	i := bytes.Index(root, []byte("secure\x00"))
	copy(root[i:], "securX")

	outside := append([]byte(nil), raw...)
	binary.LittleEndian.PutUint64(outside[secStart+0x10+8:], 1<<40) // first entry size

	badSecure := append([]byte(nil), raw...)
	copy(badSecure[secStart:], "XXXX")

	cases := map[string][]byte{
		"noSecure.xci":  noSecure,
		"outside.xci":   outside,
		"badSecure.xci": badSecure,
		"notxci.xci":    make([]byte, 0x2000),
	}
	for name, b := range cases {
		p := writeFile(t, f.dir, name, b)
		if _, err := Prepare([]string{p, f.dlc}, f.keys, ConvertOptions{}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	for _, name := range []string{"game.xcz", "game.nsz"} {
		p := writeFile(t, f.dir, name, raw)
		_, err := Prepare([]string{p}, f.keys, ConvertOptions{})
		if err == nil || !strings.Contains(err.Error(), "compressed") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Prepare(nil, f.keys, ConvertOptions{}); err == nil {
		t.Error("no sources accepted")
	}
	// A partition header larger than the partition.
	hdrBig := append([]byte(nil), raw...)
	for j, e := range info.Partitions {
		if e.Name == "secure" {
			binary.LittleEndian.PutUint64(hdrBig[info.RootOffset+0x10+int64(j)*0x40+8:], 0x10)
		}
	}
	p := writeFile(t, f.dir, "hdrbig.xci", hdrBig)
	if _, err := readXciSecureFile(t, p); err == nil {
		t.Error("secure header larger than partition accepted")
	}
}

func readXciSecureFile(t *testing.T, p string) ([]pfsEntry, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return readXciSecure(bytes.NewReader(b), int64(len(b)))
}

// metaHeader decrypts a built meta NCA's header for readContentMeta tests.
func metaHeader(t *testing.T, keys Keys, nca []byte) *ncaHeader {
	t.Helper()
	h, err := decryptNcaHeader(keys.Key("header_key"), nca)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestReadContentMetaVariantsAndErrors(t *testing.T) {
	keys := fakeKeys(t)
	ids := [][16]byte{randID(t), randID(t)}
	read := func(nca []byte, h *ncaHeader) (*contentMeta, error) {
		return readContentMeta(h, bytes.NewReader(nca), 0, keys)
	}
	for _, o := range []metaOpts{{}, {encType: encryptionNone}, {hashType: 3}} {
		nca := makeMetaNCA(t, keys, 0, tidUpd, 7, cnmtTypePatch, ids, o)
		m, err := read(nca, metaHeader(t, keys, nca))
		if err != nil {
			t.Fatalf("%+v: %v", o, err)
		}
		if m.TitleID != tidUpd || m.Version != 7 || m.Type != cnmtTypePatch || len(m.Contents) != 2 || m.Contents[1] != hex.EncodeToString(ids[1][:]) {
			t.Fatalf("%+v: %+v", o, m)
		}
	}
	nca := makeMetaNCA(t, keys, 0, tidUpd, 7, cnmtTypePatch, ids, metaOpts{})
	mut := func(f func(p []byte), rehash bool) *ncaHeader {
		h := metaHeader(t, keys, nca)
		f(h.plain)
		if rehash {
			sum := sha256.Sum256(h.plain[0x400:0x600])
			copy(h.plain[0x280:], sum[:])
		}
		return h
	}
	bad := map[string]*ncaHeader{
		"fs hash":   mut(func(p []byte) { p[0x401] ^= 1 }, false),
		"enc type":  mut(func(p []byte) { p[0x404] = 4 }, true),
		"hash type": mut(func(p []byte) { p[0x403] = 9 }, true),
		"key index": mut(func(p []byte) { p[0x207] = 7 }, false),
		"range":     mut(func(p []byte) { binary.LittleEndian.PutUint32(p[0x244:], 1) }, false),
		"too large": mut(func(p []byte) {
			binary.LittleEndian.PutUint32(p[0x244:], 0x10000)
			binary.LittleEndian.PutUint64(p[0x208:], 1<<40)
		}, false),
		"pfs offset": mut(func(p []byte) { binary.LittleEndian.PutUint64(p[0x440:], 1<<30) }, true),
		"wrong key":  mut(func(p []byte) { p[0x320] ^= 1 }, false),
		"short read": mut(func(p []byte) {
			binary.LittleEndian.PutUint32(p[0x244:], 0x100)
			binary.LittleEndian.PutUint64(p[0x208:], 1<<30)
		}, false),
	}
	for name, h := range bad {
		if _, err := read(nca, h); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	missing := Keys{"header_key": keys["header_key"]}
	if _, err := readContentMeta(metaHeader(t, keys, nca), bytes.NewReader(nca), 0, missing); err == nil {
		t.Error("missing key accepted")
	}
	noCnmt := makeMetaNCA(t, keys, 0, tidUpd, 7, cnmtTypePatch, ids, metaOpts{noCnmt: true})
	if _, err := read(noCnmt, metaHeader(t, keys, noCnmt)); err == nil || !strings.Contains(err.Error(), "no .cnmt") {
		t.Errorf("no cnmt: %v", err)
	}
	if _, err := parseCnmt(make([]byte, 0x10)); err == nil {
		t.Error("short CNMT accepted")
	}
	b := make([]byte, 0x20)
	binary.LittleEndian.PutUint16(b[0x10:], 3)
	if _, err := parseCnmt(b); err == nil {
		t.Error("truncated table accepted")
	}
}

func TestDropSupersededKeepsSharedContent(t *testing.T) {
	files := []SecureFile{
		{Name: "a.cnmt.nca"}, {Name: "shared.nca"}, {Name: "old.nca"},
		{Name: "b.cnmt.nca"}, {Name: "new.nca"},
		{Name: "c.cnmt.nca"}, {Name: "dlc.nca"},
	}
	metas := []metaFile{
		{0, &contentMeta{TitleID: tidUpd, Version: 1, Contents: []string{"shared", "old", "absent"}}},
		{3, &contentMeta{TitleID: tidUpd, Version: 2, Contents: []string{"shared", "new"}}},
		{5, &contentMeta{TitleID: tidDLC, Version: 0, Contents: []string{"dlc"}}},
	}
	drop := dropSuperseded(files, metas)
	if len(drop) != 2 || drop[0] == "" || drop[2] == "" {
		t.Fatalf("drop %v", drop)
	}
}

// An XCI holding converted title-key NCAs plus the original NSP (for
// example a bundle NSP that also brings a DLC): the converted and original
// copies are recognised as the same NCA and written once.
func TestXciWithConvertedCopiesOfNSPNCAs(t *testing.T) {
	g := newGameFixture(t)
	x := filepath.Join(g.dir, "g.xci")
	if err := (&Builder{Keys: g.keys}).Build(g.sources[:2], x); err != nil {
		t.Fatal(err)
	}
	im, err := Prepare([]string{x, g.sources[0], g.sources[2]}, g.keys, ConvertOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(im.Files) != 6 {
		t.Fatalf("files %d: %v", len(im.Files), im.Skipped)
	}
	for _, f := range im.Files[:4] {
		if f.Source != x || f.Converted {
			t.Errorf("%s from %s converted=%v", f.Name, f.Source, f.Converted)
		}
	}
}
