package ef

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

func TestAlpha(t *testing.T) {
	for _, tc := range []struct{ wire, text, unpadded string }{
		{"47534D411154455354FFFF", "GSMA_TEST", "47534D411154455354"},
		{"1B651B281B29", "€{}", "1B651B281B29"},
		{"8000FF3042FFFFFF", "ÿあ", "8000FF3042"},
		{"8103135395FFFF", "Sক\u09ff", "8103135395FF"},
		{"820505302D82D32D31", "-Բփ-1", "820505302D82D32D31"},
		{"FFFF", "", ""},
	} {
		got, err := DecodeAlpha(testutil.Hex(tc.wire))
		if err != nil || got.Text != tc.text {
			t.Errorf("%s: %q, want %q (%v)", tc.wire, got.Text, tc.text, err)
			continue
		}
		testutil.Wire(t, got, testutil.Hex(tc.unpadded))
		edited := got
		edited.Text = "A"
		b, err := edited.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		x, err := DecodeAlpha(b)
		if err != nil || x.Text != "A" {
			t.Fatal(x, err)
		}
	}
	for _, s := range []string{"1B", "1BFF", "FF41", "83", "8001", "80D800", "80FFFF0041", "8102", "81020001", "8201FFFF81"} {
		if _, err := DecodeAlpha(testutil.Hex(s)); err == nil {
			t.Error(s)
		}
	}
	for _, a := range []Alpha{{Text: "😀", Encoding: UCS2}, {Text: "漢"}, {Encoding: UCS2Half, Base: 1}, {Encoding: 0x83}} {
		if _, err := a.MarshalBinary(); err == nil {
			t.Error(a)
		}
	}
}

func TestPacked(t *testing.T) {
	for _, s := range []string{"", "hello", "abcdefg", "abcdefgh", "☃", "^€{}[]|\\", "ΘΠΩΔ", "øè\n@$"} {
		b, spare, err := PackGSM(s)
		if s == "☃" {
			if err == nil {
				t.Error("unencodable")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if s == "hello" && !bytes.Equal(b, testutil.Hex("E8329BFD06")) {
			t.Errorf("%x", b)
		}
		got, err := UnpackGSM(b, spare)
		if err != nil || got != s {
			t.Error(got, err)
		}
	}
}

func FuzzAlpha(f *testing.F) {
	for _, s := range []string{"FF", "8000FF", "81021395FF", "8201053082", "1B65", "4711"} {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		a, err := DecodeAlpha(b)
		if err != nil {
			return
		}
		raw, err := a.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(b, raw) || !AllFF(b[len(raw):]) {
			t.Fatal("unstable alpha")
		}
	})
}

func FuzzPackedGSM(f *testing.F) {
	f.Add(testutil.Hex("E8329BFD06"), byte(5))
	f.Fuzz(func(t *testing.T, b []byte, spare byte) {
		s, err := UnpackGSM(b, spare)
		if err != nil {
			return
		}
		raw, n, err := PackGSM(s)
		if err != nil {
			t.Fatal(err)
		}
		got, err := UnpackGSM(raw, n)
		if err != nil || got != s {
			t.Fatal("unstable GSM")
		}
	})
}

func FuzzUCS2(f *testing.F) {
	f.Add(testutil.Hex("DFFF"))
	f.Add(testutil.Hex("00FF3030"))
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := DecodeUCS2(b)
		if err != nil {
			return
		}
		got, err := EncodeUCS2(s)
		if err != nil || !bytes.Equal(b, got) {
			t.Error(err)
		}
	})
}

func TestUCS2WireLimit(t *testing.T) {
	// UCS-2 uses two bytes per code point. Counting the input's UTF-8
	// bytes rejects a valid CJK field and allows too many ASCII characters.
	text := strings.Repeat("界", fs.MaxFileSize/3+1)
	wire, err := EncodeUCS2(text)
	if err != nil || len(wire) != 2*(fs.MaxFileSize/3+1) {
		t.Error(len(wire), err)
	}
	if _, err = EncodeUCS2(strings.Repeat("A", fs.MaxFileSize/2+1)); err == nil {
		t.Error("oversized UCS-2 output")
	}
}

func TestCompressedAlphaCount(t *testing.T) {
	a := Alpha{Encoding: UCS2Base, Base: 0x4e00, Text: strings.Repeat("^", 127) + "中"}
	b, err := a.MarshalBinary()
	if err != nil || len(b) != 259 || b[1] != 255 {
		t.Fatal(len(b), err)
	}
	v, err := DecodeAlpha(b)
	if err != nil || v.String() != a.Text {
		t.Fatal(err)
	}
	for _, s := range []string{"^", "中", "A"} {
		a.Text = v.Text + s
		if _, err = a.MarshalBinary(); !errors.Is(err, fs.ErrSize) {
			t.Fatal(s, err)
		}
	}
}
