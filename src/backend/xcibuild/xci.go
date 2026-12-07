package xcibuild

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// XCI file layout. A dump has no 0x1000-byte card key area, so file offsets
// are SwitchBrew card offsets minus 0x1000 (same layout as hacbuild).
const (
	cardHeaderSize = 0x200
	certAreaOffset = 0x7000
	certAreaSize   = 0x8000
	// RootOffset is where the root HFS0 starts in the file.
	RootOffset = certAreaOffset + certAreaSize // 0xF000
)

// romSizes maps the card-size code to its nominal capacity.
var romSizes = []struct {
	code byte
	size uint64
}{
	{0xFA, 1 << 30},
	{0xF8, 2 << 30},
	{0xF0, 4 << 30},
	{0xE0, 8 << 30},
	{0xE1, 16 << 30},
	{0xE2, 32 << 30},
}

// romSizeCode picks the smallest card whose nominal capacity holds total.
func romSizeCode(total uint64) (byte, error) {
	for _, r := range romSizes {
		if total <= r.size {
			return r.code, nil
		}
	}
	return 0, fmt.Errorf("image of %d bytes is larger than the biggest (32 GB) game card", total)
}

// cardHeader builds the 0x200-byte card header (SwitchBrew "XCI" CardHeader).
//
//	0x000 RSA-2048 signature: cannot be produced; left as zeros.
//	0x100 "HEAD"
//	0x104 RomAreaStartPageAddress = secure partition start / 0x200
//	0x108 BackupAreaStartPageAddress = 0xFFFFFFFF
//	0x10C TitleKeyDecIndex/KekIndex = 0
//	0x10D RomSize code (smallest card that holds the image)
//	0x10E CardHeaderVersion = 0, 0x10F Flags = 0
//	0x110 PackageId = 0
//	0x118 ValidDataEndAddress = image size / 0x200 - 1
//	0x120 IV = zeros (no encrypted data, see 0x190)
//	0x130 PartitionFsHeaderAddress = 0xF000, 0x138 its header size
//	0x140 SHA-256 of the root HFS0 header
//	0x160 InitialDataHash = SHA-256 of a 0x200-byte InitialData holding PackageId 0
//	0x180 SelSec = 1 (T1), 0x184 SelT1Key = 2, 0x188 SelKey = 0
//	0x18C LimArea = RomAreaStartPageAddress
//	0x190 CardHeaderEncryptedData: zeros (needs the private XCI header key)
func cardHeader(rootHeader []byte, secureStart, total uint64) ([]byte, error) {
	if total%mediaSize != 0 || secureStart%mediaSize != 0 || total < mediaSize {
		return nil, errors.New("image size and secure partition start must be 0x200-aligned")
	}
	code, err := romSizeCode(total)
	if err != nil {
		return nil, err
	}
	secPage := secureStart / mediaSize
	endPage := total/mediaSize - 1
	if secPage > 0xFFFFFFFF || endPage > 0xFFFFFFFF {
		return nil, errors.New("image too large for the card header")
	}
	h := make([]byte, cardHeaderSize)
	le := binary.LittleEndian
	copy(h[0x100:], "HEAD")
	le.PutUint32(h[0x104:], uint32(secPage))
	le.PutUint32(h[0x108:], 0xFFFFFFFF)
	h[0x10D] = code
	le.PutUint32(h[0x118:], uint32(endPage))
	le.PutUint64(h[0x130:], RootOffset)
	le.PutUint64(h[0x138:], uint64(len(rootHeader)))
	rootHash := sha256.Sum256(rootHeader)
	copy(h[0x140:], rootHash[:])
	initialData := make([]byte, 0x200)
	initHash := sha256.Sum256(initialData)
	copy(h[0x160:], initHash[:])
	le.PutUint32(h[0x180:], 1)
	le.PutUint32(h[0x184:], 2)
	le.PutUint32(h[0x188:], 0)
	le.PutUint32(h[0x18C:], uint32(secPage))
	return h, nil
}
