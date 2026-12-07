// Package xcibuild builds a Nintendo Switch XCI game-card image from one
// game's NSP files (base game, update, DLC).
//
// The package depends only on the Go standard library. It is implemented from
// the SwitchBrew format documentation (XCI, NCA, Ticket pages); layout choices
// where the documentation is silent follow hacbuild (MIT, used as a reference
// only; no code copied). See docs/xci-builder-research.md.
package xcibuild

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
)

// KeyProvider supplies console keys by their prod.keys name (for example
// "header_key", "titlekek_0a", "key_area_key_application_0a"). It returns nil
// when the key is unknown.
type KeyProvider interface {
	Key(name string) []byte
}

// Keys is an in-memory KeyProvider. Names are lowercase.
type Keys map[string][]byte

// Key implements KeyProvider.
func (k Keys) Key(name string) []byte { return k[strings.ToLower(name)] }

// HexKeySource matches the application's existing key store
// (settings.SwitchKeys), which returns hex strings and "" when missing.
type HexKeySource interface {
	GetKey(name string) string
}

// HexKeys adapts a HexKeySource to KeyProvider.
type HexKeys struct{ Source HexKeySource }

// Key implements KeyProvider. Missing or malformed keys return nil.
func (h HexKeys) Key(name string) []byte {
	if h.Source == nil {
		return nil
	}
	v := strings.TrimSpace(h.Source.GetKey(strings.ToLower(name)))
	if v == "" {
		return nil
	}
	b, err := hex.DecodeString(v)
	if err != nil {
		return nil
	}
	return b
}

// ParseKeys reads prod.keys style text: one `name = hexvalue` per line.
// Blank lines and lines starting with '#' or ';' are ignored. Error messages
// never include key material.
func ParseKeys(r io.Reader) (Keys, error) {
	keys := Keys{}
	sc := bufio.NewScanner(r)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") || strings.HasPrefix(text, ";") {
			continue
		}
		name, value, ok := strings.Cut(text, "=")
		if !ok {
			return nil, fmt.Errorf("keys line %d: expected 'name = value'", line)
		}
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.TrimSpace(value)
		if name == "" {
			return nil, fmt.Errorf("keys line %d: empty key name", line)
		}
		b, err := hex.DecodeString(value)
		if err != nil || len(b) == 0 {
			return nil, fmt.Errorf("keys line %d (%s): value is not hex", line, name)
		}
		keys[name] = b
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read keys: %w", err)
	}
	return keys, nil
}

// LoadKeys parses a prod.keys file.
func LoadKeys(path string) (Keys, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	k, err := ParseKeys(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return k, nil
}

// key fetches a key of the given length or returns a descriptive error.
func key(p KeyProvider, name string, size int) ([]byte, error) {
	if p == nil {
		return nil, fmt.Errorf("missing key %s: no key provider", name)
	}
	k := p.Key(name)
	if k == nil {
		return nil, fmt.Errorf("missing key %s%s", name, generationHint(name))
	}
	if len(k) != size {
		return nil, fmt.Errorf("key %s has %d bytes, want %d", name, len(k), size)
	}
	return k, nil
}

// generationHint explains a missing per-generation key (for example
// key_area_key_application_0c): the game was built for a newer firmware
// generation than the prod.keys file covers.
func generationHint(name string) string {
	i := strings.LastIndex(name, "_")
	if i < 0 || len(name)-i-1 != 2 {
		return ""
	}
	if _, err := hex.DecodeString(name[i+1:]); err != nil {
		return ""
	}
	return " (prod.keys is too old for this game: it has no keys for key generation " + name[i+1:] + "; dump fresh keys from your own console on newer firmware)"
}
