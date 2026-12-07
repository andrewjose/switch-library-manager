package xcitool

import (
	"bytes"
	"errors"
	"math"
	"testing"
)

func TestPartitionOffset(t *testing.T) {
	for _, keyArea := range []bool{false, true} {
		img := buildXci(t, keyArea, 0x400, 0, 0x20000)
		info, err := Inspect(bytes.NewReader(img), int64(len(img)))
		if err != nil {
			t.Fatal(err)
		}
		wantRoot := int64(0xF000)
		if keyArea {
			wantRoot += keyAreaSize
		}
		if info.RootOffset != wantRoot || info.RootHeaderSize != 0x10+0x40+int64(len("secure\x00")) {
			t.Fatalf("root %#x size %#x", info.RootOffset, info.RootHeaderSize)
		}
		off, size, err := info.PartitionOffset("secure")
		if err != nil || off != info.RootOffset+info.RootHeaderSize || size != 0x400 {
			t.Fatalf("secure at %#x size %#x: %v", off, size, err)
		}
		if img[off] != 0xAA {
			t.Fatalf("secure data byte %#x", img[off])
		}
		if _, _, err := info.PartitionOffset("normal"); err == nil {
			t.Fatal("missing partition found")
		}
		if info.Savings() == 0 || info.IsTrimmed() {
			t.Fatalf("untrimmed fixture: %+v", info)
		}
	}
	bad := &Info{RootOffset: 0x1000, Partitions: []Hfs0Entry{{Name: "secure", Offset: math.MaxUint64}}}
	if _, _, err := bad.PartitionOffset("secure"); err == nil {
		t.Fatal("overflow accepted")
	}
	trimmed := &Info{FileSize: 10, TrimmedSize: 10}
	if trimmed.Savings() != 0 {
		t.Fatal("savings on trimmed file")
	}
}

type errReader struct{}

func (errReader) ReadAt([]byte, int64) (int, error) { return 0, errors.New("boom") }

func TestReadErrors(t *testing.T) {
	if _, err := ReadHfs0(nil, 0); err == nil {
		t.Fatal("nil reader")
	}
	if _, err := ReadHfs0(errReader{}, -1); err == nil {
		t.Fatal("negative offset")
	}
	if _, err := ReadHfs0(errReader{}, 0); err == nil {
		t.Fatal("read error")
	}
	if _, err := Inspect(nil, 0); err == nil {
		t.Fatal("nil reader")
	}
}
