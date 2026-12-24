// Package card provides a transport-independent UICC session. Status
// words are returned unchanged by Transmit unless the caller explicitly
// enables a follow-up procedure. High-level operations use StatusError.
package card

import (
	"context"
	"errors"
	"fmt"

	"github.com/gomaja-labs/go-uicc/apdu"
)

// Transmitter exchanges one complete APDU. An error represents a
// transport failure. A non-success SW is a valid response.
type Transmitter interface {
	Transmit(context.Context, apdu.Command) (apdu.Response, error)
}

// Options controls automatic follow-up commands and transfer limits. The
// zero value leaves every status word to the caller.
type Options struct {
	AutoGetResponse  bool // follow 61xx on unprotected, unchained UICC classes
	RetryReadOnly    bool // at most one 6Cxx correction per eligible command
	MaxGetResponse   int  // default 256
	MaxResponseBytes int  // default 65536
	ChunkSize        int  // 0 or 256 uses 256 for reads and 255 for updates
}

var (
	ErrLimit    = errors.New("card: response limit exceeded")
	ErrClosed   = errors.New("card: logical channel closed")
	ErrResponse = errors.New("card: unexpected response")
	ErrOptions  = errors.New("card: invalid session options or transport")
)

// Session owns a single transport. Use one session per physical card.
// The gate covers every APDU in a procedure, including all its continuations
// (ETSI TS 102 221 V18.4.0 §§8.7, 12.1.1).
type Session struct {
	link     Transmitter
	opts     Options
	gate     chan struct{}
	channels [20]*Channel
}

// NewSession binds a session to a transport. Invalid limits are reported by
// the first operation. Share one session for the lifetime of the card
// connection.
func NewSession(link Transmitter, opts Options) *Session {
	if opts.MaxGetResponse == 0 {
		opts.MaxGetResponse = 256
	}
	if opts.MaxResponseBytes == 0 {
		opts.MaxResponseBytes = apdu.MaxLe
	}
	s := &Session{link: link, opts: opts, gate: make(chan struct{}, 1)}
	s.channels[0] = &Channel{session: s}
	return s
}

func (s *Session) acquire(ctx context.Context) error {
	if s == nil || s.link == nil || s.opts.MaxGetResponse < 0 || s.opts.MaxResponseBytes < 1 || s.opts.MaxResponseBytes > apdu.MaxLe || s.opts.ChunkSize < 0 || s.opts.ChunkSize > 256 {
		return ErrOptions
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case s.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			s.release()
			return err
		}
		return nil
	}
}

func (s *Session) release() { <-s.gate }

// Transmit performs one exchange and any explicitly enabled follow-ups.
// Address a leased logical channel only through its Channel handle.
func (s *Session) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	if err := s.acquire(ctx); err != nil {
		return apdu.Response{}, err
	}
	defer s.release()
	return s.transmit(ctx, c, nil)
}

// Reserve holds the session gate across all channels for the duration of fn.
func (s *Session) Reserve(ctx context.Context, fn func(Transmitter) error) error {
	if err := s.acquire(ctx); err != nil {
		return err
	}
	defer s.release()
	return s.reserve(ctx, s.transmit, fn)
}

// Keep the physical link reserved as well as the session. A modem may
// have clients outside this session (TS 102 221 V18.4.0 §12.1.1.1).
func (s *Session) reserve(ctx context.Context, send func(context.Context, apdu.Command, Transmitter) (apdu.Response, error), fn func(Transmitter) error) error {
	return Reserve(ctx, s.link, func(link Transmitter) error {
		return Exclusive(func(ctx context.Context, c apdu.Command) (apdu.Response, error) {
			return send(ctx, c, link)
		}, fn)
	})
}

func (s *Session) transmit(ctx context.Context, c apdu.Command, held Transmitter) (apdu.Response, error) {
	if n := apdu.Channel(c.CLA); n != 0 && s.channels[n] != nil {
		return apdu.Response{}, apdu.ErrChannel
	}
	if c.INS == apdu.INSManageChannel && c.P1 == 128 && int(c.P2) < len(s.channels) && s.channels[c.P2] != nil {
		return apdu.Response{}, apdu.ErrChannel
	}
	return s.exchangeOn(ctx, c, held)
}

