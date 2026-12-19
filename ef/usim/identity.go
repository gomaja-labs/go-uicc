package usim

import (
	"bytes"
	"encoding/binary"
	"time"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
)

// IMSI holds the decimal digits, without the length or identity/parity
// nibble (TS 31.102 V19.6.0 §4.2.2, TS 24.008 V19.5.0 §10.5.1.4).
type IMSI struct{ Digits string }

func (IMSI) Format() ef.Format { return ef.Transparent(fs.EFIMSI, 0) }

// ParseIMSI reads the complete EF_IMSI, preserving leading zeroes (3GPP TS
// 31.102 V19.6.0 §4.2.2).
func ParseIMSI(b []byte) (IMSI, error) {
	if len(b) != 9 {
		return IMSI{}, fs.ErrSize
	}
	n := int(b[0])
	if n < 3 || n > 8 || !ef.AllFF(b[n+1:]) || b[1]&7 != 1 {
		return IMSI{}, ef.ErrInvalid
	}
	s, err := ef.DecodeBCD(b[1:n+1], false)
	if err != nil || len(s) < 6 || int(b[1]>>3&1) != (len(s)-1)%2 {
		return IMSI{}, ef.ErrInvalid
	}
	return IMSI{s[1:]}, nil
}

func (v IMSI) MarshalBinary() ([]byte, error) {
	if len(v.Digits) < 5 || len(v.Digits) > 15 {
		return nil, ef.ErrInvalid
	}
	prefix := "1"
	if len(v.Digits)%2 == 1 {
		prefix = "9"
	}
	d, err := ef.EncodeBCD(prefix+v.Digits, false)
	if err != nil {
		return nil, err
	}
	return fs.Pad(append([]byte{byte(len(d))}, d...), 9, 255)
}

// HomePLMN uses EF_AD to avoid guessing the MNC length.
func (v IMSI) HomePLMN(ad AD) (PLMN, error) {
	n := int(ad.MNCLength)
	if n != 2 && n != 3 || len(v.Digits) < 3+n {
		return PLMN{}, ef.ErrInvalid
	}
	if _, err := v.MarshalBinary(); err != nil {
		return PLMN{}, err
	}
	return PLMN{v.Digits[:3], v.Digits[3 : 3+n]}, nil
}

// OperationMode is the UE operation mode in the first byte of EF_AD.
type OperationMode byte

const (
	Normal                 OperationMode = 0
	NormalFacilities       OperationMode = 1
	Maintenance            OperationMode = 2
	CellTest               OperationMode = 4
	TypeApproval           OperationMode = 0x80
	TypeApprovalFacilities OperationMode = 0x81
)

// AD is administrative data (§4.2.18). MNC length zero is reserved
// for use with service 130. Unassigned bits and bytes are preserved.
type AD struct {
	Mode       OperationMode
	Additional uint16
	MNCLength  byte
	Reserved   byte   `diff:"-"`
	Extension  []byte `diff:"-"`
}

func (AD) Format() ef.Format { return ef.Transparent(fs.EFAD, 1) }
func (v AD) valid() bool {
	if v.MNCLength != 2 && v.MNCLength != 3 && v.MNCLength != 0 || v.Reserved&15 != 0 {
		return false
	}
	switch v.Mode {
	case Normal, NormalFacilities, Maintenance, CellTest, TypeApproval, TypeApprovalFacilities:
		return true
	default:
		return false
	}
}

// ParseAD reads the operating mode and MNC length from EF_AD (3GPP TS
// 31.102 V19.6.0 §4.2.18).
func ParseAD(b []byte) (AD, error) {
	if len(b) < 4 || len(b) > fs.MaxFileSize {
		return AD{}, fs.ErrSize
	}
	v := AD{Mode: OperationMode(b[0]), Additional: binary.BigEndian.Uint16(b[1:]), MNCLength: b[3] & 15, Reserved: b[3] & 0xf0}
	if !v.valid() {
		return AD{}, ef.ErrInvalid
	}
	v.Extension = bytes.Clone(b[4:])
	return v, nil
}

func (v AD) MarshalBinary() ([]byte, error) {
	if !v.valid() || len(v.Extension) > fs.MaxFileSize-4 {
		return nil, ef.ErrInvalid
	}
	b := binary.BigEndian.AppendUint16([]byte{byte(v.Mode)}, v.Additional)
	return append(append(b, v.Reserved|v.MNCLength), v.Extension...), nil
}

// SPN contains the display condition and 16-octet service provider name
// in TS 31.102 V19.6.0 §4.2.12 and TS 102 221 V18.4.0 annex A.
type SPN struct {
	DisplayCondition byte
	Name             ef.Alpha
}

func (SPN) Format() ef.Format { return ef.Transparent(fs.EFSPN, 0) }

