package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/trembon/switch-library-manager/backend/pipeline"
)

// StagingPrefix starts the name of the temporary folder the extract phase
// writes an archive's files into (inside the archive's own folder) before it
// moves them beside the archive. Scans, archive searches and the
// already-present index ignore everything inside such a folder.
const StagingPrefix = ".slm-extract-"

// ExtractOptions configures the extract phase of an inbox run.
type ExtractOptions struct {
	// Inbox lists the folders whose archives are extracted (an inbox run
	// passes its one inbox folder).
	Inbox []string
	// Known lists the folders whose Switch files count as already present
	// (an inbox run passes [library folder, inbox]). An archive whose Switch
	// files all exist there under the same name and size is not extracted.
	// Nil means Inbox.
	Known []string
	// Recursive also searches subfolders of the inbox (trash and staging
	// folders excluded).
	Recursive bool
	// TrashFolder is the run's trash folder setting (see Options); it is
	// excluded from the search and receives leftover staging folders.
	TrashFolder string
	// DryRun reports what would be extracted without writing anything.
	DryRun bool
}

// ExtractReport is the result of the extract phase. JSON field names are a
// contract with the GUI; keep them stable.
type ExtractReport struct {
	DryRun     bool                   `json:"dry_run"`
	StartedAt  time.Time              `json:"started_at"`
	FinishedAt time.Time              `json:"finished_at"`
	Folders    []string               `json:"folders"`
	Archives   []ExtractArchiveReport `json:"archives"`
	Space      []SpaceCheck           `json:"space"`
	Summary    ExtractSummary         `json:"summary"`
	Warnings   []string               `json:"warnings"`
	Errors     []string               `json:"errors"`
}

// ExtractArchiveReport is one archive seen by the extract phase.
type ExtractArchiveReport struct {
	Path string `json:"path"`
	// Volumes lists every file of a multi-volume set (first volume first);
	// empty for a single-file archive.
	Volumes []string `json:"volumes,omitempty"`
	// Status: "planned" (dry run), "done", "skipped", "failed" or "blocked"
	// (not enough free space).
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
	// Dest is the folder the Switch files go to (the archive's own folder).
	Dest string `json:"dest,omitempty"`
	// Files are the Switch files the archive holds (names only).
	Files []string `json:"files,omitempty"`
	// Extracted are the paths written by this run.
	Extracted []string `json:"extracted,omitempty"`
	// Kept are files of the archive that already existed beside it with the
	// same name and size; they were not written again.
	Kept []string `json:"kept,omitempty"`
	// Bytes is the size of the files to extract (or extracted).
	Bytes int64 `json:"bytes"`
}

// ExtractSummary counts an extract report's archives.
type ExtractSummary struct {
	Archives int   `json:"archives"`
	Planned  int   `json:"planned"`
	Done     int   `json:"done"`
	Skipped  int   `json:"skipped"`
	Failed   int   `json:"failed"`
	Blocked  int   `json:"blocked"`
	Files    int   `json:"files"` // files extracted (or to extract)
	Bytes    int64 `json:"bytes"` // their size
}

// InStaging reports whether p lies inside an extract staging folder.
func InStaging(p string) bool {
	for _, part := range strings.FieldsFunc(filepath.ToSlash(p), func(r rune) bool { return r == '/' }) {
		if strings.HasPrefix(part, StagingPrefix) {
			return true
		}
	}
	return false
}

