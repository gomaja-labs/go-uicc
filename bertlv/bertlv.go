// Package bertlv implements the ISO/IEC 7816-4:2020 §§6.3–6.4
// BER-TLV profile. Constructed objects contain ordered children. Duplicate
// and unrecognised tags are retained. Encodings use minimal definite lengths.
package bertlv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/bits"

	"github.com/gomaja-labs/go-uicc/internal/tlv"
)

// Tag packs one through four encoded tag octets in network order, for
// example 0x5F20. Four octets is this codec's bound for the variable
// length high-tag-number form in ITU-T X.690 (02/2021) §8.1.2.4.
type Tag uint32

func (t Tag) shift() int { return max(0, (bits.Len32(uint32(t))-1)/8*8) }

// Constructed tests bit 6 of the initial tag octet.
func (t Tag) Constructed() bool { return t>>t.shift()&0x20 != 0 }

// TLV has either Value (primitive) or Children (constructed), never both.
type TLV struct {
	Tag      Tag
	Value    []byte
	Children []TLV
}

// MarshalJSON emits uppercase hex and distinguishes an empty primitive
// value from an empty list of children. Validate once before descending,
// so cyclic or over-budget trees also fail safely in the JSON encoder.
func (v TLV) MarshalJSON() ([]byte, error) {
	if _, err := v.MarshalBinary(); err != nil {
		return nil, err
	}
	return json.Marshal(jsonObject(v))
}

type object struct {
	Tag      string    `json:"tag"`
	Value    *string   `json:"value,omitempty"`
	Children *[]object `json:"children,omitempty"`
}

func jsonObject(v TLV) object {
	o := object{Tag: fmt.Sprintf("%02X", v.Tag)}
	if v.Tag.Constructed() {
		children := make([]object, len(v.Children))
		for i, child := range v.Children {
			children[i] = jsonObject(child)
		}
		o.Children = &children
	} else {
		value := fmt.Sprintf("%X", v.Value)
		o.Value = &value
	}
	return o
}

var (
	ErrLimit = errors.New("bertlv: resource limit exceeded")
	ErrTag   = errors.New("bertlv: invalid tag")
)

// Limits bounds the whole tree. Zero fields default to 32 levels, 65536
// objects and 16 MiB per value and per input. The first object has depth 1.
// Indefinite lengths are an explicit constructed-only extension.
type Limits struct {
	MaxDepth, MaxElements, MaxValueLength, MaxTotalBytes int
	AllowIndefinite                                      bool
}

func (l Limits) defaults() (Limits, error) {
	if l.MaxDepth == 0 {
		l.MaxDepth = 32
	}
	if l.MaxElements == 0 {
		l.MaxElements = 65536
	}
	if l.MaxValueLength == 0 {
		l.MaxValueLength = 16 << 20
	}
	if l.MaxTotalBytes == 0 {
		l.MaxTotalBytes = 16 << 20
	}
	if l.MaxDepth > 256 || min(l.MaxDepth, l.MaxElements, l.MaxValueLength, l.MaxTotalBytes) < 0 {
		return Limits{}, ErrLimit
	}
	return l, nil
}

func readTag(b []byte) (Tag, int, error) {
	if len(b) == 0 || b[0] == 0 || b[0] == 0xff {
		return 0, 0, ErrTag
	}
	t := Tag(b[0])
	if t&31 != 31 {
		return t, 1, nil
	}
	// ETSI TS 101 220 V19.1.0 table 7.1 refers to ISO/IEC 8825-1:2021
	// §§8.1.2.2, 8.1.2.4 (X.690 Erratum 1, figure 4). Numbers below
	// 31 require one octet. The first base-128 digit cannot be zero.
	if len(b) < 2 || b[1] < 31 || b[1] == 0x80 {
		return 0, 0, ErrTag
	}
	for i := 1; i < min(len(b), 4); i++ {
		t = t<<8 | Tag(b[i])
		if b[i]&128 == 0 {
			return t, i + 1, nil
		}
	}
	return 0, 0, ErrTag
}

// Parse reads a complete sequence and owns the returned values.
func Parse(b []byte) ([]TLV, error) { return ParseWithLimits(b, Limits{}) }

// ParseOne requires exactly one complete object.
func ParseOne(b []byte) (TLV, error) {
	v, err := Parse(b)
	if err != nil {
		return TLV{}, err
	}
	if len(v) != 1 {
		return TLV{}, fmt.Errorf("bertlv: expected one object, got %d", len(v))
	}
	return v[0], nil
}

// ParseWithLimits reads a complete sequence under a shared resource budget.
// It rejects indefinite lengths by default.
func ParseWithLimits(b []byte, limits Limits) ([]TLV, error) {
	l, err := limits.defaults()
	if err != nil || len(b) > l.MaxTotalBytes {
		return nil, ErrLimit
	}
	values, _, err := l.sequence(b, 1, false, false)
	return values, err
}

