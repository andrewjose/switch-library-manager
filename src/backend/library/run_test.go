package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trembon/switch-library-manager/backend/peanuts"
)

// fakeScanner reads "[titleid][vN]" pairs from file names (several pairs =
// a multi-content file), like the scan's filename fallback.
type fakeScanner struct {
	calls int
	err   error
}

var pairRe = regexp.MustCompile(`\[([0-9A-Fa-f]{16})\]\[v(\d+)\]`)

func (f *fakeScanner) Scan(folders []string) (ScanInput, error) {
	f.calls++
	if f.err != nil {
		return ScanInput{}, f.err
	}
	var in ScanInput
	for _, root := range folders {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			switch strings.ToLower(filepath.Ext(p)) {
			case ".nsp", ".nsz", ".xci", ".xcz":
			default:
				in.Skipped = append(in.Skipped, ScanSkip{Path: p, Reason: "file type is not supported", Code: "unsupported"})
				return nil
			}
			ms := pairRe.FindAllStringSubmatch(d.Name(), -1)
			if len(ms) == 0 {
				in.Skipped = append(in.Skipped, ScanSkip{Path: p, Reason: "unable to determine title-Id / version", Code: "unrecognised"})
			}
			for _, m := range ms {
				v, _ := strconv.Atoi(m[2])
				in.Entries = append(in.Entries, ScanEntry{Path: p, Size: info.Size(), TitleID: m[1], Version: v})
			}
			return nil
		})
		if err != nil {
			return ScanInput{}, err
		}
	}
	return in, nil
}

type fakeBuilder struct {
	built [][]string
	fail  bool
}

func (b *fakeBuilder) Build(sources []string, output string) error {
	if b.fail {
		return errors.New("builder failed")
	}
	b.built = append(b.built, sources)
	return os.WriteFile(output, []byte("XCI"), 0o644)
}

func write(t *testing.T, path string, size int) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte{1}, size), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func listTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func bigFree(string) (uint64, error) { return 1 << 40, nil }

func library(t *testing.T) string {
	root := t.TempDir()
	write(t, filepath.Join(root, "A [0100000000010000][v0].nsp"), 100)
	write(t, filepath.Join(root, "A [0100000000010800][v65536].nsp"), 20)
	write(t, filepath.Join(root, "A [0100000000010800][v131072].nsp"), 30)
	write(t, filepath.Join(root, "A DLC [0100000000011001][v0].nsp"), 10)
	write(t, filepath.Join(root, "sub", "B [0100000000020000][v0].xci"), 50)
	write(t, filepath.Join(root, "sub", "B [0100000000020000][v0] copy.nsp"), 40) // covered by the XCI
	write(t, filepath.Join(root, "notes.txt"), 1)
	return root
}

func TestRunPlanChangesNothing(t *testing.T) {
	root := library(t)
	before := listTree(t, root)
	sc := &fakeScanner{}
	r, err := Run(context.Background(), Options{Folders: []string{root, root, " "}, Merge: true, Cleanup: true, Trim: true},
		Deps{Scanner: sc, Builder: &fakeBuilder{}, FreeSpace: bigFree,
			Inspect: func(string) (int64, error) { return 4096, nil }})
	if err != nil {
		t.Fatal(err)
	}
	if after := listTree(t, root); strings.Join(after, "|") != strings.Join(before, "|") {
		t.Fatalf("plan changed files: %v", after)
	}
	if r.Mode != ModePlan || sc.calls != 1 || len(r.Folders) != 1 {
		t.Fatalf("mode %s calls %d folders %v", r.Mode, sc.calls, r.Folders)
	}
	kinds := map[string]int{}
	for _, a := range r.Actions {
		kinds[a.Kind]++
		if a.Status != StatusPlanned {
			t.Errorf("action %+v not planned", a)
		}
	}
	// merge A; trim B xci; trash: old update, covered NSP, 3 merge sources
	if kinds["merge"] != 1 || kinds["trim"] != 1 || kinds["trash"] != 5 {
		t.Fatalf("kinds %v: %+v", kinds, r.Actions)
	}
	if r.Summary.Planned != 7 || r.Summary.BytesTrimmed != 4096 || r.Summary.BytesToWrite != 140 || r.Summary.XCIs != 1 {
		t.Errorf("summary %+v", r.Summary)
	}
	if len(r.Space) != 1 || !r.Space[0].Known || !r.Space[0].OK {
		t.Errorf("space %+v", r.Space)
	}
	if len(r.Skipped) != 1 || r.Skipped[0].Code != "unsupported" {
		t.Errorf("skipped %+v", r.Skipped)
	}
	var buf bytes.Buffer
	if err := WriteJSON(&buf, r); err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"mode", "actions", "skipped", "summary", "space", "archives", "warnings", "errors", "options"} {
		if _, ok := decoded[k]; !ok {
			t.Errorf("JSON lacks %q", k)
		}
	}
}

