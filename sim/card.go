package sim

import (
	"bytes"
	"context"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/fs"
)

// Application processes instructions outside the simulator's built-in
// set while its ADF (or a subordinate DF) is current. The CLA carries
// the channel number. Handlers run serially and may queue proactive
// commands. They must not call other methods on the same Card.
type Application interface {
	Transmit(context.Context, apdu.Command) (apdu.Response, error)
}

type channel struct {
	df, ef, active *node
	record         int
}

type continuation struct {
	channel int
	data    []byte
	sw      apdu.StatusWord
}

// Card implements the card.Transmitter interface. One gate serialises
// APDUs and configuration. Channel selection and record pointers are
// independent, while all channels see the same file contents.
type Card struct {
	gate     chan struct{}
	mf       *node
	apps     map[aid.AID]*node
	order    []*node
	recent   []*node
	channels [4]*channel
	verified bool
	pending  continuation
	domain   SecurityDomain
	toolkit  toolkit
}

// New creates a card containing just the master file on channel zero.
func New() *Card {
	mf := directory(fs.MF, "", false)
	if err := mf.encode(); err != nil {
		panic(err)
	}
	s := &Card{gate: make(chan struct{}, 1), mf: mf, apps: make(map[aid.AID]*node)}
	s.channels[0] = &channel{df: mf}
	return s
}

func (s *Card) lock()   { s.gate <- struct{}{} }
func (s *Card) unlock() { <-s.gate }

// Reset keeps installed files, their contents and application handlers.
// It clears logical channels, selections, verification and toolkit state.
func (s *Card) Reset() {
	s.lock()
	defer s.unlock()
	clear(s.channels[:])
	s.verified = false
	s.channels[0] = &channel{df: s.mf}
	s.pending = continuation{}
	s.toolkit.reset()
}

func status(sw apdu.StatusWord) apdu.Response { return apdu.Response{SW: sw} }
func success(data []byte) apdu.Response       { return apdu.Response{Data: data, SW: apdu.SWSuccess} }
func lengthSW(base apdu.StatusWord, length int) apdu.StatusWord {
	return base | apdu.StatusWord(byte(min(length, 256)))
}

// TransmitBytes performs the same exchange as Transmit, including
// command framing and response encoding.
func (s *Card) TransmitBytes(ctx context.Context, data []byte) ([]byte, error) {
	cmd, err := apdu.ParseCommand(data)
	if err != nil {
		return nil, err
	}
	r, err := s.Transmit(ctx, cmd)
	if err != nil {
		return nil, err
	}
	return r.MarshalBinary()
}

// Transmit executes one APDU. GET RESPONSE data must be collected
// before any intervening command, even on another channel (§12.1.1).
func (s *Card) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	if c.Case() == "" {
		return apdu.Response{}, apdu.ErrLength
	}
	select {
	case <-ctx.Done():
		return apdu.Response{}, ctx.Err()
	case s.gate <- struct{}{}:
	}
	defer s.unlock()
	if err := ctx.Err(); err != nil {
		return apdu.Response{}, err
	}
	pending := s.pending
	s.pending = continuation{}
	number := apdu.Channel(c.CLA)
	if number >= len(s.channels) || s.channels[number] == nil {
		return status(apdu.SWChannelUnsupported), nil
	}
	ch := s.channels[number]
	var r apdu.Response
	var err error
	continuing := c.INS == apdu.INSGetResponse && c.CLA&0xfc == 0
	if continuing {
		r = s.getResponse(c, number, pending)
	} else {
		r, err = s.dispatch(ctx, c, number, ch)
		if err != nil {
			return apdu.Response{}, err
		}
	}
	if len(r.Data) > apdu.MaxLe {
		return apdu.Response{}, apdu.ErrLength
	}
	// Snapshot handler and file data once. GET RESPONSE (§12.1.1)
	// consumes disjoint parts of that private snapshot. Limit capacity
	// so a caller cannot reslice or append into a later response.
	if !continuing {
		r.Data = bytes.Clone(r.Data)
	}
	if len(r.Data) > c.Le && r.SW.Success() {
		s.pending = continuation{number, r.Data[c.Le:], r.SW}
		r.Data = r.Data[:c.Le:c.Le]
		r.SW = lengthSW(0x6100, len(s.pending.data))
	}
	if r.SW == apdu.SWSuccess {
		r.SW = s.toolkit.indication()
	}
	return r, nil
}

