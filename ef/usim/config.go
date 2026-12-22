package usim

import (
	"bytes"
	"encoding/binary"
	"strings"
	"time"

	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
)

// ACL is the APN/DNN control list (TS 31.102 V19.6.0 §4.2.48).
// An empty string represents the network-provided APN (DD 00).
type ACL struct {
	APNs []string
	Size int `diff:"-"`
}

func (ACL) Format() ef.Format { return ef.Transparent(fs.EFACL, 1) }
func (v ACL) Semantic() any {
	names := make([]string, len(v.APNs))
	for i, s := range v.APNs {
		names[i] = strings.ToLower(s)
	}
	return names
}

// TS 23.003 V19.8.0 §9.1 specifies length-prefixed ASCII labels
// with no terminating root octet. Preserve case on the wire.
func encodeAPN(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	if len(s) > 99 {
		return nil, fs.ErrSize
	}
	var b []byte
	for label := range strings.SplitSeq(s, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return nil, ef.ErrInvalid
		}
		b = append(b, byte(len(label)))
		for _, c := range label {
			switch {
			case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-':
				b = append(b, byte(c))
			default:
				return nil, ef.ErrInvalid
			}
		}
	}
	return b, nil
}

func decodeAPN(b []byte) (string, error) {
	if len(b) > 100 {
		return "", fs.ErrSize
	}
	var labels []string
	for rest := b; len(rest) > 0; {
		n := int(rest[0])
		if n == 0 || n >= len(rest) {
			return "", ef.ErrInvalid
		}
		labels = append(labels, string(rest[1:n+1]))
		rest = rest[n+1:]
	}
	s := strings.Join(labels, ".")
	raw, err := encodeAPN(s)
	if err != nil || !bytes.Equal(raw, b) {
		return "", ef.ErrInvalid
	}
	return s, nil
}

// ParseACL reads the APN count and label sequences in EF_ACL (3GPP TS
// 31.102 V19.6.0 §4.2.48).
func ParseACL(b []byte) (ACL, error) {
	if len(b) < 2 || len(b) > fs.MaxFileSize {
		return ACL{}, fs.ErrSize
	}
	objs, _, err := bertlv.ParsePadded(b[1:])
	if err != nil || len(objs) != int(b[0]) {
		return ACL{}, ef.ErrInvalid
	}
	v := ACL{Size: len(b)}
	for _, o := range objs {
		if o.Tag != 0xdd {
			return ACL{}, ef.ErrInvalid
		}
		s, e := decodeAPN(o.Value)
		if e != nil {
			return ACL{}, e
		}
		v.APNs = append(v.APNs, s)
	}
	return v, nil
}

func (v ACL) MarshalBinary() ([]byte, error) {
	if len(v.APNs) > 255 {
		return nil, fs.ErrSize
	}
	b := []byte{byte(len(v.APNs))}
	for _, s := range v.APNs {
		raw, err := encodeAPN(s)
		if err != nil {
			return nil, err
		}
		b = append(b, 0xdd, byte(len(raw)))
		b = append(b, raw...)
	}
	if len(b) == 1 {
		b = append(b, 255)
	}
	return ef.Pad(b, v.Size)
}

// NASConfig preserves ordered NAS parameters and unknown tags (§4.2.94).
type NASConfig struct {
	Parameters []bertlv.TLV
	Size       int `diff:"-"`
}

func (NASConfig) Format() ef.Format { return ef.Transparent(fs.EFNASCONFIG, 1) }

const TagT3245 bertlv.Tag = 0x85

// Widths in TS 31.102 V19.6.0 §4.2.94. Later tags are opaque.
// The timer ranges are in TS 24.368 V19.4.0 §§5.10zz–5.10zz2
// and §§5.10zz12–5.10zz14.
func validNASParameter(p bertlv.TLV) bool {
	b := p.Value
	switch p.Tag {
	case 0x8c: // Default DCN-ID (TS 24.008 V19.5.0 §10.5.5.35)
		return len(b) == 2
	case 0x8e: // RLOS preferred PLMNs and priority flags
		return len(b) > 0 && len(b)%4 == 0
	case 0x8f: // RLOS allowed MCCs
		return len(b) > 0 && len(b)%2 == 0
	case 0x94, 0x96: // Custom lower-layer failure retry, EPS and 5GS
		if len(b) != 4 {
			return false
		}
		maxRetry := binary.BigEndian.Uint16(b[1:3])
		return b[0] != 0 && maxRetry >= 1 && maxRetry <= 1024 && b[3] >= 1 && b[3] <= 20
	default:
		return len(b) == 1
	}
}

