package library

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/pipeline"
)

const (
	tBase = "0100000000010000"
	tUpd  = "0100000000010800"
	tDLC  = "0100000000011001"
	tB2   = "0100000000020000"
)

func TestContentFromFileName(t *testing.T) {
	for _, tc := range []struct {
		name string
		ok   bool
		want pipeline.Content
	}{
		{"Game [0100000000010000][v0].nsp", true, pipeline.Content{TitleID: tBase, Type: "BASE"}},
		{"Game [0100000000010800][v65536].nsp", true, pipeline.Content{TitleID: tUpd, Type: "UPD", Version: 65536}},
		{"Game [0100000000011001][V3].nsp", true, pipeline.Content{TitleID: tDLC, Type: "DLC", Version: 3}},
		{"Game [0100000000010000].nsp", false, pipeline.Content{}},
		{"Game [v1].nsp", false, pipeline.Content{}},
		{"Game [0100000000010000][v9999999999].nsp", false, pipeline.Content{}},
		{"Game [0000000000000001][v1].nsp", false, pipeline.Content{}}, // DLC without base
	} {
		got, ok := ContentFromFileName(tc.name)
		if ok != tc.ok || got != tc.want {
			t.Errorf("%s: got %+v %v, want %+v %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSmallHelpers(t *testing.T) {
	if KindOf("a.XCZ") != pipeline.KindXCI || KindOf("a.xci") != pipeline.KindXCI || KindOf("a.nsz") != pipeline.KindNSP {
		t.Error("KindOf")
	}
	if !IsSplitPart("game.nsp.00") || IsSplitPart("game.nsp") || IsSplitPart("x") {
		t.Error("IsSplitPart")
	}
	if !IsPartial("a.xci.PART") || IsPartial("a.xci") {
		t.Error("IsPartial")
	}
	for name, want := range map[string]bool{"a.zip": true, "a.RAR": true, "a.7z": true, "a.7z.002": true,
		"a.r01": true, "a.part2.rar": true, "a.nsp": false} {
		if IsArchiveName(name) != want {
			t.Errorf("IsArchiveName(%s)", name)
		}
	}
	if firstLine("a\nb") != "a" || firstLine(" c ") != "c" {
		t.Error("firstLine")
	}
}

func TestAdaptMergesMultiContentAndKeepsDiagnostics(t *testing.T) {
	root := t.TempDir()
	p := func(n string) string { return filepath.Join(root, n) }
	in := ScanInput{
		Entries: []ScanEntry{
			{Path: p("game.xci"), Size: 100, TitleID: strings.ToUpper(tBase), Version: 0},
			{Path: p("game.xci"), Size: 100, TitleID: tUpd, Version: 65536},
			{Path: p("game.xci"), Size: 100, TitleID: tUpd, Version: 1}, // lower version ignored
			{Path: p("dlc.nsp"), Size: 5, TitleID: tDLC, Version: 0},
			{Path: p("bad-version.nsp"), Size: 1, TitleID: tB2, Version: -1},
			{Path: p("bad-id.nsp"), Size: 1, TitleID: "xyz", Version: 0},
			{Path: p("split.nsp.00"), Size: 1, TitleID: tB2, Version: 0},
			{Path: p("_to_delete/old.nsp"), Size: 1, TitleID: tB2, Version: 0},
			{Path: "", TitleID: tB2},
		},
		Skipped: []ScanSkip{
			{Path: p("game.xci"), Reason: "duplicate base file\nx", Code: "duplicate", Redundant: true},
			{Path: p("dup [0100000000010000][v0].nsp"), Size: 9, Reason: "duplicate base file\nx\ny", Code: "duplicate", Redundant: true},
			{Path: p("dup [0100000000010000][v0].nsp"), Reason: "again", Redundant: true},
			{Path: p("noname.nsp"), Reason: "old update file\nmore", Code: "old-update", Redundant: true},
			{Path: p("readme.txt"), Reason: "file type is not supported", Code: "unsupported"},
			{Path: p("pack.zip"), Reason: "file type is not supported", Code: "unsupported"},
			{Path: p("out.xci.part"), Reason: "file type is not supported", Code: "unsupported"},
			{Path: p("_to_delete/x.nsp"), Reason: "dup", Redundant: true},
		},
		TitleNames: map[string]string{strings.ToUpper(tBase): "Test Game"},
	}
	inspected := map[string]bool{}
	res := Adapt(in, AdaptOptions{
		Inspect: func(path string) (int64, error) {
			inspected[path] = true
			return 512, nil
		},
		Exclude: func(path string) bool { return InTrash(path, []string{root}, "") },
	})
	if res.Excluded != 2 {
		t.Errorf("excluded = %d", res.Excluded)
	}
	byPath := map[string]pipeline.File{}
	for _, f := range res.Files {
		byPath[filepath.Base(f.Path)] = f
	}
	x := byPath["game.xci"]
	if x.Kind != pipeline.KindXCI || len(x.Contents) != 2 || x.Contents[1].Version != 65536 || x.TrimSavings != 512 || x.Size != 100 {
		t.Errorf("xci = %+v", x)
	}
	if !inspected[p("game.xci")] || len(inspected) != 1 {
		t.Errorf("inspected = %v", inspected)
	}
	if d := byPath["dup [0100000000010000][v0].nsp"]; len(d.Contents) != 1 || d.Size != 9 {
		t.Errorf("filename fallback = %+v", d)
	}
	if len(res.FromFileName) != 1 {
		t.Errorf("from file name = %v", res.FromFileName)
	}
	if _, ok := byPath["dlc.nsp"]; !ok || len(res.Files) != 3 {
		t.Errorf("files = %+v", res.Files)
	}
	codes := map[string]string{}
	for _, s := range res.Skipped {
		codes[filepath.Base(s.Path)] = s.Code
		if strings.Contains(s.Reason, "\n") || s.Stage != "scan" {
			t.Errorf("skip %+v", s)
		}
	}
	want := map[string]string{"bad-version.nsp": "unrecognised", "bad-id.nsp": "unrecognised", "split.nsp.00": "split",
		"noname.nsp": "old-update", "readme.txt": "unsupported"}
	for k, v := range want {
		if codes[k] != v {
			t.Errorf("skip %s = %q, want %q (all %v)", k, codes[k], v, codes)
		}
	}
	if len(res.Skipped) != len(want) {
		t.Errorf("skipped = %+v", res.Skipped)
	}
	if len(res.Games) != 1 || res.Games[0].TitleID != strings.ToUpper(tBase) || res.Games[0].Version != 65536 ||
		!res.Games[0].HasBase || res.Games[0].Name != "Test Game" {
		t.Errorf("games = %+v", res.Games)
	}
}

func TestAdaptInspectFailureIsWarning(t *testing.T) {
	in := ScanInput{Entries: []ScanEntry{{Path: "/x/a.xci", TitleID: tBase}, {Path: "/x/b.xcz", TitleID: tB2}}}
	res := Adapt(in, AdaptOptions{Inspect: func(string) (int64, error) { return 0, errors.New("boom") }})
	if len(res.Files) != 2 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "boom") {
		t.Errorf("%+v", res)
	}
}

func TestGamesWithoutBase(t *testing.T) {
	files := []pipeline.File{
		{Path: "u", Contents: []pipeline.Content{{TitleID: tUpd, Type: "UPD", Version: 7}}},
		{Path: "d", Contents: []pipeline.Content{{TitleID: tDLC, Type: "DLC", Version: 99}, {TitleID: "bad", Type: "DLC"}}},
	}
	g := Games(files, nil)
	if len(g) != 1 || g[0].HasBase || g[0].Version != 7 {
		t.Errorf("%+v", g)
	}
}

func TestGamesSkipsDLCOnly(t *testing.T) {
	files := []pipeline.File{{Path: "d", Contents: []pipeline.Content{{TitleID: tDLC, Type: "DLC", Version: 3}}}}
	if g := Games(files, nil); len(g) != 0 {
		t.Fatalf("DLC-only game should not be listed: %+v", g)
	}
}
