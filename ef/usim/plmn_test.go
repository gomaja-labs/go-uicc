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

const c2tFPLMN = "02F851FFFFFFFFFFFFFFFFFF"

func TestPLMN(t *testing.T) {
	for s, want := range map[string]string{"02F851": "208-15", "130062": "310-260", "00F110": "001-01", "000100": "001-000", "42F618": "246-81"} {
		p, err := ParsePLMN(testutil.Hex(s))
		if err != nil || p.String() != want {
			t.Error(s, p, err)
		}
		testutil.Wire(t, p, testutil.Hex(s))
	}
	eftest.Reject(t, ParsePLMN, "", "1234", "1AF000", "010AF0", "00F1FF", "FFFFFF", "00000000")
	for _, p := range []PLMN{{"01", "02"}, {"208", "X1"}, {"20D", "00"}, {"123", "1"}} {
		if _, err := p.MarshalBinary(); err == nil {
			t.Error(p)
		}
	}
}

func TestForbiddenAndEquivalent(t *testing.T) {
	v := eftest.Check(t, ParseFPLMN, fs.EFFPLMN, c2tFPLMN, "FFFFFF 02F810 FFFFFF FFFFFF")
	if len(v.Entries) != 1 || v.Entries[0].String() != "208-15" {
		t.Fatal(v)
	}
	other, err := ParseFPLMN(testutil.Hex("FFFFFF FFFFFF 02F851 FFFFFF"))
	if err != nil || len(ef.Diff(v, other)) != 0 {
		t.Fatal(other, err)
	}
	testutil.Wire(t, other, testutil.Hex("FFFFFF FFFFFF 02F851 FFFFFF"))
	eftest.Check(t, ParseEHPLMN, fs.EFEHPLMN, "02F851FFFFFF", "130062")
	eftest.Reject(t, ParseFPLMN, "", "02F851", "02F851FFFFFFFFFFFFFFFF")
	eftest.Reject(t, ParseEHPLMN, "", "1234", "F00000")
}

var selector = "02F851C8801300624000" + strings.Repeat("FFFFFFFFFF", 6)

func TestSelectors(t *testing.T) {
	alt := "130062400002F851C880" + strings.Repeat("FFFFFF0000", 6)
	v := eftest.Check(t, ParsePLMNwAcT, fs.EFPLMNwAcT, selector, alt)
	o := eftest.Check(t, ParseOPLMNwAcT, fs.EFOPLMNwAcT, selector, alt)
	eftest.Check(t, ParseHPLMNwAcT, fs.EFHPLMNwAcT, "02F8514000", "02F8518000")
	if len(v.Entries) != 2 || v.Entries[0].PLMN.String() != "208-15" || v.Entries[0].AcT != UTRAN|EUTRAN|NR|GSM || o.Entries[1].AcT != EUTRAN {
		t.Fatal(v, o)
	}
	if !v.Entries[0].AcT.Has(NR) || v.Entries[1].AcT.Has(NR) {
		t.Fatal(v.Entries)
	}
	padded, err := ParsePLMNwAcT(testutil.Hex(selector + "FFFFFF0000"))
	if err != nil || len(v.SemanticDiff(padded)) != 0 {
		t.Fatal(padded, err)
	}
	padded.Entries[0].AcT = GSM
	if len(v.SemanticDiff(padded)) != 1 {
		t.Fatal(v.SemanticDiff(padded))
	}
	padded.Entries[0] = padded.Entries[1]
	padded.Entries[1] = v.Entries[0]
	if len(v.SemanticDiff(padded)) == 0 {
		t.Error("priority change lost")
	}
	tpl := fcp.Template{FID: v.ID, FileDescriptor: fcp.FileDescriptor{Structure: fcp.Transparent}, FileSize: 41}
	if _, err := ef.MarshalFor(v, tpl); err == nil {
		t.Error("odd size")
	}
	raw, err := MarshalAccessList(v.Entries)
	if err != nil || !bytes.Equal(raw, testutil.Hex(selector)[:10]) {
		t.Fatal(raw, err)
	}
	eftest.Reject(t, ParseAccessList, "FFFFFF0000", "11111111")
	eftest.Reject(t, ParsePLMNwAcT, "", "02F8514000", selector+"00")
	eftest.Reject(t, ParseOPLMNwAcT, "", selector[:len(selector)-2])
	eftest.Reject(t, ParseHPLMNwAcT, "", "02F85140", "02A851C000")
}

func FuzzPLMN(f *testing.F) {
	f.Add(testutil.Hex("02F851"))
	f.Add(testutil.Hex("130062"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if p, err := ParsePLMN(b); err == nil {
			testutil.Wire(t, p, b)
		}
	})
}

func FuzzAccessList(f *testing.F) {
	f.Add(testutil.Hex("02F851C880"))
	f.Fuzz(func(t *testing.T, b []byte) {
		v, err := ParseAccessList(b)
		if err != nil {
			return
		}
		r, err := MarshalAccessList(v)
		if err != nil || !bytes.Equal(b, r) {
			t.Fatal(r, err)
		}
	})
}

func FuzzFPLMN(f *testing.F)     { eftest.Fuzz(f, ParseFPLMN, c2tFPLMN, "FFFFFF 02F851 FFFFFF FFFFFF") }
func FuzzEHPLMN(f *testing.F)    { eftest.Fuzz(f, ParseEHPLMN, "02F851FFFFFF") }
func FuzzPLMNwAcT(f *testing.F)  { eftest.Fuzz(f, ParsePLMNwAcT, selector) }
func FuzzOPLMNwAcT(f *testing.F) { eftest.Fuzz(f, ParseOPLMNwAcT, selector) }
func FuzzHPLMNwAcT(f *testing.F) { eftest.Fuzz(f, ParseHPLMNwAcT, "02F8514000") }
