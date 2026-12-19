// Command uicc inspects one complete hexadecimal value and emits JSON.
// It never connects to a modem or opens a card reader.
package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/gomaja-labs/go-uicc/apdu"
	"github.com/gomaja-labs/go-uicc/fs"
)

const usage = "uicc <apdu|response|atr|aid|tar|fcp|bertlv|ctlv|envelope|proactive|terminal-response> HEX\n" +
	"uicc ef [uicc|usim|isim|telecom] FID HEX\n" +
	"Use - for HEX to read standard input. Supply a four-digit hexadecimal FID.\n" +
	"FID 6F07 requires an explicit application.\n"
const maxBytes = apdu.MaxLc + 9

var errUsage = errors.New("invalid arguments")

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		logger := log.New(os.Stderr, "uicc: ", 0)
		logger.Print(err)
		if errors.Is(err, errUsage) {
			logger.Print(usage)
		}
		os.Exit(1)
	}
}

func readHex(s string, in io.Reader) ([]byte, error) {
	const limit = maxBytes * 4
	if s == "-" {
		if in == nil {
			return nil, io.ErrUnexpectedEOF
		}
		b, err := io.ReadAll(io.LimitReader(in, limit+1))
		if err != nil {
			return nil, err
		}
		s = string(b)
	}
	if len(s) > limit {
		return nil, apdu.ErrLength
	}
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		}
		return r
	}, s)
	if len(s) == 0 || len(s) > 2*maxBytes {
		return nil, apdu.ErrLength
	}
	return hex.DecodeString(s)
}

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := io.WriteString(out, usage)
		return err
	}
	if len(args) < 2 {
		return errUsage
	}
	kind := strings.ToLower(args[0])
	if kind == "ef" && len(args) != 3 && len(args) != 4 || kind != "ef" && len(args) != 2 {
		return errUsage
	}
	b, err := readHex(args[len(args)-1], in)
	if err != nil {
		return err
	}
	var value any
	if kind == "ef" {
		var scope string
		if len(args) == 4 {
			scope = strings.ToLower(args[1])
		}
		fid := args[len(args)-2]
		if len(fid) != 4 {
			return fs.ErrPath
		}
		id, e := hex.DecodeString(fid)
		if e != nil {
			return e
		}
		value, err = fileValue(scope, fs.FID(id[0])<<8|fs.FID(id[1]), b)
	} else {
		value, err = inspect(kind, b)
	}
	if err != nil {
		return err
	}
	doc, err := json.MarshalIndent(fields{"kind": kind, "hex": hexString(b), "value": value}, "", "  ")
	if err != nil {
		return err
	}
	// RFC 8259 §7, verified erratum 5318. Emit an escaped solidus in
	// paths and text. A slash can occur only inside a JSON string.
	doc = bytes.ReplaceAll(doc, []byte("/"), []byte("\\/"))
	_, err = out.Write(append(doc, '\n'))
	return err
}

func hexString(b []byte) string { return fmt.Sprintf("%X", b) }

type fields map[string]any
