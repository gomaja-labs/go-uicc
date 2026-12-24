// Package at provides a serialised UICC transport for a single modem
// slot using 3GPP TS 27.007 V19.6.0 §§8.17–18, 8.43, 8.45–46.
package at

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/card"
	"github.com/gomaja-labs/go-uicc/fs"
)

var (
	ErrClosed  = errors.New("at: inactive channel session")
	ErrCommand = errors.New("at: invalid or restricted command")
)

// Commander sends a command without its terminator. It returns at most
// one information line after a successful final result, excluding echo,
// unsolicited notifications, line endings and the final OK.
type Commander interface {
	Command(context.Context, string) (string, error)
}

// Modem serialises commands and owns the sessions for one card slot.
// Keep slot selection fixed for the lifetime of the Modem.
type Modem struct {
	link     Commander
	gate     chan struct{}
	sessions map[int]*Channel
}

// New uses a dedicated AT stream in verbose result mode.
func New(rw io.ReadWriter) *Modem { return NewModem(NewLineCommander(rw)) }

// NewModem uses an existing line commander, e.g. a modem driver that
// already demultiplexes unsolicited result codes.
func NewModem(link Commander) *Modem {
	return &Modem{link: link, gate: make(chan struct{}, 1), sessions: make(map[int]*Channel)}
}

func lock(ctx context.Context, gate chan struct{}) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-gate
			return err
		}
		return nil
	}
}

func (m *Modem) acquire(ctx context.Context) error {
	if m == nil || m.link == nil || m.gate == nil {
		return ErrCommand
	}
	return lock(ctx, m.gate)
}

func (m *Modem) release() { <-m.gate }

func wire(c apdu.Command) ([]byte, error) {
	if apdu.Channel(c.CLA) != 0 || c.INS == apdu.INSManageChannel {
		return nil, apdu.ErrChannel
	}
	return c.MarshalBinary()
}

// TS 27.007 V19.6.0 §§8.17, 8.43 count hex characters, excluding quotes.
// Positive IDs belong to CGLA. Write directly into the final command string.
func apduLine(id int, b []byte) string {
	const hex = "0123456789ABCDEF"
	var line strings.Builder
	line.Grow(32 + 2*len(b))
	if id == 0 {
		line.WriteString("AT+CSIM=")
	} else {
		line.WriteString("AT+CGLA=")
		line.WriteString(strconv.Itoa(id))
		line.WriteByte(',')
	}
	line.WriteString(strconv.Itoa(2 * len(b)))
	line.WriteString(",\"")
	for _, v := range b {
		line.WriteByte(hex[v>>4])
		line.WriteByte(hex[v&15])
	}
	line.WriteByte('"')
	return line.String()
}

// Transmit uses +CSIM on the basic channel. OpenChannel is required
// for logical channel access. No command is automatically repeated.
func (m *Modem) Transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	if err := m.acquire(ctx); err != nil {
		return apdu.Response{}, err
	}
	defer m.release()
	return m.transmit(ctx, c)
}

// Reserve holds the modem gate for fn. The baseband may still use the card.
func (m *Modem) Reserve(ctx context.Context, fn func(card.Transmitter) error) error {
	if err := m.acquire(ctx); err != nil {
		return err
	}
	defer m.release()
	return card.Exclusive(m.transmit, fn)
}

func (m *Modem) transmit(ctx context.Context, c apdu.Command) (apdu.Response, error) {
	b, err := wire(c)
	if err != nil {
		return apdu.Response{}, err
	}
	line, err := m.link.Command(ctx, apduLine(0, b))
	if err != nil {
		return apdu.Response{}, err
	}
	return ParseCSIM(line)
}

// Channel is a +CCHO session. Its opaque session ID is distinct from
// the UICC logical channel number, which is managed by the modem.
type Channel struct {
	modem *Modem
	id    int
}

// SessionID identifies the modem session for CGLA and CCHC. Never encode it
// into the APDU class byte.
func (c *Channel) SessionID() int { return c.id }

// OpenChannel asks the modem to select the application in a new
// logical channel (§8.45). A duplicate ID invalidates both leases.
func (m *Modem) OpenChannel(ctx context.Context, id aid.AID) (*Channel, error) {
	if !id.Valid() {
		return nil, aid.ErrLength
	}
	if err := m.acquire(ctx); err != nil {
		return nil, err
	}
	defer m.release()
	line, err := m.link.Command(ctx, "AT+CCHO=\""+id.String()+"\"")
	if err != nil {
		return nil, err
	}
	n, err := ParseCCHO(line)
	if err != nil {
		return nil, err
	}
	if _, ok := m.sessions[n]; ok {
		// Retire both leases and attempt one close while the ID is
		// still protected by the modem gate. Preserve the original error.
		_ = m.closeLocked(ctx, n)
		return nil, ErrResponse
	}
	c := &Channel{modem: m, id: n}
	m.sessions[n] = c
	return c, nil
}

func (c *Channel) acquire(ctx context.Context) error {
	if c == nil || c.modem == nil {
		return ErrClosed
	}
	m := c.modem
	if err := m.acquire(ctx); err != nil {
		return err
	}
	if m.sessions[c.id] != c {
		m.release()
		return ErrClosed
	}
	return nil
}

