package blazing

import (
	"crypto/rand"
	"encoding/binary"
)

// CryptoRand is a crypto/rand-backed Rand for production play.
type CryptoRand struct{}

// Intn returns a uniform integer in [0,n) with rejection sampling to avoid the
// modulo bias a plain read-and-mod would introduce. It panics for n <= 0.
func (CryptoRand) Intn(n int) int {
	if n <= 0 {
		panic("blazing: Intn requires n > 0")
	}
	limit := ^uint64(0) - (^uint64(0) % uint64(n))
	var buf [8]byte
	for {
		if _, err := rand.Read(buf[:]); err != nil {
			panic("blazing: crypto/rand failed: " + err.Error())
		}
		v := binary.BigEndian.Uint64(buf[:])
		if v < limit {
			return int(v % uint64(n))
		}
	}
}