// Only plain read operations with no command data are candidates.
// Relative record reads advance a pointer and SFI addresses trigger
// implicit selection (§8.4.3). SELECT, FETCH, STATUS with
// a state indication and proprietary or protected commands are excluded.
func retryable(c apdu.Command) bool {
	if len(c.Data) != 0 || c.Le == 0 {
		return false
	}
	base := byte(0)
	switch c.INS {
	case apdu.INSReadBinary:
		if c.P1&0x80 != 0 {
			return false
		}
	case apdu.INSReadRecord:
		if c.P2 != byte(apdu.Absolute) {
			return false
		}
	case apdu.INSStatus:
		if c.P1 != 0 || c.P2 > 1 {
			return false
		}
		base = 0x80
	case apdu.INSGetResponse:
		if c.P1 != 0 || c.P2 != 0 {
			return false
		}
	default:
		return false
	}
	expected, err := apdu.EncodeCLA(base, apdu.Channel(c.CLA))
	return err == nil && c.CLA == expected
}

func send(ctx context.Context, link Transmitter, c apdu.Command) (apdu.Response, error) {
	if err := ctx.Err(); err != nil {
		return apdu.Response{}, err
	}
	return link.Transmit(ctx, c)
}

func (s *Session) exchange(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	return s.exchangeOn(ctx, c, nil)
}

// A non-nil held link is already inside Reserve. Otherwise acquire the
// physical gate before the first APDU if follow-ups are possible.
func (s *Session) exchangeOn(ctx context.Context, c apdu.Command, held Transmitter) (apdu.Response, error) {
	if c.Case() == "" {
		return apdu.Response{}, apdu.ErrLength
	}
	if err := ctx.Err(); err != nil {
		return apdu.Response{}, err
	}
	if held != nil {
		return s.dispatch(ctx, held, c)
	}
	if link, ok := s.link.(Reserver); ok && (s.opts.AutoGetResponse || s.opts.RetryReadOnly && retryable(c)) {
		return s.reservedExchange(ctx, link, c)
	}
	return s.dispatch(ctx, s.link, c)
}

func (s *Session) reservedExchange(ctx context.Context, link Reserver, c apdu.Command) (apdu.Response, error) {
	var r apdu.Response
	err := link.Reserve(ctx, func(tx Transmitter) error {
		var err error
		r, err = s.dispatch(ctx, tx, c)
		return err
	})
	return r, err
}

// dispatch invokes the transport unconditionally for the first command.
// Its caller has checked the command and context under the session gate.
func (s *Session) dispatch(ctx context.Context, link Transmitter, c apdu.Command) (apdu.Response, error) {
	r, err := link.Transmit(ctx, c)
	if err != nil {
		return apdu.Response{}, err
	}
	channel := apdu.Channel(c.CLA)
	// A continuation may itself require command chaining or protection.
	// Let the caller handle those exchanges without changing their CLA.
	plain, err := apdu.EncodeCLA(c.CLA&0x80, channel)
	auto := s.opts.AutoGetResponse && err == nil && c.CLA == plain
	var out apdu.Response
	for follow := 0; ; follow++ {
		if s.opts.RetryReadOnly && r.SW.SW1() == 0x6C && len(r.Data) == 0 && retryable(c) && c.Le != r.SW.Length() {
			c.Le = r.SW.Length()
			r, err = send(ctx, link, c)
			if err != nil {
				return out, err
			}
		}
		if len(r.Data) > s.opts.MaxResponseBytes-len(out.Data) {
			return out, ErrLimit
		}
		// Copy before the next transmit can reuse the link's receive buffer.
		// Include the first announced fragment in the initial allocation.
		if out.Data == nil && auto && r.SW.SW1() == 0x61 && len(r.Data) > 0 && follow < s.opts.MaxGetResponse {
			out.Data = make([]byte, 0, min(s.opts.MaxResponseBytes, len(r.Data)+r.SW.Length()))
		}
		out.Data = append(out.Data, r.Data...)
		out.SW = r.SW
		if !auto || r.SW.SW1() != 0x61 {
			return out, nil
		}
		if follow >= s.opts.MaxGetResponse || len(out.Data) == s.opts.MaxResponseBytes {
			return out, ErrLimit
		}
		c, err = apdu.GetResponse(r.SW.Length())
		if err != nil {
			return out, err
		}
		c, err = c.WithChannel(channel)
		if err != nil {
			return out, err
		}
		r, err = send(ctx, link, c)
		if err != nil {
			return out, err
		}
	}
}

