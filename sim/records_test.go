package sim_test

import (
	"testing"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/sim"
)

func rec(mode apdu.RecordMode, num byte, length int) apdu.Command {
	c, _ := (apdu.RecordRef{Mode: mode, Number: num}).Read(length)
	return c
}

func TestLinearRecords(t *testing.T) {
	s := fixture(t)
	v := described(t, s, selectID(fs.EFDIR))
	if v.RecordLength != 2 || v.RecordCount != 3 || v.FileSize != 6 || v.Structure != fcp.LinearFixed {
		t.Fatal(v)
	}
	curr := rec(apdu.Absolute, 0, 2)
	next := rec(apdu.Next, 0, 2)
	prev := rec(apdu.Previous, 0, 2)
	send(t, s, curr, apdu.SWRecordNotFound)
	send(t, s, rec(apdu.Next, 0, 1), 0x6C02)
	if got := send(t, s, next, apdu.SWSuccess); string(got) != "AA" {
		t.Fatal(got)
	}
	send(t, s, prev, apdu.SWRecordNotFound)
	send(t, s, rec(apdu.Absolute, 3, 2), apdu.SWSuccess)
	send(t, s, rec(apdu.Absolute, 4, 2), apdu.SWRecordNotFound)
	if got := send(t, s, curr, apdu.SWSuccess); string(got) != "AA" {
		t.Fatal(got)
	}
	send(t, s, next, apdu.SWSuccess)
	update, _ := (apdu.RecordRef{Mode: apdu.Previous}).Update([]byte("XY"))
	send(t, s, update, apdu.SWSecurity)
	if got := send(t, s, curr, apdu.SWSuccess); string(got) != "BB" {
		t.Fatal(got)
	}
	send(t, s, next, apdu.SWSuccess)
	send(t, s, next, apdu.SWRecordNotFound)
	if got := send(t, s, curr, apdu.SWSuccess); string(got) != "CC" {
		t.Fatal(got)
	}
	viaSFI, _ := (apdu.RecordRef{SFI: 3, Mode: apdu.Next}).Read(2)
	if got := send(t, s, viaSFI, apdu.SWSuccess); string(got) != "AA" {
		t.Fatal(got)
	}
	r, _ := apdu.ReadBinary(0, 1)
	send(t, s, r, apdu.SWIncompatible)
	send(t, s, selectID(fs.EFPL), apdu.SWSuccess)
	send(t, s, next, apdu.SWIncompatible)
}

func TestRecordUpdates(t *testing.T) {
	s := fixture(t)
	send(t, s, selectPath(fs.MF, fs.DFTelecom, fs.EFRMA), apdu.SWSuccess)
	prev := rec(apdu.Previous, 0, 4)
	if got := send(t, s, prev, apdu.SWSuccess); string(got) != "3333" {
		t.Fatal(got)
	}
	for _, step := range []struct {
		mode    apdu.RecordMode
		n       byte
		value   string
		sw      apdu.StatusWord
		current string
	}{
		{apdu.Next, 0, "4444", apdu.SWRecordNotFound, "3333"},
		{apdu.Previous, 0, "555", apdu.SWWrongLength, "3333"},
		{apdu.Previous, 0, "AAAA", apdu.SWSuccess, "AAAA"},
		{apdu.Absolute, 1, "BBBB", apdu.SWSuccess, "AAAA"},
		{apdu.Absolute, 0, "CCCC", apdu.SWSuccess, "CCCC"},
		{apdu.Next, 0, "DDDD", apdu.SWSuccess, "DDDD"},
	} {
		c, _ := (apdu.RecordRef{Mode: step.mode, Number: step.n}).Update([]byte(step.value))
		send(t, s, c, step.sw)
		if got := send(t, s, rec(apdu.Absolute, 0, 4), apdu.SWSuccess); string(got) != step.current {
			t.Fatal(step, got)
		}
	}
}

func TestCyclicRecords(t *testing.T) {
	s := sim.New()
	must(t, s.AddFile("", fs.Path{0x2F10}, sim.File{Structure: fcp.Cyclic, RecordLength: 2, Data: []byte("AABBCC")}))
	send(t, s, selectID(0x2F10), apdu.SWSuccess)
	send(t, s, apdu.OpenChannel(), apdu.SWSuccess)
	selectOther := selectID(0x2F10)
	selectOther.CLA = 1
	send(t, s, selectOther, apdu.SWSuccess)
	other := rec(apdu.Next, 0, 2)
	other.CLA = 1
	send(t, s, other, apdu.SWSuccess)
	for _, step := range []struct {
		mode apdu.RecordMode
		want string
	}{{apdu.Previous, "CC"}, {apdu.Next, "AA"}, {apdu.Previous, "CC"}, {apdu.Previous, "BB"}} {
		if got := send(t, s, rec(step.mode, 0, 2), apdu.SWSuccess); string(got) != step.want {
			t.Fatal(got)
		}
	}
	bad, _ := apdu.UpdateRecord(3, []byte("EE"))
	send(t, s, bad, apdu.SWBadParameters)
	u, _ := (apdu.RecordRef{Mode: apdu.Previous}).Update([]byte("DD"))
	send(t, s, u, apdu.SWSuccess)
	for i, want := range []string{"DD", "DD", "AA", "BB"} {
		if got := send(t, s, rec(apdu.Absolute, byte(i), 2), apdu.SWSuccess); string(got) != want {
			t.Fatal(got)
		}
	}
	// The other channel's physical record stays selected after rotation.
	other = rec(apdu.Absolute, 0, 2)
	other.CLA = 1
	if got := send(t, s, other, apdu.SWSuccess); string(got) != "AA" {
		t.Error(got)
	}
}
