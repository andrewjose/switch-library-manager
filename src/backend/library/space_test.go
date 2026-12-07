package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFreeSpaceAndSameVolume(t *testing.T) {
	dir := t.TempDir()
	if free, err := FreeSpace(dir); err != nil || free == 0 {
		t.Fatalf("FreeSpace = %d, %v", free, err)
	}
	if _, err := FreeSpace(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing folder accepted")
	}
	if !SameVolume(dir, filepath.Join(dir, ".")) {
		t.Error("same folder on different volumes")
	}
	if !SameVolume(filepath.Join(dir, "missing"), dir) {
		t.Error("uninspectable paths must not block")
	}
}

func TestInspectXCIErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := InspectXCI(filepath.Join(dir, "missing.xci")); err == nil {
		t.Error("missing file accepted")
	}
	junk := filepath.Join(dir, "junk.xci")
	if err := os.WriteFile(junk, make([]byte, 0x400), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectXCI(junk); err == nil {
		t.Error("non-XCI accepted")
	}
}

func TestProbeWritableAndRegularFile(t *testing.T) {
	dir := t.TempDir()
	if err := probeWritable(dir); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("probe left files: %v", entries)
	}
	if probeWritable(filepath.Join(dir, "missing")) == nil {
		t.Error("missing folder writable")
	}
	if err := regularFile(dir); err == nil {
		t.Error("folder accepted as file")
	}
}
