// Package tlv implements the common definite length field.
package tlv

import (
	"errors"
	"math/bits"
)

// Length reads a minimal definite length with at most width additional
// octets. Compare n to the available bytes before converting to int.
// ISO/IEC 7816-4:2020 §6.3 and ETSI TS 101 220 V19.1.0 §7.1.2.
func Length(b []byte, width int) (n uint32, used int, err error) {
	if len(b) == 0 {
		return 0, 0, errors.New("tlv: missing length")
	}
	if b[0] < 128 {
		return uint32(b[0]), 1, nil
	}
	size := int(b[0] & 127)
	if size == 0 || size > width || size > 4 || size >= len(b) {
		return 0, 0, errors.New("tlv: invalid or truncated length")
	}
	if b[1] == 0 || size == 1 && b[1] < 128 {
		return 0, 0, errors.New("tlv: non-minimal length")
	}
	for _, v := range b[1 : size+1] {
		n = n<<8 | uint32(v)
	}
	return n, size + 1, nil
}

func AppendLength(dst []byte, n uint32) []byte {
	if n < 128 {
		return append(dst, byte(n))
	}
	k := (bits.Len32(n) + 7) / 8
	dst = append(dst, 128|byte(k))
	for i := k - 1; i >= 0; i-- {
		dst = append(dst, byte(n>>(8*i)))
	}
	return dst
}
