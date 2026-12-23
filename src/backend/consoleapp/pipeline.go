package consoleapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/trembon/switch-library-manager/backend/console"
	"github.com/trembon/switch-library-manager/backend/db"
	"github.com/trembon/switch-library-manager/backend/library"
	"github.com/trembon/switch-library-manager/backend/peanuts"
	"github.com/trembon/switch-library-manager/backend/settings"
	"github.com/trembon/switch-library-manager/backend/xcibuild"
)

// pipelineRequest is the library pipeline configuration after applying the
// console flags on top of settings.json.
type pipelineRequest struct {
	Options        library.Options
	KeysPath       string
	PeanutsCheck   bool
	PeanutsRefresh bool
	PeanutsURL     string
	ReportJSON     string
}

// pipelineRequestFrom merges settings with flag overrides. --plan is the
// default; --apply must be given explicitly. --peanuts-flags on its own only
// scans and cross-checks (every stage off).
func pipelineRequestFrom(p settings.LibraryPipelineSettings, f *console.ConsoleFlags, folders []string, recursive bool) (pipelineRequest, error) {
	if f == nil {
		f = &console.ConsoleFlags{}
	}
	on := func(v interface {
		IsSet() bool
		Bool() bool
	}, def bool) bool {
		if v.IsSet() {
			return v.Bool()
		}
		return def
	}
	text := func(v interface {
		IsSet() bool
		String() string
	}, def string) string {
		if v.IsSet() {
			return strings.TrimSpace(v.String())
		}
		return def
	}
	plan := on(&f.Plan, false)
	apply := on(&f.Apply, false)
	if plan && apply {
		return pipelineRequest{}, errors.New("use either --plan or --apply, not both")
	}
	onlyPeanuts := on(&f.PeanutsFlags, false) && !plan && !apply
	req := pipelineRequest{
		Options: library.Options{
			Folders:      folders,
			Recursive:    recursive,
			Apply:        apply,
			Unpack:       on(&f.Unpack, p.Unpack) && !onlyPeanuts,
			Merge:        on(&f.Merge, p.Merge) && !onlyPeanuts,
			Cleanup:      on(&f.Cleanup, p.Cleanup) && !onlyPeanuts,
			Trim:         on(&f.Trim, p.Trim) && !onlyPeanuts,
			TrashFolder:  text(&f.TrashFolder, p.TrashFolder),
			OutputFolder: text(&f.OutputFolder, p.OutputFolder),
			OutputName:   text(&f.OutputName, p.OutputNameTemplate),
			Only:         text(&f.Only, ""),
			// Andrew wants both kinds of flags: version mismatches and
			// supported games that are not in the library.
			PeanutsIncludeMissing: p.PeanutsIncludeMissing || on(&f.PeanutsFlags, false),
		},
		KeysPath:       text(&f.Keys, p.KeysPath),
		PeanutsCheck:   p.PeanutsCheck || on(&f.PeanutsFlags, false),
		PeanutsRefresh: on(&f.PeanutsRefresh, p.PeanutsRefresh),
		PeanutsURL:     p.PeanutsURL,
		ReportJSON:     text(&f.ReportJSON, ""),
	}
	return req, nil
}

// wantsInboxRun reports whether the flags ask for an inbox run: --inbox, or
// --extract with a saved library_pipeline.inbox_folder.
func wantsInboxRun(p settings.LibraryPipelineSettings, f *console.ConsoleFlags) bool {
	if f == nil {
		return false
	}
	return f.InboxRun() || (f.Extract.IsSet() && f.Extract.Bool() && strings.TrimSpace(p.InboxFolder) != "")
}

// applyInbox turns the request into an inbox run when the flags ask for one.
// Inbox: --inbox <dir>, else library_pipeline.inbox_folder. Library folder:
// --library-folder, else library_pipeline.library_folder, else
// fallbackLibrary (-f or paths.library_folder). Merged XCIs go to the
// library folder unless --output-folder is given (output_folder from
// settings does not apply to inbox runs). The extract phase runs with
// --extract, and by default with --apply when unpacking is on.
func applyInbox(req *pipelineRequest, p settings.LibraryPipelineSettings, f *console.ConsoleFlags, fallbackLibrary string) error {
	if !wantsInboxRun(p, f) {
		switch {
		case f != nil && f.Extract.IsSet() && f.Extract.Bool():
			return errors.New("--extract needs an inbox: pass --inbox <folder> or set library_pipeline.inbox_folder")
		case f != nil && f.LibraryFolder.IsSet():
			return errors.New("--library-folder is only used with --inbox")
		}
		return nil
	}
	inbox := strings.TrimSpace(f.Inbox.String())
	if inbox == "" {
		inbox = strings.TrimSpace(p.InboxFolder)
	}
	if inbox == "" {
		return errors.New("no inbox folder: pass --inbox <folder> or set library_pipeline.inbox_folder in settings.json")
	}
	lib := strings.TrimSpace(f.LibraryFolder.String())
	if lib == "" {
		lib = strings.TrimSpace(p.LibraryFolder)
	}
	if lib == "" {
		lib = strings.TrimSpace(fallbackLibrary)
	}
	if lib == "" {
		return errors.New("no library folder for the inbox run: pass --library-folder <folder> or set library_pipeline.library_folder")
	}
	var err error
	if inbox, err = filepath.Abs(inbox); err != nil {
		return fmt.Errorf("inbox folder: %w", err)
	}
	if lib, err = filepath.Abs(lib); err != nil {
		return fmt.Errorf("library folder: %w", err)
	}
	if err := library.ValidateInboxFolders(lib, inbox); err != nil {
		return err
	}
	o := &req.Options
	o.Inbox, o.LibraryFolder, o.Folders = inbox, lib, nil
	if !f.OutputFolder.IsSet() {
		o.OutputFolder = "" // the library folder (library.Run's default)
	}
	if f.Extract.IsSet() {
		o.Extract = f.Extract.Bool()
	} else {
		o.Extract = o.Apply && o.Unpack
	}
	return nil
}

