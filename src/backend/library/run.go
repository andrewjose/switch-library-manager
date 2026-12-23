package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/trembon/switch-library-manager/backend/peanuts"
	"github.com/trembon/switch-library-manager/backend/pipeline"
)

// Options configures one pipeline run. The zero value with Folders set is a
// dry run that only plans.
type Options struct {
	// Folders are the scan roots (library folder first, then scan folders).
	// Ignored for an inbox run (Inbox set), which scans [LibraryFolder, Inbox].
	Folders []string
	// Inbox makes this an inbox run: new dumps, updates, DLC and archives
	// land in Inbox, LibraryFolder holds the XCI library. The run scans
	// [LibraryFolder, Inbox], writes merged XCIs to OutputFolder (default
	// LibraryFolder) and moves covered sources and settled archives to the
	// trash folder. Both must be absolute and separate (ValidateInboxFolders).
	Inbox         string
	LibraryFolder string
	// Extract runs the extract phase (see Extract) on the inbox before the
	// other stages, so the plan sees the files inside archives. It is the
	// only step that writes in a plan-mode run, and it only adds files (the
	// archives and every existing file stay). Needs Inbox.
	Extract bool
	// Recursive controls archive discovery; the scan itself uses the
	// Scanner's own setting.
	Recursive bool
	// Apply runs the plan. Without it nothing on disk changes.
	Apply bool

	Unpack  bool
	Merge   bool
	Cleanup bool
	Trim    bool

	// TrashFolder: "" or a relative name gives <scan folder>/<name>
	// (default "_to_delete"); an absolute path is used as is.
	TrashFolder string
	// OutputFolder holds merged XCIs; "" puts each beside its base NSP.
	OutputFolder string
	// Selected limits the run to the actions with these keys (ActionReport.Key);
	// nil runs every action, an empty slice runs none. Actions that wait for
	// a deselected action are deselected too.
	Selected []string
	// Only limits the run to the actions that mention this text (a game name,
	// a folder or a title ID), keeping a game's merge and its moves together.
	Only string
	// OutputName is the merged-XCI name template (see Token*).
	OutputName string

	// Peanuts is the list to cross-check against (nil = no check).
	Peanuts               *peanuts.List
	PeanutsSource         string // "remote", "cache" or "snapshot"
	PeanutsNote           string // fallback explanation, copied to the report
	PeanutsIncludeMissing bool

	// unreadableXCI is set by Run from the scan: XCIs whose header could not
	// be read. Merges that use one are blocked in preflight.
	unreadableXCI map[string]string
}

// Deps are the run's collaborators. Scanner is required; the rest have
// defaults or are optional.
type Deps struct {
	Scanner Scanner
	// Builder builds merged XCIs. Nil blocks every merge (no keys).
	Builder pipeline.Builder
	// Inspect reads XCI trim savings (default: none, so no trims).
	Inspect Inspector
	// Unpack extracts the Switch files of one archive into destDir and
	// returns the written paths. Nil disables the unpack stage.
	Unpack func(archive, destDir string) ([]string, error)
	// ListArchive reads the Switch files (name, size) an archive holds
	// without extracting. When set, an archive whose files all already
	// exist in the library under the same name and size is skipped.
	ListArchive func(archive string) ([]ArchiveEntry, error)
	// FreeSpace and SameVolume default to the platform functions.
	FreeSpace  func(dir string) (uint64, error)
	SameVolume func(a, b string) bool
	Now        func() time.Time
	// Progress, when set, receives stage updates. total may be 0.
	Progress func(stage string, done, total int, message string)
}

