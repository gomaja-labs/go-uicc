package usim

import (
	"testing"

	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/eftest"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

var files = map[fs.FID]string{
	fs.EFIMSI:        "080910101032547698",
	fs.EFAD:          c2tAD,
	fs.EFUST:         c2tUST,
	fs.EFEST:         "07",
	fs.EFHPPLMN:      mudiHPPLMN,
	fs.EFPLMNwAcT:    selector,
	fs.EFOPLMNwAcT:   selector,
	fs.EFHPLMNwAcT:   "02F8514000",
	fs.EFFPLMN:       c2tFPLMN,
	fs.EFEHPLMN:      "02F851",
	fs.EFEHPLMNPI:    "01",
	fs.EFLRPLMNSI:    "00",
	fs.EFSPN:         c2tSPN,
	fs.EFPNN:         pnn,
	fs.EFOPL:         opl,
	fs.EFMSISDN:      msisdn,
	fs.EFSMSP:        smsp,
	fs.EFACL:         acl,
	fs.EFNASCONFIG:   nas,
	fs.EFLOCI:        loci,
	fs.EFPSLOCI:      ps,
	fs.EFEPSLOCI:     eps,
	fs.EF5GS3GPPLOCI: five,
	fs.EFUACAIC:      "03000000",
	fs.EFSORCMCI:     sor,
}

func TestDecode(t *testing.T) {
	for id, s := range files {
		v, err := Decode(id, testutil.Hex(s))
		if err != nil || v.Format().FID != id {
			t.Fatal(id, err)
		}
		testutil.Wire(t, v, testutil.Hex(s))
	}
	if _, err := Decode(0xffff, nil); err == nil {
		t.Fatal("unrecognised FID")
	}
}

func FuzzDecode(f *testing.F) { eftest.Dispatch(f, Decode, files) }
