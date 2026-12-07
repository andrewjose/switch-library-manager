package library

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/db"
	"github.com/trembon/switch-library-manager/backend/pipeline"
	"github.com/trembon/switch-library-manager/backend/switchfs"
)

func info(dir, name string, size int64) db.ExtendedFileInfo {
	return db.ExtendedFileInfo{FileName: name, BaseFolder: dir + string(filepath.Separator), Size: size}
}

func TestFromLocalDB(t *testing.T) {
	dir := t.TempDir()
	xci := info(dir, "Game.xci", 100)
	oldUpd := info(dir, "Game [0100000000010800][v65536].nsp", 10)
	dupBase := info(dir, "Game copy [0100000000010000][v0].nsp", 90)
	meta := func(id string, v int, name string) *switchfs.ContentMetaAttributes {
		m := &switchfs.ContentMetaAttributes{TitleId: id, Version: v}
		if name != "" {
			m.Ncap = &switchfs.Nacp{TitleName: map[string]switchfs.NacpTitle{"AmericanEnglish": {Title: name}}}
		}
		return m
	}
	local := &db.LocalSwitchFilesDB{
		TitlesMap: map[string]*db.SwitchGameFiles{
			"0100000000010": {
				File:      db.SwitchFileInfo{ExtendedInfo: xci, Metadata: meta("0100000000010000", 0, "Embedded Name")},
				BaseExist: true,
				Updates: map[int]db.SwitchFileInfo{
					131072: {ExtendedInfo: xci, Metadata: meta("0100000000010800", 131072, "")},
					65536:  {ExtendedInfo: oldUpd, Metadata: meta("0100000000010800", 65536, "")},
				},
				Dlc: map[string]db.SwitchFileInfo{
					"0100000000011001": {ExtendedInfo: info(dir, "dlc.nsp", 5), Metadata: meta("0100000000011001", 0, "")},
					"0100000000011002": {ExtendedInfo: info(dir, "nil.nsp", 5)},
				},
			},
			"0100000000020": {Updates: map[int]db.SwitchFileInfo{}, Dlc: map[string]db.SwitchFileInfo{}},
			"0100000000030": nil,
		},
		Skipped: map[db.ExtendedFileInfo]db.SkippedFile{
			oldUpd:                       {ReasonCode: db.REASON_OLD_UPDATE, ReasonText: "old update file, newer update exist locally\nx"},
			dupBase:                      {ReasonCode: db.REASON_DUPLICATE, ReasonText: "duplicate base file\nx"},
			info(dir, "a.txt", 1):        {ReasonCode: db.REASON_UNSUPPORTED_TYPE, ReasonText: "file type is not supported"},
			{FileName: "d", IsDir: true}: {ReasonCode: db.REASON_UNRECOGNISED},
		},
	}
	in := FromLocalDB(local, nil, map[string]string{"0100000000020000": "Override"})
	if len(in.Entries) != 4 || len(in.Skipped) != 3 {
		t.Fatalf("entries %d skipped %d", len(in.Entries), len(in.Skipped))
	}
	if in.TitleNames["0100000000010000"] != "Embedded Name" || in.TitleNames["0100000000020000"] != "Override" {
		t.Fatalf("names %v", in.TitleNames)
	}
	res := Adapt(in, AdaptOptions{})
	paths := map[string]int{}
	for _, f := range res.Files {
		paths[filepath.Base(f.Path)] = len(f.Contents)
	}
	if paths["Game.xci"] != 2 || paths["Game [0100000000010800][v65536].nsp"] != 1 || paths["Game copy [0100000000010000][v0].nsp"] != 1 || paths["dlc.nsp"] != 1 {
		t.Fatalf("files %v", paths)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Code != "unsupported" {
		t.Fatalf("skipped %+v", res.Skipped)
	}
	if len(res.Games) != 1 || res.Games[0].Version != 131072 || res.Games[0].Name != "Embedded Name" {
		t.Fatalf("games %+v", res.Games)
	}
	if got := FromLocalDB(nil, nil, nil); len(got.Entries) != 0 {
		t.Error("nil db")
	}
	for code, want := range map[int]string{db.REASON_DUPLICATE: "duplicate", db.REASON_MALFORMED_FILE: "malformed", db.REASON_UNRECOGNISED: "unrecognised", 99: "code-99"} {
		if ReasonCode(code) != want {
			t.Errorf("ReasonCode(%d)", code)
		}
	}
	var s *DBScanner
	if _, err := s.Scan(nil); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Error("nil scanner")
	}
}

