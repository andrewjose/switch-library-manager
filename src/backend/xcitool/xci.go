package xcitool

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

const (
	// PageSize is the game-card page size; ValidDataEndAddress counts in pages.
	PageSize = 0x200
	// keyAreaSize is the optional card key area some dumps carry before the header.
	keyAreaSize = 0x1000

	headerMagicOffset   = 0x100
	romSizeOffset       = 0x10D
	validDataEndOffset  = 0x118
	partitionAddrOffset = 0x130
	cardHeaderSize      = 0x200
)

// Info describes an XCI file.
type Info struct {
	// Base is 0x1000 when the dump has a card key area prefix, otherwise 0.
	Base int64
	// RomSizeCode is the header's cartridge size code (0xF8 = 2 GB, 0xF0 = 4 GB, ...).
	RomSizeCode byte
	// ValidDataEnd is the header's ValidDataEndAddress, in 0x200-byte pages.
	ValidDataEnd uint32
	FileSize     int64
	// TrimmedSize is the smallest safe file size: the larger of the size implied
	// by ValidDataEndAddress and the real end of the HFS0 partitions.
	TrimmedSize int64
	Partitions  []Hfs0Entry
	// RootOffset is the absolute file offset of the root HFS0 and
	// RootHeaderSize its header length; partition data starts at
	// RootOffset + RootHeaderSize + Partitions[i].Offset.
	RootOffset     int64
	RootHeaderSize int64
}

// Savings is the number of bytes trimming would remove.
func (i *Info) Savings() int64 {
	if i.FileSize > i.TrimmedSize {
		return i.FileSize - i.TrimmedSize
	}
	return 0
}

// IsTrimmed reports whether the file is already at its trimmed size.
func (i *Info) IsTrimmed() bool { return i.FileSize <= i.TrimmedSize }

// Inspect parses the XCI header and root partition table.
func Inspect(r io.ReaderAt, size int64) (*Info, error) {
	if r == nil {
		return nil, errors.New("nil reader")
	}
	base, err := detectBase(r, size)
	if err != nil {
		return nil, err
	}
	header := make([]byte, cardHeaderSize)
	if err := readFull(r, header, base); err != nil {
		return nil, fmt.Errorf("read XCI header: %w", err)
	}

	info := &Info{
		Base:         base,
		RomSizeCode:  header[romSizeOffset],
		ValidDataEnd: binary.LittleEndian.Uint32(header[validDataEndOffset : validDataEndOffset+4]),
		FileSize:     size,
	}

	rootAddr := binary.LittleEndian.Uint64(header[partitionAddrOffset : partitionAddrOffset+8])
	if rootAddr > math.MaxInt64-uint64(base) {
		return nil, errors.New("XCI root partition offset overflows")
	}
	root, err := ReadHfs0(r, base+int64(rootAddr))
	if err != nil {
		return nil, fmt.Errorf("read XCI root partition: %w", err)
	}
	info.Partitions = root.Entries
	info.RootOffset = base + int64(rootAddr)
	info.RootHeaderSize = int64(root.HeaderSize)

	fsEnd, err := root.DataEnd()
	if err != nil {
		return nil, err
	}
	if fsEnd > math.MaxInt64-rootAddr {
		return nil, errors.New("XCI partition end overflows")
	}
	fsEndAbs := base + int64(rootAddr+fsEnd)
	if fsEndAbs > size {
		// Some dump tools cut the last few padding bytes: the declared
		// partition size then runs a little past the file although every file
		// inside is complete. Accept that, but never a file that lost data.
		realEnd, ok := filesEnd(r, info.RootOffset, info.RootHeaderSize, info.Partitions, size)
		if !ok {
			return nil, fmt.Errorf("XCI is truncated: partitions end at %d but the file is %d bytes", fsEndAbs, size)
		}
		fsEndAbs = realEnd
	}

	headerEnd := base + (int64(info.ValidDataEnd)+1)*PageSize
	if headerEnd < base {
		return nil, errors.New("XCI valid data end overflows")
	}
	trimmed := alignUp(fsEndAbs, PageSize)
	if headerEnd > trimmed {
		trimmed = headerEnd
	}
	if trimmed > size {
		// A dump that is already cut shorter than the header claims: never grow.
		trimmed = size
	}
	info.TrimmedSize = trimmed
	return info, nil
}

