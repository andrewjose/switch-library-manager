package archiveunpack

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/bodgit/sevenzip"
)

// sevenErr maps reader errors to this package's sentinel errors.
func sevenErr(name string, err error) error {
	var re *sevenzip.ReadError
	if errors.As(err, &re) && re.Encrypted {
		return fmt.Errorf("%w: %s", ErrEncrypted, name)
	}
	return err
}

func unpack7z(archivePath, destDir string) (Result, error) {
	var res Result
	zr, err := sevenzip.OpenReader(archivePath)
	if err != nil {
		return res, fmt.Errorf("open %s: %w", archivePath, sevenErr(filepath.Base(archivePath), err))
	}
	defer zr.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return res, err
	}

	p := newPlanner(destDir, &res)
	for i, f := range zr.File {
		fi := f.FileInfo()
		size := int64(f.UncompressedSize)
		if f.UncompressedSize > uint64(1<<62) {
			size = -1
		}
		if err := p.add(i, f.Name, size, fi.IsDir() || fi.Mode()&os.ModeSymlink != 0); err != nil {
			return res, err
		}
	}

	for _, j := range p.jobs {
		f := zr.File[j.index]
		if err := extract7zFile(f, j.dest, j.size); err != nil {
			return res, fmt.Errorf("extract %s: %w", f.Name, sevenErr(filepath.Base(archivePath), err))
		}
		res.Extracted = append(res.Extracted, j.dest)
	}
	return res, nil
}

func extract7zFile(f *sevenzip.File, dest string, size int64) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return writeEntry(dest, rc, size)
}
