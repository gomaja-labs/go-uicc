// Package usim implements elementary files of the USIM application
// (3GPP TS 31.102 V19.6.0 §§4.2 and 4.4.11).
package usim

import (
	"encoding/binary"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
)

// PLMN preserves leading zeroes and the distinction between two- and
// three-digit MNCs (TS 24.008 V19.5.0 §10.5.1.3, figure 10.5.3).
type PLMN struct{ MCC, MNC string }

func (p PLMN) String() string { return p.MCC + "-" + p.MNC }

// ParsePLMN decodes exactly three octets. Use ParseOPL for patterns with
// digit wildcards.
func ParsePLMN(b []byte) (PLMN, error) { return parseNetwork(b, false) }

func parseNetwork(b []byte, wildcard bool) (PLMN, error) {
	if len(b) != 3 {
		return PLMN{}, fs.ErrSize
	}
	d := [6]byte{b[0] & 15, b[0] >> 4, b[1] & 15, b[2] & 15, b[2] >> 4, b[1] >> 4}
	n := 6
	if d[5] == 15 {
		n = 5
	}
	for i, v := range d[:n] {
		if v > 9 && (!wildcard || v != 13) {
			return PLMN{}, ef.ErrInvalid
		}
		d[i] = "0123456789ABCD"[v]
	}
	digits := string(d[:n])
	return PLMN{digits[:3], digits[3:]}, nil
}

func (p PLMN) MarshalBinary() ([]byte, error) { return p.encode(false) }
func (p PLMN) encode(wildcard bool) ([]byte, error) {
	return p.appendTo(nil, wildcard)
}

func (p PLMN) appendTo(dst []byte, wildcard bool) ([]byte, error) {
	if len(p.MCC) != 3 || len(p.MNC) < 2 || len(p.MNC) > 3 {
		return nil, ef.ErrInvalid
	}
	var d [6]byte
	d[5] = 15
	s := p.MCC + p.MNC
	for i := 0; i < len(s); i++ {
		if s[i] == 'D' && wildcard {
			d[i] = 13
		} else if s[i] >= '0' && s[i] <= '9' {
			d[i] = s[i] - '0'
		} else {
			return nil, ef.ErrInvalid
		}
	}
	return append(dst, d[0]|d[1]<<4, d[2]|d[5]<<4, d[3]|d[4]<<4), nil
}

// AccessTechnology is the two-octet mask in TS 31.102 V19.6.0 §4.2.5.
// NG-RAN includes both NR and E-UTRA attached to a 5G core.
type AccessTechnology uint16

const (
	UTRAN               AccessTechnology = 0x8000
	EUTRAN              AccessTechnology = 0x4000
	WidebandS1          AccessTechnology = 0x2000
	NarrowbandS1        AccessTechnology = 0x1000
	NGRAN               AccessTechnology = 0x0800
	NR                                   = NGRAN
	SatelliteNGRAN      AccessTechnology = 0x0400
	SatelliteWideband   AccessTechnology = 0x0200
	SatelliteNarrowband AccessTechnology = 0x0100
	GSM                 AccessTechnology = 0x0080
	GSMCompact          AccessTechnology = 0x0040
	CDMAHRPD            AccessTechnology = 0x0020
	CDMA1xRTT           AccessTechnology = 0x0010
	ECGSM               AccessTechnology = 0x0008
	GSMOnly             AccessTechnology = 0x0004
)

// Has tests all bits of a nonzero mask. Use Modes first to include implied
// submodes.
func (a AccessTechnology) Has(mask AccessTechnology) bool { return mask != 0 && a&mask == mask }

// Modes applies tables 4.2.5.1–2. A selected family with neither
// submode bit set allows both submodes.
func (a AccessTechnology) Modes() AccessTechnology {
	a &^= 3
	for _, pair := range [][2]AccessTechnology{{EUTRAN, WidebandS1 | NarrowbandS1}, {GSM, GSMOnly | ECGSM}} {
		if !a.Has(pair[0]) {
			a &^= pair[1]
		} else if a&pair[1] == 0 {
			a |= pair[1]
		}
	}
	return a
}

