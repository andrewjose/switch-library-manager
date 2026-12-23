package library

import (
	"sort"
	"strings"
	"time"

	"github.com/trembon/switch-library-manager/backend/peanuts"
	"github.com/trembon/switch-library-manager/backend/pipeline"
)

// Report modes.
const (
	ModePlan  = "plan"
	ModeApply = "apply"
)

// Action statuses.
const (
	StatusPlanned = "planned" // plan mode: would run
	StatusBlocked = "blocked" // preflight refused it; never runs
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusSkipped = "skipped" // apply mode: a prerequisite failed or the run was cancelled
)

// Report is the result of one pipeline run. It is the JSON contract shared by
// the console (--json) and the GUI; keep field names stable.
type Report struct {
	Mode       string    `json:"mode"` // "plan" or "apply"
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	Folders    []string  `json:"folders"`
	Options    RunFlags  `json:"options"`

	// Extract is the extract phase's report (inbox runs with Extract only).
	Extract  *ExtractReport  `json:"extract,omitempty"`
	Archives []ArchiveReport `json:"archives"`
	Actions  []ActionReport  `json:"actions"`
	Skipped  []SkippedFile   `json:"skipped"`
	Space    []SpaceCheck    `json:"space"`
	Peanuts  *PeanutsReport  `json:"peanuts,omitempty"`
	Summary  Summary         `json:"summary"`
	// Warnings are non-fatal problems (unreadable XCI headers, archive
	// contents not part of a plan-mode run, ...).
	Warnings []string `json:"warnings"`
	// Errors are problems that stopped part of the run (a failed rescan).
	Errors []string `json:"errors"`
}

// RunFlags records the options a report was made with.
type RunFlags struct {
	Unpack       bool   `json:"unpack"`
	Merge        bool   `json:"merge"`
	Cleanup      bool   `json:"cleanup"`
	Trim         bool   `json:"trim"`
	TrashFolder  string `json:"trash_folder"`
	OutputFolder string `json:"output_folder"`
	OutputName   string `json:"output_name_template"`
	BuilderReady bool   `json:"builder_ready"`
	// Inbox and LibraryFolder are set for an inbox run; Extract records
	// whether the extract phase ran first.
	Inbox         string `json:"inbox_folder,omitempty"`
	LibraryFolder string `json:"library_folder,omitempty"`
	Extract       bool   `json:"extract,omitempty"`
}

// ArchiveReport describes one archive found by the unpack stage.
type ArchiveReport struct {
	Path string `json:"path"`
	// Status: "planned" (plan mode), "done", "failed" or "skipped".
	Status    string   `json:"status"`
	Extracted []string `json:"extracted,omitempty"`
	// TrashedTo is set when cleanup moved the unpacked archive to _to_delete.
	TrashedTo string `json:"trashed_to,omitempty"`
	// TrashedVolumes maps the other volumes of a multi-volume set (original
	// path -> trash path) when they were moved together with the first one.
	TrashedVolumes map[string]string `json:"trashed_volumes,omitempty"`
	Error          string            `json:"error,omitempty"`
	// Reason explains a skip (the files are already in the library).
	Reason string `json:"reason,omitempty"`
}

// ActionReport is one planned pipeline action and what happened to it.
type ActionReport struct {
	ID int `json:"id"`
	// Key identifies the action across plans (see ActionKey).
	Key     string   `json:"key"`
	Kind    string   `json:"kind"` // "merge", "trim" or "trash"
	Sources []string `json:"sources"`
	Output  string   `json:"output,omitempty"`
	// After is the ID of the action this one waits for (0 = none).
	After  int    `json:"after,omitempty"`
	Reason string `json:"reason"`
	Status string `json:"status"`
	// BlockedReason explains a "blocked" or "skipped" status.
	BlockedReason string `json:"blocked_reason,omitempty"`
	Error         string `json:"error,omitempty"`
	// TrashDir is where a trash action moves its sources.
	TrashDir string `json:"trash_dir,omitempty"`
	// Moved maps each source to its new path in the trash folder.
	Moved map[string]string `json:"moved,omitempty"`
	// Bytes is the estimated size written by a merge, or the bytes a trim
	// frees.
	Bytes int64 `json:"bytes"`
}

// SpaceCheck is the free-space estimate for one output folder.
type SpaceCheck struct {
	Dir    string `json:"dir"`
	Needed int64  `json:"needed"`
	Free   int64  `json:"free"`
	// Known is false when free space could not be read on this platform.
	Known bool `json:"known"`
	OK    bool `json:"ok"`
}

