package at

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"github.com/gomaja-labs/go-uicc/apdu"
)

const maxLine = 2*(apdu.MaxLc+9) + 64

var ErrResponse = errors.New("at: malformed or unexpected response")

func trim(s string) string { return strings.Trim(s, " \t") }
func payload(line, prefix string) (string, bool) {
	if len(line) > maxLine {
		return "", false
	}
	body, ok := strings.CutPrefix(trim(line), prefix)
	return trim(body), ok
}

func decimal(s string, digits int, bits int) (int, bool) {
	s = trim(s)
	if len(s) == 0 || len(s) > digits {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, bits)
	return int(n), err == nil
}

// Hexadecimal response strings are quoted on some modems. Only a
// complete pair of quotes is removed. No whitespace inside a value.
func characters(s string) string {
	s = trim(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	return s
}

func parseAPDU(line, prefix string) (apdu.Response, error) {
	body, ok := payload(line, prefix)
	if !ok {
		return apdu.Response{}, ErrResponse
	}
	length, raw, ok := strings.Cut(body, ",")
	if !ok {
		return apdu.Response{}, ErrResponse
	}
	n, ok := decimal(length, 6, 18)
	raw = characters(raw)
	if !ok || n != len(raw) || n < 4 || n > 2*(apdu.MaxLe+2) || n%2 != 0 {
		return apdu.Response{}, ErrResponse
	}
	b, err := hex.DecodeString(raw)
	if err != nil {
		return apdu.Response{}, ErrResponse
	}
	// DecodeString already owns the bytes. Exclude SW1/SW2 from the
	// capacity too, so extending Data cannot expose the trailer.
	end := len(b) - 2
	return apdu.Response{Data: b[:end:end], SW: apdu.StatusWord(binary.BigEndian.Uint16(b[end:]))}, nil
}

// ParseCSIM validates the hexadecimal character count and both status
// bytes in a single +CSIM result line (3GPP TS 27.007 V19.6.0 §8.17).
func ParseCSIM(line string) (apdu.Response, error) { return parseAPDU(line, "+CSIM:") }

// ParseCGLA validates a +CGLA result line (§8.43).
func ParseCGLA(line string) (apdu.Response, error) { return parseAPDU(line, "+CGLA:") }

// ParseCRSM decodes decimal SW1 and SW2 and optional hexadecimal data
// (§8.18). A card error remains a response even if the modem reported OK.
func ParseCRSM(line string) (apdu.Response, error) {
	body, ok := payload(line, "+CRSM:")
	if !ok {
		return apdu.Response{}, ErrResponse
	}
	first, rest, ok := strings.Cut(body, ",")
	if !ok {
		return apdu.Response{}, ErrResponse
	}
	second, raw, present := strings.Cut(rest, ",")
	sw1, ok1 := decimal(first, 3, 8)
	sw2, ok2 := decimal(second, 3, 8)
	if !ok1 || !ok2 {
		return apdu.Response{}, ErrResponse
	}
	r := apdu.Response{SW: apdu.StatusWord(sw1<<8 | sw2)}
	if present {
		if trim(raw) == "" {
			return apdu.Response{}, ErrResponse
		}
		raw = characters(raw)
		if len(raw) > 2*apdu.MaxLe || len(raw)%2 != 0 {
			return apdu.Response{}, ErrResponse
		}
		b, err := hex.DecodeString(raw)
		if err != nil {
			return apdu.Response{}, ErrResponse
		}
		r.Data = b
	}
	return r, nil
}

// ParseCCHO accepts a positive 31-bit session ID, with or without the
// optional +CCHO prefix used by some modems (§8.45).
func ParseCCHO(line string) (int, error) {
	if len(line) > maxLine {
		return 0, ErrResponse
	}
	body, _ := payload(line, "+CCHO:")
	id, ok := decimal(body, 10, 31)
	if !ok || id == 0 {
		return 0, ErrResponse
	}
	return id, nil
}

// ParseCCHC checks the information line in 3GPP TS 27.007 V19.6.0
// §8.46 table 106. A modem that only returns OK supplies an empty line
// through Commander.
func ParseCCHC(line string) error {
	if len(line) > maxLine || trim(line) != "" && trim(line) != "+CCHC" {
		return ErrResponse
	}
	return nil
}
