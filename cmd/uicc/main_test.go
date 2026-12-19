package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestInspect(t *testing.T) {
	for _, tc := range []struct {
		args string
		want []string
	}{
		{"apdu 00B0000000", []string{"\"case\": \"2S\"", "\"le\": 256", "\"channel\": 0"}},
		{"response A19000", []string{"\"sw\": \"9000\"", "\"data\": \"A1\""}},
		{"response 9210", []string{"\"category\": \"normal\"", "9210 (normal)"}},
		{"response 6C00", []string{"\"length\": 256"}},
		{"response 63C1", []string{"\"retries\": 1"}},
		{"aid A0000000871002", []string{"\"rid\": \"A000000087\"", "\"pix\": \"1002\""}},
		{"tar B00000", []string{"UICC RFM"}},
		{"atr 3B9795801F428031A073BE211537", []string{"8031A073BE2115", "protocols", "BE2115"}},
		{"bertlv E1068001FF8001AB", []string{"children", "\"value\": \"FF\"", "\"value\": \"AB\""}},
		{"ctlv 82028381", []string{"\"tag\": \"02\"", "\"required\": true", "8381"}},
		{"envelope D10E8202838106039121F38B030001FF", []string{"\"tag\": \"D1\"", "\"tpdu\": \"0001FF\""}},
		{"envelope D70C82028281A40108A503214365", []string{"12h34m56s"}},
		{"proactive D009810301010482028182", []string{"\"Qualifier\": 4", "\"Number\": 1"}},
		{"terminal-response 810301010482028281830100", []string{"\"result\": 0"}},
		{"fcp 62178202412183022FE28A01058B032F06018002000A880110", []string{"\"fid\": \"2FE2\"", "\"size\": 10", "\"sfi\": 2", "transparent"}},
		{"ef usim 6FE8 8001018501FFFF", []string{"\"tag\": \"80\"", "\"value\": \"01\"", "\"tag\": \"85\"", "\"value\": \"FF\""}},
		{"ef usim 6FAD 8000000200AB", []string{"\"Extension\": \"00AB\""}},
		{"ef usim 4F0E 800B00032102010004E0FF00FFFF", []string{"\"Value\": \"00FF\""}},
		{"ef usim 6f31 05", []string{"\"minutes\": 30"}},
		{"ef 6f46 0147534D411154455354FFFFFFFFFFFFFF", []string{"GSMA_TEST", "\"fid\": \"6F46\""}},
		{"ef usim 6F38 9EFFBF1DFFBE0083410310010400007E", []string{"\"smsPP\": true", "enabled"}},
		{"ef usim 6fe3 0BF6FFFFFFFFFFFFFFFFFFFF02F810FFFE01", []string{"not updated", "208", "01"}},
		{"ef usim 6F07 080910101032547698", []string{"Digits"}},
		{"ef isim 6F07 01", []string{"enabled", "isim"}},
		{"ef uicc 2F05 656E6672", []string{"en", "fr"}},
		{"ef telecom 6F53 0981030101048202818200ABFF", []string{"010104"}},
	} {
		t.Run(tc.args, func(t *testing.T) {
			var out bytes.Buffer
			if err := run(strings.Fields(tc.args), nil, &out); err != nil {
				t.Fatal(err)
			}
			if !json.Valid(out.Bytes()) {
				t.Fatal(out.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("missing %s in %s", want, out.String())
				}
			}
		})
	}
}

func TestUsageAndStdin(t *testing.T) {
	var buf bytes.Buffer
	if err := run([]string{"--help"}, nil, &buf); err != nil || !strings.Contains(buf.String(), "uicc ef") {
		t.Error(buf.String(), err)
	}
	buf.Reset()
	if err := run([]string{"apdu", "-"}, strings.NewReader("00 B0\n00\t00 00\r\n"), &buf); err != nil || !strings.Contains(buf.String(), "00B0000000") {
		t.Error(buf.String(), err)
	}
	for _, args := range []string{"", "x 12", "ef 6F07 FF", "ef usim GGGG FF", "ef telecom 6FAD 00000002", "ef 6F31 123", "ef usim 6F31 00 01", "ef unknown 6F31 05", "ef 6F31", "ef usim 4F06 FF", "ef usim 6F31 FFFF", "apdu ff", "apdu 0x9000", "response 0A", "ctlv -", "envelope D100", "fcp 1000", "atr 3B", "proactive D000", "bertlv E1800000", "terminal-response 0000", "aid 00", "tar 01"} {
		buf.Reset()
		if err := run(strings.Fields(args), strings.NewReader(""), &buf); err == nil || buf.Len() != 0 {
			t.Errorf("%q, %v, %q", args, err, buf.String())
		}
	}
	if err := run([]string{"ef", "6F38", "-"}, strings.NewReader(strings.Repeat("FF", maxBytes+1)), io.Discard); err == nil {
		t.Fatal("oversized input")
	}
}

func FuzzInspect(f *testing.F) {
	kinds := []string{"apdu", "response", "atr", "aid", "tar", "proactive", "terminal-response", "envelope", "ctlv", "bertlv", "fcp", "ef"}
	f.Add(byte(0), uint16(0), []byte{0, 0xb0, 0, 0, 0})
	f.Add(byte(11), uint16(0x6f31), []byte{5})
	f.Add(byte(9), uint16(0), []byte{0x80, 1, 1})
	f.Fuzz(func(t *testing.T, which byte, id uint16, b []byte) {
		if len(b) > 4096 {
			return
		}
		kind := kinds[int(which)%len(kinds)]
		args := []string{kind}
		if kind == "ef" {
			args = append(args, fmt.Sprintf("%04X", id))
		}
		args = append(args, fmt.Sprintf("%x", b))
		var out bytes.Buffer
		err := run(args, nil, &out)
		if err == nil && !json.Valid(out.Bytes()) || err != nil && out.Len() != 0 {
			t.Fatal("partial output")
		}
	})
}

func FuzzReadHex(f *testing.F) {
	for _, s := range []string{"90 00\n", "\t00 ab\r", "00\u00a000", "0x01", "0A\x00", "-", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		raw, err := readHex("-", strings.NewReader(s))
		if s != "-" {
			direct, directErr := readHex(s, nil)
			if (directErr == nil) != (err == nil) || !bytes.Equal(raw, direct) {
				t.Fatal("input mode mismatch")
			}
		}
		if err == nil {
			clean := strings.NewReplacer(" ", "", "\n", "", "\t", "", "\r", "").Replace(s)
			if len(raw) == 0 || len(raw) > maxBytes || !strings.EqualFold(clean, hexString(raw)) {
				t.Fatal("invalid hex accepted")
			}
		}
	})
}

func TestJSONFileList(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"proactive", "D0128103010101820281821207013F007FFF6F07"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	var got struct{ Value struct{ Files []string } }
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || len(got.Value.Files) != 1 || got.Value.Files[0] != "3F00/7FFF/6F07" {
		t.Fatal(out.String(), err)
	}
	if !strings.Contains(out.String(), "3F00\\/7FFF\\/6F07") {
		t.Fatal("unescaped solidus", out.String())
	}
}
