//go:build linux

package capture

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/btf"
	"github.com/cilium/ebpf/features"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/ringbuf"
	"golang.org/x/sys/unix"
)

const (
	defaultCgroupRoot = "/sys/fs/cgroup"
	dropPollInterval  = 250 * time.Millisecond
)

func detectCgroupV2(root string) error {
	var st unix.Statfs_t
	if err := unix.Statfs(root, &st); err != nil {
		return fmt.Errorf("capture: statfs cgroup root %q: %w", root, err)
	}
	if st.Type != unix.CGROUP2_SUPER_MAGIC {
		return fmt.Errorf("capture: %q is not a cgroup2 filesystem (fs_type=0x%x)", root, st.Type)
	}
	return nil
}

func probeKernelFeatures() (btfAvailable bool, err error) {
	if err := features.HaveProgramType(ebpf.CGroupSKB); err != nil {
		return false, fmt.Errorf("capture: kernel lacks cgroup_skb program support: %w", err)
	}
	if err := features.HaveMapType(ebpf.RingBuf); err != nil {
		return false, fmt.Errorf("capture: kernel lacks eBPF ringbuf support: %w", err)
	}
	spec, btfErr := btf.LoadKernelSpec()
	return btfErr == nil && spec != nil, nil
}

func readDropCounter(m *ebpf.Map) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	var key uint32
	var total uint64
	if err := m.Lookup(key, &total); err != nil {
		return 0, false
	}
	return total, true
}

func runPlatform(ctx context.Context, root string, sample uint32, emit func(Packet), lost func(uint64), ready func(string)) error {
	if root == "" {
		root = defaultCgroupRoot
	}
	if err := detectCgroupV2(root); err != nil {
		return err
	}
	hasBTF, err := probeKernelFeatures()
	if err != nil {
		return err
	}

	var objs captureObjects
	if err := loadCaptureObjects(&objs, nil); err != nil {
		return fmt.Errorf("capture: load eBPF objects: %w", err)
	}
	defer objs.Close()

	sampleVal := sample
	if sampleVal == 0 {
		sampleVal = 1
	}
	var cfgKey uint32
	if err := objs.ConfigMap.Update(cfgKey, sampleVal, ebpf.UpdateAny); err != nil {
		return fmt.Errorf("capture: configure sample rate: %w", err)
	}

	lnk, err := link.AttachCgroup(link.CgroupOptions{
		Path:    root,
		Attach:  ebpf.AttachCGroupInetEgress,
		Program: objs.CgroupSkbEgress,
	})
	if err != nil {
		return fmt.Errorf("capture: attach cgroup_skb/egress at %q: %w", root, err)
	}
	defer lnk.Close()

	rd, err := ringbuf.NewReader(objs.Events)
	if err != nil {
		return fmt.Errorf("capture: open ringbuf reader: %w", err)
	}
	defer rd.Close()

	if ready != nil {
		ready(fmt.Sprintf("cgroup_skb/egress attached at %s (btf=%t, sample=%d)", root, hasBTF, sampleVal))
	}

	stopCh := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var prevDrops uint64
		flushDrops := func() {
			if lost == nil {
				return
			}
			if cur, ok := readDropCounter(objs.DropCounter); ok && cur > prevDrops {
				lost(cur - prevDrops)
				prevDrops = cur
			}
		}

		ticker := time.NewTicker(dropPollInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				_ = rd.Close()
				flushDrops()
				return
			case <-stopCh:
				flushDrops()
				return
			case <-ticker.C:
				flushDrops()
			}
		}
	}()

	var readErr error
	for {
		rec, err := rd.Read()
		if err != nil {
			if !errors.Is(err, ringbuf.ErrClosed) {
				readErr = fmt.Errorf("capture: read ringbuf: %w", err)
			}
			break
		}
		pkt, err := decodeEventPacket(rec.RawSample)
		if err != nil {
			continue
		}
		emit(pkt)
	}

	close(stopCh)
	_ = rd.Close()
	wg.Wait()
	return readErr
}