// PLMNwAcT pairs one network with a two-octet access mask (3GPP TS 31.102
// V19.6.0 §4.2.5).
type PLMNwAcT struct {
	PLMN PLMN
	AcT  AccessTechnology
}

func (v PLMNwAcT) Semantic() any { v.AcT = v.AcT.Modes(); return v }

// ParseAccessList reads dense, unpadded 5-byte entries, including the
// PLMNwAcT List in TS 31.111 V19.4.0 §8.90.
func ParseAccessList(b []byte) ([]PLMNwAcT, error) {
	if len(b)%5 != 0 || len(b) > fs.MaxFileSize {
		return nil, fs.ErrSize
	}
	var entries []PLMNwAcT
	for len(b) > 0 {
		p, err := ParsePLMN(b[:3])
		if err != nil {
			return nil, err
		}
		entries = append(entries, PLMNwAcT{p, AccessTechnology(binary.BigEndian.Uint16(b[3:]))})
		b = b[5:]
	}
	return entries, nil
}

// MarshalAccessList encodes consecutive five-octet entries without EF slot
// padding (3GPP TS 31.111 V19.4.0 §8.90).
func MarshalAccessList(entries []PLMNwAcT) ([]byte, error) {
	if len(entries) > fs.MaxFileSize/5 {
		return nil, fs.ErrSize
	}
	b := make([]byte, 0, len(entries)*5)
	for _, x := range entries {
		var err error
		b, err = x.PLMN.appendTo(b, false)
		if err != nil {
			return nil, err
		}
		b = binary.BigEndian.AppendUint16(b, uint16(x.AcT))
	}
	return b, nil
}

// layout retains holes between entries, including the two unused AcT
// bytes of vacant selectors on cards that initialise them to zero.
type layout struct {
	positions []int
	unused    map[int]uint16
}

func (l *layout) scan(b []byte, width int, visit func(PLMN, AccessTechnology)) error {
	if len(b)%width != 0 || len(b) > fs.MaxFileSize {
		return fs.ErrSize
	}
	count := 0
	for i := 0; i < len(b); i += width {
		var mask uint16
		if width == 5 {
			mask = binary.BigEndian.Uint16(b[i+3:])
		}
		if ef.AllFF(b[i : i+3]) {
			if width == 5 && mask != 65535 {
				if l.unused == nil {
					l.unused = make(map[int]uint16)
				}
				l.unused[i] = mask
			}
			continue
		}
		p, err := ParsePLMN(b[i : i+3])
		if err != nil {
			return err
		}
		// Dense prefixes and trailing empty slots need no position table.
		if i != count*width {
			if l.positions == nil {
				l.positions = make([]int, count, count+1)
				for j := range l.positions {
					l.positions[j] = j * width
				}
			}
			l.positions = append(l.positions, i)
		}
		count++
		visit(p, AccessTechnology(mask))
	}
	return nil
}

func (l layout) render(packed []byte, width, size, minimum int) ([]byte, error) {
	if size == 0 {
		size = max(minimum, len(packed))
	}
	if size < minimum || size%width != 0 || len(packed) > size {
		return nil, fs.ErrSize
	}
	out, err := fs.Pad(nil, size, 0xff)
	if err != nil {
		return nil, err
	}
	for i, mask := range l.unused {
		if i+5 <= size {
			binary.BigEndian.PutUint16(out[i+3:], mask)
		}
	}
	// Keep unchanged record positions for an in-place edit. On insertions
	// or deletions densely repack in the caller's priority order.
	if len(l.positions) == len(packed)/width && len(l.positions) > 0 && l.positions[len(l.positions)-1] < size {
		for i, off := range l.positions {
			copy(out[off:], packed[width*i:width*(i+1)])
		}
	} else {
		copy(out, packed)
	}
	return out, nil
}

// PLMNList holds EF_FPLMN or EF_EHPLMN (§§4.2.16, 4.2.84).
// Unused FFFFFF slots can occur anywhere and never terminate the list.
type PLMNList struct {
	ID      fs.FID
	Entries []PLMN
	Size    int `diff:"-"`
	layout  layout
}

