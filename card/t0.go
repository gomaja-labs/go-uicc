package card

import (
	"context"
	"fmt"

	"github.com/gomaja-labs/go-uicc/apdu"
)

// T0 completes short APDU exchanges on a link that exposes T=0 procedure
// statuses. Use a single Reserver for all channels or serialize access
// externally. Leave automatic follow-ups disabled on the underlying link.
func T0(link Transmitter) Transmitter { return t0{link} }

type t0 struct{ link Transmitter }

func (t t0) Reserve(ctx context.Context, fn func(Transmitter) error) error {
	return Reserve(ctx, t.link, func(tx Transmitter) error {
		return fn(T0(tx))
	})
}

func (t t0) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	switch c.Case() {
	case apdu.Case1, apdu.Case3S:
		return t.link.Transmit(ctx, c)
	case apdu.Case2S:
	case apdu.Case4S:
		c.Le = 0 // ETSI TS 102 221 V18.4.0 §7.3.1.1.4
	default:
		return apdu.Response{}, apdu.ErrLength
	}

	// No command on any channel may intervene (§12.1.1.1).
	var r apdu.Response
	err := Reserve(ctx, t.link, func(tx Transmitter) error {
		var err error
		r, err = t0Exchange(ctx, tx, c)
		return err
	})
	return r, err
}

// Only case 2 and GET RESPONSE still have Le here (§§7.3.1.1.2, 7.3.1.1.5).
// The returned bool reports whether the card announced data with a nonzero 6Cxx.
func t0Send(ctx context.Context, tx Transmitter, c apdu.Command) (apdu.Response, bool, error) {
	if err := ctx.Err(); err != nil {
		return apdu.Response{}, false, err
	}
	r, err := tx.Transmit(ctx, c)
	if err == nil && c.Le != 0 && len(r.Data) == 0 && r.SW.SW1() == 0x6C {
		announced := r.SW.SW2() != 0
		if err := ctx.Err(); err != nil {
			return apdu.Response{}, announced, err
		}
		c.Le = r.SW.Length()
		r, err = tx.Transmit(ctx, c)
		return r, announced, err
	}
	return r, false, err
}

func t0Exchange(ctx context.Context, tx Transmitter, c apdu.Command) (apdu.Response, error) {
	r, _, err := t0Send(ctx, tx, c)
	if err != nil {
		return apdu.Response{}, err
	}
	// A bare case 4 warning or application status may have data pending
	// (§7.3.1.1.4 step 4b, annex C.1.7). SEARCH RECORD can signal no
	// match with 6282 (§11.1.7.1, table 10.5).
	const searchRecord = 0xA2
	var kept apdu.StatusWord
	noMatch := c.INS == searchRecord && r.SW == apdu.SWEndOfFile
	if c.Le == 0 && len(r.Data) == 0 && t0DataStatus(r.SW) && r.SW != apdu.SWSuccess && !noMatch {
		kept = r.SW
	}

	probe := kept != 0
	var data []byte
	empty := 0
	for {
		if len(r.Data) > apdu.MaxLe-len(data) {
			return apdu.Response{}, ErrLimit
		}
		data = append(data, r.Data...)
		if !probe && r.SW.SW1() != 0x61 {
			if kept != 0 {
				r.SW = kept
			}
			return apdu.Response{Data: data, SW: r.SW}, nil
		}
		if !probe && len(r.Data) == 0 {
			empty++
			if empty > 256 {
				return apdu.Response{}, ErrLimit
			}
		}

		le := r.SW.Length()
		if probe {
			le = 256 // Le=00 even when SW2 carries a FETCH length.
		}
		get, err := apdu.GetResponse(le)
		if err != nil {
			return apdu.Response{}, err
		}
		get, err = get.WithChannel(apdu.Channel(c.CLA))
		if err != nil {
			return apdu.Response{}, err
		}
		var announced bool
		r, announced, err = t0Send(ctx, tx, get)
		if err != nil {
			return apdu.Response{}, err
		}
		// A failure belongs to GET RESPONSE (§7.3.1.1.0). Only the
		// initial warning probe can fail without losing promised data,
		// provided the card did not announce data with a nonzero 6Cxx.
		if r.SW.SW1() != 0x61 && !t0DataStatus(r.SW) {
			if probe && len(r.Data) == 0 && !announced {
				return apdu.Response{SW: kept}, nil
			}
			return apdu.Response{}, fmt.Errorf("%w: GET RESPONSE: %w", ErrResponse, &apdu.StatusError{SW: r.SW})
		}
		probe = false
	}
}

// Warnings and application statuses can accompany response data.
func t0DataStatus(sw apdu.StatusWord) bool {
	return sw.SW1() == 0x62 || sw.SW1() == 0x63 || sw>>12 == 9
}
