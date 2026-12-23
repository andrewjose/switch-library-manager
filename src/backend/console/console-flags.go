package console

import (
	"flag"
	"os"
	"strconv"
	"strings"

	"go.uber.org/zap"
)

type flagValue struct {
	set   bool
	value string
}

func (sf *flagValue) Set(x string) error {
	sf.value = x
	sf.set = true
	return nil
}
func (sf *flagValue) String() string {
	return sf.value
}
func (sf *flagValue) Bool() bool {
	convert, _ := strconv.ParseBool(sf.value)
	return convert
}
func (sf *flagValue) IsSet() bool {
	return sf.set
}

type ConsoleFlags struct {
	Mode       flagValue
	NspFolder  flagValue
	Recursive  flagValue
	ExportCsv  flagValue
	ExportXlsx flagValue

	// Library pipeline (see docs/library-pipeline.md). Plan, Apply or
	// PeanutsFlags selects the pipeline instead of the normal console flow.
	Plan           flagValue
	Apply          flagValue
	Unpack         flagValue
	Merge          flagValue
	Cleanup        flagValue
	Trim           flagValue
	Keys           flagValue
	OutputName     flagValue
	OutputFolder   flagValue
	TrashFolder    flagValue
	PeanutsFlags   flagValue
	PeanutsRefresh flagValue
	ReportJSON     flagValue
	Only           flagValue
	// Inbox selects an inbox run. Its value is the inbox folder; "" (a bare
	// --inbox) means library_pipeline.inbox_folder from settings.
	Inbox flagValue
	// LibraryFolder is the XCI library of an inbox run (overrides
	// library_pipeline.library_folder).
	LibraryFolder flagValue
	// Extract runs the extract phase (archives in the inbox are extracted
	// beside themselves before the plan; nothing is moved or deleted).
	Extract flagValue
}

// PipelineMode reports whether the console should run the library pipeline.
func (f *ConsoleFlags) PipelineMode() bool {
	return f != nil && (f.Plan.IsSet() && f.Plan.Bool() || f.Apply.IsSet() && f.Apply.Bool() || f.PeanutsFlags.IsSet() && f.PeanutsFlags.Bool() ||
		f.Inbox.IsSet() || f.Extract.IsSet() && f.Extract.Bool())
}

// InboxRun reports whether the pipeline should run on an inbox folder.
func (f *ConsoleFlags) InboxRun() bool {
	return f != nil && f.Inbox.IsSet()
}

// normalizeArgs lets --inbox be given without a value (then the saved
// library_pipeline.inbox_folder is used): a bare --inbox at the end or
// followed by another flag becomes --inbox=.
func normalizeArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for i, a := range args {
		if a == "--" {
			return append(out, args[i:]...)
		}
		if a == "-inbox" || a == "--inbox" {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				out = append(out, a+"=")
				continue
			}
		}
		out = append(out, a)
	}
	return out
}

var mode string
var nspFolder string
var recursive bool
var exportCsv string
var exportXlsx string

var (
	pipelinePlan, pipelineApply                                  bool
	pipelineUnpack, pipelineMerge, pipelineCleanup, pipelineTrim bool
	pipelineKeys, pipelineOutputName, pipelineOutputFolder       string
	pipelineTrashFolder, pipelineReportJSON, pipelineOnly        string
	peanutsFlags, peanutsRefresh                                 bool
	pipelineInbox, pipelineLibraryFolder                         string
	pipelineExtract                                              bool
)

func InitializeFlags() {
	if flag.Parsed() {
		return
	}

	flag.StringVar(&mode, "m", "", "console or gui, overrides the gui flag in settings.json")
	flag.StringVar(&nspFolder, "f", "", "path to NSP folder")
	flag.BoolVar(&recursive, "r", true, "recursively scan sub folders")
	flag.StringVar(&exportCsv, "e", "", "output missing updates, dlcs and issues as csv")
	flag.StringVar(&exportXlsx, "export-xlsx", "", "output missing updates, dlcs and issues as Excel workbooks")

	flag.BoolVar(&pipelinePlan, "plan", false, "library pipeline: show what unpack/merge/cleanup/trim would do (dry run, the default of the pipeline)")
	flag.BoolVar(&pipelineApply, "apply", false, "library pipeline: run the plan (removed files are moved to the trash folder, never deleted)")
	flag.BoolVar(&pipelineUnpack, "unpack", true, "library pipeline: unpack .zip/.rar/.7z archives first (overrides settings)")
	flag.BoolVar(&pipelineMerge, "merge", true, "library pipeline: merge each game's NSPs into one XCI (overrides settings)")
	flag.BoolVar(&pipelineCleanup, "cleanup", true, "library pipeline: move duplicates and covered NSPs to the trash folder (overrides settings)")
	flag.BoolVar(&pipelineTrim, "trim", true, "library pipeline: trim XCIs (overrides settings)")
	flag.StringVar(&pipelineKeys, "keys", "", "library pipeline: prod.keys file or folder for the XCI builder (overrides settings)")
	flag.StringVar(&pipelineOutputName, "output-name", "", "library pipeline: merged XCI name template, e.g. \"{TITLE_NAME} [{TITLE_ID}][v{VERSION}]\" (overrides settings)")
	flag.StringVar(&pipelineOutputFolder, "output-folder", "", "library pipeline: folder for merged XCIs (default: beside the base NSP)")
	flag.StringVar(&pipelineTrashFolder, "trash-folder", "", "library pipeline: trash folder name or absolute path (default _to_delete)")
	flag.BoolVar(&peanutsFlags, "peanuts-flags", false, "print Peanuts Native cross-check flags (version mismatches and supported games not in the library)")
	flag.BoolVar(&peanutsRefresh, "peanuts-refresh", false, "download the latest Peanuts Native list before the check (overrides settings; off = offline)")
	flag.StringVar(&pipelineOnly, "only", "", "library pipeline: only act on games whose files mention this text (a name, folder or title ID); a game's merge and moves stay together")
	flag.StringVar(&pipelineReportJSON, "report-json", "", "library pipeline: also write the report as JSON to this file (- for stdout)")

	flag.StringVar(&pipelineInbox, "inbox", "", "library pipeline: inbox run on this folder (new dumps, updates, DLC, archives); merged XCIs go to the library folder. A bare --inbox uses library_pipeline.inbox_folder")
	flag.StringVar(&pipelineLibraryFolder, "library-folder", "", "library pipeline: XCI library folder of an inbox run (overrides library_pipeline.library_folder; default -f / paths.library_folder)")
	flag.BoolVar(&pipelineExtract, "extract", false, "library pipeline: extract archives in the inbox beside themselves before the plan (archives are kept; default on with --apply when unpack is on)")

	// flag.Parse with a bare --inbox allowed (see normalizeArgs).
	_ = flag.CommandLine.Parse(normalizeArgs(os.Args[1:]))
}

