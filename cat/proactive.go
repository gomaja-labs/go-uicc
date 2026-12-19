package cat

import (
	"bytes"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/ctlv"
)

// CommandType values follow TS 102 223 V19.0.0 §9.4 and TS 31.111
// V19.4.0 §9.4.
type CommandType byte

const (
	CmdRefresh          CommandType = 0x01
	CmdSendSM           CommandType = 0x13
	CmdProvideLocalInfo CommandType = 0x26
	CmdOpenChannel      CommandType = 0x40
	CmdCloseChannel     CommandType = 0x41
	CmdReceiveData      CommandType = 0x42
	CmdSendData         CommandType = 0x43
	CmdGetChannelStatus CommandType = 0x44
)

// CommandDetails must be echoed including the CR bit (§§6.5.1, 6.8.1).
type CommandDetails struct {
	Number                byte
	Type                  CommandType
	Qualifier             byte
	ComprehensionRequired bool
}

func (d CommandDetails) object() ctlv.TLV {
	return ctlv.TLV{Tag: TagDetails, ComprehensionRequired: d.ComprehensionRequired, Value: []byte{d.Number, byte(d.Type), d.Qualifier}}
}

func details(v ctlv.TLV) CommandDetails {
	return CommandDetails{v.Value[0], CommandType(v.Value[1]), v.Value[2], v.ComprehensionRequired}
}

// Proactive is a D0 command. Objects follows the two mandatory
// header objects. Unknown command types are available for inspection.
type Proactive struct {
	Details         CommandDetails
	Destination     Device
	DevicesRequired bool
	Objects         []ctlv.TLV
}

func proactive(n byte, typ CommandType, q byte, dst Device, v ...ctlv.TLV) (Proactive, error) {
	p := Proactive{CommandDetails{n, typ, q, true}, dst, true, v}
	if err := p.Validate(); err != nil {
		return Proactive{}, err
	}
	return p, nil
}

func header(v []ctlv.TLV) bool {
	return len(v) >= 2 && v[0].Tag == TagDetails && len(v[0].Value) == 3 && v[1].Tag == TagDevices && len(v[1].Value) == 2 && count(v, TagDetails) == 1 && count(v, TagDevices) == 1
}

// ParseProactive reads a complete D0 object from FETCH response data (ETSI
// TS 102 223 V19.0.0 §§6.5–6, 9.2).
func ParseProactive(b []byte) (Proactive, error) {
	tag, v, err := unwrap(b)
	if err != nil {
		return Proactive{}, err
	}
	if tag != TagProactive || !header(v) || v[1].Value[0] != byte(UICC) {
		return Proactive{}, ErrInvalid
	}
	p := Proactive{details(v[0]), Device(v[1].Value[1]), v[1].ComprehensionRequired, v[2:]}
	if err = p.Validate(); err != nil {
		return Proactive{}, err
	}
	return p, nil
}

func (p Proactive) MarshalBinary() ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	dev := devices(UICC, p.Destination)
	dev.ComprehensionRequired = p.DevicesRequired
	return wrap(TagProactive, append([]ctlv.TLV{p.Details.object(), dev}, p.Objects...))
}

// Validate checks the supported commands' mandatory objects and device
// combinations (TS 102 223 V19.0.0 §§6.6 and 10).
func (p Proactive) Validate() error {
	if p.Details.Number == 0 || p.Details.Number == 255 || p.Details.Type == 0 || p.Destination == 0 || count(p.Objects, TagDetails)+count(p.Objects, TagDevices) != 0 {
		return ErrInvalid
	}
	q := p.Details.Qualifier
	switch p.Details.Type {
	case CmdRefresh:
		if p.Destination != Terminal {
			return ErrInvalid
		}
		_, err := p.RefreshOptions()
		return err
	case CmdSendSM:
		if p.Destination != Network || q > 1 || count(p.Objects, TagSMSPointToPoint) != 1 || len(first(p.Objects, TagSMSPointToPoint)) == 0 {
			return ErrInvalid
		}
	case CmdProvideLocalInfo:
		if p.Destination != Terminal {
			return ErrInvalid
		}
	case CmdOpenChannel:
		if p.Destination != Terminal {
			return ErrInvalid
		}
		_, err := p.OpenOptions()
		return err
	case CmdCloseChannel, CmdSendData, CmdReceiveData:
		if p.Destination < 0x21 || p.Destination > 0x27 || q > 1 {
			return ErrInvalid
		}
		if p.Details.Type == CmdSendData && (count(p.Objects, TagData) != 1 || len(first(p.Objects, TagData)) == 0) {
			return ErrInvalid
		}
		if p.Details.Type == CmdReceiveData && (q != 0 || count(p.Objects, TagDataLength) != 1) {
			return ErrInvalid
		}
		return validateChannelObjects(p.Objects)
	case CmdGetChannelStatus:
		if p.Destination != Terminal || q != 0 {
			return ErrInvalid
		}
	}
	return nil
}

