package usim

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/eftest"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

const (
	pnn    = "430685E8329BFD0645039800418003804E2DFFFF"
	opl    = "02F8D10000FFFE02FF"
	msisdn = "4142FFFF 04912143F5 FFFFFFFFFFFFFF FFFF"
	smsp   = "4142FFFF E0 05912143F5FFFFFFFFFFFFFF 03918967FFFFFFFFFFFFFFFF 0000AA"
)

func TestNetworkNames(t *testing.T) {
	v := eftest.Check(t, ParsePNN, fs.EFPNN, pnn, "43028141")
	if v.Full.Text != "hello" || v.Full.UCS2 || v.Short == nil || !v.Short.AddCountry || !v.Short.UCS2 || v.Short.Text != "A" || v.Additional == nil || v.Additional.Text != "中" {
		t.Fatal(v)
	}
	o := eftest.Check(t, ParseOPL, fs.EFOPL, opl, "02F8510001000201")
	if o.Network.String() != "208-1D" || !o.Matches(PLMN{"208", "15"}, 100) || o.Matches(PLMN{"208", "25"}, 100) || o.Matches(PLMN{"208", "15"}, 65535) || o.PNNRecord != 2 {
		t.Error(o)
	}
	eftest.Reject(t, ParsePNN, "", "4302", "450180", "430190430190", "43020101", "4301A0", "43029000", "43038100", "430180FF00")
	eftest.Reject(t, ParseOPL, "", "02F8D10001000002", "02F8A10000FFFE02", "02F8010000FFFEFF", "02F8010000FFFE0101")
}

func TestPhoneRecords(t *testing.T) {
	m := eftest.Check(t, ParseMSISDN, fs.EFMSISDN, msisdn, strings.Repeat("FF", 14))
	if m.Alpha.Text != "AB" || m.Number == nil || m.Number.TONNPI != 0x91 || m.Number.Value != "12345" || m.Extension != nil || m.Capability != nil {
		t.Fatal(m)
	}
	s := eftest.Check(t, ParseSMSP, fs.EFSMSP, smsp, strings.Repeat("FF", 28))
	if s.Alpha.Text != "AB" || s.Destination == nil || s.Destination.Value != "12345" || s.ServiceCentre == nil || s.ServiceCentre.Value != "9876" || s.PID == nil || *s.PID != 0 || s.Validity == nil || *s.Validity != 0xaa {
		t.Fatal(s)
	}
	b, err := s.MarshalSize(40)
	if err != nil || !ef.AllFF(b[2:12]) || !bytes.Equal(b[12:], testutil.Hex(smsp)[4:]) {
		t.Fatal(b, err)
	}
	s.Destination = &Address{TONNPI: 0xd0, Value: "hello"}
	b, err = s.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	a, err := ParseSMSP(b)
	if err != nil || a.Destination.Value != "hello" || b[5] != 9 {
		t.Fatal(a, err)
	}
	eftest.Reject(t, ParseMSISDN, "", "0C91"+strings.Repeat("FF", 12), "0391AF01"+strings.Repeat("FF", 10))
	eftest.Reject(t, ParseSMSP, "", "FF01"+strings.Repeat("FF", 26), "FEFF"+strings.Repeat("FF", 26), "E0"+strings.Repeat("00", 27))
}

func FuzzPNN(f *testing.F)    { eftest.Fuzz(f, ParsePNN, pnn, "43028141") }
func FuzzOPL(f *testing.F)    { eftest.Fuzz(f, ParseOPL, opl) }
func FuzzMSISDN(f *testing.F) { eftest.Fuzz(f, ParseMSISDN, msisdn, strings.Repeat("FF", 14)) }
func FuzzSMSP(f *testing.F) {
	eftest.Fuzz(f, ParseSMSP, smsp, strings.Repeat("FF", 28), "FE09D1E8329BFD06"+strings.Repeat("FF", 20))
}

