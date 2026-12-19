package sim_test

import (
	"bytes"
	"testing"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
	"github.com/gomaja-labs/go-uicc/sim"
)

func TestBadCommands(t *testing.T) {
	s := fixture(t)
	for _, tc := range []struct {
		cmd string
		sw  apdu.StatusWord
	}{
		{"40F2000000", apdu.SWChannelUnsupported},
		{"04B0000001", apdu.SWSMUnsupported},
		{"10B0000001", apdu.SWClass},
		{"00FF0000", apdu.SWInstruction},
		{"00A40004013F00", apdu.SWWrongLength},
		{"00A40008023F0000", apdu.SWBadParameters},
		{"00A4040400", apdu.SWWrongLength},
		{"00A40204022F0500", apdu.SWBadParameters},
		{"00A40104022F0500", apdu.SWFileNotFound},
		{"00A40304013F00", apdu.SWWrongLength},
		{"00A40804043F002F0500", apdu.SWBadData},
		{"00A40904027FFF00", apdu.SWBadData},
		{"00A4080404FFFF2F0500", apdu.SWBadData},
		{"00A40804047FFF2F0500", apdu.SWFileNotFound},
		{"00A4000C", apdu.SWSuccess},
		{"80F2000100", apdu.SWConditions},
		{"80F2000400", apdu.SWBadParameters},
		{"80F2030000", apdu.SWBadParameters},
		{"80F200000100", apdu.SWWrongLength},
		{"0070000000", 0x6C01},
		{"0070000101", apdu.SWBadParameters},
		{"00708000", apdu.SWBadParameters},
		{"0070800101", apdu.SWWrongLength},
		{"00700100", apdu.SWBadParameters},
		{"007000000101", apdu.SWWrongLength},
		{"00B0A10002", apdu.SWBadParameters},
		{"00B00000", apdu.SWWrongLength},
		{"00D6000001FF01", apdu.SWWrongLength},
		{"00B2010202", apdu.SWBadParameters},
		{"00B200FC02", apdu.SWBadParameters},
		{"00DC010400", apdu.SWWrongLength},
		{"00C00000", apdu.SWWrongLength},
		{"00C0010001", apdu.SWBadParameters},
		{"8012010001", apdu.SWBadParameters},
		{"80120000", apdu.SWWrongLength},
		{"80140000", apdu.SWWrongLength},
		{"80C20000", apdu.SWWrongLength},
	} {
		b, err := s.TransmitBytes(t.Context(), testutil.Hex(tc.cmd))
		must(t, err)
		r, err := apdu.ParseResponse(b)
		must(t, err)
		if r.SW != tc.sw || len(r.Data) != 0 {
			t.Errorf("%s: %v, want %v", tc.cmd, r, tc.sw)
		}
	}
	if _, err := s.Transmit(t.Context(), apdu.Command{Le: -1}); err == nil {
		t.Fatal("invalid command")
	}
	if _, err := s.TransmitBytes(t.Context(), []byte{1, 2, 3}); err == nil {
		t.Fatal("missing APDU header")
	}
}

func TestPendingCorrection(t *testing.T) {
	s := fixture(t)
	c := selectID(fs.EFPL)
	want := send(t, s, c, apdu.SWSuccess)
	c.Le = 0
	send(t, s, c, 0x6100|apdu.StatusWord(len(want)))
	follow, _ := apdu.GetResponse(1)
	send(t, s, follow, 0x6c00|apdu.StatusWord(len(want)))
	follow.Le = 256
	if got := send(t, s, follow, apdu.SWSuccess); !bytes.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestCardWideVerification(t *testing.T) {
	s := fixture(t)
	send(t, s, apdu.OpenChannel(), apdu.SWSuccess)
	update, err := apdu.UpdateBinarySFI(5, 0, []byte("de"))
	must(t, err)
	other, err := update.WithChannel(1)
	must(t, err)
	send(t, s, other, apdu.SWSecurity)
	must(t, s.SetVerified(0, true))
	send(t, s, other, apdu.SWSuccess)
	must(t, s.SetVerified(1, false))
	send(t, s, update, apdu.SWSecurity)
	must(t, s.SetVerified(1, true))
	closeCmd, err := apdu.CloseChannel(1)
	must(t, err)
	send(t, s, closeCmd, apdu.SWSuccess)
	send(t, s, update, apdu.SWSuccess)
	app := selectApp(aid.USIM)
	send(t, s, app, apdu.SWSuccess)
	app.P2 |= 0x40
	send(t, s, app, apdu.SWSuccess)
	send(t, s, update, apdu.SWSuccess)
	send(t, s, apdu.OpenChannel(), apdu.SWSuccess)
	send(t, s, other, apdu.SWSuccess)
	s.Reset()
	send(t, s, update, apdu.SWSecurity)
}

func checkWire(t *testing.T, s *sim.Card, b []byte) []byte {
	t.Helper()
	wire, err := s.TransmitBytes(t.Context(), b)
	_, parseErr := apdu.ParseCommand(b)
	if (err == nil) != (parseErr == nil) {
		t.Fatalf("framing %v: transport %v", parseErr, err)
	}
	if err == nil {
		response, err := apdu.ParseResponse(wire)
		must(t, err)
		testutil.Wire(t, response, wire)
		if response.SW == 0 {
			t.Fatal("unset status")
		}
	}
	return wire
}

func FuzzSimulator(f *testing.F) {
	for _, s := range []string{"00A40004022F0500", "00B0850004", "00B2011C02", "0070000001", "00A4040407A000000087100200", "80C200000BD109820283818B03000102", "8012000001", "00D6850001FF", "00C0000000", "0088"} {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		a := checkWire(t, fixture(t), b)
		other := checkWire(t, fixture(t), b)
		if !bytes.Equal(a, other) {
			t.Fatal("nondeterministic response")
		}
	})
}

// A sequence is a stream of length-prefixed short APDUs. Commands
// issued after failures run against the same card and channel state.
func FuzzSequence(f *testing.F) {
	for _, raw := range []string{
		"0700A40004022F05 0500C0000000 0500B0000004",
		"050070000001 0801A40004022F0000 0501B2000202 0400708001",
		"0D00A4040407A000000087100200 0500B0810004 050080000000",
		"0A00A40804047F106F5300 0900DC00030401020304 0500B2000404",
	} {
		f.Add(testutil.Hex(raw))
	}
	f.Fuzz(func(t *testing.T, seq []byte) {
		s := fixture(t)
		for step := 0; step < 64 && len(seq) > 0; step++ {
			size := min(int(seq[0]), len(seq)-1)
			checkWire(t, s, seq[1:1+size])
			seq = seq[1+size:]
		}
		// With verification disabled no sequence can change EF_PL.
		send(t, s, selectID(fs.MF), apdu.SWSuccess)
		read, _ := apdu.ReadBinarySFI(5, 0, 4)
		if got := send(t, s, read, apdu.SWSuccess); string(got) != "enfr" {
			t.Errorf("unauthorised write: %X", got)
		}
	})
}
