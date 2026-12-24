package fcp

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/fs"
)

// Template represents one complete FCP (tag 62). SecurityAttributes
// holds one 8B, 8C or AB object. NoSFI distinguishes an empty tag 88
// from an absent tag. Extra retains extension objects in wire order.
type Template struct {
	FileDescriptor
	FID                fs.FID
	DFName             []byte
	Proprietary        []bertlv.TLV
	Lifecycle          Lifecycle
	SecurityAttributes bertlv.TLV
	PINStatus          []byte
	FileSize           int
	TotalFileSize      *int
	SFI                fs.SFI
	NoSFI              bool
	Extra              []bertlv.TLV
}

// EffectiveSFI applies §11.1.1.4.8. A result of zero disables SFI addressing.
func (t Template) EffectiveSFI() fs.SFI {
	if t.NoSFI || t.Structure == DF {
		return 0
	}
	s := t.SFI
	if s == 0 {
		s = fs.SFI(t.FID & 31)
	}
	if !s.Valid() {
		return 0
	}
	return s
}

// ContentSize returns the size of one unit of EF I/O. It can be used
// with file geometry alone, without fabricating a full SELECT response.
func (t Template) ContentSize() (int, error) {
	if err := t.FileDescriptor.validate(); err != nil {
		return 0, err
	}
	if t.IsRecord() {
		if t.FileSize != t.RecordLength*t.RecordCount {
			return 0, fs.ErrSize
		}
		return t.RecordLength, nil
	}
	if t.Structure != Transparent || t.FileSize < 0 || t.FileSize > fs.MaxFileSize {
		return 0, fs.ErrSize
	}
	return t.FileSize, nil
}

func size(v []byte) (int, error) {
	// TS 102 221 V18.4.0 §§11.1.1.4.1–2 specify a minimum width.
	// Leading zeros do not increase the value or the local integer limit.
	for len(v) > 4 && v[0] == 0 {
		v = v[1:]
	}
	if len(v) < 2 || len(v) > 4 {
		return 0, fs.ErrSize
	}
	var n uint32
	for _, b := range v {
		n = n<<8 | uint32(b)
	}
	if n > math.MaxInt32 {
		return 0, fs.ErrSize
	}
	return int(n), nil
}

func sizeBytes(n int) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(n))
	for len(b) > 2 && b[0] == 0 {
		b = b[1:]
	}
	return b
}

// Positions in tables 11.3 and 11.4. The three security formats occupy
// one slot. New objects can only be appended to the response.
func position(tag bertlv.Tag) int {
	switch tag {
	case 0x82:
		return 1
	case 0x83:
		return 2
	case 0x84:
		return 3
	case 0xA5:
		return 4
	case 0x8A:
		return 5
	case 0x8B, 0x8C, 0xAB:
		return 6
	case 0xC6:
		return 7
	case 0x80:
		return 8
	case 0x81:
		return 9
	case 0x88:
		return 10
	default:
		return 11
	}
}

// TS 102 221 V18.4.0 §11.1.1.3.0 permits one or two length octets
// after tag 62. The longest definite length in that space is 81 FF.
const maxFCPValue = 255

// Parse decodes a complete UICC template, rejecting missing mandatory
// objects, duplicate standard fields and inconsistent record geometry.
func Parse(b []byte) (Template, error) {
	if len(b) > maxFCPValue+3 {
		return Template{}, ErrTemplate
	}
	obj, err := bertlv.ParseOne(b)
	if err != nil {
		return Template{}, fmt.Errorf("fcp: %w", err)
	}
	if obj.Tag != 0x62 {
		return Template{}, ErrTemplate
	}
	var t Template
	var last int
	var lifecycle, fileSize bool
	for _, o := range obj.Children {
		pos := position(o.Tag)
		if pos < last || pos == last && pos != 11 {
			return Template{}, fmt.Errorf("%w: unexpected tag %X", ErrTemplate, o.Tag)
		}
		last = pos
		v := o.Value
		switch o.Tag {
		case 0x82:
			t.FileDescriptor, err = ParseDescriptor(v)
		case 0x83:
			if len(v) != 2 {
				return Template{}, ErrTemplate
			}
			t.FID = fs.FID(binary.BigEndian.Uint16(v))
			if !t.FID.Valid() {
				return Template{}, ErrTemplate
			}
		case 0x84:
			if len(v) == 0 || len(v) > 16 {
				return Template{}, ErrTemplate
			}
			t.DFName = v
		case 0xA5:
			t.Proprietary = o.Children
			if t.Proprietary == nil {
				t.Proprietary = []bertlv.TLV{}
			}
		case 0x8A:
			if len(v) != 1 {
				return Template{}, ErrTemplate
			}
			lifecycle = true
			t.Lifecycle = Lifecycle(v[0])
		case 0x8B, 0x8C, 0xAB:
			t.SecurityAttributes = o
		case 0xC6:
			t.PINStatus = v
		case 0x80:
			fileSize = true
			t.FileSize, err = size(v)
		case 0x81:
			var total int
			total, err = size(v)
			t.TotalFileSize = &total
		case 0x88:
			if len(v) == 0 {
				t.NoSFI = true
			} else if len(v) == 1 && v[0]&7 == 0 && fs.SFI(v[0]>>3).Valid() {
				t.SFI = fs.SFI(v[0] >> 3)
			} else {
				return Template{}, ErrTemplate
			}
		default:
			t.Extra = append(t.Extra, o)
		}
		if err != nil {
			return Template{}, err
		}
	}
	if !lifecycle || fileSize == (t.Structure == DF) {
		return Template{}, ErrTemplate
	}
	if err = t.Validate(); err != nil {
		return Template{}, err
	}
	return t, nil
}

