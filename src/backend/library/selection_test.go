package library

import "testing"

// Two games: A = merge 1 with trashes 2, 3 waiting for it; B = merge 4 with
// trash 5; C = a lone trash 6.
func selectionActions() []ActionReport {
	mk := func(id int, kind, output string, after int, sources ...string) ActionReport {
		return ActionReport{ID: id, Key: ActionKey(kind, output, sources), Kind: kind, Output: output,
			Sources: sources, After: after, Status: StatusPlanned}
	}
	return []ActionReport{
		mk(1, "merge", "/lib/Alpha/Alpha.xci", 0, "/lib/Alpha/base.nsp", "/lib/Alpha/upd.nsp"),
		mk(2, "trash", "", 1, "/lib/Alpha/base.nsp"),
		mk(3, "trash", "", 1, "/lib/Alpha/upd.nsp"),
		mk(4, "merge", "/lib/Beta/Beta.xci", 0, "/lib/Beta/base [0100AAAA0000B000].nsp"),
		mk(5, "trash", "", 4, "/lib/Beta/base [0100AAAA0000B000].nsp"),
		mk(6, "trash", "", 0, "/lib/Gamma/dup.nsp"),
	}
}

func statuses(a []ActionReport) map[int]string {
	out := map[int]string{}
	for _, x := range a {
		out[x.ID] = x.Status
	}
	return out
}

func wantStatuses(t *testing.T, got []ActionReport, skipped ...int) {
	t.Helper()
	skip := map[int]bool{}
	for _, id := range skipped {
		skip[id] = true
	}
	for _, a := range got {
		want := StatusPlanned
		if skip[a.ID] {
			want = StatusSkipped
		}
		if a.Status != want {
			t.Errorf("action %d: status %q, want %q (%v)", a.ID, a.Status, want, statuses(got))
		}
		if skip[a.ID] && a.BlockedReason != "not selected" {
			t.Errorf("action %d: reason %q", a.ID, a.BlockedReason)
		}
	}
}

func TestSelectionDefaultsToEverything(t *testing.T) {
	a := selectionActions()
	applySelection(a, Options{})
	wantStatuses(t, a)
}

func TestSelectedKeys(t *testing.T) {
	a := selectionActions()
	keys := []string{a[3].Key, a[4].Key, a[5].Key} // Beta (merge + trash) and Gamma
	applySelection(a, Options{Selected: keys})
	wantStatuses(t, a, 1, 2, 3)

	// A trash without its merge is deselected with it; a merge without its
	// trash is allowed.
	a = selectionActions()
	applySelection(a, Options{Selected: []string{a[1].Key, a[3].Key}}) // trash 2 (merge 1 not selected), merge 4
	wantStatuses(t, a, 1, 2, 3, 5, 6)

	// An empty, non-nil selection runs nothing; nil runs everything.
	a = selectionActions()
	applySelection(a, Options{Selected: []string{}})
	wantStatuses(t, a, 1, 2, 3, 4, 5, 6)
}

func TestOnlyKeepsAGameTogether(t *testing.T) {
	a := selectionActions()
	applySelection(a, Options{Only: "alpha"})
	wantStatuses(t, a, 4, 5, 6)

	a = selectionActions()
	applySelection(a, Options{Only: "0100AAAA0000B800"}) // an update ID shares the base ID's first 13 digits
	wantStatuses(t, a, 1, 2, 3, 6)

	// Matching only a trash pulls in the merge it waits for and its siblings.
	a = selectionActions()
	applySelection(a, Options{Only: "upd.nsp"})
	wantStatuses(t, a, 4, 5, 6)

	a = selectionActions()
	applySelection(a, Options{Only: "no such game"})
	wantStatuses(t, a, 1, 2, 3, 4, 5, 6)
}

func TestActionKeyIsStable(t *testing.T) {
	a := ActionKey("merge", "/o.xci", []string{"/a", "/b"})
	if a != ActionKey("merge", "/o.xci", []string{"/a", "/b"}) || a == ActionKey("merge", "/o.xci", []string{"/b", "/a"}) {
		t.Errorf("key %q", a)
	}
}
