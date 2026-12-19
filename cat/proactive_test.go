package cat

import (
	"bytes"
	"errors"
	"net/netip"
	"testing"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/ctlv"
	"github.com/gomaja-labs/go-uicc/ef/usim"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

const (
	refreshWire  = "D0128103010101820281821207013F007FFF6F07"
	steeringWire = "D010810301010782028182F20502F8514800"
	sendWire     = "D00E810302430182028123B603112233"
	resultWire   = "810301010182028281830100"
)

func TestRefreshModes(t *testing.T) {
	for q := RefreshMode(0); q <= 10; q++ {
		o := RefreshOptions{Mode: q}
		switch q {
		case FileChangeNotification, InitFileChange, SessionReset:
			o.Files = []fs.Path{{fs.MF, fs.ADF, fs.EFIMSI}}
		case SteeringOfRoaming:
			o.Networks = []usim.PLMNwAcT{{PLMN: usim.PLMN{MCC: "208", MNC: "15"}, AcT: usim.EUTRAN | usim.NR}}
		case SteeringIWLAN:
			o.PLMNs = []usim.PLMN{{MCC: "208", MNC: "15"}}
		case ApplicationUpdate:
			o.AID = aid.USIM
			o.ApplicationData = []byte{1, 2}
		}
		p, err := Refresh(1, o)
		if err != nil {
			t.Fatal(q, err)
		}
		if q == 1 {
			testutil.Wire(t, p, testutil.Hex(refreshWire))
		}
		if q == 7 {
			testutil.Wire(t, p, testutil.Hex(steeringWire))
		}
		b, err := p.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		x, err := ParseProactive(b)
		if err != nil || x.Details != p.Details {
			t.Fatal(x, err)
		}
		testutil.Wire(t, x, b)
		got, err := x.RefreshOptions()
		if err != nil || got.Mode != q || len(got.Files) != len(o.Files) || len(got.Networks) != len(o.Networks) || got.AID != o.AID || !bytes.Equal(got.ApplicationData, o.ApplicationData) {
			t.Errorf("%+v %v", got, err)
		}
	}
	for _, o := range []RefreshOptions{{Mode: 11}, {Mode: FileChangeNotification}, {Mode: SessionReset}, {Mode: SteeringOfRoaming}, {Mode: SteeringIWLAN}, {Mode: ApplicationUpdate}, {Mode: ApplicationUpdate, AID: aid.USIM, Files: []fs.Path{{fs.MF, fs.EFICCID}}}, {Mode: UICCReset, ApplicationData: []byte{1}}} {
		if _, err := Refresh(1, o); err == nil {
			t.Error(o)
		}
	}
}

func TestFileList(t *testing.T) {
	wire := testutil.Hex("033F002FE23F007FFF6F073F007F106F53")
	paths, err := ParseFileList(wire)
	if err != nil || len(paths) != 3 || paths[1].String() != "3F00/7FFF/6F07" {
		t.Fatal(paths, err)
	}
	b, err := MarshalFileList(paths)
	if err != nil || !bytes.Equal(b, wire) {
		t.Error(b, err)
	}
	for _, s := range []string{"", "00", "013F00", "013F002F", "017FFF6F07", "023F002FE2", "013F002FE23F002F00"} {
		if _, err := ParseFileList(testutil.Hex(s)); err == nil {
			t.Error(s)
		}
	}
}

func TestBIP(t *testing.T) {
	open, err := OpenChannel(1, OpenOptions{Qualifier: 1, Bearer: []byte{3}, BufferSize: 1024, Protocol: TCPRemote, Port: 443, Destination: netip.MustParseAddr("192.0.2.1")})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, open, testutil.Hex("D01C810301400182028182B50103B9020400BC030201BBBE0521C0000201"))
	info, err := open.OpenOptions()
	if err != nil || info.Port != 443 || info.Destination.String() != "192.0.2.1" || info.BufferSize != 1024 {
		t.Fatal(info, err)
	}
	send, err := SendData(2, 3, true, testutil.Hex("112233"))
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, send, testutil.Hex(sendWire))
	recv, err := ReceiveData(3, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, recv, testutil.Hex("D00C810303420082028121B70110"))
	closeCmd, err := CloseChannel(4, 7, false)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, closeCmd, testutil.Hex("D009810304410082028127"))
	status, err := GetChannelStatus(5)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, status, testutil.Hex("D009810305440082028182"))
	c := ChannelStatus{Channel: 3, State: Established, Info: 5}
	obj, err := c.Object()
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, obj, testutil.Hex("B8028305"))
	got, err := ParseChannelStatus(obj)
	if err != nil || got != c {
		t.Fatal(got, err)
	}
	for _, ch := range []byte{0, 8, 255} {
		if _, err := CloseChannel(1, ch, false); err == nil {
			t.Error(ch)
		}
	}
	if _, err := OpenChannel(1, OpenOptions{Bearer: []byte{3}, BufferSize: 64, Protocol: TCPRemote}); err == nil {
		t.Fatal("missing destination")
	}
	if _, err := SendData(1, 1, false, nil); err == nil {
		t.Error("empty data")
	}
}

