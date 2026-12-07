package xcibuild

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// NCA header offsets (SwitchBrew "NCA" page, offsets in the decrypted header).
const (
	ncaHeaderSize           = 0xC00 // 0x400 header + four 0x200 FS headers
	ncaSignedEnd            = 0x400 // sectors 0-1; the only bytes this package changes
	ncaMagicOff             = 0x200
	ncaDistributionOff      = 0x204
	ncaKeyGenOldOff         = 0x206
	ncaKeyAreaIndexOff      = 0x207
	ncaContentSizeOff       = 0x208
	ncaKeyGenOff            = 0x220
	ncaRightsIDOff          = 0x230
	ncaKeyAreaOff           = 0x300
	ncaKeySlotSize          = 0x10
	ncaCtrKeySlot           = 2 // key-area slot used for AES-CTR / AES-CTR-EX sections
	distributionGameCard    = 1
	keyAreaIndexApplication = 0
)

// ncaHeader is a decrypted NCA3 header.
type ncaHeader struct {
	plain []byte // ncaHeaderSize bytes
}

func decryptNcaHeader(headerKey, enc []byte) (*ncaHeader, error) {
	if len(enc) < ncaHeaderSize {
		return nil, errors.New("NCA header is truncated")
	}
	x, err := newXTS(headerKey)
	if err != nil {
		return nil, fmt.Errorf("header_key: %w", err)
	}
	plain := make([]byte, ncaHeaderSize)
	if err := x.crypt(plain, enc[:ncaHeaderSize], 0, false); err != nil {
		return nil, err
	}
	magic := string(plain[ncaMagicOff : ncaMagicOff+4])
	if magic != "NCA3" {
		if magic == "NCA2" || magic == "NCA1" || magic == "NCA0" {
			return nil, fmt.Errorf("unsupported pre-1.0 NCA format %s", magic)
		}
		return nil, errors.New("invalid NCA magic (wrong header_key or not an NCA)")
	}
	return &ncaHeader{plain: plain}, nil
}

func (h *ncaHeader) rightsID() [16]byte {
	var r [16]byte
	copy(r[:], h.plain[ncaRightsIDOff:ncaRightsIDOff+16])
	return r
}

func (h *ncaHeader) hasRightsID() bool {
	r := h.rightsID()
	return r != [16]byte{}
}

func (h *ncaHeader) contentSize() uint64 {
	return binary.LittleEndian.Uint64(h.plain[ncaContentSizeOff:])
}

// masterKeyRevision is max(KeyGenerationOld, KeyGeneration) - 1, where
// generations 0 and 1 both mean master key 0.
func (h *ncaHeader) masterKeyRevision() int {
	g := h.plain[ncaKeyGenOldOff]
	if h.plain[ncaKeyGenOff] > g {
		g = h.plain[ncaKeyGenOff]
	}
	if g == 0 {
		return 0
	}
	return int(g) - 1
}

// encryptFirstSectors returns the encrypted form of the changed header
// sectors (0x000-0x400). Bytes 0x400-0xC00 (the FS headers) are never changed,
// so their original ciphertext stays valid (XTS sectors are independent).
func (h *ncaHeader) encryptFirstSectors(headerKey []byte) ([]byte, error) {
	x, err := newXTS(headerKey)
	if err != nil {
		return nil, fmt.Errorf("header_key: %w", err)
	}
	out := make([]byte, ncaSignedEnd)
	if err := x.crypt(out, h.plain[:ncaSignedEnd], 0, true); err != nil {
		return nil, err
	}
	return out, nil
}

// ticket is the part of a common ticket the builder needs.
type ticket struct {
	RightsID          [16]byte
	TitleKey          [16]byte // still encrypted with titlekek
	MasterKeyRevision byte
}