// Extract is the extract phase of an inbox run: it extracts the Switch files
// of every archive in the inbox beside the archive, so a following plan sees
// the real NSP/XCI files. It never moves or deletes the archives or any
// existing file:
//
//   - an archive whose Switch files all exist (same name and size) under the
//     Known folders is skipped, so running the phase again extracts nothing
//     twice;
//   - a file that exists beside the archive with another size stops that
//     archive (nothing is written, nothing is overwritten);
//   - each archive is extracted into a fresh staging folder
//     (<archive folder>/.slm-extract-*) and only moved beside the archive when
//     the whole archive extracted cleanly; a failure removes the staging
//     folder (it only ever holds this run's partial output), so the inbox is
//     left as it was;
//   - free space is checked before each archive (size of the files to write
//     plus a 64 MiB margin);
//   - cancelling the context stops before the next archive (an archive that
//     is being extracted finishes);
//   - staging folders left behind by an interrupted earlier run (a killed
//     process) are moved to the trash folder, unless DryRun is set.
//
// It returns an error only when nothing could be examined (no inbox, missing
// collaborators); problems with single archives are in the report.
func Extract(ctx context.Context, opts ExtractOptions, deps Deps) (*ExtractReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if deps.Unpack == nil || deps.ListArchive == nil {
		return nil, errors.New("extract: no archive reader")
	}
	inbox := cleanFolders(opts.Inbox)
	if len(inbox) == 0 {
		return nil, errors.New("extract: no inbox folder")
	}
	for _, f := range inbox {
		if err := isDir(f); err != nil {
			return nil, fmt.Errorf("extract: inbox folder %w", err)
		}
	}
	if err := ValidateTrashFolder(opts.TrashFolder); err != nil {
		return nil, fmt.Errorf("extract: %w", err)
	}
	known := cleanFolders(opts.Known)
	if len(known) == 0 {
		known = inbox
	}
	if deps.FreeSpace == nil {
		deps.FreeSpace = FreeSpace
	}
	if deps.SameVolume == nil {
		deps.SameVolume = SameVolume
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	progress := func(done, total int, msg string) {
		if deps.Progress != nil {
			deps.Progress("extract", done, total, msg)
		}
	}
	// Trash folders are resolved against every folder of the run, so an
	// inbox trash is <inbox>/_to_delete as in Run.
	roots := cleanFolders(append(append([]string{}, known...), inbox...))
	exclude := func(p string) bool { return InTrash(p, roots, opts.TrashFolder) || InStaging(p) }

	r := &ExtractReport{DryRun: opts.DryRun, StartedAt: deps.Now(), Folders: inbox,
		Archives: []ExtractArchiveReport{}, Space: []SpaceCheck{}, Warnings: []string{}, Errors: []string{}}
	defer func() { r.FinishedAt = deps.Now() }()

	settleStaleStaging(r, inbox, roots, opts, deps)

	progress(0, 0, "looking for archives")
	archives, warns := FindArchives(inbox, opts.Recursive, exclude)
	r.Warnings = append(r.Warnings, warns...)
	var idx map[string]bool
	if len(archives) > 0 {
		idx = indexSwitchFiles(known, opts.Recursive, exclude)
	}

	needed := map[string]int64{}
	free := map[string]int64{}
	var dirs []string
	for i, a := range archives {
		ar := ExtractArchiveReport{Path: a, Dest: filepath.Dir(a)}
		if vols := volumeFiles(a); len(vols) > 1 {
			ar.Volumes = vols
		}
		if err := ctx.Err(); err != nil {
			ar.Status, ar.Reason = StatusSkipped, "cancelled: "+err.Error()
			r.Archives = append(r.Archives, ar)
			continue
		}
		progress(i+1, len(archives), filepath.Base(a))
		if !examineArchive(&ar, a, idx, deps) {
			r.Archives = append(r.Archives, ar)
			continue
		}

		// Free space: the dry run adds up per folder; a real run asks the
		// disk right before each archive (earlier archives used space).
		dir := ar.Dest
		if _, seen := needed[dir]; !seen {
			dirs = append(dirs, dir)
			free[dir] = -1
			if f, err := deps.FreeSpace(dir); err == nil {
				free[dir] = int64(f)
			}
		}
		avail := free[dir]
		if !opts.DryRun {
			avail = -1
			if f, err := deps.FreeSpace(dir); err == nil {
				avail = int64(f)
			}
		} else if avail >= 0 {
			avail -= needed[dir]
		}
		if avail >= 0 && ar.Bytes+spaceMargin > avail {
			ar.Status = StatusBlocked
			ar.Reason = fmt.Sprintf("not enough free space in %s (needs about %s plus a 64 MiB margin, %s free)", dir, humanBytes(ar.Bytes), humanBytes(maxInt64(avail, 0)))
			r.Archives = append(r.Archives, ar)
			continue
		}
		needed[dir] += ar.Bytes

		if opts.DryRun {
			ar.Status = StatusPlanned
			r.Archives = append(r.Archives, ar)
			continue
		}
		extractOne(&ar, a, deps)
		r.Archives = append(r.Archives, ar)
	}

	for _, dir := range dirs {
		c := SpaceCheck{Dir: dir, Needed: needed[dir], OK: true}
		if free[dir] >= 0 {
			c.Known, c.Free = true, free[dir]
			c.OK = c.Needed+spaceMargin <= c.Free
		}
		r.Space = append(r.Space, c)
	}
	r.Summary = summariseExtract(r.Archives)
	progress(1, 1, "extract complete")
	return r, nil
}

// examineArchive lists an archive and decides whether it needs extracting.
// It returns true when it does; otherwise it fills in the skip or failure.
func examineArchive(ar *ExtractArchiveReport, a string, idx map[string]bool, deps Deps) bool {
	if st, err := os.Stat(a); err == nil && st.Size() == 0 {
		ar.Status, ar.Reason = StatusSkipped, "empty file (0 bytes); not an archive"
		return false
	}
	entries, err := deps.ListArchive(a)
	if err != nil {
		if notAnArchive(err) {
			ar.Status, ar.Reason = StatusSkipped, "not a readable archive ("+err.Error()+")"
		} else {
			ar.Status, ar.Error = StatusFailed, err.Error()
		}
		return false
	}
	for _, e := range entries {
		ar.Files = append(ar.Files, e.Name)
	}
	if len(entries) == 0 {
		ar.Status, ar.Reason = StatusSkipped, "no NSP/XCI/NSZ/XCZ files inside (nothing to extract)"
		return false
	}
	if archiveCovered(entries, idx) {
		ar.Status = StatusSkipped
		ar.Reason = fmt.Sprintf("already extracted or already in the library (%d file(s) with the same name and size)", len(entries))
		return false
	}
	seen := map[string]bool{}
	for _, e := range entries {
		k := strings.ToLower(e.Name)
		if seen[k] {
			ar.Status, ar.Error = StatusFailed, fmt.Sprintf("archive contains two files named %q", e.Name)
			return false
		}
		seen[k] = true
		dest := filepath.Join(ar.Dest, e.Name)
		st, err := os.Lstat(dest)
		switch {
		case errors.Is(err, os.ErrNotExist):
			if e.Size > 0 {
				ar.Bytes += e.Size
			}
		case err != nil:
			ar.Status, ar.Error = StatusFailed, "cannot check "+dest+": "+err.Error()
			return false
		case st.Mode().IsRegular() && e.Size >= 0 && st.Size() == e.Size:
			ar.Kept = append(ar.Kept, dest)
		default:
			ar.Status = StatusFailed
			ar.Error = fmt.Sprintf("%s already exists with a different size or type; move or rename it first (nothing was overwritten)", dest)
			return false
		}
	}
	return true
}

// extractOne extracts one archive through a staging folder beside it.
func extractOne(ar *ExtractArchiveReport, archive string, deps Deps) {
	staging, err := os.MkdirTemp(ar.Dest, StagingPrefix+"*")
	if err != nil {
		ar.Status, ar.Error = StatusFailed, "cannot create a staging folder: "+err.Error()
		return
	}
	// The staging folder only ever holds this run's own output.
	defer func() {
		if err := os.RemoveAll(staging); err != nil && ar.Error == "" {
			ar.Error = "staging folder " + staging + " could not be removed: " + err.Error()
		}
	}()
	written, err := deps.Unpack(archive, staging)
	if err != nil {
		ar.Status, ar.Error = StatusFailed, err.Error()
		return
	}
	kept := map[string]bool{}
	for _, k := range ar.Kept {
		kept[pathKey(k)] = true
	}
	var moved [][2]string
	rollback := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			_ = os.Rename(moved[i][1], moved[i][0])
		}
	}
	var bytes int64
	for _, src := range written {
		if !within(src, staging) {
			rollback()
			ar.Status, ar.Error = StatusFailed, "the unpacker wrote outside the staging folder: "+src
			return
		}
		dest := filepath.Join(ar.Dest, filepath.Base(src))
		if kept[pathKey(dest)] {
			continue // the same file is already there
		}
		if _, err := os.Lstat(dest); err == nil {
			rollback()
			ar.Status, ar.Error = StatusFailed, dest+" appeared while extracting; nothing was overwritten"
			return
		}
		if err := os.Rename(src, dest); err != nil {
			rollback()
			ar.Status, ar.Error = StatusFailed, "moving the extracted file into place failed: "+err.Error()
			return
		}
		moved = append(moved, [2]string{src, dest})
		if st, err := os.Stat(dest); err == nil {
			bytes += st.Size()
		}
	}
	for _, m := range moved {
		ar.Extracted = append(ar.Extracted, m[1])
	}
	ar.Bytes = bytes
	ar.Status = StatusDone
	if len(ar.Extracted) == 0 {
		ar.Reason = "every file was already beside the archive"
	}
}

