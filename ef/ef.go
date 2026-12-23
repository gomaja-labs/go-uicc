// Package ef supplies common encoding, FCP sizing and semantic comparison
// for elementary files. A record codec represents one record at a time.
package ef

import (
	"bytes"
	"encoding"
	"errors"
	"fmt"
	"reflect"

	"github.com/gomaja-labs/go-uicc/fcp"
	"github.com/gomaja-labs/go-uicc/fs"
)

var (
	ErrInvalid = errors.New("ef: invalid contents")
	ErrFile    = errors.New("ef: incompatible file or structure")
)

// Format identifies the EF and its padding rules. Unit is the slot
// width in bytes, or zero when no padding is allowed.
type Format struct {
	FID    fs.FID
	Record bool
	Unit   int
	Fill   byte
}

func Transparent(id fs.FID, unit int) Format { return Format{FID: id, Unit: unit, Fill: 0xff} }
func Record(id fs.FID) Format                { return Format{FID: id, Record: true, Unit: 1, Fill: 0xff} }

// File is implemented by the UICC, USIM, ISIM and TELECOM codecs.
type File interface {
	encoding.BinaryMarshaler
	Format() Format
}

// A typed nil pointer in a File interface has no receiver for Format.
func missing(v File) bool {
	r := reflect.ValueOf(v)
	return !r.IsValid() || r.Kind() == reflect.Pointer && r.IsNil()
}

// MarshalFor validates the FCP before preparing an update. A missing
// FID is permitted for a caller-supplied geometry. The supported record
// EFs are linear fixed. No input is truncated.
func MarshalFor(v File, t fcp.Template) ([]byte, error) {
	if missing(v) {
		return nil, ErrFile
	}
	spec := v.Format()
	want := fcp.Transparent
	if spec.Record {
		want = fcp.LinearFixed
	}
	if t.FID != 0 && t.FID != spec.FID || t.Structure != want {
		return nil, ErrFile
	}
	n, err := t.ContentSize()
	if err != nil {
		return nil, err
	}
	if spec.Unit < 0 || spec.Unit > 0 && n%spec.Unit != 0 {
		return nil, fs.ErrSize
	}
	// Some codecs need the final size to place padding (right-aligned
	// records) or validate the padded contents (USIM service table).
	if sized, ok := v.(interface{ MarshalSize(int) ([]byte, error) }); ok {
		b, e := sized.MarshalSize(n)
		if e != nil {
			return nil, e
		}
		if len(b) != n {
			return nil, fs.ErrSize
		}
		return b, nil
	}
	b, err := v.MarshalBinary()
	if err != nil {
		return nil, err
	}
	if spec.Unit == 0 && n != len(b) {
		return nil, fs.ErrSize
	}
	return fs.Pad(b, n, spec.Fill)
}

// Pad restores a decoded file's original size. Size zero means a new,
// unpadded value. Fixed fields are sized by their individual codecs.
func Pad(data []byte, size int) ([]byte, error) {
	if size == 0 {
		size = len(data)
	}
	return fs.Pad(data, size, 0xff)
}

// Difference names a field whose meaning changed. Values may be sensitive.
type Difference struct {
	Field         string
	Before, After any
}

// Diff compares decoded fields in wire order, ignoring padding capacity
// and encoding choices. Codecs that normalise unused slots can expose
// their semantic content through Semantic() any.
func Diff(a, b File) []Difference {
	if missing(a) || missing(b) {
		if missing(a) && missing(b) {
			return nil
		}
		return []Difference{{"File", a, b}}
	}
	if a.Format().FID != b.Format().FID {
		return []Difference{{"FID", a.Format().FID, b.Format().FID}}
	}
	return differences(nil, "", reflect.Indirect(reflect.ValueOf(a)), reflect.Indirect(reflect.ValueOf(b)))
}

func differences(dst []Difference, path string, a, b reflect.Value) []Difference {
	if a.Type() == b.Type() {
		if a.Kind() != reflect.Pointer && a.Kind() != reflect.Interface {
			if x, ok := reflect.TypeAssert[interface{ Semantic() any }](a); ok {
				y, _ := reflect.TypeAssert[interface{ Semantic() any }](b)
				if reflect.DeepEqual(x.Semantic(), y.Semantic()) {
					return dst
				}
				if path == "" {
					path = "Value"
				}
				return append(dst, Difference{path, a.Interface(), b.Interface()})
			}
		}
		switch a.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !a.IsNil() && !b.IsNil() {
				return differences(dst, path, a.Elem(), b.Elem())
			}
		case reflect.Struct:
			for i := range a.NumField() {
				field := a.Type().Field(i)
				if !field.IsExported() || field.Tag.Get("diff") == "-" {
					continue
				}
				name := field.Name
				if path != "" {
					name = path + "." + name
				}
				dst = differences(dst, name, a.Field(i), b.Field(i))
			}
			return dst
		case reflect.Slice:
			if a.Type().Elem().Kind() == reflect.Uint8 {
				if bytes.Equal(a.Bytes(), b.Bytes()) {
					return dst
				}
			} else if a.Len() == b.Len() {
				for i := 0; i < a.Len(); i++ {
					dst = differences(dst, fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i))
				}
				return dst
			}
		}
	}
	if reflect.DeepEqual(a.Interface(), b.Interface()) {
		return dst
	}
	if path == "" {
		path = "Value"
	}
	return append(dst, Difference{path, a.Interface(), b.Interface()})
}
