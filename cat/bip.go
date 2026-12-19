package cat

import (
	"bytes"
	"encoding/binary"
	"net/netip"

	"github.com/gomaja-labs/go-uicc/ctlv"
)

// Transport is the selector in TS 102 223 V19.0.0 §8.59.
type Transport byte

const (
	BearerLevel Transport = iota
	UDPRemote
	TCPRemote
	TCPServer
	UDPLocal
	TCPLocal
	Direct
)

// OpenOptions holds the bearer-independent parameters of OPEN CHANNEL
// (§6.6.27). Bearer includes its type byte. NetworkAccessName is the
// encoded value. A non-nil, invalid Local requests dynamic allocation.
type OpenOptions struct {
	Qualifier         byte
	Bearer            []byte
	BufferSize        uint16
	NetworkAccessName []byte
	Local             *netip.Addr
	Protocol          Transport
	Port              uint16
	Destination       netip.Addr
}

func otherAddress(ip netip.Addr) ctlv.TLV {
	if !ip.IsValid() {
		return required(TagOtherAddress)
	}
	kind := byte(0x57)
	if ip.Is4() {
		kind = 0x21
	}
	return required(TagOtherAddress, append([]byte{kind}, ip.AsSlice()...)...)
}

// OpenChannel supports network, local, UICC server and terminal server
// modes. It describes a channel without opening a socket.
func OpenChannel(number byte, o OpenOptions) (Proactive, error) {
	if o.Protocol == BearerLevel && o.Port != 0 || o.Destination.Zone() != "" || o.Local != nil && o.Local.Zone() != "" {
		return Proactive{}, ErrInvalid
	}
	var v []ctlv.TLV
	if len(o.Bearer) > 0 {
		v = append(v, required(TagBearer, o.Bearer...))
	}
	v = append(v, required(TagBufferSize, byte(o.BufferSize>>8), byte(o.BufferSize)))
	if o.NetworkAccessName != nil {
		v = append(v, required(TagNetworkAccessName, o.NetworkAccessName...))
	}
	if o.Local != nil {
		v = append(v, otherAddress(*o.Local))
	}
	if o.Protocol != BearerLevel {
		v = append(v, required(TagTransport, byte(o.Protocol), byte(o.Port>>8), byte(o.Port)))
	}
	if o.Destination.IsValid() {
		if o.Protocol != UDPRemote && o.Protocol != TCPRemote {
			return Proactive{}, ErrInvalid
		}
		v = append(v, otherAddress(o.Destination))
	}
	return proactive(number, CmdOpenChannel, o.Qualifier, Terminal, v...)
}

// OpenOptions distinguishes local and destination addresses by their
// position relative to the transport-level object (§§8.58–59).
func (p Proactive) OpenOptions() (OpenOptions, error) {
	if p.Details.Type != CmdOpenChannel || p.Details.Qualifier > 15 {
		return OpenOptions{}, ErrInvalid
	}
	if err := validateChannelObjects(p.Objects); err != nil {
		return OpenOptions{}, err
	}
	if count(p.Objects, TagBufferSize) != 1 || count(p.Objects, TagBearer) > 1 || count(p.Objects, TagTransport) > 1 || count(p.Objects, TagNetworkAccessName) > 1 {
		return OpenOptions{}, ErrInvalid
	}
	o := OpenOptions{Qualifier: p.Details.Qualifier}
	for _, v := range p.Objects {
		switch v.Tag {
		case TagBearer:
			o.Bearer = bytes.Clone(v.Value)
		case TagBufferSize:
			o.BufferSize = binary.BigEndian.Uint16(v.Value)
		case TagNetworkAccessName:
			o.NetworkAccessName = bytes.Clone(v.Value)
		case TagTransport:
			o.Protocol = Transport(v.Value[0])
			o.Port = binary.BigEndian.Uint16(v.Value[1:])
		case TagOtherAddress:
			var ip netip.Addr
			if len(v.Value) > 0 {
				ip, _ = netip.AddrFromSlice(v.Value[1:])
			}
			if o.Protocol == BearerLevel {
				if o.Local != nil {
					return OpenOptions{}, ErrInvalid
				}
				o.Local = &ip
			} else {
				if o.Destination.IsValid() || !ip.IsValid() {
					return OpenOptions{}, ErrInvalid
				}
				o.Destination = ip
			}
		}
	}
	if o.BufferSize == 0 {
		return OpenOptions{}, ErrInvalid
	}
	switch o.Protocol {
	case UDPRemote, TCPRemote, BearerLevel:
		if len(o.Bearer) == 0 || o.Protocol != BearerLevel && !o.Destination.IsValid() {
			return OpenOptions{}, ErrInvalid
		}
	case TCPServer, UDPLocal, TCPLocal, Direct:
		if len(o.Bearer) != 0 || o.Local != nil || o.Destination.IsValid() || o.NetworkAccessName != nil {
			return OpenOptions{}, ErrInvalid
		}
		if o.Qualifier > 1 || o.Protocol == TCPServer && o.Qualifier != 0 {
			return OpenOptions{}, ErrInvalid
		}
	default:
		return OpenOptions{}, ErrInvalid
	}
	return o, nil
}

