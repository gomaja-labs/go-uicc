package at

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/card"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

var (
	_ card.Transmitter = (*Modem)(nil)
	_ card.Transmitter = (*Channel)(nil)
)

type reply struct{ want, answer string }
type script struct {
	t       *testing.T
	replies []reply
}

func (s *script) Command(_ context.Context, line string) (string, error) {
	s.t.Helper()
	if len(s.replies) == 0 || line != s.replies[0].want {
		s.t.Fatalf("unexpected command %q, pending %v", line, s.replies)
	}
	response := s.replies[0].answer
	s.replies = s.replies[1:]
	return response, nil
}

func modem(t *testing.T, steps ...reply) *Modem {
	t.Helper()
	s := &script{t, steps}
	t.Cleanup(func() {
		if len(s.replies) != 0 {
			t.Errorf("%d missing commands", len(s.replies))
		}
	})
	return NewModem(s)
}

func TestCSIM(t *testing.T) {
	m := modem(t, reply{"AT+CSIM=10,\"00B0000002\"", "+CSIM: 8,\"abCd9000\""}, reply{"AT+CSIM=10,\"80F2000000\"", "+CSIM: 4,6A82"})
	c, _ := apdu.ReadBinary(0, 2)
	r, err := m.Transmit(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, r, testutil.Hex("ABCD9000"))
	r, err = m.Transmit(t.Context(), apdu.Status())
	if err != nil || r.SW != apdu.SWFileNotFound {
		t.Error(r, err)
	}
	for _, c := range []apdu.Command{apdu.OpenChannel(), {CLA: 1}, {CLA: 0x40}, {Le: -1}} {
		if _, err := m.Transmit(t.Context(), c); err == nil {
			t.Error(c)
		}
	}
}

func TestCRSM(t *testing.T) {
	cases := []struct {
		req               Restricted
		wire, reply, want string
	}{
		{Restricted{INS: apdu.INSReadBinary, File: fs.EFICCID, P3: 10}, "AT+CRSM=176,12258,0,0,10", "+CRSM: 144,0,\"ABCD\"", "ABCD9000"},
		{Restricted{INS: apdu.INSReadRecord, File: fs.EFDIR, P1: 1, P2: 4, P3: 32, Path: fs.Path{fs.MF, fs.DFTelecom}}, "AT+CRSM=178,12032,1,4,32,\"\",\"3F007F10\"", "+CRSM: 106, 131", "6A83"},
		{Restricted{INS: apdu.INSUpdateBinary, File: fs.EFHPPLMN, P3: 1, Data: []byte{0xfa}, Path: fs.Path{fs.ADF}}, "AT+CRSM=214,28465,0,0,1,\"FA\",\"3F007FFF\"", "+CRSM: 144,0", "9000"},
		{Restricted{INS: apdu.INSUpdateRecord, File: fs.EFDIR, P1: 1, P2: 4, P3: 2, Data: []byte{1, 2}}, "AT+CRSM=220,12032,1,4,2,\"0102\"", "+CRSM: 105,130", "6982"},
		{Restricted{INS: apdu.INSStatus}, "AT+CRSM=242", "+CRSM:144,0,\"\"", "9000"},
		{Restricted{INS: apdu.INSGetResponse, File: fs.EFICCID}, "AT+CRSM=192,12258", "+CRSM:144,0,abcd", "ABCD9000"},
		{Restricted{INS: INSRetrieveData, File: fs.EFICCID, P3: 1, Data: []byte{0x5a}}, "AT+CRSM=203,12258,0,0,1,\"5A\"", "+CRSM:144,0,5A00", "5A009000"},
		{Restricted{INS: INSSetData, File: fs.EFICCID, P3: 1, Data: []byte{0x5a}}, "AT+CRSM=219,12258,0,0,1,\"5A\"", "+CRSM:144,0", "9000"},
	}
	for _, tc := range cases {
		r, err := modem(t, reply{tc.wire, tc.reply}).CRSM(t.Context(), tc.req)
		if err != nil {
			t.Fatal(tc.wire, err)
		}
		testutil.Wire(t, r, testutil.Hex(tc.want))
	}
	m := modem(t)
	for _, req := range []Restricted{
		{}, {INS: apdu.INSReadBinary}, {INS: apdu.INSSelect, File: fs.EFICCID},
		{INS: apdu.INSReadBinary, File: fs.EFICCID, Data: []byte{1}},
		{INS: apdu.INSReadBinary, File: fs.EFICCID, Path: fs.Path{1, fs.MF}},
		{INS: apdu.INSUpdateBinary, File: fs.EFICCID, P3: 2, Data: []byte{1}},
		{INS: apdu.INSUpdateRecord, File: fs.EFDIR},
		{INS: apdu.INSStatus, P1: 1},
	} {
		if _, err := m.CRSM(t.Context(), req); err == nil {
			t.Error(req)
		}
	}
}

