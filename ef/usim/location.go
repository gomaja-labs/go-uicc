package usim

import (
	"bytes"
	"encoding/binary"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
)

// UpdateStatus retains the whole octet. State masks the RFU bits.
// In EF_EPSLOCI and EF_5GS3GPPLOCI, 00 means updated and 01 means
// not updated (TS 31.102 V19.6.0 §§4.2.91 and 4.4.11.2).
type UpdateStatus byte

const (
	Updated           UpdateStatus = 0
	NotUpdated        UpdateStatus = 1
	RoamingNotAllowed UpdateStatus = 2
	PLMNNotAllowed    UpdateStatus = 2
	AreaNotAllowed    UpdateStatus = 3
)

func (s UpdateStatus) State() UpdateStatus             { return s & 7 }
func (s UpdateStatus) Semantic() any                   { return s.State() }
func (s UpdateStatus) valid(maximum UpdateStatus) bool { return s.State() <= maximum || s == 255 }

// An uninitialised location may have no network identity at all.
func locationNetwork(b []byte) (PLMN, error) {
	if ef.AllFF(b) {
		return PLMN{}, nil
	}
	return ParsePLMN(b)
}

func networkBytes(p PLMN) ([]byte, error) {
	if p == (PLMN{}) {
		return []byte{255, 255, 255}, nil
	}
	return p.MarshalBinary()
}

func read24(b []byte) uint32               { return uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2]) }
func append24(dst []byte, n uint32) []byte { return append(dst, byte(n>>16), byte(n>>8), byte(n)) }

// LOCI carries the temporary identity and LAI (§4.2.17).
type LOCI struct {
	TMSI     uint32
	PLMN     PLMN
	LAC      uint16
	Reserved byte `diff:"-"`
	Status   UpdateStatus
}

func (LOCI) Format() ef.Format { return ef.Transparent(fs.EFLOCI, 0) }

// ParseLOCI reads the eleven-octet EF_LOCI (3GPP TS 31.102 V19.6.0
// §4.2.17).
func ParseLOCI(b []byte) (LOCI, error) {
	if len(b) != 11 {
		return LOCI{}, fs.ErrSize
	}
	p, err := locationNetwork(b[4:7])
	if err != nil || !UpdateStatus(b[10]).valid(AreaNotAllowed) {
		return LOCI{}, ef.ErrInvalid
	}
	return LOCI{binary.BigEndian.Uint32(b), p, binary.BigEndian.Uint16(b[7:]), b[9], UpdateStatus(b[10])}, nil
}

func (v LOCI) MarshalBinary() ([]byte, error) {
	p, err := networkBytes(v.PLMN)
	if err != nil || !v.Status.valid(AreaNotAllowed) {
		return nil, ef.ErrInvalid
	}
	b := binary.BigEndian.AppendUint32(nil, v.TMSI)
	b = binary.BigEndian.AppendUint16(append(b, p...), v.LAC)
	return append(b, v.Reserved, byte(v.Status)), nil
}

// PSLOCI includes the 24-bit P-TMSI signature and RAI (§4.2.23).
type PSLOCI struct {
	PTMSI, Signature uint32
	PLMN             PLMN
	LAC              uint16
	RAC              byte
	Status           UpdateStatus
}

func (PSLOCI) Format() ef.Format { return ef.Transparent(fs.EFPSLOCI, 0) }

// ParsePSLOCI reads the P-TMSI, signature, routing area and status in
// EF_PSLOCI (3GPP TS 31.102 V19.6.0 §4.2.23).
func ParsePSLOCI(b []byte) (PSLOCI, error) {
	if len(b) != 14 {
		return PSLOCI{}, fs.ErrSize
	}
	p, err := locationNetwork(b[7:10])
	if err != nil || !UpdateStatus(b[13]).valid(AreaNotAllowed) {
		return PSLOCI{}, ef.ErrInvalid
	}
	return PSLOCI{binary.BigEndian.Uint32(b), read24(b[4:]), p, binary.BigEndian.Uint16(b[10:]), b[12], UpdateStatus(b[13])}, nil
}

func (v PSLOCI) MarshalBinary() ([]byte, error) {
	p, err := networkBytes(v.PLMN)
	if err != nil || !v.Status.valid(AreaNotAllowed) || v.Signature > 0xffffff {
		return nil, ef.ErrInvalid
	}
	b := append24(binary.BigEndian.AppendUint32(nil, v.PTMSI), v.Signature)
	b = binary.BigEndian.AppendUint16(append(b, p...), v.LAC)
	return append(b, v.RAC, byte(v.Status)), nil
}

// EPSGUTI follows TS 24.301 V19.8.0 §9.9.3.12 figure 9.9.3.12.1.
type EPSGUTI struct {
	PLMN     PLMN
	MMEGroup uint16
	MMECode  byte
	MTMSI    uint32
}

// EPSLOCI contains independent GUTI and last-visited TAI networks (§4.2.91).
type EPSLOCI struct {
	GUTI   *EPSGUTI
	PLMN   PLMN
	TAC    uint16
	Status UpdateStatus
}