// ETSI TS 102 221 V18.4.0 §11.1.1.4.6.0 C1–C9 and §§11.1.1.4.6.1–12.
// Repeated objects form one group per tag, including private extensions.
func (t Template) validProprietary() bool {
	var memory, details, reserved, commands bool
	seen := make(map[bertlv.Tag]bool)
	var previous bertlv.Tag
	adf := t.Structure == DF && t.FID != fs.MF && len(t.DFName) > 0
	for _, o := range t.Proprietary {
		if o.Tag != previous && seen[o.Tag] {
			return false
		}
		seen[o.Tag] = true
		previous = o.Tag
		switch o.Tag {
		case 0x80:
			if len(o.Value) != 1 {
				return false
			}
		case 0x81:
			if !adf || len(o.Value) != 3 {
				return false
			}
		case 0x82:
			if !adf || len(o.Value) != 1 || o.Value[0] < 0x0A {
				return false
			}
		case 0x83:
			if t.Structure != DF && t.Structure != BERTLV || len(o.Value) < 2 {
				return false
			}
			memory = true
		case 0x84:
			if t.Structure != BERTLV || len(o.Value) == 0 {
				return false
			}
			details = true
		case 0x85, 0x86:
			if t.Structure != BERTLV || len(o.Value) < 2 {
				return false
			}
			if o.Tag == 0x85 {
				reserved = true
			}
		case 0x87:
			if t.Structure != DF || len(o.Value) == 0 {
				return false
			}
			commands = true
		case 0x88, 0x89, 0x8A, 0x8B:
			if t.FID != fs.MF || len(o.Value) != 1 || o.Tag == 0x89 && o.Value[0] != 1 {
				return false
			}
		}
	}
	switch {
	case t.FID == fs.MF:
		return commands && t.Proprietary[0].Tag == 0x80 && len(t.Proprietary[0].Value) == 1
	case t.Structure == BERTLV:
		return memory && details && reserved
	}
	return true
}

// Validate checks table-level constraints. Proprietary extension payloads
// remain the responsibility of their respective application.
func (t Template) Validate() error {
	if err := t.FileDescriptor.validate(); err != nil {
		return err
	}
	if !t.Lifecycle.Valid() || t.FileSize < 0 || t.FileSize > math.MaxInt32 {
		return ErrTemplate
	}
	if t.TotalFileSize != nil && (*t.TotalFileSize < t.FileSize || *t.TotalFileSize > math.MaxInt32) {
		return fs.ErrSize
	}
	if t.Structure == DF {
		if t.FileSize != 0 || t.SFI != 0 || t.NoSFI || len(t.PINStatus) == 0 || len(t.DFName) > 16 {
			return ErrTemplate
		}
		if _, err := t.PINs(); err != nil {
			return err
		}
		if (t.FID == fs.ADF && len(t.DFName) == 0) || !t.FID.Valid() && (t.FID != 0 || len(t.DFName) == 0) {
			return ErrTemplate
		}
	} else {
		if !t.FID.Valid() || t.FID == fs.MF || t.FID == fs.ADF || len(t.DFName) != 0 || t.PINStatus != nil {
			return ErrTemplate
		}
		if t.SFI != 0 && (!t.SFI.Valid() || t.NoSFI) {
			return ErrTemplate
		}
		if t.IsRecord() && t.FileSize != t.RecordLength*t.RecordCount {
			return fs.ErrSize
		}
	}
	if !t.validProprietary() {
		return ErrTemplate
	}
	for _, o := range t.Extra {
		if position(o.Tag) != 11 {
			return ErrTemplate
		}
	}
	return t.security()
}

// MarshalBinary produces the order mandated by §11.1.1.3.0.
func (t Template) MarshalBinary() ([]byte, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	d, err := t.FileDescriptor.MarshalBinary()
	if err != nil {
		return nil, err
	}
	// At most ten standard slots precede the extension objects.
	children := make([]bertlv.TLV, 0, 10)
	children = append(children, bertlv.TLV{Tag: 0x82, Value: d})
	add := func(tag bertlv.Tag, b []byte) { children = append(children, bertlv.TLV{Tag: tag, Value: b}) }
	if t.FID != 0 {
		add(0x83, binary.BigEndian.AppendUint16(nil, uint16(t.FID)))
	}
	if len(t.DFName) > 0 {
		add(0x84, t.DFName)
	}
	if t.Proprietary != nil {
		children = append(children, bertlv.TLV{Tag: 0xA5, Children: t.Proprietary})
	}
	add(0x8A, []byte{byte(t.Lifecycle)})
	children = append(children, t.SecurityAttributes)
	if t.Structure == DF {
		add(0xC6, t.PINStatus)
	} else {
		add(0x80, sizeBytes(t.FileSize))
	}
	if t.TotalFileSize != nil {
		add(0x81, sizeBytes(*t.TotalFileSize))
	}
	if t.NoSFI {
		add(0x88, nil)
	} else if t.SFI != 0 {
		add(0x88, []byte{byte(t.SFI) << 3})
	}
	root := bertlv.TLV{Tag: 0x62, Children: append(children, t.Extra...)}
	return bertlv.MarshalWithLimits([]bertlv.TLV{root}, bertlv.Limits{MaxValueLength: maxFCPValue, MaxTotalBytes: maxFCPValue + 3})
}
