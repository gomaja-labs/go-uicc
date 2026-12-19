package ef

import (
	"encoding/binary"
	"strings"
	"unicode/utf8"

	"github.com/gomaja-labs/go-uicc/fs"
)

// AlphaEncoding selects a UICC alpha field encoding per ETSI TS 102 221
// V18.4.0 annex A and 3GPP TS 23.038 V19.0.0 §6.2.1.
type AlphaEncoding byte

const (
	GSM      AlphaEncoding = 0
	UCS2     AlphaEncoding = 0x80
	UCS2Half AlphaEncoding = 0x81
	UCS2Base AlphaEncoding = 0x82
)

// Alpha preserves the source alphabet and compressed base. Text is
// decoded Unicode. Editing Text causes the field to be re-encoded.
type Alpha struct {
	Text     string
	Encoding AlphaEncoding `diff:"-"`
	Base     uint16        `diff:"-"`
	raw      string        // preserves equivalent alternate representations
}

func (a Alpha) String() string { return a.Text }

// Tables 6.2.1 and 6.2.1.1. One septet occupies one byte in alpha fields.
var gsm = []rune("@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞ\x1bÆæßÉ" +
	" !\"#¤%&'()*+,-./0123456789:;<=>?" +
	"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§" +
	"¿abcdefghijklmnopqrstuvwxyzäöñüà")

var extension = map[byte]rune{10: '\f', 20: '^', 40: '{', 41: '}', 47: '\\', 60: '[', 61: '~', 62: ']', 64: '|', 101: '€'}
var codes = func() map[rune]string {
	m := make(map[rune]string)
	for i, r := range gsm {
		if i != 27 {
			m[r] = string(rune(i))
		}
	}
	for i, r := range extension {
		m[r] = string([]byte{27, i})
	}
	return m
}()

func validUCS2(r rune) bool { return r < 0xfffe && utf8.ValidRune(r) }

// DecodeUCS2 reads an unpadded big-endian UCS-2 string, rejecting surrogates.
func DecodeUCS2(b []byte) (string, error) {
	if len(b)%2 != 0 || len(b) > fs.MaxFileSize {
		return "", ErrInvalid
	}
	var out strings.Builder
	for len(b) > 0 {
		r := rune(binary.BigEndian.Uint16(b))
		if !validUCS2(r) {
			return "", ErrInvalid
		}
		out.WriteRune(r)
		b = b[2:]
	}
	return out.String(), nil
}

// EncodeUCS2 returns big-endian two-octet characters without a marker or
// padding (ETSI TS 102 221 V18.4.0 annex A).
func EncodeUCS2(text string) ([]byte, error) {
	// Each encodable scalar uses up to three UTF-8 bytes but always
	// two octets on the card. Bound that output before allocating.
	if len(text) > 3*(fs.MaxFileSize/2) {
		return nil, fs.ErrSize
	}
	if !utf8.ValidString(text) {
		return nil, ErrInvalid
	}
	n := utf8.RuneCountInString(text)
	if n > fs.MaxFileSize/2 {
		return nil, fs.ErrSize
	}
	out := make([]byte, 0, 2*n)
	for _, r := range text {
		if !validUCS2(r) {
			return nil, ErrInvalid
		}
		out = binary.BigEndian.AppendUint16(out, uint16(r))
	}
	return out, nil
}

// decodeMixed applies GSM escaping and, in compressed UCS-2 fields,
// adds the offset of every high-bit octet to the base pointer.
func decodeMixed(b []byte, base int) (string, error) {
	var s strings.Builder
	for len(b) > 0 {
		v := b[0]
		b = b[1:]
		switch {
		case v >= 128:
			r := rune(base + int(v&127))
			if base < 0 || !validUCS2(r) {
				return "", ErrInvalid
			}
			s.WriteRune(r)
		case v == 27:
			if len(b) == 0 || b[0] >= 128 {
				return "", ErrInvalid
			}
			r, ok := extension[b[0]]
			if !ok {
				r = gsm[b[0]]
				if b[0] == 27 {
					r = ' '
				}
			}
			s.WriteRune(r)
			b = b[1:]
		default:
			s.WriteRune(gsm[v])
		}
	}
	return s.String(), nil
}

func encodeMixed(s string, base, limit int) ([]byte, error) {
	if len(s) > limit*3 {
		return nil, fs.ErrSize
	}
	if !utf8.ValidString(s) {
		return nil, ErrInvalid
	}
	out := make([]byte, 0, min(len(s), limit))
	for _, r := range s {
		if code, ok := codes[r]; ok {
			if len(code) > limit-len(out) {
				return nil, fs.ErrSize
			}
			out = append(out, code...)
		} else if base >= 0 && int(r) >= base && int(r)-base < 128 && validUCS2(r) {
			if len(out) == limit {
				return nil, fs.ErrSize
			}
			out = append(out, 128|byte(int(r)-base))
		} else {
			return nil, ErrInvalid
		}
	}
	return out, nil
}