func (v NASConfig) validate() error {
	var seen [0x17][]byte
	for _, p := range v.Parameters {
		if p.Tag >= 0x80 && p.Tag <= 0x96 {
			i := p.Tag - 0x80
			if seen[i] != nil || !validNASParameter(p) {
				return ef.ErrInvalid
			}
			seen[i] = p.Value
		}
	}
	// Override low priority and override extended access barring
	// must have the same b1 when both are provisioned (§4.2.94).
	if seen[6] != nil && seen[7] != nil && seen[6][0]&1 != seen[7][0]&1 {
		return ef.ErrInvalid
	}
	return nil
}

// ParseNASConfig reads EF_NASCONFIG, retaining unknown objects in order
// (3GPP TS 31.102 V19.6.0 §4.2.94).
func ParseNASConfig(b []byte) (NASConfig, error) {
	if len(b) == 0 {
		return NASConfig{}, fs.ErrSize
	}
	params, _, err := bertlv.ParsePadded(b)
	if err != nil {
		return NASConfig{}, err
	}
	v := NASConfig{params, len(b)}
	return v, v.validate()
}

func (v NASConfig) MarshalBinary() ([]byte, error) {
	if err := v.validate(); err != nil {
		return nil, err
	}
	b, err := bertlv.Marshal(v.Parameters)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 && v.Size == 0 {
		return nil, fs.ErrSize
	}
	return ef.Pad(b, v.Size)
}

// T3245 returns the use-timer bit and whether the leaf is provisioned.
// TS 24.368 V19.4.0 §5.7 defines absent as disabled.
func (v NASConfig) T3245() (enabled, present bool) {
	for _, p := range v.Parameters {
		if p.Tag == TagT3245 && len(p.Value) == 1 {
			return p.Value[0]&1 != 0, true
		}
	}
	return false, false
}

// SetT3245 sets the timer behavior flag in place, retaining reserved bits.
// The new parameter is appended if absent.
func (v *NASConfig) SetT3245(enabled bool) {
	var flag byte
	if enabled {
		flag = 1
	}
	for i, p := range v.Parameters {
		if p.Tag == TagT3245 {
			if len(p.Value) == 1 {
				flag |= p.Value[0] & 0xfe
			}
			v.Parameters[i].Value = []byte{flag}
			return
		}
	}
	v.Parameters = append(v.Parameters, bertlv.TLV{Tag: TagT3245, Value: []byte{flag}})
}

// SORRule is one Tsor-cm timer and criterion in TS 24.501 V19.8.0
// §9.11.3.51 table 9.11.3.51.3. Surplus and spare data is retained.
type SORRule struct {
	Timer, Criterion byte
	Value            []byte
}

// Timeout decodes Tsor-cm per TS 24.501 V19.8.0 table 9.11.3.51.3
// and TS 24.008 V19.5.0 table 10.5.172. Infinity is distinct from
// the zero-duration timer. Unassigned units count minutes.
func (r SORRule) Timeout() (duration time.Duration, infinite bool) {
	n := time.Duration(r.Timer & 31)
	switch r.Timer >> 5 {
	case 0:
		return n * 2 * time.Second, false
	case 2:
		return n * 6 * time.Minute, false
	case 7:
		return 0, true
	default:
		return n * time.Minute, false
	}
}

func (r SORRule) valid() bool {
	switch r.Criterion {
	case 1:
		if len(r.Value) < 2 || r.Value[0] == 0 || int(r.Value[0]) >= len(r.Value) {
			return false
		}
		_, err := decodeAPN(r.Value[1 : 1+int(r.Value[0])])
		return err == nil
	case 2:
		return len(r.Value) >= 1
	case 3:
		return len(r.Value) >= 4
	default:
		return true
	}
}

// SORCMCI resides in DF_5GS/4F0E (TS 31.102 V19.6.0 §4.4.11.15).
// Its tag 80 starts at octet o+3 of TS 24.501 figure 9.11.3.51.7,
// omitting the NAS container's two-octet overall length.
type SORCMCI struct {
	Present bool `diff:"-"`
	Rules   []SORRule
	Size    int `diff:"-"`
}

func (SORCMCI) Format() ef.Format { return ef.Transparent(fs.EFSORCMCI, 1) }

