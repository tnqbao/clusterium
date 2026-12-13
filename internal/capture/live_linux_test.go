//go:build linux

package capture

import (
	"context"
	"io"
	"net"
	"os"
	"sync"
	"testing"
	"time"
)

func TestLiveLoopbackSmoke(t *testing.T) {
	if os.Getenv("CLUSTERIUM_LIVE_BPF") != "1" {
		t.Skip("set CLUSTERIUM_LIVE_BPF=1 to run live eBPF loopback smoke test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	readyCh := make(chan string, 1)
	var mu sync.Mutex
	var packets []Packet

	runErrCh := make(chan error, 1)
	go func() {
		runErrCh <- Run(
			ctx,
			"",
			1,
			func(p Packet) {
				mu.Lock()
				packets = append(packets, p)
				mu.Unlock()
			},
			nil,
			func(msg string) {
				select {
				case readyCh <- msg:
				default:
				}
			},
		)
	}()

	select {
	case <-readyCh:
	case err := <-runErrCh:
		t.Fatalf("Run exited before ready: %v", err)
	case <-ctx.Done():
		t.Fatal("timed out waiting for eBPF capture ready")
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	defer ln.Close()

	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.Copy(io.Discard, conn)
	}()

	conn, err := net.DialTimeout("tcp4", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial loopback: %v", err)
	}
	_, _ = conn.Write([]byte("clusterium-smoke"))
	_ = conn.Close()
	<-serverDone

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	_ = portStr

	deadline := time.Now().Add(2 * time.Second)
	var matched bool
	for time.Now().Before(deadline) {
		mu.Lock()
		for _, p := range packets {
			if p.Protocol == "TCP" && p.SrcIP == "127.0.0.1" && p.DstIP == "127.0.0.1" && p.Bytes > 0 {
				matched = true
				break
			}
		}
		mu.Unlock()
		if matched {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	cancel()
	if err := <-runErrCh; err != nil {
		t.Fatalf("Run returned error on shutdown: %v", err)
	}
	if !matched {
		t.Fatal("expected at least one loopback TCP packet to be captured")
	}
}
