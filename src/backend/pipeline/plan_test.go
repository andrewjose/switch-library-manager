package pipeline

import (
	"strings"
	"testing"
)

const (
	base1 = "0100000000010000"
	upd1  = "0100000000010800"
	dlc1  = "0100000000011001"
)

func nsp(path string, cs ...Content) File { return File{Path: path, Kind: KindNSP, Contents: cs} }
func xci(path string, savings int64, cs ...Content) File {
	return File{Path: path, Kind: KindXCI, Contents: cs, TrimSavings: savings}
}
func c(id, typ string, v uint32) Content { return Content{id, typ, v} }

func find(p Plan, k ActionKind) []Action {
	var out []Action
	for _, a := range p.Actions {
		if a.Kind == k {
			out = append(out, a)
		}
	}
	return out
}

func TestBaseID(t *testing.T) {
	cases := []struct {
		c    Content
		want string
		err  bool
	}{
		{c(base1, "BASE", 0), base1, false},
		{c(upd1, "UPD", 65536), base1, false},
		{c(strings.ToUpper(dlc1), "DLC", 0), base1, false},
		{c("abc", "BASE", 0), "", true},
		{c(base1, "WAT", 0), "", true},
		{c("0000000000000001", "DLC", 0), "", true},
	}
	for _, tc := range cases {
		got, err := BaseID(tc.c)
		if (err != nil) != tc.err || got != tc.want {
			t.Errorf("%+v => %q, %v", tc.c, got, err)
		}
	}
}

func TestMergeBuildsOneXciPerGameAndTrashesSourcesAfter(t *testing.T) {
	files := []File{
		nsp("lib/g [base].nsp", c(base1, "BASE", 0)),
		nsp("lib/g upd1.nsp", c(upd1, "UPD", 65536)),
		nsp("lib/g upd2.nsp", c(upd1, "UPD", 131072)),
		nsp("lib/g dlc.nsp", c(dlc1, "DLC", 0)),
	}
	p := Make(files, Options{Merge: true})
	m := find(p, ActionMerge)
	if len(m) != 1 {
		t.Fatalf("plan: %+v", p)
	}
	want := []string{"lib/g [base].nsp", "lib/g dlc.nsp", "lib/g upd2.nsp"}
	if strings.Join(m[0].Sources, "|") != strings.Join(want, "|") {
		t.Errorf("sources %v want %v", m[0].Sources, want)
	}
	if m[0].Output != "lib/g [base].xci" {
		t.Errorf("output %q", m[0].Output)
	}
	for _, a := range find(p, ActionTrash) {
		if a.After != m[0].ID {
			t.Errorf("trash %v must wait for merge", a.Sources)
		}
	}
}

func TestMergeNeedsBase(t *testing.T) {
	p := Make([]File{nsp("u.nsp", c(upd1, "UPD", 1))}, Options{Merge: true})
	if len(p.Actions) != 0 || len(p.Skipped) != 1 {
		t.Fatalf("%+v", p)
	}
}

func TestCleanupCoveredByXci(t *testing.T) {
	files := []File{
		xci("g.xci", 0, c(base1, "BASE", 0), c(upd1, "UPD", 131072)),
		nsp("base.nsp", c(base1, "BASE", 0)),
		nsp("upd_old.nsp", c(upd1, "UPD", 65536)),
		nsp("upd_same.nsp", c(upd1, "UPD", 131072)),
		nsp("upd_newer.nsp", c(upd1, "UPD", 196608)),
	}
	p := Make(files, Options{Cleanup: true})
	got := map[string]bool{}
	for _, a := range find(p, ActionTrash) {
		got[a.Sources[0]] = true
	}
	for _, n := range []string{"base.nsp", "upd_old.nsp", "upd_same.nsp"} {
		if !got[n] {
			t.Errorf("%s should be trashed", n)
		}
	}
	if got["upd_newer.nsp"] || got["g.xci"] {
		t.Errorf("newer update (XCI is older) and the XCI must be kept: %v", got)
	}
}

func TestCleanupDuplicates(t *testing.T) {
	files := []File{
		nsp("a.nsp", c(base1, "BASE", 0)),
		nsp("b.nsp", c(base1, "BASE", 0)),
		nsp("u1.nsp", c(upd1, "UPD", 1)),
		nsp("u2.nsp", c(upd1, "UPD", 2)),
	}
	p := Make(files, Options{Cleanup: true})
	got := map[string]bool{}
	for _, a := range find(p, ActionTrash) {
		got[a.Sources[0]] = true
	}
	if got["a.nsp"] || !got["b.nsp"] {
		t.Errorf("exactly one of the duplicate bases survives (a.nsp): %v", got)
	}
	if !got["u1.nsp"] || got["u2.nsp"] {
		t.Errorf("old update should go: %v", got)
	}
}

