package card

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

type exchange struct{ in, out string }
type script struct {
	t     *testing.T
	calls []exchange
}

func (s *script) Transmit(_ context.Context, c apdu.Command) (apdu.Response, error) {
	s.t.Helper()
	if len(s.calls) == 0 {
		s.t.Fatalf("unexpected command %+v", c)
	}
	x := s.calls[0]
	s.calls = s.calls[1:]
	testutil.Wire(s.t, c, testutil.Hex(x.in))
	if x.out == "error" {
		return apdu.Response{}, errLink
	}
	return apdu.ParseResponse(testutil.Hex(x.out))
}

func scripted(t *testing.T, o Options, calls ...exchange) *Session {
	t.Helper()
	link := &script{t, calls}
	t.Cleanup(func() {
		if len(link.calls) > 0 {
			t.Errorf("%d missing calls", len(link.calls))
		}
	})
	return NewSession(link, o)
}

var errLink = errors.New("link down")

func TestOptIn(t *testing.T) {
	for _, sw := range []string{"6103", "6C04", "9F02", "9101", "9300"} {
		s := scripted(t, Options{}, exchange{"00B0000001", sw})
		c, _ := apdu.ReadBinary(0, 1)
		r, err := s.Transmit(t.Context(), c)
		if err != nil {
			t.Fatal(err)
		}
		testutil.Wire(t, r, testutil.Hex(sw))
	}
	s := scripted(t, Options{AutoGetResponse: true, RetryReadOnly: true},
		exchange{"41B0000001", "6C02"}, exchange{"41B0000002", "ABCD6100"}, exchange{"41C0000000", "126101"}, exchange{"41C0000001", "349000"})
	r, err := s.Transmit(t.Context(), apdu.Command{CLA: 0x41, INS: 0xB0, Le: 1})
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, r, testutil.Hex("ABCD12349000"))
}

func TestNoBlindRetry(t *testing.T) {
	for _, wire := range []string{"00D6000001FF", "00DC010401FF", "00A40004023F0000", "0070000001", "80C2000001FF00", "8012000001", "80F2010000", "80B0000001", "0CB0000001", "00B2000208", "00200001010100"} {
		s := scripted(t, Options{RetryReadOnly: true}, exchange{wire, "6C00"})
		c, err := apdu.ParseCommand(testutil.Hex(wire))
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.Transmit(t.Context(), c)
		if err != nil || r.SW != 0x6C00 {
			t.Error(r, err)
		}
	}
	s := scripted(t, Options{RetryReadOnly: true}, exchange{"00B2010404", "6C00"}, exchange{"00B2010400", "6C01"})
	c, _ := apdu.ReadRecord(1, 4)
	r, err := s.Transmit(t.Context(), c)
	if err != nil || r.SW != 0x6C01 {
		t.Error(r, err)
	}
}

