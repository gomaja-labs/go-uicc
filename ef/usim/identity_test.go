package usim

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fcp"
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
	// This card advertises 123 without 133. Only the original size is lossless.
	raw := testutil.Hex(c2tUST)
	v, err := ParseUST(raw)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, v, raw)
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
func FuzzEST(f *testing.F)      { eftest.Fuzz(f, ParseEST, "07", "08", "0701") }
func FuzzHPPLMN(f *testing.F)   { eftest.Fuzz(f, ParseHPPLMN, mudiHPPLMN) }
func FuzzEHPLMNPI(f *testing.F) { eftest.Fuzz(f, ParseEHPLMNPI, "00", "01", "02") }
func FuzzLRPLMNSI(f *testing.F) { eftest.Fuzz(f, ParseLRPLMNSI, "00", "01") }
func FuzzSPN(f *testing.F) {
	eftest.Fuzz(f, ParseSPN, c2tSPN, mudiSPN, "01804E2D6587FFFFFFFFFFFFFFFFFFFFFF")
}

func TestServiceProvisioning(t *testing.T) {
	if (UST{}).Validate() == nil || (EST{}).Validate() == nil {
		t.Fatal("empty service table")
	}
	withService := func(n int) UST {
		t.Helper()
		v := UST{Services: make(ef.Services, 17)}
		if err := v.Set(33, true); err != nil {
			t.Fatal(err)
		}
		if err := v.Set(n, true); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, dep := range [][2]int{{46, 45}, {129, 45}, {123, 133}, {125, 124}} {
		v := withService(dep[0])
		if _, err := v.MarshalBinary(); err == nil {
			t.Errorf("authored %d without %d", dep[0], dep[1])
		}
		got, err := ParseUST(v.Services)
		if err != nil {
			t.Fatal(err)
		}
		testutil.Wire(t, got, v.Services)
		if got.ValidateProvisioning(false) == nil {
			t.Errorf("accepted %d without %d", dep[0], dep[1])
		}
		got.Services[0] ^= 1
		if _, err := got.MarshalBinary(); err == nil {
			t.Errorf("edited UST without %d", dep[1])
		}
		if err := v.Set(dep[1], true); err != nil {
			t.Fatal(err)
		}
		testutil.Wire(t, v, v.Services)
	}
	for _, n := range []int{95, 99, 115} {
		v := withService(n)
		if v.Validate() != nil || v.ValidateProvisioning(true) == nil {
			t.Errorf("ISIM conflict for service %d", n)
		}
	}
	for _, raw := range [][]byte{{8}, {0x80}, {7, 1}, {0, 0, 0x80}} {
		v := EST{Services: raw}
		if _, err := v.MarshalBinary(); err == nil {
			t.Errorf("authored reserved EST bits %X", raw)
		}
		got, err := ParseEST(raw)
		if err != nil || !errors.Is(got.Validate(), ef.ErrInvalid) {
			t.Fatal(got, err)
		}
		testutil.Wire(t, got, raw)
		got.Services[0] ^= 1
		if _, err := got.MarshalBinary(); err == nil {
			t.Error("modified invalid EST")
		}
	}
	testutil.Wire(t, EST{Services: []byte{7, 0}}, []byte{7, 0})
}

func TestUSTProvisioningBits(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  ef.Services
	}{
		{"missing service 33", ef.Services{0, 0, 0, 0, 0}},
		{"RFU 26", ef.Services{3: 2}},
		{"RFU 98", ef.Services{4: 1, 12: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := UST{Services: tc.raw}
			if err := v.Validate(); !errors.Is(err, ef.ErrInvalid) {
				t.Errorf("validate %X: %v", tc.raw, err)
			}
			if _, err := v.MarshalBinary(); !errors.Is(err, ef.ErrInvalid) {
				t.Errorf("marshal %X: %v", tc.raw, err)
			}
			parsed, err := ParseUST(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if err := parsed.Validate(); !errors.Is(err, ef.ErrInvalid) {
				t.Errorf("validate parsed %X: %v", tc.raw, err)
			}
			testutil.Wire(t, parsed, tc.raw)
			tpl := fcp.Template{FID: fs.EFUST, FileDescriptor: fcp.FileDescriptor{Structure: fcp.Transparent}, FileSize: len(tc.raw)}
			if b, err := ef.MarshalFor(parsed, tpl); err != nil || !slices.Equal(b, tc.raw) {
				t.Errorf("unchanged UST: %X %v", b, err)
			}
			tpl.FileSize++
			if _, err := ef.MarshalFor(parsed, tpl); !errors.Is(err, ef.ErrInvalid) {
				t.Errorf("extended invalid UST: %v", err)
			}
			parsed.Services[0] ^= 1
			if _, err := parsed.MarshalBinary(); !errors.Is(err, ef.ErrInvalid) {
				t.Errorf("edited invalid UST: %v", err)
			}
		})
	}
}

func TestUSTPadding(t *testing.T) {
	eftest.Check(t, ParseUST, fs.EFUST, "0000000001", "00")
	v := UST{Services: ef.Services{1, 0, 0, 0}}
	testutil.Wire(t, v, v.Services)
	tpl := fcp.Template{FID: fs.EFUST, FileDescriptor: fcp.FileDescriptor{Structure: fcp.Transparent}, FileSize: 4}
	if _, err := ef.MarshalFor(UST{}, tpl); !errors.Is(err, fs.ErrSize) {
		t.Errorf("padded empty UST: %v", err)
	}
	if b, err := ef.MarshalFor(UST{Services: ef.Services{1}}, tpl); err != nil || !slices.Equal(b, v.Services) {
		t.Errorf("padded to four bytes: %X %v", b, err)
	}
	for _, size := range []int{5, 6} {
		tpl.FileSize = size
		if _, err := ef.MarshalFor(v, tpl); !errors.Is(err, ef.ErrInvalid) {
			t.Errorf("padded to %d bytes without service 33: %v", size, err)
		}
	}
}

func TestESTPadding(t *testing.T) {
	for _, raw := range [][]byte{{8}, {7, 1}} {
		v, err := ParseEST(raw)
		if err != nil {
			t.Fatal(err)
		}
		tpl := fcp.Template{FID: fs.EFEST, FileDescriptor: fcp.FileDescriptor{Structure: fcp.Transparent}, FileSize: len(raw)}
		if b, err := ef.MarshalFor(v, tpl); err != nil || !slices.Equal(b, raw) {
			t.Fatal(b, err)
		}
		tpl.FileSize++
		if _, err := ef.MarshalFor(v, tpl); !errors.Is(err, ef.ErrInvalid) {
			t.Errorf("extended invalid EST %X: %v", raw, err)
		}
	}
}