// Run executes the stages unpack -> scan -> plan -> preflight -> (execute ->
// rescan) and returns a report. It returns an error only when no report can
// be produced (no folders, no scanner, the first scan failed); every other
// problem is recorded in the report. Removals always move files to the trash
// folder; nothing is deleted.
func Run(ctx context.Context, opts Options, deps Deps) (*Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if deps.Scanner == nil {
		return nil, errors.New("library pipeline: no scanner")
	}
	if opts.Extract && strings.TrimSpace(opts.Inbox) == "" {
		return nil, errors.New("library pipeline: the extract phase needs an inbox folder")
	}
	scanRoots := opts.Folders
	if strings.TrimSpace(opts.Inbox) != "" {
		if err := ValidateInboxFolders(opts.LibraryFolder, opts.Inbox); err != nil {
			return nil, fmt.Errorf("library pipeline: %w", err)
		}
		opts.Inbox, opts.LibraryFolder = filepath.Clean(strings.TrimSpace(opts.Inbox)), filepath.Clean(strings.TrimSpace(opts.LibraryFolder))
		scanRoots = []string{opts.LibraryFolder, opts.Inbox}
		if strings.TrimSpace(opts.OutputFolder) == "" {
			opts.OutputFolder = opts.LibraryFolder
		}
	}
	folders := make([]string, 0, len(scanRoots))
	seen := map[string]bool{}
	for _, f := range scanRoots {
		if strings.TrimSpace(f) == "" || seen[pathKey(f)] {
			continue
		}
		seen[pathKey(f)] = true
		folders = append(folders, filepath.Clean(f))
	}
	if len(folders) == 0 {
		return nil, errors.New("library pipeline: no folder to scan")
	}
	if err := ValidateTrashFolder(opts.TrashFolder); err != nil {
		return nil, fmt.Errorf("library pipeline: %w", err)
	}
	if err := ValidateOutputName(opts.OutputName); err != nil {
		return nil, fmt.Errorf("library pipeline: %w", err)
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
	progress := func(stage string, done, total int, msg string) {
		if deps.Progress != nil {
			deps.Progress(stage, done, total, msg)
		}
	}

	r := &Report{Mode: ModePlan, StartedAt: deps.Now(), Folders: folders,
		Archives: []ArchiveReport{}, Actions: []ActionReport{}, Skipped: []SkippedFile{},
		Space: []SpaceCheck{}, Warnings: []string{}, Errors: []string{},
		Options: RunFlags{Unpack: opts.Unpack, Merge: opts.Merge, Cleanup: opts.Cleanup, Trim: opts.Trim,
			TrashFolder: opts.TrashFolder, OutputFolder: opts.OutputFolder, OutputName: opts.OutputName,
			BuilderReady: deps.Builder != nil, Inbox: opts.Inbox, LibraryFolder: opts.LibraryFolder, Extract: opts.Extract}}
	if opts.Apply {
		r.Mode = ModeApply
	}
	defer func() { r.FinishedAt = deps.Now() }()
	excluded := func(p string) bool { return InTrash(p, folders, opts.TrashFolder) || InStaging(p) }

	// 0. extract (inbox runs, on request)
	extractFailed := map[string]string{}
	extracted := map[string]bool{}
	if opts.Extract {
		er, err := Extract(ctx, ExtractOptions{Inbox: []string{opts.Inbox}, Known: folders, Recursive: opts.Recursive,
			TrashFolder: opts.TrashFolder}, deps)
		if err != nil {
			r.Errors = append(r.Errors, err.Error())
		} else {
			r.Extract = er
			for _, w := range er.Warnings {
				r.Warnings = append(r.Warnings, "extract: "+w)
			}
			for _, a := range er.Archives {
				switch a.Status {
				case StatusDone:
					extracted[pathKey(a.Path)] = true
				case StatusFailed, StatusBlocked:
					why := a.Error
					if why == "" {
						why = a.Reason
					}
					extractFailed[pathKey(a.Path)] = why
				}
			}
			if er.Summary.Failed+er.Summary.Blocked > 0 {
				r.Warnings = append(r.Warnings, fmt.Sprintf("extract: %d archive(s) could not be extracted; their contents are not in this run", er.Summary.Failed+er.Summary.Blocked))
			}
		}
	}

	// 1. unpack
	if opts.Unpack && deps.Unpack != nil {
		progress("unpack", 0, 0, "looking for archives")
		archives, errs := FindArchives(folders, opts.Recursive, excluded)
		r.Warnings = append(r.Warnings, errs...)
		var known map[string]bool
		if deps.ListArchive != nil && len(archives) > 0 {
			progress("unpack", 0, len(archives), "checking archives against the library")
			known = indexSwitchFiles(folders, opts.Recursive, excluded)
		}
		pending := 0
		for i, a := range archives {
			ar := ArchiveReport{Path: a, Status: StatusPlanned}
			if st, err := os.Stat(a); err == nil && st.Size() == 0 {
				ar.Status = StatusSkipped
				ar.Reason = "empty file (0 bytes); not an archive"
				r.Archives = append(r.Archives, ar)
				continue
			}
			if known != nil {
				// Other errors (encrypted, multi-volume, unreadable) fall
				// through so the unpack stage reports them as before; only
				// a file that is plainly not an archive is skipped here.
				entries, err := deps.ListArchive(a)
				if err != nil && notAnArchive(err) {
					ar.Status = StatusSkipped
					ar.Reason = "not a readable archive (" + err.Error() + "); not unpacked"
					r.Archives = append(r.Archives, ar)
					continue
				}
				if err == nil {
					if len(entries) == 0 {
						ar.Status = StatusSkipped
						ar.Reason = "no NSP/XCI/NSZ/XCZ files inside (nothing to unpack)"
						r.Archives = append(r.Archives, ar)
						continue
					}
					if archiveCovered(entries, known) {
						ar.Status = StatusSkipped
						ar.Reason = fmt.Sprintf("already in the library (%d file(s) with the same name and size); not unpacked", len(entries))
						if extracted[pathKey(a)] {
							ar.Reason = fmt.Sprintf("contents extracted by the extract phase (%d file(s)); not unpacked again", len(entries))
						}
						settleCoveredArchive(&ar, a, opts, folders, deps)
						r.Archives = append(r.Archives, ar)
						continue
					}
				}
			}
			if why, failed := extractFailed[pathKey(a)]; failed {
				// The extract phase already tried this archive in this run.
				ar.Status, ar.Reason = StatusSkipped, "not extracted: "+why
				r.Archives = append(r.Archives, ar)
				continue
			}
			pending++
			if opts.Apply {
				if err := ctx.Err(); err != nil {
					ar.Status, ar.Error = StatusSkipped, err.Error()
					r.Archives = append(r.Archives, ar)
					continue
				}
				progress("unpack", i+1, len(archives), filepath.Base(a))
				unpackOne(&ar, a, opts, folders, deps)
			}
			r.Archives = append(r.Archives, ar)
		}
		if !opts.Apply && pending > 0 {
			msg := fmt.Sprintf("%d archive(s) will be unpacked first by --apply; their contents are not in this plan", pending)
			if opts.Inbox != "" && !opts.Extract {
				msg += " (run the extract phase, --extract, to include them)"
			}
			r.Warnings = append(r.Warnings, msg)
		}
	}

	// 2. scan
	progress("scan", 0, 0, "scanning")
	scan, err := scanAndAdapt(deps, opts, folders)
	if err != nil {
		return nil, fmt.Errorf("library pipeline: scan: %w", err)
	}
	r.Warnings = append(r.Warnings, scan.Warnings...)
	opts.unreadableXCI = scan.UnreadableXCI
	truncated, unknown := markTruncated(scan.Skipped)
	r.Warnings = append(r.Warnings, unknown...)

	// 3. plan
	plan := pipeline.Make(scan.Files, pipeline.Options{Merge: opts.Merge, Cleanup: opts.Cleanup, Trim: opts.Trim,
		OutputName: outputNamer(scan, opts)})
	sizes := map[string]int64{}
	trims := map[string]int64{}
	for _, f := range scan.Files {
		sizes[f.Path] = f.Size
		trims[f.Path] = f.TrimSavings
	}
	r.Skipped = append(r.Skipped, scan.Skipped...)
	for _, s := range plan.Skipped {
		r.Skipped = append(r.Skipped, SkippedFile{Path: s.Path, Reason: s.Reason, Code: "plan", Stage: "plan"})
	}
	for _, a := range plan.Actions {
		ar := actionReport(a)
		switch a.Kind {
		case pipeline.ActionMerge:
			// Estimate: the sources' sizes. An existing XCI source counts
			// without its trimmable padding (the builder copies only its NCAs).
			for _, s := range a.Sources {
				ar.Bytes += sizes[s] - trims[s]
			}
		case pipeline.ActionTrim:
			ar.Bytes = trims[a.Sources[0]]
		case pipeline.ActionTrash:
			ar.TrashDir = TrashDirFor(a.Sources[0], folders, opts.TrashFolder)
		}
		r.Actions = append(r.Actions, ar)
	}

	applySelection(r.Actions, opts)
	blockTruncatedGames(r.Actions, scan.Files, truncated)

	// 4. preflight
	progress("preflight", 0, len(r.Actions), "checking destinations")
	r.Space = preflight(r.Actions, opts, deps)

	// 5. execute
	if opts.Apply {
		execute(ctx, r, plan, deps, progress)
		progress("rescan", 0, 0, "scanning again")
		after, err := scanAndAdapt(deps, opts, folders)
		if err != nil {
			r.Errors = append(r.Errors, "rescan after apply failed: "+err.Error())
		} else {
			scan = after
			markTruncated(after.Skipped)
			r.Skipped = append(r.Skipped[:0], after.Skipped...)
		}
	} else {
		for i := range r.Actions {
			if r.Actions[i].Status == "" {
				r.Actions[i].Status = StatusPlanned
			}
		}
	}

	r.Peanuts = CheckPeanuts(opts.Peanuts, opts.PeanutsSource, scan.Games, opts.PeanutsIncludeMissing)
	if r.Peanuts != nil {
		r.Peanuts.Note = opts.PeanutsNote
	}
	summarise(r, scan)
	progress("done", 1, 1, "complete")
	return r, nil
}

func scanAndAdapt(deps Deps, opts Options, folders []string) (ScanResult, error) {
	in, err := deps.Scanner.Scan(folders)
	if err != nil {
		return ScanResult{}, err
	}
	inspect := deps.Inspect
	if !opts.Trim {
		inspect = nil
	}
	return Adapt(in, AdaptOptions{Inspect: inspect, Exclude: func(p string) bool {
		return InTrash(p, folders, opts.TrashFolder) || InStaging(p)
	}}), nil
}

func outputNamer(scan ScanResult, opts Options) func(string) string {
	type info struct {
		id, name string
		ver      uint32
	}
	games := map[string]info{}
	for _, g := range scan.Games {
		games[strings.ToLower(g.TitleID)] = info{strings.ToLower(g.TitleID), g.Name, g.Version}
	}
	baseOf := map[string]string{}
	for _, f := range scan.Files {
		for _, c := range f.Contents {
			if strings.EqualFold(c.Type, "BASE") {
				baseOf[f.Path] = strings.ToLower(c.TitleID)
			}
		}
	}
	return func(basePath string) string {
		g := games[baseOf[basePath]]
		if g.id == "" {
			g.id = baseOf[basePath]
		}
		dir := opts.OutputFolder
		if dir == "" {
			dir = filepath.Dir(basePath)
		}
		name := outputFileName(opts.OutputName, basePath, g.id, g.name, g.ver)
		if strings.EqualFold(filepath.Ext(basePath), ".xci") {
			name = bumpVersionTag(name, g.ver)
		}
		return filepath.Join(dir, name)
	}
}

// notAnArchive reports whether a listing error means the file is not an
// archive at all (wrong or missing signature, as with macOS "._" stubs),
// as opposed to an archive that is encrypted, split or damaged.
func notAnArchive(err error) bool {
	m := strings.ToLower(err.Error())
	for _, s := range []string{"not a valid zip", "signature not found", "bad signature", "invalid signature", "not a valid 7"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

func unpackOne(ar *ArchiveReport, archive string, opts Options, folders []string, deps Deps) {
	extracted, err := deps.Unpack(archive, filepath.Dir(archive))
	ar.Extracted = extracted
	if err != nil {
		ar.Status, ar.Error = StatusFailed, err.Error()
		return
	}
	ar.Status = StatusDone
	trashArchive(ar, archive, "archive unpacked", opts, folders, deps)
}

// settleCoveredArchive handles an archive that is not unpacked because its
// files are already in the library. With cleanup on it is moved to the trash
// folder like an unpacked one: a plan says so, an apply does it. Nothing
// remembers it afterwards: an archive that comes back is judged against the
// library as it is then, so a lost XCI can be rebuilt from it.
func settleCoveredArchive(ar *ArchiveReport, archive string, opts Options, folders []string, deps Deps) {
	if !opts.Cleanup {
		return
	}
	if !opts.Apply {
		ar.Reason += "; will be moved to the trash folder"
		return
	}
	trashArchive(ar, archive, "archive already in the library", opts, folders, deps)
}

// trashArchive moves an archive (all volumes of a set) to the trash folder.
func trashArchive(ar *ArchiveReport, archive, why string, opts Options, folders []string, deps Deps) {
	volumes := volumeFiles(archive)
	if !opts.Cleanup || (len(volumes) == 1 && isVolumeSet(archive)) {
		return
	}
	trash := TrashDirFor(archive, folders, opts.TrashFolder)
	plan := pipeline.Plan{Actions: []pipeline.Action{{ID: 1, Kind: pipeline.ActionTrash, Sources: volumes,
		Reason: why}}}
	if !deps.SameVolume(archive, existingAncestor(trash)) {
		ar.Error = "archive kept because the trash folder is on another drive"
		return
	}
	out := pipeline.Execute(plan, pipeline.ExecOptions{TrashDir: trash})
	if len(out) == 1 && out[0].Err != nil {
		ar.Error = "moving the archive to the trash folder failed: " + out[0].Err.Error()
		return
	}
	if len(out) == 1 {
		ar.TrashedTo = out[0].Moved[archive]
		for _, v := range volumes {
			if v == archive {
				continue
			}
			if dst := out[0].Moved[v]; dst != "" {
				if ar.TrashedVolumes == nil {
					ar.TrashedVolumes = map[string]string{}
				}
				ar.TrashedVolumes[v] = dst
			}
		}
	}
}

// volumeFiles returns every file of the archive set that starts at first
// (first included, first listed first): name.part1.rar with its name.partN.rar
// siblings, or name.rar with name.r00, name.r01, ... A plain archive returns
// just itself. Only files in the same folder count.
func volumeFiles(first string) []string {
	out := []string{first}
	dir, base := filepath.Dir(first), filepath.Base(first)
	var re *regexp.Regexp
	if m := firstPartRar.FindStringSubmatch(base); m != nil {
		re = regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(m[1]) + `\.part\d+\.rar$`)
	} else if strings.EqualFold(filepath.Ext(base), ".rar") {
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		re = regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(stem) + `\.r\d{2}$`)
	} else {
		return out
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	var rest []string
	for _, e := range entries {
		if e.Type().IsRegular() && e.Name() != base && re.MatchString(e.Name()) {
			rest = append(rest, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

var (
	laterRarVolume = regexp.MustCompile(`(?i)\.part0*([2-9]|\d{2,})\.rar$`)
	oldRarVolume   = regexp.MustCompile(`(?i)\.r\d{2}$`)
	sevenZipVolume = regexp.MustCompile(`(?i)\.7z\.(\d{3})$`)
	rarVolumeSet   = regexp.MustCompile(`(?i)\.part\d+\.rar$`)
	firstPartRar   = regexp.MustCompile(`(?i)^(.*)\.part0*1\.rar$`)
)

// isFirstVolume reports whether an archive file starts an archive (a single
// archive or the first volume of a set).
func isFirstVolume(p string) bool {
	if laterRarVolume.MatchString(p) || oldRarVolume.MatchString(p) {
		return false
	}
	if m := sevenZipVolume.FindStringSubmatch(p); m != nil {
		return m[1] == "001"
	}
	return true
}

func isVolumeSet(p string) bool {
	return rarVolumeSet.MatchString(p) || sevenZipVolume.MatchString(p)
}

// FindArchives lists the archives (first volumes only) under folders,
// sorted. Unreadable directories are reported, not fatal.
func FindArchives(folders []string, recursive bool, exclude func(string) bool) ([]string, []string) {
	var out, warnings []string
	seen := map[string]bool{}
	for _, root := range folders {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if p == root {
					return err
				}
				warnings = append(warnings, fmt.Sprintf("cannot read %s: %v", p, err))
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if p != root && (!recursive || (exclude != nil && exclude(p))) {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || !IsArchiveName(p) || !isFirstVolume(p) || (exclude != nil && exclude(p)) {
				return nil
			}
			if k := pathKey(p); !seen[k] {
				seen[k] = true
				out = append(out, p)
			}
			return nil
		})
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("cannot search %s for archives: %v", root, err))
		}
	}
	sort.Strings(out)
	return out, warnings
}

// existingAncestor returns p or its nearest existing parent.
func existingAncestor(p string) string {
	for {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

func execute(ctx context.Context, r *Report, plan pipeline.Plan, deps Deps, progress func(string, int, int, string)) {
	ok := map[int]bool{}
	for i := range r.Actions {
		ar := &r.Actions[i]
		if ar.Status == StatusBlocked || ar.Status == StatusSkipped {
			continue
		}
		if err := ctx.Err(); err != nil {
			ar.Status, ar.BlockedReason = StatusSkipped, "cancelled: "+err.Error()
			continue
		}
		if ar.After != 0 && !ok[ar.After] {
			ar.Status, ar.BlockedReason = StatusSkipped, fmt.Sprintf("action %d did not succeed", ar.After)
			continue
		}
		progress("execute", i+1, len(r.Actions), fmt.Sprintf("%s %s", ar.Kind, filepath.Base(ar.Sources[0])))
		a := plan.Actions[i]
		a.After = 0 // dependencies are tracked here, across single-action runs
		out := pipeline.Execute(pipeline.Plan{Actions: []pipeline.Action{a}},
			pipeline.ExecOptions{TrashDir: ar.TrashDir, Builder: deps.Builder})
		o := out[0]
		ar.Moved = o.Moved
		if o.Err != nil {
			ar.Status, ar.Error = StatusFailed, o.Err.Error()
			continue
		}
		ar.Status = StatusDone
		ok[ar.ID] = true
	}
}

func summarise(r *Report, scan ScanResult) {
	s := Summary{Files: len(scan.Files), Games: len(scan.Games), Archives: len(r.Archives),
		Skipped: len(r.Skipped), Excluded: scan.Excluded, FromFileName: len(scan.FromFileName)}
	for _, f := range scan.Files {
		if f.Kind == pipeline.KindXCI {
			s.XCIs++
		} else {
			s.NSPs++
		}
	}
	for _, a := range r.Actions {
		switch a.Kind {
		case string(pipeline.ActionMerge):
			s.Merges++
		case string(pipeline.ActionTrim):
			s.Trims++
		case string(pipeline.ActionTrash):
			s.Trashes++
		}
		switch a.Status {
		case StatusPlanned:
			s.Planned++
		case StatusBlocked:
			s.Blocked++
		case StatusDone:
			s.Done++
		case StatusFailed:
			s.Failed++
		case StatusSkipped:
			s.SkippedActs++
		}
		if a.Status == StatusBlocked || a.Status == StatusFailed || a.Status == StatusSkipped {
			continue
		}
		switch a.Kind {
		case string(pipeline.ActionMerge):
			s.BytesToWrite += a.Bytes
		case string(pipeline.ActionTrim):
			s.BytesTrimmed += a.Bytes
		}
	}
	r.Summary = s
}
