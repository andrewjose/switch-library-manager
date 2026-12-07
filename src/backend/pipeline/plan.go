// Package pipeline plans and executes library maintenance: merging standalone
// NSPs into one XCI per game, cleaning up duplicates and redundant files, and
// trimming XCIs. Planning is pure (no file access) so it can be previewed as a
// dry run and tested with synthetic inputs.
package pipeline

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type Kind int

const (
	KindNSP Kind = iota
	KindXCI
)

// Content is one logical title record inside a physical file.
type Content struct {
	TitleID string // 16 hex chars, any case
	Type    string // BASE, UPD or DLC
	Version uint32
}

// File is a scanned library file.
type File struct {
	Path     string
	Kind     Kind
	Size     int64
	Contents []Content
	// XCI only: bytes that trimming would remove (0 when already trimmed).
	TrimSavings int64
}

type ActionKind string

const (
	ActionMerge ActionKind = "merge" // build Output (an XCI) from Sources
	ActionTrim  ActionKind = "trim"  // truncate Sources[0]
	ActionTrash ActionKind = "trash" // move Sources to the _to_delete folder
)

// Action is one planned step. A trash action with After set must only run once
// the action with that ID succeeded.
type Action struct {
	ID      int
	Kind    ActionKind
	Sources []string
	Output  string
	After   int // 0 = no dependency
	Reason  string
}

// Skipped explains something the planner left alone.
type Skipped struct {
	Path   string
	Reason string
}

// Plan is the result of planning.
type Plan struct {
	Actions []Action
	Skipped []Skipped
}

// Options selects which stages to plan.
type Options struct {
	Merge   bool // merge NSP sets into XCIs (and trash the source NSPs afterwards)
	Cleanup bool // trash duplicates, superseded updates and NSPs already covered by an XCI
	Trim    bool // trim untrimmed XCIs
	// OutputName returns the XCI path for a game given its base NSP path.
	// Defaults to the base file with an .xci extension.
	OutputName func(basePath string) string
}