func (v PLMNList) Format() ef.Format { return ef.Transparent(v.ID, 3) }

// ParseFPLMN reads forbidden networks from EF_FPLMN, skipping unused slots
// (3GPP TS 31.102 V19.6.0 §4.2.16).
func ParseFPLMN(b []byte) (PLMNList, error) { return parseList(b, fs.EFFPLMN) }

// ParseEHPLMN reads the equivalent home network list in EF_EHPLMN (3GPP TS
// 31.102 V19.6.0 §4.2.84).
func ParseEHPLMN(b []byte) (PLMNList, error) { return parseList(b, fs.EFEHPLMN) }
func parseList(b []byte, id fs.FID) (PLMNList, error) {
	if len(b) == 0 || id == fs.EFFPLMN && len(b) < 12 {
		return PLMNList{}, fs.ErrSize
	}
	v := PLMNList{ID: id, Size: len(b)}
	err := v.layout.scan(b, 3, func(p PLMN, _ AccessTechnology) { v.Entries = append(v.Entries, p) })
	if err != nil {
		return PLMNList{}, err
	}
	return v, nil
}

func (v PLMNList) MarshalBinary() ([]byte, error) {
	minimum := 3
	if v.ID == fs.EFFPLMN {
		minimum = 12
	} else if v.ID != fs.EFEHPLMN {
		return nil, ef.ErrFile
	}
	if len(v.Entries) > fs.MaxFileSize/3 {
		return nil, fs.ErrSize
	}
	b := make([]byte, 0, len(v.Entries)*3)
	for _, p := range v.Entries {
		var err error
		b, err = p.appendTo(b, false)
		if err != nil {
			return nil, err
		}
	}
	return v.layout.render(b, 3, v.Size, minimum)
}

// Selector is a priority-ordered EF_PLMNwAcT, EF_OPLMNwAcT or
// EF_HPLMNwAcT (§§4.2.5, 4.2.53–54).
type Selector struct {
	ID      fs.FID
	Entries []PLMNwAcT
	Size    int `diff:"-"`
	layout  layout
}

func (v Selector) Format() ef.Format { return ef.Transparent(v.ID, 5) }

// SemanticDiff compares ordered networks and effective access modes. It
// ignores unused slots and equivalent submode encodings.
func (v Selector) SemanticDiff(other Selector) []ef.Difference { return ef.Diff(v, other) }

// ParsePLMNwAcT reads the user-controlled selector in priority order (3GPP
// TS 31.102 V19.6.0 §4.2.5).
func ParsePLMNwAcT(b []byte) (Selector, error) { return parseSelector(b, fs.EFPLMNwAcT) }

// ParseOPLMNwAcT reads the operator-controlled selector in priority order
// (3GPP TS 31.102 V19.6.0 §4.2.53).
func ParseOPLMNwAcT(b []byte) (Selector, error) { return parseSelector(b, fs.EFOPLMNwAcT) }

// ParseHPLMNwAcT reads the home network selector in priority order (3GPP TS
// 31.102 V19.6.0 §4.2.54).
func ParseHPLMNwAcT(b []byte) (Selector, error) { return parseSelector(b, fs.EFHPLMNwAcT) }

func parseSelector(b []byte, id fs.FID) (Selector, error) {
	if len(b) == 0 || id != fs.EFHPLMNwAcT && len(b) < 40 {
		return Selector{}, fs.ErrSize
	}
	s := Selector{ID: id, Size: len(b)}
	err := s.layout.scan(b, 5, func(p PLMN, a AccessTechnology) { s.Entries = append(s.Entries, PLMNwAcT{p, a}) })
	if err != nil {
		return Selector{}, err
	}
	return s, nil
}

func (v Selector) MarshalBinary() ([]byte, error) {
	minimum := 40
	switch v.ID {
	case fs.EFHPLMNwAcT:
		minimum = 5
	case fs.EFPLMNwAcT, fs.EFOPLMNwAcT:
	default:
		return nil, ef.ErrFile
	}
	b, err := MarshalAccessList(v.Entries)
	if err != nil {
		return nil, err
	}
	return v.layout.render(b, 5, v.Size, minimum)
}
