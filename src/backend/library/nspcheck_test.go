package library

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/pipeline"
	"github.com/trembon/switch-library-manager/backend/xcibuild"
)

// pfs0 builds a synthetic NSP with one file of the given size filled with 7s.
func pfs0(size int) []byte {
	names := make([]byte, 0x20)
	copy(names, "a.nca")
	b := make([]byte, 0x10)
	copy(b, "PFS0")
	binary.LittleEndian.PutUint32(b[4:], 1)
	binary.LittleEndian.PutUint32(b[8:], uint32(len(names)))
	e := make([]byte, 0x18)
	binary.LittleEndian.PutUint64(e[8:], uint64(size))
	b = append(b, e...)
	b = append(b, names...)
	for i := 0; i < size; i++ {
		b = append(b, 7)
	}
	return b
}

func writeBytes(t *testing.T, p string, b []byte) string {
	t.Helper()
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

type keyFakeBuilder struct {
	fakeBuilder
	short *xcibuild.KeyShortfall
	calls int
}

func (b *keyFakeBuilder) CheckKeys(sources []string) *xcibuild.KeyShortfall {
	b.calls++
	return b.short
}

func TestNSPTruncation(t *testing.T) {
	dir := t.TempDir()
	good := writeBytes(t, filepath.Join(dir, "good.nsp"), pfs0(5000))
	full := pfs0(5000)
	cut := writeBytes(t, filepath.Join(dir, "cut.nsp"), full[:len(full)-1200])
	junk := write(t, filepath.Join(dir, "junk.nsp"), 100)
	stub := writeBytes(t, filepath.Join(dir, "stub.nsp"), full[:0x20])
	if _, _, tr, ok := nspTruncation(good); !ok || tr {
		t.Errorf("good: ok=%v truncated=%v", ok, tr)
	}
	end, size, tr, ok := nspTruncation(cut)
	if !ok || !tr || end != int64(len(full)) || size != int64(len(full)-1200) {
		t.Errorf("cut: %d %d %v %v", end, size, tr, ok)
	}
	if _, _, _, ok := nspTruncation(junk); ok {
		t.Error("a non-PFS0 file must not be judged")
	}
	if _, _, tr, ok := nspTruncation(stub); !ok || !tr {
		t.Error("a cut-off header is truncated")
	}
	if truncatedNSPReason(good) != "" || truncatedNSPReason(junk) != "" {
		t.Error("good/junk give no reason")
	}
	if got := humanDecimal(956_000_000) + "|" + humanDecimal(10_990_000_000); got != "956 MB|10.99 GB" {
		t.Error(got)
	}
}

func TestPlanBlocksTruncatedNSPAndWritesNothing(t *testing.T) {
	root := t.TempDir()
	base := writeBytes(t, filepath.Join(root, "G [0100000000010000][v0].nsp"), pfs0(3000))
	upd := pfs0(9000)
	writeBytes(t, filepath.Join(root, "G [0100000000010800][v65536].nsp"), upd[:len(upd)-4000])
	other := writeBytes(t, filepath.Join(root, "H [0100000000020000][v0].nsp"), pfs0(2000))
	writeBytes(t, filepath.Join(root, "H DLC [0100000000021001][v0].nsp"), pfs0(1000))
	_ = base
	_ = other
	before := listTree(t, root)
	b := &fakeBuilder{}
	r, err := Run(context.Background(), Options{Folders: []string{root}, Merge: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Builder: b, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	var blocked, planned int
	for _, a := range r.Actions {
		if a.Kind != "merge" {
			continue
		}
		if strings.Contains(strings.Join(a.Sources, "|"), "[0100000000010800]") {
			blocked++
			if a.Status != StatusBlocked || !strings.Contains(a.BlockedReason, "G [0100000000010800][v65536].nsp is truncated: it ends at ") ||
				!strings.Contains(a.BlockedReason, "(incomplete download)") {
				t.Errorf("merge G: %q %q", a.Status, a.BlockedReason)
			}
		} else {
			planned++
			if a.Status != StatusPlanned {
				t.Errorf("good merge changed: %q %q", a.Status, a.BlockedReason)
			}
		}
	}
	if blocked != 1 || planned != 1 {
		t.Fatalf("blocked %d planned %d: %+v", blocked, planned, r.Actions)
	}
	if len(b.built) != 0 || !reflect.DeepEqual(before, listTree(t, root)) {
		t.Fatalf("plan mode wrote or moved something: built=%v tree=%v", b.built, listTree(t, root))
	}
}

// A cut-short update the scan cannot read is still named, and keeps the rest
// of its game from being merged or moved.
func TestTruncatedSkippedNSPBlocksItsGame(t *testing.T) {
	dir := t.TempDir()
	names := "0100d700189c0800000000000000000e.tik\x00"
	head := append([]byte("PFS0"), 1, 0, 0, 0, byte(len(names)), 0, 0, 0, 0, 0, 0, 0)
	entry := make([]byte, 0x18)
	entry[9] = 0x10 // 4096 bytes of data that are not there
	cut := writeBytes(t, filepath.Join(dir, "cut.nsp"), append(append(head, entry...), names...))

	skipped := []SkippedFile{{Path: cut, Reason: "failed to read NSP", Code: "malformed"}}
	games, warnings := markTruncated(skipped)
	if len(warnings) != 0 || !strings.Contains(skipped[0].Reason, "cut.nsp is truncated") {
		t.Fatalf("reason=%q warnings=%q", skipped[0].Reason, warnings)
	}
	files := []pipeline.File{
		{Path: "base.nsp", Contents: []pipeline.Content{{TitleID: "0100d700189c0000", Type: "BASE"}}},
		{Path: "other.nsp", Contents: []pipeline.Content{{TitleID: "0100000000010000", Type: "BASE"}}},
	}
	acts := []ActionReport{
		{ID: 1, Kind: "merge", Sources: []string{"base.nsp"}},
		{ID: 2, Kind: "trash", Sources: []string{"base.nsp"}, After: 1},
		{ID: 3, Kind: "merge", Sources: []string{"other.nsp"}},
	}
	blockTruncatedGames(acts, files, games)
	if acts[0].Status != StatusBlocked || acts[1].Status != StatusBlocked || acts[2].Status != "" {
		t.Fatalf("statuses: %q %q %q", acts[0].Status, acts[1].Status, acts[2].Status)
	}
}

func TestPlanBlocksWhenKeysTooOld(t *testing.T) {
	root := t.TempDir()
	writeBytes(t, filepath.Join(root, "G [0100000000010000][v0].nsp"), pfs0(3000))
	writeBytes(t, filepath.Join(root, "G [0100000000010800][v65536].nsp"), pfs0(1000))
	before := listTree(t, root)
	kb := &keyFakeBuilder{short: &xcibuild.KeyShortfall{Source: filepath.Join(root, "G [0100000000010800][v65536].nsp"), Need: 22, Have: 21}}
	r, err := Run(context.Background(), Options{Folders: []string{root}, Merge: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Builder: kb, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	var m *ActionReport
	for i := range r.Actions {
		if r.Actions[i].Kind == "merge" {
			m = &r.Actions[i]
		}
	}
	want := "prod.keys is too old for this game: it needs key generation 22, yours covers up to 21 (G [0100000000010800][v65536].nsp)"
	if m == nil || m.Status != StatusBlocked || m.BlockedReason != want {
		t.Fatalf("%+v", m)
	}
	for _, a := range r.Actions {
		if a.Kind == "trash" && a.Status != StatusBlocked {
			t.Errorf("a trash that waits for the blocked merge must be blocked: %+v", a)
		}
	}
	if kb.calls == 0 || len(kb.built) != 0 || !reflect.DeepEqual(before, listTree(t, root)) {
		t.Fatalf("calls=%d built=%v", kb.calls, kb.built)
	}
	// Keys that cover the game: unchanged behaviour.
	kb2 := &keyFakeBuilder{}
	r2, _ := Run(context.Background(), Options{Folders: []string{root}, Merge: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Builder: kb2, FreeSpace: bigFree})
	for _, a := range r2.Actions {
		if a.Status == StatusBlocked {
			t.Errorf("good keys blocked: %+v", a)
		}
	}
	if s := keyShortfallReason(&xcibuild.KeyShortfall{Source: "x.nsp", Need: 3, Have: -1}); !strings.Contains(s, "yours covers none") {
		t.Error(s)
	}
}
