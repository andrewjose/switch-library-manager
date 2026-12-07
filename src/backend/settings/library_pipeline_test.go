package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/peanuts"
)

func TestLibraryPipelineDefaultsForNewAndOlderFiles(t *testing.T) {
	for _, test := range []struct {
		name, json string
	}{
		{"new file", ""},
		{"existing file without section", `{"schema_version":2}`},
		{"null section", `{"schema_version":2,"library_pipeline":null}`},
		{"empty section values", `{"schema_version":2,"library_pipeline":{"trash_folder":" ","output_name_template":"","peanuts_url":""}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			isolateSettings(t)
			base := t.TempDir()
			if test.json != "" {
				if err := os.WriteFile(filepath.Join(base, SETTINGS_FILENAME), []byte(test.json), 0644); err != nil {
					t.Fatal(err)
				}
			}
			s, err := ReadSettings(base)
			if err != nil {
				t.Fatal(err)
			}
			p := s.Pipeline()
			if p.TrashFolder != "_to_delete" || p.OutputNameTemplate != "{BASE_NAME}" || p.PeanutsURL != peanuts.SourceURL || p.PeanutsRefresh || p.KeysPath != "" || p.OutputFolder != "" {
				t.Fatalf("defaults: %+v", p)
			}
			if test.name != "empty section values" && (!p.Unpack || !p.Merge || !p.Cleanup || !p.Trim || !p.PeanutsCheck || !p.PeanutsIncludeMissing) {
				t.Fatalf("stage defaults: %+v", p)
			}
		})
	}
}

func TestLibraryPipelinePartialSectionKeepsOtherDefaults(t *testing.T) {
	isolateSettings(t)
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, SETTINGS_FILENAME), []byte(`{"schema_version":2,"library_pipeline":{"merge":false,"peanuts_refresh":true,"keys_path":" C:/keys/prod.keys "}}`), 0644); err != nil {
		t.Fatal(err)
	}
	s, err := ReadSettings(base)
	if err != nil {
		t.Fatal(err)
	}
	p := s.Pipeline()
	if p.Merge || !p.Cleanup || !p.Trim || !p.PeanutsRefresh || p.KeysPath != "C:/keys/prod.keys" {
		t.Fatalf("%+v", p)
	}
	s.LibraryPipeline.Trim = false
	if err := SaveSettingsWithError(s, base); err != nil {
		t.Fatal(err)
	}
	settingsInstance = nil
	reloaded, err := ReadSettings(base)
	if err != nil {
		t.Fatal(err)
	}
	if rp := reloaded.Pipeline(); rp.Trim || rp.Merge || !rp.PeanutsRefresh {
		t.Fatalf("round trip: %+v", rp)
	}
	data, err := os.ReadFile(filepath.Join(base, SETTINGS_FILENAME))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"keys_path", "unpack", "merge", "cleanup", "trim", "trash_folder", "output_folder", "output_name_template", "peanuts_check", "peanuts_include_missing", "peanuts_refresh", "peanuts_url"} {
		if !strings.Contains(string(raw["library_pipeline"]), `"`+key+`"`) {
			t.Errorf("saved section lacks %q: %s", key, raw["library_pipeline"])
		}
	}
}

func TestLibraryPipelineValidation(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*LibraryPipelineSettings)
		want string
	}{
		{"url", func(p *LibraryPipelineSettings) { p.PeanutsURL = "ftp://x/y" }, "peanuts_url"},
		{"trash traversal", func(p *LibraryPipelineSettings) { p.TrashFolder = "../trash" }, "trash_folder must not contain"},
		{"trash empty name", func(p *LibraryPipelineSettings) { p.TrashFolder = "./" }, "trash_folder must name"},
		{"template separator", func(p *LibraryPipelineSettings) { p.OutputNameTemplate = "x/{BASE_NAME}" }, "must not contain"},
		{"template identity", func(p *LibraryPipelineSettings) { p.OutputNameTemplate = "{VERSION}" }, "must contain"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := defaultSettings()
			test.edit(s.LibraryPipeline)
			err := ValidateSettings(s)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
	s := defaultSettings()
	abs, _ := filepath.Abs("trash")
	s.LibraryPipeline.TrashFolder = abs
	s.LibraryPipeline.OutputNameTemplate = "{TITLE_NAME} [{TITLE_ID}]"
	if err := ValidateSettings(s); err != nil {
		t.Fatal(err)
	}
	if validateLibraryPipeline(nil) != nil {
		t.Error("nil section")
	}
	var nilSettings *AppSettings
	if nilSettings.Pipeline().TrashFolder != "_to_delete" {
		t.Error("nil settings defaults")
	}
}
