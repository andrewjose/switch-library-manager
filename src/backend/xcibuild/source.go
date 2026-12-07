package xcibuild

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/trembon/switch-library-manager/backend/xcitool"
)

// sourceKind tells how a source file is read.
type sourceKind int

const (
	sourceNSP sourceKind = iota
	sourceXCI
)

// kindOf picks the reader for a source by its extension. Compressed
// containers are refused: the builder copies NCAs, it does not decompress.
func kindOf(path string) (sourceKind, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".xci":
		return sourceXCI, nil
	case ".xcz":
		return 0, fmt.Errorf("%s: XCZ is compressed; decompress it to XCI first", path)
	case ".nsz":
		return 0, fmt.Errorf("%s: NSZ is compressed; decompress it to NSP first", path)
	}
	return sourceNSP, nil
}

// readXciSecure lists the files of an XCI's secure partition, with offsets
// absolute in the XCI. The card header, the optional 0x1000-byte key-area
// prefix and trimmed/untrimmed files are handled by xcitool.Inspect.
func readXciSecure(r io.ReaderAt, size int64) ([]pfsEntry, error) {
	info, err := xcitool.Inspect(r, size)
	if err != nil {
		return nil, err
	}
	start, partSize, err := info.PartitionOffset("secure")
	if err != nil {
		return nil, err
	}
	h, err := xcitool.ReadHfs0(r, start)
	if err != nil {
		return nil, fmt.Errorf("read secure partition: %w", err)
	}
	if h.HeaderSize > partSize {
		return nil, errors.New("secure partition header is larger than the partition")
	}
	dataStart := start + int64(h.HeaderSize)
	avail := partSize - h.HeaderSize
	if fileAvail := uint64(size - dataStart); fileAvail < avail {
		avail = fileAvail
	}
	out := make([]pfsEntry, 0, len(h.Entries))
	for _, e := range h.Entries {
		if e.Offset > avail || e.Size > avail-e.Offset {
			return nil, fmt.Errorf("secure partition entry %q lies outside the partition", e.Name)
		}
		out = append(out, pfsEntry{Name: e.Name, Offset: dataStart + int64(e.Offset), Size: int64(e.Size)})
	}
	return out, nil
}