// Semantic compares rules in priority order, excluding spare criteria
// and surplus bytes (TS 24.501 V19.8.0 table 9.11.3.51.3).
func (v SORCMCI) Semantic() any {
	type rule struct {
		Timeout   time.Duration
		Infinite  bool
		Criterion byte
		Value     string
	}
	var rules []rule
	for _, r := range v.Rules {
		d, inf := r.Timeout()
		item := rule{Timeout: d, Infinite: inf, Criterion: r.Criterion}
		switch {
		case !r.valid():
			item.Value = string(r.Value)
		case r.Criterion == 1:
			// DNN labels are case insensitive (TS 23.003 V19.8.0 §9.1).
			item.Value = strings.ToLower(string(r.Value[1 : 1+int(r.Value[0])]))
		case r.Criterion == 2:
			item.Value = string(r.Value[:1])
		case r.Criterion == 3:
			item.Value = string(r.Value[:4])
		case r.Criterion >= 4 && r.Criterion <= 8 || r.Criterion == 255:
			// No criterion value.
		default:
			continue
		}
		rules = append(rules, item)
	}
	return rules
}

// ParseSORCMCI reads steering rules from DF_5GS/4F0E (3GPP TS 31.102
// V19.6.0 §4.4.11.15).
func ParseSORCMCI(b []byte) (SORCMCI, error) {
	if len(b) == 0 {
		return SORCMCI{}, fs.ErrSize
	}
	objects, _, err := bertlv.ParsePadded(b)
	if err != nil || len(objects) > 1 {
		return SORCMCI{}, ef.ErrInvalid
	}
	v := SORCMCI{Present: len(objects) == 1, Size: len(b)}
	if !v.Present {
		return v, nil
	}
	if objects[0].Tag != 0x80 || len(objects[0].Value) > 65535 {
		return SORCMCI{}, ef.ErrInvalid
	}
	for rest := objects[0].Value; len(rest) > 0; {
		if len(rest) < 4 {
			return SORCMCI{}, ef.ErrInvalid
		}
		n := int(binary.BigEndian.Uint16(rest))
		if n < 2 || n > len(rest)-2 {
			return SORCMCI{}, ef.ErrInvalid
		}
		rule := SORRule{rest[2], rest[3], rest[4 : n+2 : n+2]}
		if !rule.valid() {
			return SORCMCI{}, ef.ErrInvalid
		}
		v.Rules = append(v.Rules, rule)
		rest = rest[n+2:]
	}
	return v, nil
}

func (v SORCMCI) MarshalBinary() ([]byte, error) {
	if !v.Present && len(v.Rules) == 0 {
		return ef.Pad([]byte{255}, v.Size)
	}
	var b []byte
	for _, r := range v.Rules {
		if !r.valid() || len(r.Value) > 65535-4-len(b) {
			return nil, ef.ErrInvalid
		}
		b = binary.BigEndian.AppendUint16(b, uint16(len(r.Value)+2))
		b = append(b, r.Timer, r.Criterion)
		b = append(b, r.Value...)
	}
	raw, err := (bertlv.TLV{Tag: 0x80, Value: b}).MarshalBinary()
	if err != nil {
		return nil, err
	}
	return ef.Pad(raw, v.Size)
}

// UACAIC contains the two assigned flags in DF_5GS/4F06
// (3GPP TS 31.102 V19.6.0 §4.4.11.7). All other bits are RFU.
type UACAIC struct {
	MultimediaPriority bool
	MissionCritical    bool
	reserved           [4]byte
}

func (UACAIC) Format() ef.Format { return ef.Transparent(fs.EFUACAIC, 0) }

// ParseUACAIC reads access identity flags from DF_5GS/4F06 (3GPP TS 31.102
// V19.6.0 §4.4.11.7).
func ParseUACAIC(b []byte) (UACAIC, error) {
	if len(b) != 4 {
		return UACAIC{}, fs.ErrSize
	}
	v := UACAIC{MultimediaPriority: b[0]&1 != 0, MissionCritical: b[0]&2 != 0, reserved: [4]byte(b)}
	v.reserved[0] &^= 3
	return v, nil
}

func (v UACAIC) MarshalBinary() ([]byte, error) {
	b := v.reserved
	if v.MultimediaPriority {
		b[0] |= 1
	}
	if v.MissionCritical {
		b[0] |= 2
	}
	return b[:], nil
}
