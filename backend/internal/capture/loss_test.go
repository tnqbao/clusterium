package capture

import (
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"testing"
)

func TestDropCounterDelta(t *testing.T) {
	for _, tc := range []struct{ previous, current, want uint64 }{
		{0, 5, 5}, {5, 5, 0}, {5, 8, 3}, {8, 0, 0}, {8, 2, 2}, {2, 3, 1},
	} {
		if got := dropCounterDelta(tc.previous, tc.current); got != tc.want {
			t.Fatalf("dropCounterDelta(%d,%d)=%d, want %d", tc.previous, tc.current, got, tc.want)
		}
	}
}

func TestCanceledRunDoesNotAttach(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, "", 1, func(Packet) { t.Fatal("unexpected packet") }, nil, func(string) { t.Fatal("unexpected attachment") }); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled context, got %v", err)
	}
}

func TestRejectMalformedEventSizeAndTransport(t *testing.T) {
	valid := func() []byte {
		return buildRawEvent(1, 64, netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.2"), 1000, 80, protoTCP, 0)
	}
	for _, tc := range []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"oversize", func(b []byte) []byte { return append(b, 0) }},
		{"zero source", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[48:50], 0); return b }},
		{"zero destination", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[50:52], 0); return b }},
		{"zero length", func(b []byte) []byte { binary.LittleEndian.PutUint64(b[8:16], 0); return b }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := decodeEvent(tc.mutate(valid())); !errors.Is(err, ErrInvalidEvent) {
				t.Fatalf("expected invalid event, got %v", err)
			}
		})
	}
}
