package fcp

import (
	"bytes"
	"errors"
	"testing"

	"github.com/gomaja-labs/go-uicc/bertlv"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

var vectors = []string{
	"6217 82024121 83022FE2 8A0105 8B032F0601 8002000A 880110",
	"6219 82054221002003 83022F00 8A0105 8C030300FF 80020060 8800",
	"6219 82054621002003 83026F40 8A0105 AB058001039000 80020060",
	"621D 82027821 8407A0000000871002 8A0105 8B032F0601 C606900100830101",
}

func TestFCP(t *testing.T) {
	for i, s := range vectors {
		b := testutil.Hex(s)
		tpl, err := Parse(b)
		if err != nil {
			t.Errorf("%d: %v", i, err)
			continue
		}
		clear(b)
		testutil.Wire(t, tpl, testutil.Hex(s))
		if !tpl.Shareable || tpl.Lifecycle != Activated || tpl.DataCoding != 0x21 {
			t.Error(tpl)
		}
		size, err := tpl.ContentSize()
		switch i {
		case 0:
			if size != 10 || err != nil || tpl.Structure != Transparent || tpl.FID != fs.EFICCID || tpl.EffectiveSFI() != 2 {
				t.Error(tpl)
			}
			ref, err := tpl.ARR()
			if err != nil || ref.FID != fs.EFARR || ref.Record != 1 {
				t.Error(ref, err)
			}
		case 1, 2:
			if size != 32 || err != nil || tpl.RecordCount != 3 || tpl.FileSize != 96 || tpl.Structure != []Structure{LinearFixed, Cyclic}[i-1] {
				t.Error(tpl)
			}
			if i == 1 && (!tpl.NoSFI || tpl.EffectiveSFI() != 0) {
				t.Error(tpl)
			}
			p, err := fs.PadFor([]byte{1}, tpl, 0xff)
			if err != nil || len(p) != 32 || p[31] != 255 {
				t.Error(p, err)
			}
		case 3:
			if err == nil || tpl.Structure != DF || len(tpl.DFName) != 7 {
				t.Error(tpl)
			}
		}
	}
}

func TestPadForMissingLayout(t *testing.T) {
	for _, file := range []fs.Layout{nil, (*Template)(nil), &Template{FileDescriptor: FileDescriptor{Structure: DF}}} {
		if got, err := fs.PadFor([]byte{1}, file, 0xff); got != nil || !errors.Is(err, fs.ErrSize) {
			t.Errorf("layout %v gave %X, %v", file, got, err)
		}
	}
}

func TestReferenceAndExtensions(t *testing.T) {
	v := Template{FileDescriptor: FileDescriptor{Structure: Transparent}, FID: fs.EFIMSI, FileSize: 65536, Lifecycle: Activated,
		SecurityAttributes: bertlv.TLV{Tag: 0x8B, Value: []byte{0x6f, 6, 1, 2, 3, 4}},
		Extra:              []bertlv.TLV{{Tag: 0x9F20, Value: []byte{0}}, {Tag: 0x9F20, Value: []byte{1}}}}
	b, err := v.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	x, err := Parse(b)
	if err != nil || x.FileSize != 65536 || x.EffectiveSFI() != 7 || len(x.Extra) != 2 {
		t.Fatal(x, err)
	}
	r, err := x.ARR()
	if err != nil || r.Environments[1] != 2 || r.Environments[3] != 4 {
		t.Fatal(r, err)
	}
	if _, err := fs.PadFor(make([]byte, 65537), x, 0); !errors.Is(err, fs.ErrSize) {
		t.Error(err)
	}
}

func TestInvalidFCP(t *testing.T) {
	for _, s := range []string{"", "6100", "6200", "620482024121", "620482024521", "620482024221", "620782054221000001", "6207820542210001FF"} {
		if _, err := Parse(testutil.Hex(s)); err == nil {
			t.Error(s)
		}
	}
	good := testutil.Hex(vectors[0])
	for _, tc := range [][2]string{{"880110", "880111"}, {"880110", "8801F8"}, {"83022FE2", "8302FFFF"}, {"8B032F0601", "8B032F0600"}, {"8B032F0601", "8C03010000"}, {"8A0105", "8A0102"}, {"8002000A", "8302000A"}, {"82024121", "8202C121"}} {
		b := bytes.Replace(good, testutil.Hex(tc[0]), testutil.Hex(tc[1]), 1)
		if _, err := Parse(b); err == nil {
			t.Error(tc)
		}
	}
	tpl, err := Parse(testutil.Hex(vectors[1]))
	if err != nil {
		t.Fatal(err)
	}
	tpl.FileSize--
	if _, err = tpl.MarshalBinary(); err == nil {
		t.Error("wrong geometry")
	}
}

const (
	masterFCP = "6220 82027821 83023F00 A506800171870100 8A0105 8B032F0601 C606900100830101"
	berFCP    = "6221 82027921 83026F40 A50B8302001084010085020000 8A0105 8B032F0601 80020000"
)

func FuzzFCP(f *testing.F) {
	f.Add(testutil.Hex(masterFCP))
	f.Add(testutil.Hex(berFCP))
	for _, s := range vectors {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		t1, err := Parse(b)
		if err != nil {
			return
		}
		raw, err := t1.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		t2, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		testutil.Wire(t, t2, raw)
	})
}

