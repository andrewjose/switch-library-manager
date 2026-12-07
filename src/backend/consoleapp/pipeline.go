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

// builderKeys returns the key source for the XCI builder: the explicit keys
// path when given (a file, or a folder holding prod.keys), otherwise the keys
// the application already loaded. It returns nil when no usable header_key
// is available, which blocks merges in the preflight.
func builderKeys(keysPath string, appKeys xcibuild.HexKeySource) (xcibuild.KeyProvider, error) {
	if keysPath != "" {
		if !strings.EqualFold(filepath.Ext(keysPath), ".keys") {
			keysPath = filepath.Join(keysPath, "prod.keys")
		}
		keys, err := xcibuild.LoadKeys(keysPath)
		if err != nil {
			return nil, err
		}
		return keys, nil
	}
	if appKeys == nil {
		return nil, errors.New("no keys loaded")
	}
	provider := xcibuild.HexKeys{Source: appKeys}
	if provider.Key("header_key") == nil {
		return nil, errors.New("keys file has no header_key")
	}
	return provider, nil
}

// pipelineFolders lists the library folder first, then the scan folders.
func pipelineFolders(library string, scan []string) []string {
	out := []string{}
	if strings.TrimSpace(library) != "" {
		out = append(out, library)
	}
	return append(out, scan...)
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
	folders := pipelineFolders(libraryFolder, settingsObj.Paths.ScanFolders)
	if len(folders) == 0 {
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

	// Keys: the scan reads them through the settings singleton; the builder
	// may use its own keys file.
	appKeys, _ := settings.InitSwitchKeys(c.baseFolder)
	var appSource xcibuild.HexKeySource
	if appKeys != nil {
		appSource = appKeys
	}
	if appKeys == nil || appKeys.GetKey("header_key") == "" {
		fmt.Fprintln(out, "NOTE: keys file was not found, deep scan is disabled; the library is read from file name tags.")
	}
	deps := library.Deps{Inspect: library.InspectXCI, Unpack: library.UnpackArchive}
	if req.Options.Merge {
		keys, err := builderKeys(req.KeysPath, appSource)
		if err != nil {
			fmt.Fprintf(out, "NOTE: merges are blocked, the XCI builder has no keys: %v\n", err)
		} else {
			deps.Builder = &xcibuild.Builder{Keys: keys}
		}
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
	if err != nil {
		return err
	}
	if err := library.WriteText(out, report, library.TextOptions{Peanuts: req.PeanutsCheck, Skipped: true}); err != nil {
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