// Channel is a lease on a logical channel. A closed lease remains
// invalid even if the card later allocates the same number.
type Channel struct {
	session *Session
	number  int
}

// Number returns the logical channel number assigned by the card.
func (ch *Channel) Number() int { return ch.number }
func (ch *Channel) acquire(ctx context.Context) error {
	if ch == nil || ch.session == nil {
		return ErrClosed
	}
	s := ch.session
	if err := s.acquire(ctx); err != nil {
		return err
	}
	if s.channels[ch.number] != ch {
		s.release()
		return ErrClosed
	}
	return nil
}

// Transmit scopes a command to the open channel. A conflicting channel
// number or MANAGE CHANNEL instruction is rejected.
func (ch *Channel) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	if err := ch.acquire(ctx); err != nil {
		return apdu.Response{}, err
	}
	defer ch.session.release()
	return ch.transmit(ctx, c, nil)
}

// Reserve holds the session gate and scopes fn's commands to this lease.
func (ch *Channel) Reserve(ctx context.Context, fn func(Transmitter) error) error {
	if err := ch.acquire(ctx); err != nil {
		return err
	}
	defer ch.session.release()
	return ch.session.reserve(ctx, ch.transmit, fn)
}

func (ch *Channel) transmit(ctx context.Context, c apdu.Command, held Transmitter) (apdu.Response, error) {
	if n := apdu.Channel(c.CLA); n != 0 && n != ch.number || c.INS == apdu.INSManageChannel {
		return apdu.Response{}, apdu.ErrChannel
	}
	scoped, err := c.WithChannel(ch.number)
	if err != nil {
		return apdu.Response{}, err
	}
	return ch.session.exchangeOn(ctx, scoped, held)
}

// OpenChannel uses card-assigned MANAGE CHANNEL (§11.1.17).
func (s *Session) OpenChannel(ctx context.Context) (*Channel, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer s.release()
	r, err := s.exchange(ctx, apdu.OpenChannel())
	if err != nil {
		return nil, err
	}
	if !r.SW.Success() {
		return nil, &apdu.StatusError{SW: r.SW}
	}
	if len(r.Data) != 1 || r.Data[0] == 0 || int(r.Data[0]) >= len(s.channels) {
		return nil, fmt.Errorf("%w: channel assignment", ErrResponse)
	}
	if s.channels[r.Data[0]] != nil {
		// Neither lease is trustworthy. Retire the existing handle and
		// attempt one MANAGE CHANNEL close under the current gate. A lost
		// reply must never cause another attempt on a reassigned number.
		n := int(r.Data[0])
		s.channels[n] = nil
		if closeCmd, e := apdu.CloseChannel(n); e == nil {
			_, _ = send(ctx, s.link, closeCmd)
		}
		return nil, fmt.Errorf("%w: duplicate channel assignment", ErrResponse)
	}
	ch := &Channel{session: s, number: int(r.Data[0])}
	s.channels[ch.number] = ch
	return ch, nil
}

// Close retires the lease after success or a lost response. An explicit
// rejection by the card leaves the lease active. A cancelled call that
// never reaches the transport leaves it untouched.
func (ch *Channel) Close(ctx context.Context) error {
	if err := ch.acquire(ctx); err != nil {
		return err
	}
	s := ch.session
	defer s.release()
	c, err := apdu.CloseChannel(ch.number)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// A cancelled wait for the physical link has not sent CLOSE yet.
	return Reserve(ctx, s.link, func(tx Transmitter) error { return ch.closeOn(ctx, tx, c) })
}

func (ch *Channel) closeOn(ctx context.Context, link Transmitter, c apdu.Command) error {
	s := ch.session
	r, err := s.dispatch(ctx, link, c)
	if err != nil {
		// The close may have reached the card. Do not send further
		// commands to a potentially reassigned channel.
		s.channels[ch.number] = nil
		return err
	}
	if !r.SW.Success() {
		return &apdu.StatusError{SW: r.SW}
	}
	s.channels[ch.number] = nil
	return nil
}
