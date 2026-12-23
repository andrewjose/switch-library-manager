package xcibuild

import (
	"fmt"
	"os"
	"strings"
)

// maxKeyRevision is the highest key generation byte an NCA header can name.
const maxKeyRevision = 0xFF

// KeyShortfall describes a source that needs a key generation the loaded
// keys do not cover. Generations are the hex XX of the key names
// (titlekek_XX), shown in decimal: 0x16 is 22.
type KeyShortfall struct {
	Source string // the source file that needs it
	Need   int    // highest generation its title-key NCAs need
	Have   int    // highest generation the keys cover, -1 when none
}

// RequiredKeyGeneration returns the highest key generation (the hex XX of
// titlekek_XX / key_area_key_application_XX) that the title-key NCAs of one
// source need, or -1 when it needs none (standard-crypto NCAs only). It is
// read-only: it reads the PFS0/XCI directory and the first 0xC00 bytes of each
// NCA and writes nothing. It needs header_key; a source it cannot parse
// returns an error (the build would fail on it too).
func RequiredKeyGeneration(source string, keys KeyProvider) (int, error) {
	headerKey, err := key(keys, "header_key", 32)
	if err != nil {
		return -1, err
	}
	kind, err := kindOf(source)
	if err != nil {
		return -1, err
	}
	f, err := os.Open(source)
	if err != nil {
		return -1, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return -1, err
	}
	var entries []pfsEntry
	if kind == sourceXCI {
		entries, err = readXciSecure(f, st.Size())
	} else {
		entries, err = readPfs0(f, st.Size())
	}
	if err != nil {
		return -1, fmt.Errorf("%s: %w", source, err)
	}
	need := -1
	for _, e := range entries {
		if !strings.HasSuffix(strings.ToLower(e.Name), ".nca") || e.Size < ncaHeaderSize {
			continue
		}
		enc := make([]byte, ncaHeaderSize)
		if err := readFull(f, enc, e.Offset); err != nil {
			return -1, fmt.Errorf("%s: %s: %w", source, e.Name, err)
		}
		h, err := decryptNcaHeader(headerKey, enc)
		if err != nil {
			return -1, fmt.Errorf("%s: %s: %w", source, e.Name, err)
		}
		if h.hasRightsID() && h.masterKeyRevision() > need {
			need = h.masterKeyRevision()
		}
	}
	return need, nil
}

// highestKeyGeneration is the highest generation for which both titlekek_XX
// and key_area_key_application_XX are present (-1 when none).
func highestKeyGeneration(keys KeyProvider) int {
	best := -1
	for rev := 0; rev <= maxKeyRevision; rev++ {
		if keys.Key(fmt.Sprintf("titlekek_%02x", rev)) != nil && keys.Key(fmt.Sprintf("key_area_key_application_%02x", rev)) != nil {
			best = rev
		}
	}
	return best
}

// CheckKeys reports, without writing anything, whether the builder's keys
// cover the key generations the title-key NCAs of the sources need. It
// returns the first source that needs more than the keys cover, or nil.
// Sources that cannot be read are not reported here: Build reports them.
func (b *Builder) CheckKeys(sources []string) *KeyShortfall {
	if b == nil || b.Keys == nil {
		return nil
	}
	have := highestKeyGeneration(b.Keys)
	for _, s := range sources {
		need, err := RequiredKeyGeneration(s, b.Keys)
		if err != nil || need < 0 {
			continue
		}
		if b.Keys.Key(fmt.Sprintf("titlekek_%02x", need)) == nil || b.Keys.Key(fmt.Sprintf("key_area_key_application_%02x", need)) == nil {
			return &KeyShortfall{Source: s, Need: need, Have: have}
		}
	}
	return nil
}
