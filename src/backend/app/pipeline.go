package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/trembon/switch-library-manager/backend/library"
	"github.com/trembon/switch-library-manager/backend/peanuts"
	"github.com/trembon/switch-library-manager/backend/settings"
	"github.com/trembon/switch-library-manager/backend/xcibuild"
)

// LibraryPipelineRunOptions are the per-run choices from the Library pipeline
// tab. The tab starts from the library_pipeline settings; the trash folder,
// output name template and Peanuts options always come from settings.
type LibraryPipelineRunOptions struct {
	Unpack       bool   `json:"unpack"`
	Merge        bool   `json:"merge"`
	Cleanup      bool   `json:"cleanup"`
	Trim         bool   `json:"trim"`
	KeysPath     string `json:"keys_path"`
	OutputFolder string `json:"output_folder"`
	// SelectedActions limits a run to the actions with these keys (the keys
	// of the actions the person ticked in the plan). Omitted (null) runs every
	// action; an empty list runs none.
	SelectedActions []string `json:"selected_actions"`
	// InboxRun makes this an inbox run: scan [library folder, inbox], write
	// merged XCIs to the library folder (unless OutputFolder is set) and move
	// covered sources and settled archives to the trash folder.
	InboxRun bool `json:"inbox_run"`
	// InboxFolder and LibraryFolder override library_pipeline.inbox_folder
	// and library_pipeline.library_folder for this run (empty = settings;
	// the library folder falls back to paths.library_folder).
	InboxFolder   string `json:"inbox_folder"`
	LibraryFolder string `json:"library_folder"`
	// Extract runs the extract phase on the inbox first (archives are
	// extracted beside themselves and kept), so the plan sees their files.
	// Only for inbox runs.
	Extract bool `json:"extract"`
}

// ExtractInboxOptions are the choices for ExtractInbox.
type ExtractInboxOptions struct {
	// InboxFolder and LibraryFolder override the settings (see
	// LibraryPipelineRunOptions).
	InboxFolder   string `json:"inbox_folder"`
	LibraryFolder string `json:"library_folder"`
	// DryRun lists what would be extracted without writing anything.
	DryRun bool `json:"dry_run"`
}

// LibraryPipelineResult is the answer to a plan or apply run: the pipeline
// report (the same JSON as the console's --report-json) and the library view
// rebuilt from the run's own scan, which replaced the stored snapshot.
type LibraryPipelineResult struct {
	Report  *library.Report   `json:"report"`
	Library *LocalLibraryData `json:"library,omitempty"`
}

// ErrPipelineRunning is returned when a run is requested while one is going.
var ErrPipelineRunning = errors.New("a library pipeline run is already in progress")

type peanutsCacheEntry struct {
	key    string
	list   *peanuts.List
	origin string
}

type pipelineRunState struct {
	mu     sync.Mutex
	cancel context.CancelFunc

	peanutsMu sync.Mutex
	peanuts   *peanutsCacheEntry
	// loadList is peanuts.LoadList; tests replace it.
	loadList func(ctx context.Context, refresh bool, opts peanuts.FetchOptions) (*peanuts.List, string, string)
}

// PlanLibraryPipeline is a dry run: it scans, plans and preflights, and
// changes nothing on disk. Like every scan it refreshes the library view.
func (a *App) PlanLibraryPipeline(options LibraryPipelineRunOptions) (LibraryPipelineResult, error) {
	return a.runLibraryPipeline(options, false)
}

// ApplyLibraryPipeline runs the pipeline: unpack, merge, trim and move
// removed files to the trash folder (never a hard delete), then rescans.
// Progress is sent as updateProgress events; CancelLibraryPipeline stops it
// before the next action (an action already running finishes).
func (a *App) ApplyLibraryPipeline(options LibraryPipelineRunOptions) (LibraryPipelineResult, error) {
	return a.runLibraryPipeline(options, true)
}

