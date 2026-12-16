package capture

import (
	"context"
	"errors"
)

// Packet represents passive L3/L4 metadata captured for a single egress packet.
type Packet struct {
	SrcIP    string
	DstIP    string
	Protocol string
	SrcPort  uint32
	DstPort  uint32
	Bytes    uint64
	CgroupID uint64
}

// ErrUnsupportedOS is returned when eBPF cgroup_skb capture is invoked on a non-Linux OS.
var ErrUnsupportedOS = errors.New("capture: eBPF cgroup_skb is only supported on Linux")

// ErrCleanup means a previous capture may not have fully detached.
var ErrCleanup = errors.New("capture: teardown incomplete")

// Run attaches the passive cgroup_skb egress program at root and streams decoded
// packets to emit until ctx is cancelled. If sample <= 1, every packet is emitted;
// otherwise 1 out of every sample packets is emitted. lost receives incremental
// kernel ringbuf drop counts and ready is invoked once attachment succeeds.
func Run(ctx context.Context, root string, sample uint32, emit func(Packet), lost func(uint64), ready func(string)) error {
	if ctx == nil {
		return errors.New("capture: nil context")
	}
	if emit == nil {
		return errors.New("capture: emit callback is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return runPlatform(ctx, root, sample, emit, lost, ready)
}
