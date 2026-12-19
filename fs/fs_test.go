package fs

import (
	"bytes"
	"testing"

	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

func TestFileIDs(t *testing.T) {
	for i := range 256 {
		if SFI(i).Valid() != (i >= 1 && i <= 30) {
			t.Error(i)
		}
	}
	if MF.String() != "3F00" || !EFICCID.Valid() || FID(0xFFFF).Valid() {
		t.Fatal("FID")
	}
	for _, p := range []Path{{MF, DFTelecom, EFRMA}, {ADF, DF5GS, EFSORCMCI}, {MF, ADF, EFIMSI}, {EFICCID}} {
		b, err := p.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		q, err := ParsePath(b)
		if err != nil || p.String() != q.String() {
			t.Fatal(q, err)
		}
	}
	for _, p := range []Path{nil, {DFTelecom, MF}, {DFGSM, ADF}, {MF, MF}, {ADF, ADF}, {0xffff}} {
		if _, err := p.MarshalBinary(); err == nil {
			t.Error(p)
		}
	}
}

func TestPad(t *testing.T) {
	for _, n := range []int{-1, 1, MaxFileSize + 1} {
		if _, err := Pad([]byte{1, 2}, n, 0xff); err == nil {
			t.Error(n)
		}
	}
	b := []byte{1, 2}
	p, err := Pad(b, 4, 0xff)
	b[0] = 0
	if err != nil || !bytes.Equal(p, []byte{1, 2, 255, 255}) {
		t.Error(p, err)
	}
}

func FuzzPath(f *testing.F) {
	f.Add(testutil.Hex("3F007FFF5FC04F0E"))
	f.Add([]byte{0})
	f.Fuzz(func(t *testing.T, b []byte) {
		if p, err := ParsePath(b); err == nil {
			testutil.Wire(t, p, b)
		}
	})
}
