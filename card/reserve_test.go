package card

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/sim"
)

func TestReserveLifetime(t *testing.T) {
	ctx := t.Context()
	s := scripted(t, Options{}, exchange{"80F2000000", "9000"}, exchange{"80F2000000", "9000"})
	var saved Transmitter
	err := Reserve(ctx, s, func(tx Transmitter) error {
		saved = tx
		return Reserve(ctx, tx, func(nested Transmitter) error {
			if nested != tx {
				t.Fatal("nested reservation changed the handle")
			}
			if _, err := nested.Transmit(ctx, apdu.Status()); err != nil {
				t.Fatal(err)
			}
			return errLink
		})
	})
	if !errors.Is(err, errLink) {
		t.Fatal(err)
	}
	if _, err := saved.Transmit(ctx, apdu.Status()); !errors.Is(err, ErrReleased) {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() != "stop" {
				t.Fatal("missing callback panic")
			}
		}()
		_ = s.Reserve(ctx, func(tx Transmitter) error {
			saved = tx
			panic("stop")
		})
	}()
	if _, err := saved.Transmit(ctx, apdu.Status()); !errors.Is(err, ErrReleased) {
		t.Fatal(err)
	}
	if _, err := s.Transmit(ctx, apdu.Status()); err != nil {
		t.Fatal(err)
	}
}

func TestReserveFallback(t *testing.T) {
	link := &script{t: t}
	err := Reserve(t.Context(), link, func(tx Transmitter) error {
		if tx != link {
			t.Fatal("expected original transmitter")
		}
		return errLink
	})
	if !errors.Is(err, errLink) {
		t.Fatal(err)
	}
}

func TestReserveCancelledWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewSession(sim.New(), Options{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		err := s.Reserve(t.Context(), func(Transmitter) error {
			done := make(chan error, 1)
			go func() {
				done <- s.Reserve(ctx, func(Transmitter) error {
					return errors.New("entered busy session")
				})
			}()
			synctest.Wait()
			cancel()
			return <-done
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}

func TestReservedLease(t *testing.T) {
	ctx := t.Context()
	s := scripted(t, Options{}, exchange{"0070000001", "019000"},
		exchange{"81F2000000", "9000"}, exchange{"00708001", "9000"})
	ch, err := s.OpenChannel(ctx)
	if err != nil {
		t.Fatal(err)
	}
	closeCmd, _ := apdu.CloseChannel(1)
	check := func(tx Transmitter, cmds ...apdu.Command) {
		t.Helper()
		for _, cmd := range cmds {
			if _, err := tx.Transmit(ctx, cmd); !errors.Is(err, apdu.ErrChannel) {
				t.Fatalf("command %+v returned %v", cmd, err)
			}
		}
	}
	err = s.Reserve(ctx, func(tx Transmitter) error {
		check(tx, apdu.Command{CLA: 1}, closeCmd)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = ch.Reserve(ctx, func(tx Transmitter) error {
		check(tx, apdu.Command{CLA: 2}, apdu.OpenChannel(), closeCmd)
		_, err := tx.Transmit(ctx, apdu.Status())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ch.Reserve(ctx, func(Transmitter) error { return nil }); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}

// Observe the gap above Channel.Transmit, after an unreserved call would
// already have released the session gate.
type observeResponse struct {
	Transmitter
	after func(apdu.Response)
}

func (o observeResponse) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	r, err := o.Transmitter.Transmit(ctx, c)
	o.after(r)
	return r, err
}

func (o observeResponse) Reserve(ctx context.Context, fn func(Transmitter) error) error {
	return Reserve(ctx, o.Transmitter, func(tx Transmitter) error {
		return fn(observeResponse{tx, o.after})
	})
}

func TestT0ReservesBothChannels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		s := NewSession(sim.New(), Options{})
		first, err := s.OpenChannel(ctx)
		if err != nil {
			t.Fatal(err)
		}
		second, err := s.OpenChannel(ctx)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		observed := false
		link := observeResponse{first, func(r apdu.Response) {
			if r.SW.SW1() != 0x61 {
				return
			}
			observed = true
			go func() {
				status, err := second.Transmit(ctx, apdu.Status())
				if err == nil && status.SW != apdu.SWSuccess {
					err = &apdu.StatusError{SW: status.SW}
				}
				done <- err
			}()
			synctest.Wait()
			select {
			case err := <-done:
				t.Fatalf("second channel finished before GET RESPONSE, error %v", err)
			default:
			}
		}}
		cmd, _ := apdu.SelectFile(fs.MF)
		r, err := T0(link).Transmit(ctx, cmd)
		if err != nil || !observed || r.SW != apdu.SWSuccess || len(r.Data) == 0 || r.Data[0] != 0x62 {
			t.Fatal(observed, r, err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}
