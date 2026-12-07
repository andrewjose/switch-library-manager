package library

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// RunLogDirName is the folder (inside the application's data folder) that
// holds one log set per apply run.
const RunLogDirName = "pipeline-logs"

// WriteRunLog records an apply run on disk so a failure can be investigated
// later even when nobody captured the console or closed the window. It writes
// three files named apply-<time> in dir (created if needed):
//
//	.log       the full text report plus the run error, if any
//	.json      the same report as --report-json
//	.undo.tsv  one "trashed path <TAB> original path" line per moved file
//
// Plan runs are not logged (they change nothing). report may be nil when Run
// failed before it had a report; the error is still recorded. It returns the
// path of the .log file.
func WriteRunLog(dir string, report *Report, runErr error) (string, error) {
	if report != nil && report.Mode != ModeApply {
		return "", nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("run log: %w", err)
	}
	started := time.Now()
	if report != nil && !report.StartedAt.IsZero() {
		started = report.StartedAt
	}
	base := filepath.Join(dir, "apply-"+started.Local().Format("20060102-150405"))

	var text bytes.Buffer
	fmt.Fprintf(&text, "Library pipeline apply run, started %s\n", started.Local().Format(time.RFC3339))
	if runErr != nil {
		fmt.Fprintf(&text, "RUN ERROR: %v\n", runErr)
	}
	if report == nil {
		text.WriteString("No report was produced (the run stopped before planning).\n")
	} else {
		if err := WriteText(&text, report, TextOptions{Skipped: true}); err != nil {
			return "", fmt.Errorf("run log: %w", err)
		}
		for _, w := range report.Warnings {
			fmt.Fprintf(&text, "Warning: %s\n", w)
		}
		for _, e := range report.Errors {
			fmt.Fprintf(&text, "Error: %s\n", e)
		}
	}

	var firstErr error
	keep := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("run log: %w", err)
		}
	}
	keep(os.WriteFile(base+".log", text.Bytes(), 0o644))
	if report != nil {
		var js bytes.Buffer
		if err := WriteJSON(&js, report); err != nil {
			keep(err)
		} else {
			keep(os.WriteFile(base+".json", js.Bytes(), 0o644))
		}
		if undo := undoLines(report); undo != "" {
			keep(os.WriteFile(base+".undo.tsv", []byte(undo), 0o644))
		}
	}
	if firstErr != nil {
		return "", firstErr
	}
	return base + ".log", nil
}

// undoLines lists every file the run moved to the trash folder, as
// "trashed path<TAB>original path", so it can be put back.
func undoLines(r *Report) string {
	var lines []string
	for _, a := range r.Archives {
		if a.TrashedTo != "" {
			lines = append(lines, a.TrashedTo+"\t"+a.Path)
		}
		for src, dst := range a.TrashedVolumes {
			lines = append(lines, dst+"\t"+src)
		}
	}
	for _, a := range r.Actions {
		for src, dst := range a.Moved {
			lines = append(lines, dst+"\t"+src)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}
