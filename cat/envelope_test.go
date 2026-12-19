package cat

import (
	"bytes"
	"testing"
	"time"

	"github.com/gomaja-labs/go-uicc/ctlv"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

const (
	smsWire   = "D10E8202838106039121F38B030001FF"
	eventWire = "D60799010482028281"
	timerWire = "D70C82028281A40108A503214365"
)

func TestEnvelopes(t *testing.T) {
	sms, err := SMSPP([]byte{0x91, 0x21, 0xf3}, []byte{0, 1, 255})
	if err != nil {
		t.Fatal(err)
	}
	event, err := EventDownload(4, Terminal)
	if err != nil {
		t.Fatal(err)
	}
	timer, err := TimerExpiration(8, 12*time.Hour+34*time.Minute+56*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for i, x := range []Envelope{sms, event, timer} {
		b := testutil.Hex([]string{smsWire, eventWire, timerWire}[i])
		testutil.Wire(t, x, b)
		cmd, err := x.Command()
		if err != nil {
			t.Fatal(err)
		}
		testutil.Wire(t, cmd, append([]byte{128, 0xc2, 0, 0, byte(len(b))}, b...))
		got, err := ParseEnvelope(b)
		if err != nil || got.Tag != x.Tag {
			t.Fatal(got, err)
		}
		testutil.Wire(t, got, b)
	}
	addr, tpdu, ok := sms.SMS()
	if !ok || !bytes.Equal(addr, []byte{0x91, 0x21, 0xf3}) || !bytes.Equal(tpdu, []byte{0, 1, 255}) {
		t.Error(addr, tpdu, ok)
	}
	id, elapsed, ok := timer.Timer()
	if !ok || id != 8 || elapsed != 45296*time.Second {
		t.Fatal(id, elapsed, ok)
	}
	noAddr, err := SMSPP(nil, []byte{1})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, noAddr, testutil.Hex("D107820283818B0101"))
	cmd, err := Fetch(256)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, cmd, testutil.Hex("8012000000"))
	for _, n := range []int{-1, 0, 257} {
		if _, err := Fetch(n); err == nil {
			t.Error(n)
		}
	}
}

func TestInvalidEnvelopes(t *testing.T) {
	for _, s := range []string{"", "D100", "D200", "D1810100", "D107820282818B0101", "D107820283818C0101", "D107820283818B0101FF", "D60482028281", "D60799010482028282", "D70C82028281A40100A503000000", "D70C82028281A40101A503006A00", "D70C82028281A40101A503000006"} {
		if _, err := ParseEnvelope(testutil.Hex(s)); err == nil {
			t.Error(s)
		}
	}
	if _, err := SMSPP(nil, nil); err == nil {
		t.Fatal("empty TPDU")
	}
	if _, err := EventDownload(4, Terminal, ctlv.TLV{Tag: TagEventList}); err == nil {
		t.Fatal("duplicate event")
	}
	for _, d := range []time.Duration{-1, 1, 100 * time.Hour} {
		if _, err := TimerExpiration(1, d); err == nil {
			t.Error(d)
		}
	}
}

func FuzzEnvelope(f *testing.F) {
	for _, s := range []string{smsWire, eventWire, timerWire, "D100"} {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		e, err := ParseEnvelope(b)
		if err != nil {
			return
		}
		r, err := e.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		round, err := ParseEnvelope(r)
		if err != nil {
			t.Fatal(err)
		}
		testutil.Wire(t, round, r)
	})
}

func TestEventRequirements(t *testing.T) {
	state := ChannelStatus{Channel: 3, State: Established}
	status, err := state.Object()
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		event  byte
		source Device
		body   []ctlv.TLV
		ok     bool
	}{
		{4, Terminal, nil, true}, {4, Network, nil, false}, {5, Display, nil, true}, {5, Terminal, nil, false},
		{7, Terminal, []ctlv.TLV{required(TagLanguage, 'e', 'n')}, true},
		{7, Terminal, nil, false}, {7, Terminal, []ctlv.TLV{required(TagLanguage, 1)}, false},
		{3, Terminal, []ctlv.TLV{required(TagLocationStatus, 0), required(TagLocation, 0x02, 0xf8, 0x51, 0, 1, 0, 2)}, true},
		{3, Terminal, []ctlv.TLV{required(TagLocationStatus, 2)}, true},
		{3, Terminal, []ctlv.TLV{required(TagLocationStatus, 3)}, false},
		{3, Terminal, []ctlv.TLV{required(TagLocationStatus, 0)}, false},
		{3, Terminal, []ctlv.TLV{required(TagLocationStatus, 1), required(TagLocation, 0)}, false},
		{9, Terminal, nil, false}, {9, Terminal, []ctlv.TLV{status}, false},
		{9, Terminal, []ctlv.TLV{required(TagDataLength, 5), status}, false},
		{9, Terminal, []ctlv.TLV{status, required(TagDataLength, 5)}, true},
		{10, Terminal, nil, false}, {10, Terminal, []ctlv.TLV{status}, true},
		{10, Terminal, []ctlv.TLV{required(TagChannelStatus, 0, 0)}, false},
	} {
		e, err := EventDownload(x.event, x.source, x.body...)
		if (err == nil) != x.ok {
			t.Errorf("%+v: %v", x, err)
		}
		if err == nil {
			b, err := e.MarshalBinary()
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := ParseEnvelope(b)
			if err != nil {
				t.Fatal(err)
			}
			testutil.Wire(t, parsed, b)
		}
	}
}
