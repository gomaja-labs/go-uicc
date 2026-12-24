package sim_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/card"
	"github.com/gomaja-labs/go-uicc/cat"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
	"github.com/gomaja-labs/go-uicc/sim"
)

func TestToolkitSequence(t *testing.T) {
	s := fixture(t)
	send(t, s, apdu.OpenChannel(), apdu.SWSuccess)
	send(t, s, selectID(fs.EFPL), apdu.SWSuccess)
	p, err := cat.Refresh(1, cat.RefreshOptions{Mode: cat.FileChangeNotification, Files: []fs.Path{{fs.MF, fs.EFPL}}})
	must(t, err)
	q, err := cat.ProvideLocalInfo(2, 0)
	must(t, err)
	b, err := p.MarshalBinary()
	must(t, err)
	other, err := q.MarshalBinary()
	must(t, err)
	must(t, s.QueueProactive(p))
	must(t, s.QueueProactive(q))
	p.Objects[0].Value[0] = 0
	st, _ := apdu.Status().WithChannel(1)
	send(t, s, st, 0x9100|apdu.StatusWord(len(b)))
	fetch, err := cat.Fetch(len(b))
	must(t, err)
	fetch.CLA = 0x81
	send(t, s, fetch, apdu.SWClass)
	fetch.CLA = 0x80
	fetch.Le--
	send(t, s, fetch, 0x6C00|apdu.StatusWord(len(b)))
	fetch.Le++
	got := send(t, s, fetch, apdu.SWSuccess)
	if !bytes.Equal(b, got) {
		t.Fatal(got)
	}
	send(t, s, fetch, apdu.SWConditions)
	wrong, err := cat.TerminalResponse(q.Details, 0, nil)
	must(t, err)
	send(t, s, wrong, apdu.SWBadData)
	r, err := cat.TerminalResponse(p.Details, 0, nil)
	must(t, err)
	send(t, s, r, 0x9100|apdu.StatusWord(len(other)))
	if tr, ok := s.LastTerminalResponse(); !ok || tr.Details != p.Details {
		t.Error(tr, ok)
	}
	send(t, s, r, apdu.SWConditions)
	fetch.Le = len(other)
	send(t, s, fetch, apdu.SWSuccess)
	send(t, s, wrong, apdu.SWSuccess)
	read, _ := apdu.ReadBinary(0, 4)
	if got := send(t, s, read, apdu.SWSuccess); string(got) != "enfr" {
		t.Error(got)
	}
	if err = s.QueueProactive(cat.Proactive{}); err == nil {
		t.Fatal("empty command")
	}
	big, err := cat.SendSM(7, 0, nil, make([]byte, 250))
	must(t, err)
	if err = s.QueueProactive(big); err == nil {
		t.Fatal("overlong proactive command")
	}
	s.Reset()
	if _, ok := s.LastTerminalResponse(); ok {
		t.Error("response after reset")
	}
	send(t, s, fetch, apdu.SWConditions)
}

func TestEnvelopes(t *testing.T) {
	s := sim.New()
	sms, err := cat.SMSPP([]byte{0x91, 0x12}, []byte{0, 1, 2})
	must(t, err)
	event, err := cat.EventDownload(4, cat.Terminal)
	must(t, err)
	timer, err := cat.TimerExpiration(1, 30*time.Second)
	must(t, err)
	for _, v := range []cat.Envelope{sms, event, timer} {
		c, err := v.Command()
		must(t, err)
		send(t, s, c, apdu.SWSuccess)
		first, ok := s.LastEnvelope()
		if !ok {
			t.Fatal("no envelope")
		}
		testutil.Wire(t, first, c.Data)
		clear(first.Objects[0].Value)
		second, _ := s.LastEnvelope()
		testutil.Wire(t, second, c.Data)
		c.Data[0] = 0
		send(t, s, c, apdu.SWBadData)
	}
	s.Reset()
	if _, ok := s.LastEnvelope(); ok {
		t.Fatal("stale envelope")
	}
}

