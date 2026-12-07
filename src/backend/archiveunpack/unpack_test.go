package archiveunpack

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func makeZip(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for n, c := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(c))
	}
	zw.Close()
	f.Close()
	return p
}

func TestUnpackZipFlattensAndFilters(t *testing.T) {
	z := makeZip(t, map[string]string{
		"Game/base.nsp":  "BASE",
		"../../evil.nsp": "EVIL",
		"readme.txt":     "x",
		"sub\\upd.NSP":   "UPD",
		"Game/":          "",
	})
	dest := t.TempDir()
	res, err := Unpack(z, dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Extracted) != 3 {
		t.Fatalf("extracted %v", res.Extracted)
	}
	for _, name := range []string{"base.nsp", "evil.nsp", "upd.NSP"} {
		if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "..", "evil.nsp")); err == nil {
		t.Error("path traversal escaped destination")
	}
	if len(res.Skipped) != 2 {
		t.Errorf("skipped %v", res.Skipped)
	}
}

func TestUnpackRefusesOverwrite(t *testing.T) {
	z := makeZip(t, map[string]string{"a.nsp": "NEW"})
	dest := t.TempDir()
	os.WriteFile(filepath.Join(dest, "a.nsp"), []byte("OLD"), 0o644)
	if _, err := Unpack(z, dest); err == nil {
		t.Fatal("expected overwrite refusal")
	}
	b, _ := os.ReadFile(filepath.Join(dest, "a.nsp"))
	if string(b) != "OLD" {
		t.Fatal("existing file modified")
	}
}

func TestUnpackDuplicateNamesAbortBeforeWriting(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.zip")
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	for _, n := range []string{"x/a.nsp", "y/A.nsp"} {
		w, _ := zw.Create(n)
		w.Write([]byte("1"))
	}
	zw.Close()
	f.Close()
	dest := t.TempDir()
	if _, err := Unpack(p, dest); err == nil {
		t.Fatal("expected duplicate error")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		t.Fatalf("files written before abort: %v", entries)
	}
}

func TestUnsupportedAndIsArchive(t *testing.T) {
	if _, err := Unpack("x.tar", t.TempDir()); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("got %v", err)
	}
	for _, n := range []string{"a.zip", "b.RAR", "c.7z"} {
		if !IsArchive(n) {
			t.Errorf("%s should be an archive", n)
		}
	}
	if IsArchive("a.nsp") {
		t.Error("nsp is not an archive")
	}
}

func TestUnpackZipEncryptedAndSymlink(t *testing.T) {
	p := filepath.Join(t.TempDir(), "e.zip")
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "a.nsp", Method: zip.Store, Flags: 0x1})
	w.Write([]byte("x"))
	zw.Close()
	f.Close()
	if _, err := Unpack(p, t.TempDir()); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("got %v", err)
	}

	p = filepath.Join(t.TempDir(), "l.zip")
	f, _ = os.Create(p)
	zw = zip.NewWriter(f)
	h := &zip.FileHeader{Name: "link.nsp", Method: zip.Store}
	h.SetMode(os.ModeSymlink | 0o777)
	w, _ = zw.CreateHeader(h)
	w.Write([]byte("/etc/passwd"))
	zw.Close()
	f.Close()
	res, err := Unpack(p, t.TempDir())
	if err != nil || len(res.Extracted) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestUnpackZipBadFile(t *testing.T) {
	if _, err := Unpack(filepath.Join(t.TempDir(), "none.zip"), t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}
