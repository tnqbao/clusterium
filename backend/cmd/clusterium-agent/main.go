package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/tnqbao/clusterium/internal/capture"
	"github.com/tnqbao/clusterium/internal/model"
	"github.com/tnqbao/clusterium/internal/sender"
)

const (
	shutdownTimeout     = 10 * time.Second
	httpReadHeader      = 5 * time.Second
	httpReadTimeout     = 10 * time.Second
	httpWriteTimeout    = 10 * time.Second
	httpIdleTimeout     = 60 * time.Second
	capInitializing     = "initializing"
	capEBPF             = "ebpf:cgroup_skb"
	capDiscoveryOnly    = "discovery-only"
	capStopFailed       = "stop-failed"
	flowDirection       = "egress"
	flowPacketCount     = uint64(1)
	promContentType     = "text/plain; version=0.0.4; charset=utf-8"
	jsonContentType     = "application/json"
	maxHTTPConnections  = 64
	maxPprofConnections = 4
	maxHTTPHeaderBytes  = 16 << 10
)

type flowSink interface {
	Add(model.Flow)
	Lost(uint64)
	Capability(string)
}

type agentState struct {
	ready      atomic.Bool
	mu         sync.RWMutex
	capability string
}

func newAgentState() *agentState {
	return &agentState{
		capability: capInitializing,
	}
}

func (s *agentState) setReady(v bool) {
	s.ready.Store(v)
}

func (s *agentState) isReady() bool {
	return s.ready.Load()
}

func (s *agentState) setCapability(cap string) {
	s.mu.Lock()
	s.capability = cap
	s.mu.Unlock()
}

func (s *agentState) getCapability() string {
	s.mu.RLock()
	cap := s.capability
	s.mu.RUnlock()
	return cap
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		log.Error("invalid agent configuration", "error", err)
		os.Exit(1)
	}

	snd, err := sender.New(sender.Config{
		Address:   cfg.CoreAddr,
		CAFile:    cfg.CAFile,
		TokenFile: cfg.TokenFile,
		AgentID:   cfg.PodUID,
		Node:      cfg.NodeName,
		Interval:  cfg.BatchInterval,
		MaxKeys:   cfg.MaxKeys,
	}, log)
	if err != nil {
		log.Error("failed to initialize sender", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, snd, log); err != nil {
		log.Error("agent exited with error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg Config, snd *sender.Sender, log *slog.Logger) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	state := newAgentState()
	snd.Capability(capInitializing)

	mainMux := newMainMux(state, snd.Metrics)
	httpSrv := newHTTPServer(cfg.HTTPAddr, mainMux)

	mainListener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen HTTP: %w", err)
	}
	defer mainListener.Close()

	var pprofSrv *http.Server
	var pprofListener net.Listener
	if cfg.PprofAddr != "" {
		pprofSrv = newHTTPServer(cfg.PprofAddr, newPprofMux())
		pprofListener, err = net.Listen("tcp", cfg.PprofAddr)
		if err != nil {
			return fmt.Errorf("listen pprof: %w", err)
		}
		defer pprofListener.Close()
	}

	errCh := make(chan error, 3)

	go func() {
		log.Info("agent http server listening", "addr", cfg.HTTPAddr)
		if err := httpSrv.Serve(newBoundedListener(mainListener, maxHTTPConnections)); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	if pprofSrv != nil {
		go func() {
			log.Info("agent pprof server listening", "addr", cfg.PprofAddr)
			if err := pprofSrv.Serve(newBoundedListener(pprofListener, maxPprofConnections)); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("pprof server: %w", err)
			}
		}()
	}

	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := snd.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			errCh <- fmt.Errorf("sender: %w", err)
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		superviseCapture(ctx, cfg, snd, state, log, capture.Run)
	}()

	var runErr error
	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-errCh:
		runErr = err
		log.Error("fatal component error, shutting down", "error", err)
		cancel()
	}

	state.setReady(false)

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer shutdownCancel()

	if err := httpSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.Canceled) {
		log.Warn("http server shutdown error", "error", err)
		_ = httpSrv.Close()
		runErr = errors.Join(runErr, err)
	}
	if pprofSrv != nil {
		if err := pprofSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.Canceled) {
			log.Warn("pprof server shutdown error", "error", err)
			_ = pprofSrv.Close()
			runErr = errors.Join(runErr, err)
		}
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		log.Info("agent shutdown complete")
	case <-shutdownCtx.Done():
		log.Warn("agent shutdown timed out waiting for workers")
		runErr = errors.Join(runErr, shutdownCtx.Err())
	}

	return runErr
}