// PeanutsReport is the Peanuts Native cross-check.
type PeanutsReport struct {
	// Source is "remote", "cache" or "snapshot".
	Source     string        `json:"source"`
	AppVersion string        `json:"app_version"`
	Flags      []PeanutsFlag `json:"flags"`
	// VersionMismatches and NotInLibrary count the flags by kind.
	VersionMismatches int `json:"version_mismatches"`
	NotInLibrary      int `json:"not_in_library"`
	// Note explains a fallback (for example a failed refresh).
	Note string `json:"note,omitempty"`
	// SupportedInLibrary lists the upper-case base title IDs of library games
	// that are on the Peanuts list (matching version or not).
	SupportedInLibrary []string `json:"supported_in_library,omitempty"`
}

// PeanutsFlag is the JSON form of peanuts.Flag.
type PeanutsFlag struct {
	// Kind is "version-mismatch" or "not-in-library".
	Kind    string `json:"kind"`
	TitleID string `json:"title_id"` // upper-case base title ID
	Name    string `json:"name"`
	// Have is the library's numeric version (version-mismatch only).
	Have      uint32         `json:"have"`
	Supported []PeanutsBuild `json:"supported"`
	// Direction is "older", "newer" or "different" (version-mismatch only).
	Direction string `json:"direction,omitempty"`
	Companion bool   `json:"companion"`
	Message   string `json:"message"`
}

// PeanutsBuild is one version Peanuts Native supports.
type PeanutsBuild struct {
	Number  uint32 `json:"number"`
	Display string `json:"display,omitempty"`
}

// Summary holds counts for headlines and badges.
type Summary struct {
	Files        int `json:"files"`
	NSPs         int `json:"nsps"`
	XCIs         int `json:"xcis"`
	Games        int `json:"games"`
	Archives     int `json:"archives"`
	Skipped      int `json:"skipped"`
	Excluded     int `json:"excluded_in_trash"`
	FromFileName int `json:"from_file_name"`
	Merges       int `json:"merges"`
	Trims        int `json:"trims"`
	Trashes      int `json:"trashes"`
	Planned      int `json:"planned"`
	Blocked      int `json:"blocked"`
	Done         int `json:"done"`
	Failed       int `json:"failed"`
	SkippedActs  int `json:"skipped_actions"`
	// BytesToWrite is the estimated size of all non-blocked merges.
	BytesToWrite int64 `json:"bytes_to_write"`
	// BytesTrimmed is the padding removed (or to be removed) by trims.
	BytesTrimmed int64 `json:"bytes_trimmed"`
}

// PeanutsFlags converts peanuts flags to their JSON form.
func PeanutsFlags(flags []peanuts.Flag) []PeanutsFlag {
	out := make([]PeanutsFlag, 0, len(flags))
	for _, f := range flags {
		builds := make([]PeanutsBuild, 0, len(f.Supported))
		for _, b := range f.Supported {
			builds = append(builds, PeanutsBuild{Number: b.Number, Display: b.Display})
		}
		out = append(out, PeanutsFlag{Kind: string(f.Kind), TitleID: f.TitleID, Name: f.Name, Have: f.Have,
			Supported: builds, Direction: string(f.Direction), Companion: f.Companion, Message: f.Message})
	}
	return out
}

// CheckPeanuts compares games with a Peanuts list. A nil list gives nil.
func CheckPeanuts(list *peanuts.List, source string, games []peanuts.Game, includeMissing bool) *PeanutsReport {
	if list == nil {
		return nil
	}
	flags := PeanutsFlags(list.Compare(games, includeMissing))
	r := &PeanutsReport{Source: source, AppVersion: list.AppVersion, Flags: flags}
	seen := map[string]bool{}
	for _, g := range games {
		id := strings.ToUpper(g.TitleID)
		if _, ok := list.Lookup(id); ok && !seen[id] {
			seen[id] = true
			r.SupportedInLibrary = append(r.SupportedInLibrary, id)
		}
	}
	sort.Strings(r.SupportedInLibrary)
	for _, f := range flags {
		if f.Kind == string(peanuts.NotInLibrary) {
			r.NotInLibrary++
		} else {
			r.VersionMismatches++
		}
	}
	return r
}

func actionReport(a pipeline.Action) ActionReport {
	return ActionReport{ID: a.ID, Key: ActionKey(string(a.Kind), a.Output, a.Sources), Kind: string(a.Kind),
		Sources: append([]string{}, a.Sources...), Output: a.Output, After: a.After, Reason: a.Reason}
}
