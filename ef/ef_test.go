package ef

import (
	"bytes"
	"testing"

	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
)

type sample struct {
	Name string
	Size int `diff:"-"`
}

func (s sample) Format() Format                 { return Transparent(fs.EFACL, 2) }
func (s sample) MarshalBinary() ([]byte, error) { return []byte(s.Name), nil }
func TestMarshalFor(t *testing.T) {
	v := sample{"ab", 2}
	tpl := fcp.Template{FID: fs.EFACL, FileDescriptor: fcp.FileDescriptor{Structure: fcp.Transparent}, FileSize: 4}
	b, err := MarshalFor(v, tpl)
	if err != nil || !bytes.Equal(b, []byte{'a', 'b', 255, 255}) {
		t.Error(b, err)
	}
	for _, x := range []fcp.Template{{FileDescriptor: tpl.FileDescriptor, FileSize: 3}, {FID: fs.EFIMSI, FileDescriptor: tpl.FileDescriptor, FileSize: 4}, {FileDescriptor: fcp.FileDescriptor{Structure: fcp.DF}}} {
		if _, err := MarshalFor(v, x); err == nil {
			t.Error(x)
		}
	}
	if len(Diff(v, sample{"ab", 4})) != 0 {
		t.Error("padding is not semantic")
	}
	d := Diff(v, sample{"cd", 2})
	if len(d) != 1 || d[0].Field != "Name" || d[0].Before != "ab" || d[0].After != "cd" {
		t.Error(d)
	}
}

func TestServices(t *testing.T) {
	s := Services{0x81, 1}
	for _, n := range []int{-1, 0, 1, 2, 7, 8, 9, 10, 16, 17, int(^uint(0) >> 1)} {
		if s.Service(n) != (n == 1 || n == 8 || n == 9) {
			t.Fatal(n)
		}
	}
	if err := s.Set(0, true); err == nil {
		t.Error("service 0")
	}
	if err := s.Set(8, false); err != nil || s[0] != 1 {
		t.Error(s, err)
	}
	if err := s.Set(16, true); err != nil || s[1] != 0x81 {
		t.Error(s, err)
	}
}

func FuzzServices(f *testing.F) {
	f.Add([]byte{0x01, 0x80}, 16)
	f.Fuzz(func(t *testing.T, b []byte, n int) {
		s, err := ParseServices(b)
		if err != nil {
			return
		}
		was := s.Service(n)
		if err := s.Set(n, !was); err == nil {
			if s.Service(n) == was {
				t.Fatal("bit unchanged")
			}
			if err := s.Set(n, was); err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(b, s) {
			t.Fatal("service table changed")
		}
	})
}

func TestDiffInputForms(t *testing.T) {
	var p *sample
	if diff := Diff(p, nil); len(diff) > 0 {
		t.Fatal(diff)
	}
	v := sample{Name: "a"}
	if diff := Diff(&v, v); len(diff) != 0 {
		t.Fatal(diff)
	}
	if diff := Diff(v, p); len(diff) == 0 {
		t.Fatal("missing value")
	}
	if _, err := MarshalFor(p, fcp.Template{}); err == nil {
		t.Fatal("nil pointer")
	}
}

func TestRecordStructure(t *testing.T) {
	v := dummyRecord("aa")
	g := fcp.Template{FID: fs.EFDIR, FileDescriptor: fcp.FileDescriptor{Structure: fcp.Cyclic, RecordLength: 2, RecordCount: 1}, FileSize: 2}
	if _, err := MarshalFor(v, g); err == nil {
		t.Fatal("cyclic EF_DIR")
	}
}

type dummyRecord string

func (dummyRecord) Format() Format                   { return Record(fs.EFDIR) }
func (v dummyRecord) MarshalBinary() ([]byte, error) { return []byte(v), nil }