// settleStaleStaging moves staging folders left by an interrupted run to the
// trash folder (a dry run only reports them).
func settleStaleStaging(r *ExtractReport, inbox, roots []string, opts ExtractOptions, deps Deps) {
	for _, root := range inbox {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() && p != root {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.IsDir() || p == root {
				return nil
			}
			if InTrash(p, roots, opts.TrashFolder) {
				return filepath.SkipDir
			}
			if !strings.HasPrefix(d.Name(), StagingPrefix) {
				if !opts.Recursive {
					return filepath.SkipDir
				}
				return nil
			}
			if opts.DryRun {
				r.Warnings = append(r.Warnings, "leftover staging folder from an interrupted extract: "+p+" (moved to the trash folder by the next extract)")
				return filepath.SkipDir
			}
			trash := TrashDirFor(p, roots, opts.TrashFolder)
			if !deps.SameVolume(p, existingAncestor(trash)) {
				r.Warnings = append(r.Warnings, "leftover staging folder kept (trash folder on another drive): "+p)
				return filepath.SkipDir
			}
			out := pipeline.Execute(pipeline.Plan{Actions: []pipeline.Action{{ID: 1, Kind: pipeline.ActionTrash,
				Sources: []string{p}, Reason: "leftover extract staging folder"}}}, pipeline.ExecOptions{TrashDir: trash})
			if len(out) == 1 && out[0].Err != nil {
				r.Warnings = append(r.Warnings, "leftover staging folder could not be moved to the trash folder: "+out[0].Err.Error())
			} else if len(out) == 1 {
				r.Warnings = append(r.Warnings, "leftover staging folder from an interrupted extract moved to "+out[0].Moved[p])
			}
			return filepath.SkipDir
		})
	}
}

