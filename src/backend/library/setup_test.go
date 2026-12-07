package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/peanuts"
)

type mapKeys map[string]string

func (m mapKeys) GetKey(name string) string { return m[name] }

func TestFolders(t *testing.T) {
	if got := Folders(" ", []string{"a", " "}); len(got) != 1 || got[0] != "a" {
		t.Errorf("%v", got)
	}
	if got := Folders("lib", nil); len(got) != 1 || got[0] != "lib" {
		t.Errorf("%v", got)
	}
	if got := Folders("lib", []string{"scan"}); len(got) != 2 || got[0] != "lib" || got[1] != "scan" {
		t.Errorf("%v", got)
	}
}

func TestBuilderKeys(t *testing.T) {
	if _, err := BuilderKeys("", nil); err == nil {
		t.Error("no keys accepted")
	}
	if _, err := BuilderKeys("", mapKeys{}); err == nil {
		t.Error("missing header_key accepted")
	}
	if k, err := BuilderKeys("", mapKeys{"header_key": strings.Repeat("00", 32)}); err != nil || k.Key("header_key") == nil {
		t.Errorf("app keys: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prod.keys"), []byte("header_key = "+strings.Repeat("11", 32)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, filepath.Join(dir, "prod.keys"), " " + dir + " "} {
		if k, err := BuilderKeys(p, nil); err != nil || k.Key("header_key") == nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	if _, err := BuilderKeys(filepath.Join(dir, "missing.keys"), nil); err == nil {
		t.Error("missing file accepted")
	}
}

func TestNewDeps(t *testing.T) {
	deps, note := NewDeps(nil, false, "", nil)
	if note != "" || deps.Builder != nil || deps.Inspect == nil || deps.Unpack == nil {
		t.Errorf("merge off: %+v %q", deps, note)
	}
	deps, note = NewDeps(nil, true, "", nil)
	if deps.Builder != nil || !strings.Contains(note, "merges are blocked") {
		t.Errorf("no keys: builder=%v note=%q", deps.Builder, note)
	}
	deps, note = NewDeps(nil, true, "", mapKeys{"header_key": strings.Repeat("00", 32)})
	if deps.Builder == nil || note != "" {
		t.Errorf("keys: builder=%v note=%q", deps.Builder, note)
	}
}

func TestPeanutsForScan(t *testing.T) {
	list, err := peanuts.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Entries) == 0 {
		t.Skip("empty snapshot")
	}
	e := list.Entries[0]
	if len(e.Builds) == 0 {
		t.Skip("first snapshot entry has no builds")
	}
	// A version no list entry supports: one above the highest build.
	var high uint32
	for _, b := range e.Builds {
		if b.Number > high {
			high = b.Number
		}
	}
	root := filepath.Join(t.TempDir(), "lib")
	in := ScanInput{Entries: []ScanEntry{
		{Path: filepath.Join(root, "game.nsp"), Size: 10, TitleID: e.TitleID, Version: 0},
		{Path: filepath.Join(root, "update.nsp"), Size: 10, TitleID: e.TitleID[:13] + "800", Version: int(high + 65536)},
		// Files in the trash folder are ignored.
		{Path: filepath.Join(root, "_to_delete", "old.nsp"), Size: 10, TitleID: list.Entries[len(list.Entries)-1].TitleID},
	}}
	if got := PeanutsForScan(in, []string{root}, "_to_delete", nil, "snapshot", "", true); got != nil {
		t.Fatalf("nil list gave %+v", got)
	}
	r := PeanutsForScan(in, []string{root}, "_to_delete", list, "snapshot", "fallback", false)
	if r.Source != "snapshot" || r.Note != "fallback" || r.AppVersion != list.AppVersion {
		t.Errorf("report header: %+v", r)
	}
	if r.VersionMismatches != 1 || r.NotInLibrary != 0 || len(r.Flags) != 1 {
		t.Fatalf("flags: %+v", r)
	}
	f := r.Flags[0]
	if f.Kind != "version-mismatch" || !strings.EqualFold(f.TitleID, e.TitleID) || f.Direction != "newer" || f.Have != high+65536 {
		t.Errorf("flag: %+v", f)
	}
	withMissing := PeanutsForScan(in, []string{root}, "_to_delete", list, "snapshot", "", true)
	if withMissing.NotInLibrary != len(list.Entries)-1 {
		t.Errorf("not in library = %d, want %d (trash file must not count)", withMissing.NotInLibrary, len(list.Entries)-1)
	}
}
