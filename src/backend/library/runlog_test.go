package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteRunLogRecordsApplyRuns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), RunLogDirName)
	r := &Report{
		Mode: ModeApply, StartedAt: time.Date(2026, 12, 6, 20, 0, 0, 0, time.Local),
		Folders:  []string{`E:\lib`},
		Archives: []ArchiveReport{{Path: `E:\lib\a.rar`, Status: StatusDone, TrashedTo: `E:\lib\_to_delete\a.rar`}},
		Actions: []ActionReport{
			{ID: 1, Kind: "merge", Status: StatusFailed, Error: "missing key key_area_key_application_0c"},
			{ID: 2, Kind: "trash", Status: StatusDone, Moved: map[string]string{`E:\lib\b.nsp`: `E:\lib\_to_delete\b.nsp`}},
		},
	}
	path, err := WriteRunLog(dir, r, nil)
	if err != nil || !strings.HasSuffix(path, "apply-20261206-200000.log") {
		t.Fatalf("path=%q err=%v", path, err)
	}
	log, _ := os.ReadFile(path)
	if !strings.Contains(string(log), "missing key key_area_key_application_0c") {
		t.Errorf("log lacks the action error:\n%s", log)
	}
	if _, err := os.Stat(strings.TrimSuffix(path, ".log") + ".json"); err != nil {
		t.Errorf("json report missing: %v", err)
	}
	undo, _ := os.ReadFile(strings.TrimSuffix(path, ".log") + ".undo.tsv")
	if !strings.Contains(string(undo), "E:\\lib\\_to_delete\\b.nsp\tE:\\lib\\b.nsp\n") ||
		!strings.Contains(string(undo), "E:\\lib\\_to_delete\\a.rar\tE:\\lib\\a.rar\n") {
		t.Errorf("undo list wrong:\n%s", undo)
	}
}

func TestWriteRunLogSkipsPlansAndKeepsBareErrors(t *testing.T) {
	dir := filepath.Join(t.TempDir(), RunLogDirName)
	if p, err := WriteRunLog(dir, &Report{Mode: ModePlan}, nil); p != "" || err != nil {
		t.Fatalf("plan logged: %q %v", p, err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("a plan created the log folder")
	}
	path, err := WriteRunLog(dir, nil, errors.New("library pipeline: scan: boom"))
	if err != nil {
		t.Fatal(err)
	}
	log, _ := os.ReadFile(path)
	if !strings.Contains(string(log), "RUN ERROR: library pipeline: scan: boom") {
		t.Errorf("bare error not recorded:\n%s", log)
	}
}

func TestUndoLinesIncludeExtraVolumes(t *testing.T) {
	r := &Report{Archives: []ArchiveReport{{
		Path: `D:\g.part1.rar`, TrashedTo: `D:\_to_delete\g.part1.rar`,
		TrashedVolumes: map[string]string{`D:\g.part2.rar`: `D:\_to_delete\g.part2.rar`},
	}}}
	got := undoLines(r)
	for _, want := range []string{"D:\\_to_delete\\g.part1.rar\tD:\\g.part1.rar", "D:\\_to_delete\\g.part2.rar\tD:\\g.part2.rar"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}
