package aid

import (
	"strings"
	"testing"

	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

func TestIdentifiers(t *testing.T) {
	for a, s := range map[AID]string{USIM: "A0000000871002", ISIM: "A0000000871004", CSIM: "A0000003431002", GPISD: "A000000003000000", ISDR: "A0000005591010FFFFFFFF8900000100", ECASD: "A0000005591010FFFFFFFF8900000200", EUICC: "A0000005591010"} {
		id, err := FromHex(s)
		if err != nil || id != a || a.String() != s {
			t.Fatal(s, id, err)
		}
		testutil.Wire(t, id, testutil.Hex(s))
		copyID, err := New(a.RID(), a.PIX())
		if err != nil || copyID != a {
			t.Fatal(a, err)
		}
	}
	if !ISDR.HasPrefix(EUICC) || ISDR.HasPrefix(ISIM) || ISIM.HasPrefix("") {
		t.Error("prefix match")
	}
	for _, s := range []string{"", "00112233", "A0000000870", "A0000xyz87", "0011223344556677889900112233445566"} {
		if _, err := FromHex(s); err == nil {
			t.Error(s)
		}
	}
	if _, err := New(RID{}, make([]byte, 12)); err == nil {
		t.Error("long PIX")
	}
	if _, err := New(RID{}, nil); err != nil {
		t.Error(err)
	}
}

func TestTAR(t *testing.T) {
	for v, name := range map[TAR]string{0: "ISD", 1: "ISD-R", 2: "ECASD", 0x00000D: "ISD-P", 0xB00000: "UICC RFM", 0xB00001: "ADF RFM", 0xB00012: "SIM RFM", 0xB00140: "ADF RFM", 0xB20100: "ISD", 0xfffffe: "issuer"} {
		raw, err := v.MarshalBinary()
		if err != nil {
			t.Error(err)
		}
		x, err := ParseTAR(raw)
		if err != nil || x != v || x.Allocation() != name {
			t.Error(v, x, err)
		}
	}
	if _, err := TAR(1 << 24).MarshalBinary(); err == nil {
		t.Error("overflow")
	}
}

func FuzzAID(f *testing.F) {
	f.Add(USIM.Bytes())
	f.Add([]byte{1, 2, 3})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		a, err := Parse(b)
		if (err == nil) != (len(b) >= 5 && len(b) <= 16) {
			t.Fatal(len(b), err)
		}
		if err == nil {
			testutil.Wire(t, a, b)
			x, err := FromHex(a.String())
			if err != nil || x != a {
				t.Fatal(x, err)
			}
		}
		if v, err := ParseTAR(b); err == nil {
			testutil.Wire(t, v, b)
		}
	})
}

func FuzzTAR(f *testing.F) {
	f.Add([]byte{0xB0, 0x01, 0x40})
	f.Add([]byte{0, 0, 1})
	f.Fuzz(func(t *testing.T, b []byte) {
		v, err := ParseTAR(b)
		if (err == nil) != (len(b) == 3) {
			t.Fatal(len(b), err)
		}
		if err == nil {
			testutil.Wire(t, v, b)
			if v.Allocation() == "invalid" {
				t.Fatal(v)
			}
		}
	})
}

func FuzzFromHex(f *testing.F) {
	f.Add(USIM.String())
	f.Add("ZZ00000001")
	f.Fuzz(func(t *testing.T, s string) {
		if a, err := FromHex(s); err == nil {
			text, err := a.MarshalText()
			if err != nil || !strings.EqualFold(string(text), s) {
				t.Fatal(a, err)
			}
		}
	})
}

// Table D.1 in ETSI TS 101 220 V19.1.0, including the GSMA
// assignments within the issuer-specific range in note 4.
func TestTARRanges(t *testing.T) {
	var first TAR
	for _, tc := range []struct {
		last TAR
		name string
	}{
		{0, "ISD"}, {1, "ISD-R"}, {2, "ECASD"}, {12, "issuer"}, {0x00FFFF, "ISD-P"}, {0xAFFFFF, "issuer"},
		{0xB00000, "UICC RFM"}, {0xB00001, "ADF RFM"}, {0xB0000F, "UICC RFM"}, {0xB0001F, "SIM RFM"},
		{0xB0011F, "ADF RFM"}, {0xB0012F, "UICC RFM"}, {0xB0013F, "SIM RFM"}, {0xB001FF, "ADF RFM"},
		{0xB0FFFF, "RFU"}, {0xB10005, "Visa Mobile Payment Toolkit"}, {0xB1FFFF, "RFU"},
		{0xB200FF, "USAT interpreter"}, {0xB20100, "ISD"}, {0xB20101, "SCWS"}, {0xB20102, "SCWS administrative agent"},
		{0xB201FF, "RFU"}, {0xB20200, "multiplexing"}, {0xB20201, "controlling authority security domain"},
		{0xB20202, "OMA BCAST audience measurement"}, {0xB20203, "LwM2M SMS security"}, {0xB2020F, "RFU"},
		{0xB2021F, "EMVCo authorized management"}, {0xB2022F, "EMVCo delegated management"},
		{0xBFFEFF, "RFU"}, {0xBFFFFF, "proprietary toolkit application"}, {0xFFFFFF, "issuer"},
		{0xFFFFFFFF, "invalid"},
	} {
		for _, v := range []TAR{first, first + (tc.last-first)/2, tc.last} {
			if got := v.Allocation(); got != tc.name {
				t.Errorf("%06X classified as %q, want %q", v, got, tc.name)
			}
		}
		first = tc.last + 1
	}
}

// ETSI TS 101 220 V19.1.0 table D.1 note 4 includes the GSMA
// security domains inside the otherwise issuer-specific range.
func TestSecurityDomainTARs(t *testing.T) {
	for wire, want := range map[string]string{
		"000001": "ISD-R", "000002": "ECASD", "00000C": "issuer",
		"00000D": "ISD-P", "00FFFF": "ISD-P", "010000": "issuer",
	} {
		v, err := ParseTAR(testutil.Hex(wire))
		if err != nil || v.Allocation() != want {
			t.Errorf("%s: %s, %v", wire, v.Allocation(), err)
		}
		testutil.Wire(t, v, testutil.Hex(wire))
	}
}
