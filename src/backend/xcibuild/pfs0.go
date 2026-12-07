package xcibuild

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	pfs0EntrySize     = 0x18
	pfs0MaxEntries    = 1 << 16
	pfs0MaxStringsLen = 1 << 20
	maxNameLen        = 0x300
)

// pfsEntry is one file of an NSP (PFS0). Offset is absolute in the NSP.
type pfsEntry struct {
	Name   string
	Offset int64
	Size   int64
}

// readPfs0 parses the PFS0 header of an NSP of the given size and validates
// that every entry lies inside the file.
func readPfs0(r io.ReaderAt, size int64) ([]pfsEntry, error) {
	if size < 0x10 {
		return nil, errors.New("file too small for a PFS0 header")
	}
	head := make([]byte, 0x10)
	if err := readFull(r, head, 0); err != nil {
		return nil, fmt.Errorf("read PFS0 header: %w", err)
	}
	if string(head[:4]) != "PFS0" {
		return nil, fmt.Errorf("not an NSP: invalid PFS0 magic %q", head[:4])
	}
	count := binary.LittleEndian.Uint32(head[4:8])
	strLen := binary.LittleEndian.Uint32(head[8:12])
	if count > pfs0MaxEntries {
		return nil, errors.New("PFS0 has too many entries")
	}
	if strLen > pfs0MaxStringsLen {
		return nil, errors.New("PFS0 string table is too large")
	}
	tableLen := int64(count) * pfs0EntrySize
	dataStart := 0x10 + tableLen + int64(strLen)
	if dataStart > size {
		return nil, errors.New("PFS0 header is truncated")
	}
	table := make([]byte, tableLen)
	if err := readFull(r, table, 0x10); err != nil {
		return nil, fmt.Errorf("read PFS0 entries: %w", err)
	}
	names := make([]byte, strLen)
	if err := readFull(r, names, 0x10+tableLen); err != nil {
		return nil, fmt.Errorf("read PFS0 names: %w", err)
	}
	out := make([]pfsEntry, 0, count)
	for i := uint32(0); i < count; i++ {
		raw := table[int64(i)*pfs0EntrySize:]
		off := binary.LittleEndian.Uint64(raw[0:8])
		sz := binary.LittleEndian.Uint64(raw[8:16])
		nameOff := binary.LittleEndian.Uint32(raw[16:20])
		if nameOff >= strLen {
			return nil, fmt.Errorf("PFS0 entry %d has an invalid name offset", i)
		}
		end := nameOff
		for end < strLen && names[end] != 0 {
			end++
		}
		name := string(names[nameOff:end])
		avail := uint64(size - dataStart)
		if off > avail || sz > avail-off {
			return nil, fmt.Errorf("PFS0 entry %q lies outside the file", name)
		}
		out = append(out, pfsEntry{Name: name, Offset: dataStart + int64(off), Size: int64(sz)})
	}
	return out, nil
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