// sequence returns the number of octets consumed including any end marker.
// The element budget is shared by all branches of the recursion.
func (l *Limits) sequence(b []byte, depth int, indefinite, padded bool) ([]TLV, int, error) {
	var out []TLV
	i := 0
	for i < len(b) {
		if padded && b[i] == 0xff {
			for _, x := range b[i:] {
				if x != 0xff {
					return nil, 0, errors.New("bertlv: non-padding after FF")
				}
			}
			return out, i, nil
		}
		if indefinite && len(b)-i >= 2 && b[i] == 0 && b[i+1] == 0 {
			return out, i + 2, nil
		}
		if depth > l.MaxDepth || l.MaxElements == 0 {
			return nil, 0, ErrLimit
		}
		l.MaxElements--
		tag, k, err := readTag(b[i:])
		if err != nil {
			return nil, 0, err
		}
		i += k
		item := TLV{Tag: tag}
		if i < len(b) && b[i] == 0x80 && l.AllowIndefinite && tag.Constructed() {
			i++
			item.Children, k, err = l.sequence(b[i:], depth+1, true, false)
			if err != nil {
				return nil, 0, err
			}
			i += k
		} else {
			n, used, e := tlv.Length(b[i:], 4)
			if e != nil {
				return nil, 0, e
			}
			i += used
			if uint64(n) > uint64(l.MaxValueLength) || indefinite && (i > l.MaxValueLength || int(n) > l.MaxValueLength-i) {
				return nil, 0, ErrLimit
			}
			if uint64(n) > uint64(len(b)-i) {
				return nil, 0, errors.New("bertlv: truncated value")
			}
			value := b[i : i+int(n)]
			if tag.Constructed() {
				item.Children, _, err = l.sequence(value, depth+1, false, false)
				if err != nil {
					return nil, 0, err
				}
			} else {
				item.Value = bytes.Clone(value)
			}
			i += int(n)
		}
		if indefinite && i > l.MaxValueLength {
			return nil, 0, ErrLimit
		}
		// Small siblings are common in file control templates. Bound the
		// estimate even when the remaining input is one large value.
		if out == nil && i < len(b) && !indefinite && !padded {
			out = make([]TLV, 0, 1+min(7, l.MaxElements, (len(b)-i)/3))
		}
		out = append(out, item)
	}
	if indefinite {
		return nil, 0, errors.New("bertlv: missing end of contents")
	}
	return out, i, nil
}

func (v TLV) MarshalBinary() ([]byte, error) { return Marshal([]TLV{v}) }

// Marshal emits an ordered sequence using the default resource limits.
func Marshal(values []TLV) ([]byte, error) {
	return MarshalWithLimits(values, Limits{})
}

// MarshalWithLimits applies the same tree and size budgets as ParseWithLimits.
// The output always has definite lengths, including when AllowIndefinite
// is set. Raise MaxTotalBytes to encode a five-octet length field.
func MarshalWithLimits(values []TLV, limits Limits) ([]byte, error) {
	l, err := limits.defaults()
	if err != nil {
		return nil, err
	}
	return l.appendSequence(nil, values, 1, l.MaxTotalBytes)
}

func (l *Limits) appendSequence(dst []byte, vs []TLV, depth, end int) ([]byte, error) {
	for _, v := range vs {
		if depth > l.MaxDepth || l.MaxElements == 0 || end-len(dst) < v.Tag.shift()/8+2 {
			return nil, ErrLimit
		}
		l.MaxElements--
		var length [5]byte
		start := len(dst)
		for i := v.Tag.shift(); i >= 0; i -= 8 {
			dst = append(dst, byte(v.Tag>>i))
		}
		if _, k, err := readTag(dst[start:]); err != nil || k != len(dst)-start {
			return nil, ErrTag
		}
		if !v.Tag.Constructed() {
			if len(v.Children) != 0 {
				return nil, errors.New("bertlv: primitive with children")
			}
			if len(v.Value) > l.MaxValueLength || uint64(len(v.Value)) > math.MaxUint32 {
				return nil, ErrLimit
			}
			enc := tlv.AppendLength(length[:0], uint32(len(v.Value)))
			if len(v.Value) > end-len(dst)-len(enc) {
				return nil, ErrLimit
			}
			dst = append(dst, enc...)
			dst = append(dst, v.Value...)
		} else {
			if len(v.Value) != 0 {
				return nil, errors.New("bertlv: constructed with raw value")
			}
			// Leave one octet for the length. Grow only for a long-form length.
			at := len(dst)
			childEnd := at + 1 + min(l.MaxValueLength, end-at-1)
			var err error
			dst, err = l.appendSequence(append(dst, 0), v.Children, depth+1, childEnd)
			if err != nil {
				return nil, err
			}
			if uint64(len(dst)-at-1) > math.MaxUint32 {
				return nil, ErrLimit
			}
			enc := tlv.AppendLength(length[:0], uint32(len(dst)-at-1))
			if len(enc) > 1 {
				if len(enc)-1 > end-len(dst) {
					return nil, ErrLimit
				}
				dst = append(dst, make([]byte, len(enc)-1)...)
				copy(dst[at+len(enc):], dst[at+1:])
			}
			copy(dst[at:], enc)
		}
	}
	return dst, nil
}

// ParsePadded reads a sequence followed by optional FF record padding and
// returns the number of unpadded bytes. FF inside a value is always data.
func ParsePadded(b []byte) ([]TLV, int, error) {
	l, _ := (Limits{}).defaults()
	if len(b) > l.MaxTotalBytes {
		return nil, 0, ErrLimit
	}
	return l.sequence(b, 1, false, true)
}