func (s *Card) getResponse(c apdu.Command, number int, p continuation) apdu.Response {
	if c.P1 != 0 || c.P2 != 0 {
		return status(apdu.SWBadParameters)
	}
	if len(c.Data) != 0 || c.Le == 0 {
		return status(apdu.SWWrongLength)
	}
	if p.channel != number || len(p.data) == 0 {
		return status(apdu.SWTechnical)
	}
	if c.Le != 256 && c.Le != min(len(p.data), 256) {
		s.pending = p
		return status(lengthSW(0x6c00, len(p.data)))
	}
	return apdu.Response{Data: p.data, SW: p.sw}
}

func (s *Card) dispatch(ctx context.Context, c apdu.Command, number int, ch *channel) (apdu.Response, error) {
	base := c.CLA & 0xfc
	if base == 0 {
		switch c.INS {
		case apdu.INSSelect:
			return s.selectFile(ch, c), nil
		case apdu.INSManageChannel:
			return s.manage(c, number), nil
		case apdu.INSReadBinary, apdu.INSUpdateBinary:
			return s.binary(ch, c), nil
		case apdu.INSReadRecord, apdu.INSUpdateRecord:
			return s.record(ch, c), nil
		}
	}
	if base == 0x80 {
		switch c.INS {
		case apdu.INSStatus:
			return statusCommand(ch, c), nil
		case apdu.INSEnvelope, apdu.INSFetch, apdu.INSTerminalResponse:
			return s.catCommand(ctx, number, c)
		}
	}
	if app := ch.application(); app != nil {
		c.Data = bytes.Clone(c.Data)
		return app.Transmit(ctx, c)
	}
	if base&0x0c != 0 {
		return status(apdu.SWSMUnsupported), nil
	}
	if base != 0 && base != 0x80 {
		return status(apdu.SWClass), nil
	}
	return status(apdu.SWInstruction), nil
}

func (ch *channel) application() Application {
	if ch.active != nil {
		for n := ch.df; n != nil; n = n.parent {
			if n == ch.active {
				return n.app
			}
		}
	}
	return nil
}

// TS 102 221 V18.4.0 §8.7 table 8.3 and §11.1.17. A non-basic
// origin passes on the directory and application, never the current EF.
func (s *Card) manage(c apdu.Command, origin int) apdu.Response {
	if len(c.Data) != 0 {
		return status(apdu.SWWrongLength)
	}
	switch c.P1 {
	case 0:
		if c.P2 != 0 {
			return status(apdu.SWBadParameters)
		}
		if c.Le != 1 {
			return status(0x6c01)
		}
		parent := s.channels[origin]
		if !parent.df.template.Shareable {
			return status(apdu.SWConditions)
		}
		for i, v := range s.channels {
			if v != nil {
				continue
			}
			ch := &channel{df: s.mf}
			if origin != 0 {
				ch.df, ch.active = parent.df, parent.active
			}
			s.channels[i] = ch
			return success([]byte{byte(i)})
		}
		return status(apdu.SWUnsupported)
	case 0x80:
		if c.Le != 0 {
			return status(apdu.SWWrongLength)
		}
		if c.P2 == 0 {
			return status(apdu.SWBadParameters)
		}
		if int(c.P2) >= len(s.channels) || s.channels[c.P2] == nil {
			return status(apdu.SWChannelUnsupported)
		}
		s.channels[c.P2] = nil
		return success(nil)
	default:
		return status(apdu.SWBadParameters)
	}
}