// Transmit uses +CGLA and requires a channel-neutral CLA (§8.45).
func (c *Channel) Transmit(ctx context.Context, cmd apdu.Command) (apdu.Response, error) {
	if err := c.acquire(ctx); err != nil {
		return apdu.Response{}, err
	}
	defer c.modem.release()
	return c.transmit(ctx, cmd)
}

// Reserve holds the modem gate and routes fn's commands through this session.
func (c *Channel) Reserve(ctx context.Context, fn func(card.Transmitter) error) error {
	if err := c.acquire(ctx); err != nil {
		return err
	}
	defer c.modem.release()
	return card.Exclusive(c.transmit, fn)
}

func (c *Channel) transmit(ctx context.Context, cmd apdu.Command) (apdu.Response, error) {
	// TS 27.007 §8.43 prohibits GSM-context authentication. The context is
	// encoded in the low three bits of P2 (TS 31.102 V19.6.0 table 7.1.2-1).
	if cmd.INS == 0x88 && cmd.P2&7 == 0 {
		return apdu.Response{}, ErrCommand
	}
	b, err := wire(cmd)
	if err != nil {
		return apdu.Response{}, err
	}
	line, err := c.modem.link.Command(ctx, apduLine(c.id, b))
	if err != nil {
		return apdu.Response{}, err
	}
	return ParseCGLA(line)
}

// Close sends +CCHC once and retires the handle even if confirmation
// is lost. No command may be sent on an ambiguously closed session.
func (c *Channel) Close(ctx context.Context) error {
	if err := c.acquire(ctx); err != nil {
		return err
	}
	m := c.modem
	defer m.release()
	return m.closeLocked(ctx, c.id)
}

// closeLocked implements 3GPP TS 27.007 V19.6.0 §8.46.
func (m *Modem) closeLocked(ctx context.Context, id int) error {
	delete(m.sessions, id)
	line, err := m.link.Command(ctx, fmt.Sprintf("AT+CCHC=%d", id))
	if err != nil {
		return err
	}
	return ParseCCHC(line)
}

// Additional instructions available through +CRSM (§8.18).
const (
	INSRetrieveData byte = 0xcb
	INSSetData      byte = 0xdb
)

// Restricted describes the +CRSM fields. Path lists the directories
// from MF, optionally including MF. P3 is the literal single octet.
type Restricted struct {
	INS        byte
	File       fs.FID
	P1, P2, P3 byte
	Data       []byte
	Path       fs.Path
}

func (r Restricted) command() (string, error) {
	// TS 27.007 V19.6.0 §8.18 shows the path without MF (7F205F70), but
	// modems reject that form with +CME ERROR: 23. Always send MF first.
	path := r.Path
	if len(path) != 0 {
		if !path.Valid() {
			return "", ErrCommand
		}
		if path[0] != fs.MF {
			path = append(fs.Path{fs.MF}, path...)
		}
		if len(path) > 127 {
			return "", ErrCommand
		}
	}
	hasParams := r.P1 != 0 || r.P2 != 0 || r.P3 != 0 || len(path) != 0
	if r.INS == apdu.INSStatus && r.File == 0 && !hasParams && len(r.Data) == 0 {
		return "AT+CRSM=242", nil
	}
	if !r.File.Valid() || r.File == fs.MF || r.File == fs.ADF {
		return "", ErrCommand
	}
	s := fmt.Sprintf("AT+CRSM=%d,%d", r.INS, r.File)
	switch r.INS {
	case apdu.INSGetResponse, apdu.INSStatus, apdu.INSReadRecord, apdu.INSReadBinary:
		if len(r.Data) != 0 {
			return "", ErrCommand
		}
		if !hasParams && (r.INS == apdu.INSGetResponse || r.INS == apdu.INSStatus) {
			return s, nil
		}
	case apdu.INSUpdateRecord, apdu.INSUpdateBinary, INSSetData, INSRetrieveData:
		if len(r.Data) == 0 && r.INS != INSRetrieveData || len(r.Data) > 0 && len(r.Data) != int(r.P3) {
			return "", ErrCommand
		}
	default:
		return "", ErrCommand
	}
	s += fmt.Sprintf(",%d,%d,%d", r.P1, r.P2, r.P3)
	if len(r.Data) > 0 || len(path) > 0 {
		s += fmt.Sprintf(",\"%X\"", r.Data)
	}
	if len(path) > 0 {
		b, err := path.MarshalBinary()
		if err != nil {
			return "", err
		}
		s += fmt.Sprintf(",\"%X\"", b)
	}
	return s, nil
}

// CRSM runs one restricted file command on the modem-selected card.
// Provide Path when the file identifier alone is ambiguous.
func (m *Modem) CRSM(ctx context.Context, request Restricted) (apdu.Response, error) {
	cmd, err := request.command()
	if err != nil {
		return apdu.Response{}, err
	}
	if err = m.acquire(ctx); err != nil {
		return apdu.Response{}, err
	}
	defer m.release()
	line, err := m.link.Command(ctx, cmd)
	if err != nil {
		return apdu.Response{}, err
	}
	return ParseCRSM(line)
}