// runPipeline is the console's library pipeline mode (--plan, --apply,
// --peanuts-flags). It needs no network unless the Peanuts refresh is on.
func (c *Console) runPipeline(settingsObj *settings.AppSettings) {
	if err := c.runPipelineTo(os.Stdout, settingsObj); err != nil {
		fmt.Printf("\nLibrary pipeline: %v\n", err)
		if c.sugarLogger != nil {
			c.sugarLogger.Errorf("library pipeline: %v", err)
		}
	}
}

func (c *Console) runPipelineTo(out io.Writer, settingsObj *settings.AppSettings) error {
	libraryFolder := settingsObj.Paths.LibraryFolder
	if c.consoleFlags != nil && c.consoleFlags.NspFolder.IsSet() && c.consoleFlags.NspFolder.String() != "" {
		libraryFolder = c.consoleFlags.NspFolder.String()
	}
	folders := library.Folders(libraryFolder, settingsObj.Paths.ScanFolders)
	inboxRun := wantsInboxRun(settingsObj.Pipeline(), c.consoleFlags)
	if len(folders) == 0 && !inboxRun {
		return errors.New("no folder to scan; set paths.library_folder in settings.json or pass -f")
	}
	recursive := settingsObj.Scan.Recursive
	if c.consoleFlags != nil && c.consoleFlags.Recursive.IsSet() {
		recursive = c.consoleFlags.Recursive.Bool()
	}
	req, err := pipelineRequestFrom(settingsObj.Pipeline(), c.consoleFlags, folders, recursive)
	if err != nil {
		return err
	}
	if err := applyInbox(&req, settingsObj.Pipeline(), c.consoleFlags, libraryFolder); err != nil {
		return err
	}
	if req.Options.Inbox != "" {
		fmt.Fprintf(out, "Inbox run: %s -> library %s\n", req.Options.Inbox, req.Options.LibraryFolder)
	}

	// Keys: the scan reads them through the settings singleton; the builder
	// may use its own keys file.
	appKeys, _ := settings.InitSwitchKeys(c.baseFolder)
	if (appKeys == nil || appKeys.GetKey("header_key") == "") && req.KeysPath != "" {
		// Discovery found nothing: use the keys path given for the pipeline
		// for the scan too, so NSP/XCI files without name tags can be read.
		if k, err := settings.InitSwitchKeysFromPath(req.KeysPath); err == nil {
			appKeys = k
		}
	}
	var appSource xcibuild.HexKeySource
	if appKeys != nil {
		appSource = appKeys
	}
	if appKeys == nil || appKeys.GetKey("header_key") == "" {
		fmt.Fprintln(out, "NOTE: keys file was not found, deep scan is disabled; the library is read from file name tags.")
	}
	deps, note := library.NewDeps(nil, req.Options.Merge, req.KeysPath, appSource)
	if note != "" {
		fmt.Fprintf(out, "NOTE: %s\n", note)
	}

	if req.PeanutsCheck {
		list, origin, note := peanuts.LoadList(context.Background(), req.PeanutsRefresh,
			peanuts.FetchOptions{URL: req.PeanutsURL, CacheDir: c.baseFolder})
		req.Options.Peanuts, req.Options.PeanutsSource, req.Options.PeanutsNote = list, origin, note
	}

	manager, err := db.NewLocalSwitchDBManager(c.baseFolder)
	if err != nil {
		return fmt.Errorf("open local files db: %w", err)
	}
	defer manager.Close()
	deps.Scanner = &library.DBScanner{Manager: manager, Recursive: recursive}
	lastStage := ""
	deps.Progress = func(stage string, done, total int, message string) {
		if stage != lastStage {
			lastStage = stage
			fmt.Fprintf(out, "[%s] %s\n", stage, message)
		}
	}

	report, err := library.Run(context.Background(), req.Options, deps)
	if req.Options.Apply {
		// Keep a record of every apply run, successful or not.
		logPath, logErr := library.WriteRunLog(filepath.Join(c.baseFolder, library.RunLogDirName), report, err)
		switch {
		case logErr != nil:
			fmt.Fprintf(out, "NOTE: %v\n", logErr)
		case logPath != "":
			fmt.Fprintf(out, "Run log saved: %s\n", logPath)
		}
	}
	if err != nil {
		return err
	}
	if err := library.WriteText(out, report, library.TextOptions{Peanuts: req.PeanutsCheck, Skipped: true, MissingList: c.consoleFlags != nil && c.consoleFlags.PeanutsFlags.IsSet() && c.consoleFlags.PeanutsFlags.Bool()}); err != nil {
		return err
	}
	return writeReportJSON(out, req.ReportJSON, report)
}

func writeReportJSON(stdout io.Writer, path string, report *library.Report) error {
	switch path {
	case "":
		return nil
	case "-":
		return library.WriteJSON(stdout, report)
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("write report JSON: %w", err)
	}
	if err := library.WriteJSON(f, report); err != nil {
		_ = f.Close()
		return fmt.Errorf("write report JSON: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write report JSON: %w", err)
	}
	fmt.Fprintf(stdout, "Report written to %s\n", path)
	return nil
}
