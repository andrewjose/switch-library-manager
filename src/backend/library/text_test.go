package library

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestWriteTextApply(t *testing.T) {
	r := &Report{Mode: ModeApply, Folders: []string{"/lib"},
		Archives: []ArchiveReport{{Path: "/lib/a.zip", Status: StatusDone, Extracted: []string{"x"}, TrashedTo: "/lib/_to_delete/a.zip", Error: "note"}},
		Actions: []ActionReport{
			{ID: 1, Kind: "merge", Sources: []string{"/lib/a.nsp"}, Output: "/lib/a.xci", Bytes: 3 << 30, Status: StatusFailed, Error: "boom"},
			{ID: 2, Kind: "trash", Sources: []string{"/lib/a.nsp"}, TrashDir: "/lib/_to_delete", After: 1, Status: StatusSkipped, BlockedReason: "action 1 did not succeed"},
		},
		Space:    []SpaceCheck{{Dir: "/lib", Needed: 10}, {Dir: "/x", Known: true, Needed: 2048, Free: 1}},
		Warnings: []string{"w1"}, Errors: []string{"e1"},
		Summary: Summary{Excluded: 2},
	}
	var buf bytes.Buffer
	if err := WriteText(&buf, r, TextOptions{Peanuts: true}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"APPLY", "a.zip", "moved to", "3.0 GiB", "error: boom", "why: action 1", "after #1",
		"unknown", "Not enough free space", "Warning: w1", "Error: e1", "check: off", "in trash folders ignored", "failed"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if err := WriteText(failWriter{}, r, TextOptions{}); err == nil {
		t.Error("write error not returned")
	}
	if WriteText(&buf, nil, TextOptions{}) != nil {
		t.Error("nil report")
	}
	buf.Reset()
	_ = WriteText(&buf, &Report{Mode: ModePlan}, TextOptions{})
	if !strings.Contains(buf.String(), "nothing to do") {
		t.Error(buf.String())
	}
	if humanBytes(5) != "5 B" || humanBytes(1536) != "1.5 KiB" {
		t.Error(humanBytes(1536))
	}
}
