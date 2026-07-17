package candy

import (
	"crypto/rand"
	"encoding/binary"
)

// CryptoRand is a crypto/rand-backed implementation of Rand for production play.
// It reads the OS CSPRNG, so outcomes are not predictable or reproducible.
type CryptoRand struct{}

// Intn returns a uniform integer in [0,n) using rejection sampling to avoid the
// modulo bias a plain read-and-mod would introduce. It panics for n <= 0, which
// mirrors math/rand and only happens on a programming error.
func (CryptoRand) Intn(n int) int {
	if n <= 0 {
		panic("candy: Intn requires n > 0")
	}
	// Largest multiple of n that fits in uint64; values at or above it are
	// rejected so every residue is equally likely.
	limit := ^uint64(0) - (^uint64(0) % uint64(n))
	var buf [8]byte
	for {
		if _, err := rand.Read(buf[:]); err != nil {
			panic("candy: crypto/rand failed: " + err.Error())
		}
		v := binary.BigEndian.Uint64(buf[:])
		if v < limit {
			return int(v % uint64(n))
		}
	}
}
