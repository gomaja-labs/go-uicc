package uicc_test

import (
	"context"
	"encoding"
	"testing"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/card"
	"github.com/gomaja-labs/go-uicc/ef/usim"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
	"github.com/gomaja-labs/go-uicc/transport/at"
)

func benchmarkCodec[T encoding.BinaryMarshaler](b *testing.B, wire []byte, parse func([]byte) (T, error)) {
	b.Helper()
	v, err := parse(wire)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Decode", func(b *testing.B) {
		for b.Loop() {
			if _, err := parse(wire); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Encode", func(b *testing.B) {
		for b.Loop() {
			if _, err := v.MarshalBinary(); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkCodec(b *testing.B) {
	b.Run("Command", func(b *testing.B) { benchmarkCodec(b, testutil.Hex("00A40004023F0000"), apdu.ParseCommand) })
	b.Run("Extended", func(b *testing.B) {
		benchmarkCodec(b, append(testutil.Hex("00D60000000100"), make([]byte, 256)...), apdu.ParseCommand)
	})
	b.Run("Response", func(b *testing.B) { benchmarkCodec(b, testutil.Hex("00010203040506079000"), apdu.ParseResponse) })
	b.Run("FCP", func(b *testing.B) {
		benchmarkCodec(b, testutil.Hex("62178202412183022FE28A01058B032F06018002000A880110"), fcp.Parse)
	})
	b.Run("IMSI", func(b *testing.B) { benchmarkCodec(b, testutil.Hex("080910101032547698"), usim.ParseIMSI) })
	b.Run("MSISDN", func(b *testing.B) {
		benchmarkCodec(b, testutil.Hex("4142FFFF04912143F5FFFFFFFFFFFFFFFFFF"), usim.ParseMSISDN)
	})
	b.Run("PLMNwAcT", func(b *testing.B) {
		benchmarkCodec(b, testutil.Hex("02F851C8801300624000 FFFFFFFFFF FFFFFFFFFF FFFFFFFFFF FFFFFFFFFF FFFFFFFFFF FFFFFFFFFF"), usim.ParsePLMNwAcT)
	})
}

type benchmarkModem struct{}

func (benchmarkModem) Command(context.Context, string) (string, error) {
	return "+CSIM: 20,\"00010203040506079000\"", nil
}

type benchmarkCard struct{ data []byte }

func (c benchmarkCard) Transmit(_ context.Context, cmd apdu.Command) (apdu.Response, error) {
	if cmd.INS == apdu.INSGetResponse {
		return apdu.Response{Data: c.data, SW: apdu.SWSuccess}, nil
	}
	return apdu.Response{Data: c.data, SW: 0x6108}, nil
}

func BenchmarkExchange(b *testing.B) {
	for name, tx := range map[string]card.Transmitter{
		"CSIM":         at.NewModem(benchmarkModem{}),
		"Continuation": card.NewSession(benchmarkCard{make([]byte, 8)}, card.Options{AutoGetResponse: true}),
	} {
		b.Run(name, func(b *testing.B) {
			ctx := b.Context()
			cmd := apdu.Command{INS: apdu.INSReadBinary, Le: 8}
			for b.Loop() {
				r, err := tx.Transmit(ctx, cmd)
				if err != nil || r.SW != apdu.SWSuccess {
					b.Fatal(r, err)
				}
			}
		})
	}
}
