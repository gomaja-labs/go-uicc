package at_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/card"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/sim"
	"github.com/gomaja-labs/go-uicc/transport/at"
)

// csimStream passes the actual command octets to a card and splits the
// echoed request and reply across short reads, including inside hex pairs.
type csimStream struct {
	t     *testing.T
	u     *sim.Card
	reply bytes.Buffer
	seen  [256]int
}

func (s *csimStream) Read(b []byte) (int, error) {
	return s.reply.Read(b[:min(7, len(b))])
}

func (s *csimStream) Write(line []byte) (int, error) {
	s.t.Helper()
	var n int
	var data string
	if _, err := fmt.Sscanf(string(line), "AT+CSIM=%d,%q", &n, &data); err != nil || n != len(data) || string(line) != fmt.Sprintf("AT+CSIM=%d,%q\r", n, data) {
		s.t.Fatalf("invalid CSIM request %q", line)
	}
	b, err := hex.DecodeString(data)
	if err != nil || len(b) < 4 || b[0] != 0 {
		s.t.Fatalf("invalid basic-channel command %q", data)
	}
	s.seen[b[1]]++
	r, err := s.u.TransmitBytes(s.t.Context(), b)
	if err != nil {
		return 0, err
	}
	_, err = fmt.Fprintf(&s.reply, "%s\r\n+CSIM: %d,\"%X\"\r\nOK\r\n", line, 2*len(r), r)
	return len(line), err
}

func TestBinaryTransferThroughModem(t *testing.T) {
	const (
		id   fs.FID = 0x2F20
		size        = 1 << 15
	)
	ctx := t.Context()
	link := &csimStream{t: t, u: sim.New()}
	file := sim.File{Structure: fcp.Transparent, Data: make([]byte, size), Update: sim.Verified, NoSFI: true}
	if err := link.u.AddFile("", fs.Path{id}, file); err != nil {
		t.Fatal(err)
	}
	s := card.NewSession(at.New(link), card.Options{AutoGetResponse: true, RetryReadOnly: true})
	cmd, err := apdu.SelectFile(id)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Le = 0 // Force the FCP to travel in a separate GET RESPONSE.
	r, err := s.Transmit(ctx, cmd)
	if err != nil || r.SW != apdu.SWSuccess || link.seen[apdu.INSGetResponse] != 1 {
		t.Fatal(r.SW, err)
	}
	f, err := fcp.Parse(r.Data)
	if err != nil || f.FID != id || f.FileSize != size || !f.NoSFI {
		t.Fatal(f, err)
	}
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i ^ (i >> 8))
	}
	var status *apdu.StatusError
	if n, err := s.UpdateBinary(ctx, 0, data); n != 0 || !errors.As(err, &status) || status.SW != apdu.SWSecurity {
		t.Fatal(n, err)
	}
	if err := link.u.SetVerified(0, true); err != nil {
		t.Fatal(err)
	}
	if n, err := s.UpdateBinary(ctx, 1, data); n != 0 || !errors.Is(err, apdu.ErrParameters) || link.seen[apdu.INSUpdateBinary] != 1 {
		t.Fatalf("range overflow sent an update or returned the wrong result, count %d, error %v", n, err)
	}
	if n, err := s.UpdateBinary(ctx, 0, data); err != nil || n != size {
		t.Fatal(n, err)
	}
	got, err := s.ReadBinary(ctx, 0, f.FileSize)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("read-back mismatch after %d bytes, error %v", len(got), err)
	}
	// One rejected UPDATE, then 128 full updates and a 128-byte tail.
	if writes, reads := link.seen[apdu.INSUpdateBinary], link.seen[apdu.INSReadBinary]; writes != 130 || reads != 128 {
		t.Fatalf("got %d updates and %d reads", writes, reads)
	}
}
