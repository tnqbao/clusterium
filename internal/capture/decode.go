package capture

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
)

const (
	eventSize = 56

	familyIPv4 uint8 = 4
	familyIPv6 uint8 = 6

	protoTCP uint8 = 6
	protoUDP uint8 = 17
)

// ErrInvalidEvent indicates a malformed or truncated ringbuf packet_event record.
var ErrInvalidEvent = errors.New("capture: invalid packet event")

// decodeEvent decodes a raw little-endian packet_event from the eBPF ringbuf
// into a Packet and its TCP flags byte (0 for UDP).
func decodeEvent(raw []byte) (Packet, uint8, error) {
	if len(raw) != eventSize {
		return Packet{}, 0, fmt.Errorf("%w: got %d bytes, want %d", ErrInvalidEvent, len(raw), eventSize)
	}

	cgroupID := binary.LittleEndian.Uint64(raw[0:8])
	bytesLen := binary.LittleEndian.Uint64(raw[8:16])
	srcPort := uint32(binary.LittleEndian.Uint16(raw[48:50]))
	dstPort := uint32(binary.LittleEndian.Uint16(raw[50:52]))
	family := raw[52]
	proto := raw[53]
	tcpFlags := raw[54]
	if srcPort == 0 || dstPort == 0 || bytesLen == 0 {
		return Packet{}, 0, fmt.Errorf("%w: invalid packet length or ports", ErrInvalidEvent)
	}

	var srcAddr, dstAddr netip.Addr
	switch family {
	case familyIPv4:
		srcAddr = netip.AddrFrom4([4]byte(raw[16:20]))
		dstAddr = netip.AddrFrom4([4]byte(raw[32:36]))
	case familyIPv6:
		srcAddr = netip.AddrFrom16([16]byte(raw[16:32]))
		dstAddr = netip.AddrFrom16([16]byte(raw[32:48]))
	default:
		return Packet{}, 0, fmt.Errorf("%w: unsupported address family %d", ErrInvalidEvent, family)
	}

	var protoName string
	switch proto {
	case protoTCP:
		protoName = "TCP"
	case protoUDP:
		protoName = "UDP"
		tcpFlags = 0
	default:
		return Packet{}, 0, fmt.Errorf("%w: unsupported protocol %d", ErrInvalidEvent, proto)
	}

	return Packet{
		SrcIP:    srcAddr.String(),
		DstIP:    dstAddr.String(),
		Protocol: protoName,
		SrcPort:  srcPort,
		DstPort:  dstPort,
		Bytes:    bytesLen,
		CgroupID: cgroupID,
	}, tcpFlags, nil
}

func decodeEventPacket(raw []byte) (Packet, error) {
	pkt, _, err := decodeEvent(raw)
	return pkt, err
}
