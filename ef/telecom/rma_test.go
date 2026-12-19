package telecom

import (
	"testing"

	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/eftest"
)

const rma = "0981030101048202818200ABFF"

func TestRMA(t *testing.T) {
	v := eftest.Check(t, ParseRMA, fs.EFRMA, rma, "09810301010382028182FF")
	if len(v.Objects) != 2 || v.Objects[0].Value[2] != 4 {
		t.Fatal(v)
	}
	eftest.Reject(t, ParseRMA, "", "00", "02FF00", "0181", "8109810301010482028182", "098103010104820281", "09810301010483028182")
}

func FuzzRMA(f *testing.F) { eftest.Fuzz(f, ParseRMA, rma) }

func TestProactiveHeader(t *testing.T) {
	eftest.Reject(t, ParseRMA,
		"09810300010482028182", "098103FF010482028182", "09810301000482028182",
		"09810301010482028281", "09810301010482028100",
		"0D81030101048202818282028182")
}

func FuzzDecode(f *testing.F) { eftest.Dispatch(f, Decode, map[fs.FID]string{fs.EFRMA: rma}) }
