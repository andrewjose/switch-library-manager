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

func TestPlanKeepsContentMissingFromExistingXCI(t *testing.T) {
	files := []File{
		nsp("/l/base.nsp", c(base1, "BASE", 0)),
		nsp("/l/update.nsp", c(upd1, "UPD", 65536)),
		nsp("/l/dlc.nsp", c(dlc1, "DLC", 0)),
		xci("/l/game.xci", 0, c(base1, "BASE", 0), c(upd1, "UPD", 65536)),
	}
	p := Make(files, Options{Merge: true, Cleanup: true, Trim: true})
	if len(find(p, ActionMerge)) != 0 || len(find(p, ActionTrash)) != 2 {
		t.Fatalf("actions %+v", p.Actions)
	}
	for _, a := range find(p, ActionTrash) {
		if a.Sources[0] == "/l/dlc.nsp" {
			t.Fatal("DLC trashed")
		}
	}
	if len(p.Skipped) != 1 || p.Skipped[0].Path != "/l/dlc.nsp" || !strings.Contains(p.Skipped[0].Reason, "game.xci") {
		t.Fatalf("skipped %+v", p.Skipped)
	}
	// Without an XCI for the game the old message stays.
	p = Make([]File{nsp("/l/dlc.nsp", c(dlc1, "DLC", 0))}, Options{Merge: true})
	if len(p.Skipped) != 1 || !strings.Contains(p.Skipped[0].Reason, "base game NSP missing") {
		t.Fatalf("skipped %+v", p.Skipped)
	}
}
