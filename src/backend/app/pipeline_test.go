package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/db"
	"github.com/trembon/switch-library-manager/backend/library"
	"github.com/trembon/switch-library-manager/backend/peanuts"
	"github.com/trembon/switch-library-manager/backend/settings"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"go.uber.org/zap"
)

func TestConfirmLibraryPipeline(t *testing.T) {
	dialogErr := errors.New("dialog unavailable")
	for _, test := range []struct {
		name      string
		selection string
		dialogErr error
		want      bool
	}{
		{name: "apply confirms", selection: "Apply", want: true},
		{name: "cancel cancels", selection: "Cancel"},
		{name: "empty response cancels"},
		{name: "yes does not confirm", selection: "Yes"},
		{name: "dialog error cancels", selection: "Apply", dialogErr: dialogErr},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			confirmed, err := confirmLibraryPipeline(ctx, func(_ context.Context, options wailsruntime.MessageDialogOptions) (string, error) {
				if options.Type != wailsruntime.QuestionDialog || options.Title != "Apply library pipeline" {
					t.Fatalf("unexpected dialog: %#v", options)
				}
				if !strings.Contains(options.Message, "2 merges") || !strings.Contains(options.Message, "nothing is deleted") {
					t.Fatalf("dialog must show the plan summary and the move-only rule: %q", options.Message)
				}
				if !reflect.DeepEqual(options.Buttons, []string{"Apply", "Cancel"}) || options.DefaultButton != "Cancel" || options.CancelButton != "Cancel" {
					t.Fatalf("dialog must default to Cancel: %#v", options)
				}
				return test.selection, test.dialogErr
			}, "2 merges")
			if confirmed != test.want || err != test.dialogErr {
				t.Fatalf("confirmLibraryPipeline() = %t, %v; want %t, %v", confirmed, err, test.want, test.dialogErr)
			}
		})
	}
}

func TestLibraryPipelineRunsOneAtATimeAndCancels(t *testing.T) {
	a := &App{}
	if a.CancelLibraryPipeline() {
		t.Fatal("cancel reported a run when none was going")
	}
	ctx, done, err := a.beginPipeline()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.beginPipeline(); !errors.Is(err, ErrPipelineRunning) {
		t.Fatalf("second run: %v; want ErrPipelineRunning", err)
	}
	if _, err := a.PlanLibraryPipeline(LibraryPipelineRunOptions{}); !errors.Is(err, ErrPipelineRunning) {
		t.Fatalf("plan during a run: %v; want ErrPipelineRunning", err)
	}
	if !a.CancelLibraryPipeline() {
		t.Fatal("cancel did not find the run")
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatal("cancel did not cancel the run context")
	}
	done()
	if a.CancelLibraryPipeline() {
		t.Fatal("finished run still cancellable")
	}
	_, done, err = a.beginPipeline()
	if err != nil {
		t.Fatalf("run after a finished run: %v", err)
	}
	done()
}

func TestPipelineOptionsMergeTabChoicesWithSettings(t *testing.T) {
	p := settings.DefaultLibraryPipelineSettings()
	p.TrashFolder = "_old"
	p.OutputNameTemplate = "{TITLE_NAME} [{TITLE_ID}]"
	p.PeanutsIncludeMissing = false
	o := pipelineOptions(p, LibraryPipelineRunOptions{Merge: true, Trim: true, OutputFolder: "  /out  ", KeysPath: "/keys"}, []string{"lib"}, true, true)
	want := library.Options{Folders: []string{"lib"}, Recursive: true, Apply: true, Merge: true, Trim: true,
		TrashFolder: "_old", OutputFolder: "/out", OutputName: "{TITLE_NAME} [{TITLE_ID}]"}
	if !reflect.DeepEqual(o, want) {
		t.Fatalf("pipelineOptions = %+v\nwant %+v", o, want)
	}
}

func TestPipelineStageLabels(t *testing.T) {
	for stage, want := range map[string]string{"unpack": "Unpacking archives", "scan": "Scanning", "preflight": "Checking destinations",
		"execute": "Applying", "rescan": "Scanning again", "done": "Library pipeline", "other": "other"} {
		if got := pipelineStageLabel(stage); got != want {
			t.Errorf("%s: %q, want %q", stage, got, want)
		}
	}
}

