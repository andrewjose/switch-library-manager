package library

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// An existing XCI plus a DLC NSP: apply builds a new XCI from [xci, dlc],
// then moves the old XCI and the DLC NSP to the trash folder.
func TestRunApplyAddsDLCToExistingXCI(t *testing.T) {
	root := t.TempDir()
	x := write(t, filepath.Join(root, "G [0100000000010000][v0][0100000000010800][v65536].xci"), 200)
	write(t, filepath.Join(root, "G DLC [0100000000011001][v0].nsp"), 10)
	b := &fakeBuilder{}
	r, err := Run(context.Background(), Options{Folders: []string{root}, Apply: true, Merge: true, Cleanup: true, Trim: true},
		Deps{Scanner: &fakeScanner{}, Builder: b, FreeSpace: bigFree,
			Inspect: func(string) (int64, error) { return 50, nil }})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.built) != 1 || b.built[0][0] != x || len(b.built[0]) != 2 {
		t.Fatalf("built %v", b.built)
	}
	if r.Actions[0].Bytes != 200-50+10 {
		t.Errorf("estimate %d (the XCI's trimmable padding is not counted)", r.Actions[0].Bytes)
	}
	if r.Summary.Trims != 0 || r.Summary.Done != 3 || r.Summary.Failed != 0 {
		t.Fatalf("summary %+v actions %+v", r.Summary, r.Actions)
	}
	got := strings.Join(listTree(t, root), "|")
	want := strings.Join([]string{
		"G [0100000000010000][v0][0100000000010800][v65536] (2).xci",
		"_to_delete/G DLC [0100000000011001][v0].nsp",
		"_to_delete/G [0100000000010000][v0][0100000000010800][v65536].xci",
	}, "|")
	if got != want {
		t.Fatalf("tree %s", got)
	}
}

func TestPreflightBlocksXCZSource(t *testing.T) {
	root := t.TempDir()
	xcz := write(t, filepath.Join(root, "g.xcz"), 10)
	acts := []ActionReport{{ID: 1, Kind: "merge", Sources: []string{xcz}, Output: filepath.Join(root, "g.xci")}}
	preflight(acts, Options{}, Deps{Builder: &fakeBuilder{}, FreeSpace: bigFree, SameVolume: SameVolume})
	if acts[0].Status != StatusBlocked || !strings.Contains(acts[0].BlockedReason, "XCZ") {
		t.Fatalf("%+v", acts[0])
	}
}
