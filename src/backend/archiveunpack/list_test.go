package archiveunpack

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func names(es []Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Name)
	}
	sort.Strings(out)
	return out
}

func TestListZipMatchesUnpackRules(t *testing.T) {
	z := makeZip(t, map[string]string{
		"Game/base.nsp": "BASE",
		"readme.txt":    "x",
		"sub\\upd.NSP":  "UPDATE",
		"Game/":         "",
	})
	got, err := List(z)
	if err != nil {
		t.Fatal(err)
	}
	if n := names(got); len(n) != 2 || n[0] != "base.nsp" || n[1] != "upd.NSP" {
		t.Fatalf("names %v", n)
	}
	for _, e := range got {
		if e.Name == "base.nsp" && e.Size != 4 || e.Name == "upd.NSP" && e.Size != 6 {
			t.Errorf("size %+v", e)
		}
	}
	// Listing writes nothing next to the archive.
	if ents, _ := os.ReadDir(filepath.Dir(z)); len(ents) != 1 {
		t.Errorf("List changed the folder: %v", ents)
	}
}

func TestList7z(t *testing.T) {
	got, err := List(filepath.Join("testdata", "basic.7z"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"base.nsp": 80, "upd.XCI": 60, "z.NSZ": 0}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for _, e := range got {
		if s, ok := want[e.Name]; !ok || s != e.Size {
			t.Errorf("%+v", e)
		}
	}
}

func TestListErrors(t *testing.T) {
	// enc.7z encrypts only the file contents, so its names and sizes are
	// readable; the password is needed at extraction (Unpack reports it).
	if es, err := List(filepath.Join("testdata", "enc.7z")); err != nil || len(es) == 0 {
		t.Errorf("enc.7z: %v %v", es, err)
	}
	if _, err := List(filepath.Join("testdata", "encheader.7z")); !errors.Is(err, ErrEncrypted) {
		t.Errorf("encheader.7z: %v", err)
	}
	if _, err := List("x.part2.rar"); !errors.Is(err, ErrMultiVolume) {
		t.Errorf("part2: %v", err)
	}
	if _, err := List("x.tar"); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("tar: %v", err)
	}
	if _, err := List(filepath.Join(t.TempDir(), "missing.zip")); err == nil {
		t.Error("missing zip should fail")
	}
}