// CancelLibraryPipeline asks the running plan or apply to stop. It reports
// whether a run was going.
func (a *App) CancelLibraryPipeline() bool {
	a.pipeline.mu.Lock()
	defer a.pipeline.mu.Unlock()
	if a.pipeline.cancel == nil {
		return false
	}
	a.pipeline.cancel()
	return true
}

// beginPipeline claims the single run slot.
func (a *App) beginPipeline() (context.Context, func(), error) {
	a.pipeline.mu.Lock()
	defer a.pipeline.mu.Unlock()
	if a.pipeline.cancel != nil {
		return nil, nil, ErrPipelineRunning
	}
	base := a.ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	a.pipeline.cancel = cancel
	return ctx, func() {
		a.pipeline.mu.Lock()
		a.pipeline.cancel = nil
		a.pipeline.mu.Unlock()
		cancel()
	}, nil
}

func (a *App) runLibraryPipeline(options LibraryPipelineRunOptions, apply bool) (LibraryPipelineResult, error) {
	ctx, done, err := a.beginPipeline()
	if err != nil {
		return LibraryPipelineResult{}, err
	}
	defer done()

	a.state.mu.Lock()
	defer a.state.mu.Unlock()
	if a.localDbManager == nil {
		return LibraryPipelineResult{}, errors.New("library database is not available")
	}
	settingsObj, err := settings.ReadSettings(a.baseFolder)
	if err != nil {
		return LibraryPipelineResult{}, err
	}
	p := settingsObj.Pipeline()
	folders := library.Folders(settingsObj.Paths.LibraryFolder, settingsObj.Paths.ScanFolders)
	if len(folders) == 0 && !options.InboxRun {
		return LibraryPipelineResult{}, errors.New("set the library folder first")
	}
	opts := pipelineOptions(p, options, folders, settingsObj.Scan.Recursive, apply)
	if err := applyInboxOptions(&opts, p, options, settingsObj.Paths.LibraryFolder); err != nil {
		return LibraryPipelineResult{}, err
	}

	scanner := &library.DBScanner{
		Manager: a.localDbManager, Recursive: settingsObj.Scan.Recursive, Progress: progressReporter{app: a},
		Titles: a.state.switchDB, NameOverrides: settingsObj.TitleNameOverrides,
	}
	keysPath := strings.TrimSpace(options.KeysPath)
	if keysPath == "" {
		keysPath = strings.TrimSpace(p.KeysPath)
	}
	keys := pipelineScanKeys(keysPath)
	notes := []string{}
	if keys == nil || keys.GetKey("header_key") == "" {
		notes = append(notes, "keys file was not found, deep scan is disabled; the library is read from file name tags")
	}
	deps, note := library.NewDeps(scanner, opts.Merge, keysPath, keys)
	if note != "" {
		notes = append(notes, note)
	}
	deps.Progress = func(stage string, done, total int, message string) {
		a.updateProgress(done, total, pipelineStageLabel(stage)+": "+message)
	}
	if p.PeanutsCheck {
		opts.Peanuts, opts.PeanutsSource, opts.PeanutsNote = a.peanutsList(ctx, p)
	}

	report, runErr := library.Run(ctx, opts, deps)
	if scanner.Last != nil {
		// The run's scan replaced the stored library snapshot; keep the GUI
		// state in step with it.
		a.state.localDB = scanner.Last
		a.state.organizationIssues = nil
	}
	if apply {
		// Keep a record of every apply run, successful or not.
		logPath, logErr := library.WriteRunLog(filepath.Join(a.baseFolder, library.RunLogDirName), report, runErr)
		if logErr != nil {
			notes = append(notes, logErr.Error())
		} else if logPath != "" {
			notes = append(notes, "run log saved to "+logPath)
		}
	}
	if runErr != nil {
		return LibraryPipelineResult{}, runErr
	}
	report.Warnings = append(notes, report.Warnings...)
	result := LibraryPipelineResult{Report: report}
	if a.state.localDB != nil {
		data := a.libraryDataLocked(a.state.localDB, settingsObj.Organization.AllowUnicodeFileNames, settingsObj.TitleNameOverrides)
		result.Library = &data
	}
	return result, nil
}