func TestSMAndLocalInfo(t *testing.T) {
	p, err := SendSM(6, 0, nil, []byte{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, p, testutil.Hex("D00D8103061300820281838B020102"))
	q, err := ProvideLocalInfo(7, 3)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, q, testutil.Hex("D009810307260382028182"))
	for _, n := range []byte{0, 255} {
		if _, err := ProvideLocalInfo(n, 0); err == nil {
			t.Error(n)
		}
	}
}

func TestResult(t *testing.T) {
	p, err := ParseProactive(testutil.Hex(refreshWire))
	if err != nil {
		t.Fatal(err)
	}
	c, err := TerminalResponse(p.Details, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, c, testutil.Hex("801400000C"+resultWire))
	tr, err := ParseTerminalResponse(c.Data)
	if err != nil || tr.Details != p.Details || tr.Result != 0 {
		t.Fatal(tr, err)
	}
	testutil.Wire(t, tr, testutil.Hex(resultWire))
	p.Details.ComprehensionRequired = false
	c, err = TerminalResponse(p.Details, 0x20, []byte{1})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, c, testutil.Hex("801400000D01030101018202828183022001"))
	if _, err := TerminalResponse(p.Details, 0x20, nil); err == nil {
		t.Fatal("cause omitted")
	}
	for _, s := range []string{"", "D000", "810301010182028182830100", "8103010101820282818300", "810301010182028281830100830100"} {
		if _, err := ParseTerminalResponse(testutil.Hex(s)); err == nil {
			t.Error(s)
		}
	}
}

func FuzzProactive(f *testing.F) {
	for _, s := range []string{refreshWire, steeringWire, sendWire, "D000", "D009810307260382028182"} {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := ParseProactive(b)
		if err != nil {
			return
		}
		r, err := p.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		v, err := ParseProactive(r)
		if err != nil {
			t.Fatal(err)
		}
		testutil.Wire(t, v, r)
	})
}

func FuzzFileList(f *testing.F) {
	f.Add(testutil.Hex("023F002FE23F007FFF6F07"))
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := ParseFileList(b)
		if err != nil {
			return
		}
		v, err := MarshalFileList(p)
		if err != nil || !bytes.Equal(v, b) {
			t.Fatal(err)
		}
	})
}

func FuzzResult(f *testing.F) {
	f.Add(testutil.Hex(resultWire))
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := ParseTerminalResponse(b)
		if err != nil {
			return
		}
		r, err := p.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		v, err := ParseTerminalResponse(r)
		if err != nil {
			t.Fatal(err)
		}
		testutil.Wire(t, v, r)
	})
}

func FuzzChannelStatus(f *testing.F) {
	f.Add([]byte{0x81, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := ParseChannelStatus(ctlv.TLV{Tag: TagChannelStatus, Value: b})
		if err != nil {
			return
		}
		v, err := p.Object()
		if err != nil || !bytes.Equal(v.Value, b) {
			t.Fatal(err)
		}
	})
}

func TestMissingDetails(t *testing.T) {
	// TS 102 223 V19.0.0 §6.8.1. The error concerns the most recent FETCH.
	d := CommandDetails{ComprehensionRequired: true}
	for _, result := range []byte{0x20, 0x31, 0x32, 0x36} {
		var extra []byte
		if result == 0x20 {
			extra = []byte{0}
		}
		c, err := TerminalResponse(d, result, extra)
		if err != nil {
			t.Fatalf("%02x: %v", result, err)
		}
		r, err := ParseTerminalResponse(c.Data)
		if err != nil || r.Details != d || r.Result != result {
			t.Fatal(r, err)
		}
	}
	for _, result := range []byte{0, 0x21, 0x30, 0x33, 0x37} {
		if _, err := TerminalResponse(d, result, []byte{0}); err == nil {
			t.Errorf("accepted result %02x", result)
		}
	}
	for _, d := range []CommandDetails{{Type: CmdRefresh}, {Qualifier: 1}} {
		if _, err := TerminalResponse(d, 0x32, nil); err == nil {
			t.Errorf("accepted incomplete details %+v", d)
		}
	}
}

