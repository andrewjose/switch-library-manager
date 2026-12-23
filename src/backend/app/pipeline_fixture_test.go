package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trembon/switch-library-manager/backend/library"
	"github.com/trembon/switch-library-manager/backend/settings"
)

// pipelineFrontendFixture holds the library pipeline DTOs exactly as Wails
// sends them. The headless browser bridge reads the checked-in JSON.
type pipelineFrontendFixture struct {
	PipelineSettings settings.LibraryPipelineSettings `json:"pipelineSettings"`
	Peanuts          *library.PeanutsReport           `json:"peanuts"`
	Plan             LibraryPipelineResult            `json:"plan"`
	Apply            LibraryPipelineResult            `json:"apply"`
	EmptyPlan        LibraryPipelineResult            `json:"emptyPlan"`
	InboxFolders     inboxFoldersFixture              `json:"inboxFolders"`
	Extract          *library.ExtractReport           `json:"extract"`
	ExtractDry       *library.ExtractReport           `json:"extractDry"`
}

// inboxFoldersFixture is the two inbox mode settings the browser tests merge
// over the defaults.
type inboxFoldersFixture struct {
	InboxFolder   string `json:"inbox_folder"`
	LibraryFolder string `json:"library_folder"`
}

func TestPipelineFrontendFixtureContracts(t *testing.T) {
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	peanuts := &library.PeanutsReport{
		Source: "snapshot", AppVersion: "0.1.11", VersionMismatches: 1, NotInLibrary: 2,
		Flags: []library.PeanutsFlag{
			{Kind: "version-mismatch", TitleID: "0100000000010000", Name: "Amber Adventure", Have: 65536,
				Supported: []library.PeanutsBuild{{Number: 131072, Display: "1.0.2"}}, Direction: "older",
				Message: "Amber Adventure: library has v65536, Peanuts Native supports v131072 (1.0.2) (older)"},
			{Kind: "not-in-library", TitleID: "0100000000050000", Name: "Elm Expedition",
				Supported: []library.PeanutsBuild{{Number: 0}}, Companion: true,
				Message: "Elm Expedition: supported by Peanuts Native (v0), not in your library"},
			{Kind: "not-in-library", TitleID: "0100000000060000", Name: "Fern Fables",
				Supported: []library.PeanutsBuild{{Number: 196608, Display: "1.3.0"}},
				Message:   "Fern Fables: supported by Peanuts Native (v196608 (1.3.0)), not in your library"},
		},
	}
	options := library.RunFlags{Unpack: true, Merge: true, Cleanup: true, Trim: true, TrashFolder: "_to_delete",
		OutputName: "{BASE_NAME}", BuilderReady: true}
	actions := func(status string) []library.ActionReport {
		done := status == library.StatusDone
		trash := library.ActionReport{ID: 2, Kind: "trash", After: 1, Reason: "merged into Amber Adventure.xci",
			Sources: []string{"/synthetic/library/Amber Adventure.nsp", "/synthetic/library/Amber Adventure [v65536].nsp"},
			Status:  status, TrashDir: "/synthetic/library/_to_delete"}
		if done {
			trash.Moved = map[string]string{"/synthetic/library/Amber Adventure.nsp": "/synthetic/library/_to_delete/Amber Adventure.nsp"}
		}
		return []library.ActionReport{
			{ID: 1, Kind: "merge", Sources: []string{"/synthetic/library/Amber Adventure.nsp", "/synthetic/library/Amber Adventure [v65536].nsp"},
				Output: "/synthetic/library/Amber Adventure.xci", Reason: "base + update", Status: status, Bytes: 4 << 30},
			trash,
			{ID: 3, Kind: "trim", Sources: []string{"/synthetic/library/Birch & Bloom.xci"}, Reason: "padding",
				Status: library.StatusBlocked, BlockedReason: "padding is not all 0xFF", Bytes: 1 << 20},
		}
	}
	report := func(mode, status string) *library.Report {
		r := &library.Report{Mode: mode, StartedAt: at, FinishedAt: at.Add(time.Minute), Folders: []string{"/synthetic/library"},
			Options: options,
			Archives: []library.ArchiveReport{{Path: "/synthetic/library/Cobalt Quest.zip", Status: status,
				Extracted: []string{}}},
			Actions: actions(status),
			Skipped: []library.SkippedFile{{Path: "/synthetic/library/notes.txt", Reason: "file type is not supported", Code: "unsupported", Stage: "scan"}},
			Space:   []library.SpaceCheck{{Dir: "/synthetic/library", Needed: 4 << 30, Free: 100 << 30, Known: true, OK: true}},
			Peanuts: peanuts, Warnings: []string{"1 archive(s) will be unpacked first by --apply; their contents are not in this plan"},
			Errors: []string{},
			Summary: library.Summary{Files: 4, NSPs: 3, XCIs: 1, Games: 3, Archives: 1, Skipped: 1, Merges: 1, Trims: 1, Trashes: 1,
				Blocked: 1, BytesToWrite: 4 << 30},
		}
		if status == library.StatusDone {
			r.Summary.Done = 2
			r.Warnings = []string{}
		} else {
			r.Summary.Planned = 2
		}
		return r
	}
	empty := &library.Report{Mode: library.ModePlan, StartedAt: at, FinishedAt: at, Folders: []string{"/synthetic/library"},
		Options: options, Archives: []library.ArchiveReport{}, Actions: []library.ActionReport{}, Skipped: []library.SkippedFile{},
		Space: []library.SpaceCheck{}, Warnings: []string{}, Errors: []string{}, Peanuts: peanuts,
		Summary: library.Summary{Files: 3, NSPs: 3, Games: 3}}
	extractAt := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	extract := func(dry bool, summary library.ExtractSummary, archives ...library.ExtractArchiveReport) *library.ExtractReport {
		return &library.ExtractReport{DryRun: dry, StartedAt: extractAt, FinishedAt: extractAt.Add(time.Minute),
			Folders: []string{"/synthetic/inbox"}, Archives: archives,
			Space:   []library.SpaceCheck{{Dir: "/synthetic/inbox", Needed: 1 << 20, Free: 100 << 30, Known: true, OK: true}},
			Summary: summary, Warnings: []string{}, Errors: []string{}}
	}
	cobalt := func(status string, extracted []string) library.ExtractArchiveReport {
		return library.ExtractArchiveReport{Path: "/synthetic/inbox/Cobalt Quest.zip", Status: status, Dest: "/synthetic/inbox",
			Files: []string{"Cobalt Quest.nsp"}, Extracted: extracted, Bytes: 1 << 20}
	}
	fixture := pipelineFrontendFixture{
		PipelineSettings: settings.DefaultLibraryPipelineSettings(),
		Peanuts:          peanuts,
		Plan:             LibraryPipelineResult{Report: report(library.ModePlan, library.StatusPlanned)},
		Apply:            LibraryPipelineResult{Report: report(library.ModeApply, library.StatusDone)},
		EmptyPlan:        LibraryPipelineResult{Report: empty},
		InboxFolders:     inboxFoldersFixture{InboxFolder: "/synthetic/inbox", LibraryFolder: "/synthetic/xci"},
		Extract: extract(false, library.ExtractSummary{Archives: 3, Done: 1, Skipped: 1, Failed: 1, Files: 1, Bytes: 1 << 20},
			cobalt("done", []string{"/synthetic/inbox/Cobalt Quest.nsp"}),
			library.ExtractArchiveReport{Path: "/synthetic/inbox/Old Pack.zip", Status: "skipped",
				Reason: "already extracted or already in the library"},
			library.ExtractArchiveReport{Path: "/synthetic/inbox/Broken <1>.rar", Status: "failed", Error: "archive is encrypted"}),
		ExtractDry: extract(true, library.ExtractSummary{Archives: 1, Planned: 1, Files: 1, Bytes: 1 << 20},
			cobalt("planned", nil)),
	}
	want, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	filename := filepath.Join("..", "..", "frontend_tests", "ui", "pipeline_fixtures.json")
	if os.Getenv("SLM_UPDATE_UI_FIXTURES") == "1" {
		if err := os.WriteFile(filename, want, 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
		t.Fatal("pipeline UI fixtures differ from Go DTOs; review and regenerate with SLM_UPDATE_UI_FIXTURES=1 go test ./backend/app -run '^TestPipelineFrontendFixtureContracts$'")
	}
}