func (EPSLOCI) Format() ef.Format { return ef.Transparent(fs.EFEPSLOCI, 0) }

// ParseEPSLOCI reads the EPS identity, last visited TAI and status in
// EF_EPSLOCI (3GPP TS 31.102 V19.6.0 §4.2.91).
func ParseEPSLOCI(b []byte) (EPSLOCI, error) {
	if len(b) != 18 {
		return EPSLOCI{}, fs.ErrSize
	}
	p, err := locationNetwork(b[12:15])
	if err != nil || !UpdateStatus(b[17]).valid(RoamingNotAllowed) {
		return EPSLOCI{}, ef.ErrInvalid
	}
	v := EPSLOCI{PLMN: p, TAC: binary.BigEndian.Uint16(b[15:]), Status: UpdateStatus(b[17])}
	if !ef.AllFF(b[:12]) {
		network, e := locationNetwork(b[2:5])
		if e != nil || b[0] != 11 || b[1] != 0xf6 {
			return EPSLOCI{}, ef.ErrInvalid
		}
		v.GUTI = &EPSGUTI{network, binary.BigEndian.Uint16(b[5:]), b[7], binary.BigEndian.Uint32(b[8:])}
	}
	return v, nil
}

func (v EPSLOCI) MarshalBinary() ([]byte, error) {
	p, err := networkBytes(v.PLMN)
	if err != nil || !v.Status.valid(RoamingNotAllowed) {
		return nil, ef.ErrInvalid
	}
	var b []byte
	if g := v.GUTI; g != nil {
		q, e := networkBytes(g.PLMN)
		if e != nil {
			return nil, e
		}
		b = append([]byte{11, 0xf6}, q...)
		b = binary.BigEndian.AppendUint16(b, g.MMEGroup)
		b = binary.BigEndian.AppendUint32(append(b, g.MMECode), g.MTMSI)
	} else {
		b = bytes.Repeat([]byte{255}, 12)
	}
	b = binary.BigEndian.AppendUint16(append(b, p...), v.TAC)
	return append(b, byte(v.Status)), nil
}

// FiveGGUTI splits the AMF identifier into an 8-bit region, 10-bit set
// and 6-bit pointer (TS 24.501 V19.8.0 §9.11.3.4 figure 9.11.3.4.1).
type FiveGGUTI struct {
	PLMN    PLMN
	Region  byte
	Set     uint16
	Pointer byte
	TMSI    uint32
}

// FiveGS3GPPLOCI is the 20-octet 3GPP-access record under DF_5GS
// (TS 31.102 V19.6.0 §4.4.11.2).
type FiveGS3GPPLOCI struct {
	GUTI   *FiveGGUTI
	PLMN   PLMN
	TAC    uint32
	Status UpdateStatus
}

func (FiveGS3GPPLOCI) Format() ef.Format { return ef.Transparent(fs.EF5GS3GPPLOCI, 0) }

// Parse5GS3GPPLOCI reads the 3GPP-access EF under DF_5GS, including its
// 24-bit TAC (3GPP TS 31.102 V19.6.0 §4.4.11.2).
func Parse5GS3GPPLOCI(b []byte) (FiveGS3GPPLOCI, error) {
	if len(b) != 20 {
		return FiveGS3GPPLOCI{}, fs.ErrSize
	}
	p, err := locationNetwork(b[13:16])
	if err != nil || !UpdateStatus(b[19]).valid(RoamingNotAllowed) {
		return FiveGS3GPPLOCI{}, ef.ErrInvalid
	}
	v := FiveGS3GPPLOCI{PLMN: p, TAC: read24(b[16:]), Status: UpdateStatus(b[19])}
	if !ef.AllFF(b[:13]) {
		q, e := locationNetwork(b[3:6])
		if e != nil || binary.BigEndian.Uint16(b) != 11 || b[2] != 0xf2 {
			return FiveGS3GPPLOCI{}, ef.ErrInvalid
		}
		v.GUTI = &FiveGGUTI{q, b[6], binary.BigEndian.Uint16(b[7:]) >> 6, b[8] & 63, binary.BigEndian.Uint32(b[9:])}
	}
	return v, nil
}

func (v FiveGS3GPPLOCI) MarshalBinary() ([]byte, error) {
	p, err := networkBytes(v.PLMN)
	if err != nil || !v.Status.valid(RoamingNotAllowed) || v.TAC > 0xffffff {
		return nil, ef.ErrInvalid
	}
	var b []byte
	if g := v.GUTI; g != nil {
		q, e := networkBytes(g.PLMN)
		if e != nil || g.Set > 1023 || g.Pointer > 63 {
			return nil, ef.ErrInvalid
		}
		b = append([]byte{0, 11, 0xf2}, q...)
		b = binary.BigEndian.AppendUint16(append(b, g.Region), g.Set<<6|uint16(g.Pointer))
		b = binary.BigEndian.AppendUint32(b, g.TMSI)
	} else {
		b = bytes.Repeat([]byte{255}, 13)
	}
	b = append24(append(b, p...), v.TAC)
	return append(b, byte(v.Status)), nil
}
