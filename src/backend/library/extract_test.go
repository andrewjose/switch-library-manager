package library

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zipOf writes a real .zip holding the named files (each filled with 1s of
// the given size), nested in a folder as downloads often are.
func zipOf(t *testing.T, path string, files map[string]int) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, size := range files {
		w, err := zw.Create("release/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(bytes.Repeat([]byte{1}, size)); err != nil {
			t.Fatal(err)
		}
	}
	if w, err := zw.Create("release/readme.txt"); err == nil {
		_, _ = w.Write([]byte("nfo"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// countingUnpack wraps the real unpacker and counts calls.
type countingUnpack struct{ calls int }

func (c *countingUnpack) unpack(archive, dest string) ([]string, error) {
	c.calls++
	return UnpackArchive(archive, dest)
}

const (
	gameXCI = "G [0100000000010000][v0].xci"
	gameUpd = "G Up [0100000000010800][v65536].nsp"
	gameDLC = "G DLC [0100000000011001][v0].nsp"
)

// inboxFixture: a library with the game's XCI (base only), an inbox with a
// zip holding the game's update and a loose DLC NSP.
func inboxFixture(t *testing.T) (lib, inbox string) {
	t.Helper()
	base := t.TempDir()
	lib, inbox = filepath.Join(base, "XCI"), filepath.Join(base, "Inbox")
	write(t, filepath.Join(lib, gameXCI), 200)
	zipOf(t, filepath.Join(inbox, "G update.zip"), map[string]int{gameUpd: 20})
	write(t, filepath.Join(inbox, gameDLC), 10)
	return lib, inbox
}

func treeOf(t *testing.T, roots ...string) string {
	t.Helper()
	var all []string
	for _, r := range roots {
		for _, p := range listTree(t, r) {
			all = append(all, filepath.Base(r)+"/"+p)
		}
	}
	return strings.Join(all, "|")
}

func noStaging(t *testing.T, root string) {
	t.Helper()
	for _, p := range listTree(t, root) {
		if InStaging(p) {
			t.Fatalf("staging left behind: %s", p)
		}
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), StagingPrefix) {
			t.Fatalf("empty staging folder left behind: %s", e.Name())
		}
	}
}

func TestExtractIsIdempotentAndLeavesArchives(t *testing.T) {
	lib, inbox := inboxFixture(t)
	cu := &countingUnpack{}
	deps := Deps{Unpack: cu.unpack, ListArchive: ListArchive, FreeSpace: bigFree}
	opts := ExtractOptions{Inbox: []string{inbox}, Known: []string{lib, inbox}, Recursive: true}

	// Dry run: reports, writes nothing.
	before := treeOf(t, lib, inbox)
	dry := opts
	dry.DryRun = true
	r, err := Extract(context.Background(), dry, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Archives) != 1 || r.Archives[0].Status != StatusPlanned || r.Archives[0].Bytes != 20 || r.Summary.Planned != 1 || r.Summary.Files != 1 {
		t.Fatalf("dry run %+v", r)
	}
	if got := treeOf(t, lib, inbox); got != before || cu.calls != 0 {
		t.Fatalf("dry run changed the disk: %s (calls %d)", got, cu.calls)
	}

	r, err = Extract(context.Background(), opts, deps)
	if err != nil {
		t.Fatal(err)
	}
	a := r.Archives[0]
	if a.Status != StatusDone || len(a.Extracted) != 1 || filepath.Base(a.Extracted[0]) != gameUpd || a.Bytes != 20 || r.Summary.Done != 1 {
		t.Fatalf("extract %+v", r)
	}
	want := "XCI/" + gameXCI + "|Inbox/G DLC [0100000000011001][v0].nsp|Inbox/G Up [0100000000010800][v65536].nsp|Inbox/G update.zip"
	if got := treeOf(t, lib, inbox); got != want {
		t.Fatalf("tree %s", got)
	}
	noStaging(t, inbox)

	// Again: nothing is extracted twice.
	r, err = Extract(context.Background(), opts, deps)
	if err != nil {
		t.Fatal(err)
	}
	if r.Archives[0].Status != StatusSkipped || !strings.Contains(r.Archives[0].Reason, "already extracted") || cu.calls != 1 {
		t.Fatalf("second extract %+v calls %d", r.Archives, cu.calls)
	}
	if got := treeOf(t, lib, inbox); got != want {
		t.Fatalf("tree after second run %s", got)
	}
}

func TestInboxPlanAfterExtractSeesFilesAndChangesNothing(t *testing.T) {
	lib, inbox := inboxFixture(t)
	deps := Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: bigFree}
	if _, err := Extract(context.Background(), ExtractOptions{Inbox: []string{inbox}, Known: []string{lib, inbox}}, deps); err != nil {
		t.Fatal(err)
	}
	before := treeOf(t, lib, inbox)
	r, err := Run(context.Background(), Options{Inbox: inbox, LibraryFolder: lib, Recursive: true,
		Unpack: true, Merge: true, Cleanup: true, Trim: true}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if got := treeOf(t, lib, inbox); got != before {
		t.Fatalf("plan changed the disk:\n%s\n%s", before, got)
	}
	if len(r.Folders) != 2 || r.Folders[0] != lib || r.Folders[1] != inbox || r.Options.OutputFolder != lib || r.Options.Inbox != inbox {
		t.Fatalf("folders %v options %+v", r.Folders, r.Options)
	}
	if r.Summary.Merges != 1 {
		t.Fatalf("actions %+v", r.Actions)
	}
	m := r.Actions[0]
	if m.Kind != "merge" || len(m.Sources) != 3 || m.Sources[0] != filepath.Join(lib, gameXCI) ||
		m.Output != filepath.Join(lib, "G [0100000000010000][v65536].xci") {
		t.Fatalf("merge %+v", m)
	}
	srcs := strings.Join(m.Sources, "|")
	if !strings.Contains(srcs, gameUpd) || !strings.Contains(srcs, gameDLC) {
		t.Fatalf("the plan does not see the extracted update: %v", m.Sources)
	}
	if len(r.Archives) != 1 || r.Archives[0].Status != StatusSkipped || !strings.Contains(r.Archives[0].Reason, "will be moved to the trash folder") {
		t.Fatalf("archives %+v", r.Archives)
	}
	for _, w := range r.Warnings {
		if strings.Contains(w, "not in this plan") {
			t.Errorf("the archive's contents are in the plan: %q", w)
		}
	}
}

func TestInboxPlanWithoutExtractHintsAtExtract(t *testing.T) {
	lib, inbox := inboxFixture(t)
	r, err := Run(context.Background(), Options{Inbox: inbox, LibraryFolder: lib, Unpack: true, Merge: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "--extract") {
		t.Fatalf("warnings %v", r.Warnings)
	}
}

func TestInboxPlanWithExtractInOneRun(t *testing.T) {
	lib, inbox := inboxFixture(t)
	r, err := Run(context.Background(), Options{Inbox: inbox, LibraryFolder: lib, Extract: true, Unpack: true, Merge: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Builder: &fakeBuilder{}, Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	if r.Mode != ModePlan || r.Extract == nil || r.Extract.Summary.Done != 1 || !r.Options.Extract {
		t.Fatalf("report %+v", r)
	}
	if !strings.Contains(r.Archives[0].Reason, "contents extracted by the extract phase") {
		t.Fatalf("archive %+v", r.Archives[0])
	}
	if r.Summary.Merges != 1 || len(r.Actions[0].Sources) != 3 {
		t.Fatalf("actions %+v", r.Actions)
	}
	// Only the extracted file was added; nothing moved.
	want := "XCI/" + gameXCI + "|Inbox/G DLC [0100000000011001][v0].nsp|Inbox/G Up [0100000000010800][v65536].nsp|Inbox/G update.zip"
	if got := treeOf(t, lib, inbox); got != want {
		t.Fatalf("tree %s", got)
	}
	var out bytes.Buffer
	if err := WriteText(&out, r, TextOptions{}); err != nil || !strings.Contains(out.String(), "Extract phase") || !strings.Contains(out.String(), "Inbox: ") {
		t.Fatalf("%v %s", err, out.String())
	}
}

func TestInboxApplyBuildsIntoLibraryAndTrashesSources(t *testing.T) {
	lib, inbox := inboxFixture(t)
	b := &fakeBuilder{}
	r, err := Run(context.Background(), Options{Inbox: inbox, LibraryFolder: lib, Extract: true, Apply: true, Recursive: true,
		Unpack: true, Merge: true, Cleanup: true, Trim: true},
		Deps{Scanner: &fakeScanner{}, Builder: b, Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	if len(b.built) != 1 || r.Summary.Failed != 0 || r.Summary.Done != 4 {
		t.Fatalf("built %v summary %+v actions %+v", b.built, r.Summary, r.Actions)
	}
	if r.Archives[0].TrashedTo == "" {
		t.Fatalf("archive %+v", r.Archives[0])
	}
	want := strings.Join([]string{
		"XCI/G [0100000000010000][v65536].xci",
		"XCI/_to_delete/" + gameXCI,
		"Inbox/_to_delete/" + gameDLC,
		"Inbox/_to_delete/" + gameUpd,
		"Inbox/_to_delete/G update.zip",
	}, "|")
	got := treeOf(t, lib, inbox)
	gotSorted := strings.Split(got, "|")
	wantSorted := strings.Split(want, "|")
	if len(gotSorted) != len(wantSorted) {
		t.Fatalf("tree %s", got)
	}
	for _, w := range wantSorted {
		if !strings.Contains("|"+got+"|", "|"+w+"|") {
			t.Fatalf("missing %s in %s", w, got)
		}
	}
	noStaging(t, inbox)

	// A second run finds nothing to do.
	r, err = Run(context.Background(), Options{Inbox: inbox, LibraryFolder: lib, Extract: true, Apply: true, Recursive: true,
		Unpack: true, Merge: true, Cleanup: true, Trim: true},
		Deps{Scanner: &fakeScanner{}, Builder: b, Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Actions) != 0 || len(r.Extract.Archives) != 0 || len(b.built) != 1 {
		t.Fatalf("second run %+v", r)
	}
}

func TestExtractFailureLeavesInboxAsItWas(t *testing.T) {
	_, inbox := inboxFixture(t)
	before := treeOf(t, inbox)
	failing := func(archive, dest string) ([]string, error) {
		// Writes one complete file into the staging folder, then fails.
		p := filepath.Join(dest, gameUpd)
		if err := os.WriteFile(p, bytes.Repeat([]byte{1}, 20), 0o644); err != nil {
			return nil, err
		}
		return []string{p}, errors.New("crc mismatch")
	}
	r, err := Extract(context.Background(), ExtractOptions{Inbox: []string{inbox}},
		Deps{Unpack: failing, ListArchive: ListArchive, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	if r.Archives[0].Status != StatusFailed || !strings.Contains(r.Archives[0].Error, "crc") || r.Summary.Failed != 1 {
		t.Fatalf("%+v", r.Archives)
	}
	if got := treeOf(t, inbox); got != before {
		t.Fatalf("inbox changed: %s", got)
	}
	noStaging(t, inbox)

	// In a run, the failed archive is not unpacked a second time.
	lib := filepath.Join(filepath.Dir(inbox), "XCI")
	calls := 0
	r2, err := Run(context.Background(), Options{Inbox: inbox, LibraryFolder: lib, Extract: true, Apply: true, Unpack: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Unpack: func(a, d string) ([]string, error) { calls++; return failing(a, d) }, ListArchive: ListArchive, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || r2.Archives[0].Status != StatusSkipped || !strings.Contains(r2.Archives[0].Reason, "not extracted") {
		t.Fatalf("calls %d archives %+v", calls, r2.Archives)
	}
	if _, err := os.Stat(filepath.Join(inbox, "G update.zip")); err != nil {
		t.Error("a failed archive must stay in the inbox")
	}
}

func TestExtractRefusesToOverwriteAndKeepsSameFiles(t *testing.T) {
	inbox := t.TempDir()
	zipOf(t, filepath.Join(inbox, "a.zip"), map[string]int{"A [0100000000010000][v0].nsp": 30})
	write(t, filepath.Join(inbox, "A [0100000000010000][v0].nsp"), 31) // same name, other size
	deps := Deps{Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: bigFree}
	r, err := Extract(context.Background(), ExtractOptions{Inbox: []string{inbox}}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if r.Archives[0].Status != StatusFailed || !strings.Contains(r.Archives[0].Error, "nothing was overwritten") {
		t.Fatalf("%+v", r.Archives)
	}
	if st, _ := os.Stat(filepath.Join(inbox, "A [0100000000010000][v0].nsp")); st.Size() != 31 {
		t.Fatal("existing file changed")
	}

	// Partly present (one of two files already beside the archive, same
	// size): only the missing one is written.
	inbox2 := t.TempDir()
	zipOf(t, filepath.Join(inbox2, "b.zip"), map[string]int{"B [0100000000020000][v0].nsp": 30, "B [0100000000020800][v65536].nsp": 5})
	write(t, filepath.Join(inbox2, "B [0100000000020000][v0].nsp"), 30)
	r, err = Extract(context.Background(), ExtractOptions{Inbox: []string{inbox2}}, deps)
	if err != nil {
		t.Fatal(err)
	}
	a := r.Archives[0]
	if a.Status != StatusDone || len(a.Kept) != 1 || len(a.Extracted) != 1 || filepath.Base(a.Extracted[0]) != "B [0100000000020800][v65536].nsp" {
		t.Fatalf("%+v", a)
	}
	noStaging(t, inbox2)
}

func TestExtractFreeSpaceAndCancel(t *testing.T) {
	_, inbox := inboxFixture(t)
	small := func(string) (uint64, error) { return 1 << 20, nil } // below the 64 MiB margin
	for _, dry := range []bool{true, false} {
		r, err := Extract(context.Background(), ExtractOptions{Inbox: []string{inbox}, DryRun: dry},
			Deps{Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: small})
		if err != nil {
			t.Fatal(err)
		}
		if r.Archives[0].Status != StatusBlocked || !strings.Contains(r.Archives[0].Reason, "not enough free space") || r.Summary.Blocked != 1 ||
			len(r.Space) != 1 || r.Space[0].OK {
			t.Fatalf("dry=%v %+v", dry, r)
		}
	}
	if _, err := os.Stat(filepath.Join(inbox, gameUpd)); err == nil {
		t.Fatal("blocked archive was extracted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := Extract(ctx, ExtractOptions{Inbox: []string{inbox}}, Deps{Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	if r.Archives[0].Status != StatusSkipped || !strings.Contains(r.Archives[0].Reason, "cancelled") {
		t.Fatalf("%+v", r.Archives)
	}
}

func TestExtractMovesLeftoverStagingToTrash(t *testing.T) {
	inbox := t.TempDir()
	stale := filepath.Join(inbox, StagingPrefix+"123")
	write(t, filepath.Join(stale, "half [0100000000010000][v0].nsp"), 3)
	deps := Deps{Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: bigFree}

	r, err := Extract(context.Background(), ExtractOptions{Inbox: []string{inbox}, DryRun: true}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "leftover staging") {
		t.Fatalf("%v", r.Warnings)
	}
	if _, err := os.Stat(stale); err != nil {
		t.Fatal("a dry run must not move it")
	}
	// The scan ignores files inside a staging folder.
	sr, err := Run(context.Background(), Options{Folders: []string{inbox}, Recursive: true}, Deps{Scanner: &fakeScanner{}})
	if err != nil {
		t.Fatal(err)
	}
	if sr.Summary.Files != 0 {
		t.Fatalf("staging files were scanned: %+v", sr.Summary)
	}

	r, err = Extract(context.Background(), ExtractOptions{Inbox: []string{inbox}}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Fatal("leftover staging folder still there")
	}
	if _, err := os.Stat(filepath.Join(inbox, "_to_delete", StagingPrefix+"123", "half [0100000000010000][v0].nsp")); err != nil {
		t.Fatalf("not in the trash folder: %v (%v)", err, r.Warnings)
	}
}

func TestExtractMultiVolumeSetIsTrashedTogether(t *testing.T) {
	base := t.TempDir()
	lib, inbox := filepath.Join(base, "XCI"), filepath.Join(base, "Inbox")
	write(t, filepath.Join(lib, gameXCI), 200)
	write(t, filepath.Join(inbox, "set.part1.rar"), 5)
	write(t, filepath.Join(inbox, "set.part2.rar"), 5)
	list := func(a string) ([]ArchiveEntry, error) {
		return []ArchiveEntry{{Name: gameUpd, Size: 20}}, nil
	}
	unpack := func(a, dest string) ([]string, error) {
		p := filepath.Join(dest, gameUpd)
		return []string{p}, os.WriteFile(p, bytes.Repeat([]byte{1}, 20), 0o644)
	}
	b := &fakeBuilder{}
	r, err := Run(context.Background(), Options{Inbox: inbox, LibraryFolder: lib, Extract: true, Apply: true,
		Unpack: true, Merge: true, Cleanup: true},
		Deps{Scanner: &fakeScanner{}, Builder: b, Unpack: unpack, ListArchive: list, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Extract.Archives) != 1 || len(r.Extract.Archives[0].Volumes) != 2 || r.Extract.Archives[0].Status != StatusDone {
		t.Fatalf("extract %+v", r.Extract.Archives)
	}
	if len(r.Archives) != 1 || len(r.Archives[0].TrashedVolumes) != 1 || len(b.built) != 1 {
		t.Fatalf("archives %+v built %v", r.Archives, b.built)
	}
	for _, n := range []string{"set.part1.rar", "set.part2.rar", gameUpd} {
		if _, err := os.Stat(filepath.Join(inbox, "_to_delete", n)); err != nil {
			t.Errorf("%s not in the trash folder", n)
		}
	}
}

func TestInboxValidationAndErrors(t *testing.T) {
	base := t.TempDir()
	lib, inbox := filepath.Join(base, "lib"), filepath.Join(base, "in")
	for _, test := range []struct {
		lib, inbox, want string
	}{
		{lib, "", "no inbox"},
		{"", inbox, "needs a library folder"},
		{lib, "rel", "absolute"},
		{"rel", inbox, "absolute"},
		{lib, lib, "separate"},
		{lib, filepath.Join(lib, "inbox"), "separate"},
		{filepath.Join(inbox, "lib"), inbox, "separate"},
	} {
		err := ValidateInboxFolders(test.lib, test.inbox)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q %q: %v", test.lib, test.inbox, err)
		}
	}
	if err := ValidateInboxFolders(lib, inbox); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), Options{Folders: []string{base}, Extract: true}, Deps{Scanner: &fakeScanner{}}); err == nil {
		t.Error("--extract without an inbox accepted")
	}
	if _, err := Run(context.Background(), Options{Inbox: filepath.Join(lib, "x"), LibraryFolder: lib}, Deps{Scanner: &fakeScanner{}}); err == nil {
		t.Error("nested inbox accepted")
	}
	if _, err := Extract(context.Background(), ExtractOptions{Inbox: []string{inbox}}, Deps{}); err == nil {
		t.Error("no unpacker accepted")
	}
	if _, err := Extract(context.Background(), ExtractOptions{}, Deps{Unpack: UnpackArchive, ListArchive: ListArchive}); err == nil {
		t.Error("no inbox accepted")
	}
	if _, err := Extract(context.Background(), ExtractOptions{Inbox: []string{filepath.Join(base, "missing")}}, Deps{Unpack: UnpackArchive, ListArchive: ListArchive}); err == nil {
		t.Error("missing inbox accepted")
	}
	if _, err := Extract(context.Background(), ExtractOptions{Inbox: []string{base}, TrashFolder: "../x"}, Deps{Unpack: UnpackArchive, ListArchive: ListArchive}); err == nil {
		t.Error("bad trash folder accepted")
	}
	// A Run whose extract phase cannot start records the error and goes on.
	write(t, filepath.Join(lib, gameXCI), 10)
	if err := os.MkdirAll(inbox, 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := Run(context.Background(), Options{Inbox: inbox, LibraryFolder: lib, Extract: true}, Deps{Scanner: &fakeScanner{}})
	if err != nil || len(r.Errors) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	if !InStaging(filepath.Join("a", StagingPrefix+"x", "f.nsp")) || InStaging(filepath.Join("a", "b.nsp")) {
		t.Error("InStaging")
	}
}

func TestExtractSkipsNonArchivesAndEmpty(t *testing.T) {
	inbox := t.TempDir()
	write(t, filepath.Join(inbox, "empty.zip"), 0)
	write(t, filepath.Join(inbox, "junk.zip"), 10)
	zipOf(t, filepath.Join(inbox, "docs.zip"), map[string]int{})
	r, err := Extract(context.Background(), ExtractOptions{Inbox: []string{inbox}}, Deps{Unpack: UnpackArchive, ListArchive: ListArchive, FreeSpace: bigFree})
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.Skipped != 3 {
		t.Fatalf("%+v", r.Archives)
	}
	var out bytes.Buffer
	if err := WriteExtractText(&out, r); err != nil || !strings.Contains(out.String(), "3 skipped") {
		t.Fatalf("%v %s", err, out.String())
	}
	if WriteExtractText(&out, nil) != nil {
		t.Error("nil report")
	}
}

func TestExtractRollsBackOnUnexpectedUnpackerOutput(t *testing.T) {
	for _, test := range []struct {
		name, want string
		unpack     func(inbox string) func(a, dest string) ([]string, error)
	}{
		{"outside staging", "outside the staging folder", func(inbox string) func(a, dest string) ([]string, error) {
			return func(a, dest string) ([]string, error) {
				return []string{filepath.Join(inbox, "elsewhere.nsp")}, nil
			}
		}},
		{"race", "appeared while extracting", func(inbox string) func(a, dest string) ([]string, error) {
			return func(a, dest string) ([]string, error) {
				first := filepath.Join(dest, "A [0100000000010000][v0].nsp")
				second := filepath.Join(dest, "A [0100000000010800][v65536].nsp")
				for _, p := range []string{first, second} {
					if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
						return nil, err
					}
				}
				// Someone drops the second file beside the archive meanwhile.
				if err := os.WriteFile(filepath.Join(inbox, filepath.Base(second)), []byte("other"), 0o644); err != nil {
					return nil, err
				}
				return []string{first, second}, nil
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			inbox := t.TempDir()
			write(t, filepath.Join(inbox, "a.zip"), 5)
			list := func(string) ([]ArchiveEntry, error) {
				return []ArchiveEntry{{Name: "A [0100000000010000][v0].nsp", Size: 1}, {Name: "A [0100000000010800][v65536].nsp", Size: 1}}, nil
			}
			r, err := Extract(context.Background(), ExtractOptions{Inbox: []string{inbox}},
				Deps{Unpack: test.unpack(inbox), ListArchive: list, FreeSpace: bigFree})
			if err != nil {
				t.Fatal(err)
			}
			if r.Archives[0].Status != StatusFailed || !strings.Contains(r.Archives[0].Error, test.want) {
				t.Fatalf("%+v", r.Archives[0])
			}
			if _, err := os.Stat(filepath.Join(inbox, "A [0100000000010000][v0].nsp")); err == nil {
				t.Error("first file was not rolled back")
			}
			noStaging(t, inbox)
		})
	}
}
