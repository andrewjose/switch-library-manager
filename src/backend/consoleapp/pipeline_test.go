package consoleapp

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/console"
	"github.com/trembon/switch-library-manager/backend/library"
	"github.com/trembon/switch-library-manager/backend/settings"
)

func parsedFlags(t *testing.T, args ...string) *console.ConsoleFlags {
	t.Helper()
	// console keeps its flags in package state; parse in a fresh flag set.
	originalFlags, originalArgs := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine, os.Args = originalFlags, originalArgs })
	flag.CommandLine = flag.NewFlagSet("slm", flag.ContinueOnError)
	os.Args = append([]string{"slm"}, args...)
	console.InitializeFlags()
	fs := flag.CommandLine
	f := &console.ConsoleFlags{}
	set := map[string]bool{}
	fs.Visit(func(fl *flag.Flag) { set[fl.Name] = true })
	pick := func(name string, target interface{ Set(string) error }) {
		if set[name] {
			_ = target.Set(fs.Lookup(name).Value.String())
		}
	}
	pick("plan", &f.Plan)
	pick("apply", &f.Apply)
	pick("unpack", &f.Unpack)
	pick("merge", &f.Merge)
	pick("cleanup", &f.Cleanup)
	pick("trim", &f.Trim)
	pick("keys", &f.Keys)
	pick("output-name", &f.OutputName)
	pick("output-folder", &f.OutputFolder)
	pick("trash-folder", &f.TrashFolder)
	pick("peanuts-flags", &f.PeanutsFlags)
	pick("peanuts-refresh", &f.PeanutsRefresh)
	pick("report-json", &f.ReportJSON)
	pick("inbox", &f.Inbox)
	pick("library-folder", &f.LibraryFolder)
	pick("extract", &f.Extract)
	return f
}

func TestPipelineRequestDefaultsToPlanFromSettings(t *testing.T) {
	p := settings.DefaultLibraryPipelineSettings()
	p.Trim = false
	p.KeysPath = "C:/keys"
	req, err := pipelineRequestFrom(p, parsedFlags(t, "--plan"), []string{"lib"}, true)
	if err != nil {
		t.Fatal(err)
	}
	o := req.Options
	if o.Apply || !o.Merge || !o.Cleanup || o.Trim || !o.Unpack || o.TrashFolder != "_to_delete" || o.OutputName != "{BASE_NAME}" ||
		req.KeysPath != "C:/keys" || !req.PeanutsCheck || req.PeanutsRefresh || !o.Recursive || o.Folders[0] != "lib" {
		t.Fatalf("%+v", req)
	}
	if _, err := pipelineRequestFrom(p, nil, nil, false); err != nil {
		t.Fatal(err)
	}
}

