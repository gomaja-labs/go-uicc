package ef

import (
	"strings"

	"github.com/gomaja-labs/go-uicc/fs"
)

// AllFF reports whether a field contains only unused octets.
func AllFF(b []byte) bool {
	for _, v := range b {
		if v != 0xff {
			return false
		}
	}
	return true
}

func alphabet(dial bool) string {
	if dial {
		return "0123456789*#abc"
	}
	return "0123456789"
}

// DecodeBCD decodes low nibble first, allowing a single terminal F.
// dial enables the extended symbols *#abc for nibbles A through E
// per 3GPP TS 23.040 V19.0.0 §9.1.2.3. Phone book records apply
// additional restrictions in TS 31.102 V19.6.0 table 4.4.
func DecodeBCD(b []byte, dial bool) (string, error) {
	if len(b) > fs.MaxFileSize {
		return "", fs.ErrSize
	}
	chars := alphabet(dial)
	var stack [64]byte
	out := stack[:0]
	for i, v := range b {
		lo, hi := int(v&15), int(v>>4)
		if lo >= len(chars) {
			return "", ErrInvalid
		}
		out = append(out, chars[lo])
		if hi == 15 && i == len(b)-1 {
			break
		}
		if hi >= len(chars) {
			return "", ErrInvalid
		}
		out = append(out, chars[hi])
	}
	return string(out), nil
}

// EncodeBCD packs low nibble first and appends a single F nibble for an odd
// digit count. The dial option permits the symbols in DecodeBCD.
func EncodeBCD(digits string, dial bool) ([]byte, error) {
	if len(digits) > 2*fs.MaxFileSize {
		return nil, fs.ErrSize
	}
	chars := alphabet(dial)
	b := make([]byte, (len(digits)+1)/2)
	for i := 0; i < len(digits); i++ {
		d := strings.IndexByte(chars, digits[i])
		if d < 0 {
			return nil, ErrInvalid
		}
		if i%2 == 0 {
			b[i/2] = 0xf0 | byte(d)
		} else {
			b[i/2] = b[i/2]&15 | byte(d)<<4
		}
	}
	return b, nil
}