func TestChannelSessionIDIsOpaque(t *testing.T) {
	ctx := t.Context()
	const open = "AT+CCHO=\"A0000000871002\""
	m := modem(t, reply{open, "37"}, reply{"AT+CGLA=37,10,\"80F2000000\"", "+CGLA: 4,\"9000\""}, reply{"AT+CCHC=37", "+CCHC"}, reply{open, "+CCHO: 37"}, reply{"AT+CCHC=37", ""})
	if _, err := m.OpenChannel(ctx, ""); err == nil {
		t.Fatal("empty aid")
	}
	ch, err := m.OpenChannel(ctx, aid.USIM)
	if err != nil || ch.SessionID() != 37 {
		t.Fatal(ch, err)
	}
	for _, c := range []apdu.Command{{CLA: 0x01}, {CLA: 0xC0}, apdu.OpenChannel(), {INS: 0x88}, {INS: 0x88, P2: 0x80}} {
		if _, err := ch.Transmit(ctx, c); err == nil {
			t.Fatalf("permitted %v", c)
		}
	}
	r, err := ch.Transmit(ctx, apdu.Status())
	if err != nil || r.SW != apdu.SWSuccess {
		t.Fatal(r, err)
	}
	if err = ch.Close(ctx); err != nil {
		t.Fatal(err)
	}
	next, err := m.OpenChannel(ctx, aid.USIM)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ch.Transmit(ctx, apdu.Status()); !errors.Is(err, ErrClosed) {
		t.Error(err)
	}
	if err = ch.Close(ctx); !errors.Is(err, ErrClosed) {
		t.Error(err)
	}
	if err = next.Close(ctx); err != nil {
		t.Error(err)
	}
}

func TestAmbiguousSession(t *testing.T) {
	ctx := t.Context()
	const open = "AT+CCHO=\"A0000000871004\""
	for _, answer := range []string{"-1", "+1", "", "0", "0x01", "1,2", "1.2", "4294967296", "+CGLA: 1", "2\r\nOK"} {
		if _, err := modem(t, reply{open, answer}).OpenChannel(ctx, aid.ISIM); !errors.Is(err, ErrResponse) {
			t.Error(answer, err)
		}
	}
	m := modem(t, reply{open, "3"}, reply{open, "3"}, reply{"AT+CCHC=3", "+CCHC"})
	old, err := m.OpenChannel(ctx, aid.ISIM)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.OpenChannel(ctx, aid.ISIM); !errors.Is(err, ErrResponse) {
		t.Error(err)
	}
	if err = old.Close(ctx); !errors.Is(err, ErrClosed) {
		t.Error(err)
	}
	m = modem(t, reply{open, "1"}, reply{"AT+CCHC=1", "+CCHC: 2"})
	old, err = m.OpenChannel(ctx, aid.ISIM)
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Close(ctx); !errors.Is(err, ErrResponse) {
		t.Error(err)
	}
}

func TestMalformedResponses(t *testing.T) {
	for _, s := range []string{"+CGLA: 4,9000", "CSIM: 4,9000", "+CSIM: 4", "+CSIM: 2,\"90\"", "+CSIM: 4,\"9G00\"", "+CSIM: 5,90000", "+CSIM: 8,9000", "+CSIM: -4,9000", "+CSIM: 4,\"9000", "+CSIM: 4,\"9000\"x", "+CSIM: 4,90 00", "+CSIM: 4,9000,", "+CSIM: 4,9000\r\nOK", "+CSIM: 99999999999999999999999999,9000", strings.Repeat("x", maxLine+1)} {
		if _, err := ParseCSIM(s); !errors.Is(err, ErrResponse) {
			t.Errorf("accepted %.40q: %v", s, err)
		}
	}
	for _, s := range []string{"144,0", "+CRSM: 256,0", "+CRSM: -1,0", "+CRSM: 1,+0", "+CRSM: 0, ", "+CRSM: 0,0,", "+CRSM: 0,0,F", "+CRSM: 1,2,DD,FF", "+CRSM: 1,0,\"QQ\"", "+CRSM: 00000000000000000001,0"} {
		if _, err := ParseCRSM(s); !errors.Is(err, ErrResponse) {
			t.Error(s, err)
		}
	}
	if _, err := ParseCGLA("+CSIM: 4,\"9000\""); err == nil {
		t.Error("wrong scope")
	}
}

