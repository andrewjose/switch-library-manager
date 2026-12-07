// Package peanuts cross-checks a Switch library against the Peanuts Native
// supported-games list (the project's peanuts/games.json). It only uses facts
// from the list (title ID, name, supported update versions); no prose is copied.
// The list is embedded as a snapshot so the check works offline; Parse accepts a
// fresher copy fetched by the caller.
package peanuts

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// SourceURL is where a fresh copy of the list can be fetched.
const SourceURL = "https://raw.githubusercontent.com/igawa6/peanuts-native/main/peanuts/games.json"

//go:embed games_snapshot.json
var snapshot []byte

// Build is one supported update version of a game.
type Build struct {
	Number  uint32 `json:"number"`  // numeric version, the same number as [v65536] in file names
	Display string `json:"display"` // human version, may be empty
}

// Entry is one game on the Peanuts Native list.
type Entry struct {
	TitleID   string  `json:"title_id"` // upper-case 16 hex digits, base title ID
	Name      string  `json:"name"`
	Companion bool    `json:"companion"`
	Builds    []Build `json:"builds"`
}

// List is a parsed support list.
type List struct {
	AppVersion string
	Entries    []Entry
	byID       map[string]*Entry
}

type listFile struct {
	AppVersion string  `json:"app_version"`
	Games      []Entry `json:"games"`
}

// Parse reads games.json (the project's full file or the embedded slim snapshot).
func Parse(data []byte) (*List, error) {
	var f listFile
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&f); err != nil {
		return nil, fmt.Errorf("peanuts list: %w", err)
	}
	if len(f.Games) == 0 {
		return nil, fmt.Errorf("peanuts list: no games found")
	}
	l := &List{AppVersion: f.AppVersion, Entries: f.Games, byID: map[string]*Entry{}}
	for i := range l.Entries {
		e := &l.Entries[i]
		e.TitleID = strings.ToUpper(e.TitleID)
		l.byID[e.TitleID] = e
	}
	return l, nil
}

// Snapshot returns the list embedded in the binary.
func Snapshot() (*List, error) { return Parse(snapshot) }

// Lookup finds a game by base title ID (any case).
func (l *List) Lookup(titleID string) (*Entry, bool) {
	e, ok := l.byID[strings.ToUpper(titleID)]
	return e, ok
}

// Kind says what a flag is about.
type Kind string

const (
	// VersionMismatch: the game is on the list but the library's version is not a supported one.
	VersionMismatch Kind = "version-mismatch"
	// NotInLibrary: the game is on the list but the library has no copy.
	NotInLibrary Kind = "not-in-library"
)

// Direction tells how a mismatching library version relates to the supported ones.
type Direction string

const (
	Older     Direction = "older"     // library is below every supported version: update it
	Newer     Direction = "newer"     // library is above every supported version
	Different Direction = "different" // between supported versions, matching none
)

// Game is what the scanner knows about one library game.
type Game struct {
	TitleID string // base title ID
	Name    string
	// Version is the highest version present across base, updates and merged
	// XCIs (numeric, like [v65536]). Base only is 0.
	Version uint32
	HasBase bool
}

// Flag is one finding to show in the UI.
type Flag struct {
	Kind      Kind
	TitleID   string
	Name      string
	Have      uint32    // library version (VersionMismatch)
	Supported []Build   // versions Peanuts Native supports
	Direction Direction // VersionMismatch only
	Companion bool
	Message   string
}

// Compare returns the flags for a library. Games not on the list get no
// VersionMismatch flag. Flags are sorted by name.
func (l *List) Compare(library []Game, includeMissing bool) []Flag {
	var flags []Flag
	seen := map[string]bool{}
	for _, g := range library {
		id := strings.ToUpper(g.TitleID)
		e, ok := l.byID[id]
		if !ok {
			continue
		}
		seen[id] = true
		if matches(e, g.Version) {
			continue
		}
		dir := direction(e, g.Version)
		name := g.Name
		if name == "" {
			name = e.Name
		}
		flags = append(flags, Flag{
			Kind: VersionMismatch, TitleID: id, Name: name, Have: g.Version,
			Supported: e.Builds, Direction: dir, Companion: e.Companion,
			Message: fmt.Sprintf("%s: library has %s, Peanuts Native supports %s (%s)",
				name, versionText(g.Version), buildsText(e.Builds), dir),
		})
	}
	if includeMissing {
		for i := range l.Entries {
			e := &l.Entries[i]
			if seen[e.TitleID] {
				continue
			}
			flags = append(flags, Flag{
				Kind: NotInLibrary, TitleID: e.TitleID, Name: e.Name,
				Supported: e.Builds, Companion: e.Companion,
				Message: fmt.Sprintf("%s: supported by Peanuts Native (%s), not in your library", e.Name, buildsText(e.Builds)),
			})
		}
	}
	sort.SliceStable(flags, func(i, j int) bool {
		if flags[i].Kind != flags[j].Kind {
			return flags[i].Kind == VersionMismatch
		}
		return strings.ToLower(flags[i].Name) < strings.ToLower(flags[j].Name)
	})
	return flags
}

func matches(e *Entry, v uint32) bool {
	for _, b := range e.Builds {
		if b.Number == v {
			return true
		}
	}
	return false
}

func direction(e *Entry, v uint32) Direction {
	if len(e.Builds) == 0 {
		return Different
	}
	lo, hi := e.Builds[0].Number, e.Builds[0].Number
	for _, b := range e.Builds {
		if b.Number < lo {
			lo = b.Number
		}
		if b.Number > hi {
			hi = b.Number
		}
	}
	switch {
	case v < lo:
		return Older
	case v > hi:
		return Newer
	}
	return Different
}

func versionText(v uint32) string { return fmt.Sprintf("v%d", v) }

func buildsText(bs []Build) string {
	parts := make([]string, 0, len(bs))
	for _, b := range bs {
		s := versionText(b.Number)
		if b.Display != "" && b.Display != s {
			s += " (" + b.Display + ")"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}
