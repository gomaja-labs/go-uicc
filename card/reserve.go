package card

import (
	"context"
	"errors"
	"sync"

	"github.com/gomaja-labs/go-uicc/apdu"
)

// ErrReleased indicates a transmission through an expired reservation.
var ErrReleased = errors.New("card: reservation ended")

// Reserver serializes a sequence of exchanges across all channels of a card.
// Inside fn use only the supplied transmitter. The original waits for the
// reservation to end. Nested reservations on the supplied handle run directly.
type Reserver interface {
	Transmitter
	Reserve(ctx context.Context, fn func(Transmitter) error) error
}

// Reserve holds the card for fn if tx supports reservations. Otherwise it
// calls fn with tx and the caller is responsible for exclusive access.
func Reserve(ctx context.Context, tx Transmitter, fn func(Transmitter) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r, ok := tx.(Reserver); ok {
		return r.Reserve(ctx, fn)
	}
	return fn(tx)
}

// Exclusive implements Reserve for a transport that already holds its gate.
// send must perform the usual command checks without acquiring the gate.
// The supplied handle expires when fn returns or panics.
func Exclusive(send func(context.Context, apdu.Command) (apdu.Response, error), fn func(Transmitter) error) error {
	h := &held{send: send}
	defer h.end()
	return fn(h)
}

type held struct {
	mu   sync.Mutex
	send func(context.Context, apdu.Command) (apdu.Response, error)
}

func (h *held) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.send == nil {
		return apdu.Response{}, ErrReleased
	}
	if err := ctx.Err(); err != nil {
		return apdu.Response{}, err
	}
	return h.send(ctx, c)
}

func (h *held) Reserve(ctx context.Context, fn func(Transmitter) error) error {
	h.mu.Lock()
	released := h.send == nil
	h.mu.Unlock()
	if released {
		return ErrReleased
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return fn(h)
}

func (h *held) end() {
	h.mu.Lock()
	h.send = nil
	h.mu.Unlock()
}