func TestBounded(t *testing.T) {
	c, _ := apdu.ReadBinary(0, 1)
	s := scripted(t, Options{AutoGetResponse: true, MaxGetResponse: 1}, exchange{"00B0000001", "AA6101"}, exchange{"00C0000001", "BB6101"})
	r, err := s.Transmit(t.Context(), c)
	if !errors.Is(err, ErrLimit) || !bytes.Equal(r.Data, []byte{0xaa, 0xbb}) {
		t.Error(r, err)
	}
	s = scripted(t, Options{AutoGetResponse: true, MaxResponseBytes: 1}, exchange{"00B0000001", "ABCD9000"})
	if _, err = s.Transmit(t.Context(), c); !errors.Is(err, ErrLimit) {
		t.Error(err)
	}
	s = scripted(t, Options{AutoGetResponse: true}, exchange{"00B0000001", "016101"}, exchange{"00C0000001", "error"})
	if r, err = s.Transmit(t.Context(), c); !errors.Is(err, errLink) || len(r.Data) != 1 {
		t.Error(r, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.Transmit(ctx, c); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestChannelLease(t *testing.T) {
	s := scripted(t, Options{}, exchange{"0070000001", "049000"}, exchange{"40B0000001", "009000"}, exchange{"00708004", "6985"}, exchange{"00708004", "9000"}, exchange{"0070000001", "049000"}, exchange{"00708004", "9000"})
	ch, err := s.OpenChannel(t.Context())
	if err != nil || ch.Number() != 4 {
		t.Fatal(ch, err)
	}
	c, _ := apdu.ReadBinary(0, 1)
	if _, err = ch.Transmit(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	other, _ := c.WithChannel(3)
	if _, err = ch.Transmit(t.Context(), other); !errors.Is(err, apdu.ErrChannel) {
		t.Fatal(err)
	}
	if err = ch.Close(t.Context()); err == nil {
		t.Error("failed close")
	}
	if err = ch.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	next, err := s.OpenChannel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ch.Transmit(t.Context(), c); !errors.Is(err, ErrClosed) {
		t.Error(err)
	}
	if err = ch.Close(t.Context()); !errors.Is(err, ErrClosed) {
		t.Error(err)
	}
	if err = next.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestOpenErrors(t *testing.T) {
	for _, sw := range []string{"009000", "149000", "9000", "01029000", "6881", "error"} {
		s := scripted(t, Options{}, exchange{"0070000001", sw})
		if _, err := s.OpenChannel(t.Context()); err == nil {
			t.Error(sw)
		}
	}
}

func TestChunks(t *testing.T) {
	s := scripted(t, Options{ChunkSize: 3}, exchange{"00B000FE03", "0102039000"}, exchange{"00B0010102", "04059000"},
		exchange{"00D600FE03010203", "9000"}, exchange{"00D60101020405", "6982"})
	b, err := s.ReadBinary(t.Context(), 254, 5)
	if err != nil || !bytes.Equal(b, []byte{1, 2, 3, 4, 5}) {
		t.Fatal(b, err)
	}
	n, err := s.UpdateBinary(t.Context(), 254, b)
	var status *apdu.StatusError
	if n != 3 || !errors.As(err, &status) || status.SW != apdu.SWSecurity {
		t.Fatal(n, err)
	}
	for _, x := range [][2]int{{-1, 2}, {0, -1}, {32767, 2}, {32768, 1}, {1, int(^uint(0) >> 1)}} {
		if _, err = s.ReadBinary(t.Context(), x[0], x[1]); err == nil {
			t.Error(x)
		}
	}
	if n, err = s.UpdateBinary(t.Context(), 32767, b); err == nil || n != 0 {
		t.Error(n, err)
	}
}

func TestChunkFailures(t *testing.T) {
	s := scripted(t, Options{}, exchange{"00B0000003", "01026282"}, exchange{"00B0000003", "9000"}, exchange{"00D60000020102", "error"})
	if b, err := s.ReadBinary(t.Context(), 0, 3); err == nil || len(b) != 2 {
		t.Error(b, err)
	}
	if _, err := s.ReadBinary(t.Context(), 0, 3); err == nil {
		t.Error("empty success")
	}
	if n, err := s.UpdateBinary(t.Context(), 0, []byte{1, 2}); n != 0 || !errors.Is(err, errLink) {
		t.Error(n, err)
	}
}

type funcLink func(context.Context, apdu.Command) (apdu.Response, error)

func (fn funcLink) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	return fn(ctx, c)
}

func TestExclusiveChain(t *testing.T) {
	var pending byte
	s := NewSession(funcLink(func(_ context.Context, c apdu.Command) (apdu.Response, error) {
		if c.INS == 0xC0 {
			if pending == 0 {
				return apdu.Response{}, fmt.Errorf("no response")
			}
			b := pending
			pending = 0
			return apdu.Response{Data: []byte{b}, SW: apdu.SWSuccess}, nil
		}
		if pending != 0 {
			return apdu.Response{}, fmt.Errorf("interleaved")
		}
		pending = c.P2
		return apdu.Response{SW: 0x6101}, nil
	}), Options{AutoGetResponse: true})
	var wg sync.WaitGroup
	for i := 1; i < 100; i++ {
		wg.Go(func() {
			b, err := s.ReadBinary(t.Context(), i, 1)
			if err != nil || !bytes.Equal(b, []byte{byte(i)}) {
				t.Error(i, b, err)
			}
		})
	}
	wg.Wait()
}

func TestProtectedContinuationAndImplicitSelection(t *testing.T) {
	for _, wire := range []string{"0CB0000001", "60B0000001", "A0B0000001", "10B0000001"} {
		s := scripted(t, Options{AutoGetResponse: true}, exchange{wire, "AB6102"})
		c, err := apdu.ParseCommand(testutil.Hex(wire))
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.Transmit(t.Context(), c)
		if err != nil || r.SW != 0x6102 || !bytes.Equal(r.Data, []byte{0xab}) {
			t.Errorf("%s: %v %v", wire, r, err)
		}
	}
	for _, wire := range []string{"00B0810001", "00B2010C01"} {
		s := scripted(t, Options{RetryReadOnly: true}, exchange{wire, "6C02"})
		c, err := apdu.ParseCommand(testutil.Hex(wire))
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.Transmit(t.Context(), c)
		if err != nil || r.SW != 0x6C02 {
			t.Errorf("%s: %v %v", wire, r, err)
		}
	}
}

func TestChannelAmbiguity(t *testing.T) {
	ctx := t.Context()
	for _, answer := range []string{"9000", "6985", "error", "6101"} {
		s := scripted(t, Options{AutoGetResponse: true}, exchange{"0070000001", "019000"}, exchange{"0070000001", "019000"},
			exchange{"00708001", answer}, exchange{"0070000001", "019000"}, exchange{"00708001", "9000"})
		previous, err := s.OpenChannel(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if ch, err := s.OpenChannel(ctx); ch != nil || !errors.Is(err, ErrResponse) {
			t.Fatal(ch, err)
		}
		if _, err = previous.Transmit(ctx, apdu.Status()); !errors.Is(err, ErrClosed) {
			t.Fatal(err)
		}
		next, err := s.OpenChannel(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = previous.Close(ctx); !errors.Is(err, ErrClosed) {
			t.Fatal(err)
		}
		if err = next.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInterruptedRead(t *testing.T) {
	s := scripted(t, Options{AutoGetResponse: true}, exchange{"00B0000004", "01026102"}, exchange{"00C0000002", "error"})
	b, err := s.ReadBinary(t.Context(), 0, 4)
	if !errors.Is(err, errLink) || !bytes.Equal(b, []byte{1, 2}) {
		t.Fatal(b, err)
	}
}

func TestOptionsAndChunkLimits(t *testing.T) {
	c := apdu.Status()
	for _, opts := range []Options{{MaxResponseBytes: apdu.MaxLe + 1}, {MaxResponseBytes: -1}, {MaxGetResponse: -1}, {ChunkSize: -1}, {ChunkSize: 257}} {
		if _, err := scripted(t, opts).Transmit(t.Context(), c); !errors.Is(err, ErrOptions) {
			t.Error(err)
		}
	}
	if _, err := NewSession(nil, Options{}).Transmit(t.Context(), c); !errors.Is(err, ErrOptions) {
		t.Error(err)
	}
	var requests []int
	link := funcLink(func(_ context.Context, c apdu.Command) (apdu.Response, error) {
		requests = append(requests, c.Le+len(c.Data))
		return apdu.Response{Data: make([]byte, c.Le), SW: apdu.SWSuccess}, nil
	})
	s := NewSession(link, Options{ChunkSize: 256})
	if _, err := s.ReadBinary(t.Context(), 0, 513); err != nil {
		t.Fatal(err)
	}
	if n, err := s.UpdateBinary(t.Context(), 0, make([]byte, 513)); err != nil || n != 513 {
		t.Fatal(n, err)
	}
	if !slices.Equal(requests, []int{256, 256, 1, 255, 255, 3}) {
		t.Error(requests)
	}
}

func TestCloseWithLostResponse(t *testing.T) {
	s := scripted(t, Options{}, exchange{"0070000001", "029000"}, exchange{"00708002", "error"})
	ch, err := s.OpenChannel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = ch.Close(t.Context()); !errors.Is(err, errLink) {
		t.Fatal(err)
	}
	if _, err = ch.Transmit(t.Context(), apdu.Status()); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	if err = ch.Close(t.Context()); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}

func TestCloseCancelledBeforeDispatch(t *testing.T) {
	s := scripted(t, Options{}, exchange{"0070000001", "029000"}, exchange{"00708002", "9000"})
	ch, err := s.OpenChannel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for range 64 {
		if err = ch.Close(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	if err = ch.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestBinaryAcknowledgesInternalRetries(t *testing.T) {
	ctx := t.Context()
	s := scripted(t, Options{ChunkSize: 2, RetryReadOnly: true},
		exchange{"00D60000020102", "63C1"}, exchange{"00D60002020304", "63CF"}, exchange{"00D600040105", "63C0"},
		exchange{"00B0000002", "010263C1"}, exchange{"00B0000202", "030463CF"}, exchange{"00B0000401", "0563C0"},
		exchange{"00D60000020102", "63C1"}, exchange{"00D60002020304", "63F1"},
		exchange{"00B0000002", "63C1"}, exchange{"002000010101", "63C2"})
	data := []byte{1, 2, 3, 4, 5}
	if n, err := s.UpdateBinary(ctx, 0, data); err != nil || n != len(data) {
		t.Fatal(n, err)
	}
	if got, err := s.ReadBinary(ctx, 0, len(data)); err != nil || !bytes.Equal(got, data) {
		t.Fatal(got, err)
	}
	var status *apdu.StatusError
	if n, err := s.UpdateBinary(ctx, 0, data); n != 2 || !errors.As(err, &status) || status.SW != 0x63f1 {
		t.Fatal(n, err)
	}
	if _, err := s.ReadBinary(ctx, 0, 2); !errors.Is(err, ErrResponse) {
		t.Fatal("empty read", err)
	}
	verify := apdu.Command{INS: 0x20, P2: 1, Data: []byte{1}}
	if r, err := s.Transmit(ctx, verify); err != nil || r.SW != 0x63c2 || r.SW.Success() {
		t.Fatal(r, err)
	}
}

func TestRawTransmitRespectsLease(t *testing.T) {
	ctx := t.Context()
	for _, n := range []int{1, 3, 4, 19} {
		s := scripted(t, Options{}, exchange{"0070000001", fmt.Sprintf("%02X9000", n)},
			exchange{"80F2000000", "9000"}, exchange{fmt.Sprintf("007080%02X", n), "9000"})
		ch, err := s.OpenChannel(ctx)
		if err != nil {
			t.Fatal(err)
		}
		read, _ := apdu.ReadBinary(0, 1)
		for _, cmd := range []apdu.Command{read, apdu.Status()} {
			cmd, err = cmd.WithChannel(n)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Transmit(ctx, cmd); !errors.Is(err, apdu.ErrChannel) {
				t.Fatal(n, err)
			}
		}
		closeCmd, _ := apdu.CloseChannel(n)
		if _, err = s.Transmit(ctx, closeCmd); !errors.Is(err, apdu.ErrChannel) {
			t.Fatal(n, err)
		}
		if _, err = s.Transmit(ctx, apdu.Status()); err != nil {
			t.Fatal(err)
		}
		if err = ch.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// Cancel as acquire returns its successful context check, with the gate held.
type cancelAfterAcquire struct {
	context.Context
	cancel context.CancelFunc
}

func (c cancelAfterAcquire) Err() error {
	err := c.Context.Err()
	c.cancel()
	return err
}

func TestCloseCancelledWithGateHeld(t *testing.T) {
	s := scripted(t, Options{}, exchange{"0070000001", "029000"}, exchange{"00708002", "9000"})
	ch, err := s.OpenChannel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := ch.Close(cancelAfterAcquire{ctx, cancel}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := ch.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestCloseCancelledAfterDispatch(t *testing.T) {
	for _, follow := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		s := NewSession(funcLink(func(_ context.Context, c apdu.Command) (apdu.Response, error) {
			if c.P1 == 0 && c.INS == apdu.INSManageChannel {
				return apdu.Response{Data: []byte{2}, SW: apdu.SWSuccess}, nil
			}
			if c.INS != apdu.INSManageChannel || c.P2 != 2 {
				t.Fatalf("unexpected command %+v", c)
			}
			cancel()
			if follow {
				return apdu.Response{SW: 0x6101}, nil
			}
			return apdu.Response{}, context.Canceled
		}), Options{AutoGetResponse: true})
		ch, err := s.OpenChannel(ctx)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		err = ch.Close(ctx)
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if err := ch.Close(t.Context()); !errors.Is(err, ErrClosed) {
			t.Fatal(err)
		}
	}
}

func TestBinaryProactive(t *testing.T) {
	for _, tc := range []struct{ size, stop int }{{1, 1}, {3, 1}, {3, 2}, {3, 3}} {
		var read, write []exchange
		data := []byte{1, 2, 3}[:tc.size]
		for i, b := range data[:tc.stop] {
			sw := "9000"
			if i+1 == tc.stop {
				sw = "9110"
			}
			read = append(read, exchange{fmt.Sprintf("00B000%02X01", i), fmt.Sprintf("%02X%s", b, sw)})
			write = append(write, exchange{fmt.Sprintf("00D600%02X01%02X", i, b), sw})
		}
		s := scripted(t, Options{ChunkSize: 1}, append(read, write...)...)
		var status *apdu.StatusError
		got, err := s.ReadBinary(t.Context(), 0, tc.size)
		if !bytes.Equal(got, data[:tc.stop]) || !errors.As(err, &status) || status.SW != 0x9110 || status.SW.Length() != 16 {
			t.Errorf("read %+v: %X %v", tc, got, err)
		}
		n, err := s.UpdateBinary(t.Context(), 0, data)
		if n != tc.stop || !errors.As(err, &status) || status.SW != 0x9110 || status.SW.Length() != 16 {
			t.Errorf("write %+v: %d %v", tc, n, err)
		}
	}
}

func TestContinuationWarningsStayManual(t *testing.T) {
	for _, sw := range []string{"62F1", "62F2", "62F3"} {
		s := scripted(t, Options{AutoGetResponse: true}, exchange{"00CB000000", "AA" + sw})
		r, err := s.Transmit(t.Context(), apdu.Command{INS: 0xcb, Le: 256})
		if err != nil || !bytes.Equal(r.Data, []byte{0xaa}) || fmt.Sprintf("%04X", uint16(r.SW)) != sw {
			t.Fatal(r, err)
		}
	}
}
