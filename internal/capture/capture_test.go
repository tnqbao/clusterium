package capture

import (
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/cilium/ebpf"
)

func buildRawEvent(cgroupID, bytesLen uint64, srcIP, dstIP netip.Addr, srcPort, dstPort uint16, proto, tcpFlags uint8) []byte {
	buf := make([]byte, eventSize)
	binary.LittleEndian.PutUint64(buf[0:8], cgroupID)
	binary.LittleEndian.PutUint64(buf[8:16], bytesLen)

	if srcIP.Is4() {
		a4 := srcIP.As4()
		copy(buf[16:20], a4[:])
		d4 := dstIP.As4()
		copy(buf[32:36], d4[:])
		buf[52] = familyIPv4
	} else {
		a16 := srcIP.As16()
		copy(buf[16:32], a16[:])
		d16 := dstIP.As16()
		copy(buf[32:48], d16[:])
		buf[52] = familyIPv6
	}

	binary.LittleEndian.PutUint16(buf[48:50], srcPort)
	binary.LittleEndian.PutUint16(buf[50:52], dstPort)
	buf[53] = proto
	buf[54] = tcpFlags
	return buf
}

func TestDecodeEvent(t *testing.T) {
	t.Run("ipv4_tcp", func(t *testing.T) {
		raw := buildRawEvent(
			42, 128,
			netip.MustParseAddr("10.0.0.1"),
			netip.MustParseAddr("10.0.0.2"),
			12345, 443,
			protoTCP, 0x12,
		)
		pkt, flags, err := decodeEvent(raw)
		if err != nil {
			t.Fatalf("decodeEvent unexpected error: %v", err)
		}
		if flags != 0x12 {
			t.Fatalf("tcp flags = 0x%x, want 0x12", flags)
		}
		want := Packet{
			SrcIP:    "10.0.0.1",
			DstIP:    "10.0.0.2",
			Protocol: "TCP",
			SrcPort:  12345,
			DstPort:  443,
			Bytes:    128,
			CgroupID: 42,
		}
		if pkt != want {
			t.Fatalf("pkt = %+v, want %+v", pkt, want)
		}
	})

	t.Run("ipv4_udp", func(t *testing.T) {
		raw := buildRawEvent(
			7, 64,
			netip.MustParseAddr("127.0.0.1"),
			netip.MustParseAddr("127.0.0.1"),
			5353, 53,
			protoUDP, 0xff,
		)
		pkt, flags, err := decodeEvent(raw)
		if err != nil {
			t.Fatalf("decodeEvent unexpected error: %v", err)
		}
		if flags != 0 {
			t.Fatalf("udp tcp flags = 0x%x, want 0", flags)
		}
		if pkt.Protocol != "UDP" || pkt.SrcPort != 5353 || pkt.DstPort != 53 {
			t.Fatalf("unexpected pkt: %+v", pkt)
		}
	})

	t.Run("ipv6_tcp", func(t *testing.T) {
		raw := buildRawEvent(
			99, 256,
			netip.MustParseAddr("fd00::1"),
			netip.MustParseAddr("fd00::2"),
			8080, 80,
			protoTCP, 0x02,
		)
		pkt, flags, err := decodeEvent(raw)
		if err != nil {
			t.Fatalf("decodeEvent unexpected error: %v", err)
		}
		if flags != 0x02 {
			t.Fatalf("tcp flags = 0x%x, want 0x02", flags)
		}
		want := Packet{
			SrcIP:    "fd00::1",
			DstIP:    "fd00::2",
			Protocol: "TCP",
			SrcPort:  8080,
			DstPort:  80,
			Bytes:    256,
			CgroupID: 99,
		}
		if pkt != want {
			t.Fatalf("pkt = %+v, want %+v", pkt, want)
		}
	})

	t.Run("truncated", func(t *testing.T) {
		if _, _, err := decodeEvent(make([]byte, eventSize-1)); !errors.Is(err, ErrInvalidEvent) {
			t.Fatalf("err = %v, want ErrInvalidEvent", err)
		}
	})

	t.Run("bad_family", func(t *testing.T) {
		raw := buildRawEvent(1, 10, netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.2"), 1, 2, protoTCP, 0)
		raw[52] = 99
		if _, _, err := decodeEvent(raw); !errors.Is(err, ErrInvalidEvent) {
			t.Fatalf("err = %v, want ErrInvalidEvent", err)
		}
	})

	t.Run("bad_proto", func(t *testing.T) {
		raw := buildRawEvent(1, 10, netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.2"), 1, 2, protoTCP, 0)
		raw[53] = 1
		if _, _, err := decodeEvent(raw); !errors.Is(err, ErrInvalidEvent) {
			t.Fatalf("err = %v, want ErrInvalidEvent", err)
		}
	})
}

func TestRunValidationAndUnsupportedEnv(t *testing.T) {
	noop := func(Packet) {}

	if err := Run(nil, "", 1, noop, nil, nil); err == nil {
		t.Fatal("expected error for nil context")
	}
	if err := Run(context.Background(), "", 1, nil, nil, nil); err == nil {
		t.Fatal("expected error for nil emit")
	}

	nonCgroupRoot := filepath.Join(t.TempDir(), "not-cgroup2")
	err := Run(context.Background(), nonCgroupRoot, 1, noop, nil, nil)
	if err == nil {
		t.Fatal("expected error for unsupported environment or invalid cgroup root")
	}
	if runtime.GOOS != "linux" && !errors.Is(err, ErrUnsupportedOS) {
		t.Fatalf("err = %v, want ErrUnsupportedOS on %s", err, runtime.GOOS)
	}
}

func TestEmbeddedSpec(t *testing.T) {
	spec, err := loadCapture()
	if err != nil {
		t.Fatalf("loadCapture failed: %v", err)
	}
	if spec == nil {
		t.Fatal("loadCapture returned nil spec")
	}

	prog, ok := spec.Programs["cgroup_skb_egress"]
	if !ok || prog == nil {
		t.Fatal("missing cgroup_skb_egress program in embedded spec")
	}
	if prog.Type != ebpf.CGroupSKB {
		t.Fatalf("program type = %v, want %v", prog.Type, ebpf.CGroupSKB)
	}
	if prog.AttachType != ebpf.AttachCGroupInetEgress {
		t.Fatalf("attach type = %v, want %v", prog.AttachType, ebpf.AttachCGroupInetEgress)
	}

	wantMaps := map[string]ebpf.MapType{
		"events":         ebpf.RingBuf,
		"config_map":     ebpf.Array,
		"sample_counter": ebpf.PerCPUArray,
		"drop_counter":   ebpf.Array,
	}
	for name, wantType := range wantMaps {
		m, ok := spec.Maps[name]
		if !ok || m == nil {
			t.Fatalf("missing map %q in embedded spec", name)
		}
		if m.Type != wantType {
			t.Fatalf("map %q type = %v, want %v", name, m.Type, wantType)
		}
	}
}