func TestFromLocalDBUsesCatalogNames(t *testing.T) {
	local := &db.LocalSwitchFilesDB{TitlesMap: map[string]*db.SwitchGameFiles{
		"0100000000040": {BaseExist: true, File: db.SwitchFileInfo{ExtendedInfo: info("/x", "f.nsp", 1),
			Metadata: &switchfs.ContentMetaAttributes{TitleId: "0100000000040000"}}},
	}}
	titles := &db.SwitchTitlesDB{TitlesMap: map[string]*db.SwitchTitle{"0100000000040": {Attributes: db.TitleAttributes{Name: "Catalog"}}}}
	if got := FromLocalDB(local, titles, nil).TitleNames["0100000000040000"]; got != "Catalog" {
		t.Fatalf("name %q", got)
	}
}

// Andrew's 2026-12-06 run: base.nsp, update.nsp and graze-test.xci (built
// from those two) with no name tags. The scan keeps the base from base.nsp,
// the update from the XCI, and lists update.nsp and the XCI as duplicates.
// With FileContents the plan trashes both NSPs and merges nothing.
func TestFromLocalDBUsesFileContentsForDuplicates(t *testing.T) {
	dir := t.TempDir()
	baseNSP := info(dir, "base.nsp", 90)
	updNSP := info(dir, "update.nsp", 20)
	xci := info(dir, "graze-test.xci", 110)
	meta := func(id string, v int) *switchfs.ContentMetaAttributes {
		return &switchfs.ContentMetaAttributes{TitleId: id, Version: v}
	}
	local := &db.LocalSwitchFilesDB{
		TitlesMap: map[string]*db.SwitchGameFiles{
			"0100000000010": {
				File:      db.SwitchFileInfo{ExtendedInfo: baseNSP, Metadata: meta("0100000000010000", 0)},
				BaseExist: true,
				Updates:   map[int]db.SwitchFileInfo{65536: {ExtendedInfo: xci, Metadata: meta("0100000000010800", 65536)}},
				Dlc:       map[string]db.SwitchFileInfo{},
			},
		},
		Skipped: map[db.ExtendedFileInfo]db.SkippedFile{
			xci:    {ReasonCode: db.REASON_DUPLICATE, ReasonText: "duplicate base file\nx"},
			updNSP: {ReasonCode: db.REASON_DUPLICATE, ReasonText: "duplicate update file\nx"},
		},
		FileContents: map[db.ExtendedFileInfo]map[string]*switchfs.ContentMetaAttributes{
			baseNSP: {"0100000000010000": meta("0100000000010000", 0)},
			updNSP:  {"0100000000010800": meta("0100000000010800", 65536)},
			xci:     {"0100000000010000": meta("0100000000010000", 0), "0100000000010800": meta("0100000000010800", 65536)},
		},
	}
	res := Adapt(FromLocalDB(local, nil, nil), AdaptOptions{})
	if len(res.Skipped) != 0 || len(res.FromFileName) != 0 || len(res.Files) != 3 {
		t.Fatalf("adapt %+v", res)
	}
	plan := pipeline.Make(res.Files, pipeline.Options{Merge: true, Cleanup: true, Trim: true})
	var got []string
	for _, a := range plan.Actions {
		got = append(got, string(a.Kind)+" "+filepath.Base(a.Sources[0]))
	}
	if strings.Join(got, "; ") != "trash base.nsp; trash update.nsp" || len(plan.Skipped) != 0 {
		t.Fatalf("plan %v skipped %+v", got, plan.Skipped)
	}

	// The old behaviour (no FileContents, e.g. a cached snapshot): update.nsp
	// is reported, not guessed.
	local.FileContents = nil
	res = Adapt(FromLocalDB(local, nil, nil), AdaptOptions{})
	if len(res.Skipped) != 1 || filepath.Base(res.Skipped[0].Path) != "update.nsp" {
		t.Fatalf("skipped %+v", res.Skipped)
	}
}
