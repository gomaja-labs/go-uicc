// Package telecom implements elementary files under DF_TELECOM.
package telecom

import (
	"bytes"

	"github.com/gomaja-labs/go-uicc/ctlv"
	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/tlv"
)

// RMA is an EF_RMA record (ETSI TS 102 222 V17.1.0 §7.2). The
// record stores a length-prefixed set of comprehension TLVs without
// a proactive D0 wrapper. Padding is undefined and retained verbatim.
type RMA struct {
	Objects []ctlv.TLV
	Padding []byte `diff:"-"`
}

func (RMA) Format() ef.Format { return ef.Record(fs.EFRMA) }

// Check the common proactive header (TS 102 223 V19.0.0 §§6.5.1–2,
// 8.6–7) while leaving application-specific objects in their wire order.
func (r RMA) valid() bool {
	if len(r.Objects) < 2 {
		return false
	}
	d, dev := r.Objects[0], r.Objects[1]
	if d.Tag != 1 || len(d.Value) != 3 || d.Value[0] == 0 || d.Value[0] == 255 || d.Value[1] == 0 {
		return false
	}
	if dev.Tag != 2 || len(dev.Value) != 2 || dev.Value[0] != 0x81 || dev.Value[1] == 0 {
		return false
	}
	for _, item := range r.Objects[2:] {
		if item.Tag == 1 || item.Tag == 2 {
			return false
		}
	}
	return true
}

// ParseRMA reads one EF_RMA record and retains its trailing bytes (ETSI TS
// 102 222 V17.1.0 §7.2).
func ParseRMA(b []byte) (RMA, error) {
	if len(b) > 255 {
		return RMA{}, fs.ErrSize
	}
	n, k, err := tlv.Length(b, 3)
	if err != nil || int(n) > len(b)-k {
		return RMA{}, ef.ErrInvalid
	}
	end := k + int(n)
	v, err := ctlv.Parse(b[k:end])
	if err != nil {
		return RMA{}, err
	}
	r := RMA{v, bytes.Clone(b[end:])}
	if !r.valid() {
		return RMA{}, ef.ErrInvalid
	}
	return r, nil
}

func (r RMA) MarshalBinary() ([]byte, error) {
	if !r.valid() {
		return nil, ef.ErrInvalid
	}
	b, err := ctlv.Marshal(r.Objects)
	if err != nil {
		return nil, err
	}
	out := tlv.AppendLength(nil, uint32(len(b)))
	if len(r.Padding) > 255-len(out)-len(b) {
		return nil, fs.ErrSize
	}
	return append(append(out, b...), r.Padding...), nil
}

// Decode selects a codec for a DF_TELECOM record.
func Decode(id fs.FID, b []byte) (ef.File, error) {
	if id != fs.EFRMA {
		return nil, ef.ErrFile
	}
	return ParseRMA(b)
}
