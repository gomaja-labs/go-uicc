package card

import (
	"bytes"
	"slices"
	"testing"

	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

// ETSI TS 102 221 V18.4.0 annex D examples 1 and 2, with TCK calculated.
const (
	atrT0  = "3B9795801F428031A073BE211537"
	atrT01 = "3F979580B1FE001F428031A073BE21177A"
)

func TestATR(t *testing.T) {
	for _, tc := range []struct {
		raw        string
		protocols  []byte
		historical string
		groups     int
	}{
		{"3B00", []byte{0}, "", 0},
		{"3F8000", []byte{0}, "", 1},
		{"3B800181", []byte{1}, "", 1},
		{"3B70123456", []byte{0}, "", 1},
		{atrT0, []byte{0}, "8031A073BE2115", 3},
		{atrT01, []byte{0, 1}, "8031A073BE2117", 4},
	} {
		b := testutil.Hex(tc.raw)
		a, err := ParseATR(b)
		if err != nil || a.TS != b[0] || len(a.Groups) != tc.groups || !bytes.Equal(a.Historical, testutil.Hex(tc.historical)) || !slices.Equal(a.Protocols(), tc.protocols) {
			t.Fatalf("%s: %+v %v", tc.raw, a, err)
		}
		clear(b)
		testutil.Wire(t, a, testutil.Hex(tc.raw))
		if tc.groups >= 3 {
			if *a.Groups[0].TA != 0x95 || *a.Groups[tc.groups-2].Protocol != 15 || *a.Groups[tc.groups-1].TA != 0x42 {
				t.Fatal(a.Groups)
			}
			service, capabilities, ok := a.UICCData()
			if !ok || service != 0xa0 || capabilities[0] != 0xbe || capabilities[1] != 0x21 || capabilities[2] != a.Historical[6] {
				t.Error(service, capabilities, ok)
			}
		} else if _, _, ok := a.UICCData(); ok {
			t.Fatal("unexpected UICC capabilities")
		}
	}
}

func TestATRInvalid(t *testing.T) {
	b := testutil.Hex(atrT01)
	for i := range b {
		if _, err := ParseATR(b[:i]); err == nil {
			t.Fatalf("prefix %d", i)
		}
	}
	for _, raw := range []string{"00FF", "3B0000", "3B8001", "3B800180", "3B800000", "3B1F01", "3B8080", "3F800F8F"} {
		if _, err := ParseATR(testutil.Hex(raw)); err == nil {
			t.Errorf("%s", raw)
		}
	}
	// T0 through the final TA are 32 bytes, the limit excluding TS.
	full := append([]byte{0x3B, 0x80}, bytes.Repeat([]byte{0x80}, 29)...)
	full = append(full, 0x10, 0)
	if a, err := ParseATR(full); err != nil {
		t.Fatal(err)
	} else {
		testutil.Wire(t, a, full)
	}
	if _, err := ParseATR(append(full, 0)); err == nil {
		t.Fatal("overlong")
	}
	for _, a := range []ATR{{}, {TS: 0x3B, Historical: make([]byte, 16)}, {TS: 0x3F, Groups: []InterfaceBytes{{}}}, {TS: 0x3F, Groups: []InterfaceBytes{{TA: new(byte)}, {TB: new(byte)}}}, {TS: 0x3B, Groups: []InterfaceBytes{{Protocol: new(byte(16))}}}} {
		if _, err := a.MarshalBinary(); err == nil {
			t.Error(a)
		}
	}
}

func FuzzATR(f *testing.F) {
	for _, s := range []string{"3B00", "3F800181", "3B8001", atrT0, atrT01} {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		a, err := ParseATR(b)
		if err != nil {
			return
		}
		testutil.Wire(t, a, b)
		if len(a.Protocols()) == 0 {
			t.Fatal(a)
		}
		_, _, _ = a.UICCData()
	})
}