func normID(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// BaseID returns the base-game title ID a content record belongs to.
// Updates end in 800 and DLC use the 4th hex digit from the right, matching
// the grouping rules in db and process.
func BaseID(c Content) (string, error) {
	id := normID(c.TitleID)
	if len(id) != 16 {
		return "", fmt.Errorf("title ID %q is not 16 hex digits", c.TitleID)
	}
	n, err := strconv.ParseUint(id, 16, 64)
	if err != nil {
		return "", fmt.Errorf("title ID %q: %w", c.TitleID, err)
	}
	switch strings.ToUpper(c.Type) {
	case "BASE":
		return id, nil
	case "UPD":
		return fmt.Sprintf("%016x", n&^0xFFF), nil
	case "DLC":
		if n&^0xFFF < 0x1000 {
			return "", fmt.Errorf("DLC title ID %q has no base", c.TitleID)
		}
		return fmt.Sprintf("%016x", (n&^0xFFF)-0x1000), nil
	}
	return "", fmt.Errorf("unknown content type %q", c.Type)
}

// Make builds a plan. It never touches the filesystem.
func Make(files []File, opts Options) Plan {
	var plan Plan
	next := 1
	add := func(a Action) int {
		a.ID = next
		next++
		plan.Actions = append(plan.Actions, a)
		return a.ID
	}
	skip := func(p, r string) { plan.Skipped = append(plan.Skipped, Skipped{p, r}) }

	// Deterministic input order.
	files = append([]File(nil), files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })

	var nsps, xcis []File
	for _, f := range files {
		if len(f.Contents) == 0 {
			skip(f.Path, "no readable title metadata")
			continue
		}
		valid := true
		for _, c := range f.Contents {
			if _, err := BaseID(c); err != nil {
				skip(f.Path, err.Error())
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		if f.Kind == KindXCI {
			xcis = append(xcis, f)
		} else {
			nsps = append(nsps, f)
		}
	}

	// Highest version of each title ID that an XCI already provides, and the
	// first XCI (by path) holding each base game.
	inXCI := map[string]uint32{}
	baseXCI := map[string]string{}
	for _, x := range xcis {
		for _, c := range x.Contents {
			id := normID(c.TitleID)
			if v, ok := inXCI[id]; !ok || c.Version > v {
				inXCI[id] = c.Version
			}
			if strings.EqualFold(c.Type, "BASE") {
				if _, ok := baseXCI[id]; !ok {
					baseXCI[id] = x.Path
				}
			}
		}
	}

	trashed := map[string]string{} // path -> reason (cleanup stage)

	if opts.Cleanup {
		// 1. NSPs wholly covered by an XCI (same title ID at an equal or higher version).
		for _, n := range nsps {
			covered := true
			for _, c := range n.Contents {
				if v, ok := inXCI[normID(c.TitleID)]; !ok || v < c.Version {
					covered = false
					break
				}
			}
			if covered {
				trashed[n.Path] = "already included in an XCI at the same or a newer version"
			}
		}
		// 2. Exact duplicates and superseded updates among the remaining NSPs.
		best := map[string]File{} // title ID -> file holding its highest version
		bestVer := map[string]uint32{}
		for _, n := range nsps {
			if _, gone := trashed[n.Path]; gone {
				continue
			}
			for _, c := range n.Contents {
				id := normID(c.TitleID)
				if v, ok := bestVer[id]; !ok || c.Version > v {
					bestVer[id] = c.Version
					best[id] = n
				}
			}
		}
		for _, n := range nsps {
			if _, gone := trashed[n.Path]; gone {
				continue
			}
			// A file is redundant when, for every title it holds, another kept
			// file holds the same ID at an equal or higher version.
			redundant := true
			for _, c := range n.Contents {
				id := normID(c.TitleID)
				holder := best[id]
				switch {
				case bestVer[id] > c.Version:
					// superseded: fine
				case bestVer[id] == c.Version && holder.Path != n.Path:
					// duplicate of the holder
				default:
					redundant = false
				}
			}
			if redundant {
				trashed[n.Path] = "duplicate or superseded by another file in the library"
			}
		}
	}

	// Merge stage over NSPs that survive cleanup.
	merged := map[string]int{} // source path -> merge action ID
	if opts.Merge {
		type group struct {
			base string
			nsps []File
		}
		groups := map[string]*group{}
		var order []string
		for _, n := range nsps {
			if _, gone := trashed[n.Path]; gone {
				continue
			}
			ids := map[string]bool{}
			for _, c := range n.Contents {
				b, _ := BaseID(c)
				ids[b] = true
			}
			if len(ids) != 1 {
				skip(n.Path, "spans several games; merge manually")
				continue
			}
			var b string
			for k := range ids {
				b = k
			}
			g := groups[b]
			if g == nil {
				g = &group{base: b}
				groups[b] = g
				order = append(order, b)
			}
			g.nsps = append(g.nsps, n)
		}
		sort.Strings(order)
		for _, b := range order {
			g := groups[b]
			// Per title ID keep the file with the highest version.
			pick := map[string]File{}
			pickVer := map[string]uint32{}
			var basePath string
			for _, n := range g.nsps {
				for _, c := range n.Contents {
					id := normID(c.TitleID)
					if v, ok := pickVer[id]; !ok || c.Version > v {
						pickVer[id], pick[id] = c.Version, n
					}
					if strings.EqualFold(c.Type, "BASE") && (basePath == "" || n.Path < basePath) {
						basePath = n.Path
					}
				}
			}
			if basePath == "" {
				reason := "base game NSP missing; cannot build an XCI for " + b
				if x, ok := baseXCI[b]; ok {
					// The game is already an XCI that lacks this content (or
					// holds an older version). The builder only takes NSPs, so
					// it cannot add to that XCI; keep the NSP.
					reason = "not in the game's XCI " + filepath.Base(x) + " (or the XCI has an older version); adding an update or DLC to an existing XCI is not supported, so this NSP is kept"
				}
				for _, n := range g.nsps {
					skip(n.Path, reason)
				}
				continue
			}
			var srcs []string
			seen := map[string]bool{}
			for _, f := range pick {
				if !seen[f.Path] {
					seen[f.Path] = true
					srcs = append(srcs, f.Path)
				}
			}
			sort.Strings(srcs)
			out := strings.TrimSuffix(basePath, filepath.Ext(basePath)) + ".xci"
			if opts.OutputName != nil {
				out = opts.OutputName(basePath)
			}
			id := add(Action{Kind: ActionMerge, Sources: srcs, Output: out,
				Reason: "merge base, latest update and DLC into one XCI"})
			for _, n := range g.nsps {
				merged[n.Path] = id
			}
		}
	}

	// Trim stage.
	if opts.Trim {
		for _, x := range xcis {
			if x.TrimSavings > 0 {
				add(Action{Kind: ActionTrim, Sources: []string{x.Path},
					Reason: fmt.Sprintf("trim %d bytes of padding", x.TrimSavings)})
			}
		}
	}

	// Trash actions come last. Source NSPs of a merge wait for that merge.
	paths := make([]string, 0, len(trashed)+len(merged))
	for p := range trashed {
		paths = append(paths, p)
	}
	for p := range merged {
		if _, dup := trashed[p]; !dup {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	for _, p := range paths {
		a := Action{Kind: ActionTrash, Sources: []string{p}}
		if r, ok := trashed[p]; ok {
			a.Reason = r
		} else {
			a.Reason = "source of a merged XCI"
			a.After = merged[p]
		}
		add(a)
	}
	return plan
}
