// Package eftest exercises the public codecs with caller-supplied vectors.
package eftest

import (
	"bytes"
	"testing"

	"github.com/gomaja-labs/go-uicc/ef"
	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

// Check validates an exact encoding, a semantic change, and FCP-sized I/O
// including a too-small file, a different file and an incompatible structure.
func Check[T ef.File](t *testing.T, parse func([]byte) (T, error), id fs.FID, wire, other string) T {
	t.Helper()
	b := testutil.Hex(wire)
	v, err := parse(b)
	if err != nil {
		t.Fatalf("%s %X: %v", id, b, err)
	}
	clear(b)
	b = testutil.Hex(wire)
	testutil.Wire(t, v, b)
	spec := v.Format()
	if spec.FID != id {
		t.Fatalf("%s returned %s", id, spec.FID)
	}
	alt, err := parse(testutil.Hex(other))
	if err != nil {
		t.Fatalf("%s alternate %s: %v", id, other, err)
	}
	if len(ef.Diff(v, v)) > 0 || len(ef.Diff(v, alt)) == 0 || len(ef.Diff(alt, v)) == 0 {
		t.Fatalf("%s semantic diff failed", id)
	}
	geometry := func(size int) fcp.Template {
		x := fcp.Template{FID: id, FileDescriptor: fcp.FileDescriptor{Structure: fcp.Transparent}, FileSize: size}
		if spec.Record {
			x.Structure = fcp.LinearFixed
			x.RecordLength = size
			x.RecordCount = 2
			x.FileSize = 2 * size
		}
		return x
	}
	got, err := ef.MarshalFor(v, geometry(len(b)))
	if err != nil || !bytes.Equal(got, b) {
		t.Fatalf("%s FCP: %X %v", id, got, err)
	}
	bad := geometry(len(b))
	bad.FID = 0x1234
	if _, e := ef.MarshalFor(v, bad); e == nil {
		t.Fatal("different FID")
	}
	bad = geometry(len(b))
	bad.Structure = fcp.DF
	if _, e := ef.MarshalFor(v, bad); e == nil {
		t.Fatal("incompatible FCP")
	}
	if _, e := ef.MarshalFor(v, geometry(len(b)-1)); e == nil {
		t.Fatalf("%s shortened", id)
	}
	if spec.Unit == 0 {
		if _, e := ef.MarshalFor(v, geometry(len(b)+1)); e == nil {
			t.Fatalf("%s extended fixed EF", id)
		}
	} else {
		n := len(b) + spec.Unit
		padded, e := ef.MarshalFor(v, geometry(n))
		if e != nil || len(padded) != n {
			t.Fatalf("%s padding: %X %v", id, padded, e)
		}
		again, e := parse(padded)
		if e != nil || len(ef.Diff(v, again)) != 0 {
			t.Fatalf("%s padded %X: %v, diff %+v", id, padded, e, ef.Diff(v, again))
		}
		testutil.Wire(t, again, padded)
	}
	return v
}

// Fuzz verifies that every accepted encoding is stable after canonicalisation.
func Fuzz[T ef.File](f *testing.F, parse func([]byte) (T, error), seeds ...string) {
	f.Helper()
	f.Add([]byte{})
	f.Add([]byte{0xff})
	for _, s := range seeds {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		v, err := parse(b)
		if err != nil {
			return
		}
		raw, err := v.MarshalBinary()
		if err != nil {
			t.Fatalf("marshal accepted input: %v", err)
		}
		round, err := parse(raw)
		if err != nil {
			t.Fatalf("reparse %X: %v", raw, err)
		}
		if len(ef.Diff(v, round)) != 0 {
			t.Fatal("semantic drift")
		}
		testutil.Wire(t, round, raw)
	})
}

func Reject[T any](t *testing.T, parse func([]byte) (T, error), inputs ...string) {
	t.Helper()
	for _, s := range inputs {
		if _, err := parse(testutil.Hex(s)); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}

// Dispatch runs canonicalisation through the application-specific FID table.
func Dispatch(f *testing.F, decode func(fs.FID, []byte) (ef.File, error), seeds map[fs.FID]string) {
	f.Helper()
	for id, wire := range seeds {
		f.Add(uint16(id), testutil.Hex(wire))
	}
	f.Fuzz(func(t *testing.T, n uint16, b []byte) {
		id := fs.FID(n)
		v, err := decode(id, b)
		if err != nil {
			return
		}
		if v == nil || v.Format().FID != id {
			t.Fatal("incorrect dispatch", id)
		}
		wire, err := v.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		x, err := decode(id, wire)
		if err != nil || len(ef.Diff(v, x)) != 0 {
			t.Fatal("semantic drift", id, err)
		}
		testutil.Wire(t, x, wire)
	})
}
