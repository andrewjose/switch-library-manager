package library

import (
	"bytes"
	"context"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/pipeline"
)

// These tests cover NSPs that an XCI already holds when the file names carry
// no [titleid][vN] tags (Andrew's Graze Counter GM run, 2026-12-06). The scan
// keeps one file per title/version and lists the others in Skipped as
// duplicates; the ScanInput below is what FromLocalDB now produces from a
// fresh scan, where db.LocalSwitchFilesDB.FileContents gives every recognised
// file its own contents, duplicates included.

type planStep struct {
	kind    string
	sources []string // base names
	output  string   // base name
}

func planSteps(r *Report) []planStep {
	var out []planStep
	for _, a := range r.Actions {
		s := planStep{kind: a.Kind, output: filepath.Base(a.Output)}
		if a.Output == "" {
			s.output = ""
		}
		for _, p := range a.Sources {
			s.sources = append(s.sources, filepath.Base(p))
		}
		out = append(out, s)
	}
	return out
}

func stepsString(steps []planStep) string {
	var b strings.Builder
	for _, s := range steps {
		b.WriteString(s.kind + " " + strings.Join(s.sources, ","))
		if s.output != "" {
			b.WriteString(" -> " + s.output)
		}
		b.WriteString("; ")
	}
	return b.String()
}

// entry builds ScanEntries for one file; pairs are title ID, version.
func entries(path string, size int64, pairs ...any) []ScanEntry {
	var out []ScanEntry
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, ScanEntry{Path: path, Size: size, TitleID: pairs[i].(string), Version: pairs[i+1].(int)})
	}
	return out
}

func runPlan(t *testing.T, in ScanInput, trim int64) *Report {
	t.Helper()
	r, err := Run(context.Background(), Options{Folders: []string{t.TempDir()}, Merge: true, Cleanup: true, Trim: true},
		Deps{Scanner: staticScanner(in), Builder: &fakeBuilder{}, FreeSpace: bigFree,
			Inspect: func(string) (int64, error) { return trim, nil }})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPlanNSPsCoveredByXCIWithoutNameTags(t *testing.T) {
	dir := t.TempDir()
	base := write(t, filepath.Join(dir, "base.nsp"), 90)
	upd := write(t, filepath.Join(dir, "update.nsp"), 20)
	xci := write(t, filepath.Join(dir, "graze-test.xci"), 110)

	var in ScanInput
	// TitlesMap records: base from base.nsp, update from the XCI (the XCI's
	// base and update.nsp were duplicates).
	in.Entries = append(in.Entries, entries(base, 90, tBase, 0)...)
	in.Entries = append(in.Entries, entries(xci, 110, tUpd, 65536)...)
	// FileContents records: every file's own contents.
	in.Entries = append(in.Entries, entries(base, 90, tBase, 0)...)
	in.Entries = append(in.Entries, entries(xci, 110, tBase, 0, tUpd, 65536)...)
	in.Entries = append(in.Entries, entries(upd, 20, tUpd, 65536)...)
	in.Skipped = []ScanSkip{
		{Path: xci, Size: 110, Code: "duplicate", Reason: "duplicate base file\nx", Redundant: true},
		{Path: upd, Size: 20, Code: "duplicate", Reason: "duplicate update file\nx", Redundant: true},
	}

	for _, tc := range []struct {
		name string
		trim int64
		want string
	}{
		{"trimmed XCI", 0, "trash base.nsp; trash update.nsp; "},
		{"untrimmed XCI", 4096, "trim graze-test.xci; trash base.nsp; trash update.nsp; "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runPlan(t, in, tc.trim)
			if got := stepsString(planSteps(r)); got != tc.want {
				t.Fatalf("plan %q, want %q", got, tc.want)
			}
			for _, a := range r.Actions {
				if a.Kind == "trash" && !strings.Contains(a.Reason, "already included in an XCI") {
					t.Errorf("trash reason %q", a.Reason)
				}
				if a.Status != StatusPlanned {
					t.Errorf("action %+v not planned", a)
				}
			}
			if len(r.Skipped) != 0 {
				t.Errorf("skipped %+v", r.Skipped)
			}
			var buf bytes.Buffer
			if err := WriteText(&buf, r, TextOptions{}); err != nil {
				t.Fatal(err)
			}
			if out := buf.String(); strings.Contains(out, "leaves it alone") || strings.Contains(out, "] merge") {
				t.Errorf("text output:\n%s", out)
			}
		})
	}
}

// Without per-file contents (a cached snapshot) an untagged duplicate cannot
// be placed; the skip message says why and how to fix it (rescan).
func TestPlanWithoutFileContentsExplainsUntaggedDuplicate(t *testing.T) {
	dir := t.TempDir()
	base := write(t, filepath.Join(dir, "base.nsp"), 90)
	upd := write(t, filepath.Join(dir, "update.nsp"), 20)
	xci := write(t, filepath.Join(dir, "graze-test.xci"), 110)
	in := ScanInput{
		Entries: append(entries(base, 90, tBase, 0), entries(xci, 110, tUpd, 65536)...),
		Skipped: []ScanSkip{
			{Path: xci, Code: "duplicate", Reason: "duplicate base file\nx", Redundant: true},
			{Path: upd, Code: "duplicate", Reason: "duplicate update file\nx", Redundant: true},
		},
	}
	r := runPlan(t, in, 0)
	if len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Reason, "contents were not recorded") {
		t.Fatalf("skipped %+v", r.Skipped)
	}
}

