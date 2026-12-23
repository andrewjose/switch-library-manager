package library

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// TextOptions selects the sections WriteText prints.
type TextOptions struct {
	Peanuts bool // print the Peanuts Native flags
	Skipped bool // print skipped files
	// MissingList prints every supported-but-not-in-library game; without it
	// only the count is shown (the list is long).
	MissingList bool
}

// WriteText prints a report for the console.
func WriteText(w io.Writer, r *Report, o TextOptions) error {
	if r == nil {
		return nil
	}
	p := &printer{w: w}
	if r.Mode == ModeApply {
		p.f("\n=== Library pipeline: APPLY ===\n")
	} else {
		p.f("\n=== Library pipeline: PLAN (dry run, nothing was changed; use --apply to run it) ===\n")
	}
	p.f("Folders: %s\n", strings.Join(r.Folders, ", "))
	p.f("Stages: unpack=%v merge=%v cleanup=%v trim=%v; builder ready=%v\n",
		r.Options.Unpack, r.Options.Merge, r.Options.Cleanup, r.Options.Trim, r.Options.BuilderReady)
	if r.Options.Inbox != "" {
		p.f("Inbox: %s -> library %s (merged XCIs go to %s)\n", r.Options.Inbox, r.Options.LibraryFolder, r.Options.OutputFolder)
	}
	if r.Extract != nil {
		writeExtract(p, r.Extract)
	}

	if len(r.Archives) > 0 {
		p.f("\nArchives (%d):\n", len(r.Archives))
		for _, a := range r.Archives {
			p.f("  [%s] %s", a.Status, a.Path)
			if len(a.Extracted) > 0 {
				p.f(" -> %d file(s)", len(a.Extracted))
			}
			if a.TrashedTo != "" {
				p.f(", archive moved to %s", a.TrashedTo)
			}
			if a.Reason != "" {
				p.f(" (%s)", a.Reason)
			}
			if a.Error != "" {
				p.f(" (%s)", a.Error)
			}
			p.f("\n")
		}
	}

	p.f("\nActions (%d):\n", len(r.Actions))
	if len(r.Actions) == 0 {
		p.f("  nothing to do\n")
	}
	for _, a := range r.Actions {
		p.f("  #%d [%s] %s: %s\n", a.ID, a.Status, a.Kind, a.Reason)
		for _, s := range a.Sources {
			p.f("       from %s\n", s)
		}
		if a.Output != "" {
			p.f("       to   %s (about %s)\n", a.Output, humanBytes(a.Bytes))
		}
		if a.Kind == "trash" {
			p.f("       to   %s%c\n", a.TrashDir, filepath.Separator)
		}
		if a.After != 0 {
			p.f("       after #%d\n", a.After)
		}
		if a.BlockedReason != "" {
			p.f("       why: %s\n", a.BlockedReason)
		}
		if a.Error != "" {
			p.f("       error: %s\n", a.Error)
		}
	}

	for _, s := range r.Space {
		if !s.Known {
			p.f("\nFree space in %s: unknown (needs about %s)\n", s.Dir, humanBytes(s.Needed))
		} else if !s.OK {
			p.f("\nNot enough free space in %s: needs about %s, %s free\n", s.Dir, humanBytes(s.Needed), humanBytes(s.Free))
		}
	}

	if o.Skipped && len(r.Skipped) > 0 {
		p.f("\nSkipped files (%d):\n", len(r.Skipped))
		for _, s := range r.Skipped {
			p.f("  %s\n       %s: %s\n", s.Path, s.Code, s.Reason)
		}
	}
	for _, wn := range r.Warnings {
		p.f("Warning: %s\n", wn)
	}
	for _, e := range r.Errors {
		p.f("Error: %s\n", e)
	}

	if o.Peanuts {
		writePeanuts(p, r.Peanuts, o.MissingList)
	}

	s := r.Summary
	p.f("\nSummary: %d files (%d NSP/NSZ, %d XCI/XCZ), %d game(s), %d skipped", s.Files, s.NSPs, s.XCIs, s.Games, s.Skipped)
	if s.Excluded > 0 {
		p.f(", %d in trash folders ignored", s.Excluded)
	}
	p.f("\n  actions: %d merge, %d trim, %d trash; ", s.Merges, s.Trims, s.Trashes)
	if r.Mode == ModeApply {
		p.f("%d done, %d failed, %d blocked, %d skipped\n", s.Done, s.Failed, s.Blocked, s.SkippedActs)
	} else {
		p.f("%d planned, %d blocked\n", s.Planned, s.Blocked)
	}
	p.f("  writes about %s, trims %s\n", humanBytes(s.BytesToWrite), humanBytes(s.BytesTrimmed))
	return p.err
}

