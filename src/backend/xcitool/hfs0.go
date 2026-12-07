// Package xcitool inspects and trims Nintendo Switch XCI game-card images.
//
// It depends only on the Go standard library so the low-level container logic
// stays independent of the GUI, settings and logging packages.
package xcitool

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

const (
	hfs0Magic         = "HFS0"
	hfs0EntrySize     = 0x40
	hfs0MaxEntries    = 1 << 16
	hfs0MaxStringsLen = 1 << 20
)

// Hfs0Entry is one file (or, for the root partition, one partition) of an HFS0.
type Hfs0Entry struct {
	Name string
	// Offset is relative to the end of the HFS0 header.
	Offset uint64
	Size   uint64
}

// Hfs0 is a parsed HFS0 header.
type Hfs0 struct {
	// HeaderSize is the byte length of the header (magic, entry table, string table).
	HeaderSize uint64
	Entries    []Hfs0Entry
}

// DataEnd returns the end of the last entry, relative to the start of the HFS0.
func (h *Hfs0) DataEnd() (uint64, error) {
	end := h.HeaderSize
	for _, e := range h.Entries {
		if e.Offset > math.MaxUint64-h.HeaderSize || e.Size > math.MaxUint64-h.HeaderSize-e.Offset {
			return 0, fmt.Errorf("HFS0 entry %q range overflows", e.Name)
		}
		if entryEnd := h.HeaderSize + e.Offset + e.Size; entryEnd > end {
			end = entryEnd
		}
	}
	return end, nil
}

// ReadHfs0 parses the HFS0 header located at offset.
func ReadHfs0(r io.ReaderAt, offset int64) (*Hfs0, error) {
	if r == nil {
		return nil, errors.New("nil reader")
	}
	if offset < 0 {
		return nil, errors.New("negative HFS0 offset")
	}
	head := make([]byte, 0x10)
	if err := readFull(r, head, offset); err != nil {
		return nil, fmt.Errorf("read HFS0 header: %w", err)
	}
	if string(head[:4]) != hfs0Magic {
		return nil, fmt.Errorf("invalid HFS0 magic %q", string(head[:4]))
	}
	count := binary.LittleEndian.Uint32(head[4:8])
	stringsLen := binary.LittleEndian.Uint32(head[8:12])
	if count > hfs0MaxEntries {
		return nil, errors.New("HFS0 contains too many entries")
	}
	if stringsLen > hfs0MaxStringsLen {
		return nil, errors.New("HFS0 string table is too large")
	}
	tableLen := uint64(count) * hfs0EntrySize
	headerSize := 0x10 + tableLen + uint64(stringsLen)
	if headerSize > math.MaxInt64-uint64(offset) {
		return nil, errors.New("HFS0 header range overflows")
	}

	table := make([]byte, tableLen)
	if err := readFull(r, table, offset+0x10); err != nil {
		return nil, fmt.Errorf("read HFS0 entry table: %w", err)
	}
	names := make([]byte, stringsLen)
	if err := readFull(r, names, offset+0x10+int64(tableLen)); err != nil {
		return nil, fmt.Errorf("read HFS0 string table: %w", err)
	}

	h := &Hfs0{HeaderSize: headerSize, Entries: make([]Hfs0Entry, 0, count)}
	for i := uint32(0); i < count; i++ {
		raw := table[uint64(i)*hfs0EntrySize:]
		nameOff := binary.LittleEndian.Uint32(raw[16:20])
		if nameOff >= stringsLen {
			return nil, fmt.Errorf("HFS0 entry %d has an invalid name offset", i)
		}
		end := nameOff
		for end < stringsLen && names[end] != 0 {
			end++
		}
		h.Entries = append(h.Entries, Hfs0Entry{
			Name:   string(names[nameOff:end]),
			Offset: binary.LittleEndian.Uint64(raw[0:8]),
			Size:   binary.LittleEndian.Uint64(raw[8:16]),
		})
	}
	return h, nil
}

func readFull(r io.ReaderAt, p []byte, off int64) error {
	if len(p) == 0 {
		return nil
	}
	n, err := r.ReadAt(p, off)
	if n == len(p) {
		return nil
	}
	if err == nil || err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return fmt.Errorf("read %d of %d bytes at %d: %w", n, len(p), off, err)
}
