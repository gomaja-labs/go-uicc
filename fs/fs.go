// Package fs defines UICC file addressing (ETSI TS 102 221 V18.4.0
// §§8.3–8.6) and checked, non-truncating EF padding.
package fs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// FID is a two-octet file identifier scoped to a directory.
type FID uint16

// SFI is a short file identifier in the range 1–30.
type SFI byte

// Path is an ordered sequence of FIDs. An explicit MF or active ADF at the
// start denotes an absolute path.
type Path []FID

// Reserved directories and MF files, TS 102 221 V18.4.0 §§8.6, 13.1–4.
const (
	MF        FID = 0x3F00
	ADF       FID = 0x7FFF // active application on the addressed logical channel
	DFTelecom FID = 0x7F10
	DFGSM     FID = 0x7F20
	EFICCID   FID = 0x2FE2
	EFDIR     FID = 0x2F00
	EFPL      FID = 0x2F05
	EFARR     FID = 0x2F06
	EFRMA     FID = 0x6F53 // DF_TELECOM, ETSI TS 102 222 V17.1.0 §7.2
)

// ADF_USIM and DF_5GS, 3GPP TS 31.102 V19.6.0 §§4.2, 4.4.11, 4.7.
// FIDs are relative to a directory. For example EF_IMSI and EF_IST
// share an identifier but belong to different applications.
const (
	EFIMSI        FID = 0x6F07
	EFAD          FID = 0x6FAD
	EFUST         FID = 0x6F38
	EFEST         FID = 0x6F56
	EFHPPLMN      FID = 0x6F31
	EFPLMNwAcT    FID = 0x6F60
	EFOPLMNwAcT   FID = 0x6F61
	EFHPLMNwAcT   FID = 0x6F62
	EFFPLMN       FID = 0x6F7B
	EFEHPLMN      FID = 0x6FD9
	EFEHPLMNPI    FID = 0x6FDB
	EFLRPLMNSI    FID = 0x6FDC
	EFSPN         FID = 0x6F46
	EFPNN         FID = 0x6FC5
	EFOPL         FID = 0x6FC6
	EFMSISDN      FID = 0x6F40
	EFSMSP        FID = 0x6F42
	EFACL         FID = 0x6F57
	EFNASCONFIG   FID = 0x6FE8
	EFLOCI        FID = 0x6F7E
	EFPSLOCI      FID = 0x6F73
	EFEPSLOCI     FID = 0x6FE3
	DF5GS         FID = 0x5FC0
	EF5GS3GPPLOCI FID = 0x4F01
	EFUACAIC      FID = 0x4F06 // §4.4.11.7
	EFSORCMCI     FID = 0x4F0E // §4.4.11.15
)

// ADF_ISIM, 3GPP TS 31.103 V19.1.0 §§4.2.2–4, 4.2.7–8.
const (
	EFIMPI   FID = 0x6F02
	EFDOMAIN FID = 0x6F03
	EFIMPU   FID = 0x6F04
	EFIST    FID = 0x6F07
	EFPCSCF  FID = 0x6F09
)

func (id FID) String() string { return fmt.Sprintf("%04X", uint16(id)) }
func (id FID) Valid() bool    { return id != 0 && id != 0xffff && id != 0x3fff }
func (s SFI) Valid() bool     { return s >= 1 && s <= 30 }
func (p Path) String() string {
	parts := make([]string, len(p))
	for i, id := range p {
		parts[i] = id.String()
	}
	return strings.Join(parts, "/")
}

var ErrPath = errors.New("fs: invalid path")

// ParsePath accepts a relative path or an explicit MF/ADF root.
func ParsePath(b []byte) (Path, error) {
	if len(b) == 0 || len(b)%2 != 0 || len(b) > 65534 {
		return nil, ErrPath
	}
	p := make(Path, len(b)/2)
	for i := range p {
		p[i] = FID(binary.BigEndian.Uint16(b[2*i:]))
	}
	if !p.Valid() {
		return nil, ErrPath
	}
	return p, nil
}

func (p Path) Valid() bool {
	if len(p) == 0 || len(p) > 32767 {
		return false
	}
	for i, id := range p {
		if !id.Valid() || i > 0 && (id == MF || id == ADF && (i != 1 || p[0] != MF)) {
			return false
		}
	}
	return true
}

func (p Path) MarshalBinary() ([]byte, error) {
	if !p.Valid() {
		return nil, ErrPath
	}
	b := make([]byte, 0, len(p)*2)
	for _, id := range p {
		b = binary.BigEndian.AppendUint16(b, uint16(id))
	}
	return b, nil
}

// MaxFileSize bounds allocation when a file size comes from a card.
const MaxFileSize = 16 << 20

var ErrSize = errors.New("fs: invalid size or data too long")

// Pad returns an independent copy extended with fill up to size. It refuses
// to shorten the input or exceed MaxFileSize.
func Pad(data []byte, size int, fill byte) ([]byte, error) {
	if size < len(data) || size > MaxFileSize {
		return nil, ErrSize
	}
	out := bytes.Repeat([]byte{fill}, size)
	copy(out, data)
	return out, nil
}

// Layout is implemented by fcp.Template. One operation targets one
// record of a record EF or the entire contents of a transparent EF.
type Layout interface{ ContentSize() (int, error) }

// PadFor pads to one unit of file I/O using the supplied layout.
func PadFor(data []byte, file Layout, fill byte) ([]byte, error) {
	// A nil *fcp.Template also satisfies Layout through its value method.
	v := reflect.ValueOf(file)
	if !v.IsValid() || v.Kind() == reflect.Pointer && v.IsNil() {
		return nil, ErrSize
	}
	size, err := file.ContentSize()
	if err != nil {
		return nil, err
	}
	return Pad(data, size, fill)
}
