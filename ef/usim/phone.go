package usim

import (
	"strings"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
)

// Address is the TON/NPI octet and the digit string. For a TP
// destination whose TON is 5, Value is a GSM alphanumeric address.
type Address struct {
	TONNPI byte
	Value  string
}

// TP address lengths count useful semi-octets (TS 23.040 V19.0.0
// §9.1.2.5). RP and phone book lengths count octets including the TON/NPI
// (TS 24.011 V19.0.0 §8.2.5.2, TS 31.102 V19.6.0 §4.4.2.3).
func parseAddress(b []byte, tp bool) (*Address, error) {
	if len(b) != 12 || b[1]&128 == 0 {
		return nil, ef.ErrInvalid
	}
	n := int(b[0]) - 1
	if tp {
		n = (int(b[0]) + 1) / 2
	}
	if n < 1 || n > 10 || !ef.AllFF(b[2+n:]) {
		return nil, ef.ErrInvalid
	}
	var s string
	var err error
	if tp && b[1]&0x70 == 0x50 {
		bits := int(b[0]) * 4
		spare := 8*n - bits/7*7
		if spare > 7 || bits/7*7 <= bits-4 {
			return nil, ef.ErrInvalid
		}
		s, err = ef.UnpackGSM(b[2:n+2], byte(spare))
	} else {
		s, err = ef.DecodeBCD(b[2:n+2], true)
		if tp && len(s) != int(b[0]) {
			return nil, ef.ErrInvalid
		}
	}
	if err != nil {
		return nil, err
	}
	return &Address{b[1], s}, nil
}

// put writes an address into its twelve-byte, FF-filled record field.
func (a *Address) put(dst []byte, tp bool) error {
	if a == nil {
		return nil
	}
	if a.TONNPI&128 == 0 || a.Value == "" {
		return ef.ErrInvalid
	}
	var b []byte
	var err error
	var length int
	if tp && a.TONNPI&0x70 == 0x50 {
		var spare byte
		b, spare, err = ef.PackGSM(a.Value)
		length = (len(b)*8 - int(spare) + 3) / 4
	} else {
		b, err = ef.EncodeBCD(a.Value, true)
		length = len(b) + 1
		if tp {
			length = len(a.Value)
		}
	}
	if err != nil || len(b) > 10 {
		return ef.ErrInvalid
	}
	dst[0], dst[1] = byte(length), a.TONNPI
	copy(dst[2:], b)
	return nil
}

// MSISDN is one EF_MSISDN record (TS 31.102 V19.6.0 §4.2.26).
// In Number.Value, 'a' denotes the DTMF separator or pause (nibble C)
// and 'b' the single-digit wildcard (D). Nibble E is RFU (table 4.4).
type MSISDN struct {
	Alpha                 ef.Alpha
	Number                *Address
	Capability, Extension *byte // nil means unused (FF), record numbers start at one
	Size                  int   `diff:"-"`
}

func (MSISDN) Format() ef.Format { return ef.Record(fs.EFMSISDN) }

// ParseMSISDN reads one EF_MSISDN record (3GPP TS 31.102 V19.6.0 §4.2.26).
func ParseMSISDN(b []byte) (MSISDN, error) {
	if len(b) < 14 || len(b) > 255 {
		return MSISDN{}, fs.ErrSize
	}
	tail := b[len(b)-14:]
	a, err := ef.DecodeAlpha(b[:len(b)-14])
	if err != nil {
		return MSISDN{}, err
	}
	v := MSISDN{Alpha: a, Size: len(b)}
	// TS 31.102 V19.6.0 §§4.2.26, 4.4.2.3. FF is the unused
	// identifier for both capability and extension records.
	for i, dst := range []**byte{&v.Capability, &v.Extension} {
		id := tail[12+i]
		switch id {
		case 0:
			return MSISDN{}, ef.ErrInvalid
		case 0xff:
			continue
		default:
			*dst = new(id)
		}
	}
	if !ef.AllFF(tail[:12]) {
		v.Number, err = parseAddress(tail[:12], false)
		if err != nil || strings.Contains(v.Number.Value, "c") {
			return MSISDN{}, ef.ErrInvalid
		}
	}
	return v, nil
}

func alphaRecord(alpha ef.Alpha, width, n int) ([]byte, error) {
	b, err := alpha.MarshalBinary()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		n = len(b) + width
	}
	if n > 255 || n < width+len(b) {
		return nil, fs.ErrSize
	}
	return fs.Pad(b, n, 0xff)
}