func TestPipelineRequestFlagOverrides(t *testing.T) {
	p := settings.DefaultLibraryPipelineSettings()
	p.PeanutsCheck = false
	req, err := pipelineRequestFrom(p, parsedFlags(t, "--apply", "--merge=false", "--keys", "k.keys", "--output-name", "{TITLE_ID}",
		"--output-folder", "out", "--trash-folder", "bin", "--peanuts-refresh", "--report-json", "r.json"), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	o := req.Options
	if !o.Apply || o.Merge || !o.Cleanup || o.OutputName != "{TITLE_ID}" || o.OutputFolder != "out" || o.TrashFolder != "bin" ||
		req.KeysPath != "k.keys" || !req.PeanutsRefresh || req.PeanutsCheck || req.ReportJSON != "r.json" {
		t.Fatalf("%+v", req)
	}
	if _, err := pipelineRequestFrom(p, parsedFlags(t, "--plan", "--apply"), nil, false); err == nil {
		t.Fatal("--plan with --apply accepted")
	}
	req, _ = pipelineRequestFrom(p, parsedFlags(t, "--peanuts-flags"), nil, false)
	if o := req.Options; o.Merge || o.Cleanup || o.Trim || o.Unpack || o.Apply || !req.PeanutsCheck || !o.PeanutsIncludeMissing {
		t.Fatalf("peanuts only: %+v", req)
	}
	req, _ = pipelineRequestFrom(p, parsedFlags(t, "--plan", "--peanuts-flags"), nil, false)
	if !req.Options.Merge || !req.PeanutsCheck {
		t.Fatalf("plan + peanuts: %+v", req)
	}
}

func TestWriteReportJSON(t *testing.T) {
	r := &library.Report{Mode: library.ModePlan}
	var out bytes.Buffer
	if err := writeReportJSON(&out, "", r); err != nil || out.Len() != 0 {
		t.Fatal("empty path wrote output")
	}
	if err := writeReportJSON(&out, "-", r); err != nil || !json.Valid(out.Bytes()) {
		t.Fatalf("stdout JSON: %v %s", err, out.String())
	}
	path := filepath.Join(t.TempDir(), "r.json")
	out.Reset()
	if err := writeReportJSON(&out, path, r); err != nil || !strings.Contains(out.String(), path) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !json.Valid(data) {
		t.Fatal("file JSON invalid")
	}
	if err := writeReportJSON(&out, filepath.Join(t.TempDir(), "no", "r.json"), r); err == nil {
		t.Fatal("bad path accepted")
	}
}

func TestRunPipelineNeedsFolder(t *testing.T) {
	c := CreateConsole(t.TempDir(), nil, &console.ConsoleFlags{})
	s := &settings.AppSettings{}
	var out bytes.Buffer
	if err := c.runPipelineTo(&out, s); err == nil || !strings.Contains(err.Error(), "no folder") {
		t.Fatalf("%v", err)
	}
}

func TestInboxRequest(t *testing.T) {
	base := t.TempDir()
	inbox, lib, other := filepath.Join(base, "Inbox"), filepath.Join(base, "XCI"), filepath.Join(base, "Lib2")
	p := settings.DefaultLibraryPipelineSettings()
	p.OutputFolder = filepath.Join(base, "out")
	build := func(p settings.LibraryPipelineSettings, fallback string, args ...string) (pipelineRequest, error) {
		f := parsedFlags(t, args...)
		req, err := pipelineRequestFrom(p, f, []string{"lib"}, true)
		if err != nil {
			return req, err
		}
		return req, applyInbox(&req, p, f, fallback)
	}

	// Explicit folders; plan by default, no extract unless asked.
	req, err := build(p, "", "--inbox", inbox, "--library-folder", lib)
	if err != nil {
		t.Fatal(err)
	}
	o := req.Options
	if o.Inbox != inbox || o.LibraryFolder != lib || o.Folders != nil || o.OutputFolder != "" || o.Extract || o.Apply {
		t.Fatalf("%+v", o)
	}
	// --apply extracts by default (unpack on); --extract=false turns it off.
	if req, _ := build(p, "", "--inbox", inbox, "--library-folder", lib, "--apply"); !req.Options.Extract {
		t.Error("--apply should extract")
	}
	if req, _ := build(p, "", "--inbox", inbox, "--library-folder", lib, "--apply", "--unpack=false"); req.Options.Extract {
		t.Error("--unpack=false should not extract")
	}
	if req, _ := build(p, "", "--inbox", inbox, "--library-folder", lib, "--apply", "--extract=false"); req.Options.Extract {
		t.Error("--extract=false ignored")
	}
	if req, _ := build(p, "", "--inbox", inbox, "--library-folder", lib, "--extract"); !req.Options.Extract || req.Options.Apply {
		t.Error("--extract with a plan")
	}
	if req, _ := build(p, "", "--inbox", inbox, "--library-folder", lib, "--output-folder", other); req.Options.OutputFolder != other {
		t.Error("--output-folder ignored")
	}

	// Saved settings: a bare --inbox (or --extract) is enough.
	saved := p
	saved.InboxFolder, saved.LibraryFolder = inbox, lib
	for _, args := range [][]string{{"--inbox"}, {"--extract"}, {"--inbox", "--apply"}} {
		req, err := build(saved, "", args...)
		if err != nil || req.Options.Inbox != inbox || req.Options.LibraryFolder != lib {
			t.Errorf("%v: %v %+v", args, err, req.Options)
		}
	}
	// --library-folder beats the setting; -f is the last fallback.
	if req, _ := build(saved, "", "--inbox", "--library-folder", other); req.Options.LibraryFolder != other {
		t.Error("--library-folder does not override")
	}
	noLib := saved
	noLib.LibraryFolder = ""
	if req, _ := build(noLib, lib, "--inbox"); req.Options.LibraryFolder != lib {
		t.Error("-f fallback")
	}

	for _, test := range []struct {
		p    settings.LibraryPipelineSettings
		args []string
		want string
	}{
		{p, []string{"--inbox"}, "no inbox folder"},
		{p, []string{"--extract"}, "--extract needs an inbox"},
		{p, []string{"--plan", "--library-folder", lib}, "only used with --inbox"},
		{p, []string{"--inbox", inbox}, "no library folder"},
		{p, []string{"--inbox", inbox, "--library-folder", filepath.Join(inbox, "x")}, "separate"},
	} {
		if _, err := build(test.p, "", test.args...); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%v: %v", test.args, err)
		}
	}
	// Not an inbox run: nothing changes.
	req, err = build(p, "", "--plan")
	if err != nil || req.Options.Inbox != "" || req.Options.OutputFolder != p.OutputFolder {
		t.Fatalf("%v %+v", err, req.Options)
	}
	if wantsInboxRun(p, nil) {
		t.Error("nil flags")
	}
}