func FuzzDescriptor(f *testing.F) {
	f.Add(testutil.Hex("4121"))
	f.Add(testutil.Hex("4621001002"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if d, err := ParseDescriptor(b); err == nil {
			testutil.Wire(t, d, b)
		}
	})
}

func TestPINStatus(t *testing.T) {
	template, err := Parse(testutil.Hex(vectors[3]))
	if err != nil {
		t.Fatal(err)
	}
	for _, wire := range []string{"", "9000", "900180", "9001808300", "900180830111", "900180950108", "900180950108950100830101", "90018083020102", "9001FF830101830102830103830104830105830106830107830108830109"} {
		template.PINStatus = testutil.Hex(wire)
		if err := template.Validate(); err == nil {
			t.Errorf("accepted C6 %s", wire)
		}
	}
	template.PINStatus = testutil.Hex("9001A0 830101 950108 830111 950100 830181")
	pins, err := template.PINs()
	if err != nil || len(pins) != 3 || !pins[0].Enabled || pins[0].Reference != 1 || pins[1].Enabled || !pins[2].Enabled || pins[0].Usage != nil || pins[1].Usage == nil || *pins[1].Usage != 8 || pins[2].Usage == nil || *pins[2].Usage != 0 {
		t.Fatal(pins, err)
	}
	if err := template.Validate(); err != nil {
		t.Fatal(err)
	}
	clear(template.PINStatus)
	if *pins[1].Usage != 8 {
		t.Fatal("qualifier aliases template")
	}
}

func FuzzPINStatus(f *testing.F) {
	f.Add(testutil.Hex("900180830101"))
	f.Add(testutil.Hex("900180950100830111"))
	f.Fuzz(func(t *testing.T, b []byte) {
		v := Template{PINStatus: b}
		pins, err := v.PINs()
		if err == nil && (len(pins) == 0 || len(pins) > len(b)/3) {
			t.Fatal(len(pins))
		}
	})
}

func TestLifecycleAndReference(t *testing.T) {
	for i := range 256 {
		s := Lifecycle(i)
		if s.Active() != (i == 5 || i == 7) || s.Valid() != (i != 2 && (i < 8 || i > 11)) {
			t.Fatal(i)
		}
	}
	for _, raw := range []string{"", "2F06", "2F06FF", "FFFF01", "2F060100", "2F0601020103", "2F06010203"} {
		v := Template{SecurityAttributes: bertlv.TLV{Tag: 0x8B, Value: testutil.Hex(raw)}}
		if _, err := v.ARR(); err == nil {
			t.Error(raw)
		}
	}
}

func FuzzARRReference(f *testing.F) {
	f.Add(testutil.Hex("2F0601"))
	f.Add(testutil.Hex("6F0601020304"))
	f.Fuzz(func(t *testing.T, b []byte) {
		template := Template{SecurityAttributes: bertlv.TLV{Tag: 0x8B, Value: b}}
		v, err := template.ARR()
		if err == nil && (!v.FID.Valid() || v.Record == 0 && len(v.Environments) == 0) {
			t.Fatal(v)
		}
	})
}

func TestRecordLengthBoundaries(t *testing.T) {
	for _, x := range []struct {
		structure Structure
		n         int
		ok        bool
	}{{LinearFixed, 255, true}, {LinearFixed, 256, false}, {Cyclic, 254, true}, {Cyclic, 255, false}} {
		d := FileDescriptor{Structure: x.structure, RecordLength: x.n, RecordCount: 254, DataCoding: 0x21}
		wire, err := d.MarshalBinary()
		if (err == nil) != x.ok {
			t.Error(x, err)
		}
		if err == nil {
			if _, err = ParseDescriptor(wire); err != nil {
				t.Error(x, err)
			}
		}
	}
}

