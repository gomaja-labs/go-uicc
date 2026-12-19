package at

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"time"
)

// Allow one full echo, one full response and bounded framing overhead.
const maxExchange = 2*maxLine + 1024

var (
	ErrModem    = errors.New("at: modem returned an error result")
	ErrDesynced = errors.New("at: interrupted exchange, reset the stream before reuse")
)

// LineCommander runs one command at a time over a dedicated verbose AT
// stream. It accepts an optional echo, one information line and a final
// OK, ERROR or +CME ERROR. Use a demultiplexing Commander for streams
// with unsolicited notifications. The caller owns and closes the stream.
type LineCommander struct {
	stream   io.ReadWriter
	in       *bufio.Reader
	gate     chan struct{}
	desynced bool
}

// NewLineCommander takes exclusive use of a verbose AT stream. The caller
// retains responsibility for closing it.
func NewLineCommander(rw io.ReadWriter) *LineCommander {
	return &LineCommander{stream: rw, in: bufio.NewReader(rw), gate: make(chan struct{}, 1)}
}

type deadliner interface{ SetDeadline(time.Time) error }

// Cancellation can interrupt blocked I/O only if deadlines work on the
// stream. A driver without deadlines must provide its own I/O timeout.
func (l *LineCommander) interrupt(ctx context.Context) func() {
	d, ok := l.stream.(deadliner)
	if !ok || ctx.Done() == nil {
		return func() {}
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = d.SetDeadline(time.Now())
		close(done)
	})
	return func() {
		if !stop() {
			<-done
			_ = d.SetDeadline(time.Time{})
		}
	}
}

func validCommand(cmd string) bool {
	if len(cmd) > maxLine || !strings.HasPrefix(cmd, "AT") {
		return false
	}
	for i := range len(cmd) {
		if cmd[i] < 32 || cmd[i] > 126 {
			return false
		}
	}
	return true
}

// Command appends one carriage return. After a partial exchange it
// refuses subsequent calls to prevent reuse of a stale response.
func (l *LineCommander) Command(ctx context.Context, cmd string) (string, error) {
	if l == nil || l.stream == nil || !validCommand(cmd) {
		return "", ErrCommand
	}
	if err := lock(ctx, l.gate); err != nil {
		return "", err
	}
	defer func() { <-l.gate }()
	if l.desynced {
		return "", ErrDesynced
	}
	cancel := l.interrupt(ctx)
	defer cancel()
	n, err := io.WriteString(l.stream, cmd+"\r")
	if err == nil && n != len(cmd)+1 {
		err = io.ErrShortWrite
	}
	var result string
	if err == nil {
		result, err = l.response(ctx, cmd)
	}
	if err != nil && !errors.Is(err, ErrModem) {
		l.desynced = true
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return result, err
}

func (l *LineCommander) response(ctx context.Context, cmd string) (string, error) {
	var buf []byte
	var result string
	echo := false
	for range maxExchange {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		b, err := l.in.ReadByte()
		if err != nil {
			return "", err
		}
		if b != '\r' && b != '\n' {
			if len(buf) >= maxLine || b < 32 && b != '\t' || b > 126 {
				return "", ErrResponse
			}
			buf = append(buf, b)
			continue
		}
		if len(buf) == 0 {
			continue
		}
		line := trim(string(buf))
		buf = buf[:0]
		switch {
		case line == "":
		case line == "OK":
			return result, nil
		case line == "ERROR" || strings.HasPrefix(line, "+CME ERROR:"):
			return "", ErrModem
		case result != "":
			return "", ErrResponse
		case line == cmd:
			if echo {
				return "", ErrResponse
			}
			echo = true
		default:
			result = line
		}
	}
	return "", ErrResponse
}