func channelCommand(n byte, typ CommandType, ch byte, flag bool, objects ...ctlv.TLV) (Proactive, error) {
	if ch < 1 || ch > 7 {
		return Proactive{}, ErrInvalid
	}
	var q byte
	if flag {
		q = 1
	}
	return proactive(n, typ, q, Device(0x20+ch), objects...)
}

// CloseChannel sets qualifier bit 1 for back-to-listen or bearer reuse
// according to the open channel's mode (§§6.6.28, 8.6).
func CloseChannel(n, ch byte, reuse bool) (Proactive, error) {
	return channelCommand(n, CmdCloseChannel, ch, reuse)
}

// ReceiveData requests bytes on a channel from 1 to 7 (ETSI TS 102 223
// V19.0.0 §§6.6.29, 8.54).
func ReceiveData(n, ch, length byte) (Proactive, error) {
	return channelCommand(n, CmdReceiveData, ch, false, required(TagDataLength, length))
}

// SendData selects immediate transmission or buffering on channel ch (ETSI
// TS 102 223 V19.0.0 §§6.6.30, 8.6).
func SendData(n, ch byte, immediate bool, data []byte) (Proactive, error) {
	return channelCommand(n, CmdSendData, ch, immediate, required(TagData, data...))
}

// GetChannelStatus requests the status of the available channels (ETSI TS
// 102 223 V19.0.0 §6.6.31).
func GetChannelStatus(n byte) (Proactive, error) {
	return proactive(n, CmdGetChannelStatus, 0, Terminal)
}

// ChannelState represents the two state bits in §8.56.
type ChannelState byte

const (
	Closed      ChannelState = 0
	Listening   ChannelState = 0x40
	Established ChannelState = 0x80
)

// ChannelStatus holds a channel identifier, link state and additional
// status byte (ETSI TS 102 223 V19.0.0 §8.56).
type ChannelStatus struct {
	Channel byte // zero means no channel available
	State   ChannelState
	Info    byte
}

// Object returns the two-octet status as a required comprehension object.
func (s ChannelStatus) Object() (ctlv.TLV, error) {
	if s.Channel > 7 || s.State != Closed && s.State != Listening && s.State != Established || s.Info != 0 && s.Info != 5 {
		return ctlv.TLV{}, ErrInvalid
	}
	return required(TagChannelStatus, s.Channel|byte(s.State), s.Info), nil
}

// ParseChannelStatus decodes a channel status object (ETSI TS 102 223
// V19.0.0 §8.56). The permitted states depend on the open channel mode.
func ParseChannelStatus(o ctlv.TLV) (ChannelStatus, error) {
	if o.Tag != TagChannelStatus || len(o.Value) != 2 || o.Value[0]&0x38 != 0 {
		return ChannelStatus{}, ErrInvalid
	}
	s := ChannelStatus{o.Value[0] & 7, ChannelState(o.Value[0] & 0xc0), o.Value[1]}
	_, err := s.Object()
	return s, err
}

func validateChannelObjects(v []ctlv.TLV) error {
	for _, o := range v {
		n := len(o.Value)
		switch o.Tag {
		case TagChannelStatus:
			if _, err := ParseChannelStatus(o); err != nil {
				return err
			}
		case TagDataLength:
			if n != 1 {
				return ErrInvalid
			}
		case TagBufferSize:
			if n != 2 {
				return ErrInvalid
			}
		case TagBearer:
			if n == 0 {
				return ErrInvalid
			}
		case TagTransport:
			if n != 3 || o.Value[0] < 1 || o.Value[0] > 6 {
				return ErrInvalid
			}
		case TagOtherAddress:
			if n != 0 && (n != 5 || o.Value[0] != 0x21) && (n != 17 || o.Value[0] != 0x57) {
				return ErrInvalid
			}
		}
	}
	return nil
}
