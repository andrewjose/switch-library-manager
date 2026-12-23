package library

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/trembon/switch-library-manager/backend/pipeline"
	"github.com/trembon/switch-library-manager/backend/xcibuild"
)

// keyChecker is implemented by builders that can tell, without writing
// anything, whether their keys cover the games they are asked to merge
// (xcibuild.Builder does).
type keyChecker interface {
	CheckKeys(sources []string) *xcibuild.KeyShortfall
}

// nspTruncation reads the PFS0 header of an NSP and reports where its data
// should end. truncated is true when that is past the end of the file (an
// incomplete download). A file that is not a readable PFS0 is not reported
// (ok is false): the builder rejects it with its own error. Read-only; it
// reads at most the header.
func nspTruncation(path string) (declaredEnd, actual int64, truncated, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 0x10 {
		return 0, 0, false, false
	}
	head := make([]byte, 0x10)
	if _, err := f.ReadAt(head, 0); err != nil || string(head[:4]) != "PFS0" {
		return 0, 0, false, false
	}
	count := int64(binary.LittleEndian.Uint32(head[4:8]))
	strLen := int64(binary.LittleEndian.Uint32(head[8:12]))
	if count > 1<<16 || strLen > 1<<20 {
		return 0, 0, false, false
	}
	dataStart := 0x10 + count*0x18 + strLen
	table := make([]byte, count*0x18)
	if st.Size() < 0x10+int64(len(table)) {
		// the header itself is cut off: it ends before its own entry table
		return dataStart, st.Size(), true, true
	}
	if _, err := f.ReadAt(table, 0x10); len(table) > 0 && err != nil {
		return 0, 0, false, false
	}
	end := dataStart
	for i := int64(0); i < count; i++ {
		off := binary.LittleEndian.Uint64(table[i*0x18:])
		sz := binary.LittleEndian.Uint64(table[i*0x18+8:])
		if off > 1<<62 || sz > 1<<62 {
			return 0, 0, false, false
		}
		if e := dataStart + int64(off) + int64(sz); e > end {
			end = e
		}
	}
	return end, st.Size(), end > st.Size(), true
}

// truncatedNSPReason returns the plain-English reason when source is a
// truncated NSP, otherwise "".
func truncatedNSPReason(source string) string {
	if strings.ToLower(filepath.Ext(source)) != ".nsp" {
		return ""
	}
	end, size, truncated, ok := nspTruncation(source)
	if !ok || !truncated {
		return ""
	}
	return fmt.Sprintf("%s is truncated: it ends at %s but should be %s (incomplete download)",
		filepath.Base(source), humanDecimal(size), humanDecimal(end))
}

// nspGames returns the base title IDs an NSP belongs to, as far as that can be
// told without reading its NCAs: from the ticket and certificate names in the
// PFS0 string table (a rights ID starts with the title ID) and from a
// [titleid] tag in the file name. It may return nothing.
func nspGames(path string) []string {
	var ids []string
	if m := fileNameTitleID.FindStringSubmatch(filepath.Base(path)); m != nil {
		ids = append(ids, m[1])
	}
	ids = append(ids, rightsTitleIDs(path)...)
	var games []string
	seen := map[string]bool{}
	for _, id := range ids {
		base, err := pipeline.BaseID(pipeline.Content{TitleID: strings.ToLower(id), Type: ContentType(id)})
		if err == nil && !seen[base] {
			seen[base] = true
			games = append(games, base)
		}
	}
	return games
}

var rightsName = regexp.MustCompile(`^([0-9A-Fa-f]{16})[0-9A-Fa-f]{16}\.(tik|cert)$`)

func rightsTitleIDs(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	head := make([]byte, 0x10)
	if _, err := f.ReadAt(head, 0); err != nil || string(head[:4]) != "PFS0" {
		return nil
	}
	count := int64(binary.LittleEndian.Uint32(head[4:8]))
	strLen := int64(binary.LittleEndian.Uint32(head[8:12]))
	if count > 1<<16 || strLen > 1<<20 {
		return nil
	}
	table := make([]byte, strLen)
	if _, err := f.ReadAt(table, 0x10+count*0x18); err != nil {
		return nil
	}
	var ids []string
	for _, name := range strings.Split(string(table), "\x00") {
		if m := rightsName.FindStringSubmatch(name); m != nil {
			ids = append(ids, m[1])
		}
	}
	return ids
}

// markTruncated names the truncated NSPs among the files the scan could not
// place: their reason is replaced by the plain one. It returns, per base title
// ID, why that game must be left alone, and a warning for each truncated file
// whose game cannot be told.
func markTruncated(skipped []SkippedFile) (map[string]string, []string) {
	games := map[string]string{}
	var warnings []string
	for i := range skipped {
		why := truncatedNSPReason(skipped[i].Path)
		if why == "" {
			continue
		}
		skipped[i].Reason = why
		ids := nspGames(skipped[i].Path)
		if len(ids) == 0 {
			warnings = append(warnings, why+"; its game cannot be told, so check the plan for that game before applying")
		}
		for _, id := range ids {
			games[id] = why
		}
	}
	return games, warnings
}

// blockTruncatedGames blocks every merge and move that involves a game with a
// truncated file, so the rest of that game stays where it is.
func blockTruncatedGames(actions []ActionReport, files []pipeline.File, games map[string]string) {
	if len(games) == 0 {
		return
	}
	bySource := map[string]string{}
	for _, f := range files {
		for _, c := range f.Contents {
			if base, err := pipeline.BaseID(c); err == nil && games[base] != "" {
				bySource[pathKey(f.Path)] = games[base]
			}
		}
	}
	for i := range actions {
		a := &actions[i]
		if a.Status == StatusSkipped || a.Kind == string(pipeline.ActionTrim) {
			continue
		}
		for _, s := range a.Sources {
			if why := bySource[pathKey(s)]; why != "" {
				a.Status, a.BlockedReason = StatusBlocked, why+"; nothing for this game is merged or moved until that file is replaced or removed"
				break
			}
		}
	}
}

// keyShortfallReason explains a key shortfall in plain English.
func keyShortfallReason(s *xcibuild.KeyShortfall) string {
	have := "none"
	if s.Have >= 0 {
		have = fmt.Sprintf("up to %d", s.Have)
	}
	return fmt.Sprintf("prod.keys is too old for this game: it needs key generation %d, yours covers %s (%s)",
		s.Need, have, filepath.Base(s.Source))
}

// humanDecimal formats a size with decimal units: "956 MB", "10.99 GB".
func humanDecimal(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.2f GB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.0f MB", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.0f KB", float64(n)/1e3)
	}
	return fmt.Sprintf("%d bytes", n)
}
