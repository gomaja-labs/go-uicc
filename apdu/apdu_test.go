package apdu

import (
	"bytes"
	"errors"
	"testing"

	"github.com/gomaja-labs/go-uicc/aid"
	"github.com/gomaja-labs/go-uicc/fs"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

var cases = []struct {
	wire   string
	kind   Case
	lc, le int
}{
	{"00708001", Case1, 0, 0}, {"00C0000001", Case2S, 0, 1}, {"00C0000000", Case2S, 0, 256},
	{"00C00000000000", Case2E, 0, 65536}, {"00C00000000100", Case2E, 0, 256},
	{"00000000000001", Case2E, 0, 1},
	{"00D6000001FF", Case3S, 1, 0}, {"00D60000000001FF", Case3E, 1, 0},
	{"00A40004023F0000", Case4S, 2, 256}, {"00A400040000023F000000", Case4E, 2, 65536},
	{"00A400040000023F000001", Case4E, 2, 1},
}

func TestCases(t *testing.T) {
	for _, tc := range cases {
		b := testutil.Hex(tc.wire)
		c, err := ParseCommand(b)
		if err != nil || c.Case() != tc.kind || len(c.Data) != tc.lc || c.Le != tc.le {
			t.Errorf("%s: %+v %v", tc.wire, c, err)
			continue
		}
		clear(b)
		testutil.Wire(t, c, testutil.Hex(tc.wire))
	}
	for _, n := range []int{1, 255, 256, 65535} {
		for _, le := range []int{0, 1, 256, 257, 65536} {
			c := Command{INS: 1, Data: bytes.Repeat([]byte{0x5a}, n), Le: le}
			raw, err := c.MarshalBinary()
			if err != nil {
				t.Fatal(err)
			}
			got, err := ParseCommand(raw)
			if err != nil || got.Extended != (n > 255 || le > 256) || got.Le != le || !bytes.Equal(got.Data, c.Data) {
				t.Fatal(n, le, err)
			}
		}
	}
}

func TestMalformed(t *testing.T) {
	for _, s := range []string{"", "00", "000000", "000000000000", "0000000000000000", "000000000201020304", "00000000000002FF", "00000000000001FF00"} {
		if _, err := ParseCommand(testutil.Hex(s)); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	for _, c := range []Command{{Le: -1}, {Le: 65537}, {Data: make([]byte, 65536)}, {Extended: true}} {
		if _, err := c.MarshalBinary(); !errors.Is(err, ErrLength) {
			t.Error(c.Case(), err)
		}
	}
	for _, n := range []int{0, 1, 65539} {
		if _, err := ParseResponse(make([]byte, n)); err == nil {
			t.Error(n)
		}
	}
	if _, err := (Response{Data: make([]byte, 65537)}).MarshalBinary(); err == nil {
		t.Error("oversized response")
	}
}

func TestChannels(t *testing.T) {
	for _, base := range []byte{0, 0x80, 0x10, 0x08, 0x88} {
		for ch := range 20 {
			cla, err := EncodeCLA(base, ch)
			if err != nil || Channel(cla) != ch {
				t.Fatal(ch, cla, err)
			}
			want := base | byte(ch)
			if ch >= 4 {
				want = base&0x90 | 0x40 | byte(ch-4)
				if base&8 != 0 {
					want |= 32
				}
			}
			if cla != want {
				t.Errorf("%02X/%d = %02X want %02X", base, ch, cla, want)
			}
			c, err := (Command{CLA: cla}).WithChannel(0)
			if err != nil || c.CLA != base {
				t.Fatal(c, err)
			}
		}
	}
	for _, ch := range []int{-1, 20, 255} {
		if _, err := EncodeCLA(0, ch); err == nil {
			t.Error(ch)
		}
	}
	for _, base := range []byte{4, 12, 0xa0} {
		if _, err := EncodeCLA(base, 4); err == nil {
			t.Error(base)
		}
	}
}

func TestConstructors(t *testing.T) {
	assert := func(wire string) func(Command, error) {
		return func(c Command, e error) {
			t.Helper()
			if wire == "" {
				if e == nil {
					t.Errorf("unexpected valid %+v", c)
				}
				return
			}
			if e != nil {
				t.Fatal(wire, e)
			}
			testutil.Wire(t, c, testutil.Hex(wire))
		}
	}
	assert("00A40004023F0000")(SelectFile(fs.MF))
	assert("00A4040407A000000087100200")(SelectAID(aid.USIM))
	assert("00A40804047F106F5300")(SelectPath(fs.Path{fs.MF, fs.DFTelecom, fs.EFRMA}))
	assert("00A40804047FFF6F0700")(SelectPath(fs.Path{fs.ADF, fs.EFIMSI}))
	assert("00A40904026F0700")(SelectPath(fs.Path{fs.EFIMSI}))
	assert("00B07FFF00")(ReadBinary(32767, 256))
	assert("00B09EFF01")(ReadBinarySFI(30, 255, 1))
	data := []byte{1, 2}
	c, err := UpdateBinary(256, data)
	data[0] = 255
	assert("00D60100020102")(c, err)
	assert("00D681000101")(UpdateBinarySFI(1, 0, []byte{1}))
	assert("00B2010420")(ReadRecord(1, 32))
	assert("00DC010402FF02")(UpdateRecord(1, data))
	assert("00B200F210")(RecordRef{Mode: Next, SFI: 30}.Read(16))
	assert("00DC000302FF02")(RecordRef{Mode: Previous}.Update(data))
	assert("00C0000000")(GetResponse(256))
	testutil.Wire(t, Status(), testutil.Hex("80F2000000"))
	testutil.Wire(t, OpenChannel(), testutil.Hex("0070000001"))
	assert("00708013")(CloseChannel(19))
	bad := assert("")
	bad(SelectFile(0))
	bad(SelectAID(""))
	bad(SelectPath(nil))
	bad(SelectPath(fs.Path{fs.MF}))
	bad(ReadBinary(-1, 1))
	bad(ReadBinary(32768, 1))
	bad(ReadBinary(0, 0))
	bad(ReadBinarySFI(31, 1, 1))
	bad(UpdateBinary(0, nil))
	bad(UpdateBinarySFI(0, 0, data))
	bad(UpdateBinarySFI(1, 256, data))
	bad(ReadRecord(255, 1))
	bad(ReadRecord(1, 0))
	bad(UpdateRecord(1, nil))
	bad(RecordRef{Number: 1, Mode: Previous}.Read(1))
	bad(RecordRef{SFI: 31, Mode: Absolute}.Update(data))
	bad(RecordRef{}.Read(1))
	bad(GetResponse(0))
	bad(GetResponse(65537))
	bad(CloseChannel(0))
	bad(CloseChannel(20))
}

func TestResponse(t *testing.T) {
	b := testutil.Hex("01026100")
	r, err := ParseResponse(b)
	clear(b)
	if err != nil || r.SW != 0x6100 || r.SW.SW1() != 0x61 || r.SW.SW2() != 0 || !r.SW.MoreData() || r.SW.Length() != 256 {
		t.Fatal(r, err)
	}
	testutil.Wire(t, r, testutil.Hex("01026100"))
	for sw, kind := range map[StatusWord]Category{0x9000: Normal, 0x6103: ResponseAvailable, 0x6c04: CorrectLength, 0x9111: Proactive, 0x9E02: DownloadError, 0x9f10: ResponseAvailable, 0x9300: Busy, 0x6282: Warning, 0x63c2: Warning, 0x6a82: WrongParameters, 0x6982: NotAllowed, 0x6f00: Failure} {
		if sw.Category() != kind || sw.String() == "" || sw.Success() != (sw == 0x9000 || sw == 0x9111) {
			t.Error(sw, kind)
		}
	}
	if n, ok := StatusWord(0x63c2).Retries(); !ok || n != 2 {
		t.Fatal(n, ok)
	}
	if _, ok := SWSuccess.Retries(); ok {
		t.Fatal("not a counter")
	}
}

func FuzzCommand(f *testing.F) {
	for _, tc := range cases {
		f.Add(testutil.Hex(tc.wire))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if c, err := ParseCommand(b); err == nil {
			testutil.Wire(t, c, b)
		}
	})
}

func FuzzResponse(f *testing.F) {
	f.Add([]byte{0x90, 0})
	f.Add([]byte{1})
	f.Fuzz(func(t *testing.T, b []byte) {
		if r, err := ParseResponse(b); err == nil {
			testutil.Wire(t, r, b)
		}
	})
}

// ETSI TS 102 221 V18.4.0 tables 10.7 and 11.33. SW2 is transfer
// information, never a GET RESPONSE or FETCH length.
func TestTransferStatus(t *testing.T) {
	for i := range 256 {
		s := StatusWord(0x9200 + i)
		if s.Category() != Normal || !s.Success() || s.Length() != 0 || s.MoreData() {
			t.Fatalf("unexpected transfer status %v", s)
		}
	}
	for _, s := range []StatusWord{0x9001, 0x9300, 0x63c1, 0x63cf} {
		if s.Success() {
			t.Errorf("unconditional success for %v", s)
		}
	}
}

func TestUICCShortLengths(t *testing.T) {
	ref := RecordRef{Mode: Absolute, SFI: 1, Number: 1}
	for name, build := range map[string]func(int) (Command, error){
		"read":         func(n int) (Command, error) { return ReadBinary(0, n) },
		"read SFI":     func(n int) (Command, error) { return ReadBinarySFI(1, 0, n) },
		"record":       ref.Read,
		"get response": GetResponse,
	} {
		for _, n := range []int{-1, 0, 1, 255, 256, 257, MaxLe} {
			c, err := build(n)
			if n < 1 || n > 256 {
				if !errors.Is(err, ErrLength) {
					t.Errorf("%s Le=%d: %v", name, n, err)
				}
			} else if err != nil || c.Le != n || c.Case() != Case2S {
				t.Errorf("%s Le=%d: %+v %v", name, n, c, err)
			}
		}
	}
	for name, build := range map[string]func([]byte) (Command, error){
		"update":     func(b []byte) (Command, error) { return UpdateBinary(0, b) },
		"update SFI": func(b []byte) (Command, error) { return UpdateBinarySFI(1, 0, b) },
		"record":     ref.Update,
	} {
		for _, n := range []int{0, 1, 254, 255, 256, MaxLc} {
			c, err := build(make([]byte, n))
			if n == 0 || n > 255 {
				if !errors.Is(err, ErrLength) {
					t.Errorf("%s Lc=%d: %v", name, n, err)
				}
			} else if err != nil || len(c.Data) != n || c.Case() != Case3S {
				t.Errorf("%s Lc=%d: %v %v", name, n, c.Case(), err)
			}
		}
	}
	testutil.Wire(t, Command{INS: INSReadBinary, Le: 257}, testutil.Hex("00B00000000101"))
	testutil.Wire(t, Command{INS: INSUpdateBinary, Data: make([]byte, 256)}, append(testutil.Hex("00D60000000100"), make([]byte, 256)...))
}

func TestContinuationWarnings(t *testing.T) {
	for _, s := range []StatusWord{0x62f1, 0x62f2, 0x62f3} {
		if !s.MoreData() || s.Length() != 0 || s.Category() != Warning || s.Success() {
			t.Errorf("%v: more=%v length=%d", s, s.MoreData(), s.Length())
		}
	}
	for _, s := range []StatusWord{0x62f0, 0x62f4, 0x63f1, 0x63f2, SWEndOfFile} {
		if s.MoreData() || s.Length() != 0 {
			t.Error(s)
		}
	}
	for _, s := range []StatusWord{0x61f1, 0x9ef1, 0x9ff1} {
		if !s.MoreData() || s.Length() != 241 {
			t.Error(s)
		}
	}
}

func TestSelectPathShortLc(t *testing.T) {
	path := make(fs.Path, 128)
	for i := range path {
		path[i] = fs.FID(i + 1)
	}
	if _, err := SelectPath(path); !errors.Is(err, ErrLength) {
		t.Fatal(err)
	}
	path[0] = fs.MF
	if c, err := SelectPath(path); err != nil || c.Case() != Case4S || len(c.Data) != 254 {
		t.Fatal(c, err)
	}
}

// Exercise both framing directions independently of the decoders' acceptance
// filters, including the zero length sentinels in ISO/IEC 7816-4:2020 §5.2.
func FuzzAPDUExchange(f *testing.F) {
	for _, n := range []int{0, 1, 255, 256, 257, MaxLc, MaxLc + 1} {
		f.Add(make([]byte, n), n+1, false, uint16(0x9100))
	}
	f.Add([]byte{1, 2}, 0, true, uint16(0x6100))
	f.Fuzz(func(t *testing.T, data []byte, le int, extended bool, sw uint16) {
		c := Command{CLA: 0x4f, INS: 0xA4, Data: data, Le: le, Extended: extended}
		b, err := c.MarshalBinary()
		valid := len(data) <= MaxLc && le >= 0 && le <= MaxLe && (!extended || len(data) != 0 || le != 0)
		if (err == nil) != valid {
			t.Fatalf("Lc=%d Le=%d extended=%v: %v", len(data), le, extended, err)
		}
		if valid {
			got, err := ParseCommand(b)
			clear(b)
			if err != nil || got.CLA != c.CLA || got.INS != c.INS || got.Le != le || got.Extended != (extended || le > 256 || len(data) > 255) || !bytes.Equal(got.Data, data) {
				t.Fatal("command framing or ownership", err)
			}
		}
		if len(data) > MaxLe {
			return
		}
		r := Response{Data: data, SW: StatusWord(sw)}
		wire, err := r.MarshalBinary()
		if err != nil || len(wire) != len(data)+2 || wire[len(data)] != byte(sw>>8) || wire[len(data)+1] != byte(sw) {
			t.Fatal("response framing", err)
		}
		got, err := ParseResponse(wire)
		clear(wire)
		if err != nil || got.SW != r.SW || !bytes.Equal(got.Data, data) {
			t.Fatal("response ownership", err)
		}
	})
}
