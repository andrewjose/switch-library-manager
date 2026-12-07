// Package archiveunpack extracts Switch content (NSP/NSZ/XCI/XCZ) from
// downloaded .zip, .rar and .7z archives into a destination folder.
//
// Archive contents are untrusted: entries are flattened to their base name (so
// path traversal is impossible), only known Switch extensions are extracted,
// existing files are never overwritten, symbolic links are ignored, and each
// file is written to a ".part" file and renamed only after its size matches the
// archive's declaration (and the format's own checksum, where it has one).
// Everything is pure Go: no cgo, no external programs, no network.
package archiveunpack

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// ErrUnsupportedFormat is returned for file types that are not archives
	// this package can read.
	ErrUnsupportedFormat = errors.New("unsupported archive format")
	// ErrEncrypted is returned when the archive (or a Switch file inside it) is
	// password protected. Passwords are not supported.
	ErrEncrypted = errors.New("archive is password protected")
	// ErrMultiVolume is returned for split archives that cannot be read as a
	// complete set: .7z.001 sets, a continuation volume given on its own, or a
	// RAR set (name.part1.rar, name.rar + name.r00) with a volume missing from
	// the folder. Complete RAR sets are read normally.
	ErrMultiVolume = errors.New("multi-volume archive cannot be read (only RAR sets with every volume in the same folder are supported)")
	// ErrTooLarge is returned when an archive declares an implausible size or
	// entry count.
	ErrTooLarge = errors.New("archive declares an implausible size")
)

// Sanity limits against hostile archives. They are variables so tests (and, if
// ever needed, callers) can adjust them.
var (
	// MaxEntrySize is the largest single file that will be extracted. XCI
	// files are at most 32 GiB for retail cards; 256 GiB leaves ample slack.
	MaxEntrySize int64 = 256 << 30
	// MaxEntries is the largest number of entries an archive may list.
	MaxEntries = 200000
)

var switchExtensions = map[string]bool{".nsp": true, ".nsz": true, ".xci": true, ".xcz": true}

// multiVolume matches the file names of split-archive volumes:
// name.7z.001, name.part2.rar, name.r00 (old-style RAR continuation).
var multiVolume = regexp.MustCompile(`(?i)(\.7z\.\d{3}|\.part0*\d+\.rar|\.r\d{2})$`)

// IsArchive reports whether the file name looks like an archive this package
// can read (or recognises as an unsupported split volume, so callers can
// report it instead of ignoring it).
func IsArchive(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".zip", ".rar", ".7z":
		return true
	}
	return multiVolume.MatchString(name)
}

// Result lists what an extraction did.
type Result struct {
	Extracted []string // absolute paths of files written
	Skipped   []string // archive entries ignored (non-Switch files, directories, links)
}

// Unpack extracts the Switch files in archivePath into destDir. Nothing is
// written when two entries collide or a destination already exists.
func Unpack(archivePath, destDir string) (Result, error) {
	ext := strings.ToLower(filepath.Ext(archivePath))
	if multiVolume.MatchString(archivePath) && ext != ".zip" {
		// part1.rar is a valid first volume, but without the rest it cannot be
		// read; the RAR reader reports that precisely, so only pre-reject the
		// volumes that can never start an archive.
		if !isFirstVolume(archivePath) {
			return Result{}, fmt.Errorf("%w: %s", ErrMultiVolume, filepath.Base(archivePath))
		}
	}
	switch ext {
	case ".zip":
		return unpackZip(archivePath, destDir)
	case ".rar":
		return unpackRar(archivePath, destDir)
	case ".7z":
		return unpack7z(archivePath, destDir)
	}
	return Result{}, fmt.Errorf("%w: %s", ErrUnsupportedFormat, filepath.Ext(archivePath))
}

var firstVolume = regexp.MustCompile(`(?i)\.part0*1\.rar$`)

func isFirstVolume(p string) bool { return firstVolume.MatchString(p) }

// job is one planned extraction: archive entry index -> destination file.
type job struct {
	index int
	name  string // entry name as stored, for messages
	dest  string
	size  int64
}

// planner turns archive entries into jobs, enforcing the naming rules shared
// by every format.
type planner struct {
	destDir string
	seen    map[string]bool
	jobs    []job
	res     *Result
	entries int
}

func newPlanner(destDir string, res *Result) *planner {
	return &planner{destDir: destDir, seen: map[string]bool{}, res: res}
}

// add considers entry number index. skip is true for directories, links and
// other non-regular entries.
func (p *planner) add(index int, name string, size int64, skip bool) error {
	p.entries++
	if p.entries > MaxEntries {
		return fmt.Errorf("%w: more than %d entries", ErrTooLarge, MaxEntries)
	}
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	if skip || !switchExtensions[strings.ToLower(filepath.Ext(base))] || !safeBase(base) {
		p.res.Skipped = append(p.res.Skipped, name)
		return nil
	}
	if size < 0 || size > MaxEntrySize {
		return fmt.Errorf("%w: %q declares %d bytes", ErrTooLarge, name, size)
	}
	dest := filepath.Join(p.destDir, base)
	key := strings.ToLower(dest)
	if p.seen[key] {
		return fmt.Errorf("archive contains two entries named %q", base)
	}
	p.seen[key] = true
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("refusing to overwrite existing file %s", dest)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	p.jobs = append(p.jobs, job{index: index, name: name, dest: dest, size: size})
	return nil
}

// safeBase rejects base names that are not plain file names on any platform.
func safeBase(b string) bool {
	return b != "" && b != "." && b != ".." && b != "/" && !strings.ContainsAny(b, "\x00:*?\"<>|")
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
	p := newPlanner(destDir, &res)
	for i, f := range zr.File {
		size := int64(f.UncompressedSize64)
		if f.UncompressedSize64 > uint64(1<<62) {
			size = -1
		}
		if f.Flags&0x1 != 0 && switchExtensions[strings.ToLower(filepath.Ext(f.Name))] {
			return res, fmt.Errorf("%w: %s", ErrEncrypted, f.Name)
		}
		if err := p.add(i, f.Name, size, f.FileInfo().IsDir() || f.Mode()&os.ModeSymlink != 0); err != nil {
			return res, err
		}
	}

	for _, j := range p.jobs {
		f := zr.File[j.index]
		if err := extractZipFile(f, j.dest); err != nil {
			return res, fmt.Errorf("extract %s: %w", f.Name, err)
		}
		res.Extracted = append(res.Extracted, j.dest)
	}
	return res, nil
}

func extractZipFile(f *zip.File, dest string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return writeEntry(dest, rc, int64(f.UncompressedSize64))
}

// writeEntry copies exactly want bytes from src to dest through a ".part"
// file, renaming only on success.
func writeEntry(dest string, src io.Reader, want int64) (err error) {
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

	// Copy at most declared+1 bytes: a lying header cannot expand without bound.
	n, err := io.Copy(out, io.LimitReader(src, want+1))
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
