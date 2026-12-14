package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/capture"
	"github.com/tnqbao/clusterium/internal/model"
)

func baseEnv() map[string]string {
	return map[string]string{
		"CORE_ADDR":  "clusterium-core.clusterium.svc:9090",
		"CA_FILE":    "/etc/clusterium/ca/ca.crt",
		"TOKEN_FILE": "/var/run/secrets/clusterium/token",
		"POD_UID":    "pod-uid-123",
		"NODE_NAME":  "node-1",
	}
}

func mapGetenv(m map[string]string) func(string) string {
	return func(k string) string {
		return m[k]
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := loadConfig(mapGetenv(baseEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HTTPAddr != ":8081" {
		t.Fatalf("expected HTTPAddr :8081, got %q", cfg.HTTPAddr)
	}
	if cfg.CgroupRoot != "/sys/fs/cgroup" {
		t.Fatalf("expected CgroupRoot /sys/fs/cgroup, got %q", cfg.CgroupRoot)
	}
	if cfg.SampleEvery != 1 {
		t.Fatalf("expected SampleEvery 1, got %d", cfg.SampleEvery)
	}
	if cfg.BatchInterval != 500*time.Millisecond {
		t.Fatalf("expected BatchInterval 500ms, got %v", cfg.BatchInterval)
	}
	if cfg.MaxKeys != 4096 {
		t.Fatalf("expected MaxKeys 4096, got %d", cfg.MaxKeys)
	}
	if cfg.PprofAddr != "" {
		t.Fatalf("expected empty PprofAddr, got %q", cfg.PprofAddr)
	}
}

func TestLoadConfigValidOverrides(t *testing.T) {
	env := baseEnv()
	env["HTTP_ADDR"] = "127.0.0.1:18081"
	env["CGROUP_ROOT"] = "/sys/fs/cgroup/custom"
	env["SAMPLE_EVERY"] = "4"
	env["BATCH_INTERVAL"] = "1s"
	env["MAX_KEYS"] = "2048"
	env["PPROF_ADDR"] = "[::1]:6060"

	cfg, err := loadConfig(mapGetenv(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:18081" || cfg.SampleEvery != 4 || cfg.BatchInterval != time.Second || cfg.MaxKeys != 2048 || cfg.PprofAddr != "[::1]:6060" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadConfigValidationErrors(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(map[string]string)
	}{
		{
			name:   "missing CORE_ADDR",
			mutate: func(m map[string]string) { delete(m, "CORE_ADDR") },
		},
		{
			name:   "invalid CORE_ADDR missing host",
			mutate: func(m map[string]string) { m["CORE_ADDR"] = ":9090" },
		},
		{
			name:   "missing CA_FILE",
			mutate: func(m map[string]string) { delete(m, "CA_FILE") },
		},
		{
			name:   "missing TOKEN_FILE",
			mutate: func(m map[string]string) { delete(m, "TOKEN_FILE") },
		},
		{
			name:   "missing POD_UID",
			mutate: func(m map[string]string) { delete(m, "POD_UID") },
		},
		{
			name:   "missing NODE_NAME",
			mutate: func(m map[string]string) { delete(m, "NODE_NAME") },
		},
		{
			name:   "invalid HTTP_ADDR",
			mutate: func(m map[string]string) { m["HTTP_ADDR"] = "not-a-port" },
		},
		{
			name:   "zero SAMPLE_EVERY",
			mutate: func(m map[string]string) { m["SAMPLE_EVERY"] = "0" },
		},
		{
			name:   "negative BATCH_INTERVAL",
			mutate: func(m map[string]string) { m["BATCH_INTERVAL"] = "-50ms" },
		},
		{
			name:   "zero MAX_KEYS",
			mutate: func(m map[string]string) { m["MAX_KEYS"] = "0" },
		},
		{
			name:   "pprof wildcard",
			mutate: func(m map[string]string) { m["PPROF_ADDR"] = ":6060" },
		},
		{
			name:   "pprof 0.0.0.0",
			mutate: func(m map[string]string) { m["PPROF_ADDR"] = "0.0.0.0:6060" },
		},
		{
			name:   "pprof hostname localhost instead of IP",
			mutate: func(m map[string]string) { m["PPROF_ADDR"] = "localhost:6060" },
		},
		{
			name:   "pprof non-loopback IP",
			mutate: func(m map[string]string) { m["PPROF_ADDR"] = "10.0.0.5:6060" },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := baseEnv()
			tc.mutate(env)
			if _, err := loadConfig(mapGetenv(env)); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

type fakeSink struct {
	flows      []model.Flow
	lost       uint64
	capability string
}

func (f *fakeSink) Add(fl model.Flow)     { f.flows = append(f.flows, fl) }
func (f *fakeSink) Lost(n uint64)         { f.lost += n }
func (f *fakeSink) Capability(cap string) { f.capability = cap }

func TestRunCaptureLoopSuccessAndFailure(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := Config{NodeName: "worker-1", CgroupRoot: "/sys/fs/cgroup", SampleEvery: 1}

	t.Run("success", func(t *testing.T) {
		sink := &fakeSink{}
		state := newAgentState()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		runCaptureLoop(ctx, cfg, sink, state, log, func(_ context.Context, _ string, _ uint32, emit func(capture.Packet), lost func(uint64), ready func(string)) error {
			ready("attached")
			if !state.isReady() || sink.capability != capEBPF {
				t.Fatal("capture attachment must report ready")
			}
			emit(capture.Packet{
				SrcIP:    "10.0.0.1",
				DstIP:    "10.0.0.2",
				Protocol: "tcp",
				SrcPort:  12345,
				DstPort:  80,
				Bytes:    512,
				CgroupID: 42,
			})
			lost(3)
			cancel()
			return nil
		})

		if state.isReady() {
			t.Fatal("expected ready=false after cancellation")
		}
		if sink.capability != capEBPF {
			t.Fatalf("expected capability %q, got %q", capEBPF, sink.capability)
		}
		if sink.lost != 3 {
			t.Fatalf("expected lost=3, got %d", sink.lost)
		}
		if len(sink.flows) != 1 {
			t.Fatalf("expected 1 flow, got %d", len(sink.flows))
		}
		fl := sink.flows[0]
		if fl.Protocol != "TCP" || fl.Direction != "egress" || fl.Packets != 1 || fl.Node != "worker-1" {
			t.Fatalf("unexpected flow fields: %+v", fl)
		}
		if fl.Observed.Location() != time.UTC || fl.Observed.IsZero() {
			t.Fatalf("expected non-zero UTC Observed, got %v", fl.Observed)
		}
	})

	t.Run("failure falls back to discovery-only", func(t *testing.T) {
		sink := &fakeSink{}
		state := newAgentState()
		runCaptureLoop(context.Background(), cfg, sink, state, log, func(_ context.Context, _ string, _ uint32, _ func(capture.Packet), _ func(uint64), _ func(string)) error {
			return errors.New("bpf unsupported")
		})

		if !state.isReady() {
			t.Fatal("expected ready=true in discovery-only mode")
		}
		if sink.capability != capDiscoveryOnly {
			t.Fatalf("expected capability %q, got %q", capDiscoveryOnly, sink.capability)
		}
		if state.getCapability() != capDiscoveryOnly {
			t.Fatalf("expected state capability %q, got %q", capDiscoveryOnly, state.getCapability())
		}
	})
}

func TestMainMuxEndpoints(t *testing.T) {
	state := newAgentState()
	mux := newMainMux(state, func() string {
		return "clusterium_agent_sender_batches_sent_total 7\n"
	})

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /healthz, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on /readyz before ready, got %d", rec.Code)
	}

	state.setCapability(capDiscoveryOnly)
	state.setReady(true)

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /readyz when ready, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /metrics, got %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"clusterium_agent_sender_batches_sent_total 7",
		"go_goroutines ",
		`clusterium_agent_capture_capability{capability="discovery-only"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %q:\n%s", want, body)
		}
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for pprof on main mux, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST /healthz, got %d", rec.Code)
	}
}