func TestRunApplyMovesToTrashAndRescans(t *testing.T) {
	root := library(t)
	sc := &fakeScanner{}
	b := &fakeBuilder{}
	var stages []string
	r, err := Run(context.Background(), Options{Folders: []string{root}, Apply: true, Merge: true, Cleanup: true},
		Deps{Scanner: sc, Builder: b, FreeSpace: bigFree,
			Progress: func(stage string, _, _ int, _ string) { stages = append(stages, stage) }})
	if err != nil {
		t.Fatal(err)
	}
	if sc.calls != 2 || r.Mode != ModeApply {
		t.Fatalf("calls %d", sc.calls)
	}
	if r.Summary.Done != 6 || r.Summary.Failed != 0 || r.Summary.Files != 2 {
		t.Fatalf("summary %+v actions %+v", r.Summary, r.Actions)
	}
	got := listTree(t, root)
	want := []string{
		"A [0100000000010000][v0].xci",
		"_to_delete/A DLC [0100000000011001][v0].nsp",
		"_to_delete/A [0100000000010000][v0].nsp",
		"_to_delete/A [0100000000010800][v131072].nsp",
		"_to_delete/A [0100000000010800][v65536].nsp",
		"_to_delete/B [0100000000020000][v0] copy.nsp",
		"notes.txt",
		"sub/B [0100000000020000][v0].xci",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("tree:\n%s", strings.Join(got, "\n"))
	}
	if len(b.built) != 1 || len(b.built[0]) != 3 {
		t.Errorf("built %v", b.built)
	}
	// After the rescan the trash folder is ignored.
	if r.Summary.Excluded != 5 {
		t.Errorf("excluded %d", r.Summary.Excluded)
	}
	if !strings.Contains(strings.Join(stages, ","), "rescan") {
		t.Errorf("stages %v", stages)
	}
	for _, a := range r.Actions {
		if a.Kind == "trash" && len(a.Moved) != 1 {
			t.Errorf("moved %+v", a)
		}
	}
}