// ParseSPN reads the display condition and name in EF_SPN (3GPP TS 31.102
// V19.6.0 §4.2.12).
func ParseSPN(b []byte) (SPN, error) {
	if len(b) != 17 {
		return SPN{}, fs.ErrSize
	}
	name, err := ef.DecodeAlpha(b[1:])
	if err != nil {
		return SPN{}, err
	}
	return SPN{b[0], name}, nil
}

func (v SPN) MarshalBinary() ([]byte, error) {
	name, err := v.Name.MarshalBinary()
	if err != nil {
		return nil, err
	}
	return fs.Pad(append([]byte{v.DisplayCondition}, name...), 17, 0xff)
}

// UST and EST are independent service tables (§§4.2.8 and 4.2.47).
// Service numbers are one-based in both files.
type UST struct{ ef.Services }

// EST describes enabled services. A service number has meaning within its
// own table.
type EST struct{ ef.Services }

// ServiceSMSPP denotes SMS-PP data download in EF_UST (3GPP TS 31.102
// V19.6.0 §4.2.8).
const ServiceSMSPP = 28

func (UST) Format() ef.Format { return ef.Format{FID: fs.EFUST, Unit: 1} }
func (EST) Format() ef.Format { return ef.Format{FID: fs.EFEST, Unit: 1} }

// ParseUST reads the USIM service availability bitmap (3GPP TS 31.102
// V19.6.0 §4.2.8).
func ParseUST(b []byte) (UST, error) { s, err := ef.ParseServices(b); return UST{s}, err }

// ParseEST reads the enabled service bitmap (3GPP TS 31.102 V19.6.0
// §4.2.47).
func ParseEST(b []byte) (EST, error) { s, err := ef.ParseServices(b); return EST{s}, err }

// HPPLMN is the encoded search period (§4.2.6 and TS 23.122
// V19.7.0 §4.4.3.3). Zero disables periodic searches.
type HPPLMN byte

func (HPPLMN) Format() ef.Format { return ef.Transparent(fs.EFHPPLMN, 0) }

// ParseHPPLMN reads the raw EF_HPPLMN period before applying a device
// profile (3GPP TS 31.102 V19.6.0 §4.2.6).
func ParseHPPLMN(b []byte) (HPPLMN, error) {
	if len(b) != 1 {
		return 0, fs.ErrSize
	}
	return HPPLMN(b[0]), nil
}

func (v HPPLMN) MarshalBinary() ([]byte, error) { return []byte{byte(v)}, nil }

// Minutes applies the ordinary six-minute scale and the one-hour default
// for codes above 80.
func (v HPPLMN) Minutes() int {
	if v > 80 {
		return 60
	}
	return 6 * int(v)
}

// Period returns the ordinary PLMN search interval. Zero disables the
// periodic search.
func (v HPPLMN) Period() time.Duration { return time.Duration(v.Minutes()) * time.Minute }

// IoTPeriod applies the EC-GSM-IoT, NB-IoT and Cat M1 scale.
func (v HPPLMN) IoTPeriod() time.Duration {
	if v > 80 {
		return 72 * time.Hour
	}
	if v > 40 {
		return (4*time.Duration(v) - 80) * time.Hour
	}
	return 2 * time.Duration(v) * time.Hour
}

// EHPLMNPI controls presentation of equivalent home PLMNs (§4.2.85).
type EHPLMNPI byte

const (
	NoPreference EHPLMNPI = iota
	HighestPriority
	AllAvailable
)

func (EHPLMNPI) Format() ef.Format { return ef.Transparent(fs.EFEHPLMNPI, 0) }

// ParseEHPLMNPI reads the equivalent home network presentation indication
// (3GPP TS 31.102 V19.6.0 §4.2.85).
func ParseEHPLMNPI(b []byte) (EHPLMNPI, error) {
	if len(b) != 1 || b[0] > 2 {
		return 0, ef.ErrInvalid
	}
	return EHPLMNPI(b[0]), nil
}

func (v EHPLMNPI) MarshalBinary() ([]byte, error) {
	if v > AllAvailable {
		return nil, ef.ErrInvalid
	}
	return []byte{byte(v)}, nil
}

// LRPLMNSI controls selection at switch-on and recovery (§4.2.86).
type LRPLMNSI byte

const (
	LastRegistered LRPLMNSI = iota
	HomeOrLast
)

func (LRPLMNSI) Format() ef.Format { return ef.Transparent(fs.EFLRPLMNSI, 0) }

// ParseLRPLMNSI reads the last registered network selection indication
// (3GPP TS 31.102 V19.6.0 §4.2.86).
func ParseLRPLMNSI(b []byte) (LRPLMNSI, error) {
	if len(b) != 1 || b[0] > 1 {
		return 0, ef.ErrInvalid
	}
	return LRPLMNSI(b[0]), nil
}

func (v LRPLMNSI) MarshalBinary() ([]byte, error) {
	if v > HomeOrLast {
		return nil, ef.ErrInvalid
	}
	return []byte{byte(v)}, nil
}
