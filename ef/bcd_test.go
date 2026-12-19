package ef

import (
	"bytes"
	"testing"

	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

func TestBCD(t *testing.T) {
	for _, v := range []struct{ in, out string }{{"12345", "2143F5"}, {"*#abc", "BADCFE"}, {"0123", "1032"}} {
		b, err := EncodeBCD(v.in, true)
		if err != nil || !bytes.Equal(b, testutil.Hex(v.out)) {
			t.Error(v, b, err)
		}
		s, err := DecodeBCD(b, true)
		if err != nil || s != v.in {
			t.Error(s, err)
		}
	}
	for _, s := range []string{"FA", "1F", "F101", "CC"} {
		if _, err := DecodeBCD(testutil.Hex(s), false); err == nil {
			t.Error(s)
		}
	}
	if _, err := EncodeBCD("*", false); err == nil {
		t.Fatal("dial string")
	}
}

func FuzzBCD(f *testing.F) {
	f.Add([]byte{0x21, 0xf3}, true)
	f.Fuzz(func(t *testing.T, b []byte, dial bool) {
		s, err := DecodeBCD(b, dial)
		if err != nil {
			return
		}
		enc, err := EncodeBCD(s, dial)
		if err != nil || !bytes.Equal(enc, b) {
			t.Error(err)
		}
	})
}