func TestRunApplyFailedMergeKeepsSources(t *testing.T) {
	root := library(t)
	r, err := Run(context.Background(), Options{Folders: []string{root}, Apply: true, Merge: true},
		Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{fail: true}, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	// Only A is merged: B's NSP is covered by B's XCI (left alone, cleanup is off).
	if r.Summary.Failed != 1 || r.Summary.SkippedActs != 4 {
		t.Fatalf("summary %+v", r.Summary)
	}
	if _, err := os.Stat(filepath.Join(root, "_to_delete")); !os.IsNotExist(err) {
		t.Error("trash folder created although nothing was moved")
	}
}

func blockedReasons(r *Report) map[int]string {
	out := map[int]string{}
	for _, a := range r.Actions {
		if a.Status == StatusBlocked {
			out[a.ID] = a.BlockedReason
		}
	}
	return out
}

func TestPreflightBlocks(t *testing.T) {
	t.Run("no builder", func(t *testing.T) {
		root := library(t)
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Merge: true}, Deps{Scanner: &fakeScanner{}, FreeSpace: bigFree})
		if br := blockedReasons(r); len(br) != 5 || !strings.Contains(br[1], "keys") || !strings.Contains(br[3], "depends on blocked action 1") {
			t.Fatalf("%v", br)
		}
		if r.Options.BuilderReady {
			t.Error("builder ready")
		}
	})
	t.Run("output exists and part", func(t *testing.T) {
		// The existing files are in the output folder, which is not scanned
		// (a scanned XCI of the game would be extended instead).
		root, out := library(t), t.TempDir()
		write(t, filepath.Join(out, "A [0100000000010000][v0].xci.part"), 1)
		write(t, filepath.Join(out, "A [0100000000010000][v0].xci"), 1)
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Merge: true, OutputFolder: out}, Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, FreeSpace: bigFree})
		var reasons []string
		for _, a := range r.Actions {
			if a.Kind == "merge" && strings.Contains(a.Output, "A [") {
				reasons = append(reasons, a.BlockedReason)
			}
		}
		if len(reasons) != 1 || !strings.Contains(reasons[0], "already exists") {
			t.Fatalf("%v", reasons)
		}
	})
	t.Run("part only", func(t *testing.T) {
		root := library(t)
		write(t, filepath.Join(root, "A [0100000000010000][v0].xci.part"), 1)
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Merge: true}, Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, FreeSpace: bigFree})
		if br := blockedReasons(r); !strings.Contains(br[1], "partial") {
			t.Fatalf("%v", br)
		}
	})
	t.Run("nsz and collisions", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, "A [0100000000010000][v0].nsz"), 10)
		write(t, filepath.Join(root, "B [0100000000020000][v0].nsp"), 10)
		write(t, filepath.Join(root, "C [0100000000030000][v0].nsp"), 10)
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Merge: true, OutputName: "{BASE_NAME}"},
			Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, FreeSpace: bigFree})
		if br := blockedReasons(r); !strings.Contains(br[1], "NSZ") || len(br) != 2 {
			t.Fatalf("%v", br)
		}
	})
	t.Run("same output", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, "B [0100000000020000][v0].nsp"), 10)
		write(t, filepath.Join(root, "C [0100000000030000][v0].nsp"), 10)
		sc := &namedScanner{fakeScanner{}, map[string]string{"0100000000020000": "Same", "0100000000030000": "Same"}}
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Merge: true, OutputName: "{TITLE_NAME}"},
			Deps{Scanner: sc, Builder: &fakeBuilder{}, FreeSpace: bigFree})
		// The planner gives colliding names a " (2)" suffix.
		if br := blockedReasons(r); len(br) != 0 || filepath.Base(r.Actions[0].Output) != "Same.xci" || filepath.Base(r.Actions[1].Output) != "Same (2).xci" {
			t.Fatalf("%v %+v", br, r.Actions)
		}
		// Preflight still blocks a duplicate output it is given.
		dup := []ActionReport{
			{ID: 1, Kind: "merge", Sources: []string{filepath.Join(root, "B [0100000000020000][v0].nsp")}, Output: filepath.Join(root, "x.xci")},
			{ID: 2, Kind: "merge", Sources: []string{filepath.Join(root, "C [0100000000030000][v0].nsp")}, Output: filepath.Join(root, "x.xci")},
		}
		preflight(dup, Options{}, Deps{Builder: &fakeBuilder{}, FreeSpace: bigFree, SameVolume: SameVolume})
		if dup[1].Status != StatusBlocked || !strings.Contains(dup[1].BlockedReason, "same output file as action 1") {
			t.Fatalf("%+v", dup[1])
		}
	})
	t.Run("missing output folder and space", func(t *testing.T) {
		root := library(t)
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Merge: true, OutputFolder: filepath.Join(root, "nope")},
			Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, FreeSpace: bigFree})
		if br := blockedReasons(r); !strings.Contains(br[1], "does not exist") {
			t.Fatalf("%v", br)
		}
		r, _ = Run(context.Background(), Options{Folders: []string{root}, Merge: true, OutputFolder: filepath.Join(root, "notes.txt")},
			Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, FreeSpace: bigFree})
		if br := blockedReasons(r); !strings.Contains(br[1], "not a folder") {
			t.Fatalf("%v", br)
		}
		r, _ = Run(context.Background(), Options{Folders: []string{root}, Merge: true},
			Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, FreeSpace: func(string) (uint64, error) { return 1000, nil }})
		if br := blockedReasons(r); !strings.Contains(br[1], "free space") || r.Space[0].OK {
			t.Fatalf("%v %+v", br, r.Space)
		}
		r, _ = Run(context.Background(), Options{Folders: []string{root}, Merge: true},
			Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, FreeSpace: func(string) (uint64, error) { return 0, errors.New("n/a") }})
		if len(blockedReasons(r)) != 0 || r.Space[0].Known {
			t.Fatalf("unknown space should not block: %+v", r.Space)
		}
	})
	t.Run("trash on another drive", func(t *testing.T) {
		root := library(t)
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Cleanup: true},
			Deps{Scanner: &fakeScanner{}, SameVolume: func(a, b string) bool { return false }})
		br := blockedReasons(r)
		if len(br) != 2 {
			t.Fatalf("%v", br)
		}
		for _, why := range br {
			if !strings.Contains(why, "another drive") {
				t.Fatal(why)
			}
		}
	})
	t.Run("trash path is a file", func(t *testing.T) {
		root := library(t)
		write(t, filepath.Join(root, "bin"), 1)
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Cleanup: true, TrashFolder: "bin"},
			Deps{Scanner: &fakeScanner{}})
		if br := blockedReasons(r); len(br) != 2 {
			t.Fatalf("%v", br)
		}
	})
	t.Run("source vanished and trim", func(t *testing.T) {
		root := t.TempDir()
		sc := ScanInput{Entries: []ScanEntry{
			{Path: filepath.Join(root, "gone [0100000000010000][v0].xci"), TitleID: tBase},
			{Path: filepath.Join(root, "gone2 [0100000000010000][v0].nsp"), TitleID: tBase},
		}}
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Cleanup: true, Trim: true},
			Deps{Scanner: staticScanner(sc), Inspect: func(string) (int64, error) { return 10, nil }})
		br := blockedReasons(r)
		if len(br) != 2 || !strings.Contains(br[1], "no longer exists") || !strings.Contains(br[2], "no longer exists") {
			t.Fatalf("%v", br)
		}
	})
	t.Run("apply probes writability", func(t *testing.T) {
		if os.Geteuid() == 0 || runtime.GOOS == "windows" {
			t.Skip("root and Windows ignore directory permission bits")
		}
		root := library(t)
		out := filepath.Join(root, "ro")
		if err := os.Mkdir(out, 0o555); err != nil {
			t.Fatal(err)
		}
		r, _ := Run(context.Background(), Options{Folders: []string{root}, Apply: true, Merge: true, OutputFolder: out},
			Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, FreeSpace: bigFree})
		if br := blockedReasons(r); !strings.Contains(br[1], "not writable") {
			t.Fatalf("%v", br)
		}
	})
}

