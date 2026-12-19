// Package testutil contains test fixtures shared across wire codecs.
package testutil

import (
	"bytes"
	"encoding"
	"encoding/hex"
	"strings"
	"testing"
)

// Hex decodes a space-separated or contiguous test vector.
func Hex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

// Wire compares the encoding with an independently supplied byte string.
func Wire(t testing.TB, v encoding.BinaryMarshaler, want []byte) {
	t.Helper()
	got, err := v.MarshalBinary()
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("encoded %X, error %v, want %X", got, err, want)
	}
}
