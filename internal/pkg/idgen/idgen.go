package idgen

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"sync"
	"time"
)

const (
	// Crockford Base32 alphabet for lexicographically sortable ULIDs.
	crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	apiTokenPrefix    = "dsk_"
	apiTokenRandBytes = 20 // 40 lowercase hex chars (160 bits entropy)
	apiTokenVisLen    = 10 // "dsk_" + first 6 hex chars
)

var (
	ulidMu     sync.Mutex
	lastTimeMs uint64
	lastRand   [10]byte
)

// NewULID generates a 26-character, time-ordered, monotonically increasing Crockford Base32 ULID.
func NewULID() string {
	return newULIDAt(time.Now().UTC())
}

func newULIDAt(now time.Time) string {
	ms := uint64(now.UnixMilli())

	ulidMu.Lock()
	var rnd [10]byte
	if ms == lastTimeMs {
		// Increment previous 80-bit random value to guarantee strict monotonicity within the same ms.
		rnd = lastRand
		carry := true
		for i := len(rnd) - 1; i >= 0 && carry; i-- {
			rnd[i]++
			if rnd[i] != 0 {
				carry = false
			}
		}
		if carry {
			// Overflow fallback: re-randomize and bump ms.
			mustRandRead(rnd[:])
			ms++
		}
	} else {
		if ms < lastTimeMs {
			ms = lastTimeMs
		}
		mustRandRead(rnd[:])
	}
	lastTimeMs = ms
	lastRand = rnd
	ulidMu.Unlock()

	var out [26]byte
	// Encode 48-bit timestamp into 10 Base32 characters.
	out[0] = crockfordAlphabet[(ms>>45)&0x1F]
	out[1] = crockfordAlphabet[(ms>>40)&0x1F]
	out[2] = crockfordAlphabet[(ms>>35)&0x1F]
	out[3] = crockfordAlphabet[(ms>>30)&0x1F]
	out[4] = crockfordAlphabet[(ms>>25)&0x1F]
	out[5] = crockfordAlphabet[(ms>>20)&0x1F]
	out[6] = crockfordAlphabet[(ms>>15)&0x1F]
	out[7] = crockfordAlphabet[(ms>>10)&0x1F]
	out[8] = crockfordAlphabet[(ms>>5)&0x1F]
	out[9] = crockfordAlphabet[ms&0x1F]

	// Encode 80-bit randomness into 16 Base32 characters.
	out[10] = crockfordAlphabet[(rnd[0]>>3)&0x1F]
	out[11] = crockfordAlphabet[((rnd[0]<<2)|(rnd[1]>>6))&0x1F]
	out[12] = crockfordAlphabet[(rnd[1]>>1)&0x1F]
	out[13] = crockfordAlphabet[((rnd[1]<<4)|(rnd[2]>>4))&0x1F]
	out[14] = crockfordAlphabet[((rnd[2]<<1)|(rnd[3]>>7))&0x1F]
	out[15] = crockfordAlphabet[(rnd[3]>>2)&0x1F]
	out[16] = crockfordAlphabet[((rnd[3]<<3)|(rnd[4]>>5))&0x1F]
	out[17] = crockfordAlphabet[rnd[4]&0x1F]

	out[18] = crockfordAlphabet[(rnd[5]>>3)&0x1F]
	out[19] = crockfordAlphabet[((rnd[5]<<2)|(rnd[6]>>6))&0x1F]
	out[20] = crockfordAlphabet[(rnd[6]>>1)&0x1F]
	out[21] = crockfordAlphabet[((rnd[6]<<4)|(rnd[7]>>4))&0x1F]
	out[22] = crockfordAlphabet[((rnd[7]<<1)|(rnd[8]>>7))&0x1F]
	out[23] = crockfordAlphabet[(rnd[8]>>2)&0x1F]
	out[24] = crockfordAlphabet[((rnd[8]<<3)|(rnd[9]>>5))&0x1F]
	out[25] = crockfordAlphabet[rnd[9]&0x1F]

	return string(out[:])
}

// NewID generates a prefixed, time-ordered entity ID (e.g., "prj_01JX...", "ver_01JX...").
func NewID(prefix string) string {
	if prefix == "" {
		return NewULID()
	}
	return prefix + "_" + NewULID()
}

// NewShareToken generates a high-entropy, URL-safe 16-character token (96 bits entropy) for /l/<token>.
func NewShareToken() string {
	var b [12]byte
	mustRandRead(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// NewAPIToken generates a new `dsk_<40-hex>` API token along with its safe display prefix (`dsk_<6-hex>`).
func NewAPIToken() (rawToken, prefix string) {
	rawToken = apiTokenPrefix + NewRandomHex(apiTokenRandBytes)
	prefix = rawToken[:apiTokenVisLen]
	return rawToken, prefix
}

// NewRandomHex returns nBytes of crypto/rand bytes encoded as lowercase hex.
func NewRandomHex(nBytes int) string {
	b := make([]byte, nBytes)
	mustRandRead(b)
	return hex.EncodeToString(b)
}

func mustRandRead(b []byte) {
	if _, err := rand.Read(b); err != nil {
		panic("idgen: crypto/rand failure: " + err.Error())
	}
}
