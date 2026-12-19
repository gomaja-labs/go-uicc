// Package cat encodes Card Application Toolkit objects and their APDU
// wrappers (ETSI TS 102 223 V19.0.0, 3GPP TS 31.111 V19.4.0).
// The package never executes a proactive command.
package cat

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/ctlv"
)

// Object numbers exclude the CR bit (ETSI TS 101 220 V19.1.0 table
// 7.23 and 3GPP TS 31.111 V19.4.0 §9.3).
const (
	TagDetails           ctlv.Tag = 0x01
	TagDevices           ctlv.Tag = 0x02
	TagResult            ctlv.Tag = 0x03
	TagAlpha             ctlv.Tag = 0x05
	TagAddress           ctlv.Tag = 0x06
	TagSMSPointToPoint   ctlv.Tag = 0x0B
	TagText              ctlv.Tag = 0x0D
	TagFileList          ctlv.Tag = 0x12
	TagLocation          ctlv.Tag = 0x13
	TagIMEI              ctlv.Tag = 0x14
	TagEventList         ctlv.Tag = 0x19
	TagLocationStatus    ctlv.Tag = 0x1B
	TagTimerID           ctlv.Tag = 0x24
	TagTimerValue        ctlv.Tag = 0x25
	TagDateTime          ctlv.Tag = 0x26
	TagLanguage          ctlv.Tag = 0x2D
	TagAID               ctlv.Tag = 0x2F
	TagBearer            ctlv.Tag = 0x35
	TagData              ctlv.Tag = 0x36
	TagDataLength        ctlv.Tag = 0x37
	TagChannelStatus     ctlv.Tag = 0x38
	TagBufferSize        ctlv.Tag = 0x39
	TagRefreshData       ctlv.Tag = 0x3B
	TagTransport         ctlv.Tag = 0x3C
	TagOtherAddress      ctlv.Tag = 0x3E
	TagNetworkAccessName ctlv.Tag = 0x47
	TagPLMNwAcTList      ctlv.Tag = 0x72
	TagSORCMCI           ctlv.Tag = 0x74
	TagPLMNList          ctlv.Tag = 0x79
)

// Device is a TS 102 223 V19.0.0 §8.7 device identity.
type Device byte

const (
	Keypad   Device = 1
	Display  Device = 2
	Earpiece Device = 3
	UICC     Device = 0x81
	Terminal Device = 0x82
	Network  Device = 0x83
)

var ErrInvalid = errors.New("cat: invalid command or data object")

func required(tag ctlv.Tag, v ...byte) ctlv.TLV {
	return ctlv.TLV{Tag: tag, ComprehensionRequired: true, Value: bytes.Clone(v)}
}

func devices(src, dst Device) ctlv.TLV { return required(TagDevices, byte(src), byte(dst)) }

func count(vs []ctlv.TLV, tag ctlv.Tag) int {
	n := 0
	for _, o := range vs {
		if o.Tag == tag {
			n++
		}
	}
	return n
}

func first(vs []ctlv.TLV, tag ctlv.Tag) []byte {
	for _, o := range vs {
		if o.Tag == tag {
			return o.Value
		}
	}
	return nil
}

// ETSI TS 102 223 V19.0.0 annex C, table C.1 permits only short and
// 81 lengths. TS 102 221 V18.4.0 §§10.1.4, 10.1.6 separately limit
// the full command data field to 255 bytes and response data to 256.
const (
	maxBERValue    = 255
	maxCommandData = 255
)

func wrap(tag bertlv.Tag, objects []ctlv.TLV) ([]byte, error) {
	raw, err := ctlv.Marshal(objects)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxBERValue {
		return nil, apdu.ErrLength
	}
	return (bertlv.TLV{Tag: tag, Value: raw}).MarshalBinary()
}

func unwrap(b []byte) (bertlv.Tag, []ctlv.TLV, error) {
	// One tag octet and at most two length octets. Reject long forms
	// before handing the input to the general BER decoder.
	if len(b) > 3+maxBERValue || len(b) >= 2 && b[1] > 0x81 {
		return 0, nil, apdu.ErrLength
	}
	obj, err := bertlv.ParseOne(b)
	if err != nil {
		return 0, nil, fmt.Errorf("cat: %w", err)
	}
	items, err := ctlv.Parse(obj.Value)
	if err != nil {
		return 0, nil, fmt.Errorf("cat: %w", err)
	}
	return obj.Tag, items, nil
}

func command(ins byte, b []byte) (apdu.Command, error) {
	if len(b) == 0 || len(b) > maxCommandData {
		return apdu.Command{}, apdu.ErrLength
	}
	return apdu.Command{CLA: 0x80, INS: ins, Data: b}, nil
}

// Fetch requests the proactive command advertised by 91xx. Pass the
// decoded length (1–256) from StatusWord.Length (§11.2.3 of ETSI
// TS 102 221 V18.4.0).
func Fetch(le int) (apdu.Command, error) {
	if le < 1 || le > 256 {
		return apdu.Command{}, apdu.ErrLength
	}
	return apdu.Command{CLA: 0x80, INS: apdu.INSFetch, Le: le}, nil
}
