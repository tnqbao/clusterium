package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/tnqbao/clusterium/internal/sender"
)

const capturePollInterval = 2 * time.Second

func captureEnabled(path string) bool {
	// Reopen the projected file on every poll: kubelet replaces its symlink.
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, int64(len("true")+1)))

	return err == nil && string(data) == "true"
}

func superviseCapture(ctx context.Context, cfg Config, sink flowSink, state *agentState, log *slog.Logger, captureFn captureFunc) {
	if cfg.ControlFile == "" {
		runCaptureLoop(ctx, cfg, sink, state, log, captureFn)

		return
	}

	ticker := time.NewTicker(capturePollInterval)
	defer ticker.Stop()
	defer state.setReady(false)

	// Keep the worker slot occupied after capture failure: discovery-only
	// should retry on an explicit off -> on, not on every polling tick.
	var stop context.CancelFunc
	var done chan struct{}
	for ctx.Err() == nil {
		enabled := captureEnabled(cfg.ControlFile)
		if enabled && stop == nil {
			var child context.Context
			child, stop = context.WithCancel(ctx)
			done = make(chan struct{})
			state.setCapability(capInitializing)
			sink.Capability(capInitializing)
			go func() {
				defer close(done)
				runCaptureLoop(child, cfg, sink, state, log, captureFn)
			}()
		}
		if !enabled && state.getCapability() != sender.CapturePaused {
			if stop != nil {
				stop()
				<-done
				if state.getCapability() == capStopFailed {
					return
				}
				stop = nil
			}
			state.setCapability(sender.CapturePaused)
			sink.Capability(sender.CapturePaused)
			state.setReady(true)
			log.Info("ebpf capture paused")
		}

		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	if stop != nil {
		stop()
		<-done
	}
}
