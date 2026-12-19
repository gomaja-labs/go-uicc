package at

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/card"
)

type scriptedStream struct {
	io.Reader
	writes bytes.Buffer
	short  bool
}

func (s *scriptedStream) Write(p []byte) (int, error) {
	if s.short {
		return len(p) - 1, nil
	}
	return s.writes.Write(p)
}

func TestLineFraming(t *testing.T) {
	s := &scriptedStream{Reader: strings.NewReader("AT+CSIM=10,\"80F2000000\"\r\r\n+CSIM: 4,\"9000\"\r\n\r\nOK\r\n\r\n+CME ERROR: 13\r\nERROR\r\nOK\r\n")}
	l := NewLineCommander(s)
	r, err := NewModem(l).Transmit(t.Context(), apdu.Status())
	if err != nil || !r.SW.Success() {
		t.Fatal(r, err)
	}
	for range 2 {
		if _, err = l.Command(t.Context(), "AT"); !errors.Is(err, ErrModem) {
			t.Error(err)
		}
	}
	if out, err := l.Command(t.Context(), "AT"); err != nil || out != "" {
		t.Error(err, out)
	}
	if s.writes.String() != "AT+CSIM=10,\"80F2000000\"\rAT\rAT\rAT\r" {
		t.Error(s.writes.String())
	}
}

func closeConn(t *testing.T, c net.Conn) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Error(err)
	}
}

func TestStreamPipeline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	client, server := net.Pipe()
	defer closeConn(t, client)
	defer closeConn(t, server)
	done := make(chan error, 1)
	go func() {
		in := bufio.NewReader(server)
		for _, step := range []reply{
			{"AT+CCHO=\"A0000000871002\"", "27"},
			{"AT+CGLA=27,10,\"80F2000000\"", "+CGLA: 6,\"116101\""},
			{"AT+CGLA=27,10,\"00C0000001\"", "+CGLA: 6,\"229000\""},
			{"AT+CCHC=27", "+CCHC"},
		} {
			req, err := in.ReadString('\r')
			if err != nil {
				done <- err
				return
			}
			if req != step.want+"\r" {
				done <- errors.New("incorrect request")
				return
			}
			for _, chunk := range []string{"\r\n", step.answer, "\r\n", "OK\r\n"} {
				if _, err = io.WriteString(server, chunk); err != nil {
					done <- err
					return
				}
			}
		}
		done <- nil
	}()
	m := New(client)
	ch, err := m.OpenChannel(ctx, aid.USIM)
	if err != nil {
		t.Fatal(err)
	}
	session := card.NewSession(ch, card.Options{AutoGetResponse: true})
	r, err := session.Transmit(ctx, apdu.Status())
	if err != nil || !bytes.Equal(r.Data, []byte{0x11, 0x22}) || r.SW != apdu.SWSuccess {
		t.Fatal(r, err)
	}
	if err = ch.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Error(err)
	}
}

func TestRejectAmbiguousStream(t *testing.T) {
	for _, s := range []string{"", "NO END\r", "ONE\rTWO\rOK\r", "AT\rAT\rOK\r", "A\x00B\rOK\r", strings.Repeat("x", maxLine+1) + "\r", strings.Repeat("\r", maxExchange+1)} {
		stream := &scriptedStream{Reader: strings.NewReader(s)}
		l := NewLineCommander(stream)
		if _, err := l.Command(t.Context(), "AT"); err == nil {
			t.Errorf("accepted %.22q", s)
		}
		if _, err := l.Command(t.Context(), "AT"); !errors.Is(err, ErrDesynced) {
			t.Error(err)
		}
		if stream.writes.String() != "AT\r" {
			t.Fatalf("wrote %q", stream.writes.String())
		}
	}
	stream := &scriptedStream{Reader: strings.NewReader("OK\r"), short: true}
	l := NewLineCommander(stream)
	for _, cmd := range []string{"", "at", "AT\rAT", "AT\n", "AT\x00", strings.Repeat("AT", maxLine)} {
		if _, err := l.Command(t.Context(), cmd); !errors.Is(err, ErrCommand) {
			t.Error(err)
		}
	}
	if _, err := l.Command(t.Context(), "AT"); !errors.Is(err, io.ErrShortWrite) {
		t.Error(err)
	}
}

func TestCancelInFlight(t *testing.T) {
	client, server := net.Pipe()
	defer closeConn(t, client)
	defer closeConn(t, server)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	l := NewLineCommander(client)
	done := make(chan error, 1)
	go func() { _, err := l.Command(ctx, "AT"); done <- err }()
	if _, err := io.ReadFull(server, make([]byte, 3)); err != nil {
		t.Fatal(err)
	}
	canceled, stop := context.WithCancel(t.Context())
	stop()
	if _, err := l.Command(canceled, "AT"); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not interrupt the read")
	}
	if _, err := l.Command(t.Context(), "AT"); !errors.Is(err, ErrDesynced) {
		t.Error(err)
	}
}

func FuzzLineCommander(f *testing.F) {
	for _, s := range []string{"OK\r\n", "AT\r\r\n1\r\nOK\r\n", "\r\nERROR\r\n", "X\rY\r"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		stream := &scriptedStream{Reader: strings.NewReader(s)}
		out, err := NewLineCommander(stream).Command(t.Context(), "AT")
		if err == nil && (len(out) > maxLine || strings.ContainsAny(out, "\r\n")) {
			t.Fatal("unsafe response line")
		}
		if stream.writes.String() != "AT\r" {
			t.Error("wrong wire frame")
		}
	})
}
