package sim_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/card"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
	"github.com/gomaja-labs/go-uicc/sim"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func send(t *testing.T, link card.Transmitter, c apdu.Command, want apdu.StatusWord) []byte {
	t.Helper()
	r, err := link.Transmit(t.Context(), c)
	if err != nil || r.SW != want {
		t.Fatalf("CLA %02X INS %02X P1 %02X P2 %02X: %v, %v, want %v", c.CLA, c.INS, c.P1, c.P2, r.SW, err, want)
	}
	return r.Data
}

func selectID(id fs.FID) apdu.Command     { c, _ := apdu.SelectFile(id); return c }
func selectApp(id aid.AID) apdu.Command   { c, _ := apdu.SelectAID(id); return c }
func selectPath(p ...fs.FID) apdu.Command { c, _ := apdu.SelectPath(p); return c }
func described(t *testing.T, link card.Transmitter, c apdu.Command) fcp.Template {
	t.Helper()
	data := send(t, link, c, apdu.SWSuccess)
	template, err := fcp.Parse(data)
	must(t, err)
	testutil.Wire(t, template, data)
	return template
}

func fixture(t *testing.T) *sim.Card {
	t.Helper()
	s := sim.New()
	must(t, s.AddADF(aid.USIM, nil))
	must(t, s.AddADF(aid.ISIM, nil))
	must(t, s.AddFile("", fs.Path{fs.MF, fs.DFTelecom}, sim.File{Structure: fcp.DF}))
	must(t, s.AddFile("", fs.Path{fs.DFGSM}, sim.File{Structure: fcp.DF}))
	must(t, s.AddFile("", fs.Path{fs.EFPL}, sim.File{Structure: fcp.Transparent, Data: []byte("enfr"), Update: sim.Verified}))
	must(t, s.AddFile("", fs.Path{fs.EFDIR}, sim.File{Structure: fcp.LinearFixed, RecordLength: 2, Data: []byte("AABBCC"), SFI: 3, Update: sim.Never}))
	must(t, s.AddFile("", fs.Path{fs.DFTelecom, fs.EFRMA}, sim.File{Structure: fcp.LinearFixed, RecordLength: 4, Data: []byte("111122223333")}))
	must(t, s.AddFile(aid.USIM, fs.Path{fs.ADF, fs.DF5GS}, sim.File{Structure: fcp.DF}))
	must(t, s.AddFile(aid.USIM, fs.Path{fs.DF5GS, fs.EF5GS3GPPLOCI}, sim.File{Structure: fcp.Transparent, Data: make([]byte, 20)}))
	must(t, s.AddFile(aid.USIM, fs.Path{fs.EFAD}, sim.File{Structure: fcp.Transparent, Data: []byte{0, 0, 0, 2}, SFI: 1, Exclusive: true}))
	must(t, s.AddFile(aid.ISIM, fs.Path{fs.EFIST}, sim.File{Structure: fcp.Transparent, Data: []byte{7}, Read: sim.Never, NoSFI: true}))
	return s
}