func TestDiallingSymbols(t *testing.T) {
	b := testutil.Hex("0391BADC" + strings.Repeat("FF", 10))
	v, err := ParseMSISDN(b)
	if err != nil || v.Number == nil || v.Number.Value != "*#ab" {
		t.Fatal(v, err)
	}
	testutil.Wire(t, v, b)
	b[3] = 0xFE
	if _, err = ParseMSISDN(b); err == nil {
		t.Fatal("reserved E accepted")
	}
	v.Number.Value = "123c"
	if _, err = v.MarshalBinary(); err == nil {
		t.Fatal("reserved E encoded")
	}
	sms := SMSP{Destination: &Address{TONNPI: 0x91, Value: "*#abc"}}
	wire, err := sms.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	x, err := ParseSMSP(wire)
	if err != nil || x.Destination == nil || x.Destination.Value != "*#abc" {
		t.Fatal(x, err)
	}
}

func TestMSISDNReferences(t *testing.T) {
	v := MSISDN{Number: &Address{TONNPI: 0x91, Value: "12345"}}
	raw := testutil.Hex(msisdn)[4:]
	testutil.Wire(t, v, raw)
	for _, i := range []int{12, 13} {
		ref := new(byte)
		if i == 12 {
			v.Capability = ref
		} else {
			v.Extension = ref
		}
		if _, err := v.MarshalBinary(); err == nil {
			t.Errorf("encoded zero reference at %d", i)
		}
		for _, id := range []byte{1, 254} {
			*ref = id
			raw[i] = id
			testutil.Wire(t, v, raw)
			parsed, err := ParseMSISDN(raw)
			if err != nil || len(ef.Diff(v, parsed)) != 0 {
				t.Fatal(parsed, err)
			}
		}
		b := bytes.Clone(raw)
		b[i] = 0
		if _, err := ParseMSISDN(b); err == nil {
			t.Errorf("accepted zero reference at %d", i)
		}
	}
}

func TestSMSPAlphanumericNPI(t *testing.T) {
	v := SMSP{Destination: &Address{TONNPI: 0xd0, Value: "hello"}}
	raw, err := v.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	for npi := byte(1); npi <= 15; npi++ {
		raw[2] = 0xd0 | npi
		v.Destination.TONNPI = raw[2]
		if _, err := v.MarshalBinary(); err == nil {
			t.Errorf("authored %02X", raw[2])
		}
		got, err := ParseSMSP(raw)
		if err != nil || got.Destination == nil || *got.Destination != *v.Destination {
			t.Fatal(got, err)
		}
		testutil.Wire(t, got, raw)
		got.Destination.Value = "other"
		if _, err := got.MarshalBinary(); err == nil {
			t.Errorf("changed destination with %02X", raw[2])
		}
	}
}

func TestMSISDNUnusedReference(t *testing.T) {
	unused := byte(0xff)
	for _, v := range []MSISDN{{Capability: &unused}, {Extension: &unused}} {
		if _, err := v.MarshalBinary(); err == nil {
			t.Error("explicit reference silently decoded as absent")
		}
	}
}

func FuzzPhoneRecordPadding(f *testing.F) {
	f.Add(testutil.Hex(msisdn), false, byte(8))
	f.Add(testutil.Hex(smsp), true, byte(1))
	f.Add(bytes.Repeat([]byte{0xff}, 14), false, byte(241))
	f.Fuzz(func(t *testing.T, raw []byte, sms bool, extra byte) {
		if len(raw) > 255 {
			return
		}
		in := bytes.Clone(raw)
		width := 14
		var file ef.File
		var err error
		if sms {
			width = 28
			file, err = ParseSMSP(in)
		} else {
			file, err = ParseMSISDN(in)
		}
		if err != nil {
			return
		}
		clear(in)
		n := min(255, len(raw)+int(extra))
		tpl := fcp.Template{FileDescriptor: fcp.FileDescriptor{Structure: fcp.LinearFixed, RecordCount: 1, RecordLength: n}, FID: file.Format().FID, FileSize: n}
		b, err := ef.MarshalFor(file, tpl)
		if err != nil || !bytes.Equal(b[n-width:], raw[len(raw)-width:]) || !ef.AllFF(b[len(raw)-width:n-width]) {
			t.Fatal("tail or filler changed", err)
		}
		clear(b)
		again, err := file.MarshalBinary()
		if err != nil || !bytes.Equal(again[len(raw)-width:], raw[len(raw)-width:]) {
			t.Fatal("record aliases input or output", err)
		}
	})
}
