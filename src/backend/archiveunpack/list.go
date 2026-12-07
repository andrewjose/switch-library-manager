package archiveunpack

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/bodgit/sevenzip"
)

// Entry is one Switch file (.nsp/.nsz/.xci/.xcz) stored in an archive.
type Entry struct {
	Name string // base name, as Unpack would write it
	Size int64  // uncompressed size; -1 when the archive does not say
}

// List returns the Switch files in archivePath without extracting anything,
// using the same rules as Unpack (directories, links and non-Switch entries
// are left out). It reads headers only. Password-protected archives return
// ErrEncrypted and unsupported volumes ErrMultiVolume, as Unpack does.
func List(archivePath string) ([]Entry, error) {
	ext := strings.ToLower(filepath.Ext(archivePath))
	if multiVolume.MatchString(archivePath) && ext != ".zip" && !isFirstVolume(archivePath) {
		return nil, fmt.Errorf("%w: %s", ErrMultiVolume, filepath.Base(archivePath))
	}
	switch ext {
	case ".zip":
		return listZip(archivePath)
	case ".rar":
		return listRar(archivePath)
	case ".7z":
		return list7z(archivePath)
	}
	return nil, fmt.Errorf("%w: %s", ErrUnsupportedFormat, filepath.Ext(archivePath))
}

// listEntry applies the entry rules shared with the planner.
func listEntry(name string, size int64, skip bool) (Entry, bool) {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	if skip || !switchExtensions[strings.ToLower(filepath.Ext(base))] || !safeBase(base) {
		return Entry{}, false
	}
	return Entry{Name: base, Size: size}, true
}

func listZip(archivePath string) ([]Entry, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", archivePath, err)
	}
	defer zr.Close()
	var out []Entry
	for _, f := range zr.File {
		size := int64(f.UncompressedSize64)
		if f.UncompressedSize64 > uint64(1<<62) {
			size = -1
		}
		e, ok := listEntry(f.Name, size, f.FileInfo().IsDir() || f.Mode()&os.ModeSymlink != 0)
		if !ok {
			continue
		}
		if f.Flags&0x1 != 0 {
			return nil, fmt.Errorf("%w: %s", ErrEncrypted, f.Name)
		}
		out = append(out, e)
	}
	return out, nil
}

func listRar(archivePath string) ([]Entry, error) {
	rc, err := openRar(archivePath)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	var out []Entry
	for {
		h, err := rc.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, rarErr(archivePath, err)
		}
		size := h.UnPackedSize
		if h.UnKnownSize {
			size = -1
		}
		e, ok := listEntry(h.Name, size, h.IsDir || h.LinkType != 0)
		if !ok {
			continue
		}
		if h.Encrypted || h.HeaderEncrypted {
			return nil, fmt.Errorf("%w: %s", ErrEncrypted, h.Name)
		}
		out = append(out, e)
	}
}

func list7z(archivePath string) ([]Entry, error) {
	zr, err := sevenzip.OpenReader(archivePath)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", archivePath, sevenErr(filepath.Base(archivePath), err))
	}
	defer zr.Close()
	var out []Entry
	for _, f := range zr.File {
		fi := f.FileInfo()
		size := int64(f.UncompressedSize)
		if f.UncompressedSize > uint64(1<<62) {
			size = -1
		}
		if e, ok := listEntry(f.Name, size, fi.IsDir() || fi.Mode()&os.ModeSymlink != 0); ok {
			out = append(out, e)
		}
	}
	return out, nil
}
