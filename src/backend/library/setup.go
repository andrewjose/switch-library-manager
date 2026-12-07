package library

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/trembon/switch-library-manager/backend/peanuts"
	"github.com/trembon/switch-library-manager/backend/xcibuild"
)

// This file holds the setup shared by the front ends (console and GUI): the
// scan folders, the XCI builder keys and the default collaborators.

// Folders lists the library folder first, then the scan folders. Blank
// entries are dropped.
func Folders(libraryFolder string, scan []string) []string {
	out := []string{}
	if strings.TrimSpace(libraryFolder) != "" {
		out = append(out, libraryFolder)
	}
	for _, f := range scan {
		if strings.TrimSpace(f) != "" {
			out = append(out, f)
		}
	}
	return out
}

// BuilderKeys returns the key source for the XCI builder: the explicit keys
// path when given (a file, or a folder holding prod.keys), otherwise the keys
// the application already loaded. It fails when no usable header_key is
// available, which blocks merges in the preflight.
func BuilderKeys(keysPath string, appKeys xcibuild.HexKeySource) (xcibuild.KeyProvider, error) {
	keysPath = strings.TrimSpace(keysPath)
	if keysPath != "" {
		if !strings.EqualFold(filepath.Ext(keysPath), ".keys") {
			keysPath = filepath.Join(keysPath, "prod.keys")
		}
		keys, err := xcibuild.LoadKeys(keysPath)
		if err != nil {
			return nil, err
		}
		return keys, nil
	}
	if appKeys == nil {
		return nil, errors.New("no keys loaded")
	}
	provider := xcibuild.HexKeys{Source: appKeys}
	if provider.Key("header_key") == nil {
		return nil, errors.New("keys file has no header_key")
	}
	return provider, nil
}

// NewDeps returns the default collaborators for Run: the real XCI inspector
// and archive unpacker, and an XCI builder when merges are on and keys are
// available. Without keys the builder stays nil (merges are then blocked) and
// the returned note says why; the note is "" otherwise. appKeys may be nil.
func NewDeps(scanner Scanner, merge bool, keysPath string, appKeys xcibuild.HexKeySource) (Deps, string) {
	deps := Deps{Scanner: scanner, Inspect: InspectXCI, Unpack: UnpackArchive, ListArchive: ListArchive}
	if !merge {
		return deps, ""
	}
	keys, err := BuilderKeys(keysPath, appKeys)
	if err != nil {
		return deps, "merges are blocked, the XCI builder has no keys: " + err.Error()
	}
	deps.Builder = &xcibuild.Builder{Keys: keys}
	return deps, ""
}

// PeanutsForScan cross-checks an existing scan with a Peanuts list without
// running the pipeline. Files inside the trash folder are ignored, as in
// Run. A nil list gives nil.
func PeanutsForScan(in ScanInput, folders []string, trashFolder string, list *peanuts.List, source, note string, includeMissing bool) *PeanutsReport {
	if list == nil {
		return nil
	}
	res := Adapt(in, AdaptOptions{Exclude: func(p string) bool { return InTrash(p, folders, trashFolder) }})
	r := CheckPeanuts(list, source, res.Games, includeMissing)
	r.Note = note
	return r
}
