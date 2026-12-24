// Package fcp implements File Control Parameters returned on UICC SELECT
// and STATUS (ETSI TS 102 221 V18.4.0 §§11.1.1.3–11.1.1.4).
package fcp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"

	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/fs"
)

var (
	ErrDescriptor = errors.New("fcp: invalid file descriptor")
	ErrTemplate   = errors.New("fcp: invalid template")
	ErrSecurity   = errors.New("fcp: invalid security attributes")
)

// Structure values are the descriptor bits in table 11.5.
type Structure byte

const (
	Transparent Structure = 1
	LinearFixed Structure = 2
	Cyclic      Structure = 6
	DF          Structure = 0x38
	BERTLV      Structure = 0x39
)

// FileDescriptor maps tag 82. The data coding byte is retained as received.
type FileDescriptor struct {
	Structure                 Structure
	Shareable, Internal       bool
	DataCoding                byte
	RecordLength, RecordCount int
}

// IsRecord reports whether the file has linear fixed or cyclic records.
func (d FileDescriptor) IsRecord() bool { return d.Structure == LinearFixed || d.Structure == Cyclic }
func (d FileDescriptor) validate() error {
	if d.IsRecord() {
		// The descriptor field allows 00FF. TS 102 221 V18.4.0
		// §§8.2.2.2–3 further restrict cyclic records to 254 bytes.
		maxLength := 255
		if d.Structure == Cyclic {
			maxLength = 254
		}
		if d.RecordLength < 1 || d.RecordLength > maxLength || d.RecordCount < 1 || d.RecordCount > 254 {
			return ErrDescriptor
		}
		return nil
	}
	if d.RecordLength != 0 || d.RecordCount != 0 {
		return ErrDescriptor
	}
	switch d.Structure {
	case DF, BERTLV:
		if d.Internal {
			return ErrDescriptor
		}
	case Transparent:
	default:
		return ErrDescriptor
	}
	return nil
}

// ParseDescriptor validates the 2- and 5-octet formats of §11.1.1.4.3.
func ParseDescriptor(v []byte) (FileDescriptor, error) {
	if len(v) != 2 && len(v) != 5 {
		return FileDescriptor{}, ErrDescriptor
	}
	d := FileDescriptor{Shareable: v[0]&0x40 != 0, DataCoding: v[1], Structure: Structure(v[0] & 0xbf)}
	if d.Structure != DF && d.Structure != BERTLV {
		d.Internal = d.Structure&8 != 0
		d.Structure &^= 8
	}
	if d.IsRecord() != (len(v) == 5) {
		return FileDescriptor{}, ErrDescriptor
	}
	if d.IsRecord() {
		d.RecordLength = int(binary.BigEndian.Uint16(v[2:]))
		d.RecordCount = int(v[4])
	}
	return d, d.validate()
}

func (d FileDescriptor) MarshalBinary() ([]byte, error) {
	if err := d.validate(); err != nil {
		return nil, err
	}
	v := []byte{byte(d.Structure), d.DataCoding}
	if d.Shareable {
		v[0] |= 0x40
	}
	if d.Internal {
		v[0] |= 8
	}
	if d.IsRecord() {
		v = append(v, 0, byte(d.RecordLength), byte(d.RecordCount))
	}
	return v, nil
}

// Lifecycle is the raw life cycle status integer (table 11.7b).
type Lifecycle byte

const (
	NoInformation  Lifecycle = 0
	Creation       Lifecycle = 1
	Initialization Lifecycle = 3
	Deactivated    Lifecycle = 4
	Activated      Lifecycle = 5
	Terminated     Lifecycle = 12
)

// Active recognizes both activated operational states in ETSI TS 102 221
// V18.4.0 table 11.7b.
func (l Lifecycle) Active() bool { return l == 5 || l == 7 }
func (l Lifecycle) Valid() bool  { return l != 2 && (l < 8 || l >= 12) }

// Reference identifies an EF_ARR record, or one record per security
// environment, as specified in §11.1.1.4.7.3.
type Reference struct {
	FID          fs.FID
	Record       byte
	Environments map[byte]byte
}

// ARR decodes security attributes in referenced format (ETSI TS 102 221
// V18.4.0 §11.1.1.4.7.3).
func (t Template) ARR() (Reference, error) {
	b := t.SecurityAttributes.Value
	if t.SecurityAttributes.Tag != 0x8B || len(b) < 3 || len(b) > 3 && len(b)%2 != 0 {
		return Reference{}, ErrSecurity
	}
	r := Reference{FID: fs.FID(binary.BigEndian.Uint16(b))}
	// TS 102 221 V18.4.0 §§8.3, 9.2.7 require an EF, never MF or the active ADF.
	if !r.FID.Valid() || r.FID == fs.MF || r.FID == fs.ADF {
		return Reference{}, ErrSecurity
	}
	if len(b) == 3 {
		r.Record = b[2]
		if r.Record == 0 || r.Record == 255 {
			return Reference{}, ErrSecurity
		}
	} else {
		r.Environments = make(map[byte]byte)
		for i := 2; i < len(b); i += 2 {
			if b[i+1] == 0 || b[i+1] == 255 || r.Environments[b[i]] != 0 {
				return Reference{}, ErrSecurity
			}
			r.Environments[b[i]] = b[i+1]
		}
	}
	return r, nil
}