type concurrent struct {
	mu   sync.Mutex
	busy bool
	t    *testing.T
}

func (x *concurrent) Command(_ context.Context, line string) (string, error) {
	x.mu.Lock()
	if x.busy {
		x.t.Error("overlapping commands")
	}
	x.busy = true
	x.mu.Unlock()
	defer func() { x.mu.Lock(); x.busy = false; x.mu.Unlock() }()
	return "+CSIM: 4,9000", nil
}

func TestConcurrentTransmits(t *testing.T) {
	m := NewModem(&concurrent{t: t})
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			if _, err := m.Transmit(t.Context(), apdu.Status()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Transmit(ctx, apdu.Status()); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func fuzzAPDU(f *testing.F, prefix string, parser func(string) (apdu.Response, error)) {
	f.Helper()
	f.Add(prefix + ": 8,\"00009000\"")
	f.Add(prefix + ":4,6C00")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		r, err := parser(s)
		if err != nil {
			return
		}
		b, err := r.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		v, err := parser(fmt.Sprintf("%s: %d,\"%X\"", prefix, 2*len(b), b))
		if err != nil || r.SW != v.SW || !bytes.Equal(r.Data, v.Data) {
			t.Fatal(v, err)
		}
	})
}

func FuzzCSIM(f *testing.F) { fuzzAPDU(f, "+CSIM", ParseCSIM) }
func FuzzCGLA(f *testing.F) { fuzzAPDU(f, "+CGLA", ParseCGLA) }
func FuzzCRSM(f *testing.F) {
	f.Add("+CRSM: 144,0,\"FF\"")
	f.Add("+CRSM: 106,130")
	f.Fuzz(func(t *testing.T, s string) {
		r, err := ParseCRSM(s)
		if err != nil {
			return
		}
		v, err := ParseCRSM(fmt.Sprintf("+CRSM: %d,%d,\"%X\"", r.SW.SW1(), r.SW.SW2(), r.Data))
		if err != nil || r.SW != v.SW || !bytes.Equal(r.Data, v.Data) {
			t.Fatal(v, err)
		}
	})
}

func FuzzCCHO(f *testing.F) {
	f.Add("33")
	f.Add("+CCHO: 1")
	f.Fuzz(func(t *testing.T, s string) {
		n, err := ParseCCHO(s)
		if err == nil && n <= 0 {
			t.Fatal(n)
		}
	})
}

func TestCCHCResponse(t *testing.T) {
	for _, s := range []string{"", " +CCHC\t"} {
		if err := ParseCCHC(s); err != nil {
			t.Error(s, err)
		}
	}
	for _, s := range []string{"+CCHC: 1", "OK", "+CCHC\r\nOK", strings.Repeat(" ", maxLine+1)} {
		if !errors.Is(ParseCCHC(s), ErrResponse) {
			t.Error("accepted unexpected result")
		}
	}
}

func FuzzCCHC(f *testing.F) {
	f.Add("")
	f.Add("+CCHC")
	f.Add("+CCHC: 2")
	f.Fuzz(func(t *testing.T, s string) {
		want := strings.Trim(s, " \t")
		if (ParseCCHC(s) == nil) != (len(s) <= maxLine && (want == "" || want == "+CCHC")) {
			t.Fatal("incorrect CCHC validation")
		}
	})
}

