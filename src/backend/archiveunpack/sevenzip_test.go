package archiveunpack

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Fixtures in testdata/ were produced with py7zr (a 7-Zip writer):
//   basic.7z      Game/base.nsp, sub/upd.XCI, readme.txt, x/y/z.NSZ (empty file)
//   enc.7z        a.nsp, content encrypted with password "pw", headers readable
//   encheader.7z  same with header encryption
// See docs/library-pipeline.md, "Archive fixtures".

func TestUnpack7zFlattensAndFilters(t *testing.T) {
	dest := t.TempDir()
	res, err := Unpack(filepath.Join("testdata", "basic.7z"), dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Extracted) != 3 || len(res.Skipped) != 1 {
		t.Fatalf("%+v", res)
	}
	for name, want := range map[string]int{"base.nsp": 80, "upd.XCI": 60, "z.NSZ": 0} {
		b, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil || len(b) != want {
			t.Errorf("%s: len %d err %v", name, len(b), err)
		}
	}
	assertNoPartFiles(t, dest)
	// Second run refuses to overwrite and changes nothing.
	if _, err := Unpack(filepath.Join("testdata", "basic.7z"), dest); err == nil {
		t.Fatal("expected overwrite refusal")
	}
}

func TestUnpack7zEncrypted(t *testing.T) {
	for _, n := range []string{"enc.7z", "encheader.7z"} {
		dest := t.TempDir()
		_, err := Unpack(filepath.Join("testdata", n), dest)
		if !errors.Is(err, ErrEncrypted) {
			t.Errorf("%s: got %v", n, err)
		}
		if entries, _ := os.ReadDir(dest); len(entries) != 0 {
			t.Errorf("%s: files written %v", n, entries)
		}
	}
}

func TestUnpack7zBadInput(t *testing.T) {
	if _, err := Unpack(writeTemp(t, "x.7z", []byte("garbage garbage garbage")), t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
	if _, err := Unpack(filepath.Join(t.TempDir(), "none.7z"), t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
	// Truncated archive.
	b, _ := os.ReadFile(filepath.Join("testdata", "basic.7z"))
	if _, err := Unpack(writeTemp(t, "t.7z", b[:len(b)/2]), t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}

func TestUnpack7zLimits(t *testing.T) {
	old, oldN := MaxEntrySize, MaxEntries
	defer func() { MaxEntrySize, MaxEntries = old, oldN }()
	MaxEntrySize = 10
	if _, err := Unpack(filepath.Join("testdata", "basic.7z"), t.TempDir()); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
}
