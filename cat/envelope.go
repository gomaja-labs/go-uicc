package cat

import (
	"bytes"
	"time"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/ctlv"
)

// BER tags in TS 101 220 V19.1.0 §7.2 and TS 31.111 V19.4.0 §9.1.
const (
	TagProactive       bertlv.Tag = 0xD0
	TagSMSPP           bertlv.Tag = 0xD1
	TagEventDownload   bertlv.Tag = 0xD6
	TagTimerExpiration bertlv.Tag = 0xD7
)

// Envelope holds one ENVELOPE data field in wire order. Command adds the
// APDU header.
type Envelope struct {
	Tag     bertlv.Tag
	Objects []ctlv.TLV
}

// Event numbers in ETSI TS 102 223 V19.0.0 §8.25.
const (
	EventLocationStatus    byte = 0x03
	EventUserActivity      byte = 0x04
	EventIdleScreen        byte = 0x05
	EventLanguageSelection byte = 0x07
	EventDataAvailable     byte = 0x09
	EventChannelStatus     byte = 0x0A
)

// SMSPP builds an SMS-PP DOWNLOAD (TS 31.111 V19.4.0 §7.1.1.2).
// address contains the service centre TON/NPI and address bytes,
// without an LV length. A nil address omits the optional object.
func SMSPP(address, tpdu []byte) (Envelope, error) {
	items := []ctlv.TLV{devices(Network, UICC)}
	if address != nil {
		items = append(items, ctlv.TLV{Tag: TagAddress, Value: bytes.Clone(address)})
	}
	items = append(items, required(TagSMSPointToPoint, tpdu...))
	e := Envelope{TagSMSPP, items}
	return e, e.Validate()
}

// SMS returns independent copies of the optional address and the TPDU for a
// valid SMS-PP envelope.
func (e Envelope) SMS() (address, tpdu []byte, ok bool) {
	if e.Tag != TagSMSPP || e.Validate() != nil {
		return nil, nil, false
	}
	return bytes.Clone(first(e.Objects, TagAddress)), bytes.Clone(first(e.Objects, TagSMSPointToPoint)), true
}

// EventDownload sets the single event and source device. Supply
// event-specific objects in their §7.5 order (TS 102 223 V19.0.0).
func EventDownload(event byte, source Device, extra ...ctlv.TLV) (Envelope, error) {
	items := []ctlv.TLV{required(TagEventList, event), devices(source, UICC)}
	e := Envelope{TagEventDownload, append(items, extra...)}
	return e, e.Validate()
}

// Check the common event-specific objects in §§7.5.4–6, 7.5.8 and
// 7.5.10–11. The applicable access technology determines the details
// of the location object (TS 31.111 V19.4.0 §8.19).
func validateEvent(event byte, src Device, extra []ctlv.TLV) error {
	if err := validateChannelObjects(extra); err != nil {
		return err
	}
	switch event {
	case EventUserActivity:
		if src != Terminal {
			return ErrInvalid
		}
	case EventIdleScreen:
		if src != Display {
			return ErrInvalid
		}
	case EventLanguageSelection:
		if src != Terminal || count(extra, TagLanguage) != 1 || len(first(extra, TagLanguage)) != 2 {
			return ErrInvalid
		}
	case EventLocationStatus:
		s := first(extra, TagLocationStatus)
		if src != Terminal || count(extra, TagLocationStatus) != 1 || len(s) != 1 || s[0] > 2 {
			return ErrInvalid
		}
		if s[0] == 0 {
			if count(extra, TagLocation) != 1 || len(first(extra, TagLocation)) < 5 {
				return ErrInvalid
			}
		} else if count(extra, TagLocation) != 0 {
			return ErrInvalid
		}
	case EventDataAvailable, EventChannelStatus:
		if src != Terminal || count(extra, TagChannelStatus) != 1 || extra[0].Tag != TagChannelStatus || extra[0].Value[0]&7 == 0 {
			return ErrInvalid
		}
		if event == EventDataAvailable && (count(extra, TagDataLength) != 1 || extra[1].Tag != TagDataLength) {
			return ErrInvalid
		}
	}
	return nil
}

