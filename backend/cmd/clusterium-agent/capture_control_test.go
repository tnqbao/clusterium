package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tnqbao/clusterium/internal/capture"
	"github.com/tnqbao/clusterium/internal/sender"
)

func TestProjectedCaptureSwitch(t *testing.T) {
	env := baseEnv()
	path := filepath.Join(t.TempDir(), "enabled")
	env["CAPTURE_CONTROL_FILE"] = path
	cfg, err := loadConfig(mapGetenv(env))
	if err != nil || cfg.ControlFile != path {
		t.Fatalf("load capture switch: %q %v", cfg.ControlFile, err)
	}

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		state := newAgentState()
		sink := &fakeSink{}
		log := slog.New(slog.NewTextHandler(io.Discard, nil))
		var started, stopped atomic.Int32
		run := func(ctx context.Context, _ string, _ uint32, emit func(capture.Packet), _ func(uint64), ready func(string)) error {
			if started.Load() != stopped.Load() {
				t.Error("overlapping capture workers")
			}
			defer stopped.Add(1)
			if started.Add(1) == 2 {
				return errors.New("attach failed")
			}
			ready("attached")
			emit(capture.Packet{Bytes: 1})
			<-ctx.Done()

			return ctx.Err()
		}
		go superviseCapture(ctx, cfg, sink, state, log, run)
		check := func(want string, starts, stops int32) {
			t.Helper()
			synctest.Wait()
			if !state.isReady() || state.getCapability() != want || started.Load() != starts || stopped.Load() != stops {
				t.Fatalf("status=%v capability=%s workers=%d/%d, want %s %d/%d", state.isReady(), state.getCapability(), started.Load(), stopped.Load(), want, starts, stops)
			}
		}
		set := func(value string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(value), 0600); err != nil {
				t.Fatal(err)
			}
			time.Sleep(capturePollInterval)
			synctest.Wait()
		}
		check(sender.CapturePaused, 0, 0)
		set("true")
		check(capEBPF, 1, 0)
		set("true")
		check(capEBPF, 1, 0)
		set("false")
		check(sender.CapturePaused, 1, 1)
		set("true-more")
		check(sender.CapturePaused, 1, 1)
		set("true")
		check(capDiscoveryOnly, 2, 2)
		time.Sleep(10 * capturePollInterval)
		check(capDiscoveryOnly, 2, 2)
		set("false")
		check(sender.CapturePaused, 2, 2)
		set("true")
		check(capEBPF, 3, 2)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		time.Sleep(capturePollInterval)
		check(sender.CapturePaused, 3, 3)
		set("true")
		check(capEBPF, 4, 3)
		cancel()
		synctest.Wait()
		if state.isReady() || started.Load() != stopped.Load() || len(sink.flows) != 3 {
			t.Fatalf("shutdown ready=%v jobs=%d/%d flows=%d", state.isReady(), started.Load(), stopped.Load(), len(sink.flows))
		}
	})
}

func TestCapturePauseRequiresCleanTeardown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "enabled")
	if err := os.WriteFile(path, []byte("true"), 0600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		state := newAgentState()
		sink := &fakeSink{}
		run := func(ctx context.Context, _ string, _ uint32, _ func(capture.Packet), _ func(uint64), ready func(string)) error {
			ready("attached")
			<-ctx.Done()

			return capture.ErrCleanup
		}
		go superviseCapture(ctx, Config{ControlFile: path}, sink, state, slog.New(slog.NewTextHandler(io.Discard, nil)), run)
		synctest.Wait()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		time.Sleep(capturePollInterval)
		synctest.Wait()
		if state.isReady() || sink.capability != capStopFailed {
			t.Fatalf("cleanup failure reported as %s", sink.capability)
		}
	})
}