func TestSelection(t *testing.T) {
	s := fixture(t)
	if v := described(t, s, apdu.Status()); v.FID != fs.MF || v.Structure != fcp.DF || !v.Shareable {
		t.Error(v)
	}
	if v := described(t, s, selectApp(aid.USIM)); !bytes.Equal(v.DFName, aid.USIM.Bytes()) || v.FID != 0 {
		t.Error(v)
	}
	if v := described(t, s, selectID(fs.EFAD)); v.FID != fs.EFAD || v.FileSize != 4 || v.Shareable || v.EffectiveSFI() != 1 {
		t.Error(v)
	}
	if v := described(t, s, apdu.Status()); !bytes.Equal(v.DFName, aid.USIM.Bytes()) {
		t.Fatal(v)
	}
	for _, step := range []struct {
		c  apdu.Command
		id fs.FID
	}{
		{selectID(fs.MF), fs.MF},
		{selectPath(fs.ADF, fs.DF5GS, fs.EF5GS3GPPLOCI), fs.EF5GS3GPPLOCI},
		{apdu.Status(), fs.DF5GS},
		{selectID(fs.ADF), 0},
		{selectPath(fs.DF5GS), fs.DF5GS},
		{apdu.Command{INS: apdu.INSSelect, P1: 3, P2: 4, Le: 256}, 0},
		{selectPath(fs.MF, fs.DFTelecom, fs.EFRMA), fs.EFRMA},
		{selectID(fs.DFGSM), fs.DFGSM},
		{selectID(fs.MF), fs.MF},
		{apdu.Command{INS: apdu.INSSelect, P1: 1, P2: 4, Data: []byte{0x7f, 0x10}, Le: 256}, fs.DFTelecom},
	} {
		if v := described(t, s, step.c); v.FID != step.id {
			t.Errorf("%v want %v", v, step.id)
		}
	}
	send(t, s, selectID(fs.EFPL), apdu.SWFileNotFound)
	c := apdu.Status()
	c.P2 = 1
	if b := send(t, s, c, apdu.SWSuccess); !bytes.Equal(b, append([]byte{0x84, 7}, aid.USIM.Bytes()...)) {
		t.Error(b)
	}
	c.P2 = 12
	send(t, s, c, apdu.SWSuccess)
	c = selectApp(aid.USIM)
	c.P2 = 0x4c
	c.Le = 0
	send(t, s, c, apdu.SWSuccess)
	send(t, s, selectID(fs.ADF), apdu.SWFileNotFound)
	if v := described(t, s, apdu.Status()); v.FID != fs.MF {
		t.Error(v)
	}
}

func TestAIDOccurrence(t *testing.T) {
	s := sim.New()
	a, b := aid.USIM+"\x01", aid.USIM+"\x02"
	for _, id := range []aid.AID{b, aid.ISIM, a} {
		must(t, s.AddADF(id, nil))
	}
	for _, tc := range []struct {
		p2   byte
		want aid.AID
	}{{4, b}, {6, a}, {7, b}, {5, b}, {6, a}} {
		c := selectApp(aid.USIM)
		c.P2 = tc.p2
		if got := described(t, s, c).DFName; !bytes.Equal(got, tc.want.Bytes()) {
			t.Fatalf("got %x, want %v", got, tc.want)
		}
	}
	c := selectApp(aid.USIM)
	c.P2 = 6
	send(t, s, c, apdu.SWFileNotFound)
	c = selectApp(b)
	c.P2 = 0x4c
	send(t, s, c, apdu.SWConditions)
	s.Reset()
	c = selectApp(aid.USIM)
	c.P2 = 5
	if got := described(t, s, c).DFName; !bytes.Equal(got, a.Bytes()) {
		t.Fatal(got)
	}
}

func TestInvalidMounts(t *testing.T) {
	s := fixture(t)
	for _, id := range []aid.AID{"", aid.USIM} {
		if err := s.AddADF(id, nil); err == nil {
			t.Error(id)
		}
	}
	regular := sim.File{Structure: fcp.Transparent, Data: []byte{1}}
	for _, tc := range []struct {
		app  aid.AID
		p    fs.Path
		file sim.File
	}{
		{"", nil, regular}, {"", fs.Path{fs.MF}, regular}, {"", fs.Path{fs.ADF, 1}, regular}, {aid.USIM, fs.Path{fs.MF, 1}, regular}, {aid.CSIM, fs.Path{1}, regular},
		{"", fs.Path{fs.EFPL}, regular}, {"", fs.Path{fs.EFPL, 1}, regular}, {"", fs.Path{fs.DF5GS, 1}, regular},
		{"", fs.Path{0x2F03}, regular}, {"", fs.Path{1}, sim.File{}}, {"", fs.Path{1}, sim.File{Structure: fcp.DF, Data: []byte{1}}},
		{"", fs.Path{1}, sim.File{Structure: fcp.LinearFixed, RecordLength: 2, Data: []byte{1}}},
		{"", fs.Path{1}, sim.File{Structure: fcp.Transparent, Read: 77, Data: []byte{1}}},
		{"", fs.Path{1}, sim.File{Structure: fcp.Cyclic, RecordLength: 1, Data: make([]byte, 255)}},
	} {
		if err := s.AddFile(tc.app, tc.p, tc.file); err == nil {
			t.Error(tc)
		}
	}
}