type staticScanner ScanInput

func (s staticScanner) Scan([]string) (ScanInput, error) { return ScanInput(s), nil }

type namedScanner struct {
	fakeScanner
	names map[string]string
}

func (n *namedScanner) Scan(f []string) (ScanInput, error) {
	in, err := n.fakeScanner.Scan(f)
	in.TitleNames = n.names
	return in, err
}

func TestRunErrors(t *testing.T) {
	if _, err := Run(context.Background(), Options{Folders: []string{"x"}}, Deps{}); err == nil {
		t.Error("no scanner")
	}
	if _, err := Run(context.Background(), Options{}, Deps{Scanner: &fakeScanner{}}); err == nil {
		t.Error("no folders")
	}
	if _, err := Run(context.Background(), Options{Folders: []string{"x"}, TrashFolder: "../x"}, Deps{Scanner: &fakeScanner{}}); err == nil {
		t.Error("bad trash")
	}
	if _, err := Run(context.Background(), Options{Folders: []string{"x"}, OutputName: "{VERSION}"}, Deps{Scanner: &fakeScanner{}}); err == nil {
		t.Error("bad template")
	}
	if _, err := Run(nil, Options{Folders: []string{"x"}}, Deps{Scanner: &fakeScanner{err: errors.New("disk")}}); err == nil || !strings.Contains(err.Error(), "disk") { //nolint:staticcheck
		t.Errorf("scan error: %v", err)
	}
}

type flakyScanner struct {
	fakeScanner
}

func (f *flakyScanner) Scan(folders []string) (ScanInput, error) {
	if f.calls >= 1 {
		f.calls++
		return ScanInput{}, errors.New("second scan broke")
	}
	return f.fakeScanner.Scan(folders)
}

