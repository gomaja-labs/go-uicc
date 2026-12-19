package uicc

import (
	"testing"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/eftest"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

const (
	iccid = "981000000000000010F9"
	dir   = "610E4F07A00000008710025003414243FFFF"
	pl    = "656E6672FFFF"
	arr   = "8001019000800102A406830101950108FFFF"
)

func TestMF(t *testing.T) {
	i := eftest.Check(t, ParseICCID, fs.EFICCID, iccid, "981000000000000020F7")
	if i.Digits != "8901000000000000019" || !Luhn(i.Digits) || Luhn("1X") || Luhn("") {
		t.Fatal(i)
	}
	d := eftest.Check(t, ParseDIR, fs.EFDIR, dir, "61094F07A0000000871004FF")
	if d.AID != aid.USIM || d.Label == nil || d.Label.Text != "ABC" {
		t.Error(d)
	}
	l := eftest.Check(t, ParsePL, fs.EFPL, pl, "6172")
	if len(l.Languages) != 2 || l.Languages[0] != "en" || l.Languages[1] != "fr" {
		t.Error(l)
	}
	a := eftest.Check(t, ParseARR, fs.EFARR, arr, "8001019700")
	if len(a.Objects) != 4 || a.Objects[3].Children[0].Tag != 0x83 {
		t.Error(a)
	}
}

func TestInvalid(t *testing.T) {
	eftest.Reject(t, ParseICCID, "", "981000000000000010F8", "98100000000000001019", "98100000000000001AF9")
	eftest.Reject(t, ParseDIR, "", "6100", "61034F0101", "61095007A0000000871002", "61094F07A000000087100200", "610A4F07A0000000871002FF")
	eftest.Reject(t, ParsePL, "", "65", "65FF", "FFFF656E", "2834")
	eftest.Reject(t, ParseARR, "", "FF", "800101", "9000", "80010190008001019700", "800101A0029000")
}

func FuzzICCID(f *testing.F) { eftest.Fuzz(f, ParseICCID, iccid) }
func FuzzDIR(f *testing.F)   { eftest.Fuzz(f, ParseDIR, dir) }
func FuzzPL(f *testing.F)    { eftest.Fuzz(f, ParsePL, pl) }
func FuzzARR(f *testing.F)   { eftest.Fuzz(f, ParseARR, arr) }

func FuzzDecode(f *testing.F) {
	eftest.Dispatch(f, Decode, map[fs.FID]string{fs.EFICCID: iccid, fs.EFPL: pl, fs.EFDIR: dir, fs.EFARR: arr})
}

func TestNestedConditions(t *testing.T) {
	// TS 102 221 V18.4.0 §9.2.4 requires at least two conditions in
	// every OR or AND template, including one nested in another.
	wire := testutil.Hex("800101 A008 9000 AF04 9000 9700")
	rule, err := ParseARR(wire)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, rule, wire)
	eftest.Reject(t, ParseARR, "800101 A006 9000 AF02 9700", "800101 AF07 9000 A003 970100", "800101 AF05 9000 970100")
}

func TestDirectoryEdits(t *testing.T) {
	d := DIR{AID: aid.USIM, Label: &ef.Alpha{Text: "ABC"}, Extra: []bertlv.TLV{{Tag: 0x9f20, Value: []byte{0xff}}}}
	want := testutil.Hex("61124F07A000000087100250034142439F2001FF")
	testutil.Wire(t, d, want)
	v, err := ParseDIR(want)
	if err != nil || len(v.Extra) != 1 || len(ef.Diff(v, d)) != 0 {
		t.Fatal(v, err)
	}
	for _, bad := range []DIR{{}, {AID: aid.ISIM, Size: 256}, {AID: aid.ISIM, Label: &ef.Alpha{Text: "漢"}}, {AID: aid.ISIM, Extra: []bertlv.TLV{{Tag: 0x4f}}}, {AID: aid.ISIM, Extra: []bertlv.TLV{{Tag: 0x50}}}, {AID: aid.ISIM, Extra: []bertlv.TLV{{Tag: 0x51, Value: make([]byte, 117)}}}} {
		if _, err := bad.MarshalBinary(); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	eftest.Reject(t, ParseDIR, "61124F07A00000008710024F07A0000000871004", "610D4F07A000000087100251005000", "610C4F07A000000087100250011B")
}