func TestDuplicateSessionCleanupFailure(t *testing.T) {
	ctx := t.Context()
	const open = "AT+CCHO=\"A0000000871002\""
	m := modem(t, reply{open, "37"}, reply{open, "+CCHO: 37"}, reply{"AT+CCHC=37", "+CCHC: 42"},
		reply{open, "37"}, reply{"AT+CCHC=37", ""})
	stale, err := m.OpenChannel(ctx, aid.USIM)
	if err != nil {
		t.Fatal(err)
	}
	if ch, err := m.OpenChannel(ctx, aid.USIM); ch != nil || !errors.Is(err, ErrResponse) {
		t.Fatal(ch, err)
	}
	next, err := m.OpenChannel(ctx, aid.USIM)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = stale.Transmit(ctx, apdu.Status()); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	if err = next.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestReservedModemAndChannel(t *testing.T) {
	ctx := t.Context()
	m := modem(t,
		reply{"AT+CSIM=10,\"80F2000000\"", "+CSIM: 4,9000"},
		reply{"AT+CCHO=\"A0000000871002\"", "37"},
		reply{"AT+CGLA=37,10,\"80F2000000\"", "+CGLA: 4,9000"},
		reply{"AT+CCHC=37", ""})
	check := func(tx card.Transmitter) error {
		for _, cmd := range []apdu.Command{apdu.OpenChannel(), {CLA: 1}} {
			if _, err := tx.Transmit(ctx, cmd); !errors.Is(err, apdu.ErrChannel) {
				t.Fatalf("command %+v returned %v", cmd, err)
			}
		}
		_, err := tx.Transmit(ctx, apdu.Status())
		return err
	}
	if err := m.Reserve(ctx, check); err != nil {
		t.Fatal(err)
	}
	ch, err := m.OpenChannel(ctx, aid.USIM)
	if err != nil {
		t.Fatal(err)
	}
	var saved card.Transmitter
	err = ch.Reserve(ctx, func(tx card.Transmitter) error {
		saved = tx
		for _, p2 := range []byte{0, 0x80, 0x88} {
			if _, err := tx.Transmit(ctx, apdu.Command{INS: 0x88, P2: p2}); !errors.Is(err, ErrCommand) {
				t.Fatalf("GSM AUTHENTICATE P2 %02X returned %v", p2, err)
			}
		}
		return card.Reserve(ctx, tx, check)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := saved.Transmit(ctx, apdu.Status()); !errors.Is(err, card.ErrReleased) {
		t.Fatal(err)
	}
	if err := ch.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ch.Reserve(ctx, check); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}

func TestRestrictedPathFromMF(t *testing.T) {
	for _, tc := range []struct {
		path fs.Path
		want string
	}{
		{fs.Path{fs.MF}, "AT+CRSM=176,12258,0,0,10,\"\",\"3F00\""},
		{fs.Path{fs.DFGSM, 0x5F70}, "AT+CRSM=176,12258,0,0,10,\"\",\"3F007F205F70\""},
		{fs.Path{fs.MF, fs.ADF, fs.DF5GS}, "AT+CRSM=176,12258,0,0,10,\"\",\"3F007FFF5FC0\""},
	} {
		r := Restricted{INS: apdu.INSReadBinary, File: fs.EFICCID, P3: 10, Path: tc.path}
		if got, err := r.command(); err != nil || got != tc.want {
			t.Errorf("%v: %q, %v", tc.path, got, err)
		}
	}
}

// TS 27.007 §§8.17, 8.18 and 8.43 carry the same status in different forms.
func FuzzModemResponses(f *testing.F) {
	f.Add([]byte{0xab, 0xcd}, uint16(0x9100), true)
	f.Add([]byte{}, uint16(0x6c02), false)
	f.Fuzz(func(t *testing.T, data []byte, sw uint16, quoted bool) {
		if len(data) > apdu.MaxLe {
			return
		}
		hex := fmt.Sprintf("%X%04X", data, sw)
		count := len(hex)
		if quoted {
			hex = "\"" + hex + "\""
		}
		for _, prefix := range []string{"+CSIM:", "+CGLA:"} {
			parse := ParseCSIM
			if prefix == "+CGLA:" {
				parse = ParseCGLA
			}
			line := fmt.Sprintf("%s %d,%s", prefix, count, hex)
			r, err := parse(line)
			if err != nil || r.SW != apdu.StatusWord(sw) || !bytes.Equal(r.Data, data) {
				t.Fatal(prefix, err)
			}
			for _, bad := range []string{line[:len(line)-1], line + "\"", line + "\r\nOK", fmt.Sprintf("%s%d,%s", prefix, count+2, hex)} {
				if _, err := parse(bad); err == nil {
					t.Fatal("accepted malformed result", prefix)
				}
			}
		}
		r, err := ParseCRSM(fmt.Sprintf("+CRSM: %d,%d,\"%X\"", sw>>8, byte(sw), data))
		if err != nil || r.SW != apdu.StatusWord(sw) || !bytes.Equal(r.Data, data) {
			t.Fatal("CRSM", err)
		}
	})
}
