package usim

import (
	"slices"
	"testing"
	"time"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/eftest"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

const (
	c2tSPN     = "0147534D411154455354FFFFFFFFFFFFFF"
	c2tUST     = "9EFFBF1DFFBE0083410310010400007E"
	c2tAD      = "80000002"
	mudiSPN    = "00636F6D69756DFFFFFFFFFFFFFFFFFFFF"
	mudiHPPLMN = "05"
	mudiAD     = "00000002"
)

func TestHardwareSPN(t *testing.T) {
	c := eftest.Check(t, ParseSPN, fs.EFSPN, c2tSPN, mudiSPN)
	raw, err := c.Name.MarshalBinary()
	if err != nil || c.DisplayCondition != 1 || c.Name.Text != "GSMA_TEST" || string(raw) != "GSMA\x11TEST" {
		t.Fatal(c, raw, err)
	}
	m := eftest.Check(t, ParseSPN, fs.EFSPN, mudiSPN, c2tSPN)
	if m.DisplayCondition != 0 || m.Name.Text != "comium" {
		t.Fatal(m)
	}
	for _, wire := range []string{"01804E2D6587FFFFFFFFFFFFFFFFFFFFFF", "0181021395FFFFFFFFFFFFFFFFFFFFFFFF", "0182024E008180FFFFFFFFFFFFFFFFFFFF"} {
		v, err := ParseSPN(testutil.Hex(wire))
		if err != nil {
			t.Error(wire, err)
			continue
		}
		testutil.Wire(t, v, testutil.Hex(wire))
	}
	if _, err := (SPN{Name: ef.Alpha{Text: "12345678901234567"}}).MarshalBinary(); err == nil {
		t.Error("name overrun")
	}
}

func TestHardwareUST(t *testing.T) {
	v := eftest.Check(t, ParseUST, fs.EFUST, c2tUST, "00")
	want := []int{2, 3, 4, 5, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 24, 25, 27, 28, 29, 33, 34, 35, 36, 37, 38, 39, 40, 42, 43, 44, 45, 46, 48, 57, 58, 64, 65, 71, 73, 74, 85, 89, 99, 122, 123, 124, 125, 126, 127}
	if !slices.Equal(v.Enabled(), want) || !v.Service(28) || ServiceSMSPP != 28 {
		t.Error(v.Enabled())
	}
	for i := -1; i <= 130; i++ {
		if v.Service(i) != slices.Contains(want, i) {
			t.Error(i)
		}
	}
	enabled := eftest.Check(t, ParseEST, fs.EFEST, "07", "00")
	if !enabled.Service(3) || enabled.Service(4) {
		t.Fatal(enabled)
	}
}

func TestHardwareADAndPeriod(t *testing.T) {
	c := eftest.Check(t, ParseAD, fs.EFAD, c2tAD, mudiAD)
	m := eftest.Check(t, ParseAD, fs.EFAD, mudiAD, c2tAD)
	if c.Mode != TypeApproval || TypeApproval != 0x80 || m.Mode != Normal || c.MNCLength != 2 || m.MNCLength != 2 {
		t.Fatal(c, m)
	}
	h := eftest.Check(t, ParseHPPLMN, fs.EFHPPLMN, mudiHPPLMN, "00")
	if h.Minutes() != 30 || h.Period() != 30*time.Minute {
		t.Fatal(h)
	}
	if HPPLMN(0).Minutes() != 0 || HPPLMN(80).Minutes() != 480 || HPPLMN(81).Minutes() != 60 || HPPLMN(41).IoTPeriod() != 84*time.Hour || HPPLMN(255).IoTPeriod() != 72*time.Hour {
		t.Fatal("period")
	}
	eftest.Check(t, ParseEHPLMNPI, fs.EFEHPLMNPI, "01", "02")
	eftest.Check(t, ParseLRPLMNSI, fs.EFLRPLMNSI, "00", "01")
}

func TestIMSI(t *testing.T) {
	v := eftest.Check(t, ParseIMSI, fs.EFIMSI, "080910101032547698", "0831016210325476F8")
	if v.Digits != "001010123456789" {
		t.Error(v)
	}
	even, err := ParseIMSI(testutil.Hex("0831016210325476F8"))
	if err != nil || even.Digits != "31026012345678" {
		t.Fatal(even, err)
	}
	p, err := even.HomePLMN(AD{MNCLength: 3})
	if err != nil || p.String() != "310-260" {
		t.Fatal(p, err)
	}
	if _, err := even.HomePLMN(AD{}); err == nil {
		t.Error("guessed MNC length")
	}
	testutil.Wire(t, IMSI{"001010"}, testutil.Hex("04011010F0FFFFFFFF"))
}

func TestBadIdentity(t *testing.T) {
	eftest.Reject(t, ParseIMSI, "", "000000000000000000", "080110101032547698", "080A10101032547698", "090910101032547698", "04011010F0FFFFFF00", "04011A10F0FFFFFFFF")
	eftest.Reject(t, ParseAD, "000000", "00000001", "99000002")
	eftest.Reject(t, ParseSPN, "", "FF", "000011FF41112233445566778899001122")
	eftest.Reject(t, ParseHPPLMN, "", "0001")
	eftest.Reject(t, ParseUST, "")
	eftest.Reject(t, ParseEST, "")
	eftest.Reject(t, ParseEHPLMNPI, "", "03")
	eftest.Reject(t, ParseLRPLMNSI, "", "02")
}

func FuzzIMSI(f *testing.F)     { eftest.Fuzz(f, ParseIMSI, "080910101032547698", "0831016210325476F8") }
func FuzzAD(f *testing.F)       { eftest.Fuzz(f, ParseAD, c2tAD, mudiAD) }
func FuzzUST(f *testing.F)      { eftest.Fuzz(f, ParseUST, c2tUST) }
func FuzzEST(f *testing.F)      { eftest.Fuzz(f, ParseEST, "07") }
func FuzzHPPLMN(f *testing.F)   { eftest.Fuzz(f, ParseHPPLMN, mudiHPPLMN) }
func FuzzEHPLMNPI(f *testing.F) { eftest.Fuzz(f, ParseEHPLMNPI, "00", "01", "02") }
func FuzzLRPLMNSI(f *testing.F) { eftest.Fuzz(f, ParseLRPLMNSI, "00", "01") }
func FuzzSPN(f *testing.F) {
	eftest.Fuzz(f, ParseSPN, c2tSPN, mudiSPN, "01804E2D6587FFFFFFFFFFFFFFFFFFFFFF")
}
