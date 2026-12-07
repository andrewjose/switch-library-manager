package peanuts

import "testing"

func TestSnapshotLoads(t *testing.T) {
	l, err := Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) < 100 {
		t.Fatalf("snapshot has %d games", len(l.Entries))
	}
	e, ok := l.Lookup("01006bb00c6f0000") // Link's Awakening, lower case lookup
	if !ok || len(e.Builds) == 0 {
		t.Fatalf("lookup failed: %v %v", e, ok)
	}
}

const sample = `{"app_version":"1","games":[
 {"title_id":"0100A00019DE0000","name":"Hades II","companion":false,"builds":[{"number":655360,"display":"1.0.141667"},{"number":0,"display":"0.0.126424"}]},
 {"title_id":"0100300012F2A000","name":"Advance Wars","companion":false,"builds":[{"number":0,"display":"1.0.0"}]},
 {"title_id":"010013C00E930000","name":"Silksong","companion":true,"builds":[{"number":65536,"display":""}]},
 {"title_id":"0100EMPTY0000000","name":"Empty","builds":[]}]}`

func TestCompare(t *testing.T) {
	l, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	lib := []Game{
		{TitleID: "0100a00019de0000", Version: 655360},            // supported: no flag
		{TitleID: "0100300012F2A000", Name: "AW", Version: 65536}, // newer than the only build
		{TitleID: "010013C00E930000", Version: 0},                 // older
		{TitleID: "0100AAAAAAAAA000", Version: 5},                 // not on list: ignored
		{TitleID: "0100EMPTY0000000", Version: 3},                 // no builds: no panic
	}
	flags := l.Compare(lib, false)
	got := map[string]Direction{}
	for _, f := range flags {
		if f.Kind != VersionMismatch {
			t.Fatalf("unexpected kind %v", f.Kind)
		}
		got[f.TitleID] = f.Direction
	}
	if len(got) != 3 || got["0100300012F2A000"] != Newer || got["010013C00E930000"] != Older || got["0100EMPTY0000000"] != Different {
		t.Fatalf("flags: %+v", got)
	}
	if flags[0].Name != "AW" && flags[0].Name != "Empty" && flags[0].Name != "Silksong" {
		t.Fatalf("not sorted by name: %+v", flags)
	}
}

func TestDifferentAndMissing(t *testing.T) {
	l, _ := Parse([]byte(sample))
	// 100 lies between Hades II's builds 0 and 655360 and matches neither.
	flags := l.Compare([]Game{{TitleID: "0100A00019DE0000", Version: 100}}, true)
	var diff, missing int
	for _, f := range flags {
		switch f.Kind {
		case VersionMismatch:
			if f.Direction == Different {
				diff++
			}
		case NotInLibrary:
			missing++
		}
	}
	if diff != 1 || missing != 3 {
		t.Fatalf("diff=%d missing=%d flags=%+v", diff, missing, flags)
	}
	if flags[0].Kind != VersionMismatch {
		t.Fatal("mismatches should sort before missing")
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse([]byte("not json")); err == nil {
		t.Fatal("want error")
	}
	if _, err := Parse([]byte(`{"games":[]}`)); err == nil {
		t.Fatal("want error for empty list")
	}
}
