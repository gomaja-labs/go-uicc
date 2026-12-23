package card

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

func TestProactive(t *testing.T) {
	s := scripted(t, Options{},
		exchange{"80F2000000", "AA9100"}, exchange{"80F2000000", "AA9110"},
		exchange{"80F2000000", "AA91FF"}, exchange{"80F2000000", "AA9201"},
		exchange{"80F2000000", "AA9110"})
	var lengths []int
	tx := Proactive(s, func(n int) { lengths = append(lengths, n) })
	for _, sw := range []string{"9000", "9000", "9000", "9201"} {
		r, err := tx.Transmit(t.Context(), apdu.Status())
		if err != nil {
			t.Fatal(err)
		}
		testutil.Wire(t, r, testutil.Hex("AA"+sw))
	}
	r, err := Proactive(s, nil).Transmit(t.Context(), apdu.Status())
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, r, testutil.Hex("AA9000"))
	if !slices.Equal(lengths, []int{256, 16, 255}) {
		t.Fatal(lengths)
	}
	broken := funcLink(func(context.Context, apdu.Command) (apdu.Response, error) {
		return apdu.Response{SW: 0x9110}, errLink
	})
	tx = Proactive(broken, func(int) { t.Error("callback on transport error") })
	if r, err := tx.Transmit(t.Context(), apdu.Status()); !errors.Is(err, errLink) || r.SW != 0x9110 {
		t.Fatal(r, err)
	}
}

func TestProactiveT0Reserve(t *testing.T) {
	ctx := t.Context()
	s := scripted(t, Options{}, exchange{"84A40004023F00", "9110"}, exchange{"00C0000000", "AA9000"})
	var lengths []int
	tx := Proactive(T0(s), func(n int) { lengths = append(lengths, n) })
	var saved Transmitter
	cmd, _ := apdu.ParseCommand(testutil.Hex("84A40004023F0000"))
	err := Reserve(ctx, tx, func(held Transmitter) error {
		saved = held
		r, err := held.Transmit(ctx, cmd)
		if err != nil {
			return err
		}
		testutil.Wire(t, r, testutil.Hex("AA9000"))
		return nil
	})
	if err != nil || !slices.Equal(lengths, []int{16}) {
		t.Fatal(lengths, err)
	}
	if _, err := saved.Transmit(ctx, cmd); !errors.Is(err, ErrReleased) {
		t.Fatal(err)
	}
}