func TestBinaryAccessAndBounds(t *testing.T) {
	s := fixture(t)
	r, _ := apdu.ReadBinary(0, 4)
	send(t, s, r, apdu.SWNoEF)
	v := described(t, s, selectID(fs.EFPL))
	if !bytes.Equal(v.SecurityAttributes.Value, []byte{3, 16, 0}) || v.EffectiveSFI() != 5 {
		t.Fatal(v)
	}
	u, _ := apdu.UpdateBinary(2, []byte("de"))
	send(t, s, u, apdu.SWSecurity)
	must(t, s.SetVerified(0, true))
	send(t, s, u, apdu.SWSuccess)
	u.Data[0] = 'X'
	bad, _ := apdu.UpdateBinary(3, []byte("xy"))
	send(t, s, bad, apdu.SWOffset)
	for range 2 {
		b := send(t, s, r, apdu.SWSuccess)
		if string(b) != "ende" {
			t.Fatal(string(b))
		}
		clear(b)
	}
	eof, _ := apdu.ReadBinary(2, 3)
	if got := send(t, s, eof, apdu.SWEndOfFile); string(got) != "de" {
		t.Error(got)
	}
	eof.P2 = 4
	send(t, s, eof, apdu.SWOffset)
	bad.P1 = 0x80
	send(t, s, bad, apdu.SWBadParameters)
	read, _ := apdu.ReadBinarySFI(4, 0, 1)
	send(t, s, read, apdu.SWFileNotFound)
	read.P1 = 0x85
	send(t, s, read, apdu.SWSuccess)
	send(t, s, selectApp(aid.ISIM), apdu.SWSuccess)
	send(t, s, selectID(fs.EFIST), apdu.SWSuccess)
	send(t, s, r, apdu.SWSecurity)
	read.P1 = 0x87
	send(t, s, read, apdu.SWFileNotFound)
}

func TestSessionChunksAndReset(t *testing.T) {
	s := sim.New()
	original := bytes.Repeat([]byte{7}, 901)
	must(t, s.AddFile("", fs.Path{fs.EFICCID}, sim.File{Structure: fcp.Transparent, Data: original}))
	clear(original)
	session := card.NewSession(s, card.Options{})
	send(t, session, selectID(fs.EFICCID), apdu.SWSuccess)
	got, err := session.ReadBinary(t.Context(), 0, 901)
	must(t, err)
	if !bytes.Equal(got, bytes.Repeat([]byte{7}, 901)) {
		t.Error("original mutated")
	}
	data := bytes.Repeat([]byte{0, 1, 2}, 300)
	n, err := session.UpdateBinary(t.Context(), 1, data)
	must(t, err)
	if n != len(data) {
		t.Error(n)
	}
	s.Reset()
	send(t, s, selectID(fs.EFICCID), apdu.SWSuccess)
	got, err = session.ReadBinary(t.Context(), 1, 900)
	must(t, err)
	if !slices.Equal(got, data) {
		t.Error("content after reset")
	}
}

