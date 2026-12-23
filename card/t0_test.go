package card

import (
	"context"
	"errors"
	"testing"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

// ETSI TS 102 221 V18.4.0 §C.1.7. The corrected GET RESPONSE stays
// plain even when the original command uses class 84.
func TestT0Case4Warning(t *testing.T) {
	for _, cla := range []string{"00", "84"} {
		t.Run(cla, func(t *testing.T) {
			s := scripted(t, Options{},
				exchange{cla + "A40004023F00", "6283"},
				exchange{"00C0000000", "6C03"},
				exchange{"00C0000003", "ABCDEF9000"})
			cmd, err := apdu.ParseCommand(testutil.Hex(cla + "A40004023F0000"))
			if err != nil {
				t.Fatal(err)
			}
			r, err := T0(s).Transmit(t.Context(), cmd)
			if err != nil {
				t.Fatal(err)
			}
			testutil.Wire(t, r, testutil.Hex("ABCDEF6283"))
		})
	}
}

func TestT0Procedures(t *testing.T) {
	for _, tc := range []struct {
		name, command, want string
		calls               []exchange
	}{
		{"case 2 and further channel", "E1B0000001", "AABBCC9000", []exchange{
			{"E1B0000001", "6C00"}, {"E1B0000000", "AA6100"},
			{"41C0000000", "BB6101"}, {"41C0000001", "CC9000"},
		}},
		{"case 4 and channel 2", "86A40004023F0001", "AABB9000", []exchange{
			{"86A40004023F00", "6102"}, {"02C0000002", "AABB9000"},
		}},
		{"one correction", "00B0000001", "6C03", []exchange{
			{"00B0000001", "6C02"}, {"00B0000002", "6C03"},
		}},
		{"no correction with data", "00B0000001", "AB6C02", []exchange{{"00B0000001", "AB6C02"}}},
		{"case 1", "00040000", "6101", []exchange{{"00040000", "6101"}}},
		{"case 3", "00D6000001FF", "6C02", []exchange{{"00D6000001FF", "6C02"}}},
		{"case 4 no resend", "00A40004023F0000", "6C02", []exchange{{"00A40004023F00", "6C02"}}},
		{"success", "00A40004023F0000", "9000", []exchange{{"00A40004023F00", "9000"}}},
		{"search no match", "00A2010401FF00", "6282", []exchange{{"00A2010401FF", "6282"}}},
		{"other 6282", "00A40004023F0000", "AB6282", []exchange{
			{"00A40004023F00", "6282"}, {"00C0000000", "AB9000"},
		}},
		{"no pending data", "00A40004023F0000", "63C2", []exchange{
			{"00A40004023F00", "63C2"}, {"00C0000000", "6F00"},
		}},
		{"application status", "00A40004023F0000", "AABB9F02", []exchange{
			{"00A40004023F00", "9F02"}, {"00C0000000", "AA6101"}, {"00C0000001", "BB9000"},
		}},
		{"warning with data", "00A40004023F0000", "AA6283", []exchange{{"00A40004023F00", "AA6283"}}},
		{"case 2 warning", "80F2000000", "6283", []exchange{{"80F2000000", "6283"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, err := apdu.ParseCommand(testutil.Hex(tc.command))
			if err != nil {
				t.Fatal(err)
			}
			r, err := T0(scripted(t, Options{}, tc.calls...)).Transmit(t.Context(), cmd)
			if err != nil {
				t.Fatal(err)
			}
			testutil.Wire(t, r, testutil.Hex(tc.want))
		})
	}
}

func TestT0Length(t *testing.T) {
	tx := T0(&script{t: t})
	for _, c := range []apdu.Command{
		{Le: -1}, {Le: 257}, {Le: 1, Extended: true}, {Data: make([]byte, 256)},
		{Data: []byte{1}, Le: 1, Extended: true},
	} {
		if _, err := tx.Transmit(t.Context(), c); !errors.Is(err, apdu.ErrLength) {
			t.Errorf("case %s returned %v", c.Case(), err)
		}
	}
}

func TestT0GetResponseFailure(t *testing.T) {
	const selectMF = "00A40004023F00"
	cmd, _ := apdu.ParseCommand(testutil.Hex(selectMF + "00"))
	for _, calls := range [][]exchange{
		{{selectMF, "6101"}, {"00C0000001", "6F00"}},
		{{selectMF, "AA6101"}, {"00C0000001", "6F00"}},
		{{selectMF, "6283"}, {"00C0000000", "AA6101"}, {"00C0000001", "6F00"}},
		{{selectMF, "6283"}, {"00C0000000", "6101"}, {"00C0000001", "6F00"}},
		{{selectMF, "6283"}, {"00C0000000", "6C03"}, {"00C0000003", "6F00"}},
		{{selectMF, "9110"}, {"00C0000000", "6C01"}, {"00C0000001", "6F00"}},
	} {
		_, err := T0(scripted(t, Options{}, calls...)).Transmit(t.Context(), cmd)
		var status *apdu.StatusError
		if !errors.Is(err, ErrResponse) || !errors.As(err, &status) || status.SW != apdu.SWTechnical {
			t.Fatalf("%v returned %v", calls, err)
		}
	}
	s := scripted(t, Options{}, exchange{selectMF, "6101"}, exchange{"00C0000001", "error"})
	if _, err := T0(s).Transmit(t.Context(), cmd); !errors.Is(err, errLink) {
		t.Fatal(err)
	}
}

func TestT0Limits(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		steps, size, finalSize int
		want                   error
	}{
		{"exact bytes", 255, 256, 256, nil},
		{"extra byte", 256, 256, 1, ErrLimit},
		{"empty boundary", 256, 0, 1, nil},
		{"too many empty", 257, 0, 1, ErrLimit},
		{"progress", 300, 1, 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			link := funcLink(func(context.Context, apdu.Command) (apdu.Response, error) {
				calls++
				if calls <= tc.steps {
					return apdu.Response{Data: make([]byte, tc.size), SW: 0x6100}, nil
				}
				return apdu.Response{Data: make([]byte, tc.finalSize), SW: apdu.SWSuccess}, nil
			})
			r, err := T0(link).Transmit(t.Context(), apdu.Status())
			if !errors.Is(err, tc.want) || err == nil && len(r.Data) != tc.steps*tc.size+tc.finalSize {
				t.Fatalf("%d calls, %d bytes, error %v", calls, len(r.Data), err)
			}
		})
	}
}
