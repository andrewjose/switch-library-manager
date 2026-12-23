package console

import (
	"flag"
	"os"
	"testing"
)

func TestExportFlagsCanBeCombined(t *testing.T) {
	originalFlags, originalArgs, originalInstance := flag.CommandLine, os.Args, consoleFlagsInstance
	originalMode, originalFolder, originalRecursive, originalCSV, originalXLSX := mode, nspFolder, recursive, exportCsv, exportXlsx
	t.Cleanup(func() {
		flag.CommandLine, os.Args, consoleFlagsInstance = originalFlags, originalArgs, originalInstance
		mode, nspFolder, recursive, exportCsv, exportXlsx = originalMode, originalFolder, originalRecursive, originalCSV, originalXLSX
	})
	for _, test := range []struct {
		name      string
		args      []string
		csv, xlsx bool
	}{
		{"disabled", nil, false, false},
		{"csv", []string{"-e", "csv reports"}, true, false},
		{"xlsx", []string{"-export-xlsx", "excel reports"}, false, true},
		{"both", []string{"-e", "csv reports", "-export-xlsx", "excel reports"}, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			flag.CommandLine = flag.NewFlagSet("slm", flag.ContinueOnError)
			os.Args = append([]string{"slm"}, test.args...)
			consoleFlagsInstance = nil
			InitializeFlags()
			got := GetFlagsValues()
			if got.ExportCsv.IsSet() != test.csv || got.ExportXlsx.IsSet() != test.xlsx {
				t.Fatalf("flags = %+v", got)
			}
			if test.csv && got.ExportCsv.String() != "csv reports" {
				t.Error("CSV folder missing")
			}
			if test.xlsx && got.ExportXlsx.String() != "excel reports" {
				t.Error("Excel folder missing")
			}
		})
	}
}

func TestPipelineFlags(t *testing.T) {
	originalFlags, originalArgs, originalInstance := flag.CommandLine, os.Args, consoleFlagsInstance
	t.Cleanup(func() {
		flag.CommandLine, os.Args, consoleFlagsInstance = originalFlags, originalArgs, originalInstance
	})
	parse := func(args ...string) *ConsoleFlags {
		flag.CommandLine = flag.NewFlagSet("slm", flag.ContinueOnError)
		os.Args = append([]string{"slm"}, args...)
		consoleFlagsInstance = nil
		InitializeFlags()
		return GetFlagsValues()
	}

	got := parse()
	if got.PipelineMode() || got.Merge.IsSet() || got.Keys.IsSet() {
		t.Fatalf("defaults: %+v", got)
	}
	if (*ConsoleFlags)(nil).PipelineMode() {
		t.Fatal("nil flags")
	}
	for _, args := range [][]string{{"--plan"}, {"-apply"}, {"--peanuts-flags"}} {
		if !parse(args...).PipelineMode() {
			t.Errorf("%v does not select the pipeline", args)
		}
	}
	if parse("--plan=false").PipelineMode() {
		t.Error("--plan=false selects the pipeline")
	}
	got = parse("--apply", "--merge=false", "--trim=0", "--keys", "C:/k/prod.keys", "--output-name", "{TITLE_ID}",
		"--output-folder", "out", "--trash-folder", "bin", "--peanuts-refresh", "--report-json", "-", "--unpack=false", "--cleanup")
	if !got.Apply.Bool() || !got.Merge.IsSet() || got.Merge.Bool() || got.Trim.Bool() || got.Unpack.Bool() || !got.Cleanup.Bool() {
		t.Fatalf("toggles: %+v", got)
	}
	if got.Keys.String() != "C:/k/prod.keys" || got.OutputName.String() != "{TITLE_ID}" || got.OutputFolder.String() != "out" ||
		got.TrashFolder.String() != "bin" || !got.PeanutsRefresh.Bool() || got.ReportJSON.String() != "-" || got.Plan.IsSet() {
		t.Fatalf("values: %+v", got)
	}
}

func TestInboxFlags(t *testing.T) {
	originalFlags, originalArgs, originalInstance := flag.CommandLine, os.Args, consoleFlagsInstance
	originalInbox, originalLib, originalExtract := pipelineInbox, pipelineLibraryFolder, pipelineExtract
	t.Cleanup(func() {
		flag.CommandLine, os.Args, consoleFlagsInstance = originalFlags, originalArgs, originalInstance
		pipelineInbox, pipelineLibraryFolder, pipelineExtract = originalInbox, originalLib, originalExtract
	})
	parse := func(args ...string) *ConsoleFlags {
		flag.CommandLine = flag.NewFlagSet("slm", flag.ContinueOnError)
		os.Args = append([]string{"slm"}, args...)
		consoleFlagsInstance = nil
		pipelineInbox, pipelineLibraryFolder, pipelineExtract = "", "", false
		InitializeFlags()
		return GetFlagsValues()
	}

	got := parse()
	if got.InboxRun() || got.Inbox.IsSet() || got.LibraryFolder.IsSet() || got.Extract.IsSet() || (*ConsoleFlags)(nil).InboxRun() {
		t.Fatalf("defaults: %+v", got)
	}
	got = parse("--inbox", "D:/Inbox", "--library-folder", "E:/XCI", "--extract", "--apply")
	if !got.InboxRun() || !got.PipelineMode() || got.Inbox.String() != "D:/Inbox" || got.LibraryFolder.String() != "E:/XCI" ||
		!got.Extract.Bool() || !got.Apply.Bool() {
		t.Fatalf("values: %+v", got)
	}
	// A bare --inbox (saved inbox folder), at the end or before a flag.
	for _, args := range [][]string{{"--inbox"}, {"-inbox", "--plan"}, {"--inbox", "-extract"}, {"--inbox="}} {
		got = parse(args...)
		if !got.InboxRun() || !got.PipelineMode() || got.Inbox.String() != "" {
			t.Errorf("%v: %+v", args, got.Inbox)
		}
	}
	if got := parse("--inbox", "--extract"); !got.Extract.Bool() {
		t.Error("--extract after a bare --inbox lost")
	}
	if !parse("--extract").PipelineMode() || parse("--extract=false").PipelineMode() {
		t.Error("--extract pipeline mode")
	}
	if got := normalizeArgs([]string{"--", "--inbox"}); len(got) != 2 || got[1] != "--inbox" {
		t.Errorf("after --: %v", got)
	}
}
