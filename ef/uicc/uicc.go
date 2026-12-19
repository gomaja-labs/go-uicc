// Package uicc decodes MF files per ETSI TS 102 221 V18.4.0 §13.
package uicc

import (
	"strings"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
)

// ICCID is a 19-digit PAN with a final check digit (ITU-T E.118
// (09/2025) §6, TS 102 221 V18.4.0 §13.2).
type ICCID struct{ Digits string }

func (ICCID) Format() ef.Format { return ef.Transparent(fs.EFICCID, 0) }

// Luhn checks the decimal check digit included in digits.
func Luhn(digits string) bool {
	if len(digits) < 2 {
		return false
	}
	sum := 0
	for i := len(digits) - 1; i >= 0; i-- {
		n := int(digits[i] - '0')
		if n > 9 {
			return false
		}
		if (len(digits)-i)%2 == 0 {
			n *= 2
			if n >= 10 {
				n -= 9
			}
		}
		sum = (sum + n) % 10
	}
	return sum == 0
}

func (i ICCID) valid() bool {
	return len(i.Digits) == 19 && strings.HasPrefix(i.Digits, "89") && Luhn(i.Digits)
}

// ParseICCID reads the ten-octet EF_ICCID and checks its Luhn digit (ETSI
// TS 102 221 V18.4.0 §13.2).
func ParseICCID(b []byte) (ICCID, error) {
	if len(b) != 10 {
		return ICCID{}, fs.ErrSize
	}
	s, err := ef.DecodeBCD(b, false)
	v := ICCID{s}
	if err != nil || !v.valid() {
		return ICCID{}, ef.ErrInvalid
	}
	return v, nil
}

func (i ICCID) MarshalBinary() ([]byte, error) {
	if !i.valid() {
		return nil, ef.ErrInvalid
	}
	return ef.EncodeBCD(i.Digits, false)
}

// DIR is one application template record (§13.1 table 13.2).
type DIR struct {
	AID   aid.AID
	Label *ef.Alpha
	Extra []bertlv.TLV
	Size  int `diff:"-"`
}

func (DIR) Format() ef.Format { return ef.Record(fs.EFDIR) }

// ParseDIR reads one EF_DIR application template including trailing padding
// (ETSI TS 102 221 V18.4.0 §13.1).
func ParseDIR(b []byte) (DIR, error) {
	if len(b) > 255 {
		return DIR{}, fs.ErrSize
	}
	objects, n, err := bertlv.ParsePadded(b)
	if err != nil || len(objects) != 1 || objects[0].Tag != 0x61 || n > 129 {
		return DIR{}, ef.ErrInvalid
	}
	fields := objects[0].Children
	if len(fields) == 0 || fields[0].Tag != 0x4f {
		return DIR{}, ef.ErrInvalid
	}
	a, err := aid.Parse(fields[0].Value)
	if err != nil {
		return DIR{}, err
	}
	d := DIR{AID: a, Size: len(b)}
	for i, x := range fields[1:] {
		switch x.Tag {
		case 0x4f:
			return DIR{}, ef.ErrInvalid
		case 0x50:
			if i != 0 {
				return DIR{}, ef.ErrInvalid
			}
			label, e := ef.DecodeAlpha(x.Value)
			if e != nil {
				return DIR{}, e
			}
			d.Label = &label
		default:
			d.Extra = append(d.Extra, x)
		}
	}
	return d, nil
}

func (d DIR) MarshalBinary() ([]byte, error) {
	a, err := d.AID.MarshalBinary()
	if err != nil {
		return nil, err
	}
	obj := bertlv.TLV{Tag: 0x61, Children: []bertlv.TLV{{Tag: 0x4f, Value: a}}}
	if d.Label != nil {
		label, e := d.Label.MarshalBinary()
		if e != nil {
			return nil, e
		}
		obj.Children = append(obj.Children, bertlv.TLV{Tag: 0x50, Value: label})
	}
	for _, o := range d.Extra {
		if o.Tag == 0x4f || o.Tag == 0x50 {
			return nil, ef.ErrInvalid
		}
		obj.Children = append(obj.Children, o)
	}
	b, err := obj.MarshalBinary()
	if err != nil {
		return nil, err
	}
	if len(b) > 129 || d.Size > 255 {
		return nil, fs.ErrSize
	}
	return ef.Pad(b, d.Size)
}

// PL stores language codes in preference order (§13.3).
type PL struct {
	Languages []string
	Size      int `diff:"-"`
}

func (PL) Format() ef.Format { return ef.Transparent(fs.EFPL, 2) }

func language(s string) bool {
	if len(s) != 2 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

// ParsePL reads EF_PL in decreasing order of language preference (ETSI TS
// 102 221 V18.4.0 §13.3).
func ParsePL(b []byte) (PL, error) {
	if len(b) == 0 || len(b)%2 != 0 || len(b) > fs.MaxFileSize {
		return PL{}, fs.ErrSize
	}
	p := PL{Size: len(b)}
	for len(b) > 0 {
		if b[0] == 255 && ef.AllFF(b) {
			break
		}
		if !language(string(b[:2])) {
			return PL{}, ef.ErrInvalid
		}
		p.Languages = append(p.Languages, string(b[:2]))
		b = b[2:]
	}
	return p, nil
}

func (p PL) MarshalBinary() ([]byte, error) {
	if p.Size%2 != 0 || p.Size == 0 && len(p.Languages) == 0 || len(p.Languages) > fs.MaxFileSize/2 {
		return nil, fs.ErrSize
	}
	b := make([]byte, 0, len(p.Languages)*2)
	for _, s := range p.Languages {
		if !language(s) {
			return nil, ef.ErrInvalid
		}
		b = append(b, s...)
	}
	return ef.Pad(b, p.Size)
}

// ARR represents an access-rule record (§§9.2.7 and 13.4). Objects
// retains the access modes and associated security conditions in order.
type ARR struct {
	Objects []bertlv.TLV
	Size    int `diff:"-"`
}

func (ARR) Format() ef.Format { return ef.Record(fs.EFARR) }

// ParseARR reads one expanded access rule from EF_ARR (ETSI TS 102 221
// V18.4.0 §13.4).
func ParseARR(b []byte) (ARR, error) {
	if len(b) > 255 {
		return ARR{}, fs.ErrSize
	}
	objects, _, err := bertlv.ParsePadded(b)
	if err != nil {
		return ARR{}, err
	}
	if err = fcp.ValidateRules(objects); err != nil {
		return ARR{}, err
	}
	return ARR{Objects: objects, Size: len(b)}, nil
}

func (v ARR) MarshalBinary() ([]byte, error) {
	if err := fcp.ValidateRules(v.Objects); err != nil {
		return nil, err
	}
	b, err := bertlv.Marshal(v.Objects)
	if err != nil {
		return nil, err
	}
	if len(b) > 255 || v.Size > 255 {
		return nil, fs.ErrSize
	}
	return ef.Pad(b, v.Size)
}

// Decode dispatches by FID in the master file.
func Decode(id fs.FID, b []byte) (ef.File, error) {
	switch id {
	case fs.EFICCID:
		return ParseICCID(b)
	case fs.EFDIR:
		return ParseDIR(b)
	case fs.EFPL:
		return ParsePL(b)
	case fs.EFARR:
		return ParseARR(b)
	default:
		return nil, ef.ErrFile
	}
}