func TestMultiContentFileKeptWhenPartlyNeeded(t *testing.T) {
	files := []File{
		nsp("bundle.nsp", c(base1, "BASE", 0), c(upd1, "UPD", 1)),
		nsp("upd2.nsp", c(upd1, "UPD", 2)),
	}
	p := Make(files, Options{Cleanup: true})
	for _, a := range find(p, ActionTrash) {
		if a.Sources[0] == "bundle.nsp" {
			t.Fatal("bundle holds the only base; must not be trashed")
		}
	}
}

func TestTrimAndSkipsBadMetadata(t *testing.T) {
	files := []File{
		xci("a.xci", 1000, c(base1, "BASE", 0)),
		xci("b.xci", 0, c(base1, "BASE", 0)),
		nsp("empty.nsp"),
		nsp("bad.nsp", c("zz", "BASE", 0)),
	}
	p := Make(files, Options{Trim: true})
	tr := find(p, ActionTrim)
	if len(tr) != 1 || tr[0].Sources[0] != "a.xci" {
		t.Fatalf("%+v", p.Actions)
	}
	if len(p.Skipped) != 2 {
		t.Fatalf("skipped %+v", p.Skipped)
	}
}

func TestPlanIsDeterministic(t *testing.T) {
	files := []File{
		nsp("z.nsp", c(base1, "BASE", 0)),
		nsp("a.nsp", c(base1, "BASE", 0)),
		nsp("m.nsp", c(dlc1, "DLC", 0)),
	}
	a := Make(files, Options{Merge: true, Cleanup: true})
	b := Make([]File{files[2], files[0], files[1]}, Options{Merge: true, Cleanup: true})
	if len(a.Actions) != len(b.Actions) {
		t.Fatal("different plans")
	}
	for i := range a.Actions {
		if a.Actions[i].Kind != b.Actions[i].Kind || strings.Join(a.Actions[i].Sources, ",") != strings.Join(b.Actions[i].Sources, ",") {
			t.Fatalf("action %d differs", i)
		}
	}
}

func trashOf(p Plan) map[string]Action {
	out := map[string]Action{}
	for _, a := range find(p, ActionTrash) {
		out[a.Sources[0]] = a
	}
	return out
}

// XCI(base+update) + DLC NSP: merge [xci, dlc] into a new XCI, then trash
// the old XCI and the DLC NSP; covered NSPs are trashed straight away.
func TestPlanAddsDLCToExistingXCI(t *testing.T) {
	files := []File{
		nsp("/l/base.nsp", c(base1, "BASE", 0)),
		nsp("/l/update.nsp", c(upd1, "UPD", 65536)),
		nsp("/l/dlc.nsp", c(dlc1, "DLC", 0)),
		xci("/l/game.xci", 4096, c(base1, "BASE", 0), c(upd1, "UPD", 65536)),
	}
	p := Make(files, Options{Merge: true, Cleanup: true, Trim: true})
	m := find(p, ActionMerge)
	if len(m) != 1 || strings.Join(m[0].Sources, "|") != "/l/game.xci|/l/dlc.nsp" {
		t.Fatalf("merges %+v", m)
	}
	if m[0].Output != "/l/game (2).xci" {
		t.Fatalf("output %q must not overwrite the old XCI", m[0].Output)
	}
	if len(find(p, ActionTrim)) != 0 {
		t.Fatal("the replaced XCI must not be trimmed")
	}
	tr := trashOf(p)
	if len(tr) != 4 {
		t.Fatalf("trash %+v", tr)
	}
	for _, path := range []string{"/l/game.xci", "/l/dlc.nsp"} {
		if tr[path].After != m[0].ID {
			t.Errorf("%s must wait for the merge: %+v", path, tr[path])
		}
	}
	if !strings.Contains(tr["/l/game.xci"].Reason, "game (2).xci") {
		t.Errorf("reason %q", tr["/l/game.xci"].Reason)
	}
	for _, path := range []string{"/l/base.nsp", "/l/update.nsp"} {
		if a, ok := tr[path]; !ok || a.After != 0 {
			t.Errorf("%s: %+v", path, a)
		}
	}
	if len(p.Skipped) != 0 {
		t.Fatalf("skipped %+v", p.Skipped)
	}
	// Without an XCI for the game the old message stays.
	p = Make([]File{nsp("/l/dlc.nsp", c(dlc1, "DLC", 0))}, Options{Merge: true})
	if len(p.Skipped) != 1 || !strings.Contains(p.Skipped[0].Reason, "base game NSP missing") {
		t.Fatalf("skipped %+v", p.Skipped)
	}
}

