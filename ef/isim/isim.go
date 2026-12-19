// Package isim implements ISIM elementary files per 3GPP TS 31.103
// V19.1.0 §4.2. Identity syntax and provisioning policy are left to
// the application. Stored UTF-8 is never normalised.
package isim

import (
	"net/netip"
	"unicode"
	"unicode/utf8"

	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
)

// Text represents EF_IMPI (§4.2.2), EF_DOMAIN (§4.2.3) or one
// EF_IMPU record (§4.2.4). The tag is 80 for all three files.
type Text struct {
	ID    fs.FID
	Value string
	Size  int `diff:"-"`
}

func (v Text) Format() ef.Format {
	if v.ID == fs.EFIMPU {
		return ef.Record(v.ID)
	}
	return ef.Transparent(v.ID, 1)
}

// ParseIMPI reads the private identity in EF_IMPI (3GPP TS 31.103 V19.1.0
// §4.2.2).
func ParseIMPI(b []byte) (Text, error) { return parseText(fs.EFIMPI, b) }

// ParseDomain reads the home domain in EF_DOMAIN (3GPP TS 31.103 V19.1.0
// §4.2.3).
func ParseDomain(b []byte) (Text, error) { return parseText(fs.EFDOMAIN, b) }

// ParseIMPU reads one public identity record from EF_IMPU (3GPP TS 31.103
// V19.1.0 §4.2.4).
func ParseIMPU(b []byte) (Text, error) { return parseText(fs.EFIMPU, b) }

// UTF-8 well-formedness follows RFC 3629 §§3–4. Reject control
// characters in these identity fields without interpreting URI escapes.
func validText(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func parseText(id fs.FID, b []byte) (Text, error) {
	if id == fs.EFIMPU && len(b) > 255 {
		return Text{}, fs.ErrSize
	}
	v, _, err := bertlv.ParsePadded(b)
	if err != nil || len(v) != 1 || v[0].Tag != 0x80 || !validText(string(v[0].Value)) {
		return Text{}, ef.ErrInvalid
	}
	return Text{id, string(v[0].Value), len(b)}, nil
}

func (v Text) MarshalBinary() ([]byte, error) {
	if v.ID != fs.EFIMPI && v.ID != fs.EFDOMAIN && v.ID != fs.EFIMPU {
		return nil, ef.ErrFile
	}
	if !validText(v.Value) {
		return nil, ef.ErrInvalid
	}
	b, err := (bertlv.TLV{Tag: 0x80, Value: []byte(v.Value)}).MarshalBinary()
	if err != nil {
		return nil, err
	}
	if v.ID == fs.EFIMPU && max(len(b), v.Size) > 255 {
		return nil, fs.ErrSize
	}
	return ef.Pad(b, v.Size)
}

// IST is the ISIM service table (§4.2.7).
type IST struct{ ef.Services }

func (IST) Format() ef.Format { return ef.Format{FID: fs.EFIST, Unit: 1} }

// ParseIST reads the independent ISIM service table (3GPP TS 31.103 V19.1.0
// §4.2.7).
func ParseIST(b []byte) (IST, error) { s, err := ef.ParseServices(b); return IST{s}, err }

// AddressType is the first octet of a P-CSCF address value (§4.2.8).
type AddressType byte

const (
	FQDN AddressType = iota
	IPv4
	IPv6
)

// PCSCF carries a UTF-8 domain or a binary IPv4/IPv6 address. Address
// is printable in all cases. Scope zones are not part of this EF.
type PCSCF struct {
	Type    AddressType
	Address string
	Size    int `diff:"-"`
}

func (PCSCF) Format() ef.Format { return ef.Record(fs.EFPCSCF) }

// ParsePCSCF reads one EF_P-CSCF address record (3GPP TS 31.103 V19.1.0
// §4.2.8).
func ParsePCSCF(b []byte) (PCSCF, error) {
	if len(b) < 4 || len(b) > 255 || b[0] != 128 {
		return PCSCF{}, ef.ErrInvalid
	}
	n := 2 + int(b[1])
	if n < 4 || n > len(b) || !ef.AllFF(b[n:]) {
		return PCSCF{}, ef.ErrInvalid
	}
	v := PCSCF{Type: AddressType(b[2]), Size: len(b)}
	address := b[3:n]
	if v.Type == FQDN {
		v.Address = string(address)
		if !validText(v.Address) {
			return PCSCF{}, ef.ErrInvalid
		}
	} else {
		ip, ok := netip.AddrFromSlice(address)
		if !ok || !v.matches(ip) {
			return PCSCF{}, ef.ErrInvalid
		}
		v.Address = ip.String()
	}
	return v, nil
}

func (v PCSCF) matches(ip netip.Addr) bool {
	return ip.Zone() == "" && (v.Type == IPv4 && ip.Is4() || v.Type == IPv6 && ip.Is6())
}

func (v PCSCF) MarshalBinary() ([]byte, error) {
	if v.Size > 255 || len(v.Address) > 252 {
		return nil, fs.ErrSize
	}
	var b []byte
	if v.Type == FQDN {
		if !validText(v.Address) {
			return nil, ef.ErrInvalid
		}
		b = []byte(v.Address)
	} else {
		ip, err := netip.ParseAddr(v.Address)
		if err != nil || !v.matches(ip) {
			return nil, ef.ErrInvalid
		}
		b = ip.AsSlice()
	}
	return ef.Pad(append([]byte{0x80, byte(1 + len(b)), byte(v.Type)}, b...), v.Size)
}

// Decode dispatches a transparent file or one record by FID in ADF_ISIM.
func Decode(id fs.FID, b []byte) (ef.File, error) {
	switch id {
	case fs.EFIMPI:
		return ParseIMPI(b)
	case fs.EFDOMAIN:
		return ParseDomain(b)
	case fs.EFIMPU:
		return ParseIMPU(b)
	case fs.EFIST:
		return ParseIST(b)
	case fs.EFPCSCF:
		return ParsePCSCF(b)
	default:
		return nil, ef.ErrFile
	}
}
