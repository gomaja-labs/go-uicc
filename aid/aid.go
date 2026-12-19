// Package aid parses application identifiers and Toolkit Application
// References per ETSI TS 101 220 V19.1.0 §§4, 6 and annexes D–F, M.
package aid

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// AID contains immutable wire octets. Use FromHex for printable input.
type AID string

// RID is the five-octet registered application provider identifier.
type RID [5]byte

// The USIM, ISIM and CSIM values are selection prefixes, not necessarily
// complete instance identifiers. See TS 101 220 V19.1.0 tables E.1 and M.1.
const (
	USIM AID = "\xA0\x00\x00\x00\x87\x10\x02"
	ISIM AID = "\xA0\x00\x00\x00\x87\x10\x04"
	CSIM AID = "\xA0\x00\x00\x03\x43\x10\x02"
	// GPISD is a commonly deployed GlobalPlatform Card Manager AID.
	GPISD AID = "\xA0\x00\x00\x00\x03\x00\x00\x00"
	// GSMA eUICC security domain prefix and instance AIDs (SGP.02 v4.3 §2.2.3 and annex H).
	EUICC AID = "\xA0\x00\x00\x05\x59\x10\x10"
	ISDR  AID = EUICC + "\xFF\xFF\xFF\xFF\x89\x00\x00\x01\x00"
	ECASD AID = EUICC + "\xFF\xFF\xFF\xFF\x89\x00\x00\x02\x00"
)

var ErrLength = errors.New("aid: require a 5-byte RID and at most 11 PIX bytes")

// Parse reads an AID in binary form (ETSI TS 101 220 V19.1.0 §4).
func Parse(b []byte) (AID, error) {
	if len(b) < 5 || len(b) > 16 {
		return "", ErrLength
	}
	return AID(b), nil
}

// FromHex reads a contiguous string of 10 to 32 hexadecimal characters.
func FromHex(s string) (AID, error) {
	if len(s) < 10 || len(s) > 32 {
		return "", ErrLength
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return "", fmt.Errorf("aid: %w", err)
	}
	return Parse(b)
}

// New combines a registered provider identifier with a PIX of up to eleven
// octets.
func New(rid RID, pix []byte) (AID, error) {
	if len(pix) > 11 {
		return "", ErrLength
	}
	return AID(rid[:]) + AID(pix), nil
}

func (a AID) Valid() bool  { return len(a) >= 5 && len(a) <= 16 }
func (a AID) RID() (r RID) { copy(r[:], a); return r }
func (a AID) PIX() []byte {
	if !a.Valid() {
		return nil
	}
	return []byte(a[5:])
}

// HasPrefix reports whether the application can be selected using the given
// partial AID.
func (a AID) HasPrefix(p AID) bool {
	return a.Valid() && p.Valid() && strings.HasPrefix(string(a), string(p))
}

// Bytes returns a copy of the binary application identifier.
func (a AID) Bytes() []byte  { return []byte(a) }
func (a AID) String() string { return fmt.Sprintf("%X", []byte(a)) }
func (a AID) MarshalBinary() ([]byte, error) {
	if !a.Valid() {
		return nil, ErrLength
	}
	return a.Bytes(), nil
}

func (a AID) MarshalText() ([]byte, error) {
	if !a.Valid() {
		return nil, ErrLength
	}
	return []byte(a.String()), nil
}

// TAR is a three-octet Toolkit Application Reference, in network order.
type TAR uint32

// Assigned TARs and the first value of each RFM range (ETSI TS 101 220
// V19.1.0 table D.1). ISD-R and ECASD are GSMA uses of issuer values.
const (
	TARISD          TAR = 0
	TARISDR         TAR = 1
	TARECASD        TAR = 2
	TARUICC         TAR = 0xB00000
	TARADF          TAR = 0xB00001
	TARSIM          TAR = 0xB00010
	TARExpandedUICC TAR = 0xB00120
	TARExpandedSIM  TAR = 0xB00130
	TARExpandedADF  TAR = 0xB00140
	TARExpandedISD  TAR = 0xB20100
	TARSCWS         TAR = 0xB20101
	TARSCWSAdmin    TAR = 0xB20102
	TARMultiplexing TAR = 0xB20200
	TARCASD         TAR = 0xB20201
	TAROMABCAST     TAR = 0xB20202
	TARLwM2M        TAR = 0xB20203
)

var ErrTAR = errors.New("aid: TAR must be three octets")

// ParseTAR reads exactly three octets (ETSI TS 101 220 V19.1.0 annex D).
func ParseTAR(b []byte) (TAR, error) {
	if len(b) != 3 {
		return 0, ErrTAR
	}
	return TAR(b[0])<<16 | TAR(b[1])<<8 | TAR(b[2]), nil
}

func (v TAR) MarshalBinary() ([]byte, error) {
	if v > 0xffffff {
		return nil, ErrTAR
	}
	return []byte{byte(v >> 16), byte(v >> 8), byte(v)}, nil
}

// Allocation identifies the assignment in ETSI TS 101 220 V19.1.0
// table D.1. Note 4 assigns 000001 to ISD-R, 000002 to ECASD and
// 00000D–00FFFF to ISD-P for GSMA SGP.22 and SGP.32 (references
// [44] and [45], see also SGP.32 v1.3 §§2.4.2–4). RFU marks reserved values.
// A TAR is only unique within the relevant logical secure element.
func (v TAR) Allocation() string {
	switch {
	case v > 0xffffff:
		return "invalid"
	case v == TARISD || v == TARExpandedISD:
		return "ISD"
	case v == TARISDR:
		return "ISD-R"
	case v == TARECASD:
		return "ECASD"
	case v >= 0x00000d && v <= 0x00ffff:
		return "ISD-P"
	case v == TARADF, v >= 0xb00020 && v <= 0xb0011f, v >= TARExpandedADF && v <= 0xb001ff:
		return "ADF RFM"
	case v >= TARUICC && v < TARSIM, v >= TARExpandedUICC && v < TARExpandedSIM:
		return "UICC RFM"
	case v >= TARSIM && v < 0xb00020, v >= TARExpandedSIM && v < TARExpandedADF:
		return "SIM RFM"
	case v >= 0xb10000 && v <= 0xb10005:
		return "Visa Mobile Payment Toolkit"
	case v >= 0xb20000 && v <= 0xb200ff:
		return "USAT interpreter"
	case v == TARSCWS:
		return "SCWS"
	case v == TARSCWSAdmin:
		return "SCWS administrative agent"
	case v == TARMultiplexing:
		return "multiplexing"
	case v == TARCASD:
		return "controlling authority security domain"
	case v == TAROMABCAST:
		return "OMA BCAST audience measurement"
	case v == TARLwM2M:
		return "LwM2M SMS security"
	case v >= 0xb20210 && v <= 0xb2021f:
		return "EMVCo authorized management"
	case v >= 0xb20220 && v <= 0xb2022f:
		return "EMVCo delegated management"
	case v >= 0xbfff00 && v <= 0xbfffff:
		return "proprietary toolkit application"
	case v < 0xb00000 || v >= 0xc00000:
		return "issuer"
	default:
		return "RFU"
	}
}