type application func(context.Context, apdu.Command) (apdu.Response, error)

func (fn application) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	return fn(ctx, c)
}

type domain func(context.Context, cat.Envelope) (apdu.Response, error)

func (fn domain) Envelope(ctx context.Context, e cat.Envelope) (apdu.Response, error) {
	return fn(ctx, e)
}

func TestPluggableHandlers(t *testing.T) {
	s := sim.New()
	data := bytes.Repeat([]byte{0xab}, 700)
	var calls int
	must(t, s.AddADF(aid.USIM, application(func(_ context.Context, c apdu.Command) (apdu.Response, error) {
		calls++
		if c.INS != 0x73 || len(c.Data) != 1 || c.Data[0] != 1 {
			t.Error(c)
		}
		c.Data[0] = 0
		return apdu.Response{Data: data, SW: apdu.SWSuccess}, nil
	})))
	cmd := apdu.Command{CLA: 0x80, INS: 0x73, Data: []byte{1}}
	send(t, s, cmd, apdu.SWInstruction)
	send(t, s, selectApp(aid.USIM), apdu.SWSuccess)
	session := card.NewSession(s, card.Options{AutoGetResponse: true})
	got := send(t, session, cmd, apdu.SWSuccess)
	if !bytes.Equal(data, got) || cmd.Data[0] != 1 || calls != 1 {
		t.Fatal("application exchange")
	}
	clear(got)
	if data[0] == 0 {
		t.Fatal("response aliases plugin data")
	}
	send(t, s, selectID(fs.MF), apdu.SWSuccess)
	send(t, s, cmd, apdu.SWInstruction)
	p, err := cat.ProvideLocalInfo(1, 0)
	must(t, err)
	b, err := p.MarshalBinary()
	must(t, err)
	s.SetSecurityDomain(domain(func(_ context.Context, e cat.Envelope) (apdu.Response, error) {
		_, tpdu, ok := e.SMS()
		if !ok || !bytes.Equal(tpdu, []byte{1, 2, 3}) {
			t.Error("unexpected envelope")
		}
		clear(e.Objects[0].Value)
		return apdu.Response{SW: apdu.SWSuccess, Data: []byte{0x7f}}, s.QueueProactive(p)
	}))
	e, err := cat.SMSPP(nil, []byte{1, 2, 3})
	must(t, err)
	envelope, err := e.Command()
	must(t, err)
	if got := send(t, session, envelope, 0x9100|apdu.StatusWord(len(b))); !bytes.Equal(got, []byte{0x7f}) {
		t.Error(got)
	}
	saved, ok := s.LastEnvelope()
	if !ok {
		t.Fatal("not saved")
	}
	testutil.Wire(t, saved, envelope.Data)
	s.SetSecurityDomain(domain(func(context.Context, cat.Envelope) (apdu.Response, error) { return apdu.Response{SW: apdu.SWBusy}, nil }))
	send(t, s, envelope, apdu.SWBusy)
}

