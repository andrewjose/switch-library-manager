package library

import (
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
)

// ArchiveEntry is one Switch file stored in an archive (name and size only).
type ArchiveEntry struct {
	Name string
	Size int64 // -1 when the archive does not say
}

var switchFileExt = map[string]bool{".nsp": true, ".nsz": true, ".xci": true, ".xcz": true}

func sizeKey(name string, size int64) string {
	return strings.ToLower(name) + "|" + strconv.FormatInt(size, 10)
}

// indexSwitchFiles lists the Switch files under folders by lower-case base
// name and size. It reads directory entries only, never file contents.
// Unreadable directories are skipped: a missing entry only means an archive
// is not recognised as already present, so it is unpacked as before.
func indexSwitchFiles(folders []string, recursive bool, exclude func(string) bool) map[string]bool {
	idx := map[string]bool{}
	for _, root := range folders {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() && p != root {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if p != root && (!recursive || (exclude != nil && exclude(p))) {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || !switchFileExt[strings.ToLower(filepath.Ext(p))] {
				return nil
			}
			if info, err := d.Info(); err == nil {
				idx[sizeKey(d.Name(), info.Size())] = true
			}
			return nil
		})
	}
	return idx
}

// archiveCovered reports whether every Switch file in the archive already
// exists in the index with the same name and size. An archive with no Switch
// files, or an entry of unknown size, is never covered.
func archiveCovered(entries []ArchiveEntry, idx map[string]bool) bool {
	if len(entries) == 0 {
		return false
	}
	for _, e := range entries {
		if e.Size < 0 || !idx[sizeKey(e.Name, e.Size)] {
			return false
		}
	}
	return true
}
