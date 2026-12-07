package console

import (
	"flag"
	"strconv"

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
}

// PipelineMode reports whether the console should run the library pipeline.
func (f *ConsoleFlags) PipelineMode() bool {
	return f != nil && (f.Plan.IsSet() && f.Plan.Bool() || f.Apply.IsSet() && f.Apply.Bool() || f.PeanutsFlags.IsSet() && f.PeanutsFlags.Bool())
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

	flag.Parse()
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
		{"peanuts-refresh", values.PeanutsRefresh}, {"report-json", values.ReportJSON},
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