// TimerExpiration uses the reversed BCD digits of TS 102 223 V19.0.0
// §§7.4.2, 8.37–38. Fractional seconds are rejected.
func TimerExpiration(id byte, elapsed time.Duration) (Envelope, error) {
	if elapsed < 0 || elapsed >= 100*time.Hour || elapsed%time.Second != 0 {
		return Envelope{}, ErrInvalid
	}
	bcd := func(n time.Duration) byte { return byte(n%10<<4 | n/10) }
	val := required(TagTimerValue, bcd(elapsed/time.Hour), bcd(elapsed/time.Minute%60), bcd(elapsed/time.Second%60))
	e := Envelope{TagTimerExpiration, []ctlv.TLV{devices(Terminal, UICC), required(TagTimerID, id), val}}
	return e, e.Validate()
}

// Timer decodes the identifier and elapsed time in a valid timer expiration
// envelope.
func (e Envelope) Timer() (id byte, elapsed time.Duration, ok bool) {
	if e.Tag != TagTimerExpiration || len(e.Objects) != 3 {
		return 0, 0, false
	}
	dev, key, val := e.Objects[0], e.Objects[1], e.Objects[2]
	if dev.Tag != TagDevices || !bytes.Equal(dev.Value, []byte{byte(Terminal), byte(UICC)}) || key.Tag != TagTimerID || len(key.Value) != 1 || key.Value[0] < 1 || key.Value[0] > 8 || val.Tag != TagTimerValue || len(val.Value) != 3 {
		return 0, 0, false
	}
	for i, b := range val.Value {
		n := (b&15)*10 + b>>4
		if b&15 > 9 || b>>4 > 9 || i > 0 && n >= 60 {
			return 0, 0, false
		}
		elapsed = elapsed*60 + time.Duration(n)*time.Second
	}
	return key.Value[0], elapsed, true
}

// Validate checks mandatory device identities and event, timer or SMS data
// objects.
func (e Envelope) Validate() error {
	v := e.Objects
	if len(v) < 2 || count(v, TagDevices) != 1 {
		return ErrInvalid
	}
	switch e.Tag {
	case TagSMSPP:
		if v[0].Tag != TagDevices || !bytes.Equal(v[0].Value, []byte{byte(Network), byte(UICC)}) || count(v, TagSMSPointToPoint) != 1 || len(first(v, TagSMSPointToPoint)) == 0 {
			return ErrInvalid
		}
		if count(v, TagAddress) > 1 || count(v, TagAddress) == 1 && v[1].Tag != TagAddress {
			return ErrInvalid
		}
	case TagEventDownload:
		if v[0].Tag != TagEventList || len(v[0].Value) != 1 || count(v, TagEventList) != 1 || v[1].Tag != TagDevices || len(v[1].Value) != 2 || v[1].Value[1] != byte(UICC) {
			return ErrInvalid
		}
		src := Device(v[1].Value[0])
		if src != Terminal && src != Network && src != Display && (src < 0x31 || src > 0x3f) {
			return ErrInvalid
		}
		return validateEvent(v[0].Value[0], src, v[2:])
	case TagTimerExpiration:
		if _, _, ok := e.Timer(); !ok {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

// ParseEnvelope decodes one D1, D6 or D7 object (ETSI TS 102 223 V19.0.0
// §§7.4–5 and 3GPP TS 31.111 V19.4.0 §7.1.1.2).
func ParseEnvelope(b []byte) (Envelope, error) {
	tag, items, err := unwrap(b)
	if err != nil {
		return Envelope{}, err
	}
	e := Envelope{tag, items}
	if err = e.Validate(); err != nil {
		return Envelope{}, err
	}
	return e, nil
}

func (e Envelope) MarshalBinary() ([]byte, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	return wrap(e.Tag, e.Objects)
}

// Command builds the ENVELOPE APDU without Le per TS 102 221
// V18.4.0 §11.2.2. Set Le on the result when a response is expected.
func (e Envelope) Command() (apdu.Command, error) {
	b, err := e.MarshalBinary()
	if err != nil {
		return apdu.Command{}, err
	}
	return command(apdu.INSEnvelope, b)
}
