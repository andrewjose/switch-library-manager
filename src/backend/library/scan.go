// Package library connects the application's library scan to the library
// pipeline (backend/pipeline) and the Peanuts Native cross-check
// (backend/peanuts).
//
// The package is split in two layers:
//
//   - scan.go, run.go, preflight.go, report.go, text.go and names.go use only
//     the standard library and the stdlib-only pipeline packages. They work on
//     plain structs (ScanInput) so they can be tested without the database.
//   - dbscan.go converts db.LocalSwitchFilesDB into a ScanInput and is the
//     only file that imports backend/db.
package library

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/trembon/switch-library-manager/backend/peanuts"
	"github.com/trembon/switch-library-manager/backend/pipeline"
)

// ScanEntry is one title record of one physical file, as the scan found it.
// A multi-content file (an XCI with base, update and DLC, or a packaged NSP)
// is usually reported as several entries with the same Path.
type ScanEntry struct {
	Path    string
	Size    int64
	TitleID string // 16 hex digits, any case
	Version int
}

// ScanSkip is a file the scan did not place in the library, with the scan's
// own explanation.
type ScanSkip struct {
	Path   string
	Size   int64
	Reason string
	Code   string
	// Redundant marks files the scan dropped only because another file holds
	// the same or a newer copy (duplicates, older updates and DLC). Their
	// content is rebuilt from the file name so cleanup can move them.
	Redundant bool
}

// ScanInput is everything the adapter needs from a scan. It is a plain
// struct so it can be filled from the real database or from test fixtures.
type ScanInput struct {
	Entries []ScanEntry
	Skipped []ScanSkip
	// TitleNames maps a base title ID (any case) to a display name.
	TitleNames map[string]string
}

// Scanner produces a fresh scan of the given folders.
type Scanner interface {
	Scan(folders []string) (ScanInput, error)
}

// SkippedFile is a user-visible diagnostic for a file the pipeline does not
// act on.
type SkippedFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
	// Code is the scan's reason code ("unsupported", "unrecognised",
	// "malformed", "duplicate", "old-update", "split", ...) or "plan" for
	// files the planner skipped.
	Code string `json:"code"`
	// Stage is "scan", "plan" or "preflight".
	Stage string `json:"stage"`
}

// Inspector returns how many bytes trimming an XCI would save.
type Inspector func(path string) (int64, error)

// AdaptOptions controls Adapt.
type AdaptOptions struct {
	// Inspect, when set, is called for every .xci to fill TrimSavings.
	// Failures are reported as warnings; the file is still used.
	Inspect Inspector
	// Exclude, when set, hides paths entirely (for example files already in a
	// _to_delete folder). Excluded files are counted, not listed.
	Exclude func(path string) bool
}

// ScanResult is the adapter's output.
type ScanResult struct {
	Files    []pipeline.File
	Skipped  []SkippedFile
	Games    []peanuts.Game
	Warnings []string
	// FromFileName lists files whose content came from the file name because
	// the scan only recorded them as duplicates or older copies.
	FromFileName []string
	Excluded     int
	// UnreadableXCI maps XCI paths whose header could not be read (truncated
	// or damaged files) to the reason. Only filled when Inspect ran.
	UnreadableXCI map[string]string
}

var (
	fileNameVersion = regexp.MustCompile(`\[[vV]?([0-9]{1,10})]`)
	fileNameTitleID = regexp.MustCompile(`\[([A-Fa-f0-9]{16})]`)
)

// ContentFromFileName reads "[0100000000010000][v65536]" style tags, the same
// fallback the scan uses when it cannot read a file. It returns false when
// either tag is missing or the title ID is not valid.
func ContentFromFileName(name string) (pipeline.Content, bool) {
	id := fileNameTitleID.FindStringSubmatch(name)
	ver := fileNameVersion.FindStringSubmatch(name)
	if id == nil || ver == nil {
		return pipeline.Content{}, false
	}
	v, err := strconv.ParseUint(ver[1], 10, 32)
	if err != nil {
		return pipeline.Content{}, false
	}
	c := pipeline.Content{TitleID: strings.ToLower(id[1]), Type: ContentType(id[1]), Version: uint32(v)}
	if _, err := pipeline.BaseID(c); err != nil {
		return pipeline.Content{}, false
	}
	return c, true
}

