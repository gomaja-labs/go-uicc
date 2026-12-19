// Package ctlv implements ETSI TS 101 220 V19.1.0 §§7.1.1–7.1.2.
// The comprehension-required bit is independent of the 15-bit tag number.
package ctlv

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gomaja-labs/go-uicc/internal/tlv"
)

// Tag holds the object number without the comprehension-required bit.
type Tag uint16

// TLV is one comprehension object. Its value has no implicit nesting.
type TLV struct {
	Tag                   Tag
	ComprehensionRequired bool
	Value                 []byte
}

// MarshalJSON uses uppercase hex for the tag number and value. The
// comprehension-required flag stays separate from the tag.
func (v TLV) MarshalJSON() ([]byte, error) {
	if v.Tag == 0 || v.Tag > 0x7fff {
		return nil, ErrTag
	}
	if len(v.Value) > MaxValueLength {
		return nil, ErrLimit
	}
	width := 2
	if v.Tag > 0xff {
		width = 4
	}
	return json.Marshal(struct {
		Tag      string `json:"tag"`
		Required bool   `json:"required"`
		Value    string `json:"value"`
	}{fmt.Sprintf("%0*X", width, v.Tag), v.ComprehensionRequired, fmt.Sprintf("%X", v.Value)})
}

const (
	MaxElements    = 65536
	MaxValueLength = 0xffffff
	MaxTotalBytes  = 1<<24 + 8
)

var (
	ErrTag   = errors.New("ctlv: invalid tag")
	ErrLimit = errors.New("ctlv: resource limit exceeded")
)

// Parse decodes an entire sequence. Three-byte encodings of short tags
// denote the same object and will be shortened on output (table 7.2).
func Parse(b []byte) ([]TLV, error) {
	if len(b) > MaxTotalBytes {
		return nil, ErrLimit
	}
	var out []TLV
	for len(b) > 0 {
		if len(out) == MaxElements {
			return nil, ErrLimit
		}
		var v TLV
		switch b[0] {
		case 0, 0x80, 0xff:
			return nil, ErrTag
		case 0x7f:
			if len(b) < 3 {
				return nil, ErrTag
			}
			tag := binary.BigEndian.Uint16(b[1:])
			v.Tag = Tag(tag & 0x7fff)
			v.ComprehensionRequired = tag&0x8000 != 0
			if v.Tag == 0 {
				return nil, ErrTag
			}
			b = b[3:]
		default:
			v.Tag = Tag(b[0] & 127)
			v.ComprehensionRequired = b[0]&128 != 0
			b = b[1:]
		}
		n, k, err := tlv.Length(b, 3)
		if err != nil {
			return nil, fmt.Errorf("ctlv tag %X: %w", v.Tag, err)
		}
		b = b[k:]
		if int(n) > len(b) {
			return nil, errors.New("ctlv: truncated value")
		}
		v.Value = bytes.Clone(b[:n])
		out = append(out, v)
		b = b[n:]
	}
	return out, nil
}

func (v TLV) MarshalBinary() ([]byte, error) { return Marshal([]TLV{v}) }

// Marshal preserves the order and multiplicity of the supplied objects.
func Marshal(vs []TLV) ([]byte, error) {
	if len(vs) > MaxElements {
		return nil, ErrLimit
	}
	var dst []byte
	for _, v := range vs {
		if v.Tag == 0 || v.Tag > 0x7fff {
			return nil, ErrTag
		}
		if len(v.Value) > MaxValueLength {
			return nil, ErrLimit
		}
		var cr byte
		if v.ComprehensionRequired {
			cr = 128
		}
		if v.Tag <= 0x7e {
			dst = append(dst, cr|byte(v.Tag))
		} else {
			dst = append(dst, 0x7f, cr|byte(v.Tag>>8), byte(v.Tag))
		}
		dst = tlv.AppendLength(dst, uint32(len(v.Value)))
		if len(v.Value) > MaxTotalBytes-len(dst) {
			return nil, ErrLimit
		}
		dst = append(dst, v.Value...)
	}
	return dst, nil
}
