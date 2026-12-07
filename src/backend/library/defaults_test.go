package library

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

// Uses the real archiveunpack package (not available in the stdlib-only
// scratch check; runs in the real module).
func TestUnpackArchiveZip(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "set.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("folder/Game [0100000000010000][v0].nsp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("synthetic")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := UnpackArchive(archive, out)
	if err != nil || len(got) != 1 || filepath.Base(got[0]) != "Game [0100000000010000][v0].nsp" {
		t.Fatalf("%v %v", got, err)
	}
}
