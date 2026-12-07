package library

import (
	"errors"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/trembon/switch-library-manager/backend/db"
)

// DBScanner scans with the application's own local database scan
// (db.LocalSwitchDBManager), ignoring the cached snapshot so the result
// always reflects the disk. Like the console and GUI scans it replaces the
// stored library snapshot, and it needs the settings singleton to be
// initialised (settings.ReadSettings) before use.
type DBScanner struct {
	Manager   *db.LocalSwitchDBManager
	Recursive bool
	Progress  db.ProgressUpdater
	// Titles and NameOverrides are optional and only improve game names.
	Titles        *db.SwitchTitlesDB
	NameOverrides map[string]string
	// Last holds the most recent scan so callers (the console's issue table,
	// the GUI's library view) can reuse it instead of scanning again.
	Last *db.LocalSwitchFilesDB
}

// Scan implements Scanner.
func (s *DBScanner) Scan(folders []string) (ScanInput, error) {
	if s == nil || s.Manager == nil {
		return ScanInput{}, errors.New("library database is not available")
	}
	local, err := s.Manager.CreateLocalSwitchFilesDB(folders, s.Progress, s.Recursive, true)
	if err != nil {
		return ScanInput{}, err
	}
	s.Last = local
	return FromLocalDB(local, s.Titles, s.NameOverrides), nil
}

// ReasonCode names a db.SkippedFile reason code for reports.
func ReasonCode(code int) string {
	switch code {
	case db.REASON_UNSUPPORTED_TYPE:
		return "unsupported"
	case db.REASON_DUPLICATE:
		return "duplicate"
	case db.REASON_OLD_UPDATE:
		return "old-update"
	case db.REASON_UNRECOGNISED:
		return "unrecognised"
	case db.REASON_MALFORMED_FILE:
		return "malformed"
	}
	return "code-" + strconv.Itoa(code)
}

// FromLocalDB converts the application's scan into a ScanInput. Every base,
// update and DLC record becomes an entry (multi-content files therefore give
// several entries with one path). When the scan recorded per-file contents
// (local.FileContents, set by every fresh scan), every record of every
// recognised file becomes an entry too, so files the scan only listed in
// Skipped as duplicates or older copies keep their real contents even
// without [titleid][vNNN] tags in the name. Every Skipped diagnostic is kept,
// and duplicates/older copies are marked Redundant; the file-name fallback in
// Adapt only matters for files without recorded contents (a cached snapshot).
// titles and overrides may be nil.
func FromLocalDB(local *db.LocalSwitchFilesDB, titles *db.SwitchTitlesDB, overrides map[string]string) ScanInput {
	in := ScanInput{TitleNames: map[string]string{}}
	if local == nil {
		return in
	}
	add := func(f db.SwitchFileInfo) {
		if f.Metadata == nil || f.ExtendedInfo.IsDir {
			return
		}
		in.Entries = append(in.Entries, ScanEntry{
			Path:    filepath.Join(f.ExtendedInfo.BaseFolder, f.ExtendedInfo.FileName),
			Size:    f.ExtendedInfo.Size,
			TitleID: f.Metadata.TitleId,
			Version: f.Metadata.Version,
		})
	}
	files := make([]db.ExtendedFileInfo, 0, len(local.FileContents))
	for file := range local.FileContents {
		files = append(files, file)
	}
	sort.Slice(files, func(i, j int) bool {
		return filepath.Join(files[i].BaseFolder, files[i].FileName) < filepath.Join(files[j].BaseFolder, files[j].FileName)
	})
	for _, file := range files {
		contents := local.FileContents[file]
		ids := make([]string, 0, len(contents))
		for id := range contents {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			add(db.SwitchFileInfo{ExtendedInfo: file, Metadata: contents[id]})
		}
	}
	for prefix, game := range local.TitlesMap {
		if game == nil {
			continue
		}
		if game.BaseExist {
			add(game.File)
		}
		for _, u := range game.Updates {
			add(u)
		}
		for _, d := range game.Dlc {
			add(d)
		}
		var remote *db.SwitchTitle
		if titles != nil {
			remote = titles.TitlesMap[prefix]
		}
		name := db.ResolveGameTitleName(remote, game, false)
		if name == "Unknown Title" {
			name = ""
		}
		baseID := strings.ToLower(prefix + "000")
		name = db.GameName(baseID, name, overrides)
		if name != "" {
			in.TitleNames[baseID] = name
		}
	}
	for file, skip := range local.Skipped {
		if file.IsDir {
			continue
		}
		in.Skipped = append(in.Skipped, ScanSkip{
			Path:      filepath.Join(file.BaseFolder, file.FileName),
			Size:      file.Size,
			Reason:    skip.ReasonText,
			Code:      ReasonCode(skip.ReasonCode),
			Redundant: skip.ReasonCode == db.REASON_DUPLICATE || skip.ReasonCode == db.REASON_OLD_UPDATE,
		})
	}
	return in
}