// ContentType classifies a title ID the way the scan does: ...000 is a base
// game, ...800 an update, anything else DLC.
func ContentType(titleID string) string {
	id := strings.ToLower(strings.TrimSpace(titleID))
	switch {
	case strings.HasSuffix(id, "000"):
		return "BASE"
	case strings.HasSuffix(id, "800"):
		return "UPD"
	}
	return "DLC"
}

// KindOf returns the pipeline kind for a file name.
func KindOf(path string) pipeline.Kind {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".xci", ".xcz":
		return pipeline.KindXCI
	}
	return pipeline.KindNSP
}

// IsSplitPart reports whether a file name ends in a two-digit part number
// (game.nsp.00, game.xci01), the split-file convention the scan accepts.
func IsSplitPart(name string) bool {
	if len(name) < 2 {
		return false
	}
	_, err := strconv.Atoi(name[len(name)-2:])
	return err == nil
}

// IsPartial reports whether a path is an unfinished output of the pipeline
// (a merge or unpack in progress).
func IsPartial(path string) bool { return strings.EqualFold(filepath.Ext(path), ".part") }

// Adapt converts a scan into pipeline files, skipped-file diagnostics and the
// per-game summary the Peanuts check needs. It never touches the disk except
// through opts.Inspect.
func Adapt(in ScanInput, opts AdaptOptions) ScanResult {
	var res ScanResult
	type acc struct {
		file     pipeline.File
		versions map[string]uint32
		bad      string
	}
	byPath := map[string]*acc{}
	var order []string
	get := func(path string, size int64) *acc {
		a := byPath[path]
		if a == nil {
			a = &acc{file: pipeline.File{Path: path, Kind: KindOf(path), Size: size}, versions: map[string]uint32{}}
			byPath[path] = a
			order = append(order, path)
		}
		if size > a.file.Size {
			a.file.Size = size
		}
		return a
	}
	excluded := map[string]bool{}
	isExcluded := func(path string) bool {
		if opts.Exclude == nil || !opts.Exclude(path) {
			return false
		}
		if !excluded[path] {
			excluded[path] = true
			res.Excluded++
		}
		return true
	}
	addContent := func(a *acc, c pipeline.Content) {
		id := strings.ToLower(c.TitleID)
		if v, ok := a.versions[id]; !ok || c.Version > v {
			a.versions[id] = c.Version
		}
	}

	for _, e := range in.Entries {
		if e.Path == "" || isExcluded(e.Path) {
			continue
		}
		a := get(e.Path, e.Size)
		if e.Version < 0 || int64(e.Version) > int64(^uint32(0)) {
			a.bad = fmt.Sprintf("title %s has an invalid version %d", e.TitleID, e.Version)
			continue
		}
		c := pipeline.Content{TitleID: strings.ToLower(strings.TrimSpace(e.TitleID)), Type: ContentType(e.TitleID), Version: uint32(e.Version)}
		if _, err := pipeline.BaseID(c); err != nil {
			a.bad = err.Error()
			continue
		}
		addContent(a, c)
	}

	skips := append([]ScanSkip(nil), in.Skipped...)
	sort.SliceStable(skips, func(i, j int) bool { return skips[i].Path < skips[j].Path })
	seenSkip := map[string]bool{}
	for _, s := range skips {
		if s.Path == "" || seenSkip[s.Path] || isExcluded(s.Path) || IsPartial(s.Path) {
			continue
		}
		seenSkip[s.Path] = true
		if _, known := byPath[s.Path]; known {
			// Part of the file is in the library (a package whose other
			// content was a duplicate); the library part is enough.
			continue
		}
		if IsArchiveName(s.Path) {
			continue // handled by the unpack stage
		}
		if s.Redundant {
			if c, ok := ContentFromFileName(filepath.Base(s.Path)); ok && !IsSplitPart(s.Path) {
				addContent(get(s.Path, s.Size), c)
				res.FromFileName = append(res.FromFileName, s.Path)
				continue
			}
			res.Skipped = append(res.Skipped, SkippedFile{Path: s.Path, Stage: "scan", Code: s.Code,
				Reason: firstLine(s.Reason) + "; its contents were not recorded and the file name has no [titleid][vNNN] tags, so cleanup leaves it alone (rescan to read its metadata)"})
			continue
		}
		res.Skipped = append(res.Skipped, SkippedFile{Path: s.Path, Reason: firstLine(s.Reason), Code: s.Code, Stage: "scan"})
	}

	sort.Strings(order)
	for _, p := range order {
		a := byPath[p]
		switch {
		case a.bad != "":
			res.Skipped = append(res.Skipped, SkippedFile{Path: p, Reason: a.bad, Code: "unrecognised", Stage: "scan"})
			continue
		case IsSplitPart(filepath.Base(p)):
			res.Skipped = append(res.Skipped, SkippedFile{Path: p, Code: "split", Stage: "scan",
				Reason: "split file; join the parts into one file before using the pipeline"})
			continue
		}
		ids := make([]string, 0, len(a.versions))
		for id := range a.versions {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			a.file.Contents = append(a.file.Contents, pipeline.Content{TitleID: id, Type: ContentType(id), Version: a.versions[id]})
		}
		if opts.Inspect != nil && strings.EqualFold(filepath.Ext(p), ".xci") {
			savings, err := opts.Inspect(p)
			if err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("cannot inspect %s for trimming: %v", p, err))
				if res.UnreadableXCI == nil {
					res.UnreadableXCI = map[string]string{}
				}
				res.UnreadableXCI[pathKey(p)] = err.Error()
			} else if savings > 0 {
				a.file.TrimSavings = savings
			}
		}
		res.Files = append(res.Files, a.file)
	}
	sort.Slice(res.Skipped, func(i, j int) bool { return res.Skipped[i].Path < res.Skipped[j].Path })
	res.Games = Games(res.Files, in.TitleNames)
	return res
}

