// Package pipeline plans and executes library maintenance: merging standalone
// NSPs into one XCI per game, cleaning up duplicates and redundant files, and
// trimming XCIs. Planning is pure (no file access) so it can be previewed as a
// dry run and tested with synthetic inputs.
package pipeline

import (
	"fmt"
	"path/filepath"
	"regexp"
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
	// OutputName returns the XCI path for a game given its base NSP path (or,
	// when NSPs are added to an existing XCI, that XCI's path). Defaults to
	// the base file with an .xci extension. A name that is already taken by a
	// scanned file or another merge gets a " (2)", " (3)", ... suffix.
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
			if coveredBy(n, inXCI) {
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
	type replacement struct {
		id  int
		out string
	}
	replaced := map[string]replacement{} // existing XCI path -> merge that replaces it
	taken := map[string]bool{}           // output names in use (scanned files, planned outputs)
	for _, f := range files {
		taken[strings.ToLower(f.Path)] = true
	}
	outputFor := func(src string) string {
		out := strings.TrimSuffix(src, filepath.Ext(src)) + ".xci"
		if opts.OutputName != nil {
			out = opts.OutputName(src)
		}
		return uniqueOutput(out, taken)
	}
	// newest picks, per title ID, the file with the highest version and
	// returns the distinct files sorted by path.
	newest := func(fs []File) []string {
		pick := map[string]File{}
		pickVer := map[string]uint32{}
		for _, n := range fs {
			for _, c := range n.Contents {
				id := normID(c.TitleID)
				if v, ok := pickVer[id]; !ok || c.Version > v {
					pickVer[id], pick[id] = c.Version, n
				}
			}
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
		return srcs
	}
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
		extend := map[string][]File{} // existing XCI path -> NSPs to add to it
		var extendOrder []string
		for _, b := range order {
			g := groups[b]
			if x, ok := baseXCI[b]; ok {
				// The game is already an XCI. NSPs it does not cover (a DLC it
				// lacks, a newer update) are added to it: a new XCI is built
				// from the XCI plus those NSPs. NSPs it covers are left to the
				// cleanup stage.
				var add []File
				for _, n := range g.nsps {
					if !coveredBy(n, inXCI) {
						add = append(add, n)
					}
				}
				if len(add) == 0 {
					continue
				}
				if !strings.EqualFold(filepath.Ext(x), ".xci") {
					for _, n := range add {
						skip(n.Path, "not in the game's XCI "+filepath.Base(x)+", which is compressed (XCZ); decompress it to XCI to add this NSP, so this NSP is kept")
					}
					continue
				}
				if _, ok := extend[x]; !ok {
					extendOrder = append(extendOrder, x)
				}
				extend[x] = append(extend[x], add...)
				continue
			}
			var basePath string
			for _, n := range g.nsps {
				for _, c := range n.Contents {
					if strings.EqualFold(c.Type, "BASE") && (basePath == "" || n.Path < basePath) {
						basePath = n.Path
					}
				}
			}
			if basePath == "" {
				for _, n := range g.nsps {
					skip(n.Path, "base game NSP missing; cannot build an XCI for "+b)
				}
				continue
			}
			id := add(Action{Kind: ActionMerge, Sources: newest(g.nsps), Output: outputFor(basePath),
				Reason: "merge base, latest update and DLC into one XCI"})
			for _, n := range g.nsps {
				merged[n.Path] = id
			}
		}
		sort.Strings(extendOrder)
		for _, x := range extendOrder {
			adds := extend[x]
			out := outputFor(x)
			id := add(Action{Kind: ActionMerge, Sources: append([]string{x}, newest(adds)...), Output: out,
				Reason: "add the update/DLC NSPs to the existing XCI " + filepath.Base(x) + " (written as a new XCI; the old one goes to the trash folder afterwards)"})
			for _, n := range adds {
				merged[n.Path] = id
			}
			replaced[x] = replacement{id, out}
		}
	}

	// Trim stage.
	if opts.Trim {
		for _, x := range xcis {
			if _, gone := replaced[x.Path]; gone {
				continue // replaced by a merge; the old file goes to the trash
			}
			if x.TrimSavings > 0 {
				add(Action{Kind: ActionTrim, Sources: []string{x.Path},
					Reason: fmt.Sprintf("trim %d bytes of padding", x.TrimSavings)})
			}
		}
	}

	// Trash actions come last. Source NSPs of a merge and an XCI that a merge
	// replaces wait for that merge.
	paths := make([]string, 0, len(trashed)+len(merged)+len(replaced))
	for p := range trashed {
		paths = append(paths, p)
	}
	for p := range merged {
		if _, dup := trashed[p]; !dup {
			paths = append(paths, p)
		}
	}
	for p := range replaced {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		a := Action{Kind: ActionTrash, Sources: []string{p}}
		if r, ok := replaced[p]; ok {
			a.Reason = "replaced by the new XCI " + filepath.Base(r.out) + " (old XCI plus the added update/DLC)"
			a.After = r.id
		} else if r, ok := trashed[p]; ok {
			a.Reason = r
		} else {
			a.Reason = "source of a merged XCI"
			a.After = merged[p]
		}
		add(a)
	}
	return plan
}

// coveredBy reports whether every title of n is in an XCI at an equal or
// higher version.
func coveredBy(n File, inXCI map[string]uint32) bool {
	for _, c := range n.Contents {
		if v, ok := inXCI[normID(c.TitleID)]; !ok || v < c.Version {
			return false
		}
	}
	return true
}

var numberSuffix = regexp.MustCompile(` \(\d+\)$`)

// uniqueOutput returns out, or out with a " (N)" suffix, so the name is not
// in taken (case-insensitive, as on Windows), and records it.
func uniqueOutput(out string, taken map[string]bool) string {
	if !taken[strings.ToLower(out)] {
		taken[strings.ToLower(out)] = true
		return out
	}
	ext := filepath.Ext(out)
	stem := numberSuffix.ReplaceAllString(strings.TrimSuffix(out, ext), "")
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if !taken[strings.ToLower(c)] {
			taken[strings.ToLower(c)] = true
			return c
		}
	}
}