func (v MSISDN) MarshalBinary() ([]byte, error) { return v.MarshalSize(v.Size) }
func (v MSISDN) MarshalSize(n int) ([]byte, error) {
	if n < v.Size {
		return nil, fs.ErrSize
	}
	if v.Number != nil && strings.Contains(v.Number.Value, "c") {
		return nil, ef.ErrInvalid
	}
	record, err := alphaRecord(v.Alpha, 14, n)
	if err != nil {
		return nil, err
	}
	tail := record[len(record)-14:]
	if err := v.Number.put(tail[:12], false); err != nil {
		return nil, err
	}
	// TS 31.102 V19.6.0 §§4.2.26, 4.4.2.3. Only nil denotes an
	// unused FF reference. An explicit reference must name a record.
	for i, ref := range []*byte{v.Capability, v.Extension} {
		if ref != nil {
			if *ref == 0 || *ref == 0xff {
				return nil, ef.ErrInvalid
			}
			tail[12+i] = *ref
		}
	}
	return record, nil
}

// SMSP is one short message service parameter record (§4.2.27).
// Nil parameters are absent. A present FF is distinct from an absent byte.
type SMSP struct {
	Alpha                      ef.Alpha
	Destination, ServiceCentre *Address
	PID, DCS, Validity         *byte
	Size                       int `diff:"-"`
	receivedDestination        Address
}

func (a *Address) reservedTPPlan() bool {
	return a != nil && a.TONNPI > 0xd0 && a.TONNPI <= 0xdf
}

func (SMSP) Format() ef.Format { return ef.Record(fs.EFSMSP) }

// ParseSMSP reads one EF_SMSP record and its parameter indicators (3GPP TS
// 31.102 V19.6.0 §4.2.27).
func ParseSMSP(b []byte) (SMSP, error) {
	if len(b) < 28 || len(b) > 255 {
		return SMSP{}, fs.ErrSize
	}
	tail := b[len(b)-28:]
	if tail[0]&0xe0 != 0xe0 {
		return SMSP{}, ef.ErrInvalid
	}
	a, err := ef.DecodeAlpha(b[:len(b)-28])
	if err != nil {
		return SMSP{}, err
	}
	v := SMSP{Alpha: a, Size: len(b)}
	for i, dst := range []**Address{&v.Destination, &v.ServiceCentre} {
		box := tail[1+i*12 : 13+i*12]
		if tail[0]&(1<<i) != 0 {
			if !ef.AllFF(box) {
				return SMSP{}, ef.ErrInvalid
			}
			continue
		}
		*dst, err = parseAddress(box, i == 0)
		if err != nil {
			return SMSP{}, err
		}
	}
	// TS 23.040 V19.0.0 §9.1.2.5. Store a received reserved NPI
	// unchanged, but never carry it over to a newly authored address.
	if a := v.Destination; a.reservedTPPlan() {
		v.receivedDestination = *a
	}
	for i, dst := range []**byte{&v.PID, &v.DCS, &v.Validity} {
		octet := tail[25+i]
		if tail[0]&(4<<i) == 0 {
			*dst = new(octet)
		} else if octet != 0xff {
			return SMSP{}, ef.ErrInvalid
		}
	}
	return v, nil
}

func (v SMSP) MarshalBinary() ([]byte, error) { return v.MarshalSize(v.Size) }
func (v SMSP) MarshalSize(n int) ([]byte, error) {
	if n < v.Size {
		return nil, fs.ErrSize
	}
	if a := v.Destination; a.reservedTPPlan() && *a != v.receivedDestination {
		return nil, ef.ErrInvalid
	}
	record, err := alphaRecord(v.Alpha, 28, n)
	if err != nil {
		return nil, err
	}
	tail := record[len(record)-28:]
	for i, a := range []*Address{v.Destination, v.ServiceCentre} {
		if a == nil {
			continue
		}
		if err := a.put(tail[1+i*12:13+i*12], i == 0); err != nil {
			return nil, err
		}
		tail[0] &^= 1 << i
	}
	for i, x := range []*byte{v.PID, v.DCS, v.Validity} {
		if x != nil {
			tail[0] &^= 4 << i
			tail[25+i] = *x
		}
	}
	return record, nil
}