func TestPeanutsListIsCachedOnlyWhenLoadedCleanly(t *testing.T) {
	list, err := peanuts.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	note := "download failed"
	a := &App{baseFolder: t.TempDir()}
	a.pipeline.loadList = func(_ context.Context, refresh bool, opts peanuts.FetchOptions) (*peanuts.List, string, string) {
		calls++
		if !refresh || opts.URL != "https://example.invalid/games.json" || opts.CacheDir != a.baseFolder {
			t.Fatalf("load(%t, %+v)", refresh, opts)
		}
		return list, peanuts.OriginSnapshot, note
	}
	p := settings.DefaultLibraryPipelineSettings()
	p.PeanutsRefresh = true
	p.PeanutsURL = "https://example.invalid/games.json"
	if _, _, got := a.peanutsList(context.Background(), p); got != note {
		t.Fatalf("note = %q", got)
	}
	note = ""
	a.peanutsList(context.Background(), p)
	a.peanutsList(context.Background(), p)
	if calls != 2 {
		t.Fatalf("loads = %d; a fallback must be retried, a clean load cached", calls)
	}
	p.PeanutsURL = "https://example.invalid/other.json"
	a.pipeline.loadList = func(context.Context, bool, peanuts.FetchOptions) (*peanuts.List, string, string) {
		calls++
		return list, peanuts.OriginSnapshot, ""
	}
	a.peanutsList(context.Background(), p)
	if calls != 3 {
		t.Fatalf("a changed URL must load again; loads = %d", calls)
	}
}

