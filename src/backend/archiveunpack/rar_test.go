package archiveunpack

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

// rarEntry describes one stored (uncompressed) file for the hand-made RAR writers.
type rarEntry struct {
	name      string
	data      string
	encrypted bool // RAR4 only: sets the "file is encrypted" header flag
	dir       bool
	lieSize   int // if non-zero, declared unpacked size is data size + lieSize
}

// rar4 builds a RAR 2.9 archive using stored files. There is no RAR writer
// available offline, so the format is produced by hand: marker block, main
// header, one file header + data per entry, end block. Header CRCs are the low
// 16 bits of CRC32 over the header after the CRC field.
func rar4(entries []rarEntry, volumeNotLast bool) []byte {
	block := func(typ byte, flags uint16, body []byte) []byte {
		h := make([]byte, 0, 7+len(body))
		h = append(h, typ)
		h = binary.LittleEndian.AppendUint16(h, flags)
		h = binary.LittleEndian.AppendUint16(h, uint16(7+len(body)))
		h = append(h, body...)
		crc := crc32.ChecksumIEEE(h)
		return append(binary.LittleEndian.AppendUint16(nil, uint16(crc)), h...)
	}
	var b bytes.Buffer
	b.Write([]byte("Rar!\x1a\x07\x00"))
	mainFlags := uint16(0)
	if volumeNotLast {
		mainFlags = 0x0001
	}
	b.Write(block(0x73, mainFlags, make([]byte, 6)))
	for _, e := range entries {
		body := binary.LittleEndian.AppendUint32(nil, uint32(len(e.data)))           // packed size
		body = binary.LittleEndian.AppendUint32(body, uint32(len(e.data)+e.lieSize)) // unpacked size
		body = append(body, 3)                                                       // host OS unix
		body = binary.LittleEndian.AppendUint32(body, crc32.ChecksumIEEE([]byte(e.data)))
		body = binary.LittleEndian.AppendUint32(body, 0) // ftime
		body = append(body, 29, 0x30)                    // unpack version, method store
		body = binary.LittleEndian.AppendUint16(body, uint16(len(e.name)))
		body = binary.LittleEndian.AppendUint32(body, 0) // attributes
		body = append(body, e.name...)
		flags := uint16(0x8000)
		if e.encrypted {
			flags |= 0x04
		}
		if e.dir {
			flags |= 0xE0
		}
		if volumeNotLast {
			flags |= 0x02
		}
		b.Write(block(0x74, flags, body))
		b.WriteString(e.data)
	}
	endFlags := uint16(0x4000)
	if volumeNotLast {
		endFlags |= 0x0001
	}
	b.Write(block(0x7B, endFlags, nil))
	return b.Bytes()
}

func vint(v uint64) []byte {
	var out []byte
	for v >= 0x80 {
		out = append(out, byte(v)|0x80)
		v >>= 7
	}
	return append(out, byte(v))
}

// rar5 builds a RAR 5 archive using stored files (see rar4 for why by hand).
func rar5(entries []rarEntry) []byte {
	block := func(typ uint64, hflags uint64, dataSize int, body []byte) []byte {
		var h []byte
		h = append(h, vint(typ)...)
		h = append(h, vint(hflags)...)
		if hflags&0x02 != 0 {
			h = append(h, vint(uint64(dataSize))...)
		}
		h = append(h, body...)
		full := append(vint(uint64(len(h))), h...)
		return append(binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(full)), full...)
	}
	var b bytes.Buffer
	b.Write([]byte("Rar!\x1a\x07\x01\x00"))
	b.Write(block(1, 0, 0, vint(0)))
	for _, e := range entries {
		var body []byte
		ff := uint64(0x04)
		if e.dir {
			ff |= 0x01
		}
		body = append(body, vint(ff)...)
		body = append(body, vint(uint64(len(e.data)+e.lieSize))...)
		body = append(body, vint(0)...) // attributes
		body = binary.LittleEndian.AppendUint32(body, crc32.ChecksumIEEE([]byte(e.data)))
		body = append(body, vint(0)...) // compression: store
		body = append(body, vint(1)...) // host OS unix
		body = append(body, vint(uint64(len(e.name)))...)
		body = append(body, e.name...)
		b.Write(block(2, 0x02, len(e.data), body))
		b.WriteString(e.data)
	}
	b.Write(block(5, 0, 0, vint(0)))
	return b.Bytes()
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUnpackRarFlattensAndFilters(t *testing.T) {
	entries := []rarEntry{
		{name: "Game/base.nsp", data: "BASE"},
		{name: "../../evil.nsp", data: "EVIL"},
		{name: "readme.txt", data: "x"},
		{name: "sub\\upd.XCI", data: "UPD"},
		{name: "Game", dir: true},
	}
	for label, data := range map[string][]byte{"rar4": rar4(entries, false), "rar5": rar5(entries)} {
		t.Run(label, func(t *testing.T) {
			dest := t.TempDir()
			res, err := Unpack(writeTemp(t, "a.rar", data), dest)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Extracted) != 3 {
				t.Fatalf("extracted %v skipped %v", res.Extracted, res.Skipped)
			}
			for name, want := range map[string]string{"base.nsp": "BASE", "evil.nsp": "EVIL", "upd.XCI": "UPD"} {
				got, err := os.ReadFile(filepath.Join(dest, name))
				if err != nil || string(got) != want {
					t.Errorf("%s: %q %v", name, got, err)
				}
			}
			if _, err := os.Stat(filepath.Join(dest, "..", "evil.nsp")); err == nil {
				t.Error("path traversal escaped destination")
			}
			if len(res.Skipped) != 2 {
				t.Errorf("skipped %v", res.Skipped)
			}
			assertNoPartFiles(t, dest)
		})
	}
}