func TestConditionLimits(t *testing.T) {
	am := bertlv.TLV{Tag: 0x80, Value: []byte{1}}
	always := bertlv.TLV{Tag: 0x90}
	v := always
	for range 31 {
		v = bertlv.TLV{Tag: 0xa0, Children: []bertlv.TLV{v, always}}
	}
	if err := ValidateRules([]bertlv.TLV{am, v}); err != nil {
		t.Fatal(err)
	}
	deep := bertlv.TLV{Tag: 0xaf, Children: []bertlv.TLV{v, always}}
	cycle := bertlv.TLV{Tag: 0xa0, Children: make([]bertlv.TLV, 2)}
	cycle.Children[0], cycle.Children[1] = always, cycle
	shared := always
	for range 17 {
		shared = bertlv.TLV{Tag: 0xaf, Children: []bertlv.TLV{shared, shared}}
	}
	for _, o := range []bertlv.TLV{deep, cycle, shared} {
		if err := ValidateRules([]bertlv.TLV{am, o}); !errors.Is(err, ErrSecurity) {
			t.Error("accepted object beyond budget")
		}
	}
}

func TestMandatoryProprietaryObjects(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		tags       []byte
	}{
		{"MF", masterFCP, []byte{0x80, 0x87}},
		{"BER-TLV", berFCP, []byte{0x83, 0x84, 0x85}},
	} {
		raw := testutil.Hex(tc.wire)
		v, err := Parse(raw)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		testutil.Wire(t, v, raw)
		missing := v
		missing.Proprietary = nil
		if !errors.Is(missing.Validate(), ErrTemplate) {
			t.Error(tc.name, "missing A5")
		}
		for i, tag := range tc.tags {
			for _, size := range []int{-1, len(v.Proprietary[i].Value) - 1} {
				bad := v
				bad.Proprietary = append([]bertlv.TLV(nil), v.Proprietary...)
				if size < 0 {
					bad.Proprietary = append(bad.Proprietary[:i], bad.Proprietary[i+1:]...)
				} else {
					bad.Proprietary[i].Value = bad.Proprietary[i].Value[:size]
				}
				if _, err := bad.MarshalBinary(); !errors.Is(err, ErrTemplate) {
					t.Errorf("%s tag %X size %d: marshal %v", tc.name, tag, size, err)
				}
				obj, err := bertlv.ParseOne(raw)
				if err != nil {
					t.Fatal(err)
				}
				obj.Children[2].Children = bad.Proprietary
				wire, err := obj.MarshalBinary()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := Parse(wire); !errors.Is(err, ErrTemplate) {
					t.Errorf("%s tag %X size %d: parse %v", tc.name, tag, size, err)
				}
			}
		}
	}
}

func TestProprietaryFileTypes(t *testing.T) {
	for _, tc := range []struct {
		wire               string
		allowed, forbidden []byte
	}{
		{vectors[0], nil, []byte{0x83, 0x84, 0x85, 0x86, 0x87}},
		{vectors[3], []byte{0x83, 0x87}, []byte{0x84, 0x85, 0x86}},
		{berFCP, []byte{0x86, 0xc0}, []byte{0x87}},
	} {
		v, err := Parse(testutil.Hex(tc.wire))
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range tc.allowed {
			v.Proprietary = append(v.Proprietary, bertlv.TLV{Tag: bertlv.Tag(tag), Value: []byte{0, 1}})
			if err := v.Validate(); err != nil {
				t.Errorf("optional tag %X: %v", tag, err)
			}
		}
		for _, tag := range tc.forbidden {
			bad := v
			bad.Proprietary = append(bad.Proprietary, bertlv.TLV{Tag: bertlv.Tag(tag), Value: []byte{0, 1}})
			if !errors.Is(bad.Validate(), ErrTemplate) {
				t.Errorf("accepted %X on %X", tag, v.Structure)
			}
		}
	}
}