// ticketSignatureSizes maps signature type to signature + padding size
// (SwitchBrew "Ticket" page).
var ticketSignatureSizes = map[uint32]int{
	0x010000: 0x200 + 0x3C,
	0x010001: 0x100 + 0x3C,
	0x010002: 0x3C + 0x40,
	0x010003: 0x200 + 0x3C,
	0x010004: 0x100 + 0x3C,
	0x010005: 0x3C + 0x40,
	0x010006: 0x14 + 0x28,
}

// ErrPersonalizedTicket is returned for tickets bound to one console.
var ErrPersonalizedTicket = errors.New("personalized ticket (title key is RSA-encrypted for one console) is not supported")

const ticketDataSize = 0x180 // up to and including the rights ID and account ID

func parseTicket(b []byte) (ticket, error) {
	if len(b) < 4 {
		return ticket{}, errors.New("ticket is truncated")
	}
	sigType := binary.LittleEndian.Uint32(b[0:4])
	sigLen, ok := ticketSignatureSizes[sigType]
	if !ok {
		return ticket{}, fmt.Errorf("unknown ticket signature type 0x%X", sigType)
	}
	start := 4 + sigLen
	if len(b) < start+ticketDataSize {
		return ticket{}, errors.New("ticket is truncated")
	}
	d := b[start:]
	if d[0x141] != 0 {
		return ticket{}, ErrPersonalizedTicket
	}
	var t ticket
	copy(t.TitleKey[:], d[0x40:0x50])
	copy(t.RightsID[:], d[0x160:0x170])
	t.MasterKeyRevision = d[0x145]
	if t.RightsID == [16]byte{} {
		return ticket{}, errors.New("ticket has an empty rights ID")
	}
	return t, nil
}

// ConvertOptions controls NCA header changes.
type ConvertOptions struct {
	// GameCardDistribution sets DistributionType to GameCard (1) in every NCA
	// header, as cartridge NCAs have. Off by default so NCAs without a rights
	// ID stay byte-identical to the NSP.
	GameCardDistribution bool
}

// convertNcaHeader returns the replacement for the first 0x400 bytes of an
// NCA, or nil when the NCA is copied unchanged.
//
// Rights-ID (title-key) NCAs are converted to standard crypto: the title key
// is decrypted with titlekek_<rev>, re-encrypted with
// key_area_key_application_<rev> into key-area slot 2 (the AES-CTR key), the
// key-area index is set to application and the rights ID is cleared. The
// content key is unchanged (it is the title key in both schemes), so section
// data is copied as is.
func convertNcaHeader(h *ncaHeader, tickets map[[16]byte]ticket, keys KeyProvider, headerKey []byte, opts ConvertOptions) ([]byte, error) {
	changed := false
	if h.hasRightsID() {
		rid := h.rightsID()
		t, ok := tickets[rid]
		if !ok {
			return nil, fmt.Errorf("no ticket for rights ID %x", rid[:])
		}
		rev := h.masterKeyRevision()
		kek, err := key(keys, fmt.Sprintf("titlekek_%02x", rev), 16)
		if err != nil {
			return nil, err
		}
		kaek, err := key(keys, fmt.Sprintf("key_area_key_application_%02x", rev), 16)
		if err != nil {
			return nil, err
		}
		titleKey, err := ecb(kek, t.TitleKey[:], false)
		if err != nil {
			return nil, err
		}
		slot, err := ecb(kaek, titleKey, true)
		if err != nil {
			return nil, err
		}
		off := ncaKeyAreaOff + ncaCtrKeySlot*ncaKeySlotSize
		copy(h.plain[off:off+ncaKeySlotSize], slot)
		h.plain[ncaKeyAreaIndexOff] = keyAreaIndexApplication
		copy(h.plain[ncaRightsIDOff:ncaRightsIDOff+16], make([]byte, 16))
		changed = true
	}
	if opts.GameCardDistribution && h.plain[ncaDistributionOff] != distributionGameCard {
		h.plain[ncaDistributionOff] = distributionGameCard
		changed = true
	}
	if !changed {
		return nil, nil
	}
	return h.encryptFirstSectors(headerKey)
}