type captureFunc func(ctx context.Context, root string, sample uint32, emit func(capture.Packet), lost func(uint64), ready func(string)) error

func runCaptureLoop(ctx context.Context, cfg Config, sink flowSink, state *agentState, log *slog.Logger, captureFn captureFunc) {
	emit := func(pkt capture.Packet) {
		sink.Add(model.Flow{
			SrcIP:     pkt.SrcIP,
			DstIP:     pkt.DstIP,
			Protocol:  strings.ToUpper(pkt.Protocol),
			Direction: flowDirection,
			Node:      cfg.NodeName,
			SrcPort:   pkt.SrcPort,
			DstPort:   pkt.DstPort,
			Bytes:     pkt.Bytes,
			Packets:   flowPacketCount,
			CgroupID:  pkt.CgroupID,
			Observed:  time.Now().UTC(),
		})
	}

	lost := func(n uint64) {
		sink.Lost(n)
	}

	ready := func(detail string) {
		if ctx.Err() != nil {
			return
		}
		log.Info("ebpf capture ready", "detail", detail)
		state.setCapability(capEBPF)
		sink.Capability(capEBPF)
		state.setReady(true)
	}

	err := captureFn(ctx, cfg.CgroupRoot, cfg.SampleEvery, emit, lost, ready)
	if errors.Is(err, capture.ErrCleanup) {
		log.Error("capture teardown failed; inspect node before restart", "error", err)
		state.setCapability(capStopFailed)
		sink.Capability(capStopFailed)
		state.setReady(false)

		return
	}
	if ctx.Err() != nil {
		if cfg.ControlFile == "" {
			state.setReady(false)
		}

		return
	}
	if err == nil {
		err = errors.New("capture stopped unexpectedly")
	}
	log.Error("ebpf capture failed, continuing in discovery-only mode", "error", err)
	state.setCapability(capDiscoveryOnly)
	sink.Capability(capDiscoveryOnly)
	state.setReady(true)
}

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeader,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
		MaxHeaderBytes:    maxHTTPHeaderBytes,
	}
}

func newMainMux(state *agentState, senderMetrics func() string) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok",
		})
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		capStr := state.getCapability()
		if !state.isReady() {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status":     "not_ready",
				"ready":      false,
				"capability": capStr,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status":     "ok",
			"ready":      true,
			"capability": capStr,
		})
	})

	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		var b strings.Builder
		if senderMetrics != nil {
			if m := senderMetrics(); m != "" {
				b.WriteString(m)
				if !strings.HasSuffix(m, "\n") {
					b.WriteByte('\n')
				}
			}
		}

		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)

		fmt.Fprintf(&b, "# HELP go_goroutines Number of goroutines that currently exist.\n")
		fmt.Fprintf(&b, "# TYPE go_goroutines gauge\n")
		fmt.Fprintf(&b, "go_goroutines %d\n", runtime.NumGoroutine())

		fmt.Fprintf(&b, "# HELP go_memstats_alloc_bytes Number of bytes allocated and still in use.\n")
		fmt.Fprintf(&b, "# TYPE go_memstats_alloc_bytes gauge\n")
		fmt.Fprintf(&b, "go_memstats_alloc_bytes %d\n", ms.Alloc)

		fmt.Fprintf(&b, "# HELP go_memstats_heap_inuse_bytes Number of heap bytes that are in use.\n")
		fmt.Fprintf(&b, "# TYPE go_memstats_heap_inuse_bytes gauge\n")
		fmt.Fprintf(&b, "go_memstats_heap_inuse_bytes %d\n", ms.HeapInuse)

		fmt.Fprintf(&b, "# HELP go_memstats_sys_bytes Number of bytes obtained from system.\n")
		fmt.Fprintf(&b, "# TYPE go_memstats_sys_bytes gauge\n")
		fmt.Fprintf(&b, "go_memstats_sys_bytes %d\n", ms.Sys)

		capStr := escapePromLabel(state.getCapability())
		fmt.Fprintf(&b, "# HELP clusterium_agent_capture_capability Current agent capture capability (1 = active).\n")
		fmt.Fprintf(&b, "# TYPE clusterium_agent_capture_capability gauge\n")
		fmt.Fprintf(&b, "clusterium_agent_capture_capability{capability=%q} 1\n", capStr)

		w.Header().Set("Content-Type", promContentType)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(b.String()))
	})

	return mux
}

func newPprofMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", jsonContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func escapePromLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return strings.ReplaceAll(v, `"`, `\"`)
}
