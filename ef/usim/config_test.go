package usim

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/eftest"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

const (
	acl = "02DD0903696D730474657374DD00FFFF"
	nas = "8001018501019702AAFFFF"
	sor = "800B00032102010004E0FF00FFFF"
)

func TestConfiguration(t *testing.T) {
	a := eftest.Check(t, ParseACL, fs.EFACL, acl, "01DD00")
	if len(a.APNs) != 2 || a.APNs[0] != "ims.test" || a.APNs[1] != "" {
		t.Error(a)
	}
	v := eftest.Check(t, ParseNASConfig, fs.EFNASCONFIG, nas, "850100")
	if on, present := v.T3245(); !on || !present {
		t.Error(v)
	}
	v.SetT3245(false)
	testutil.Wire(t, v, testutil.Hex("8001018501009702AAFFFF"))
	absent := NASConfig{}
	if _, present := absent.T3245(); present {
		t.Error("empty")
	}
	absent.SetT3245(true)
	testutil.Wire(t, absent, testutil.Hex("850101"))
	s := eftest.Check(t, ParseSORCMCI, fs.EFSORCMCI, sor, "8000")
	if len(s.Rules) != 2 || s.Rules[0].Timer != 0x21 || s.Rules[0].Criterion != 2 || s.Rules[1].Criterion != 255 {
		t.Fatal(s)
	}
	empty, err := ParseSORCMCI([]byte{0x80, 0})
	if err != nil {
		t.Fatal(err)
	}
	missing, err := ParseSORCMCI([]byte{255, 255})
	if err != nil || len(ef.Diff(empty, missing)) != 0 {
		t.Fatal(missing, err)
	}
	if fs.EFSORCMCI == fs.EFUACAIC || fs.EFSORCMCI != 0x4f0e {
		t.Fatal("wrong 5GS FID")
	}
}

func TestBadConfig(t *testing.T) {
	eftest.Reject(t, ParseACL, "", "00", "02DD00", "01DD0100", "01DD03036162", "01DD02012D", "01DC00", "01DD0302612E", "01DD0403610062")
	eftest.Reject(t, ParseNASConfig, "", "8500", "85020000", "850101850101", "858180", "850100FFFF00")
	eftest.Reject(t, ParseSORCMCI, "", "8100", "800100", "80020000", "800400030102", "800400020102", "800400020103", "800400020101")
}

func FuzzACL(f *testing.F)       { eftest.Fuzz(f, ParseACL, acl, "01DD00") }
func FuzzNASConfig(f *testing.F) { eftest.Fuzz(f, ParseNASConfig, nas) }
func FuzzSORCMCI(f *testing.F)   { eftest.Fuzz(f, ParseSORCMCI, sor, "8000", "8009000701010403696D73") }

func TestUACAIC(t *testing.T) {
	v := eftest.Check(t, ParseUACAIC, fs.EFUACAIC, "81020304", "82020304")
	if !v.MultimediaPriority || v.MissionCritical {
		t.Fatal(v)
	}
	alternate, err := ParseUACAIC(testutil.Hex("01000000"))
	if err != nil || len(ef.Diff(v, alternate)) != 0 {
		t.Error(err, v, alternate)
	}
	v.MissionCritical = true
	testutil.Wire(t, v, testutil.Hex("83020304"))
	if _, err := Decode(fs.EFUACAIC, testutil.Hex(sor)); err == nil {
		t.Fatal("SOR-CMCI assigned to 4F06")
	}
	eftest.Reject(t, ParseUACAIC, "", "000000", "0102030405")
}

func FuzzUACAIC(f *testing.F) { eftest.Fuzz(f, ParseUACAIC, "01020304", "FFFFFFFF") }

func TestNASParameterWidths(t *testing.T) {
	for _, wire := range []string{"8101FE860181870101", "8C02FF008E0402F851008F02DDFD", "940401040014960401000101", "9A00"} {
		v, err := ParseNASConfig(testutil.Hex(wire))
		if err != nil {
			t.Errorf("%s: %v", wire, err)
			continue
		}
		testutil.Wire(t, v, testutil.Hex(wire))
	}
	eftest.Reject(t, ParseNASConfig, "8100", "83020000", "860101870100", "870180860101", "8C0100", "8E0302F851", "8F01FF", "940400000101", "940401000001", "960401040101", "960401000100", "960401000115", "9403000101", "91020000")
}

func TestSORSemantics(t *testing.T) {
	v, err := ParseSORCMCI(testutil.Hex(sor))
	if err != nil {
		t.Fatal(err)
	}
	// The second encoding has a spare rule, a superfluous octet after
	// SST, another one-minute timer unit and a different infinity code.
	const extra = "800E0002AF090004610201420002FFFF"
	w, err := ParseSORCMCI(testutil.Hex(extra))
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, w, testutil.Hex(extra))
	if diff := ef.Diff(v, w); len(diff) != 0 {
		t.Errorf("irrelevant bits: %+v", diff)
	}
	w.Rules[1].Value[0]++
	if len(ef.Diff(v, w)) == 0 {
		t.Error("SST change lost")
	}
	for _, pair := range [][2]string{
		{"8009000701010403696D73", "800A000801010403494D53AA"},
		{"80080006010301020304", "80090007010301020304AA"},
		{"800400020104", "800500030104AA"},
	} {
		a, err := ParseSORCMCI(testutil.Hex(pair[0]))
		if err != nil {
			t.Fatal(err)
		}
		b, err := ParseSORCMCI(testutil.Hex(pair[1]))
		if err != nil || len(ef.Diff(a, b)) != 0 {
			t.Error(pair, err)
		}
	}
}

func TestSORTimer(t *testing.T) {
	for timer, seconds := range map[byte]int{0: 0, 1: 2, 31: 62, 0x22: 120, 0x41: 360, 0x61: 60, 0xe0: -1, 0xff: -1} {
		d, inf := (SORRule{Timer: timer}).Timeout()
		if inf != (seconds < 0) || d != time.Duration(max(0, seconds))*time.Second {
			t.Errorf("%02X yielded %s, infinite=%t", timer, d, inf)
		}
	}
}

func TestACLFullFileLimit(t *testing.T) {
	raw := bytes.Repeat([]byte{0xff}, fs.MaxFileSize+1)
	raw[0] = 0
	v, err := ParseACL(raw[:fs.MaxFileSize])
	if err != nil {
		t.Fatal(err)
	}
	testutil.Wire(t, v, raw[:fs.MaxFileSize])
	if _, err := ParseACL(raw); !errors.Is(err, fs.ErrSize) {
		t.Fatalf("oversized ACL: %v", err)
	}
}
