package tlv

import (
	"math"
	"testing"

	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

func TestLength(t *testing.T) {
	for _, tc := range []struct {
		n   uint32
		hex string
	}{{0, "00"}, {127, "7F"}, {128, "8180"}, {255, "81FF"}, {256, "820100"}, {65535, "82FFFF"}, {65536, "83010000"}, {0xffffff, "83FFFFFF"}, {0x1000000, "8401000000"}, {math.MaxUint32, "84FFFFFFFF"}} {
		b := testutil.Hex(tc.hex)
		if string(AppendLength(nil, tc.n)) != string(b) {
			t.Errorf("encoding %d", tc.n)
		}
		n, k, err := Length(b, 4)
		if err != nil || n != tc.n || k != len(b) {
			t.Errorf("%X: %d %d %v", b, n, k, err)
		}
		for i := range b {
			if _, _, err := Length(b[:i], 4); err == nil {
				t.Errorf("accepted %X", b[:i])
			}
		}
	}
	for _, s := range []string{"80", "8100", "817F", "8200FF", "8300FFFF", "8401000000", "850100000000", "FF"} {
		if _, _, err := Length(testutil.Hex(s), 3); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

func FuzzLength(f *testing.F) {
	for _, s := range []string{"00", "81FF", "820101", "83010203", "84FFFFFFFF", "80", "FF", ""} {
		f.Add(testutil.Hex(s), byte(4))
	}
	f.Fuzz(func(t *testing.T, b []byte, width byte) {
		n, k, err := Length(b, int(width))
		if err != nil {
			return
		}
		if k < 1 || k > 5 || k > int(width)+1 || k > len(b) || string(AppendLength(nil, n)) != string(b[:k]) {
			t.Fatal(n, k)
		}
	})
}
