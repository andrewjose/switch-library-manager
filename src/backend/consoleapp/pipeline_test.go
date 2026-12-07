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

type mapKeys map[string]string

func (m mapKeys) GetKey(name string) string { return m[name] }

func TestBuilderKeys(t *testing.T) {
	if _, err := builderKeys("", nil); err == nil {
		t.Error("no keys accepted")
	}
	if _, err := builderKeys("", mapKeys{}); err == nil {
		t.Error("missing header_key accepted")
	}
	if k, err := builderKeys("", mapKeys{"header_key": strings.Repeat("00", 32)}); err != nil || k.Key("header_key") == nil {
		t.Errorf("app keys: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prod.keys"), []byte("header_key = "+strings.Repeat("11", 32)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, filepath.Join(dir, "prod.keys")} {
		if k, err := builderKeys(p, nil); err != nil || k.Key("header_key") == nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, err := builderKeys(filepath.Join(dir, "missing.keys"), nil); err == nil {
		t.Error("missing file accepted")
	}
}

func TestPipelineFoldersAndReportJSON(t *testing.T) {
	if got := pipelineFolders(" ", []string{"a"}); len(got) != 1 || got[0] != "a" {
		t.Errorf("%v", got)
	}
	if got := pipelineFolders("lib", nil); len(got) != 1 || got[0] != "lib" {
		t.Errorf("%v", got)
	}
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