// WriteExtractText prints an extract report on its own (extract-only runs).
func WriteExtractText(w io.Writer, r *ExtractReport) error {
	if r == nil {
		return nil
	}
	p := &printer{w: w}
	writeExtract(p, r)
	for _, wn := range r.Warnings {
		p.f("Warning: %s\n", wn)
	}
	for _, e := range r.Errors {
		p.f("Error: %s\n", e)
	}
	return p.err
}

func writeExtract(p *printer, r *ExtractReport) {
	if r.DryRun {
		p.f("\nExtract phase (dry run, nothing written), %d archive(s):\n", len(r.Archives))
	} else {
		p.f("\nExtract phase (archives stay where they are), %d archive(s):\n", len(r.Archives))
	}
	for _, a := range r.Archives {
		p.f("  [%s] %s", a.Status, a.Path)
		switch {
		case len(a.Extracted) > 0:
			p.f(" -> %d file(s), %s", len(a.Extracted), humanBytes(a.Bytes))
		case a.Status == StatusPlanned:
			p.f(" -> %d file(s), about %s", len(a.Files)-len(a.Kept), humanBytes(a.Bytes))
		}
		if a.Reason != "" {
			p.f(" (%s)", a.Reason)
		}
		if a.Error != "" {
			p.f(" (%s)", a.Error)
		}
		p.f("\n")
	}
	for _, s := range r.Space {
		if s.Known && !s.OK {
			p.f("  Not enough free space in %s: needs about %s, %s free\n", s.Dir, humanBytes(s.Needed), humanBytes(s.Free))
		}
	}
	s := r.Summary
	p.f("  extract: %d done, %d planned, %d skipped, %d failed, %d blocked; %d file(s), %s\n",
		s.Done, s.Planned, s.Skipped, s.Failed, s.Blocked, s.Files, humanBytes(s.Bytes))
}

func writePeanuts(p *printer, pr *PeanutsReport, missingList bool) {
	if pr == nil {
		p.f("\nPeanuts Native check: off\n")
		return
	}
	p.f("\nPeanuts Native check (list %s, app %s): %d version mismatch(es), %d supported game(s) not in library\n",
		pr.Source, pr.AppVersion, pr.VersionMismatches, pr.NotInLibrary)
	if pr.Note != "" {
		p.f("  note: %s\n", pr.Note)
	}
	for _, f := range pr.Flags {
		tag := "MISMATCH"
		if f.Kind == "not-in-library" {
			if !missingList {
				continue
			}
			tag = "MISSING "
		}
		p.f("  %s %s [%s] %s\n", tag, f.TitleID, f.Name, f.Message)
	}
	if !missingList && pr.NotInLibrary > 0 {
		p.f("  (%d supported game(s) are not in your library; use --peanuts-flags to list them)\n", pr.NotInLibrary)
	}
}

// WriteJSON writes the report as indented JSON.
func WriteJSON(w io.Writer, r *Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

type printer struct {
	w   io.Writer
	err error
}

func (p *printer) f(format string, args ...any) {
	if p.err != nil {
		return
	}
	_, p.err = fmt.Fprintf(p.w, format, args...)
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