// SendSM wraps an already encoded SMS-SUBMIT or SMS-COMMAND TPDU
// (3GPP TS 31.111 V19.4.0 §6.6.9). Qualifier bit 1 requests packing.
func SendSM(number, qualifier byte, address, tpdu []byte) (Proactive, error) {
	var v []ctlv.TLV
	if address != nil {
		v = append(v, ctlv.TLV{Tag: TagAddress, Value: bytes.Clone(address)})
	}
	return proactive(number, CmdSendSM, qualifier, Network, append(v, required(TagSMSPointToPoint, tpdu...))...)
}

// ProvideLocalInfo requests local information specified by the qualifier
// (TS 31.111 V19.4.0 §§6.6.15 and 8.6).
func ProvideLocalInfo(number, qualifier byte, objects ...ctlv.TLV) (Proactive, error) {
	return proactive(number, CmdProvideLocalInfo, qualifier, Terminal, objects...)
}

// Response contains the unwrapped TERMINAL RESPONSE objects (§6.8).
type Response struct {
	Details                         CommandDetails
	DevicesRequired, ResultRequired bool
	Result                          byte
	Additional                      []byte
	Objects                         []ctlv.TLV
}

func (r Response) validate() error {
	if r.Details.Number == 255 || r.Result > 0x3f {
		return ErrInvalid
	}
	// ETSI TS 102 223 V19.0.0 §6.8.1 permits all-zero details only
	// for a transmission error or an unrecognisable/incomplete command.
	if r.Details.Number == 0 {
		if r.Details.Type != 0 || r.Details.Qualifier != 0 {
			return ErrInvalid
		}
		switch r.Result {
		case 0x20, 0x31, 0x32, 0x36:
		default:
			return ErrInvalid
		}
	}
	// ETSI TS 102 223 V19.0.0 §8.12.0 and 3GPP TS 31.111 V19.4.0
	// §8.12.0 require a cause (a timer value for BIP error 28).
	switch r.Result {
	case 0x20, 0x21, 0x26, 0x28, 0x34, 0x35, 0x37, 0x38, 0x39, 0x3a, 0x3c, 0x3d:
		if len(r.Additional) == 0 {
			return ErrInvalid
		}
	}
	if count(r.Objects, TagDetails)+count(r.Objects, TagDevices)+count(r.Objects, TagResult) > 0 {
		return ErrInvalid
	}
	return validateChannelObjects(r.Objects)
}

// ParseTerminalResponse reads the comprehension objects in the data field
// of an 80 14 command (ETSI TS 102 223 V19.0.0 §6.8).
func ParseTerminalResponse(b []byte) (Response, error) {
	if len(b) > maxCommandData {
		return Response{}, apdu.ErrLength
	}
	v, err := ctlv.Parse(b)
	if err != nil {
		return Response{}, err
	}
	if len(v) < 3 || !header(v) || !bytes.Equal(v[1].Value, []byte{byte(Terminal), byte(UICC)}) || v[2].Tag != TagResult || len(v[2].Value) == 0 {
		return Response{}, ErrInvalid
	}
	r := Response{details(v[0]), v[1].ComprehensionRequired, v[2].ComprehensionRequired, v[2].Value[0], v[2].Value[1:], v[3:]}
	if err = r.validate(); err != nil {
		return Response{}, err
	}
	return r, nil
}

func (r Response) MarshalBinary() ([]byte, error) {
	if len(r.Additional) >= maxCommandData {
		return nil, apdu.ErrLength
	}
	if err := r.validate(); err != nil {
		return nil, err
	}
	dev := devices(Terminal, UICC)
	dev.ComprehensionRequired = r.DevicesRequired
	res := ctlv.TLV{Tag: TagResult, ComprehensionRequired: r.ResultRequired, Value: append([]byte{r.Result}, r.Additional...)}
	b, err := ctlv.Marshal(append([]ctlv.TLV{r.Details.object(), dev, res}, r.Objects...))
	if len(b) > maxCommandData {
		return nil, apdu.ErrLength
	}
	return b, err
}

// TerminalResponse builds the 80 14 APDU (ETSI TS 102 221 V18.4.0
// §11.2.4 and TS 102 223 V19.0.0 §§6.8, 8.12).
func TerminalResponse(d CommandDetails, result byte, additional []byte, extra ...ctlv.TLV) (apdu.Command, error) {
	r := Response{d, true, true, result, additional, extra}
	b, err := r.MarshalBinary()
	if err != nil {
		return apdu.Command{}, err
	}
	return command(apdu.INSTerminalResponse, b)
}