// pipelineOptions merges the tab's choices with the library_pipeline
// settings.
func pipelineOptions(p settings.LibraryPipelineSettings, o LibraryPipelineRunOptions, folders []string, recursive, apply bool) library.Options {
	return library.Options{
		Folders: folders, Recursive: recursive, Apply: apply,
		Unpack: o.Unpack, Merge: o.Merge, Cleanup: o.Cleanup, Trim: o.Trim,
		Selected:              o.SelectedActions,
		TrashFolder:           p.TrashFolder,
		OutputFolder:          strings.TrimSpace(o.OutputFolder),
		OutputName:            p.OutputNameTemplate,
		PeanutsIncludeMissing: p.PeanutsIncludeMissing,
	}
}

// resolveInboxFolders picks the inbox and library folder of an inbox run:
// the given values, else the library_pipeline settings, else (library only)
// paths.library_folder; both are checked with library.ValidateInboxFolders.
func resolveInboxFolders(p settings.LibraryPipelineSettings, inbox, lib, pathsLibrary string) (string, string, error) {
	inbox, lib = strings.TrimSpace(inbox), strings.TrimSpace(lib)
	if inbox == "" {
		inbox = strings.TrimSpace(p.InboxFolder)
	}
	if lib == "" {
		lib = strings.TrimSpace(p.LibraryFolder)
	}
	if lib == "" {
		lib = strings.TrimSpace(pathsLibrary)
	}
	if inbox == "" {
		return "", "", errors.New("set the inbox folder first (Settings > Library pipeline)")
	}
	if err := library.ValidateInboxFolders(lib, inbox); err != nil {
		return "", "", err
	}
	return filepath.Clean(inbox), filepath.Clean(lib), nil
}

// applyInboxOptions turns opts into an inbox run when the tab asks for one.
// Merged XCIs go to the library folder unless the run sets an output folder.
func applyInboxOptions(opts *library.Options, p settings.LibraryPipelineSettings, o LibraryPipelineRunOptions, pathsLibrary string) error {
	if !o.InboxRun {
		if o.Extract {
			return errors.New("the extract phase needs an inbox run")
		}
		return nil
	}
	inbox, lib, err := resolveInboxFolders(p, o.InboxFolder, o.LibraryFolder, pathsLibrary)
	if err != nil {
		return err
	}
	opts.Inbox, opts.LibraryFolder, opts.Folders, opts.Extract = inbox, lib, nil, o.Extract
	return nil
}

// ExtractInbox runs only the extract phase of an inbox run: every archive in
// the inbox whose Switch files are not already present (same name and size,
// in the library or the inbox) is extracted beside itself through a staging
// folder. Archives and existing files are never moved, deleted or
// overwritten; running it again extracts nothing twice. DryRun writes
// nothing. It shares the single run slot with Plan/Apply, so
// CancelLibraryPipeline stops it before the next archive.
func (a *App) ExtractInbox(options ExtractInboxOptions) (*library.ExtractReport, error) {
	ctx, done, err := a.beginPipeline()
	if err != nil {
		return nil, err
	}
	defer done()
	settingsObj, err := settings.ReadSettings(a.baseFolder)
	if err != nil {
		return nil, err
	}
	p := settingsObj.Pipeline()
	inbox, lib, err := resolveInboxFolders(p, options.InboxFolder, options.LibraryFolder, settingsObj.Paths.LibraryFolder)
	if err != nil {
		return nil, err
	}
	deps := library.Deps{Unpack: library.UnpackArchive, ListArchive: library.ListArchive,
		Progress: func(stage string, done, total int, message string) {
			a.updateProgress(done, total, pipelineStageLabel(stage)+": "+message)
		}}
	return library.Extract(ctx, library.ExtractOptions{Inbox: []string{inbox}, Known: []string{lib, inbox},
		Recursive: settingsObj.Scan.Recursive, TrashFolder: p.TrashFolder, DryRun: options.DryRun}, deps)
}

