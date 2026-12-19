package card

import (
	"bytes"
	"errors"
)

var ErrATR = errors.New("card: invalid answer to reset")

// ATR is an ISO/IEC 7816-3:2006 §8.2 answer to reset, in logical
// octets. TS is 3B (direct) or 3F (inverse). The reader handles bit order
// and polarity. Interface presence masks and TCK are derived on encoding.
type ATR struct {
	TS         byte
	Groups     []InterfaceBytes
	Historical []byte
}

// InterfaceBytes holds one group of optional interface characters.
// Protocol is the low nibble of TD. 15 introduces global parameters.
type InterfaceBytes struct {
	TA, TB, TC *byte
	Protocol   *byte
}

func (g InterfaceBytes) mask() byte {
	var m byte
	for i, p := range [...]*byte{g.TA, g.TB, g.TC, g.Protocol} {
		if p != nil {
			m |= 0x10 << i
		}
	}
	return m
}

func checksum(b []byte) byte {
	var sum byte
	for _, v := range b {
		sum ^= v
	}
	return sum
}

// ParseATR checks the interface chain, historical byte count and the
// conditional XOR check byte before returning a standalone ATR.
func ParseATR(b []byte) (ATR, error) {
	if len(b) < 2 || len(b) > 33 || b[0] != 0x3b && b[0] != 0x3f {
		return ATR{}, ErrATR
	}
	a := ATR{TS: b[0]}
	k := int(b[1] & 15)
	pos := 2
	check := false
	for mask := b[1] & 0xf0; mask != 0; {
		var g InterfaceBytes
		for i, dst := range [...]**byte{&g.TA, &g.TB, &g.TC, &g.Protocol} {
			if mask&(0x10<<i) != 0 {
				if pos >= len(b) {
					return ATR{}, ErrATR
				}
				*dst = new(b[pos])
				pos++
			}
		}
		mask = 0
		if td := g.Protocol; td != nil {
			mask = *td & 0xf0
			*td &= 15
			if len(a.Groups) == 0 && *td == 15 {
				return ATR{}, ErrATR
			}
			check = check || *td != 0
		}
		a.Groups = append(a.Groups, g)
	}
	end := len(b)
	if check {
		if checksum(b[1:]) != 0 {
			return ATR{}, ErrATR
		}
		end--
	}
	if end-pos != k {
		return ATR{}, ErrATR
	}
	a.Historical = bytes.Clone(b[pos:end])
	return a, nil
}

// Protocols returns the distinct offered transmission protocols in
// order. T=0 is implicit in the absence of TD1.
func (a ATR) Protocols() []byte {
	var out []byte
	var seen uint16
	for _, g := range a.Groups {
		if p := g.Protocol; p != nil && *p < 15 && seen&(1<<*p) == 0 {
			seen |= 1 << *p
			out = append(out, *p)
		}
	}
	if len(out) == 0 {
		return []byte{0}
	}
	return out
}

// UICCData recognises the mandatory initial COMPACT-TLV objects of
// ETSI TS 102 221 V18.4.0 §6.3.1. Later objects remain in Historical.
func (a ATR) UICCData() (service byte, capabilities [3]byte, ok bool) {
	b := a.Historical
	if len(b) < 7 || b[0] != 0x80 || b[1] != 0x31 || b[3] != 0x73 {
		return 0, capabilities, false
	}
	return b[2], [3]byte(b[4:7]), true
}

func (a ATR) MarshalBinary() ([]byte, error) {
	if a.TS != 0x3b && a.TS != 0x3f || len(a.Historical) > 15 || len(a.Groups) > 31 {
		return nil, ErrATR
	}
	b := []byte{a.TS, byte(len(a.Historical))}
	check := false
	for i, g := range a.Groups {
		mask := g.mask()
		if mask == 0 || i > 0 && a.Groups[i-1].Protocol == nil {
			return nil, ErrATR
		}
		b[len(b)-1] |= mask
		for _, p := range [...]*byte{g.TA, g.TB, g.TC, g.Protocol} {
			if p != nil {
				b = append(b, *p)
			}
		}
		if p := g.Protocol; p != nil {
			if *p > 15 || i == 0 && *p == 15 {
				return nil, ErrATR
			}
			check = check || *p != 0
		}
	}
	b = append(b, a.Historical...)
	if check {
		b = append(b, checksum(b[1:]))
	}
	if len(b) > 33 {
		return nil, ErrATR
	}
	return b, nil
}
