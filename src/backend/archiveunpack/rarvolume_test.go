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

// rar4Volume builds one volume of a split RAR 2.9 archive holding a slice of a
// single stored file. first/last say where the volume sits in the set; the
// file CRC is the CRC of the whole file in every volume. Volumes use the
// "new numbering" flag so the follow-on volume is name.part2.rar.
func rar4Volume(name string, whole, piece []byte, first, last bool) []byte {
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
	mainFlags := uint16(0x0001 | 0x0010) // volume, new numbering
	if first {
		mainFlags |= 0x0100
	}
	b.Write(block(0x73, mainFlags, make([]byte, 6)))
	body := binary.LittleEndian.AppendUint32(nil, uint32(len(piece)))
	body = binary.LittleEndian.AppendUint32(body, uint32(len(whole)))
	body = append(body, 3)
	body = binary.LittleEndian.AppendUint32(body, crc32.ChecksumIEEE(whole))
	body = binary.LittleEndian.AppendUint32(body, 0)
	body = append(body, 29, 0x30)
	body = binary.LittleEndian.AppendUint16(body, uint16(len(name)))
	body = binary.LittleEndian.AppendUint32(body, 0)
	body = append(body, name...)
	flags := uint16(0x8000)
	if !first {
		flags |= 0x01 // continued from previous volume
	}
	if !last {
		flags |= 0x02 // continued in next volume
	}
	b.Write(block(0x74, flags, body))
	b.Write(piece)
	endFlags := uint16(0x4000)
	if !last {
		endFlags |= 0x0001
	}
	b.Write(block(0x7B, endFlags, nil))
	return b.Bytes()
}

func writeVolumes(t *testing.T, dir string, whole []byte, cuts ...int) string {
	t.Helper()
	pieces := [][]byte{}
	prev := 0
	for _, c := range append(cuts, len(whole)) {
		pieces = append(pieces, whole[prev:c])
		prev = c
	}
	names := []string{"g.part1.rar", "g.part2.rar", "g.part3.rar"}
	for i, p := range pieces {
		data := rar4Volume("Game.nsp", whole, p, i == 0, i == len(pieces)-1)
		if err := os.WriteFile(filepath.Join(dir, names[i]), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, names[0])
}

func TestUnpackRarMultiVolumeComplete(t *testing.T) {
	whole := bytes.Repeat([]byte("0123456789"), 5000)
	for _, cuts := range [][]int{{20000}, {10000, 30000}} {
		src, dst := t.TempDir(), t.TempDir()
		first := writeVolumes(t, src, whole, cuts...)
		res, err := Unpack(first, dst)
		if err != nil {
			t.Fatalf("cuts %v: %v", cuts, err)
		}
		if len(res.Extracted) != 1 {
			t.Fatalf("cuts %v: %+v", cuts, res)
		}
		got, _ := os.ReadFile(res.Extracted[0])
		if !bytes.Equal(got, whole) {
			t.Fatalf("cuts %v: extracted %d bytes, want %d", cuts, len(got), len(whole))
		}
		entries, err := List(first)
		if err != nil || len(entries) != 1 || entries[0].Name != "Game.nsp" {
			t.Fatalf("list: %+v %v", entries, err)
		}
	}
}

func TestUnpackRarMultiVolumeMissingVolume(t *testing.T) {
	whole := bytes.Repeat([]byte("abcdefghij"), 5000)
	src, dst := t.TempDir(), t.TempDir()
	first := writeVolumes(t, src, whole, 20000)
	os.Remove(filepath.Join(src, "g.part2.rar"))
	_, err := Unpack(first, dst)
	if !errors.Is(err, ErrMultiVolume) {
		t.Fatalf("got %v", err)
	}
	if entries, _ := os.ReadDir(dst); len(entries) != 0 {
		t.Fatalf("files written: %v", entries)
	}
}

func TestVolumeDirRefusesPaths(t *testing.T) {
	v := volumeDir{t.TempDir()}
	for _, n := range []string{"", ".", "..", "../x", `a\b`, "a/b"} {
		if _, err := v.Open(n); err == nil {
			t.Errorf("Open(%q) should fail", n)
		}
	}
}