func summariseExtract(archives []ExtractArchiveReport) ExtractSummary {
	s := ExtractSummary{Archives: len(archives)}
	for _, a := range archives {
		switch a.Status {
		case StatusPlanned:
			s.Planned++
			s.Files += len(a.Files) - len(a.Kept)
			s.Bytes += a.Bytes
		case StatusDone:
			s.Done++
			s.Files += len(a.Extracted)
			s.Bytes += a.Bytes
		case StatusSkipped:
			s.Skipped++
		case StatusFailed:
			s.Failed++
		case StatusBlocked:
			s.Blocked++
		}
	}
	return s
}

func cleanFolders(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, f := range in {
		if strings.TrimSpace(f) == "" {
			continue
		}
		f = filepath.Clean(f)
		if k := pathKey(f); !seen[k] {
			seen[k] = true
			out = append(out, f)
		}
	}
	return out
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// ValidateInboxFolders checks the two folders of an inbox run: both set,
// absolute, and neither the same as nor inside the other (a library scan
// would otherwise see the inbox twice, and the inbox's trash would sit in
// the library).
func ValidateInboxFolders(libraryFolder, inbox string) error {
	libraryFolder, inbox = strings.TrimSpace(libraryFolder), strings.TrimSpace(inbox)
	if inbox == "" {
		return errors.New("no inbox folder set")
	}
	if libraryFolder == "" {
		return errors.New("an inbox run needs a library folder (the XCI library that receives the merged XCIs)")
	}
	if !filepath.IsAbs(inbox) {
		return errors.New("inbox folder must be an absolute path: " + inbox)
	}
	if !filepath.IsAbs(libraryFolder) {
		return errors.New("library folder must be an absolute path: " + libraryFolder)
	}
	if within(inbox, libraryFolder) || within(libraryFolder, inbox) {
		return errors.New("inbox and library folder must be separate folders (neither inside the other)")
	}
	return nil
}
