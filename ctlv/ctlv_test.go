package ctlv

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

func TestComprehension(t *testing.T) {
	b := testutil.Hex("81010101007F812301AA7F7FFF00")
	v, err := Parse(b)
	if err != nil || len(v) != 4 || v[0].Tag != 1 || !v[0].ComprehensionRequired || v[1].ComprehensionRequired || v[2].Tag != 0x123 || !v[2].ComprehensionRequired || v[3].Tag != 0x7fff {
		t.Fatal(v, err)
	}
	got, err := Marshal(v)
	if err != nil || !bytes.Equal(got, b) {
		t.Fatalf("%X %v", got, err)
	}
	b[2] = 9
	if v[0].Value[0] != 1 {
		t.Error("input aliased")
	}
	v, err = Parse(testutil.Hex("7F800100"))
	if err != nil || len(v) != 1 {
		t.Fatal(v, err)
	}
	testutil.Wire(t, v[0], []byte{0x81, 0})
	for _, n := range []int{0, 127, 128, 255, 256, 65535, 65536} {
		v := TLV{Tag: 127, Value: make([]byte, n)}
		raw, err := v.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		got, err := Parse(raw)
		if err != nil || len(got) != 1 || got[0].Tag != 127 || len(got[0].Value) != n {
			t.Fatal(n, err)
		}
	}
}

func TestMalformed(t *testing.T) {
	for _, s := range []string{"0000", "8000", "FF00", "7F", "7F01", "7F800000", "7F000000", "0101", "0180", "01810100", "0182FFFF", "0183FFFFFF", "018401000000"} {
		if _, err := Parse(testutil.Hex(s)); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	for _, tag := range []Tag{0, 0x8000, 0xffff} {
		if _, err := (TLV{Tag: tag}).MarshalBinary(); err == nil {
			t.Error(tag)
		}
	}
	if _, err := Parse(bytes.Repeat([]byte{1, 0}, MaxElements+1)); err == nil {
		t.Error("element count")
	}
}

func FuzzCTLV(f *testing.F) {
	for _, s := range []string{"", "810301010082028182", "7F812301007F000100", "0183FFFFFF"} {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		v, err := Parse(b)
		if err != nil {
			return
		}
		raw, err := Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		round, err := Parse(raw)
		if err != nil || len(v) != len(round) {
			t.Fatal(err)
		}
		for i, x := range v {
			y := round[i]
			if x.Tag != y.Tag || x.ComprehensionRequired != y.ComprehensionRequired || !bytes.Equal(x.Value, y.Value) {
				t.Fatal(i)
			}
		}
	})
}

func TestJSON(t *testing.T) {
	v, err := Parse(testutil.Hex("8202838102007F812301AA"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) != `[{"tag":"02","required":true,"value":"8381"},{"tag":"02","required":false,"value":""},{"tag":"0123","required":true,"value":"AA"}]` {
		t.Fatal(string(b), err)
	}
}
