package cat

import (
	"net/netip"
	"reflect"
	"testing"

	"github.com/gomaja-labs/go-uicc/ctlv"
	"github.com/gomaja-labs/go-uicc/internal/testutil"
)

func TestOpenChannelAddresses(t *testing.T) {
	// TS 102 223 V19.0.0 §§6.6.27, 8.58. Both a dynamically
	// allocated local address and a destination use tag 3E.
	ipv6 := netip.MustParseAddr("2001:db8::1")
	ipv4 := netip.MustParseAddr("192.0.2.10")
	for _, o := range []OpenOptions{
		{Bearer: []byte{3}, BufferSize: 2048, Local: &netip.Addr{}, Destination: ipv6, Protocol: UDPRemote, Port: 123, NetworkAccessName: []byte{3, 'i', 'm', 's'}},
		{Bearer: []byte{3}, BufferSize: 512, Local: &ipv6, Protocol: TCPRemote, Port: 8443, Destination: ipv4},
		{Bearer: []byte{3}, BufferSize: 256, Local: &ipv4},
		{BufferSize: 512, Protocol: TCPServer, Port: 1234},
		{BufferSize: 1024, Protocol: TCPLocal, Port: 1234, Qualifier: 1},
		{BufferSize: 65535, Protocol: UDPLocal, Port: 1234},
		{BufferSize: 512, Protocol: Direct},
	} {
		p, err := OpenChannel(1, o)
		if err != nil {
			t.Fatalf("%+v: %v", o, err)
		}
		b, err := p.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		if o.Protocol == UDPRemote {
			testutil.Wire(t, p, testutil.Hex("D030 8103014000 82028182 B50103 B9020800 C70403696D73 BE00 BC0301007B BE115720010DB8000000000000000000000001"))
		}
		parsed, err := ParseProactive(b)
		if err != nil {
			t.Fatal(err)
		}
		got, err := parsed.OpenOptions()
		if err != nil || !reflect.DeepEqual(got, o) {
			t.Fatalf("%+v got %+v: %v", o, got, err)
		}
		testutil.Wire(t, parsed, b)
	}
}

func TestOpenChannelConstraints(t *testing.T) {
	addr := netip.MustParseAddr("192.0.2.1")
	zone := netip.MustParseAddr("fe80::a%lo0")
	for _, o := range []OpenOptions{
		{BufferSize: 1}, {Bearer: []byte{3}}, {BufferSize: 256, Protocol: 7},
		{BufferSize: 1, Protocol: TCPServer, Qualifier: 1}, {BufferSize: 1, Protocol: Direct, Qualifier: 2},
		{Bearer: []byte{3}, BufferSize: 128, Qualifier: 16},
		{BufferSize: 1, Protocol: TCPServer, Local: &addr},
		{BufferSize: 1, Protocol: UDPLocal, Destination: addr},
		{BufferSize: 1, Protocol: TCPLocal, Bearer: []byte{3}},
		{BufferSize: 1, Protocol: UDPRemote, Bearer: []byte{3}, Destination: zone},
		{BufferSize: 1, Protocol: TCPRemote, Bearer: []byte{3}, Local: &zone, Destination: addr},
		{BufferSize: 1, Protocol: TCPRemote, Destination: addr},
		{BufferSize: 1, Port: 1, Bearer: []byte{3}},
	} {
		if _, err := OpenChannel(1, o); err == nil {
			t.Errorf("accepted %+v", o)
		}
	}
	good := []ctlv.TLV{required(TagBearer, 3), required(TagBufferSize, 0, 8)}
	transport := required(TagTransport, byte(TCPRemote), 0, 80)
	ip := otherAddress(addr)
	for _, objects := range [][]ctlv.TLV{
		{good[0]}, {good[1]}, {required(TagDataLength)}, {required(TagChannelStatus)},
		{required(TagTransport, 2, 0)}, {required(TagTransport, 0, 0, 1)},
		{required(TagOtherAddress, 0x57, 0, 0, 0, 1)}, {required(TagOtherAddress, 0x21)},
		{ip, ip}, {transport, ip, ip}, {transport, required(TagOtherAddress)},
		{required(TagBufferSize, 1)}, {required(TagBearer)},
	} {
		p := Proactive{Details: CommandDetails{Number: 1, Type: CmdOpenChannel}, Destination: Terminal, Objects: append(good, objects...)}
		if _, err := p.OpenOptions(); err == nil {
			t.Errorf("accepted %+v", p.Objects)
		}
	}
}

func TestChannelStatusValues(t *testing.T) {
	for _, s := range []ChannelStatus{{}, {Channel: 7, State: Listening}, {Channel: 1, State: Established, Info: 5}} {
		o, err := s.Object()
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseChannelStatus(o)
		if err != nil || got != s {
			t.Fatal(got, err)
		}
	}
	for _, s := range []ChannelStatus{{Channel: 8}, {Channel: 1, State: 0xc0}, {Channel: 1, Info: 4}} {
		if _, err := s.Object(); err == nil {
			t.Error(s)
		}
	}
	for _, o := range []ctlv.TLV{required(TagData, 1, 0), required(TagChannelStatus, 0), required(TagChannelStatus, 0x39, 0)} {
		if _, err := ParseChannelStatus(o); err == nil {
			t.Error(o)
		}
	}
}

func FuzzOpenOptions(f *testing.F) {
	for _, s := range []string{"B50103B9020400BC030201BBBE0521C0000201", "B9020200BC030304D2", "B50103B9020800C70403696D73BE00BC0301007BBE115720010DB8000000000000000000000001", "BE00", ""} {
		f.Add(testutil.Hex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 65535 {
			return
		}
		v, err := ctlv.Parse(b)
		if err != nil {
			return
		}
		p := Proactive{Details: CommandDetails{Type: CmdOpenChannel, Number: 1}, Destination: Terminal, Objects: v}
		opts, err := p.OpenOptions()
		if err != nil {
			return
		}
		built, err := OpenChannel(1, opts)
		if err != nil {
			t.Fatal(err)
		}
		round, err := built.OpenOptions()
		if err != nil || !reflect.DeepEqual(opts, round) {
			t.Fatal("OPEN CHANNEL changed", err)
		}
	})
}
