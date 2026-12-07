// Package archiveunpack extracts Switch content (NSP/NSZ/XCI/XCZ) from
// downloaded archives into a destination folder.
//
// Archive contents are untrusted: entries are flattened to their base name (so
// path traversal is impossible), only known Switch extensions are extracted,
// existing files are never overwritten, and each file is written to a ".part"
// file and renamed only after its size matches the archive's declaration.
package archiveunpack

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ErrUnsupportedFormat is returned for archive types without a reader yet.
var ErrUnsupportedFormat = errors.New("unsupported archive format")

var switchExtensions = map[string]bool{".nsp": true, ".nsz": true, ".xci": true, ".xcz": true}

// IsArchive reports whether the file name looks like an archive this package
// knows about (including formats it cannot read yet, so callers can report them).
func IsArchive(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".zip", ".rar", ".7z":
		return true
	}
	return false
}

// Result lists what an extraction did.
type Result struct {
	Extracted []string // absolute paths of files written
	Skipped   []string // archive entries ignored (non-Switch files, directories)
}

// Unpack extracts the Switch files in archivePath into destDir.
func Unpack(archivePath, destDir string) (Result, error) {
	switch strings.ToLower(filepath.Ext(archivePath)) {
	case ".zip":
		return unpackZip(archivePath, destDir)
	case ".rar", ".7z":
		return Result{}, fmt.Errorf("%w: %s", ErrUnsupportedFormat, filepath.Ext(archivePath))
	}
	return Result{}, fmt.Errorf("%w: %s", ErrUnsupportedFormat, filepath.Ext(archivePath))
}

func unpackZip(archivePath, destDir string) (Result, error) {
	var res Result
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return res, fmt.Errorf("open %s: %w", archivePath, err)
	}
	defer zr.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return res, err
	}

	// Plan first so a collision aborts before anything is written.
	type job struct {
		f    *zip.File
		dest string
	}
	var jobs []job
	seen := map[string]bool{}
	for _, f := range zr.File {
		name := path.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if f.FileInfo().IsDir() || !switchExtensions[strings.ToLower(filepath.Ext(name))] || name == "." || name == "/" {
			res.Skipped = append(res.Skipped, f.Name)
			continue
		}
		dest := filepath.Join(destDir, name)
		key := strings.ToLower(dest)
		if seen[key] {
			return res, fmt.Errorf("archive contains two entries named %q", name)
		}
		seen[key] = true
		if _, err := os.Lstat(dest); err == nil {
			return res, fmt.Errorf("refusing to overwrite existing file %s", dest)
		} else if !errors.Is(err, os.ErrNotExist) {
			return res, err
		}
		jobs = append(jobs, job{f, dest})
	}

	for _, j := range jobs {
		if err := extractZipFile(j.f, j.dest); err != nil {
			return res, fmt.Errorf("extract %s: %w", j.f.Name, err)
		}
		res.Extracted = append(res.Extracted, j.dest)
	}
	return res, nil
}

func extractZipFile(f *zip.File, dest string) (err error) {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	part := dest + ".part"
	out, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			out.Close()
			os.Remove(part)
		}
	}()

	want := int64(f.UncompressedSize64)
	// Copy at most declared+1 bytes: a lying header cannot expand without bound.
	n, err := io.Copy(out, io.LimitReader(rc, want+1))
	if err != nil {
		return err
	}
	if n != want {
		return fmt.Errorf("size mismatch: archive declares %d bytes, read %d", want, n)
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	return os.Rename(part, dest)
}
