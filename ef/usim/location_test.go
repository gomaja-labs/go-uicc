package usim

import (
	"testing"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/eftest"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

const (
	mudiEPSLOCI = "0BF6FFFFFFFFFFFFFFFFFFFF02F810FFFE01"
	eps         = "0BF613006212345689ABCDEF130062000100"
	five        = "000BF213006201ABCD7654321002F85101020302"
	loci        = "1122334402F8510102FF00"
	ps          = "11223344ABCDEF02F85101020301"
)

func TestEPSHardware(t *testing.T) {
	v := eftest.Check(t, ParseEPSLOCI, fs.EFEPSLOCI, mudiEPSLOCI, eps)
	if v.PLMN.String() != "208-01" || v.TAC != 0xfffe || v.Status != 1 || v.Status.State() != NotUpdated || v.GUTI == nil || v.GUTI.PLMN != (PLMN{}) {
		t.Fatal(v)
	}
	x, err := ParseEPSLOCI(testutil.Hex(eps))
	if err != nil || x.Status.State() != Updated || x.GUTI == nil || x.GUTI.PLMN.String() != "310-260" || x.GUTI.MMEGroup != 0x1234 || x.GUTI.MMECode != 0x56 || x.GUTI.MTMSI != 0x89abcdef {
		t.Fatal(x, err)
	}
}

func TestLocations(t *testing.T) {
	l := eftest.Check(t, ParseLOCI, fs.EFLOCI, loci, "1122334402F8510102FF02")
	if l.PLMN.String() != "208-15" || l.TMSI != 0x11223344 || l.LAC != 258 || l.Status != Updated {
		t.Error(l)
	}
	p := eftest.Check(t, ParsePSLOCI, fs.EFPSLOCI, ps, "11223344ABCDEF02F85101020302")
	if p.PTMSI != 0x11223344 || p.Signature != 0xabcdef || p.RAC != 3 || p.LAC != 258 || p.Status != NotUpdated {
		t.Error(p)
	}
	g := eftest.Check(t, Parse5GS3GPPLOCI, fs.EF5GS3GPPLOCI, five, "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF01")
	if g.GUTI == nil || g.GUTI.Region != 1 || g.GUTI.Set != 0x2af || g.GUTI.Pointer != 13 || g.GUTI.TMSI != 0x76543210 || g.TAC != 0x010203 || g.Status != RoamingNotAllowed {
		t.Error(g)
	}
	g.GUTI.Pointer = 64
	if _, err := g.MarshalBinary(); err == nil {
		t.Error("pointer overflow")
	}
	p.Signature = 1 << 24
	if _, err := p.MarshalBinary(); err == nil {
		t.Error("signature overflow")
	}
	eftest.Reject(t, ParseEPSLOCI, "", eps[2:], "0AF6"+eps[4:], eps[:24]+"FF0022"+eps[30:], eps[:34]+"03")
	eftest.Reject(t, Parse5GS3GPPLOCI, "", five[2:], "000AF2"+five[6:])
	eftest.Reject(t, ParseLOCI, "", loci[2:], loci[:20]+"06")
	eftest.Reject(t, ParsePSLOCI, "", ps[2:], ps[:26]+"04")
}

func FuzzLOCI(f *testing.F)        { eftest.Fuzz(f, ParseLOCI, loci) }
func FuzzPSLOCI(f *testing.F)      { eftest.Fuzz(f, ParsePSLOCI, ps) }
func FuzzEPSLOCI(f *testing.F)     { eftest.Fuzz(f, ParseEPSLOCI, mudiEPSLOCI, eps) }
func Fuzz5GS3GPPLOCI(f *testing.F) { eftest.Fuzz(f, Parse5GS3GPPLOCI, five) }

func TestUpdateStatusDiff(t *testing.T) {
	v, err := ParseEPSLOCI(testutil.Hex(mudiEPSLOCI))
	if err != nil {
		t.Fatal(err)
	}
	w := v
	w.Status |= 0xf8
	if len(ef.Diff(v, w)) != 0 {
		t.Fatal("RFU bits changed status")
	}
	w.Status ^= 1
	if diff := ef.Diff(v, w); len(diff) != 1 || diff[0].Field != "Status" {
		t.Fatal(diff)
	}
}