func TestConcurrentCard(t *testing.T) {
	s := fixture(t)
	session := card.NewSession(s, card.Options{AutoGetResponse: true})
	var wg sync.WaitGroup
	for range 3 {
		ch, err := session.OpenChannel(t.Context())
		must(t, err)
		wg.Go(func() {
			for range 40 {
				c := selectID(fs.EFPL)
				c.Le = 0
				if _, err := ch.Transmit(t.Context(), c); err != nil {
					t.Error(err)
					return
				}
				b, err := ch.ReadBinary(t.Context(), 0, 4)
				if err != nil || string(b) != "enfr" {
					t.Error(err, b)
					return
				}
			}
			if err := ch.Close(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestHandlerFailure(t *testing.T) {
	s := sim.New()
	failure := errors.New("test error")
	must(t, s.AddADF(aid.USIM, application(func(context.Context, apdu.Command) (apdu.Response, error) {
		return apdu.Response{}, failure
	})))
	send(t, s, selectApp(aid.USIM), apdu.SWSuccess)
	if _, err := s.Transmit(t.Context(), apdu.Command{INS: 0x42}); !errors.Is(err, failure) {
		t.Error(err)
	}
}

func TestMissingCommandDetails(t *testing.T) {
	s := sim.New()
	p, err := cat.ProvideLocalInfo(1, 0)
	must(t, err)
	b, err := p.MarshalBinary()
	must(t, err)
	must(t, s.QueueProactive(p))
	f, err := cat.Fetch(len(b))
	must(t, err)
	send(t, s, f, apdu.SWSuccess)
	failed, err := cat.TerminalResponse(cat.CommandDetails{ComprehensionRequired: true}, 0x32, nil)
	must(t, err)
	send(t, s, failed, apdu.SWSuccess)
	send(t, s, failed, apdu.SWConditions)
}

func TestRejectExtendedToolkitAPDUs(t *testing.T) {
	s := fixture(t)
	for _, cmd := range []apdu.Command{
		{CLA: 0x80, INS: apdu.INSEnvelope, Data: make([]byte, 256)},
		{CLA: 0x80, INS: apdu.INSTerminalResponse, Data: make([]byte, 256)},
		{CLA: 0x80, INS: apdu.INSFetch, Le: 257},
		{CLA: 0x80, INS: apdu.INSFetch, Extended: true, Le: 1},
	} {
		send(t, s, cmd, apdu.SWWrongLength)
	}
}

func BenchmarkGetResponse64KiB(b *testing.B) {
	s := sim.New()
	data := make([]byte, 64<<10)
	err := s.AddADF(aid.USIM, application(func(context.Context, apdu.Command) (apdu.Response, error) {
		return apdu.Response{Data: data, SW: apdu.SWSuccess}, nil
	}))
	if err != nil {
		b.Fatal(err)
	}
	ctx := b.Context()
	if r, err := s.Transmit(ctx, selectApp(aid.USIM)); err != nil || r.SW != apdu.SWSuccess {
		b.Fatal(r.SW, err)
	}
	get, err := apdu.GetResponse(256)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		r, err := s.Transmit(ctx, apdu.Command{CLA: 0x80, INS: 0x73})
		if err != nil || r.SW != 0x6100 {
			b.Fatal(r.SW, err)
		}
		for left := len(data); left > 0; left -= get.Le {
			r, err = s.Transmit(ctx, get)
			want := apdu.StatusWord(0x6100)
			if left == get.Le {
				want = apdu.SWSuccess
			}
			if err != nil || len(r.Data) != get.Le || r.SW != want {
				b.Fatal(len(r.Data), r.SW, err)
			}
		}
	}
}

func TestContinuationOwnership(t *testing.T) {
	s := sim.New()
	data := bytes.Repeat([]byte{0x42}, 514)
	must(t, s.AddADF(aid.USIM, application(func(context.Context, apdu.Command) (apdu.Response, error) {
		return apdu.Response{Data: data, SW: 0x9110}, nil
	})))
	send(t, s, selectApp(aid.USIM), apdu.SWSuccess)
	first := send(t, s, apdu.Command{CLA: 0x80, INS: 0x73, Le: 1}, 0x6100)
	clear(data)
	if !bytes.Equal(first, []byte{0x42}) {
		t.Fatal(first)
	}
	clear(first[:cap(first)])
	for _, sw := range []apdu.StatusWord{0x6100, 0x6101, 0x9110} {
		get, err := apdu.GetResponse(256)
		must(t, err)
		got := send(t, s, get, sw)
		n := 256
		if sw == 0x9110 {
			n = 1
		}
		if !bytes.Equal(got, bytes.Repeat([]byte{0x42}, n)) {
			t.Fatal(got)
		}
		clear(got[:cap(got)])
	}
}