func TestManageChannels(t *testing.T) {
	s := fixture(t)
	ctx := t.Context()
	session := card.NewSession(s, card.Options{})
	send(t, s, selectApp(aid.USIM), apdu.SWSuccess)
	send(t, s, selectID(fs.EFAD), apdu.SWSuccess)
	first, err := session.OpenChannel(ctx)
	must(t, err)
	if first.Number() != 1 || described(t, first, apdu.Status()).FID != fs.MF {
		t.Fatal("new channel should select MF")
	}
	send(t, first, selectID(fs.ADF), apdu.SWFileNotFound)
	send(t, first, selectApp(aid.USIM), apdu.SWSuccess)
	send(t, first, selectID(fs.EFAD), apdu.SWConditions)
	send(t, s, selectID(fs.MF), apdu.SWSuccess)
	send(t, first, selectID(fs.EFAD), apdu.SWSuccess)
	open := apdu.OpenChannel()
	open.CLA = 1
	if got := send(t, s, open, apdu.SWSuccess); !bytes.Equal(got, []byte{2}) {
		t.Error(got)
	}
	status, _ := apdu.Status().WithChannel(2)
	if got := described(t, s, status); !bytes.Equal(got.DFName, aid.USIM.Bytes()) {
		t.Error(got)
	}
	read, _ := apdu.ReadBinary(0, 1)
	read.CLA = 2
	send(t, s, read, apdu.SWNoEF)
	send(t, s, apdu.OpenChannel(), apdu.SWSuccess)
	send(t, s, apdu.OpenChannel(), apdu.SWUnsupported)
	must(t, first.Close(ctx))
	closeCmd, _ := apdu.CloseChannel(1)
	send(t, s, closeCmd, apdu.SWChannelUnsupported)
	send(t, s, open, apdu.SWChannelUnsupported)
	if err = s.SetVerified(1, true); err == nil {
		t.Fatal("closed")
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Transmit(ctx, apdu.OpenChannel()); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if got := send(t, s, apdu.OpenChannel(), apdu.SWSuccess); got[0] != 1 {
		t.Fatal(got)
	}
}

func TestResponseContinuations(t *testing.T) {
	s := fixture(t)
	c := selectID(fs.EFPL)
	want := send(t, s, c, apdu.SWSuccess)
	c.Le = 0
	follow, _ := apdu.GetResponse(len(want))
	pending := apdu.StatusWord(0x6100 | len(want))
	send(t, s, c, pending)
	if got := send(t, s, follow, apdu.SWSuccess); !bytes.Equal(want, got) {
		t.Error(got)
	}
	send(t, s, follow, apdu.SWTechnical)
	send(t, s, apdu.OpenChannel(), apdu.SWSuccess)
	send(t, s, c, pending)
	follow.CLA = 1
	send(t, s, follow, apdu.SWTechnical)
	follow.CLA = 0
	send(t, s, follow, apdu.SWTechnical)
	send(t, s, c, pending)
	other, _ := apdu.Status().WithChannel(1)
	send(t, s, other, apdu.SWSuccess)
	send(t, s, follow, apdu.SWTechnical)
	c.Le = 3
	session := card.NewSession(s, card.Options{AutoGetResponse: true})
	if got := send(t, session, c, apdu.SWSuccess); !bytes.Equal(want, got) {
		t.Error(got)
	}
}

func TestUnambiguousFIDs(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		s := sim.New()
		must(t, s.AddADF(aid.USIM, nil))
		must(t, s.AddFile("", fs.Path{fs.DFGSM}, sim.File{Structure: fcp.DF}))
		regular := sim.File{Structure: fcp.Transparent, Data: []byte{1}}
		a, b := fs.Path{fs.EFPL}, fs.Path{fs.DFGSM, fs.EFPL}
		if reverse {
			a, b = b, a
		}
		must(t, s.AddFile("", a, regular))
		if err := s.AddFile("", b, regular); !errors.Is(err, sim.ErrDuplicate) {
			t.Error(reverse, err)
		}
		if err := s.AddFile("", fs.Path{fs.DFGSM, fs.DFGSM}, regular); !errors.Is(err, sim.ErrDuplicate) {
			t.Error(reverse, err)
		}
		if err := s.AddFile(aid.USIM, fs.Path{fs.DFGSM}, regular); !errors.Is(err, sim.ErrDuplicate) {
			t.Error(reverse, err)
		}
	}
}

func TestMasterFileSystemCommands(t *testing.T) {
	v := described(t, sim.New(), selectID(fs.MF))
	if len(v.Proprietary) != 2 || v.Proprietary[1].Tag != 0x87 || !bytes.Equal(v.Proprietary[1].Value, []byte{0}) {
		t.Fatal(v.Proprietary)
	}
}
