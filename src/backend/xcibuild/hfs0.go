package xcibuild

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

const (
	// mediaSize is the game-card page size. HFS0 headers and file data are
	// aligned to it.
	mediaSize     = 0x200
	hfs0EntrySize = 0x40
	// ncaHashedSize is the hashed region of NCA entries in the secure partition.
	ncaHashedSize = 0x200
)

// hfsFile describes one entry of an HFS0 to be written.
type hfsFile struct {
	Name       string
	Size       uint64
	HashedSize uint32
	Hash       [32]byte
}

// hfsLayout is a built HFS0 header plus where each file's data goes.
type hfsLayout struct {
	Header []byte
	// Offsets are relative to the end of the header (the HFS0 data start).
	Offsets []uint64
	// TotalSize is header + every file padded to mediaSize.
	TotalSize uint64
}

func alignUp(v, a uint64) (uint64, error) {
	if v > math.MaxUint64-(a-1) {
		return 0, errors.New("size overflows")
	}
	return (v + a - 1) / a * a, nil
}

// buildHfs0 builds an HFS0 header: magic, file count, string-table size,
// reserved, 0x40-byte entries (offset, size, name offset, hashed size,
// reserved, SHA-256), and the string table zero-padded so the header is a
// multiple of 0x200. Each file starts 0x200-aligned.
func buildHfs0(files []hfsFile) (*hfsLayout, error) {
	if len(files) > 1<<16 {
		return nil, errors.New("too many HFS0 files")
	}
	var names []byte
	nameOffs := make([]uint32, len(files))
	for i, f := range files {
		if f.Name == "" || len(f.Name) > maxNameLen || strings.ContainsAny(f.Name, "\x00/\\") {
			return nil, fmt.Errorf("invalid HFS0 file name %q", f.Name)
		}
		nameOffs[i] = uint32(len(names))
		names = append(names, f.Name...)
		names = append(names, 0)
	}
	raw := uint64(0x10 + len(files)*hfs0EntrySize + len(names))
	headerSize, err := alignUp(raw, mediaSize)
	if err != nil {
		return nil, err
	}
	strTable := headerSize - 0x10 - uint64(len(files)*hfs0EntrySize)
	if strTable > math.MaxUint32 {
		return nil, errors.New("HFS0 string table too large")
	}
	h := make([]byte, headerSize)
	copy(h, "HFS0")
	binary.LittleEndian.PutUint32(h[4:], uint32(len(files)))
	binary.LittleEndian.PutUint32(h[8:], uint32(strTable))
	l := &hfsLayout{Header: h, Offsets: make([]uint64, len(files))}
	var off uint64
	for i, f := range files {
		if f.HashedSize > 0 && uint64(f.HashedSize) > f.Size {
			return nil, fmt.Errorf("HFS0 file %q hashed size exceeds its size", f.Name)
		}
		e := h[0x10+i*hfs0EntrySize:]
		binary.LittleEndian.PutUint64(e[0:], off)
		binary.LittleEndian.PutUint64(e[8:], f.Size)
		binary.LittleEndian.PutUint32(e[16:], nameOffs[i])
		binary.LittleEndian.PutUint32(e[20:], f.HashedSize)
		copy(e[0x20:0x40], f.Hash[:])
		l.Offsets[i] = off
		padded, err := alignUp(f.Size, mediaSize)
		if err != nil {
			return nil, err
		}
		if padded > math.MaxUint64-off {
			return nil, errors.New("HFS0 data size overflows")
		}
		off += padded
	}
	copy(h[0x10+len(files)*hfs0EntrySize:], names)
	if off > math.MaxUint64-headerSize {
		return nil, errors.New("HFS0 size overflows")
	}
	l.TotalSize = headerSize + off
	return l, nil
}

// partitionEntry describes a sub-HFS0 inside the root partition: its hashed
// region is the sub-HFS0's whole header.
func partitionEntry(name string, l *hfsLayout) (hfsFile, error) {
	if uint64(len(l.Header)) > math.MaxUint32 {
		return hfsFile{}, errors.New("partition header too large")
	}
	return hfsFile{
		Name:       name,
		Size:       l.TotalSize,
		HashedSize: uint32(len(l.Header)),
		Hash:       sha256.Sum256(l.Header),
	}, nil
}
