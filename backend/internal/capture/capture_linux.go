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

type captureSession struct {
	objs       captureObjects
	lnk        link.Link
	rd         *ringbuf.Reader
	sample     uint32
	hasBTF     bool
	readerOnce sync.Once
	readerErr  error
}

func (s *captureSession) closeReader() {
	if s != nil && s.rd != nil {
		s.readerOnce.Do(func() { s.readerErr = s.rd.Close() })
	}
}

func (s *captureSession) close() error {
	s.closeReader()
	var detachErr error
	if s.lnk != nil {
		detachErr = s.lnk.Close()
	}
	if err := errors.Join(s.readerErr, detachErr, s.objs.Close()); err != nil {
		return errors.Join(ErrCleanup, err)
	}

	return nil
}

func openCaptureSession(root string, sample uint32) (_ *captureSession, err error) {
	if err := detectCgroupV2(root); err != nil {
		return nil, err
	}
	hasBTF, err := probeKernelFeatures()
	if err != nil {
		return nil, err
	}

	sess := &captureSession{
		sample: sample,
		hasBTF: hasBTF,
	}
	if sess.sample == 0 {
		sess.sample = 1
	}

	if err := loadCaptureObjects(&sess.objs, nil); err != nil {
		return nil, fmt.Errorf("capture: load eBPF objects: %w", err)
	}

	cleanup := true
	defer func() {
		if cleanup {
			err = errors.Join(err, sess.close())
		}
	}()

	var cfgKey uint32
	if err := sess.objs.ConfigMap.Update(cfgKey, sess.sample, ebpf.UpdateAny); err != nil {
		return nil, fmt.Errorf("capture: configure sample rate: %w", err)
	}

	lnk, err := link.AttachCgroup(link.CgroupOptions{
		Path:    root,
		Attach:  ebpf.AttachCGroupInetEgress,
		Program: sess.objs.CgroupSkbEgress,
	})
	if err != nil {
		return nil, fmt.Errorf("capture: attach cgroup_skb/egress at %q: %w", root, err)
	}
	sess.lnk = lnk

	rd, err := ringbuf.NewReader(sess.objs.Events)
	if err != nil {
		return nil, fmt.Errorf("capture: open ringbuf reader: %w", err)
	}
	sess.rd = rd

	cleanup = false
	return sess, nil
}

func flushDrops(dropMap *ebpf.Map, prev uint64, lost func(uint64)) uint64 {
	if lost == nil {
		return prev
	}
	cur, ok := readDropCounter(dropMap)
	if !ok {
		return prev
	}
	delta := dropCounterDelta(prev, cur)
	if delta != 0 {
		lost(delta)
	}
	return cur
}

func sampleDrops(ctx context.Context, stopCh <-chan struct{}, dropMap *ebpf.Map, closeReader func(), lost func(uint64)) {
	var prevDrops uint64
	ticker := time.NewTicker(dropPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			closeReader()
			flushDrops(dropMap, prevDrops, lost)
			return
		case <-stopCh:
			flushDrops(dropMap, prevDrops, lost)
			return
		case <-ticker.C:
			prevDrops = flushDrops(dropMap, prevDrops, lost)
		}
	}
}

func readRingbufEvents(rd *ringbuf.Reader, emit func(Packet), lost func(uint64)) error {
	for {
		rec, err := rd.Read()
		if err != nil {
			if errors.Is(err, ringbuf.ErrClosed) {
				return nil
			}
			return fmt.Errorf("capture: read ringbuf: %w", err)
		}
		pkt, err := decodeEventPacket(rec.RawSample)
		if err != nil {
			if lost != nil {
				lost(1)
			}
			continue
		}
		emit(pkt)
	}
}

func runPlatform(ctx context.Context, root string, sample uint32, emit func(Packet), lost func(uint64), ready func(string)) error {
	if root == "" {
		root = defaultCgroupRoot
	}
	sess, err := openCaptureSession(root, sample)
	if err != nil {
		return err
	}

	if ready != nil {
		ready(fmt.Sprintf("cgroup_skb/egress attached at %s (btf=%t, sample=%d)", root, sess.hasBTF, sess.sample))
	}

	stopCh := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		sampleDrops(ctx, stopCh, sess.objs.DropCounter, sess.closeReader, lost)
	}()

	readErr := readRingbufEvents(sess.rd, emit, lost)

	close(stopCh)
	sess.closeReader()
	wg.Wait()

	return errors.Join(readErr, sess.close())
}
