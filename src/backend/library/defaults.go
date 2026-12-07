package library

import (
	"os"

	"github.com/trembon/switch-library-manager/backend/archiveunpack"
	"github.com/trembon/switch-library-manager/backend/xcitool"
)

// InspectXCI is the default Inspector: it reads the XCI header with
// xcitool.Inspect and returns the bytes a trim would remove.
func InspectXCI(path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	info, err := xcitool.Inspect(f, st.Size())
	if err != nil {
		return 0, err
	}
	return info.Savings(), nil
}

// UnpackArchive is the default unpacker (archiveunpack.Unpack).
func UnpackArchive(archive, destDir string) ([]string, error) {
	res, err := archiveunpack.Unpack(archive, destDir)
	return res.Extracted, err
}

// ListArchive is the default archive lister (archiveunpack.List).
func ListArchive(archive string) ([]ArchiveEntry, error) {
	entries, err := archiveunpack.List(archive)
	if err != nil {
		return nil, err
	}
	out := make([]ArchiveEntry, len(entries))
	for i, e := range entries {
		out[i] = ArchiveEntry{Name: e.Name, Size: e.Size}
	}
	return out, nil
}
