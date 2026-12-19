package isim

import (
	"testing"

	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/eftest"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

const (
	impi   = "800D75406578616D706C652E6E6574FFFF"
	impu   = "80117369703A75406578616D706C652E6E6574"
	domain = "800B6578616D706C652E6E6574"
	ipv4   = "800501C0000201FFFF"
	ipv6   = "80110220010DB8000000000000000000000001"
	fqdn   = "80120070637363662E6578616D706C652E6E6574"
)

func TestISIM(t *testing.T) {
	i := eftest.Check(t, ParseIMPI, fs.EFIMPI, impi, "800D76406578616D706C652E6E6574")
	u := eftest.Check(t, ParseIMPU, fs.EFIMPU, impu, "80117369703A76406578616D706C652E6E6574")
	d := eftest.Check(t, ParseDomain, fs.EFDOMAIN, domain, "800B6578616D706C652E636F6D")
	if i.Value != "u@example.net" || u.Value != "sip:u@example.net" || d.Value != "example.net" {
		t.Fatal(i, u, d)
	}
	s := eftest.Check(t, ParseIST, fs.EFIST, "1104", "1000")
	if !s.Service(1) || !s.Service(5) || !s.Service(11) || s.Service(0) {
		t.Fatal(s)
	}
	for wire, want := range map[string]string{ipv4: "192.0.2.1", ipv6: "2001:db8::1", fqdn: "pcscf.example.net"} {
		v, err := ParsePCSCF(testutil.Hex(wire))
		if err != nil || v.Address != want {
			t.Fatal(v, err)
		}
		testutil.Wire(t, v, testutil.Hex(wire))
	}
	eftest.Check(t, ParsePCSCF, fs.EFPCSCF, ipv4, ipv6)
	for id, s := range map[fs.FID]string{fs.EFIMPI: impi, fs.EFIMPU: impu, fs.EFDOMAIN: domain, fs.EFIST: "01", fs.EFPCSCF: fqdn} {
		f, err := Decode(id, testutil.Hex(s))
		if err != nil || f.Format().FID != id {
			t.Fatal(id, err)
		}
	}
}

func TestMalformed(t *testing.T) {
	for _, parse := range []func([]byte) (Text, error){ParseIMPI, ParseIMPU, ParseDomain} {
		eftest.Reject(t, parse, "", "8000", "800141800142", "8001FF", "8002C080", "810141", "80020041", "800141FF00")
	}
	eftest.Reject(t, ParsePCSCF, "", "8000", "800103", "80020100", "80050201020304", "800200FF", "8005010102030400")
	eftest.Reject(t, ParseIST, "")
}

func FuzzIMPI(f *testing.F)   { eftest.Fuzz(f, ParseIMPI, impi) }
func FuzzIMPU(f *testing.F)   { eftest.Fuzz(f, ParseIMPU, impu) }
func FuzzDomain(f *testing.F) { eftest.Fuzz(f, ParseDomain, domain) }
func FuzzIST(f *testing.F)    { eftest.Fuzz(f, ParseIST, "1104") }
func FuzzPCSCF(f *testing.F)  { eftest.Fuzz(f, ParsePCSCF, ipv4, ipv6, fqdn) }

func FuzzDecode(f *testing.F) {
	eftest.Dispatch(f, Decode, map[fs.FID]string{fs.EFIMPI: impi, fs.EFIMPU: impu, fs.EFDOMAIN: domain, fs.EFIST: "01", fs.EFPCSCF: fqdn})
}