// XCI(base + v1 update) + NSP v2 update (+ an older v1 NSP): merge
// [xci, v2], the builder drops the superseded v1 update inside the XCI.
func TestPlanAddsNewerUpdateToExistingXCI(t *testing.T) {
	files := []File{
		xci("/l/g.xci", 0, c(base1, "BASE", 0), c(upd1, "UPD", 65536)),
		nsp("/l/u1.nsp", c(upd1, "UPD", 65536)),
		nsp("/l/u2.nsp", c(upd1, "UPD", 131072)),
		nsp("/l/u3.nsp", c(upd1, "UPD", 196608)),
	}
	for _, cleanup := range []bool{true, false} {
		named := func(src string) string { return "/out/" + strings.TrimSuffix(src[3:], ".xci") + " [v3].xci" }
		p := Make(files, Options{Merge: true, Cleanup: cleanup, OutputName: named})
		m := find(p, ActionMerge)
		if len(m) != 1 || strings.Join(m[0].Sources, "|") != "/l/g.xci|/l/u3.nsp" || m[0].Output != "/out/g [v3].xci" {
			t.Fatalf("cleanup=%v merges %+v", cleanup, m)
		}
		tr := trashOf(p)
		// With cleanup u2 is superseded by u3 and trashed at once; without it
		// u2 is part of the merged group and waits for the merge.
		wantU2 := m[0].ID
		if cleanup {
			wantU2 = 0
		}
		if tr["/l/g.xci"].After != m[0].ID || tr["/l/u3.nsp"].After != m[0].ID || tr["/l/u2.nsp"].After != wantU2 {
			t.Fatalf("cleanup=%v trash %+v", cleanup, tr)
		}
		_, u1 := tr["/l/u1.nsp"]
		if u1 != cleanup {
			t.Fatalf("cleanup=%v: covered u1 trashed=%v", cleanup, u1)
		}
	}
}

// Everything covered: no merge, the XCI stays, covered NSPs are trashed.
func TestPlanCoveredByXCIUnchanged(t *testing.T) {
	files := []File{
		xci("/l/g.xci", 10, c(base1, "BASE", 0), c(upd1, "UPD", 65536), c(dlc1, "DLC", 0)),
		nsp("/l/base.nsp", c(base1, "BASE", 0)),
		nsp("/l/dlc.nsp", c(dlc1, "DLC", 0)),
	}
	p := Make(files, Options{Merge: true, Cleanup: true, Trim: true})
	if len(find(p, ActionMerge)) != 0 || len(find(p, ActionTrim)) != 1 || len(find(p, ActionTrash)) != 2 {
		t.Fatalf("%+v", p.Actions)
	}
	if _, ok := trashOf(p)["/l/g.xci"]; ok {
		t.Fatal("XCI trashed")
	}
	// Cleanup off: nothing to add, nothing happens to the NSPs.
	p = Make(files, Options{Merge: true})
	if len(p.Actions) != 0 {
		t.Fatalf("%+v", p.Actions)
	}
}

func TestPlanXCZIsNotExtended(t *testing.T) {
	files := []File{
		xci("/l/g.xcz", 0, c(base1, "BASE", 0)),
		nsp("/l/dlc.nsp", c(dlc1, "DLC", 0)),
	}
	p := Make(files, Options{Merge: true, Cleanup: true})
	if len(p.Actions) != 0 || len(p.Skipped) != 1 || !strings.Contains(p.Skipped[0].Reason, "XCZ") {
		t.Fatalf("%+v", p)
	}
}

// A multi-game XCI gets one merge with the additions of every game.
func TestPlanExtendsMultiGameXCIOnce(t *testing.T) {
	const base2, dlc2 = "0100000000020000", "0100000000021001"
	files := []File{
		xci("/l/pack.xci", 0, c(base1, "BASE", 0), c(base2, "BASE", 0)),
		nsp("/l/d1.nsp", c(dlc1, "DLC", 0)),
		nsp("/l/d2.nsp", c(dlc2, "DLC", 0)),
	}
	p := Make(files, Options{Merge: true})
	m := find(p, ActionMerge)
	if len(m) != 1 || strings.Join(m[0].Sources, "|") != "/l/pack.xci|/l/d1.nsp|/l/d2.nsp" {
		t.Fatalf("%+v", m)
	}
}

func TestUniqueOutput(t *testing.T) {
	taken := map[string]bool{"/l/g.xci": true, "/l/g (2).xci": true}
	if got := uniqueOutput("/l/G.xci", taken); got != "/l/G (3).xci" {
		t.Fatalf("%q", got)
	}
	if got := uniqueOutput("/l/g (2).xci", taken); got != "/l/g (4).xci" {
		t.Fatalf("%q", got)
	}
	if got := uniqueOutput("/l/h.xci", taken); got != "/l/h.xci" || !taken["/l/h.xci"] {
		t.Fatalf("%q", got)
	}
	// Two NSP-only games whose names collide get distinct outputs.
	p := Make([]File{
		nsp("/a/g.nsp", c(base1, "BASE", 0)),
		nsp("/b/g.nsp", c("0100000000020000", "BASE", 0)),
	}, Options{Merge: true, OutputName: func(string) string { return "/out/g.xci" }})
	m := find(p, ActionMerge)
	if len(m) != 2 || m[0].Output != "/out/g.xci" || m[1].Output != "/out/g (2).xci" {
		t.Fatalf("%+v", m)
	}
}