func TestRunRescanFailureAndCancel(t *testing.T) {
	root := library(t)
	r, err := Run(context.Background(), Options{Folders: []string{root}, Apply: true, Cleanup: true},
		Deps{Scanner: &flakyScanner{}})
	if err != nil || len(r.Errors) != 1 || r.Summary.Done != 2 {
		t.Fatalf("%v %+v %+v", err, r.Errors, r.Summary)
	}
	root = library(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err = Run(ctx, Options{Folders: []string{root}, Apply: true, Cleanup: true}, Deps{Scanner: &fakeScanner{}})
	if err != nil || r.Summary.SkippedActs != 2 || r.Summary.Done != 0 {
		t.Fatalf("%v %+v", err, r.Summary)
	}
}

func TestRunUnpackStage(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "a.zip"), 5)
	write(t, filepath.Join(root, "set.part1.rar"), 5)
	write(t, filepath.Join(root, "set.part2.rar"), 5)
	write(t, filepath.Join(root, "x.7z.001"), 5)
	write(t, filepath.Join(root, "x.7z.002"), 5)
	write(t, filepath.Join(root, "old.r00"), 5)
	write(t, filepath.Join(root, "bad.7z"), 5)
	write(t, filepath.Join(root, "deep", "d.zip"), 5)
	write(t, filepath.Join(root, "_to_delete", "t.zip"), 5)
	unpack := func(archive, dest string) ([]string, error) {
		if strings.HasSuffix(archive, "bad.7z") {
			return nil, errors.New("corrupt")
		}
		out := filepath.Join(dest, "U "+strings.TrimSuffix(filepath.Base(archive), filepath.Ext(archive))+" [0100000000010000][v0].nsp")
		return []string{out}, os.WriteFile(out, []byte("n"), 0o644)
	}

	// plan: archives listed, nothing unpacked, warning
	r, err := Run(context.Background(), Options{Folders: []string{root}, Recursive: false, Unpack: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Unpack: unpack})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range r.Archives {
		names = append(names, filepath.Base(a.Path)+":"+a.Status)
	}
	if strings.Join(names, ",") != "a.zip:planned,bad.7z:planned,set.part1.rar:planned,x.7z.001:planned" || len(r.Warnings) != 1 {
		t.Fatalf("%v %v", names, r.Warnings)
	}

	// apply, recursive
	r, err = Run(context.Background(), Options{Folders: []string{root}, Recursive: true, Apply: true, Unpack: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Unpack: unpack})
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]ArchiveReport{}
	for _, a := range r.Archives {
		status[filepath.Base(a.Path)] = a
	}
	if len(status) != 5 || status["bad.7z"].Status != StatusFailed || status["a.zip"].TrashedTo == "" ||
		status["set.part1.rar"].TrashedTo == "" || len(status["set.part1.rar"].TrashedVolumes) != 1 ||
		status["d.zip"].Status != StatusDone {
		t.Fatalf("%+v", status)
	}
	if _, err := os.Stat(filepath.Join(root, "_to_delete", "a.zip")); err != nil {
		t.Error("archive not moved to trash")
	}
	// a unpacked volume set moves with all of its volumes
	for _, n := range []string{"set.part1.rar", "set.part2.rar"} {
		if _, err := os.Stat(filepath.Join(root, "_to_delete", n)); err != nil {
			t.Errorf("%s not moved to trash", n)
		}
		if _, err := os.Stat(filepath.Join(root, n)); err == nil {
			t.Errorf("%s left behind", n)
		}
	}

	// archive trash on another drive is kept
	root2 := t.TempDir()
	write(t, filepath.Join(root2, "a.zip"), 5)
	r, _ = Run(context.Background(), Options{Folders: []string{root2}, Apply: true, Unpack: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Unpack: unpack, SameVolume: func(a, b string) bool { return false }})
	if r.Archives[0].Status != StatusDone || !strings.Contains(r.Archives[0].Error, "another drive") {
		t.Fatalf("%+v", r.Archives)
	}
	// trash folder blocked by a file
	root3 := t.TempDir()
	write(t, filepath.Join(root3, "a.zip"), 5)
	write(t, filepath.Join(root3, "_to_delete"), 1)
	r, _ = Run(context.Background(), Options{Folders: []string{root3}, Apply: true, Unpack: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Unpack: unpack})
	if !strings.Contains(r.Archives[0].Error, "trash folder failed") {
		t.Fatalf("%+v", r.Archives)
	}
	// cancelled before unpack
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, _ = Run(ctx, Options{Folders: []string{root3}, Apply: true, Unpack: true}, Deps{Scanner: &fakeScanner{}, Unpack: unpack})
	if r.Archives[0].Status != StatusSkipped {
		t.Fatalf("%+v", r.Archives)
	}
}

func TestFindArchivesUnreadableRoot(t *testing.T) {
	out, warn := FindArchives([]string{filepath.Join(t.TempDir(), "missing")}, true, nil)
	if len(out) != 0 || len(warn) != 1 {
		t.Fatalf("%v %v", out, warn)
	}
	if existingAncestor(filepath.Join(t.TempDir(), "a", "b")) == "" {
		t.Error("existingAncestor")
	}
}

