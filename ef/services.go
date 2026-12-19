package ef

import (
	"bytes"

	"github.com/gomaja-labs/go-uicc/fs"
)

// Services is a 1-indexed bitmap, least significant bit first
// (3GPP TS 31.102 V19.6.0 §§4.2.8, 4.2.47 and TS 31.103 V19.1.0 §4.2.7).
type Services []byte

// ParseServices copies a nonempty service table.
func ParseServices(b []byte) (Services, error) {
	if len(b) == 0 || len(b) > fs.MaxFileSize {
		return nil, fs.ErrSize
	}
	return bytes.Clone(b), nil
}

func (s Services) MarshalBinary() ([]byte, error) { return ParseServices(s) }

// Service reports whether bit n is set. Numbers outside the table are
// unavailable.
func (s Services) Service(n int) bool {
	return n > 0 && (n-1)/8 < len(s) && s[(n-1)/8]&(1<<((n-1)%8)) != 0
}

// Set changes an existing service bit. It never silently extends a card file.
func (s Services) Set(n int, enabled bool) error {
	if n <= 0 || (n-1)/8 >= len(s) {
		return fs.ErrSize
	}
	mask := byte(1 << ((n - 1) % 8))
	if enabled {
		s[(n-1)/8] |= mask
	} else {
		s[(n-1)/8] &^= mask
	}
	return nil
}

// Enabled returns the set service numbers in ascending order.
func (s Services) Enabled() []int {
	var list []int
	for i := range s {
		for j := range 8 {
			n := 8*i + j + 1
			if s.Service(n) {
				list = append(list, n)
			}
		}
	}
	return list
}

// Semantic omits unused trailing zero octets.
func (s Services) Semantic() any { return string(bytes.TrimRight(s, "\x00")) }