// DecodeAlpha recognises all three forms in annex A. In the 81 and 82
// forms FF may denote a character, so the count takes priority over padding.
func DecodeAlpha(b []byte) (Alpha, error) {
	if len(b) > fs.MaxFileSize {
		return Alpha{}, fs.ErrSize
	}
	if len(b) == 0 {
		return Alpha{}, nil
	}
	var a Alpha
	var err error
	switch AlphaEncoding(b[0]) {
	case UCS2:
		a.Encoding = UCS2
		i := 1
		for i+1 < len(b) && (b[i] != 0xff || b[i+1] != 0xff) {
			i += 2
		}
		if !AllFF(b[i:]) {
			return Alpha{}, ErrInvalid
		}
		a.Text, err = DecodeUCS2(b[1:i])
		b = b[:i]
	case UCS2Half, UCS2Base:
		a.Encoding = AlphaEncoding(b[0])
		start := 3
		if a.Encoding == UCS2Base {
			start = 4
		}
		if len(b) < start {
			return Alpha{}, ErrInvalid
		}
		end := start + int(b[1])
		if end > len(b) || !AllFF(b[end:]) {
			return Alpha{}, ErrInvalid
		}
		a.Base = uint16(b[2]) << 7
		if start == 4 {
			a.Base = binary.BigEndian.Uint16(b[2:])
		}
		a.Text, err = decodeMixed(b[start:end], int(a.Base))
		b = b[:end]
	default:
		for len(b) > 0 && b[len(b)-1] == 0xff {
			b = b[:len(b)-1]
		}
		a.Text, err = decodeMixed(b, -1)
	}
	if err != nil {
		return Alpha{}, err
	}
	a.raw = string(b)
	return a, nil
}

func (a Alpha) MarshalBinary() ([]byte, error) {
	if a.raw != "" {
		orig, err := DecodeAlpha([]byte(a.raw))
		if err == nil && orig == a {
			return []byte(a.raw), nil
		}
	}
	switch a.Encoding {
	case GSM:
		return encodeMixed(a.Text, -1, fs.MaxFileSize)
	case UCS2:
		b, err := EncodeUCS2(a.Text)
		if err != nil {
			return nil, err
		}
		if len(b) >= fs.MaxFileSize {
			return nil, fs.ErrSize
		}
		return append([]byte{0x80}, b...), nil
	case UCS2Half, UCS2Base:
		b, err := encodeMixed(a.Text, int(a.Base), 255)
		if err != nil {
			return nil, err
		}
		out := []byte{byte(a.Encoding), byte(len(b))}
		if a.Encoding == UCS2Half {
			if a.Base&0x807f != 0 {
				return nil, ErrInvalid
			}
			out = append(out, byte(a.Base>>7))
		} else {
			out = binary.BigEndian.AppendUint16(out, a.Base)
		}
		return append(out, b...), nil
	default:
		return nil, ErrInvalid
	}
}

// PackGSM encodes the GSM default alphabet, least significant bit first.
// It returns the number of spare bits in the last octet (TS 23.038
// V19.0.0 §6.1.2.1 and TS 24.008 V19.5.0 §10.5.3.5a).
func PackGSM(text string) ([]byte, byte, error) {
	septets, err := encodeMixed(text, -1, fs.MaxFileSize*8/7)
	if err != nil {
		return nil, 0, err
	}
	n := len(septets) * 7
	b := make([]byte, (n+7)/8)
	for i, c := range septets {
		j, shift := i*7/8, i*7%8
		b[j] |= c << shift
		if shift > 1 {
			b[j+1] |= c >> (8 - shift)
		}
	}
	return b, byte(len(b)*8 - n), nil
}

// UnpackGSM decodes packed septets using the spare bit count from the last
// octet (3GPP TS 24.008 V19.5.0 §10.5.3.5a).
func UnpackGSM(b []byte, spare byte) (string, error) {
	if len(b) > fs.MaxFileSize || spare > 7 {
		return "", ErrInvalid
	}
	n := len(b)*8 - int(spare)
	if n < 0 || n%7 != 0 {
		return "", ErrInvalid
	}
	septets := make([]byte, n/7)
	for i := range septets {
		j, shift := i*7/8, i*7%8
		c := b[j] >> shift
		if shift > 1 {
			c |= b[j+1] << (8 - shift)
		}
		septets[i] = c & 127
	}
	return decodeMixed(septets, -1)
}
