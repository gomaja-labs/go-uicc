package cat

import (
	"bytes"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/ctlv"
	"github.com/gomaja-labs/go-uicc/ef/usim"
	"github.com/gomaja-labs/go-uicc/fs"
)

// RefreshMode covers every defined qualifier in TS 102 223 V19.0.0
// §8.6 and TS 31.111 V19.4.0 §8.6.
type RefreshMode byte

const (
	InitFullFileChange RefreshMode = iota
	FileChangeNotification
	InitFileChange
	Initialization
	UICCReset
	ApplicationReset
	SessionReset
	SteeringOfRoaming
	SteeringIWLAN
	ProfileStateChange
	ApplicationUpdate
)

// RefreshOptions collects the conditional objects in §6.6.13 of each
// toolkit specification. Networks contains the priority-ordered list
// for mode 07. PLMNs is the I-WLAN list for mode 08.
type RefreshOptions struct {
	Mode            RefreshMode
	Files           []fs.Path
	AID             aid.AID
	Networks        []usim.PLMNwAcT
	PLMNs           []usim.PLMN
	SORCMCI         []byte
	ApplicationData []byte
}

// MarshalFileList encodes a count followed by unseparated full paths
// (TS 102 223 V19.0.0 §8.18). Each path includes the MF.
func MarshalFileList(paths []fs.Path) ([]byte, error) {
	if len(paths) == 0 || len(paths) > 255 {
		return nil, ErrInvalid
	}
	b := []byte{byte(len(paths))}
	for _, p := range paths {
		if len(p) < 2 || p[0] != fs.MF || len(p) > (65535-len(b))/2 {
			return nil, fs.ErrPath
		}
		for _, id := range p[1:] {
			if id>>8 == 0x3f {
				return nil, fs.ErrPath
			}
		}
		raw, err := p.MarshalBinary()
		if err != nil {
			return nil, err
		}
		b = append(b, raw...)
	}
	return b, nil
}

// ParseFileList reads one File List value and checks its path count (ETSI
// TS 102 223 V19.0.0 §8.18).
func ParseFileList(b []byte) ([]fs.Path, error) {
	if len(b) < 5 || len(b) > 65535 || len(b)%2 == 0 || b[0] == 0 {
		return nil, ErrInvalid
	}
	var out []fs.Path
	n := int(b[0])
	for b = b[1:]; len(b) > 0; {
		if len(out) == n || b[0] != 0x3f || b[1] != 0 {
			return nil, fs.ErrPath
		}
		i := 2
		for i < len(b) && b[i] != 0x3f {
			i += 2
		}
		if i < 4 {
			return nil, fs.ErrPath
		}
		p, err := fs.ParsePath(b[:i])
		if err != nil {
			return nil, err
		}
		out = append(out, p)
		b = b[i:]
	}
	if len(out) != n {
		return nil, ErrInvalid
	}
	return out, nil
}

// Refresh creates a proactive command with the conditional objects for its
// mode (ETSI TS 102 223 V19.0.0 and 3GPP TS 31.111 V19.4.0 §6.6.13).
func Refresh(number byte, opts RefreshOptions) (Proactive, error) {
	var v []ctlv.TLV
	if len(opts.Files) > 0 {
		b, err := MarshalFileList(opts.Files)
		if err != nil {
			return Proactive{}, err
		}
		v = append(v, ctlv.TLV{Tag: TagFileList, Value: b})
	}
	if opts.AID != "" {
		b, err := opts.AID.MarshalBinary()
		if err != nil {
			return Proactive{}, err
		}
		v = append(v, required(TagAID, b...))
	}
	if len(opts.Networks) > 0 {
		b, err := usim.MarshalAccessList(opts.Networks)
		if err != nil {
			return Proactive{}, err
		}
		v = append(v, required(TagPLMNwAcTList, b...))
	}
	if len(opts.PLMNs) > 0 {
		var b []byte
		for _, plmn := range opts.PLMNs {
			raw, err := plmn.MarshalBinary()
			if err != nil {
				return Proactive{}, err
			}
			b = append(b, raw...)
		}
		v = append(v, required(TagPLMNList, b...))
	}
	if opts.SORCMCI != nil {
		v = append(v, ctlv.TLV{Tag: TagSORCMCI, Value: bytes.Clone(opts.SORCMCI)})
	}
	if opts.ApplicationData != nil {
		v = append(v, ctlv.TLV{Tag: TagRefreshData, Value: bytes.Clone(opts.ApplicationData)})
	}
	return proactive(number, CmdRefresh, byte(opts.Mode), Terminal, v...)
}

// RefreshOptions decodes the conditional lists. The SOR-CMCI parameter
// object starts with the first rule (§8.146 of TS 31.111 V19.4.0).
func (p Proactive) RefreshOptions() (RefreshOptions, error) {
	o := RefreshOptions{Mode: RefreshMode(p.Details.Qualifier)}
	if p.Details.Type != CmdRefresh || o.Mode > ApplicationUpdate {
		return RefreshOptions{}, ErrInvalid
	}
	seen := make(map[ctlv.Tag]bool)
	for _, x := range p.Objects {
		var err error
		switch x.Tag {
		case TagFileList:
			o.Files, err = ParseFileList(x.Value)
		case TagAID:
			o.AID, err = aid.Parse(x.Value)
		case TagPLMNwAcTList:
			if o.Mode != SteeringOfRoaming {
				return RefreshOptions{}, ErrInvalid
			}
			o.Networks, err = usim.ParseAccessList(x.Value)
		case TagPLMNList:
			if o.Mode != SteeringIWLAN || len(x.Value)%3 != 0 {
				return RefreshOptions{}, ErrInvalid
			}
			for b := x.Value; len(b) > 0; b = b[3:] {
				plmn, e := usim.ParsePLMN(b[:3])
				if e != nil {
					return RefreshOptions{}, e
				}
				o.PLMNs = append(o.PLMNs, plmn)
			}
		case TagSORCMCI:
			if o.Mode != SteeringOfRoaming {
				return RefreshOptions{}, ErrInvalid
			}
			raw, e := (bertlv.TLV{Tag: 0x80, Value: x.Value}).MarshalBinary()
			if e != nil {
				return RefreshOptions{}, e
			}
			_, err = usim.ParseSORCMCI(raw)
			o.SORCMCI = bytes.Clone(x.Value)
		case TagRefreshData:
			if o.Mode != ApplicationUpdate {
				return RefreshOptions{}, ErrInvalid
			}
			o.ApplicationData = bytes.Clone(x.Value)
		default:
			continue
		}
		if err != nil {
			return RefreshOptions{}, err
		}
		if seen[x.Tag] {
			return RefreshOptions{}, ErrInvalid
		}
		seen[x.Tag] = true
	}
	switch o.Mode {
	case FileChangeNotification, InitFileChange, SessionReset:
		if len(o.Files) == 0 {
			return RefreshOptions{}, ErrInvalid
		}
	case SteeringOfRoaming:
		if len(o.Networks) == 0 {
			return RefreshOptions{}, ErrInvalid
		}
	case SteeringIWLAN:
		if len(o.PLMNs) == 0 {
			return RefreshOptions{}, ErrInvalid
		}
	case ApplicationUpdate:
		if o.AID == "" || len(o.Files) != 0 {
			return RefreshOptions{}, ErrInvalid
		}
	}
	return o, nil
}