// filesEnd returns the end of the last file inside the root partitions and
// whether all of those files lie within size. Partitions that are not HFS0
// themselves cannot be checked, so they count as not fitting.
func filesEnd(r io.ReaderAt, rootOffset, rootHeaderSize int64, parts []Hfs0Entry, size int64) (int64, bool) {
	end := rootOffset + rootHeaderSize
	for _, p := range parts {
		if p.Offset > math.MaxInt64-uint64(rootOffset+rootHeaderSize) {
			return 0, false
		}
		start := rootOffset + rootHeaderSize + int64(p.Offset)
		if p.Size == 0 {
			continue
		}
		if start >= size {
			return 0, false
		}
		inner, err := ReadHfs0(r, start)
		if err != nil {
			return 0, false
		}
		dataEnd, err := inner.DataEnd()
		if err != nil || dataEnd > uint64(math.MaxInt64-start) {
			return 0, false
		}
		if e := start + int64(dataEnd); e > end {
			end = e
		}
	}
	if end > size {
		return 0, false
	}
	return end, true
}

// PartitionOffset returns the absolute file offset of the named root
// partition (for example "secure") and its size.
func (i *Info) PartitionOffset(name string) (offset int64, size uint64, err error) {
	for _, p := range i.Partitions {
		if p.Name != name {
			continue
		}
		if p.Offset > math.MaxInt64-uint64(i.RootOffset+i.RootHeaderSize) {
			return 0, 0, fmt.Errorf("XCI %s partition offset overflows", name)
		}
		return i.RootOffset + i.RootHeaderSize + int64(p.Offset), p.Size, nil
	}
	return 0, 0, fmt.Errorf("XCI has no %s partition", name)
}

func detectBase(r io.ReaderAt, size int64) (int64, error) {
	magic := make([]byte, 4)
	if size >= headerMagicOffset+4 {
		if err := readFull(r, magic, headerMagicOffset); err == nil && string(magic) == "HEAD" {
			return 0, nil
		}
	}
	if size >= keyAreaSize+headerMagicOffset+4 {
		if err := readFull(r, magic, keyAreaSize+headerMagicOffset); err == nil && string(magic) == "HEAD" {
			return keyAreaSize, nil
		}
	}
	return 0, errors.New("not an XCI file: missing 'HEAD' header magic")
}

func alignUp(v, a int64) int64 { return (v + a - 1) / a * a }

// TrimOptions controls Trim.
type TrimOptions struct {
	// DryRun reports what would happen without modifying the file.
	DryRun bool
	// Force trims even when the tail contains non-0xFF bytes.
	Force bool
}

// TrimResult reports the outcome of a trim.
type TrimResult struct {
	OldSize, NewSize int64
	// Changed is true when the file was (or, in a dry run, would be) truncated.
	Changed bool
}

// Trim truncates the XCI at path to its trimmed size. Unless Force is set, it
// first verifies that every byte being removed is 0xFF padding, so a file with
// real data past the expected end is left alone.
func Trim(path string, opts TrimOptions) (TrimResult, error) {
	flag := os.O_RDWR
	if opts.DryRun {
		flag = os.O_RDONLY
	}
	f, err := os.OpenFile(path, flag, 0)
	if err != nil {
		return TrimResult{}, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return TrimResult{}, err
	}
	info, err := Inspect(f, st.Size())
	if err != nil {
		return TrimResult{}, fmt.Errorf("%s: %w", path, err)
	}
	res := TrimResult{OldSize: info.FileSize, NewSize: info.TrimmedSize}
	if info.IsTrimmed() {
		res.NewSize = res.OldSize
		return res, nil
	}
	if !opts.Force {
		if err := verifyPadding(f, info.TrimmedSize, info.FileSize); err != nil {
			return TrimResult{}, fmt.Errorf("%s: %w", path, err)
		}
	}
	res.Changed = true
	if opts.DryRun {
		return res, nil
	}
	if err := f.Truncate(info.TrimmedSize); err != nil {
		return TrimResult{}, fmt.Errorf("truncate %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		return TrimResult{}, fmt.Errorf("sync %s: %w", path, err)
	}
	return res, nil
}

// verifyPadding checks that [from, to) is entirely 0xFF.
func verifyPadding(r io.ReaderAt, from, to int64) error {
	buf := make([]byte, 1<<20)
	for off := from; off < to; {
		n := int64(len(buf))
		if to-off < n {
			n = to - off
		}
		if err := readFull(r, buf[:n], off); err != nil {
			return err
		}
		for i, b := range buf[:n] {
			if b != 0xFF {
				return fmt.Errorf("refusing to trim: non-padding byte 0x%02X at offset %d", b, off+int64(i))
			}
		}
		off += n
	}
	return nil
}