func TestTerminalResponseLength(t *testing.T) {
	r := Response{Details: CommandDetails{Number: 1, Type: CmdRefresh}}
	for _, n := range []int{apdu.MaxLc - 12, apdu.MaxLc, apdu.MaxLc + 1} {
		r.Additional = make([]byte, n)
		if _, err := r.MarshalBinary(); !errors.Is(err, apdu.ErrLength) {
			t.Fatal(n, err)
		}
	}
}

func TestResultCauses(t *testing.T) {
	d := CommandDetails{Number: 1, Type: CmdSendSM}
	for _, result := range []byte{0x20, 0x21, 0x26, 0x28, 0x34, 0x35, 0x37, 0x38, 0x39, 0x3a, 0x3c, 0x3d} {
		if _, err := TerminalResponse(d, result, nil); err == nil {
			t.Errorf("%02X accepted without cause", result)
		}
		if _, err := TerminalResponse(d, result, []byte{0}); err != nil {
			t.Errorf("%02X with cause: %v", result, err)
		}
	}
}

// Annex C bounds the BER value. The APDU bounds include the BER header.
func TestCATLengthBoundaries(t *testing.T) {
	for _, tc := range []struct {
		n       int
		header  string
		payload int
	}{
		{127, "D17F820283818B79", 121},
		{128, "D18180820283818B7A", 122},
		{252, "D181FC820283818B81F5", 245},
		{253, "D181FD820283818B81F6", 246},
		{255, "D181FF820283818B81F8", 248},
		{256, "D1820100820283818B81F9", 249},
	} {
		body := make([]byte, tc.payload)
		wire := append(testutil.Hex(tc.header), body...)
		env, err := SMSPP(nil, body)
		if err != nil {
			t.Fatal(err)
		}
		_, parseErr := ParseEnvelope(wire)
		if tc.n > 255 {
			if _, err = env.MarshalBinary(); !errors.Is(err, apdu.ErrLength) || !errors.Is(parseErr, apdu.ErrLength) {
				t.Error(tc.n, err, parseErr)
			}
			continue
		}
		if parseErr != nil {
			t.Fatal(tc.n, parseErr)
		}
		testutil.Wire(t, env, wire)
		if _, err = env.Command(); (err == nil) != (len(wire) <= 255) {
			t.Error(tc.n, err)
		}
	}
	for _, n := range []int{243, 244} {
		// Nine header octets and three octets of tag and length.
		p, err := SendSM(1, 0, nil, make([]byte, n))
		if err != nil {
			t.Fatal(err)
		}
		wire := testutil.Hex("D081FF8103011300820281838B81F3")
		if n == 244 {
			wire = testutil.Hex("D08201008103011300820281838B81F4")
		}
		wire = append(wire, make([]byte, n)...)
		_, parseErr := ParseProactive(wire)
		if n == 243 {
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			testutil.Wire(t, p, wire)
		} else if _, err = p.MarshalBinary(); !errors.Is(err, apdu.ErrLength) || !errors.Is(parseErr, apdu.ErrLength) {
			t.Fatal(err, parseErr)
		}
	}
	for _, prefix := range []string{"D1820007", "D183000007", "D18400000007"} {
		if _, err := ParseEnvelope(testutil.Hex(prefix + "820283818B0100")); err == nil {
			t.Error(prefix)
		}
	}
}

func TestTerminalResponseShortAPDU(t *testing.T) {
	for _, n := range []int{240, 241} {
		extra := required(TagAlpha, make([]byte, n)...)
		_, err := TerminalResponse(CommandDetails{Number: 1, Type: CmdRefresh, Qualifier: 1, ComprehensionRequired: true}, 0, nil, extra)
		wire := append(testutil.Hex(resultWire+"8581"), byte(n))
		wire = append(wire, make([]byte, n)...)
		_, parseErr := ParseTerminalResponse(wire)
		if (err == nil) != (len(wire) <= 255) || (parseErr == nil) != (len(wire) <= 255) {
			t.Fatalf("%d bytes: %v, %v", len(wire), err, parseErr)
		}
	}
}
