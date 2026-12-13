package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/capture"
)

func TestCaptureUnexpectedStopDegrades(t *testing.T) {
	state := newAgentState()
	sink := &fakeSink{}
	runCaptureLoop(context.Background(), Config{}, sink, state, slog.New(slog.DiscardHandler), func(_ context.Context, _ string, _ uint32, _ func(capture.Packet), _ func(uint64), ready func(string)) error {
		ready("attached")
		return nil
	})
	if !state.isReady() || state.getCapability() != capDiscoveryOnly || sink.capability != capDiscoveryOnly {
		t.Fatal("unexpected capture termination must report discovery-only")
	}
}

func TestConfigResourceLimits(t *testing.T) {
	for k, v := range map[string]string{"MAX_KEYS": "4097", "BATCH_INTERVAL": "1ns", "POD_UID": string(make([]byte, 257))} {
		env := baseEnv()
		env[k] = v
		if _, err := loadConfig(mapGetenv(env)); err == nil {
			t.Fatalf("%s: expected validation error", k)
		}
	}
}

func TestBoundedListenerCloseUnblocksAdmission(t *testing.T) {
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := newBoundedListener(raw, 1)
	defer l.Close()
	client, err := net.DialTimeout("tcp", raw.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	result := make(chan error, 1)
	go func() {
		c, e := l.Accept()
		if c != nil {
			c.Close()
		}
		result <- e
	}()
	select {
	case e := <-result:
		t.Fatalf("admission returned while saturated: %v", e)
	case <-time.After(10 * time.Millisecond):
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-result:
		if !errors.Is(e, net.ErrClosed) {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("close did not unblock admission")
	}
	_ = conn.Close()
	_ = conn.Close()
	if len(l.slots) != 0 {
		t.Fatal("connection slot leaked")
	}
}

var _ io.Closer = (*boundedConn)(nil)