func TestFCPBounds(t *testing.T) {
	// TS 102 221 V18.4.0 §11.1.1.3.0 permits one or two length octets.
	for _, n := range []int{127, 128, 255, 256} {
		v, err := Parse(testutil.Hex(vectors[0]))
		if err != nil {
			t.Fatal(err)
		}
		valueLen := n - 23 - 2
		if valueLen >= 128 {
			valueLen--
		}
		v.Extra = []bertlv.TLV{{Tag: 0xC0, Value: make([]byte, valueLen)}}
		obj, err := bertlv.ParseOne(testutil.Hex(vectors[0]))
		if err != nil {
			t.Fatal(err)
		}
		obj.Children = append(obj.Children, v.Extra...)
		raw, err := obj.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		_, parseErr := Parse(raw)
		out, marshalErr := v.MarshalBinary()
		if n > 255 {
			if parseErr == nil || marshalErr == nil {
				t.Errorf("accepted %d value bytes: %v, %v", n, parseErr, marshalErr)
			}
		} else if parseErr != nil || marshalErr != nil || !bytes.Equal(out, raw) {
			t.Errorf("length %d: %v, %v", n, parseErr, marshalErr)
		}
	}
}

func TestFCPObjectScope(t *testing.T) {
	for _, tc := range []struct {
		template, objects string
		valid             bool
	}{
		{vectors[0], "810301010A", false},
		{masterFCP, "82010A", false},
		{vectors[3], "810301010A810302010A82010A", true},
		{vectors[3], "810301010A82010A810302010A", false},
		{vectors[3], "81020101", false},
		{vectors[3], "82020A0A", false},
		{vectors[3], "880100", false},
		{vectors[0], "890101", false},
		{vectors[0], "8A0101", false},
		{vectors[3], "8B0101", false},
		{masterFCP, "8801008901018A01008B0101", true},
		{masterFCP, "890100", false},
		{masterFCP, "C00101C10102C00103", false},
		{masterFCP, "C00101C00103C10102", true},
	} {
		v, err := Parse(testutil.Hex(tc.template))
		if err != nil {
			t.Fatal(err)
		}
		fields, err := bertlv.Parse(testutil.Hex(tc.objects))
		if err != nil {
			t.Fatal(err)
		}
		v.Proprietary = append(v.Proprietary, fields...)
		_, err = v.MarshalBinary()
		if (err == nil) != tc.valid {
			t.Errorf("A5 %s on %04X: %v", tc.objects, uint16(v.FID), err)
		}
	}
}

func TestFCPReferences(t *testing.T) {
	for _, wire := range []string{"900180830100", "900180830101830101"} {
		if _, err := (Template{PINStatus: testutil.Hex(wire)}).PINs(); err == nil {
			t.Errorf("invalid C6 %s", wire)
		}
	}
	for _, wire := range []string{"3F0001", "7FFF01", "3F000001"} {
		v := Template{SecurityAttributes: bertlv.TLV{Tag: 0x8B, Value: testutil.Hex(wire)}}
		if _, err := v.ARR(); err == nil {
			t.Errorf("directory as EF_ARR: %s", wire)
		}
	}
}

// Mutate the extension inside a complete template so validation reaches
// nested objects even when a random outer tag or length would be rejected.
func FuzzFCPExtension(f *testing.F) {
	f.Add(testutil.Hex("E1038101FF"))
	f.Add(testutil.Hex("9F2001019F200102"))
	f.Add(testutil.Hex("E1800000"))
	f.Fuzz(func(t *testing.T, extension []byte) {
		if len(extension) > 232 {
			return
		}
		base := testutil.Hex(vectors[0])
		n := len(base) - 2 + len(extension)
		b := []byte{0x62}
		if n >= 128 {
			b = append(b, 0x81)
		}
		b = append(b, byte(n))
		b = append(b, base[2:]...)
		b = append(b, extension...)
		v, err := Parse(b)
		if err != nil {
			return
		}
		want := bytes.Clone(b)
		clear(b)
		testutil.Wire(t, v, want)
		for _, cut := range []int{1, len(want) - 1} {
			if _, err := Parse(want[:cut]); err == nil {
				t.Fatal("truncated FCP")
			}
		}
	})
}

func TestFCPSizeWidth(t *testing.T) {
	for _, wire := range []string{"621A 82024121 83022FE2 8A0105 8B032F0601 8005000000000A 880110",
		"621E 82024121 83022FE2 8A0105 8B032F0601 8002000A 8105000000000B 880110"} {
		v, err := Parse(testutil.Hex(wire))
		if err != nil || v.FileSize != 10 || v.TotalFileSize != nil && *v.TotalFileSize != 11 {
			t.Fatal(v, err)
		}
	}
	if _, err := Parse(testutil.Hex("621A 82024121 83022FE2 8A0105 8B032F0601 8005010000000A 880110")); !errors.Is(err, fs.ErrSize) {
		t.Fatal(err)
	}
}
