package xcitool

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildHfs0 builds an HFS0 with the given files laid out back to back.
func buildHfs0(names []string, sizes []int) []byte {
	var strs bytes.Buffer
	nameOffs := make([]int, len(names))
	for i, n := range names {
		nameOffs[i] = strs.Len()
		strs.WriteString(n)
		strs.WriteByte(0)
	}
	hdr := make([]byte, 0x10+0x40*len(names))
	copy(hdr, "HFS0")
	binary.LittleEndian.PutUint32(hdr[4:], uint32(len(names)))
	binary.LittleEndian.PutUint32(hdr[8:], uint32(strs.Len()))
	off := 0
	for i := range names {
		e := hdr[0x10+0x40*i:]
		binary.LittleEndian.PutUint64(e[0:], uint64(off))
		binary.LittleEndian.PutUint64(e[8:], uint64(sizes[i]))
		binary.LittleEndian.PutUint32(e[16:], uint32(nameOffs[i]))
		off += sizes[i]
	}
	out := append(hdr, strs.Bytes()...)
	return append(out, bytes.Repeat([]byte{0xAA}, off)...)
}

// buildXci makes a synthetic dump: optional key area, header, HFS0 at 0xF000,
// then padding up to total bytes. validEnd is written to ValidDataEndAddress.
func buildXci(t *testing.T, keyArea bool, payload int, validEnd uint32, total int) []byte {
	t.Helper()
	root := buildHfs0([]string{"secure"}, []int{payload})
	const hfsAddr = 0xF000
	img := make([]byte, 0, total)
	if keyArea {
		img = append(img, bytes.Repeat([]byte{0}, keyAreaSize)...)
	}
	hdr := make([]byte, cardHeaderSize)
	copy(hdr[headerMagicOffset:], "HEAD")
	hdr[romSizeOffset] = 0xF8
	binary.LittleEndian.PutUint32(hdr[validDataEndOffset:], validEnd)
	binary.LittleEndian.PutUint64(hdr[partitionAddrOffset:], hfsAddr)
	img = append(img, hdr...)
	for len(img) < int(hfsAddr)+boolInt(keyArea)*keyAreaSize {
		img = append(img, 0xFF)
	}
	img = append(img, root...)
	for len(img) < total {
		img = append(img, 0xFF)
	}
	return img
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestInspectTrimmedSize(t *testing.T) {
	for _, keyArea := range []bool{false, true} {
		payload := 3000
		// root hfs0 header: 0x10 + 0x40 + len("secure\0")=7 -> 0x57
		fsEnd := 0xF000 + 0x57 + payload
		wantTrim := (fsEnd + 0x1FF) / 0x200 * 0x200
		validEnd := uint32(wantTrim/0x200 - 1)
		img := buildXci(t, keyArea, payload, validEnd, 0xF000+0x57+payload+100000)
		info, err := Inspect(bytes.NewReader(img), int64(len(img)))
		if err != nil {
			t.Fatalf("keyArea=%v: %v", keyArea, err)
		}
		want := int64(wantTrim + boolInt(keyArea)*keyAreaSize)
		if info.TrimmedSize != want {
			t.Errorf("keyArea=%v trimmed=%d want %d", keyArea, info.TrimmedSize, want)
		}
		if info.Savings() != int64(len(img))-want || info.IsTrimmed() {
			t.Errorf("keyArea=%v bad savings %d", keyArea, info.Savings())
		}
		if len(info.Partitions) != 1 || info.Partitions[0].Name != "secure" {
			t.Errorf("partitions: %+v", info.Partitions)
		}
	}
}

func TestInspectUsesRealDataEndWhenHeaderUnderstates(t *testing.T) {
	img := buildXci(t, false, 5000, 1, 0x20000)
	info, err := Inspect(bytes.NewReader(img), int64(len(img)))
	if err != nil {
		t.Fatal(err)
	}
	if info.TrimmedSize < 0xF000+0x57+5000 {
		t.Fatalf("trimmed %d cuts into partition data", info.TrimmedSize)
	}
}

// cutXci builds an XCI whose secure partition holds a real inner HFS0 but
// declares extra bytes, then keeps only keep bytes after the inner files.
func cutXci(t *testing.T, keep int) []byte {
	t.Helper()
	inner := buildHfs0([]string{"a.nca", "b.cnmt.nca"}, []int{3000, 700})
	img := buildXci(t, false, len(inner)+1000, 100, 0xF000+0x57+len(inner)+1000)
	copy(img[0xF000+0x57:], inner)
	return img[:0xF000+0x57+len(inner)+keep]
}

func TestInspectAcceptsCutPadding(t *testing.T) {
	for _, keep := range []int{0, 100, 512} {
		img := cutXci(t, keep)
		info, err := Inspect(bytes.NewReader(img), int64(len(img)))
		if err != nil {
			t.Fatalf("keep=%d: %v", keep, err)
		}
		if info.TrimmedSize > int64(len(img)) {
			t.Errorf("keep=%d: trimmed %d of %d", keep, info.TrimmedSize, len(img))
		}
	}
}

func TestInspectStillRejectsLostFileData(t *testing.T) {
	img := cutXci(t, 0)
	img = img[:len(img)-10] // cuts into b.cnmt.nca
	if _, err := Inspect(bytes.NewReader(img), int64(len(img))); err == nil {
		t.Fatal("expected a truncation error")
	}
}

func TestInspectRejects(t *testing.T) {
	cases := map[string][]byte{
		"empty":     {},
		"no magic":  bytes.Repeat([]byte{1}, 0x300),
		"truncated": buildXci(t, false, 5000, 100, 0)[:0xF000+0x57+10],
	}
	for name, img := range cases {
		if _, err := Inspect(bytes.NewReader(img), int64(len(img))); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestTrimFile(t *testing.T) {
	dir := t.TempDir()
	img := buildXci(t, false, 3000, 0, 0xF000+0x57+3000+50000)
	// make validEnd consistent
	info0, _ := Inspect(bytes.NewReader(img), int64(len(img)))
	binary.LittleEndian.PutUint32(img[validDataEndOffset:], uint32(info0.TrimmedSize/0x200-1))
	p := filepath.Join(dir, "g.xci")
	if err := os.WriteFile(p, img, 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Trim(p, TrimOptions{DryRun: true})
	if err != nil || !res.Changed {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if st, _ := os.Stat(p); st.Size() != int64(len(img)) {
		t.Fatal("dry run modified file")
	}

	res, err = Trim(p, TrimOptions{})
	if err != nil || !res.Changed {
		t.Fatalf("trim: %+v %v", res, err)
	}
	st, _ := os.Stat(p)
	if st.Size() != res.NewSize || st.Size() >= int64(len(img)) {
		t.Fatalf("size %d res %+v", st.Size(), res)
	}
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, img[:st.Size()]) {
		t.Fatal("content before the cut changed")
	}

	res, err = Trim(p, TrimOptions{})
	if err != nil || res.Changed {
		t.Fatalf("second trim should be a no-op: %+v %v", res, err)
	}
}

func TestTrimRefusesNonPadding(t *testing.T) {
	dir := t.TempDir()
	img := buildXci(t, false, 3000, 0, 0xF000+0x57+3000+50000)
	info0, _ := Inspect(bytes.NewReader(img), int64(len(img)))
	binary.LittleEndian.PutUint32(img[validDataEndOffset:], uint32(info0.TrimmedSize/0x200-1))
	img[len(img)-10] = 0x42
	p := filepath.Join(dir, "g.xci")
	if err := os.WriteFile(p, img, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Trim(p, TrimOptions{}); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Fatalf("expected refusal, got %v", err)
	}
	if st, _ := os.Stat(p); st.Size() != int64(len(img)) {
		t.Fatal("file modified despite refusal")
	}
	if _, err := Trim(p, TrimOptions{Force: true}); err != nil {
		t.Fatalf("force: %v", err)
	}
}

func TestReadHfs0Malformed(t *testing.T) {
	good := buildHfs0([]string{"a"}, []int{4})
	bad := append([]byte{}, good...)
	binary.LittleEndian.PutUint32(bad[4:], 1<<30) // huge count
	cases := map[string][]byte{"magic": []byte("XXXXXXXXXXXXXXXX"), "count": bad, "short": good[:8]}
	for n, b := range cases {
		if _, err := ReadHfs0(bytes.NewReader(b), 0); err == nil {
			t.Errorf("%s: expected error", n)
		}
	}
	if _, err := ReadHfs0(bytes.NewReader(good), -1); err == nil {
		t.Error("negative offset accepted")
	}
}