func TestPlanCoverageVariants(t *testing.T) {
	type file struct {
		name  string
		pairs []any
	}
	for _, tc := range []struct {
		name  string
		files []file
		want  string
		// skippedHas maps a base name to a substring of its skip reason.
		skippedHas map[string]string
		// replacedBy names the XCI a merge replaces (trashed after it).
		replacedBy string
	}{
		{
			name:  "a: base and update NSPs, no XCI -> merge",
			files: []file{{"base.nsp", []any{tBase, 0}}, {"update.nsp", []any{tUpd, 65536}}},
			want:  "merge base.nsp,update.nsp -> base.xci; trash base.nsp; trash update.nsp; ",
		},
		{
			name: "b: XCI has base+update, DLC NSP is added to a new XCI",
			files: []file{{"base.nsp", []any{tBase, 0}}, {"update.nsp", []any{tUpd, 65536}}, {"dlc.nsp", []any{tDLC, 0}},
				{"game.xci", []any{tBase, 0, tUpd, 65536}}},
			want:       "merge game.xci,dlc.nsp -> game (2).xci; trash base.nsp; trash dlc.nsp; trash game.xci; trash update.nsp; ",
			replacedBy: "game.xci",
		},
		{
			name: "c: XCI has an older update than the NSP, update is added to a new XCI",
			files: []file{{"base.nsp", []any{tBase, 0}}, {"update.nsp", []any{tUpd, 131072}},
				{"game.xci", []any{tBase, 0, tUpd, 65536}}},
			want:       "merge game.xci,update.nsp -> game (2).xci; trash base.nsp; trash game.xci; trash update.nsp; ",
			replacedBy: "game.xci",
		},
		{
			name: "d: tagged and untagged copies of the base, no XCI",
			files: []file{{"base.nsp", []any{tBase, 0}}, {"Game [0100000000010000][v0].nsp", []any{tBase, 0}},
				{"update.nsp", []any{tUpd, 65536}}},
			want: "merge Game [0100000000010000][v0].nsp,update.nsp -> Game [0100000000010000][v0].xci; " +
				"trash Game [0100000000010000][v0].nsp; trash base.nsp; trash update.nsp; ",
		},
		{
			name: "d: tagged and untagged copies, both covered by an XCI",
			files: []file{{"base.nsp", []any{tBase, 0}}, {"Game [0100000000010000][v0].nsp", []any{tBase, 0}},
				{"game.xci", []any{tBase, 0}}},
			want: "trash Game [0100000000010000][v0].nsp; trash base.nsp; ",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var in ScanInput
			for _, f := range tc.files {
				p := write(t, filepath.Join(dir, f.name), 10)
				in.Entries = append(in.Entries, entries(p, 10, f.pairs...)...)
			}
			r := runPlan(t, in, 0)
			if got := stepsString(planSteps(r)); got != tc.want {
				t.Fatalf("plan %q, want %q", got, tc.want)
			}
			var skipped []string
			for _, s := range r.Skipped {
				skipped = append(skipped, filepath.Base(s.Path))
				if want, ok := tc.skippedHas[filepath.Base(s.Path)]; !ok || !strings.Contains(s.Reason, want) {
					t.Errorf("unexpected skip %+v", s)
				}
			}
			sort.Strings(skipped)
			if len(skipped) != len(tc.skippedHas) {
				t.Errorf("skipped %v, want %v", skipped, tc.skippedHas)
			}
			mergeID := 0
			for _, a := range r.Actions {
				if a.Kind == "merge" {
					mergeID = a.ID
				}
			}
			for _, a := range r.Actions {
				for _, p := range a.Sources {
					if a.Kind != "trash" || (filepath.Base(p) != "dlc.nsp" && filepath.Ext(p) != ".xci") {
						continue
					}
					// Only the sources of a merge (the replaced XCI, added
					// NSPs) may go, and only after that merge.
					if tc.replacedBy == "" || a.After != mergeID {
						t.Errorf("trashes %s (after %d)", p, a.After)
					}
				}
			}
		})
	}
}

// Adapt gives a duplicate file listed in Skipped its recorded contents and
// drops the scan's duplicate diagnostic for it.
func TestAdaptUsesRecordedContentsForDuplicates(t *testing.T) {
	in := ScanInput{
		Entries: entries("/l/update.nsp", 20, tUpd, 65536),
		Skipped: []ScanSkip{{Path: "/l/update.nsp", Code: "duplicate", Reason: "duplicate update file", Redundant: true}},
	}
	res := Adapt(in, AdaptOptions{})
	if len(res.Skipped) != 0 || len(res.FromFileName) != 0 || len(res.Files) != 1 ||
		len(res.Files[0].Contents) != 1 || res.Files[0].Contents[0] != (pipeline.Content{TitleID: tUpd, Type: "UPD", Version: 65536}) {
		t.Fatalf("%+v", res)
	}
}