var (
	consoleFlagsInstance *ConsoleFlags
)

func GetFlagsValues() *ConsoleFlags {
	if consoleFlagsInstance != nil {
		return consoleFlagsInstance
	}
	if !flag.Parsed() {
		InitializeFlags()
	}

	flagset := make(map[string]bool)
	flag.Visit(func(f *flag.Flag) { flagset[f.Name] = true })

	modeFlag := &flagValue{}
	if flagset["m"] {
		modeFlag.Set(mode)
	}

	nspFolderFlag := &flagValue{}
	if flagset["f"] {
		nspFolderFlag.Set(nspFolder)
	}

	recursiveFlag := &flagValue{}
	if flagset["r"] {
		recursiveFlag.Set(strconv.FormatBool(recursive))
	}

	exportCsvFlag := &flagValue{}
	if flagset["e"] {
		exportCsvFlag.Set(exportCsv)
	}
	exportXlsxFlag := &flagValue{}
	if flagset["export-xlsx"] {
		exportXlsxFlag.Set(exportXlsx)
	}

	visited := func(name, value string) flagValue {
		v := flagValue{}
		if flagset[name] {
			v.Set(value)
		}
		return v
	}
	bools := func(name string, value bool) flagValue { return visited(name, strconv.FormatBool(value)) }

	consoleFlagsInstance = &ConsoleFlags{
		Mode:       *modeFlag,
		NspFolder:  *nspFolderFlag,
		Recursive:  *recursiveFlag,
		ExportCsv:  *exportCsvFlag,
		ExportXlsx: *exportXlsxFlag,

		Plan:           bools("plan", pipelinePlan),
		Apply:          bools("apply", pipelineApply),
		Unpack:         bools("unpack", pipelineUnpack),
		Merge:          bools("merge", pipelineMerge),
		Cleanup:        bools("cleanup", pipelineCleanup),
		Trim:           bools("trim", pipelineTrim),
		Keys:           visited("keys", pipelineKeys),
		OutputName:     visited("output-name", pipelineOutputName),
		OutputFolder:   visited("output-folder", pipelineOutputFolder),
		TrashFolder:    visited("trash-folder", pipelineTrashFolder),
		PeanutsFlags:   bools("peanuts-flags", peanutsFlags),
		PeanutsRefresh: bools("peanuts-refresh", peanutsRefresh),
		ReportJSON:     visited("report-json", pipelineReportJSON),
		Only:           visited("only", pipelineOnly),
		Inbox:          visited("inbox", pipelineInbox),
		LibraryFolder:  visited("library-folder", pipelineLibraryFolder),
		Extract:        bools("extract", pipelineExtract),
	}

	return consoleFlagsInstance
}

func LogFlags(sugar *zap.SugaredLogger) {
	values := GetFlagsValues()

	logFlag(sugar, "m", values.Mode)
	logFlag(sugar, "f", values.NspFolder)
	logFlag(sugar, "r", values.Recursive)
	logFlag(sugar, "e", values.ExportCsv)
	logFlag(sugar, "export-xlsx", values.ExportXlsx)
	for _, f := range []struct {
		name  string
		value flagValue
	}{
		{"plan", values.Plan}, {"apply", values.Apply}, {"unpack", values.Unpack}, {"merge", values.Merge},
		{"cleanup", values.Cleanup}, {"trim", values.Trim}, {"keys", values.Keys}, {"output-name", values.OutputName},
		{"output-folder", values.OutputFolder}, {"trash-folder", values.TrashFolder}, {"peanuts-flags", values.PeanutsFlags},
		{"peanuts-refresh", values.PeanutsRefresh}, {"report-json", values.ReportJSON}, {"only", values.Only},
		{"inbox", values.Inbox}, {"library-folder", values.LibraryFolder}, {"extract", values.Extract},
	} {
		if f.value.IsSet() {
			logFlag(sugar, f.name, f.value)
		}
	}
}

func logFlag(sugar *zap.SugaredLogger, flagName string, flag flagValue) {
	if !flag.set {
		sugar.Infof("[Flag -%v: %v]", flagName, "<missing>")
	} else {
		sugar.Infof("[Flag -%v: %v]", flagName, flag.value)
	}
}