// ValidateRules checks the expanded AM/SC framing from §§9.2.2–4,
// 9.2.6. Unknown condition objects are retained for the application.
func ValidateRules(objects []bertlv.TLV) error {
	seen := make(map[string]bool)
	haveCondition := false
	// Match the BER decoder's default budget for caller-built objects,
	// which may share subtrees or even contain a cycle.
	remaining := 65536
	for _, o := range objects {
		if o.Tag >= 0x80 && o.Tag <= 0x8f {
			n := max(1, bits.OnesCount8(byte(o.Tag)&15))
			key := string([]byte{byte(o.Tag)}) + string(o.Value)
			if len(o.Value) != n || seen[key] || len(seen) > 0 && !haveCondition {
				return ErrSecurity
			}
			seen[key] = true
			haveCondition = false
			continue
		}
		if len(seen) == 0 || !validCondition(o, 1, &remaining) {
			return ErrSecurity
		}
		haveCondition = true
	}
	if !haveCondition {
		return ErrSecurity
	}
	return nil
}

// ETSI TS 102 221 V18.4.0 §9.2.4 requires at least two conditions in
// each logical group. Other templates (e.g. A4) have their own grammar.
func validCondition(o bertlv.TLV, depth int, remaining *int) bool {
	if depth > 32 || *remaining == 0 {
		return false
	}
	*remaining--
	switch o.Tag {
	case 0x90, 0x97: // ALWAYS, NEVER
		return len(o.Value) == 0 && len(o.Children) == 0
	case 0xa0, 0xaf: // OR, AND
		if len(o.Children) < 2 || len(o.Value) != 0 {
			return false
		}
		for _, c := range o.Children {
			if !validCondition(c, depth+1, remaining) {
				return false
			}
		}
	}
	return true
}

func (t Template) security() error {
	s := t.SecurityAttributes
	switch s.Tag {
	case 0x8b:
		_, err := t.ARR()
		return err
	case 0x8c:
		// One SC byte for each set bit except b8 (§9.2.5).
		var seen [256]bool
		if len(s.Value) == 0 {
			return ErrSecurity
		}
		for b := s.Value; len(b) > 0; {
			n := 1 + bits.OnesCount8(b[0]&127)
			if n < 2 || n > len(b) || seen[b[0]] {
				return ErrSecurity
			}
			seen[b[0]] = true
			b = b[n:]
		}
		return nil
	case 0xab:
		return ValidateRules(s.Children)
	default:
		return fmt.Errorf("%w: tag %X", ErrSecurity, s.Tag)
	}
}

// PIN describes a key reference in the PIN status template. Enabled
// reflects the status bit. Usage is nil for a missing or empty qualifier.
// The usage mask for PIN verification is 08 (table 9.4).
type PIN struct {
	Reference byte
	Enabled   bool
	Usage     *byte
}

// PINs joins the MSB-first status bitmap with the following key references
// (ETSI TS 102 221 V18.4.0 §§9.5.2, 11.1.1.4.10). The universal PIN
// requires a usage qualifier. The raw C6 bytes remain in PINStatus.
func (t Template) PINs() ([]PIN, error) {
	if len(t.PINStatus) > 255 {
		return nil, ErrTemplate
	}
	fields, err := bertlv.Parse(t.PINStatus)
	if err != nil || len(fields) < 2 || fields[0].Tag != 0x90 || len(fields[0].Value) == 0 {
		return nil, ErrTemplate
	}
	bitmap := fields[0].Value
	var seen [256]bool
	var pins []PIN
	for fields = fields[1:]; len(fields) > 0; fields = fields[1:] {
		index := len(pins)
		if index/8 >= len(bitmap) {
			return nil, ErrTemplate
		}
		p := PIN{Enabled: bitmap[index/8]&(0x80>>(index%8)) != 0}
		hasUsage := fields[0].Tag == 0x95
		if hasUsage {
			if len(fields) < 2 || len(fields[0].Value) > 1 {
				return nil, ErrTemplate
			}
			if len(fields[0].Value) == 1 {
				p.Usage = new(fields[0].Value[0])
			}
			fields = fields[1:]
		}
		if fields[0].Tag != 0x83 || len(fields[0].Value) != 1 {
			return nil, ErrTemplate
		}
		p.Reference = fields[0].Value[0]
		// TS 102 221 V18.4.0 table 9.3 and §§3.4, 11.1.1.4.10. Each
		// reference identifies a different PIN; RFU codes are not rejected.
		if seen[p.Reference] || p.Reference&0x7f == 0 {
			return nil, ErrTemplate
		}
		seen[p.Reference] = true
		if p.Reference == 0x11 && !hasUsage {
			return nil, ErrTemplate
		}
		pins = append(pins, p)
	}
	return pins, nil
}
