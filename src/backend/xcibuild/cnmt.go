package xcibuild

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Content meta (CNMT) reading, used only to drop the NCAs of an update that a
// newer update of the same title replaces (typically: an existing XCI holds
// base + update v1 and an NSP brings update v2). Format from SwitchBrew
// ("NCA", "CNMT"); the section/counter/hash-info rules match the app's own
// reader in backend/switchfs (nca.go, fs.go, cnmt.go), which reads real files.

const (
	ncaSectionTableOff = 0x240
	ncaFsHeaderHashOff = 0x280
	ncaFsHeaderOff     = 0x400
	fsHeaderSize       = 0x200
	// maxCnmtSection caps how much of a .cnmt.nca is read (real ones are a
	// few KiB).
	maxCnmtSection = 4 << 20

	cnmtHeaderSize   = 0x20
	cnmtRecordSize   = 0x38
	cnmtTypePatch    = 0x81
	encryptionNone   = 1
	encryptionAesCtr = 3
)

// contentMeta is the part of a CNMT the builder needs.
type contentMeta struct {
	TitleID  uint64
	Version  uint32
	Type     byte
	Contents []string // lower-case hex NCA IDs (file name without ".nca")
}

var keyAreaNames = []string{"application", "ocean", "system"}

// readContentMeta decrypts section 0 of a standard-crypto .cnmt.nca (after
// any title-key conversion, h.plain already has the key in slot 2) and
// parses the CNMT inside its PFS0.
func readContentMeta(h *ncaHeader, r io.ReaderAt, ncaOffset int64, keys KeyProvider) (*contentMeta, error) {
	p := h.plain
	fs := p[ncaFsHeaderOff : ncaFsHeaderOff+fsHeaderSize]
	want := p[ncaFsHeaderHashOff : ncaFsHeaderHashOff+32]
	if got := sha256.Sum256(fs); !bytes.Equal(got[:], want) {
		return nil, errors.New("FS header hash mismatch")
	}
	start := uint64(binary.LittleEndian.Uint32(p[ncaSectionTableOff:])) * 0x200
	end := uint64(binary.LittleEndian.Uint32(p[ncaSectionTableOff+4:])) * 0x200
	if end <= start || end > h.contentSize() {
		return nil, errors.New("invalid section 0 range")
	}
	if end-start > maxCnmtSection {
		return nil, errors.New("content meta section is too large")
	}
	data := make([]byte, end-start)
	if err := readFull(r, data, ncaOffset+int64(start)); err != nil {
		return nil, err
	}
	switch fs[4] {
	case encryptionNone:
	case encryptionAesCtr:
		idx := int(p[ncaKeyAreaIndexOff])
		if idx >= len(keyAreaNames) {
			return nil, fmt.Errorf("unknown key area index %d", idx)
		}
		kaek, err := key(keys, fmt.Sprintf("key_area_key_%s_%02x", keyAreaNames[idx], h.masterKeyRevision()), 16)
		if err != nil {
			return nil, err
		}
		slot := ncaKeyAreaOff + ncaCtrKeySlot*ncaKeySlotSize
		ck, err := ecb(kaek, p[slot:slot+ncaKeySlotSize], false)
		if err != nil {
			return nil, err
		}
		blk, err := aes.NewCipher(ck)
		if err != nil {
			return nil, err
		}
		iv := make([]byte, 16)
		binary.BigEndian.PutUint64(iv, binary.LittleEndian.Uint64(fs[0x140:0x148]))
		binary.BigEndian.PutUint64(iv[8:], start/16)
		cipher.NewCTR(blk, iv).XORKeyStream(data, data)
	default:
		return nil, fmt.Errorf("unsupported section encryption type %d", fs[4])
	}
	var pfsOff uint64
	switch fs[3] {
	case 2: // HierarchicalSha256
		pfsOff = binary.LittleEndian.Uint64(fs[0x40:])
	case 3: // HierarchicalIntegrity
		pfsOff = binary.LittleEndian.Uint64(fs[0x90:])
	default:
		return nil, fmt.Errorf("unsupported hash type %d", fs[3])
	}
	if pfsOff >= uint64(len(data)) {
		return nil, errors.New("PFS0 offset lies outside the section")
	}
	pfs := data[pfsOff:]
	entries, err := readPfs0(bytes.NewReader(pfs), int64(len(pfs)))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if strings.HasSuffix(strings.ToLower(e.Name), ".cnmt") {
			return parseCnmt(pfs[e.Offset : e.Offset+e.Size])
		}
	}
	return nil, errors.New("no .cnmt file in the content meta NCA")
}

func parseCnmt(b []byte) (*contentMeta, error) {
	if len(b) < cnmtHeaderSize {
		return nil, errors.New("CNMT header is truncated")
	}
	m := &contentMeta{
		TitleID: binary.LittleEndian.Uint64(b[0:8]),
		Version: binary.LittleEndian.Uint32(b[8:12]),
		Type:    b[0xC],
	}
	ext := uint64(binary.LittleEndian.Uint16(b[0xE:0x10]))
	count := uint64(binary.LittleEndian.Uint16(b[0x10:0x12]))
	off := cnmtHeaderSize + ext
	if off > uint64(len(b)) || count*cnmtRecordSize > uint64(len(b))-off {
		return nil, errors.New("CNMT content table is truncated")
	}
	for i := uint64(0); i < count; i++ {
		rec := b[off+i*cnmtRecordSize:]
		m.Contents = append(m.Contents, hex.EncodeToString(rec[0x20:0x30]))
	}
	return m, nil
}

// metaFile is one .cnmt.nca of the image with its parsed content meta.
type metaFile struct {
	index int // into Image.Files
	meta  *contentMeta
}

// dropSuperseded removes, per title ID, the content meta NCAs with an older
// version than the newest one supplied, together with the NCAs only they
// reference. Base and DLC titles are normally single-version, so in practice
// this drops an older update. It returns the indexes to remove and their
// explanations. Nothing is dropped when any content meta is unreadable.
func dropSuperseded(files []SecureFile, metas []metaFile) (drop map[int]string) {
	newest := map[uint64]uint32{}
	for _, m := range metas {
		if v, ok := newest[m.meta.TitleID]; !ok || m.meta.Version > v {
			newest[m.meta.TitleID] = m.meta.Version
		}
	}
	kept := map[string]bool{}
	for _, m := range metas {
		if m.meta.Version == newest[m.meta.TitleID] {
			kept[strings.ToLower(files[m.index].Name)] = true
			for _, id := range m.meta.Contents {
				kept[id+".nca"] = true
			}
		}
	}
	byName := map[string]int{}
	for i, f := range files {
		byName[strings.ToLower(f.Name)] = i
	}
	drop = map[int]string{}
	for _, m := range metas {
		v := newest[m.meta.TitleID]
		if m.meta.Version == v {
			continue
		}
		why := fmt.Sprintf("superseded: title %016x v%d replaced by v%d", m.meta.TitleID, m.meta.Version, v)
		drop[m.index] = why
		for _, id := range m.meta.Contents {
			if i, ok := byName[id+".nca"]; ok && !kept[id+".nca"] {
				drop[i] = why
			}
		}
	}
	return drop
}
