package xcibuild

import (
	"crypto/aes"
	"crypto/cipher"
	"errors"
)

// ncaSectorSize is the AES-XTS sector size of the NCA header.
const ncaSectorSize = 0x200

// xtsNintendo is AES-128-XTS (IEEE P1619) with the tweak used by NCA headers:
// the sector number written big-endian into the 16-byte tweak. Implemented
// from the standard; no ciphertext stealing (sectors are 0x200 bytes).
type xtsNintendo struct {
	k1, k2 cipher.Block
}

func newXTS(key []byte) (*xtsNintendo, error) {
	if len(key) != 32 {
		return nil, errors.New("XTS key must be 32 bytes")
	}
	k1, err := aes.NewCipher(key[:16])
	if err != nil {
		return nil, err
	}
	k2, err := aes.NewCipher(key[16:])
	if err != nil {
		return nil, err
	}
	return &xtsNintendo{k1: k1, k2: k2}, nil
}

// crypt en- or decrypts whole sectors of src into dst, starting at sector.
func (x *xtsNintendo) crypt(dst, src []byte, sector uint64, encrypt bool) error {
	if len(src)%ncaSectorSize != 0 || len(dst) < len(src) {
		return errors.New("XTS data must be whole 0x200-byte sectors")
	}
	var tweak, buf [16]byte
	for off := 0; off < len(src); off += ncaSectorSize {
		tweak = [16]byte{}
		for i, s := 15, sector; i >= 8; i-- {
			tweak[i] = byte(s)
			s >>= 8
		}
		x.k2.Encrypt(tweak[:], tweak[:])
		for b := off; b < off+ncaSectorSize; b += 16 {
			for i := 0; i < 16; i++ {
				buf[i] = src[b+i] ^ tweak[i]
			}
			if encrypt {
				x.k1.Encrypt(buf[:], buf[:])
			} else {
				x.k1.Decrypt(buf[:], buf[:])
			}
			for i := 0; i < 16; i++ {
				dst[b+i] = buf[i] ^ tweak[i]
			}
			gfMulAlpha(&tweak)
		}
		sector++
	}
	return nil
}

// gfMulAlpha multiplies the tweak by x in GF(2^128) (little-endian byte order,
// reduction polynomial 0x87), as XTS specifies.
func gfMulAlpha(t *[16]byte) {
	var carry byte
	for i := 0; i < 16; i++ {
		next := t[i] >> 7
		t[i] = t[i]<<1 | carry
		carry = next
	}
	if carry != 0 {
		t[0] ^= 0x87
	}
}

// ecb en- or decrypts one or more 16-byte blocks with AES-128-ECB.
func ecb(key, data []byte, encrypt bool) ([]byte, error) {
	if len(key) != 16 {
		return nil, errors.New("AES-128 key must be 16 bytes")
	}
	if len(data) == 0 || len(data)%16 != 0 {
		return nil, errors.New("ECB data must be whole 16-byte blocks")
	}
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += 16 {
		if encrypt {
			c.Encrypt(out[i:i+16], data[i:i+16])
		} else {
			c.Decrypt(out[i:i+16], data[i:i+16])
		}
	}
	return out, nil
}
