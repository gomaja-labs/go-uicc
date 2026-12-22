package bertlv

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

func TestBER(t *testing.T) {
	b := testutil.Hex("E10F5F2001FF9F8101005F200261628100")
	// The constructed value contains 4 + 4 + 5 + 2 bytes.
	values, err := Parse(b)
	if err != nil || len(values) != 1 {
		t.Fatal(values, err)
	}
	ch := values[0].Children
	if len(ch) != 4 || ch[0].Tag != 0x5F20 || ch[1].Tag != 0x9F8101 || ch[2].Tag != 0x5F20 || string(ch[2].Value) != "ab" || ch[3].Tag != 0x81 {
		t.Fatal(ch)
	}
	testutil.Wire(t, values[0], b)
	b[5] = 0
	if ch[0].Value[0] != 255 {
		t.Fatal("input aliased")
	}
	if _, err := ParseOne([]byte{1, 0, 2, 0}); err == nil {
		t.Fatal("trailing TLV")
	}
	if _, err := ParseOne(nil); err == nil {
		t.Fatal("missing TLV")
	}
}

func TestLimits(t *testing.T) {
	good := testutil.Hex("E10401000200")
	for _, lim := range []Limits{{MaxTotalBytes: 5}, {MaxElements: 2}, {MaxValueLength: 3}, {MaxDepth: 1}, {MaxElements: -1}} {
		if _, err := ParseWithLimits(good, lim); !errors.Is(err, ErrLimit) {
			t.Errorf("%+v: %v", lim, err)
		}
	}
	if _, err := ParseWithLimits(good, Limits{MaxTotalBytes: 6, MaxElements: 3, MaxValueLength: 4, MaxDepth: 2}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"00", "0000", "FF00", "1F", "1F800100", "1F0000", "1F8181810100", "01", "0101", "0180", "018100", "0184FFFFFFFF", "E1020101", "E1800000"} {
		if _, err := Parse(testutil.Hex(s)); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	for _, v := range []TLV{{Tag: 0}, {Tag: 0x1F}, {Tag: 0x0102}, {Tag: 1, Children: []TLV{{Tag: 1}}}, {Tag: 0xE1, Value: []byte{1}}} {
		if _, err := v.MarshalBinary(); err == nil {
			t.Errorf("accepted %+v", v)
		}
	}
}

func TestIndefinite(t *testing.T) {
	lim := Limits{AllowIndefinite: true}
	b := testutil.Hex("E180E28081020000000082000000")
	v, err := ParseWithLimits(b, lim)
	if err != nil || len(v) != 1 {
		t.Fatal(v, err)
	}
	testutil.Wire(t, v[0], testutil.Hex("E108E204810200008200"))
	for _, s := range []string{"01800000", "E180", "E1800001", "0000", "E1020000", "E180E1800000"} {
		if _, err := ParseWithLimits(testutil.Hex(s), lim); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	lim.MaxValueLength = 4
	if _, err := ParseWithLimits(b, lim); !errors.Is(err, ErrLimit) {
		t.Error(err)
	}
}

func FuzzBER(f *testing.F) {
	for _, s := range []string{"", "E1808101010000", "620482024121", "9F810101FF", "0184FFFFFFFF"} {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(checkBER)
}

func TestIndefiniteSizeBoundary(t *testing.T) {
	const limit = 16 << 20
	// E1 80, five-byte primitive header, payload and two EOC octets.
	// E1 83 xx xx xx needs one more byte than the indefinite wrapper.
	for _, size := range []int{limit - 1, limit} {
		b := make([]byte, size)
		n := size - 9
		copy(b, []byte{0xe1, 0x80, 0x81, 0x83, byte(n >> 16), byte(n >> 8), byte(n)})
		vs, err := ParseWithLimits(b, Limits{AllowIndefinite: true})
		if err != nil {
			t.Fatal(err)
		}
		enc, err := Marshal(vs)
		if size == limit {
			if !errors.Is(err, ErrLimit) {
				t.Fatal(err)
			}
		} else if err != nil || len(enc) != limit {
			t.Fatal(len(enc), err)
		}
		checkBER(t, b)
	}
}

func checkBER(t *testing.T, b []byte) {
	vs, err := ParseWithLimits(b, Limits{AllowIndefinite: true})
	if err != nil {
		return
	}
	enc, err := Marshal(vs)
	var limits Limits
	if errors.Is(err, ErrLimit) {
		// X.690 §8.1.3. Replacing an indefinite length and EOC with a
		// definite length can grow both this object and its ancestors.
		// Retry with only the byte budgets raised and prove the overflow.
		defaults, _ := limits.defaults()
		limits.MaxTotalBytes = 2 * defaults.MaxTotalBytes
		limits.MaxValueLength = limits.MaxTotalBytes
		enc, err = MarshalWithLimits(vs, limits)
		if err == nil && len(enc) <= defaults.MaxTotalBytes {
			t.Fatal("spurious BER limit")
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	round, err := ParseWithLimits(enc, limits)
	if err != nil {
		t.Fatal(err)
	}
	enc2, err := MarshalWithLimits(round, limits)
	if err != nil || !bytes.Equal(enc, enc2) {
		t.Fatal("unstable BER")
	}
	if _, err := Parse(b); err == nil && !bytes.Equal(enc, b) {
		t.Fatal("changed definite BER")
	}
}

func TestRecordPadding(t *testing.T) {
	v, n, err := ParsePadded(testutil.Hex("8102FFFFFFFF"))
	if err != nil || n != 4 || len(v) != 1 || len(v[0].Value) != 2 {
		t.Fatal(v, n, err)
	}
	for _, s := range []string{"FF00", "E102FFFF"} {
		if _, _, err := ParsePadded(testutil.Hex(s)); err == nil {
			t.Error(s)
		}
	}
}

func FuzzPadded(f *testing.F) {
	f.Add(testutil.Hex("8101FFFF"))
	f.Fuzz(func(t *testing.T, b []byte) {
		vs, n, err := ParsePadded(b)
		if err != nil {
			return
		}
		got, err := Marshal(vs)
		if err != nil || !bytes.Equal(got, b[:n]) {
			t.Fatal(err)
		}
	})
}

func TestEncoderBudgets(t *testing.T) {
	b := testutil.Hex("E10401000200")
	items, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, lim := range []Limits{{MaxTotalBytes: 5}, {MaxElements: 2}, {MaxValueLength: 3}, {MaxDepth: 1}, {MaxDepth: 257}, {MaxElements: -1}} {
		if _, err := MarshalWithLimits(items, lim); !errors.Is(err, ErrLimit) {
			t.Errorf("%+v: %v", lim, err)
		}
	}
	if got, err := MarshalWithLimits(items, Limits{MaxTotalBytes: 6, MaxElements: 3, MaxValueLength: 4, MaxDepth: 2}); err != nil || !bytes.Equal(got, b) {
		t.Error(got, err)
	}
	cycle := []TLV{{Tag: 0xE1}}
	cycle[0].Children = cycle
	if _, err := Marshal(cycle); !errors.Is(err, ErrLimit) {
		t.Error(err)
	}
}

func TestFiveByteLength(t *testing.T) {
	const size = 1 << 24
	leaf := TLV{Tag: 0x81, Value: make([]byte, size)}
	leaf.Value[size-1] = 0x42
	if _, err := leaf.MarshalBinary(); !errors.Is(err, ErrLimit) {
		t.Error("expected default total limit")
	}
	lim := Limits{MaxTotalBytes: size + 6, MaxValueLength: size}
	b, err := MarshalWithLimits([]TLV{leaf}, lim)
	if err != nil || len(b) != size+6 || !bytes.Equal(b[:6], testutil.Hex("818401000000")) {
		t.Fatal(len(b), err)
	}
	v, err := ParseWithLimits(b, lim)
	if err != nil || len(v) != 1 || !bytes.Equal(v[0].Value, leaf.Value) {
		t.Fatal(err)
	}
	lim.MaxValueLength--
	if _, err := ParseWithLimits(b, lim); !errors.Is(err, ErrLimit) {
		t.Fatal("decode value limit")
	}
	if _, err := MarshalWithLimits([]TLV{leaf}, lim); !errors.Is(err, ErrLimit) {
		t.Fatal("encode value limit")
	}
}

func FuzzBERLimits(f *testing.F) {
	f.Add(testutil.Hex("E10401000200"), byte(2), byte(3), uint16(4))
	f.Add(testutil.Hex("E18001000000"), byte(1), byte(2), uint16(1))
	f.Fuzz(func(t *testing.T, b []byte, depth, elements byte, width uint16) {
		l := Limits{MaxDepth: int(depth), MaxElements: int(elements), MaxValueLength: int(width), MaxTotalBytes: len(b)}
		v, err := ParseWithLimits(b, l)
		if err != nil {
			return
		}
		raw, err := MarshalWithLimits(v, l)
		if err != nil || !bytes.Equal(raw, b) {
			t.Fatal("limit mismatch", l, err)
		}
		if got, err := ParseOne(b); err == nil {
			testutil.Wire(t, got, b)
		}
	})
}

func FuzzOne(f *testing.F) {
	for _, s := range []string{"620482024121", "9F810100", "80008000", "E1800000", ""} {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		items, seqErr := Parse(b)
		v, err := ParseOne(b)
		if (err == nil) != (seqErr == nil && len(items) == 1) {
			t.Fatal("single-object parser accepted a different cardinality")
		}
		if err == nil {
			testutil.Wire(t, v, b)
		}
	})
}

func TestMinimalHighTagNumber(t *testing.T) {
	for i := range 256 {
		prefix := byte(i)
		if prefix&31 != 31 || prefix == 0xff {
			continue
		}
		for n := range byte(31) {
			wire := []byte{prefix, n, 0}
			if _, err := ParseOne(wire); !errors.Is(err, ErrTag) {
				t.Fatalf("accepted non-minimal tag %X", wire[:2])
			}
			v := TLV{Tag: Tag(prefix)<<8 | Tag(n)}
			if _, err := v.MarshalBinary(); !errors.Is(err, ErrTag) {
				t.Fatalf("encoded non-minimal tag %X", v.Tag)
			}
		}
	}
	for _, s := range []string{"5F1F00", "5F7F00", "5F810000", "5F81810100"} {
		b := testutil.Hex(s)
		obj, err := ParseOne(b)
		if err != nil {
			t.Fatal(s, err)
		}
		testutil.Wire(t, obj, b)
	}
}

func TestJSON(t *testing.T) {
	v, err := ParseOne(testutil.Hex("E10B8501FF85005F200100E200"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) != `{"tag":"E1","children":[{"tag":"85","value":"FF"},{"tag":"85","value":""},{"tag":"5F20","value":"00"},{"tag":"E2","children":[]}]}` {
		t.Fatal(string(b), err)
	}
	cycle := []TLV{{Tag: 0xE1}}
	cycle[0].Children = cycle
	if _, err := json.Marshal(cycle); err == nil {
		t.Fatal("cyclic tree")
	}
}
