package card

import (
	"context"

	"github.com/gomaja-labs/go-uicc/apdu"
)

// Proactive reports pending FETCH lengths and maps 91xx back to 9000
// (ETSI TS 102 221 V18.4.0 §7.4.2.1). pending may be nil. It runs
// synchronously and should only record the length. Handle the command
// on the basic channel after the reservation ends.
func Proactive(tx Transmitter, pending func(length int)) Transmitter {
	return proactive{tx, pending}
}

type proactive struct {
	tx      Transmitter
	pending func(int)
}

func (p proactive) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	r, err := p.tx.Transmit(ctx, c)
	if err == nil && r.SW.SW1() == 0x91 {
		if p.pending != nil {
			p.pending(r.SW.Length())
		}
		r.SW = apdu.SWSuccess
	}
	return r, err
}

func (p proactive) Reserve(ctx context.Context, fn func(Transmitter) error) error {
	return Reserve(ctx, p.tx, func(tx Transmitter) error {
		return fn(Proactive(tx, p.pending))
	})
}
