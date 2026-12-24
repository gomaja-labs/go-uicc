// Package apdu implements ISO/IEC 7816-4:2020 §§5.2–5.6 command and
// response APDUs, and UICC commands from ETSI TS 102 221 V18.4.0.
package apdu

import (
	"bytes"
	"encoding/binary"
	"errors"
)

const (
	MaxLc = 65535
	MaxLe = 65536
)

var (
	ErrLength     = errors.New("apdu: invalid length")
	ErrChannel    = errors.New("apdu: invalid channel or incompatible CLA")
	ErrParameters = errors.New("apdu: invalid command parameters")
)

// Case identifies the presence and encoding of Lc and Le (§5.2).
type Case string

const (
	Case1  Case = "1"
	Case2S Case = "2S"
	Case2E Case = "2E"
	Case3S Case = "3S"
	Case3E Case = "3E"
	Case4S Case = "4S"
	Case4E Case = "4E"
)

// Command holds the four header octets and optional data and expected
// length (ISO/IEC 7816-4:2020 §5.2). Lc is derived from Data.
type Command struct {
	CLA, INS, P1, P2 byte
	Data             []byte
	// Le is the actual number of expected bytes. Zero means absent.
	Le int
	// Extended forces the extended encoding even for small payloads.
	// MarshalBinary automatically extends when Lc > 255 or Le > 256.
	Extended bool
}

func (c Command) extended() bool { return c.Extended || len(c.Data) > 255 || c.Le > 256 }

// Case returns the empty string for invalid lengths.
func (c Command) Case() Case {
	if len(c.Data) > MaxLc || c.Le < 0 || c.Le > MaxLe {
		return ""
	}
	if len(c.Data) == 0 && c.Le == 0 {
		if c.Extended {
			return ""
		}
		return Case1
	}
	if c.extended() {
		if len(c.Data) == 0 {
			return Case2E
		}
		if c.Le == 0 {
			return Case3E
		}
		return Case4E
	}
	if len(c.Data) == 0 {
		return Case2S
	}
	if c.Le == 0 {
		return Case3S
	}
	return Case4S
}

func (c Command) MarshalBinary() ([]byte, error) {
	if c.Case() == "" {
		return nil, ErrLength
	}
	// Case 4 needs at most six header/length octets in short form.
	overhead := 6
	if c.extended() {
		overhead = 9
	}
	b := make([]byte, 0, len(c.Data)+overhead)
	b = append(b, c.CLA, c.INS, c.P1, c.P2)
	ext := c.extended()
	if ext {
		b = append(b, 0)
	}
	if len(c.Data) > 0 {
		if ext {
			b = binary.BigEndian.AppendUint16(b, uint16(len(c.Data)))
		} else {
			b = append(b, byte(len(c.Data)))
		}
		b = append(b, c.Data...)
	}
	if c.Le > 0 {
		if ext {
			b = binary.BigEndian.AppendUint16(b, uint16(c.Le))
		} else {
			b = append(b, byte(c.Le))
		}
	}
	return b, nil
}

// ParseCommand requires one complete APDU and retains the original length form.
func ParseCommand(b []byte) (Command, error) {
	if len(b) < 4 || len(b) > MaxLc+9 {
		return Command{}, ErrLength
	}
	c := Command{CLA: b[0], INS: b[1], P1: b[2], P2: b[3]}
	b = b[4:]
	if len(b) == 0 {
		return c, nil
	}
	width := 1
	if b[0] == 0 && len(b) > 1 {
		if len(b) < 3 {
			return Command{}, ErrLength
		}
		c.Extended = true
		width = 2
		b = b[1:]
	}
	if len(b) > width {
		n := int(b[0])
		if width == 2 {
			n = int(binary.BigEndian.Uint16(b))
		}
		b = b[width:]
		if n == 0 || len(b) != n && len(b) != n+width {
			return Command{}, ErrLength
		}
		c.Data = bytes.Clone(b[:n])
		b = b[n:]
	}
	if len(b) == 1 {
		c.Le = shortLength(b[0])
	}
	if len(b) == 2 {
		c.Le = int(binary.BigEndian.Uint16(b))
		if c.Le == 0 {
			c.Le = MaxLe
		}
	}
	return c, nil
}

func shortLength(b byte) int {
	if b == 0 {
		return 256
	}
	return int(b)
}

// Response pairs the returned data with the two status octets (ISO/IEC
// 7816-4:2020 §§5.2, 5.6).
type Response struct {
	Data []byte
	SW   StatusWord
}

// ParseResponse reads one complete response, including a mandatory status
// word. It preserves unknown status values.
func ParseResponse(b []byte) (Response, error) {
	if len(b) < 2 || len(b) > MaxLe+2 {
		return Response{}, ErrLength
	}
	n := len(b) - 2
	return Response{Data: bytes.Clone(b[:n]), SW: StatusWord(binary.BigEndian.Uint16(b[n:]))}, nil
}

func (r Response) MarshalBinary() ([]byte, error) {
	if len(r.Data) > MaxLe {
		return nil, ErrLength
	}
	b := make([]byte, len(r.Data)+2)
	copy(b, r.Data)
	binary.BigEndian.PutUint16(b[len(r.Data):], uint16(r.SW))
	return b, nil
}

// Channel decodes the first and further class-byte codings (ISO/IEC
// 7816-4:2020 §5.4.1 and TS 102 221 V18.4.0 tables 10.3 and 10.4a).
func Channel(cla byte) int {
	if cla&0x40 == 0 {
		return int(cla & 3)
	}
	return int(cla&15) + 4
}

// EncodeCLA changes only channel semantics. It refuses to translate
// proprietary or authenticated-header SM to a coding that cannot express it.
func EncodeCLA(cla byte, ch int) (byte, error) {
	if ch < 0 || ch > 19 {
		return 0, ErrChannel
	}
	if ch < 4 {
		if cla&0x40 == 0 {
			return cla&0xfc | byte(ch), nil
		}
		return cla&0x90 | (cla&0x20)>>2 | byte(ch), nil
	}
	if cla&0x40 != 0 {
		return cla&0xf0 | byte(ch-4), nil
	}
	if cla&0x24 != 0 {
		return 0, ErrChannel
	}
	return cla&0x90 | 0x40 | (cla&8)<<2 | byte(ch-4), nil
}

// WithChannel returns a copy scoped to channel 0–19. It leaves the original
// command unchanged and shares its data.
func (c Command) WithChannel(ch int) (Command, error) {
	cla, err := EncodeCLA(c.CLA, ch)
	if err != nil {
		return Command{}, err
	}
	c.CLA = cla
	return c, nil
}
