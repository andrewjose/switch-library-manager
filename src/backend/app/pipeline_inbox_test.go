package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/trembon/switch-library-manager/backend/library"
	"github.com/trembon/switch-library-manager/backend/settings"
)

func TestApplyInboxOptions(t *testing.T) {
	base := t.TempDir()
	inbox, lib, paths := filepath.Join(base, "Inbox"), filepath.Join(base, "XCI"), filepath.Join(base, "Paths")
	p := settings.DefaultLibraryPipelineSettings()

	// Not an inbox run: unchanged; extract alone is refused.
	opts := library.Options{Folders: []string{paths}}
	if err := applyInboxOptions(&opts, p, LibraryPipelineRunOptions{}, paths); err != nil || opts.Inbox != "" || len(opts.Folders) != 1 {
		t.Fatalf("%v %+v", err, opts)
	}
	if err := applyInboxOptions(&opts, p, LibraryPipelineRunOptions{Extract: true}, paths); err == nil {
		t.Fatal("extract without inbox accepted")
	}

	// Tab values win; the library falls back to paths.library_folder.
	opts = library.Options{Folders: []string{paths}}
	err := applyInboxOptions(&opts, p, LibraryPipelineRunOptions{InboxRun: true, InboxFolder: inbox, Extract: true}, paths)
	if err != nil || opts.Inbox != inbox || opts.LibraryFolder != paths || opts.Folders != nil || !opts.Extract {
		t.Fatalf("%v %+v", err, opts)
	}
	// Settings are used when the tab leaves the folders empty.
	saved := p
	saved.InboxFolder, saved.LibraryFolder = inbox, lib
	opts = library.Options{}
	if err := applyInboxOptions(&opts, saved, LibraryPipelineRunOptions{InboxRun: true}, paths); err != nil || opts.LibraryFolder != lib || opts.Inbox != inbox {
		t.Fatalf("%v %+v", err, opts)
	}

	for _, test := range []struct {
		p                 settings.LibraryPipelineSettings
		inbox, lib, paths string
		want              string
	}{
		{p, "", lib, "", "inbox folder first"},
		{p, inbox, "", "", "library folder"},
		{p, inbox, filepath.Join(inbox, "x"), "", "separate"},
	} {
		if _, _, err := resolveInboxFolders(test.p, test.inbox, test.lib, test.paths); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q %q: %v", test.inbox, test.lib, err)
		}
	}
	if pipelineStageLabel("extract") != "Extracting archives" {
		t.Error("stage label")
	}
}
