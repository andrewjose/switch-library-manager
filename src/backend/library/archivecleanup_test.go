package library

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoveredArchiveCleanupIsPlannedThenDone(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "dup.zip"), 5)
	write(t, filepath.Join(root, "XCI", "Game.xci"), 40)
	list := func(archive string) ([]ArchiveEntry, error) {
		return []ArchiveEntry{{Name: "Game.xci", Size: 40}}, nil
	}
	unpackCalls := 0
	unpack := func(archive, dest string) ([]string, error) { unpackCalls++; return nil, nil }
	deps := Deps{Scanner: &fakeScanner{}, Unpack: unpack, ListArchive: list}

	r, err := Run(context.Background(), Options{Folders: []string{root}, Recursive: true, Unpack: true, Cleanup: true}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Archives[0].Reason, "will be moved to the trash folder") {
		t.Errorf("plan should announce the move: %q", r.Archives[0].Reason)
	}
	if _, err := os.Stat(filepath.Join(root, "dup.zip")); err != nil {
		t.Error("a plan must not move anything")
	}

	// Cleanup off: the archive stays and nothing is announced.
	r, err = Run(context.Background(), Options{Folders: []string{root}, Recursive: true, Apply: true, Unpack: true}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.Archives[0].Reason, "trash") {
		t.Errorf("no cleanup, no trash: %q", r.Archives[0].Reason)
	}
	if _, err := os.Stat(filepath.Join(root, "dup.zip")); err != nil {
		t.Error("without cleanup the archive stays")
	}

	r, err = Run(context.Background(), Options{Folders: []string{root}, Recursive: true, Apply: true, Unpack: true, Cleanup: true}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if r.Archives[0].TrashedTo == "" {
		t.Errorf("apply should move the archive: %+v", r.Archives[0])
	}
	if _, err := os.Stat(filepath.Join(root, "dup.zip")); err == nil {
		t.Error("the archive should be gone from its folder")
	}
	if unpackCalls != 0 {
		t.Errorf("a covered archive is never unpacked, got %d calls", unpackCalls)
	}

	// Nothing is remembered: the same archive back, with its XCI gone, unpacks.
	write(t, filepath.Join(root, "dup.zip"), 5)
	if err := os.Remove(filepath.Join(root, "XCI", "Game.xci")); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), Options{Folders: []string{root}, Recursive: true, Apply: true, Unpack: true, Cleanup: true}, deps); err != nil {
		t.Fatal(err)
	}
	if unpackCalls != 1 {
		t.Errorf("an archive whose files are gone must unpack again, got %d calls", unpackCalls)
	}
}