// Games summarises files per base title ID for the Peanuts check: Version is
// the highest numeric version among the game's base and update contents
// (whether in NSPs or XCIs); DLC versions are ignored. HasBase reports
// whether a base game file exists.
func Games(files []pipeline.File, names map[string]string) []peanuts.Game {
	lowerNames := make(map[string]string, len(names))
	for k, v := range names {
		lowerNames[strings.ToLower(k)] = v
	}
	games := map[string]*peanuts.Game{}
	counted := map[string]bool{} // games with a base or update (DLC-only games are left out)
	for _, f := range files {
		for _, c := range f.Contents {
			base, err := pipeline.BaseID(c)
			if err != nil {
				continue
			}
			g := games[base]
			if g == nil {
				g = &peanuts.Game{TitleID: strings.ToUpper(base), Name: lowerNames[base]}
				games[base] = g
			}
			switch strings.ToUpper(c.Type) {
			case "BASE":
				g.HasBase = true
				fallthrough
			case "UPD":
				counted[base] = true
				if c.Version > g.Version {
					g.Version = c.Version
				}
			}
		}
	}
	out := make([]peanuts.Game, 0, len(games))
	for id, g := range games {
		if !counted[id] {
			continue
		}
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TitleID < out[j].TitleID })
	return out
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

var multiVolumeArchive = regexp.MustCompile(`(?i)(\.7z\.\d{3}|\.part0*\d+\.rar|\.r\d{2})$`)

// IsArchiveName reports whether a file looks like an archive the unpack stage
// handles (.zip, .rar, .7z and their multi-volume parts). It mirrors
// archiveunpack.IsArchive without importing it, so this file stays
// stdlib-only.
func IsArchiveName(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".zip", ".rar", ".7z":
		return true
	}
	return multiVolumeArchive.MatchString(p)
}
