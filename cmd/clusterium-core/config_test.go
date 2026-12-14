package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/classification"
	discengine "github.com/tnqbao/clusterium/internal/discovery"
	"github.com/tnqbao/clusterium/internal/identity"
	"github.com/tnqbao/clusterium/internal/ingest"
	"github.com/tnqbao/clusterium/internal/lifecycle"
	"github.com/tnqbao/clusterium/internal/model"
	"github.com/tnqbao/clusterium/internal/state"
	"github.com/tnqbao/clusterium/internal/topology"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
)

func mapGetenv(m map[string]string) func(string) string {
	return func(k string) string {
		return m[k]
	}
}

func baseGRPCEnv() map[string]string {
	return map[string]string{
		"GRPC_ADDR":             ":9090",
		"TLS_CERT_FILE":         "/etc/clusterium/tls/tls.crt",
		"TLS_KEY_FILE":          "/etc/clusterium/tls/tls.key",
		"AGENT_NAMESPACE":       "clusterium-system",
		"AGENT_SERVICE_ACCOUNT": "clusterium-agent",
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := loadConfig(mapGetenv(map[string]string{}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" {
		t.Fatalf("expected HTTPAddr 127.0.0.1:8080, got %q", cfg.HTTPAddr)
	}
	if cfg.GRPCAddr != "" {
		t.Fatalf("expected empty GRPCAddr, got %q", cfg.GRPCAddr)
	}
	if cfg.WatchNamespace != "" {
		t.Fatalf("expected empty WatchNamespace, got %q", cfg.WatchNamespace)
	}
	if cfg.FlowTTL != 5*time.Minute {
		t.Fatalf("expected FlowTTL 5m, got %v", cfg.FlowTTL)
	}
	if cfg.BatchInterval != 500*time.Millisecond {
		t.Fatalf("expected BatchInterval 500ms, got %v", cfg.BatchInterval)
	}
	if cfg.MaxEntities != 50000 {
		t.Fatalf("expected MaxEntities 50000, got %d", cfg.MaxEntities)
	}
	if cfg.MaxFlows != 150000 {
		t.Fatalf("expected MaxFlows 150000, got %d", cfg.MaxFlows)
	}
	if cfg.ReplaySize != 8192 {
		t.Fatalf("expected ReplaySize 8192, got %d", cfg.ReplaySize)
	}
	if cfg.PprofAddr != "" {
		t.Fatalf("expected empty PprofAddr, got %q", cfg.PprofAddr)
	}
}

func TestLoadConfigValidOverrides(t *testing.T) {
	env := baseGRPCEnv()
	env["HTTP_ADDR"] = ":8080"
	env["WATCH_NAMESPACE"] = "prod"
	env["FLOW_TTL"] = "10m"
	env["BATCH_INTERVAL"] = "1s"
	env["KUBECONFIG"] = "/home/user/.kube/config"
	env["ASSET_OVERRIDES"] = "/etc/clusterium/overrides.json"
	env["MAX_ENTITIES"] = "25000"
	env["MAX_FLOWS"] = "75000"
	env["REPLAY_SIZE"] = "4096"
	env["PPROF_ADDR"] = "[::1]:6060"

	cfg, err := loadConfig(mapGetenv(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HTTPAddr != ":8080" ||
		cfg.GRPCAddr != ":9090" ||
		cfg.WatchNamespace != "prod" ||
		cfg.FlowTTL != 10*time.Minute ||
		cfg.BatchInterval != time.Second ||
		cfg.Kubeconfig != "/home/user/.kube/config" ||
		cfg.AssetOverrides != "/etc/clusterium/overrides.json" ||
		cfg.MaxEntities != 25000 ||
		cfg.MaxFlows != 75000 ||
		cfg.ReplaySize != 4096 ||
		cfg.PprofAddr != "[::1]:6060" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadConfigValidationErrors(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(map[string]string)
	}{
		{
			name:   "invalid HTTP_ADDR",
			mutate: func(m map[string]string) { m["HTTP_ADDR"] = "not-a-port" },
		},
		{
			name:   "invalid HTTP_ADDR port",
			mutate: func(m map[string]string) { m["HTTP_ADDR"] = ":70000" },
		},
		{
			name:   "invalid GRPC_ADDR",
			mutate: func(m map[string]string) { m["GRPC_ADDR"] = "bad-addr" },
		},
		{
			name:   "GRPC_ADDR missing TLS_CERT_FILE",
			mutate: func(m map[string]string) { delete(m, "TLS_CERT_FILE") },
		},
		{
			name:   "GRPC_ADDR missing TLS_KEY_FILE",
			mutate: func(m map[string]string) { delete(m, "TLS_KEY_FILE") },
		},
		{
			name:   "GRPC_ADDR missing AGENT_NAMESPACE",
			mutate: func(m map[string]string) { delete(m, "AGENT_NAMESPACE") },
		},
		{
			name:   "GRPC_ADDR missing AGENT_SERVICE_ACCOUNT",
			mutate: func(m map[string]string) { delete(m, "AGENT_SERVICE_ACCOUNT") },
		},
		{
			name: "TLS_CERT_FILE without TLS_KEY_FILE when GRPC disabled",
			mutate: func(m map[string]string) {
				delete(m, "GRPC_ADDR")
				delete(m, "TLS_KEY_FILE")
			},
		},
		{
			name:   "zero FLOW_TTL",
			mutate: func(m map[string]string) { m["FLOW_TTL"] = "0s" },
		},
		{
			name:   "negative BATCH_INTERVAL",
			mutate: func(m map[string]string) { m["BATCH_INTERVAL"] = "-10ms" },
		},
		{
			name:   "zero MAX_ENTITIES",
			mutate: func(m map[string]string) { m["MAX_ENTITIES"] = "0" },
		},
		{
			name:   "negative MAX_FLOWS",
			mutate: func(m map[string]string) { m["MAX_FLOWS"] = "-1" },
		},
		{
			name:   "non-numeric REPLAY_SIZE",
			mutate: func(m map[string]string) { m["REPLAY_SIZE"] = "abc" },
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
			mutate: func(m map[string]string) { m["PPROF_ADDR"] = "10.0.0.1:6060" },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := baseGRPCEnv()
			tc.mutate(env)
			if _, err := loadConfig(mapGetenv(env)); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}

func TestLoadAssetOverrides(t *testing.T) {
	overrides, err := loadAssetOverrides("")
	if err != nil {
		t.Fatalf("unexpected error for empty path: %v", err)
	}
	if overrides != nil {
		t.Fatalf("expected nil overrides, got %v", overrides)
	}

	dir := t.TempDir()
	validPath := filepath.Join(dir, "overrides.json")
	if err := os.WriteFile(validPath, []byte(`{"uid-1":"postgres"}`), 0o600); err != nil {
		t.Fatalf("write valid overrides: %v", err)
	}
	overrides, err = loadAssetOverrides(validPath)
	if err != nil {
		t.Fatalf("unexpected error reading valid overrides: %v", err)
	}
	if overrides["uid-1"] != "postgres" {
		t.Fatalf("expected uid-1 -> postgres, got %v", overrides)
	}

	invalidPath := filepath.Join(dir, "invalid.json")
	if err := os.WriteFile(invalidPath, []byte(`{bad`), 0o600); err != nil {
		t.Fatalf("write invalid overrides: %v", err)
	}
	if _, err := loadAssetOverrides(invalidPath); err == nil {
		t.Fatal("expected JSON decode error, got nil")
	}

	if _, err := loadAssetOverrides(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("expected missing file error, got nil")
	}
}

func TestFormatExtraMetrics(t *testing.T) {
	classifier, err := classification.New(nil)
	if err != nil {
		t.Fatalf("classification.New: %v", err)
	}
	store := state.New(
		topology.New(),
		identity.New(8, time.Minute),
		classifier,
		lifecycle.Changes,
		100,
		100,
		64,
		time.Minute,
	)
	engine := discengine.New(nil, nil, "", store.Upsert, store.Delete, slog.New(slog.DiscardHandler))
	ingestSrv := ingest.New(nil, func(agent model.Agent, flows []model.Flow) {
		store.Ingest(agent, flows)
	})
	var aggNanos atomic.Uint64
	aggNanos.Store(250000)

	metrics := formatExtraMetrics(engine, store, ingestSrv, &aggNanos)
	expected := []string{
		"clusterium_discovery_errors_total 0",
		`clusterium_discovery_resource_synced{resource="pods"} 0`,
		"clusterium_store_dropped_total 0",
		"clusterium_ingest_accepted_total 0",
		"clusterium_ingest_gaps_total 0",
		"clusterium_ingest_aggregation_duration_seconds 0.00025",
	}
	for _, want := range expected {
		if !strings.Contains(metrics, want) {
			t.Fatalf("expected metrics to contain %q, got:\n%s", want, metrics)
		}
	}
}

func TestAgentPodBinder(t *testing.T) {
	binder := newAgentPodBinder(nil, "clusterium-system", slog.New(slog.DiscardHandler))

	pod := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "Pod",
			"metadata": map[string]any{
				"uid":       "pod-uid-1",
				"name":      "agent-1",
				"namespace": "clusterium-system",
			},
			"spec": map[string]any{
				"nodeName":           "node-1",
				"serviceAccountName": "clusterium-agent",
			},
			"status": map[string]any{
				"phase": "Running",
			},
		},
	}

	binder.upsert(pod)
	if !binder.Bind("pod-uid-1", "node-1", "clusterium-agent") {
		t.Fatal("expected running matching pod to bind")
	}
	if binder.Bind("pod-uid-1", "node-2", "clusterium-agent") {
		t.Fatal("expected mismatched node to be rejected")
	}
	if binder.Bind("pod-uid-1", "node-1", "other-sa") {
		t.Fatal("expected mismatched service account to be rejected")
	}

	now := metav1.Now()
	pod.SetDeletionTimestamp(&now)
	binder.upsert(pod)
	if binder.Bind("pod-uid-1", "node-1", "clusterium-agent") {
		t.Fatal("expected terminating pod to be rejected")
	}

	binder.delete(cache.DeletedFinalStateUnknown{Key: "clusterium-system/agent-1", Obj: pod})
	if binder.Bind("pod-uid-1", "node-1", "clusterium-agent") {
		t.Fatal("expected deleted pod to be rejected")
	}
}

func TestExplicitKubeContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	const cfg = `apiVersion: v1
kind: Config
current-context: local
clusters:
- name: local
  cluster: {server: "https://local.example"}
- name: target
  cluster: {server: "https://target.example"}
contexts:
- name: local
  context: {cluster: local}
- name: target
  context: {cluster: target}
`
	if err := os.WriteFile(path, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"target", ""} {
		c, err := loadKubeConfig(path, name)
		if err != nil {
			t.Fatal(err)
		}
		expected := "https://target.example"
		if name == "" {
			expected = "https://local.example"
		}
		if c.Host != expected {
			t.Fatalf("context %q selected %q", name, c.Host)
		}
	}
	if _, err := loadKubeConfig(path, "missing"); err == nil {
		t.Fatal("unknown context must fail closed")
	}
}

func TestExplicitKubeContextUsesMergedFilesWithoutMutationOrFallback(t *testing.T) {
	dir := t.TempDir()
	contexts := filepath.Join(dir, "contexts")
	clusters := filepath.Join(dir, "clusters")
	const first = `apiVersion: v1
kind: Config
current-context: previous
contexts:
- name: selected
  context: {cluster: chosen}
- name: broken
  context: {cluster: no-server}
`
	const second = `apiVersion: v1
kind: Config
clusters:
- name: chosen
  cluster: {server: "https://selected.example"}
- name: no-server
  cluster: {}
`
	for path, data := range map[string]string{contexts: first, clusters: second} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	paths := contexts + string(os.PathListSeparator) + clusters
	cfg, err := loadKubeConfig(paths, "selected")
	if err != nil || cfg.Host != "https://selected.example" {
		t.Fatalf("expected selected context from merged files, got config=%v error=%v", cfg != nil, err)
	}
	for _, name := range []string{"missing", "broken"} {
		if cfg, err := loadKubeConfig(paths, name); err == nil || cfg != nil {
			t.Fatalf("expected %q to fail closed", name)
		}
	}
	for path, expected := range map[string]string{contexts: first, clusters: second} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != expected {
			t.Fatalf("kubeconfig source was modified: %v", err)
		}
	}
}

func TestNamedKubeContextDoesNotMigrateLegacyConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	kubeDir := filepath.Join(home, clientcmd.RecommendedHomeDir)
	if err := os.MkdirAll(kubeDir, 0700); err != nil {
		t.Fatal(err)
	}
	legacyName := ".kubeconfig"
	if runtime.GOOS == "windows" {
		legacyName = clientcmd.RecommendedFileName
	}
	legacy := filepath.Join(kubeDir, legacyName)
	if err := os.WriteFile(legacy, []byte("legacy-config"), 0600); err != nil {
		t.Fatal(err)
	}
	oldDefault := clientcmd.RecommendedHomeFile
	clientcmd.RecommendedHomeFile = filepath.Join(home, "missing-default")
	t.Cleanup(func() { clientcmd.RecommendedHomeFile = oldDefault })
	missing := filepath.Join(home, "missing-selected-config")
	if _, err := loadKubeConfig(missing, "explicit"); err == nil {
		t.Fatal("missing named context must fail")
	}
	if _, err := os.Stat(clientcmd.RecommendedHomeFile); !os.IsNotExist(err) {
		t.Fatalf("read-only context selection changed default file: %v", err)
	}
}

func TestOptionalDiscoveryConfigIsOptIn(t *testing.T) {
	env := map[string]string{}
	cfg, err := loadConfig(func(key string) string { return env[key] })
	if err != nil || cfg.DiscoverGatewayAPI || cfg.DiscoverRollouts {
		t.Fatalf("default discovery options must be disabled: %v", err)
	}
	env["DISCOVER_GATEWAY_API"] = "true"
	cfg, err = loadConfig(func(key string) string { return env[key] })
	if err != nil || !cfg.DiscoverGatewayAPI || cfg.DiscoverRollouts {
		t.Fatalf("only Gateway API must be enabled: %v", err)
	}
	env["DISCOVER_ROLLOUTS"] = "tru"
	if _, err = loadConfig(func(key string) string { return env[key] }); err == nil {
		t.Fatal("malformed opt-in must be rejected")
	}
}