func TestRunPeanuts(t *testing.T) {
	list, err := peanuts.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	e := list.Entries[0]
	root := t.TempDir()
	write(t, filepath.Join(root, fmt.Sprintf("P [%s][v0].nsp", e.TitleID)), 1)
	write(t, filepath.Join(root, fmt.Sprintf("P [%s800][v999999].nsp", e.TitleID[:13])), 1)
	r, err := Run(context.Background(), Options{Folders: []string{root}, Peanuts: list, PeanutsSource: peanuts.OriginSnapshot,
		PeanutsNote: "n", PeanutsIncludeMissing: true}, Deps{Scanner: &fakeScanner{}, Now: func() time.Time { return time.Unix(0, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	p := r.Peanuts
	if p == nil || p.VersionMismatches != 1 || p.NotInLibrary != len(list.Entries)-1 || p.Note != "n" || p.Source != "snapshot" {
		t.Fatalf("%+v", p)
	}
	if len(p.SupportedInLibrary) != 1 || p.SupportedInLibrary[0] != strings.ToUpper(e.TitleID) {
		t.Errorf("supported_in_library %v", p.SupportedInLibrary)
	}
	f := p.Flags[0]
	if f.Kind != "version-mismatch" || f.Have != 999999 || f.TitleID != strings.ToUpper(e.TitleID) || f.Direction != "newer" || len(f.Supported) == 0 {
		t.Errorf("%+v", f)
	}
	var buf bytes.Buffer
	if err := WriteText(&buf, r, TextOptions{Peanuts: true, Skipped: true, MissingList: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "MISMATCH") || !strings.Contains(buf.String(), "MISSING") || !strings.Contains(buf.String(), "PLAN") {
		t.Error(buf.String())
	}
	if CheckPeanuts(nil, "", nil, true) != nil {
		t.Error("nil list")
	}
}

func TestWriteTextHidesMissingListByDefault(t *testing.T) {
	r := &Report{Mode: ModePlan, Peanuts: &PeanutsReport{Source: "snapshot", AppVersion: "1", NotInLibrary: 2,
		Flags: []PeanutsFlag{{Kind: "not-in-library", TitleID: "A", Name: "A", Message: "m"}}}}
	var buf bytes.Buffer
	if err := WriteText(&buf, r, TextOptions{Peanuts: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "MISSING") || !strings.Contains(buf.String(), "--peanuts-flags") {
		t.Fatalf("%s", buf.String())
	}
}

func TestRunSkipsArchivesAlreadyInLibrary(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "dup.zip"), 5)
	write(t, filepath.Join(root, "new.zip"), 5)
	write(t, filepath.Join(root, "enc.zip"), 5)
	write(t, filepath.Join(root, "saves.zip"), 5)
	write(t, filepath.Join(root, "XCI", "Game.xci"), 40)
	write(t, filepath.Join(root, "other", "Game DLC.nsp"), 7)
	unpackCalls := map[string]int{}
	unpack := func(archive, dest string) ([]string, error) {
		unpackCalls[filepath.Base(archive)]++
		return nil, nil
	}
	list := func(archive string) ([]ArchiveEntry, error) {
		switch filepath.Base(archive) {
		case "dup.zip":
			return []ArchiveEntry{{Name: "game.XCI", Size: 40}, {Name: "Game DLC.nsp", Size: 7}}, nil
		case "new.zip":
			return []ArchiveEntry{{Name: "Game.xci", Size: 40}, {Name: "Game Update.nsp", Size: 9}}, nil
		case "saves.zip":
			return nil, nil
		}
		return nil, errors.New("password protected")
	}
	deps := Deps{Scanner: &fakeScanner{}, Unpack: unpack, ListArchive: list}

	r, err := Run(context.Background(), Options{Folders: []string{root}, Recursive: true, Unpack: true}, deps)
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]ArchiveReport{}
	for _, a := range r.Archives {
		status[filepath.Base(a.Path)] = a
	}
	if a := status["dup.zip"]; a.Status != StatusSkipped || a.Reason == "" {
		t.Errorf("dup.zip: %+v", a)
	}
	if a := status["saves.zip"]; a.Status != StatusSkipped || !strings.Contains(a.Reason, "no NSP") {
		t.Errorf("saves.zip: %+v", a)
	}
	if status["new.zip"].Status != StatusPlanned || status["enc.zip"].Status != StatusPlanned {
		t.Errorf("new/enc must stay planned: %+v", r.Archives)
	}
	warned := false
	for _, w := range r.Warnings {
		if strings.Contains(w, "2 archive(s) will be unpacked") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("warning should count only archives that will unpack: %v", r.Warnings)
	}

	r, err = Run(context.Background(), Options{Folders: []string{root}, Recursive: true, Apply: true, Unpack: true, Cleanup: true}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if unpackCalls["dup.zip"] != 0 || unpackCalls["new.zip"] != 1 || unpackCalls["enc.zip"] != 1 {
		t.Errorf("unpack calls %v", unpackCalls)
	}
	if _, err := os.Stat(filepath.Join(root, "dup.zip")); err == nil {
		t.Error("with cleanup on, an archive already in the library goes to the trash folder")
	}
	if _, err := os.Stat(filepath.Join(root, "_to_delete", "dup.zip")); err != nil {
		t.Errorf("dup.zip should be in the trash folder: %v", err)
	}

	// Without ListArchive nothing is skipped (a new file, so the processed-archives record does not match it).
	write(t, filepath.Join(root, "dup.zip"), 6)
	deps.ListArchive = nil
	unpackCalls = map[string]int{}
	if _, err := Run(context.Background(), Options{Folders: []string{root}, Recursive: true, Apply: true, Unpack: true}, deps); err != nil {
		t.Fatal(err)
	}
	if unpackCalls["dup.zip"] != 1 {
		t.Errorf("without a lister dup.zip should unpack: %v", unpackCalls)
	}
}

func TestPreflightBlocksUnreadableXCISource(t *testing.T) {
	root := t.TempDir()
	xci := write(t, filepath.Join(root, "Game.xci"), 10)
	nsp := write(t, filepath.Join(root, "Dlc.nsp"), 10)
	acts := []ActionReport{
		{ID: 1, Kind: "merge", Sources: []string{xci, nsp}, Output: filepath.Join(root, "Game (2).xci")},
		{ID: 2, Kind: "trash", Sources: []string{xci}, After: 1},
	}
	opts := Options{unreadableXCI: map[string]string{pathKey(xci): "XCI is truncated"}}
	preflight(acts, opts, Deps{Builder: &fakeBuilder{}, FreeSpace: bigFree, SameVolume: SameVolume})
	if acts[0].Status != StatusBlocked || !strings.Contains(acts[0].BlockedReason, "truncated or damaged") {
		t.Fatalf("%+v", acts[0])
	}
	if acts[1].Status != StatusBlocked {
		t.Errorf("the trash that depends on the blocked merge must be blocked too: %+v", acts[1])
	}
}

func TestRunOnlyAndSelectedLimitTheRun(t *testing.T) {
	deps := func() Deps { return Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, FreeSpace: bigFree} }
	byStatus := func(r *Report) map[string]int {
		m := map[string]int{}
		for _, a := range r.Actions {
			m[a.Kind+":"+a.Status]++
		}
		return m
	}

	// Plan with --only: game A's actions stay planned, game B's trash is skipped.
	root := library(t)
	r, err := Run(context.Background(), Options{Folders: []string{root}, Merge: true, Cleanup: true, Only: "0100000000010000"}, deps())
	if err != nil {
		t.Fatal(err)
	}
	got := byStatus(r)
	if got["merge:planned"] != 1 || got["trash:skipped"] != 1 || got["trash:planned"] == 0 {
		t.Fatalf("plan with Only: %v", got)
	}
	for _, a := range r.Actions {
		if a.Key == "" {
			t.Errorf("action %d has no key", a.ID)
		}
		if a.Status == StatusSkipped && a.BlockedReason != "not selected" {
			t.Errorf("action %d: %q", a.ID, a.BlockedReason)
		}
	}

	// Apply with --only changes only game A.
	r, err = Run(context.Background(), Options{Folders: []string{root}, Merge: true, Cleanup: true, Apply: true, Only: "0100000000010000"}, deps())
	if err != nil {
		t.Fatal(err)
	}
	if got := byStatus(r); got["merge:done"] != 1 || got["trash:skipped"] != 1 || got["trash:failed"] != 0 {
		t.Fatalf("apply with Only: %v", got)
	}
	if _, err := os.Stat(filepath.Join(root, "sub", "B [0100000000020000][v0] copy.nsp")); err != nil {
		t.Errorf("game B's NSP must be untouched: %v", err)
	}

	// Selected keys: pick one planned action from a fresh plan; everything else is skipped.
	root = library(t)
	full, err := Run(context.Background(), Options{Folders: []string{root}, Merge: true, Cleanup: true}, deps())
	if err != nil {
		t.Fatal(err)
	}
	var trashKey string
	for _, a := range full.Actions {
		if a.Kind == "trash" && a.After == 0 {
			trashKey = a.Key
		}
	}
	if trashKey == "" {
		t.Fatalf("no standalone trash action in %+v", full.Actions)
	}
	r, err = Run(context.Background(), Options{Folders: []string{root}, Merge: true, Cleanup: true, Selected: []string{trashKey}}, deps())
	if err != nil {
		t.Fatal(err)
	}
	planned := 0
	for _, a := range r.Actions {
		if a.Status == StatusPlanned {
			planned++
			if a.Key != trashKey {
				t.Errorf("unexpected planned action %+v", a)
			}
		}
	}
	if planned != 1 {
		t.Errorf("planned %d, want 1: %v", planned, byStatus(r))
	}
	r, err = Run(context.Background(), Options{Folders: []string{root}, Merge: true, Cleanup: true, Selected: []string{}}, deps())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range r.Actions {
		if a.Status != StatusSkipped {
			t.Errorf("an empty selection must skip everything: %+v", a)
		}
	}
}

func TestVolumeFiles(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{
		"g.part1.rar", "g.part2.rar", "g.part3.rar", "g.part10.rar", "other.part2.rar", "gx.part2.rar",
		"old.rar", "old.r00", "old.r01", "oldx.r00", "single.rar", "plain.zip",
	} {
		write(t, filepath.Join(dir, n), 1)
	}
	names := func(first string) string {
		var out []string
		for _, p := range volumeFiles(filepath.Join(dir, first)) {
			out = append(out, filepath.Base(p))
		}
		return strings.Join(out, ",")
	}
	cases := map[string]string{
		"g.part1.rar": "g.part1.rar,g.part10.rar,g.part2.rar,g.part3.rar",
		"old.rar":     "old.rar,old.r00,old.r01",
		"single.rar":  "single.rar",
		"plain.zip":   "plain.zip",
	}
	for first, want := range cases {
		if got := names(first); got != want {
			t.Errorf("%s: got %s want %s", first, got, want)
		}
	}
}

func TestRunSkipsFilesThatAreNotArchives(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "empty.zip"), 0)
	write(t, filepath.Join(root, "._stub.zip"), 5)
	write(t, filepath.Join(root, "broken.zip"), 5)
	unpackCalls := map[string]int{}
	unpack := func(archive, dest string) ([]string, error) {
		unpackCalls[filepath.Base(archive)]++
		return nil, nil
	}
	list := func(archive string) ([]ArchiveEntry, error) {
		switch filepath.Base(archive) {
		case "._stub.zip":
			return nil, errors.New("zip: not a valid zip file")
		}
		return nil, errors.New("password protected")
	}
	deps := Deps{Scanner: &fakeScanner{}, Unpack: unpack, ListArchive: list}
	for _, apply := range []bool{false, true} {
		r, err := Run(context.Background(), Options{Folders: []string{root}, Recursive: true, Apply: apply, Unpack: true}, deps)
		if err != nil {
			t.Fatal(err)
		}
		status := map[string]ArchiveReport{}
		for _, a := range r.Archives {
			status[filepath.Base(a.Path)] = a
		}
		if status["empty.zip"].Status != StatusSkipped || status["._stub.zip"].Status != StatusSkipped {
			t.Errorf("apply=%v: empty and stub files must be skipped: %+v", apply, r.Archives)
		}
		if status["broken.zip"].Status == StatusSkipped {
			t.Errorf("apply=%v: an unreadable-for-other-reasons archive must still go to the unpack stage: %+v", apply, status["broken.zip"])
		}
	}
	if unpackCalls["empty.zip"] != 0 || unpackCalls["._stub.zip"] != 0 || unpackCalls["broken.zip"] != 1 {
		t.Errorf("unpack calls %v", unpackCalls)
	}
}
