package sim

import (
	"bytes"
	"context"
	"sync"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/cat"
)

// SecurityDomain receives validated ENVELOPEs on the basic channel.
// Implementations may call QueueProactive during the callback. Other
// calls into the same Card would block the pending exchange.
type SecurityDomain interface {
	Envelope(context.Context, cat.Envelope) (apdu.Response, error)
}

// SetSecurityDomain registers the card-wide envelope handler. Passing
// nil restores the default handler, which accepts all valid envelopes.
func (s *Card) SetSecurityDomain(domain SecurityDomain) {
	s.lock()
	defer s.unlock()
	s.domain = domain
}

type proactive struct {
	data    []byte
	details cat.CommandDetails
}

type toolkit struct {
	// Independent of the APDU gate so a handler may enqueue a command.
	mu                 sync.Mutex
	queue              []proactive
	waiting            *cat.CommandDetails
	envelope, terminal []byte
}

func (k *toolkit) reset() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.queue = nil
	k.waiting = nil
	k.envelope = nil
	k.terminal = nil
}

// QueueProactive appends a D0 command for the next available FETCH.
// SW2 can advertise at most 256 bytes (TS 102 221 V18.4.0 §7.4.2.1).
func (s *Card) QueueProactive(p cat.Proactive) error {
	data, err := p.MarshalBinary()
	if err != nil {
		return err
	}
	if len(data) > 256 {
		return apdu.ErrLength
	}
	k := &s.toolkit
	k.mu.Lock()
	defer k.mu.Unlock()
	k.queue = append(k.queue, proactive{data, p.Details})
	return nil
}

// LastEnvelope returns an independent copy of the last accepted envelope.
func (s *Card) LastEnvelope() (cat.Envelope, bool) {
	s.lock()
	defer s.unlock()
	e, err := cat.ParseEnvelope(s.toolkit.envelope)
	return e, err == nil
}

// LastTerminalResponse returns the most recent matching terminal response.
func (s *Card) LastTerminalResponse() (cat.Response, bool) {
	s.lock()
	defer s.unlock()
	r, err := cat.ParseTerminalResponse(s.toolkit.terminal)
	return r, err == nil
}

func (k *toolkit) indication() apdu.StatusWord {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.waiting == nil && len(k.queue) > 0 {
		return lengthSW(0x9100, len(k.queue[0].data))
	}
	return apdu.SWSuccess
}

func (k *toolkit) fetch(le int) apdu.Response {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.waiting != nil || len(k.queue) == 0 {
		return status(apdu.SWConditions)
	}
	p := k.queue[0]
	if le != len(p.data) {
		return status(lengthSW(0x6c00, len(p.data)))
	}
	k.waiting = &p.details
	k.queue[0] = proactive{}
	k.queue = k.queue[1:]
	return success(p.data)
}

// CAT exchanges use CLA 80, even when 91xx was observed on another
// channel (TS 102 221 V18.4.0 §7.4.2.1, table 10.5, §§11.2.2–4).
func (s *Card) catCommand(ctx context.Context, number int, c apdu.Command) (apdu.Response, error) {
	if number != 0 {
		return status(apdu.SWClass), nil
	}
	if c.P1 != 0 || c.P2 != 0 {
		return status(apdu.SWBadParameters), nil
	}
	// ETSI TS 102 221 V18.4.0 §§10.1.4, 10.1.6, 11.2.2–4.
	if c.Extended || len(c.Data) > 255 || c.Le > 256 {
		return status(apdu.SWWrongLength), nil
	}
	k := &s.toolkit
	switch c.INS {
	case apdu.INSFetch:
		if len(c.Data) != 0 || c.Le == 0 {
			return status(apdu.SWWrongLength), nil
		}
		return k.fetch(c.Le), nil
	case apdu.INSTerminalResponse:
		if len(c.Data) == 0 || c.Le != 0 {
			return status(apdu.SWWrongLength), nil
		}
		if k.waiting == nil {
			return status(apdu.SWConditions), nil
		}
		r, err := cat.ParseTerminalResponse(c.Data)
		// All-zero details on an error refer to the last FETCH
		// (ETSI TS 102 223 V19.0.0 §6.8.1).
		if err != nil || r.Details.Number != 0 && r.Details != *k.waiting {
			return status(apdu.SWBadData), nil
		}
		k.waiting = nil
		k.terminal = bytes.Clone(c.Data)
		return success(nil), nil
	default:
		if len(c.Data) == 0 {
			return status(apdu.SWWrongLength), nil
		}
		e, err := cat.ParseEnvelope(c.Data)
		if err != nil {
			return status(apdu.SWBadData), nil
		}
		r := success(nil)
		if s.domain != nil {
			r, err = s.domain.Envelope(ctx, e)
		}
		if err == nil && r.SW.Success() {
			k.envelope = bytes.Clone(c.Data)
		}
		return r, err
	}
}