// appKeySource returns the keys the application loaded, or nil (never a typed
// nil) when there are none.
func appKeySource() xcibuild.HexKeySource {
	keys, err := settings.SwitchKeys()
	if err != nil || keys == nil {
		return nil
	}
	return keys
}

// pipelineScanKeys returns the keys for the run's scan and builder. When
// the usual discovery found no header_key and a pipeline keys path is set,
// those keys are loaded and made the active keys (settings.InitSwitchKeysFromPath,
// as the console does), so NSP/XCI files without name tags can be read.
func pipelineScanKeys(keysPath string) xcibuild.HexKeySource {
	keys := appKeySource()
	if keys != nil && keys.GetKey("header_key") != "" {
		return keys
	}
	if keysPath != "" {
		if loaded, err := settings.InitSwitchKeysFromPath(keysPath); err == nil && loaded != nil {
			return loaded
		}
	}
	return keys
}

func pipelineStageLabel(stage string) string {
	switch stage {
	case "extract":
		return "Extracting archives"
	case "unpack":
		return "Unpacking archives"
	case "scan":
		return "Scanning"
	case "preflight":
		return "Checking destinations"
	case "execute":
		return "Applying"
	case "rescan":
		return "Scanning again"
	case "done":
		return "Library pipeline"
	}
	return stage
}

// GetPeanutsFlags cross-checks the current library scan with the Peanuts
// Native list without running the pipeline. It returns nil when the check is
// turned off in settings. With peanuts_refresh off (the default) it uses the
// built-in snapshot and needs no network.
func (a *App) GetPeanutsFlags() (*library.PeanutsReport, error) {
	a.state.mu.Lock()
	defer a.state.mu.Unlock()
	settingsObj, err := settings.ReadSettings(a.baseFolder)
	if err != nil {
		return nil, err
	}
	p := settingsObj.Pipeline()
	if !p.PeanutsCheck {
		return nil, nil
	}
	if a.state.localDB == nil {
		return nil, errors.New("the library has not been scanned yet")
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	list, origin, note := a.peanutsList(ctx, p)
	if list == nil {
		return nil, fmt.Errorf("the Peanuts Native list is unavailable: %s", note)
	}
	folders := library.Folders(settingsObj.Paths.LibraryFolder, settingsObj.Paths.ScanFolders)
	in := library.FromLocalDB(a.state.localDB, a.state.switchDB, settingsObj.TitleNameOverrides)
	return library.PeanutsForScan(in, folders, p.TrashFolder, list, origin, note, p.PeanutsIncludeMissing), nil
}

// peanutsList loads the Peanuts list once per session for the current
// refresh/URL settings. A load that needed a fallback is not cached, so a
// later call tries the download again.
func (a *App) peanutsList(ctx context.Context, p settings.LibraryPipelineSettings) (*peanuts.List, string, string) {
	a.pipeline.peanutsMu.Lock()
	defer a.pipeline.peanutsMu.Unlock()
	key := fmt.Sprintf("%t|%s", p.PeanutsRefresh, p.PeanutsURL)
	if c := a.pipeline.peanuts; c != nil && c.key == key {
		return c.list, c.origin, ""
	}
	load := a.pipeline.loadList
	if load == nil {
		load = peanuts.LoadList
	}
	list, origin, note := load(ctx, p.PeanutsRefresh, peanuts.FetchOptions{URL: p.PeanutsURL, CacheDir: a.baseFolder})
	if list != nil && note == "" {
		a.pipeline.peanuts = &peanutsCacheEntry{key: key, list: list, origin: origin}
	}
	return list, origin, note
}
