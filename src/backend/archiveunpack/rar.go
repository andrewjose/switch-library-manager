package archiveunpack

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/nwaples/rardecode/v2"
)

// singleFile is an fs.FS exposing exactly one file. The RAR reader opens
// follow-on volumes through its FS; with this one a multi-volume archive
// fails with fs.ErrNotExist instead of silently reading sibling files.
type singleFile struct {
	name string // base name
	path string // real path
}

func (s singleFile) Open(name string) (fs.File, error) {
	if name != s.name {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return os.Open(s.path)
}

func openRar(archivePath string) (*rardecode.ReadCloser, error) {
	base := filepath.Base(archivePath)
	rc, err := rardecode.OpenReader(base, rardecode.FileSystem(singleFile{base, archivePath}))
	if err != nil {
		return nil, rarErr(archivePath, err)
	}
	return rc, nil
}

// rarErr maps reader errors to this package's sentinel errors.
func rarErr(archivePath string, err error) error {
	switch {
	case errors.Is(err, rardecode.ErrArchiveEncrypted),
		errors.Is(err, rardecode.ErrArchivedFileEncrypted),
		errors.Is(err, rardecode.ErrBadPassword):
		return fmt.Errorf("%w: %s", ErrEncrypted, filepath.Base(archivePath))
	case errors.Is(err, rardecode.ErrMultiVolume), errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %s", ErrMultiVolume, filepath.Base(archivePath))
	}
	return fmt.Errorf("read %s: %w", archivePath, err)
}

func unpackRar(archivePath, destDir string) (Result, error) {
	var res Result
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return res, err
	}

	// Pass 1: headers only (Next skips file data), so collisions abort early.
	rc, err := openRar(archivePath)
	if err != nil {
		return res, err
	}
	p := newPlanner(destDir, &res)
	for i := 0; ; i++ {
		h, err := rc.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			rc.Close()
			return res, rarErr(archivePath, err)
		}
		isSwitch := switchExtensions[strings.ToLower(filepath.Ext(h.Name))]
		if isSwitch && !h.IsDir && (h.Encrypted || h.HeaderEncrypted) {
			rc.Close()
			return res, fmt.Errorf("%w: %s", ErrEncrypted, h.Name)
		}
		size := h.UnPackedSize
		if h.UnKnownSize {
			size = -1
		}
		if err := p.add(i, h.Name, size, h.IsDir || h.LinkType != 0); err != nil {
			rc.Close()
			return res, err
		}
	}
	if err := rc.Close(); err != nil {
		return res, err
	}
	if len(p.jobs) == 0 {
		return res, nil
	}

	// Pass 2: extract the planned entries in archive order (required for solid archives).
	rc, err = openRar(archivePath)
	if err != nil {
		return res, err
	}
	defer rc.Close()
	next := 0
	for i := 0; next < len(p.jobs); i++ {
		if _, err := rc.Next(); err != nil {
			return res, rarErr(archivePath, err)
		}
		if i != p.jobs[next].index {
			continue
		}
		j := p.jobs[next]
		next++
		if err := writeEntry(j.dest, rc, j.size); err != nil {
			return res, fmt.Errorf("extract %s: %w", j.name, rarErr(archivePath, err))
		}
		res.Extracted = append(res.Extracted, j.dest)
	}
	return res, nil
}