func TestPipelineScanKeysFallsBackToPipelineKeysPath(t *testing.T) {
	if k := appKeySource(); k != nil && k.GetKey("header_key") != "" {
		t.Skip("discovery found real keys on this machine; the fallback is not used")
	}
	if k := pipelineScanKeys(filepath.Join(t.TempDir(), "missing")); k != nil && k.GetKey("header_key") != "" {
		t.Fatal("a missing keys path produced keys")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prod.keys"), []byte("header_key = "+strings.Repeat("11", 32)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The fallback makes the keys active for the whole process; drop them
	// again so later tests keep the filename-only scan.
	t.Cleanup(func() { _, _ = settings.InitSwitchKeys(t.TempDir()) })
	k := pipelineScanKeys(dir)
	if k == nil || k.GetKey("header_key") != strings.Repeat("11", 32) {
		t.Fatalf("keys path not used: %v", k)
	}
	if active := appKeySource(); active == nil || active.GetKey("header_key") == "" {
		t.Fatal("keys from the pipeline keys path were not made active for the scan")
	}
}

// pipelineTestApp writes settings for a synthetic library and returns an App
// with a real local database. Files are recognised from their name tags only.
func pipelineTestApp(t *testing.T, files map[string]string) (*App, string) {
	t.Helper()
	base := t.TempDir()
	lib := filepath.Join(base, "library")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(lib, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := settings.DefaultLibraryPipelineSettings()
	if err := settings.SaveSettingsWithError(&settings.AppSettings{
		Paths:           settings.PathSettings{LibraryFolder: lib, ScanFolders: []string{}},
		Scan:            settings.ScanSettings{IgnoreFileTypes: []string{}},
		Organization:    settings.OrganizeOptions{FileNameTemplate: "{TITLE_NAME}", FolderNameTemplate: "{TITLE_NAME}"},
		DataSources:     settings.DataSourceSettings{TitlesURL: "https://example.invalid/titles.json", VersionsURL: "https://example.invalid/versions.json"},
		LibraryPipeline: &p,
	}, base); err != nil {
		t.Fatal(err)
	}
	manager, err := db.NewLocalSwitchDBManager(base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { manager.Close() })
	return &App{baseFolder: base, localDbManager: manager, sugarLogger: zap.NewNop().Sugar()}, lib
}

// libraryFiles lists every file under root with its content.
func libraryFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPlanLibraryPipelineChangesNothingAndRefreshesLibraryState(t *testing.T) {
	files := map[string]string{
		"Synthetic Game [0100000000010000][v0].nsp":     "base",
		"Synthetic Game [0100000000010800][v65536].nsp": "update",
	}
	a, lib := pipelineTestApp(t, files)
	result, err := a.PlanLibraryPipeline(LibraryPipelineRunOptions{Unpack: true, Merge: true, Cleanup: true, Trim: true})
	if err != nil {
		t.Fatal(err)
	}
	r := result.Report
	if r == nil || r.Mode != library.ModePlan || len(r.Folders) != 1 || r.Folders[0] != lib {
		t.Fatalf("report header: %+v", r)
	}
	for _, act := range r.Actions {
		if act.Status != library.StatusPlanned && act.Status != library.StatusBlocked {
			t.Errorf("plan action %d has status %q", act.ID, act.Status)
		}
	}
	if r.Summary.Done != 0 || r.Summary.Failed != 0 {
		t.Errorf("a plan ran actions: %+v", r.Summary)
	}
	if !r.Options.BuilderReady && !strings.Contains(strings.Join(r.Warnings, "\n"), "merges are blocked") {
		t.Errorf("missing keys must be explained: %v", r.Warnings)
	}
	if r.Peanuts == nil || r.Peanuts.Source != peanuts.OriginSnapshot {
		t.Errorf("peanuts check must use the offline snapshot by default: %+v", r.Peanuts)
	}
	if got := libraryFiles(t, lib); !reflect.DeepEqual(got, files) {
		t.Fatalf("plan changed files: %v", got)
	}
	if a.state.localDB == nil || result.Library == nil || len(result.Library.LibraryData) != 1 {
		t.Fatalf("library state not refreshed: localDB=%v library=%+v", a.state.localDB, result.Library)
	}
	if result.Library.LibraryData[0].Update != 65536 {
		t.Errorf("library row: %+v", result.Library.LibraryData[0])
	}
}

func TestApplyLibraryPipelineOnlyMovesFiles(t *testing.T) {
	files := map[string]string{
		"A Copy [0100000000010000][v0].nsp": "same base",
		"B Copy [0100000000010000][v0].nsp": "same base",
		"Other [0100000000020000][v0].nsp":  "other base",
	}
	a, lib := pipelineTestApp(t, files)
	result, err := a.ApplyLibraryPipeline(LibraryPipelineRunOptions{Cleanup: true})
	if err != nil {
		t.Fatal(err)
	}
	r := result.Report
	if r.Mode != library.ModeApply || r.Options.Merge || r.Options.Trim || r.Options.Unpack {
		t.Fatalf("report: %+v", r)
	}
	after := libraryFiles(t, lib)
	if len(after) != len(files) {
		t.Fatalf("apply must never delete: before %d files, after %v", len(files), after)
	}
	contents := func(m map[string]string) []string {
		out := []string{}
		for _, v := range m {
			out = append(out, v)
		}
		sort.Strings(out)
		return out
	}
	if !reflect.DeepEqual(contents(after), contents(files)) {
		t.Fatalf("file contents changed: %v", after)
	}
	// The planner keeps the first of two identical copies and moves the other.
	if after["_to_delete/B Copy [0100000000010000][v0].nsp"] != "same base" || r.Summary.Done != 1 {
		t.Fatalf("duplicate not moved to _to_delete: files=%v summary=%+v", after, r.Summary)
	}
	for _, act := range r.Actions {
		if act.Kind != "trash" || act.Status != library.StatusDone {
			continue
		}
		for _, dst := range act.Moved {
			rel, err := filepath.Rel(lib, dst)
			if err != nil || !strings.HasPrefix(filepath.ToSlash(rel), "_to_delete/") {
				t.Errorf("moved outside the trash folder: %s", dst)
			}
		}
	}
	if a.state.localDB == nil || result.Library == nil {
		t.Fatal("library state not refreshed after apply")
	}
}

func TestGetPeanutsFlags(t *testing.T) {
	list, err := peanuts.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	e := list.Entries[0]
	var high uint32
	for _, b := range e.Builds {
		if b.Number > high {
			high = b.Number
		}
	}
	have := high + 65536
	baseID := strings.ToLower(e.TitleID)
	a, _ := pipelineTestApp(t, map[string]string{
		fmt.Sprintf("Listed [%s][v0].nsp", baseID):                "base",
		fmt.Sprintf("Listed [%s800][v%d].nsp", baseID[:13], have): "update",
		"Unlisted [0100000000020000][v0].nsp":                     "other",
	})
	if _, err := a.GetPeanutsFlags(); err == nil {
		t.Fatal("flags before any scan must fail")
	}
	if _, err := a.PlanLibraryPipeline(LibraryPipelineRunOptions{}); err != nil {
		t.Fatal(err)
	}
	r, err := a.GetPeanutsFlags()
	if err != nil {
		t.Fatal(err)
	}
	if r.Source != peanuts.OriginSnapshot || r.AppVersion != list.AppVersion {
		t.Errorf("source: %+v", r)
	}
	if r.VersionMismatches != 1 || r.NotInLibrary != len(list.Entries)-1 {
		t.Fatalf("counts: mismatches=%d not-in-library=%d", r.VersionMismatches, r.NotInLibrary)
	}
	f := r.Flags[0]
	if f.Kind != "version-mismatch" || !strings.EqualFold(f.TitleID, e.TitleID) || f.Have != have || f.Direction != "newer" {
		t.Errorf("flag: %+v", f)
	}
	for _, f := range r.Flags {
		if strings.EqualFold(f.TitleID, "0100000000020000") {
			t.Error("a game not on the list got a flag")
		}
	}

	current, err := settings.ReadSettings(a.baseFolder)
	if err != nil {
		t.Fatal(err)
	}
	off := *current
	p := off.Pipeline()
	p.PeanutsCheck = false
	off.LibraryPipeline = &p
	if err := settings.SaveSettingsWithError(&off, a.baseFolder); err != nil {
		t.Fatal(err)
	}
	if r, err := a.GetPeanutsFlags(); err != nil || r != nil {
		t.Fatalf("check off: %+v, %v; want nil, nil", r, err)
	}
}
