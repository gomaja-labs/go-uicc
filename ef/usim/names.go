package usim

import (
	"encoding"
	"encoding/binary"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
)

// NetworkName is the contents of the Network Name IE in TS 24.008
// V19.5.0 §10.5.3.5a. The spare-bit count applies only to GSM.
type NetworkName struct {
	Text       string
	UCS2       bool `diff:"-"`
	AddCountry bool
}

func parseName(b []byte) (NetworkName, error) {
	if len(b) == 0 || b[0]&0x80 == 0 {
		return NetworkName{}, ef.ErrInvalid
	}
	v := NetworkName{AddCountry: b[0]&8 != 0}
	var err error
	switch b[0] & 0x70 {
	case 0:
		v.Text, err = ef.UnpackGSM(b[1:], b[0]&7)
	case 0x10:
		v.UCS2 = true
		v.Text, err = ef.DecodeUCS2(b[1:])
	default:
		return NetworkName{}, ef.ErrInvalid
	}
	return v, err
}

func (v NetworkName) MarshalBinary() ([]byte, error) {
	header := byte(0x80)
	if v.AddCountry {
		header |= 8
	}
	var b []byte
	var err error
	if v.UCS2 {
		header |= 0x10
		b, err = ef.EncodeUCS2(v.Text)
	} else {
		var spare byte
		b, spare, err = ef.PackGSM(v.Text)
		header |= spare
	}
	if err != nil {
		return nil, err
	}
	return append([]byte{header}, b...), nil
}

// PNN is one PLMN Network Name record (TS 31.102 V19.6.0 §4.2.58).
type PNN struct {
	Full       NetworkName
	Short      *NetworkName
	Additional *ef.Alpha
	Size       int `diff:"-"`
}

func (PNN) Format() ef.Format { return ef.Record(fs.EFPNN) }

// ParsePNN reads one network name record from EF_PNN (3GPP TS 31.102
// V19.6.0 §4.2.58).
func ParsePNN(b []byte) (PNN, error) {
	if len(b) < 3 || len(b) > 255 {
		return PNN{}, fs.ErrSize
	}
	v := PNN{Size: len(b)}
	// PNN uses one-octet IE lengths, including for lengths above 127.
	for _, tag := range []byte{0x43, 0x45, 0x80} {
		if len(b) == 0 || b[0] != tag {
			if tag == 0x43 {
				return PNN{}, ef.ErrInvalid
			}
			continue
		}
		if len(b) < 2 || int(b[1]) > len(b)-2 {
			return PNN{}, ef.ErrInvalid
		}
		field := b[2 : 2+int(b[1])]
		b = b[2+len(field):]
		if tag == 0x80 {
			a, err := ef.DecodeAlpha(field)
			if err != nil || a.Encoding == ef.GSM {
				return PNN{}, ef.ErrInvalid
			}
			v.Additional = &a
		} else {
			name, err := parseName(field)
			if err != nil {
				return PNN{}, err
			}
			if tag == 0x43 {
				v.Full = name
			} else {
				v.Short = &name
			}
		}
	}
	if !ef.AllFF(b) {
		return PNN{}, ef.ErrInvalid
	}
	return v, nil
}

func (v PNN) MarshalBinary() ([]byte, error) {
	var b []byte
	add := func(tag byte, field encoding.BinaryMarshaler) error {
		raw, err := field.MarshalBinary()
		if err != nil {
			return err
		}
		if len(raw) > 253-len(b) {
			return fs.ErrSize
		}
		b = append(b, tag, byte(len(raw)))
		b = append(b, raw...)
		return nil
	}
	if err := add(0x43, v.Full); err != nil {
		return nil, err
	}
	if v.Short != nil {
		if err := add(0x45, v.Short); err != nil {
			return nil, err
		}
	}
	if v.Additional != nil {
		if v.Additional.Encoding == ef.GSM {
			return nil, ef.ErrInvalid
		}
		if err := add(0x80, v.Additional); err != nil {
			return nil, err
		}
	}
	if v.Size > 255 {
		return nil, fs.ErrSize
	}
	return ef.Pad(b, v.Size)
}

// OPL maps a PLMN pattern and inclusive LAC/TAC range to an EF_PNN
// record. D is a single-digit wildcard (§4.2.59).
type OPL struct {
	Network    PLMN
	Start, End uint16
	PNNRecord  byte
	Size       int `diff:"-"`
}

func (OPL) Format() ef.Format { return ef.Record(fs.EFOPL) }

// Matches checks the PLMN pattern and inclusive LAC or TAC interval. The
// pattern and the PLMN must use the same MNC length.
func (v OPL) Matches(p PLMN, area uint16) bool {
	if area < v.Start || area > v.End {
		return false
	}
	if _, err := p.MarshalBinary(); err != nil {
		return false
	}
	s, pattern := p.String(), v.Network.String()
	if len(pattern) != len(s) {
		return false
	}
	for i := range s {
		if pattern[i] != 'D' && s[i] != pattern[i] {
			return false
		}
	}
	return true
}

// ParseOPL reads one operator name mapping from EF_OPL (3GPP TS 31.102
// V19.6.0 §4.2.59).
func ParseOPL(b []byte) (OPL, error) {
	if len(b) < 8 || len(b) > 255 {
		return OPL{}, fs.ErrSize
	}
	p, err := parseNetwork(b[:3], true)
	if err != nil || !ef.AllFF(b[8:]) {
		return OPL{}, ef.ErrInvalid
	}
	v := OPL{p, binary.BigEndian.Uint16(b[3:]), binary.BigEndian.Uint16(b[5:]), b[7], len(b)}
	if v.Start > v.End || v.PNNRecord == 255 {
		return OPL{}, ef.ErrInvalid
	}
	return v, nil
}

func (v OPL) MarshalBinary() ([]byte, error) {
	b, err := v.Network.encode(true)
	if err != nil || v.Start > v.End || v.PNNRecord == 255 || v.Size > 255 {
		return nil, ef.ErrInvalid
	}
	b = binary.BigEndian.AppendUint16(b, v.Start)
	b = binary.BigEndian.AppendUint16(b, v.End)
	return ef.Pad(append(b, v.PNNRecord), v.Size)
}