func assertNoPartFiles(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".part" {
			t.Errorf("leftover %s", e.Name())
		}
	}
}

func TestUnpackRarNothingToExtract(t *testing.T) {
	res, err := Unpack(writeTemp(t, "a.rar", rar4([]rarEntry{{name: "a.txt", data: "x"}}, false)), t.TempDir())
	if err != nil || len(res.Extracted) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestUnpackRarRefusesOverwriteAndDuplicates(t *testing.T) {
	arc := writeTemp(t, "a.rar", rar4([]rarEntry{{name: "a.nsp", data: "NEW"}}, false))
	dest := t.TempDir()
	os.WriteFile(filepath.Join(dest, "a.nsp"), []byte("OLD"), 0o644)
	if _, err := Unpack(arc, dest); err == nil {
		t.Fatal("expected overwrite refusal")
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "a.nsp")); string(b) != "OLD" {
		t.Fatal("existing file modified")
	}

	dup := writeTemp(t, "d.rar", rar4([]rarEntry{{name: "x/a.nsp", data: "1"}, {name: "y/A.nsp", data: "2"}}, false))
	dest = t.TempDir()
	if _, err := Unpack(dup, dest); err == nil {
		t.Fatal("expected duplicate error")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("files written before abort: %v", entries)
	}
}

func TestUnpackRarEncrypted(t *testing.T) {
	arc := writeTemp(t, "e.rar", rar4([]rarEntry{{name: "a.nsp", data: "S", encrypted: true}}, false))
	dest := t.TempDir()
	if _, err := Unpack(arc, dest); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("got %v", err)
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("files written: %v", entries)
	}
	// An encrypted non-Switch entry is just skipped.
	arc = writeTemp(t, "e2.rar", rar4([]rarEntry{{name: "a.txt", data: "S", encrypted: true}, {name: "b.nsp", data: "B"}}, false))
	if res, err := Unpack(arc, t.TempDir()); err != nil || len(res.Extracted) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestUnpackRarMultiVolume(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "a.part1.rar")
	// A first volume whose follow-on volume is not a real continuation is refused.
	os.WriteFile(filepath.Join(dir, "a.part2.rar"), rar4(nil, false), 0o644)
	os.WriteFile(arc, rar4([]rarEntry{{name: "a.nsp", data: "S"}}, true), 0o644)
	if _, err := Unpack(arc, t.TempDir()); !errors.Is(err, ErrMultiVolume) {
		t.Fatalf("got %v", err)
	}
	// Continuation volumes can never be read on their own.
	for _, n := range []string{"a.part2.rar", "a.r00", "a.7z.001"} {
		if !IsArchive(n) {
			t.Errorf("%s should be recognised", n)
		}
		if _, err := Unpack(filepath.Join(dir, n), t.TempDir()); !errors.Is(err, ErrMultiVolume) {
			t.Errorf("%s: got %v", n, err)
		}
	}
}

func TestUnpackRarCorruptAndSizeLies(t *testing.T) {
	if _, err := Unpack(writeTemp(t, "bad.rar", []byte("not a rar")), t.TempDir()); err == nil {
		t.Fatal("expected error for garbage")
	}
	if _, err := Unpack(filepath.Join(t.TempDir(), "missing.rar"), t.TempDir()); err == nil {
		t.Fatal("expected error for missing file")
	}
	// Declared unpacked size larger than the stored data: truncated, no output kept.
	dest := t.TempDir()
	arc := writeTemp(t, "l.rar", rar4([]rarEntry{{name: "a.nsp", data: "SHORT", lieSize: 10}}, false))
	if _, err := Unpack(arc, dest); err == nil {
		t.Fatal("expected failure")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("left files: %v", entries)
	}
	// Corrupted data: CRC mismatch must fail and leave nothing.
	data := rar4([]rarEntry{{name: "a.nsp", data: "GOODDATA"}}, false)
	data[bytes.Index(data, []byte("GOODDATA"))] = 'X'
	dest = t.TempDir()
	if _, err := Unpack(writeTemp(t, "c.rar", data), dest); err == nil {
		t.Fatal("expected checksum failure")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("left files: %v", entries)
	}
}

func TestMaxEntrySizeAndEntries(t *testing.T) {
	old, oldN := MaxEntrySize, MaxEntries
	defer func() { MaxEntrySize, MaxEntries = old, oldN }()
	arc := writeTemp(t, "a.rar", rar5([]rarEntry{{name: "a.nsp", data: "0123456789"}}))
	MaxEntrySize = 5
	if _, err := Unpack(arc, t.TempDir()); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
	MaxEntrySize = old
	MaxEntries = 1
	arc = writeTemp(t, "b.rar", rar5([]rarEntry{{name: "a.txt", data: "1"}, {name: "b.txt", data: "2"}}))
	if _, err := Unpack(arc, t.TempDir()); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
}

func TestSafeBase(t *testing.T) {
	for _, b := range []string{"", ".", "..", "/", "a:b.nsp", "a\x00.nsp", "a*.nsp"} {
		if safeBase(b) {
			t.Errorf("%q should be unsafe", b)
		}
	}
	if !safeBase("Game [0100].nsp") {
		t.Error("normal name rejected")
	}
}
