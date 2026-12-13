package integration_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/classification"
	"github.com/tnqbao/clusterium/internal/identity"
	"github.com/tnqbao/clusterium/internal/lifecycle"
	"github.com/tnqbao/clusterium/internal/model"
	"github.com/tnqbao/clusterium/internal/sender"
	"github.com/tnqbao/clusterium/internal/state"
	"github.com/tnqbao/clusterium/internal/topology"
)

const (
	benchNodeCount    = 100
	benchServiceCount = 1000
	benchPodCount     = 5000
	benchFlowCount    = 100000
	benchFlowBatch    = 1000
	benchDeltaChanges = 1000
)

func newBenchmarkStore(tb testing.TB) *state.Store {
	tb.Helper()

	classifier, err := classification.New(nil)
	if err != nil {
		tb.Fatalf("classification.New: %v", err)
	}

	return state.New(
		topology.New(),
		identity.New(8, 5*time.Minute),
		classifier,
		lifecycle.Changes,
		50000,
		150000,
		8192,
		5*time.Minute,
	)
}

func buildInventoryEntities() []model.Entity {
	ready := true
	now := time.Unix(1700000000, 0).UTC()
	entities := make([]model.Entity, 0, benchNodeCount+benchServiceCount+benchPodCount)

	for i := 0; i < benchNodeCount; i++ {
		name := fmt.Sprintf("node-%03d", i)
		entities = append(entities, model.Entity{
			UID:             name,
			Kind:            "Node",
			Name:            name,
			Phase:           "Running",
			ResourceVersion: "1",
			IPs:             []string{fmt.Sprintf("10.0.%d.%d", i/250, (i%250)+1)},
			Ready:           &ready,
			Created:         now,
		})
	}

	for i := 0; i < benchServiceCount; i++ {
		name := fmt.Sprintf("svc-%04d", i)
		entities = append(entities, model.Entity{
			UID:             name,
			Kind:            "Service",
			Name:            name,
			Namespace:       "default",
			ServiceType:     "ClusterIP",
			ResourceVersion: "1",
			IPs:             []string{fmt.Sprintf("10.96.%d.%d", i/250, (i%250)+1)},
			Selector:        map[string]string{"app": name},
			Ports:           []model.Port{{Protocol: "TCP", Port: 80}},
			Created:         now,
		})
	}

	for i := 0; i < benchPodCount; i++ {
		nodeName := fmt.Sprintf("node-%03d", i%benchNodeCount)
		svcName := fmt.Sprintf("svc-%04d", i%benchServiceCount)
		name := fmt.Sprintf("pod-%04d", i)
		entities = append(entities, model.Entity{
			UID:             name,
			Kind:            "Pod",
			Name:            name,
			Namespace:       "default",
			NodeName:        nodeName,
			Phase:           "Running",
			ResourceVersion: "1",
			ServiceAccount:  "default",
			IPs:             []string{fmt.Sprintf("10.244.%d.%d", i/250, (i%250)+1)},
			Labels:          map[string]string{"app": svcName},
			Ready:           &ready,
			Created:         now,
		})
	}

	return entities
}

func buildExternalFlowBatches(total, batchSize int) [][]model.Flow {
	now := time.Unix(1700000000, 0).UTC()
	batches := make([][]model.Flow, 0, (total+batchSize-1)/batchSize)

	for offset := 0; offset < total; offset += batchSize {
		n := min(batchSize, total-offset)
		batch := make([]model.Flow, n)
		for j := 0; j < n; j++ {
			idx := offset + j
			batch[j] = model.Flow{
				SrcIP:     "198.51.100.1",
				DstIP:     "198.51.100.2",
				Protocol:  "TCP",
				Direction: "egress",
				Node:      "node-000",
				SrcPort:   uint32(1024 + (idx / 1000)),
				DstPort:   uint32(10000 + (idx % 1000)),
				Bytes:     128,
				Packets:   1,
				Observed:  now,
			}
		}
		batches = append(batches, batch)
	}

	return batches
}

func writeTestSenderFiles(tb testing.TB, dir string) (caFile, tokenFile string) {
	tb.Helper()

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatalf("generate CA key: %v", err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "clusterium-bench-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		tb.Fatalf("create CA cert: %v", err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caFile = filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		tb.Fatalf("write CA file: %v", err)
	}

	tokenFile = filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("bench-token"), 0o600); err != nil {
		tb.Fatalf("write token file: %v", err)
	}

	return caFile, tokenFile
}

func percentileDuration(sorted []time.Duration, pct int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := (pct*len(sorted)+99)/100 - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func BenchmarkInventory(b *testing.B) {
	entities := buildInventoryEntities()
	expectedEntities := benchNodeCount + benchServiceCount + benchPodCount
	expectedDeclaredEdges := benchPodCount * 2 // 5000 SCHEDULED_ON + 5000 SELECTS

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		store := newBenchmarkStore(b)
		for _, ent := range entities {
			store.Upsert(ent)
		}

		b.StopTimer()
		snap := store.Snapshot()
		if len(snap.Entities) != expectedEntities {
			b.Fatalf("expected %d entities, got %d", expectedEntities, len(snap.Entities))
		}
		var declared, scheduledOn, selects int
		for _, e := range snap.Edges {
			if e.Origin != topology.OriginDeclared {
				continue
			}
			declared++
			switch e.Type {
			case topology.EdgeScheduledOn:
				scheduledOn++
			case topology.EdgeSelects:
				selects++
			}
		}
		if scheduledOn != benchPodCount {
			b.Fatalf("expected %d SCHEDULED_ON edges, got %d", benchPodCount, scheduledOn)
		}
		if selects != benchPodCount {
			b.Fatalf("expected %d SELECTS edges, got %d", benchPodCount, selects)
		}
		if declared != expectedDeclaredEdges {
			b.Fatalf("expected %d declared edges, got %d", expectedDeclaredEdges, declared)
		}
		if !store.Healthy() {
			b.Fatal("store inventory is unhealthy")
		}
		if store.Dropped() != 0 {
			b.Fatalf("expected 0 dropped items, got %d", store.Dropped())
		}
		b.StartTimer()
	}
}

func BenchmarkFlows(b *testing.B) {
	batches := buildExternalFlowBatches(benchFlowCount, benchFlowBatch)
	agent := model.Agent{
		ID:      "agent-node-000",
		Node:    "node-000",
		Session: "bench-session",
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		store := newBenchmarkStore(b)
		for _, batch := range batches {
			store.Ingest(agent, batch)
		}

		b.StopTimer()
		snap := store.Snapshot()
		if len(snap.Flows) != benchFlowCount {
			b.Fatalf("expected %d flows in snapshot, got %d", benchFlowCount, len(snap.Flows))
		}
		if len(snap.Entities) != 2 {
			b.Fatalf("expected 2 external endpoint entities, got %d", len(snap.Entities))
		}
		if !store.Healthy() {
			b.Fatal("store inventory is unhealthy")
		}
		if store.Dropped() != 0 {
			b.Fatalf("expected 0 dropped items, got %d", store.Dropped())
		}
		b.StartTimer()
	}
}

func BenchmarkAgentAdd(b *testing.B) {
	caFile, tokenFile := writeTestSenderFiles(b, b.TempDir())
	snd, err := sender.New(sender.Config{
		Address:   "127.0.0.1:443",
		CAFile:    caFile,
		TokenFile: tokenFile,
		AgentID:   "agent-bench",
		Node:      "node-000",
		Interval:  5 * time.Second,
		MaxKeys:   4096,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		b.Fatalf("sender.New: %v", err)
	}

	now := time.Unix(1700000000, 0).UTC()
	flows := make([]model.Flow, 4096)
	for i := range flows {
		flows[i] = model.Flow{
			SrcIP:     "198.51.100.1",
			DstIP:     "198.51.100.2",
			Protocol:  "TCP",
			Direction: "egress",
			Node:      "node-000",
			SrcPort:   uint32(1024 + (i / 64)),
			DstPort:   uint32(10000 + (i % 64)),
			Bytes:     128,
			Packets:   1,
			Observed:  now,
		}
	}

	// Measure steady-state aggregation rather than initial key allocation.
	for _, flow := range flows {
		snd.Add(flow)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snd.Add(flows[i%len(flows)])
	}
	b.StopTimer()
	metrics := snd.Metrics()
	for _, line := range []string{
		"clusterium_agent_sender_lost_total 0",
		fmt.Sprintf("clusterium_agent_sender_flows_active %d", len(flows)),
		fmt.Sprintf("clusterium_agent_sender_flows_aggregated_total %d", b.N+len(flows)),
	} {
		if !strings.Contains(metrics, "\n"+line+"\n") {
			b.Fatalf("missing expected metric %q", line)
		}
	}
}

func TestDeltaPropagationSince(t *testing.T) {
	store := newBenchmarkStore(t)
	snap := store.Snapshot()
	epoch := snap.Epoch
	seq := snap.Sequence

	ready := true
	now := time.Unix(1700000000, 0).UTC()
	latencies := make([]time.Duration, 0, benchDeltaChanges)

	for i := 0; i < benchDeltaChanges; i++ {
		ent := model.Entity{
			UID:             fmt.Sprintf("pod-delta-%04d", i),
			Kind:            "Pod",
			Name:            fmt.Sprintf("pod-delta-%04d", i),
			Namespace:       "default",
			NodeName:        fmt.Sprintf("node-%03d", i%benchNodeCount),
			Phase:           "Running",
			ResourceVersion: "1",
			ServiceAccount:  "default",
			IPs:             []string{fmt.Sprintf("10.244.%d.%d", i/250, (i%250)+1)},
			Ready:           &ready,
			Created:         now,
		}

		start := time.Now()
		store.Upsert(ent)
		deltas, ok := store.Since(epoch, seq, 0)
		elapsed := time.Since(start)

		if !ok || len(deltas) == 0 {
			t.Fatalf("change %d: expected deltas from Since(epoch=%q, after=%d), ok=%v len=%d", i, epoch, seq, ok, len(deltas))
		}
		found := false
		for _, d := range deltas {
			if d.Epoch != epoch || d.Sequence != seq+1 {
				t.Fatalf("change %d: invalid replay cursor", i)
			}
			seq = d.Sequence
			if d.Type == "entity_upsert" && d.Entity != nil && d.Entity.UID == ent.UID {
				found = true
			}
		}
		if !found {
			t.Fatalf("change %d: missing entity upsert", i)
		}
		latencies = append(latencies, elapsed)
	}

	slices.Sort(latencies)
	p50 := percentileDuration(latencies, 50)
	p95 := percentileDuration(latencies, 95)
	maxLat := latencies[len(latencies)-1]

	t.Logf(
		"in-process store.Upsert + store.Since delta propagation distribution (n=%d, no network/gRPC): p50=%s p95=%s max=%s",
		len(latencies), p50, p95, maxLat,
	)
}

func TestPercentileDurationNearestRank(t *testing.T) {
	values := []time.Duration{1, 2, 3}
	if got := percentileDuration(values, 50); got != 2 {
		t.Fatalf("p50=%d", got)
	}
	if got := percentileDuration(values, 95); got != 3 {
		t.Fatalf("p95=%d", got)
	}
	if got := percentileDuration(nil, 95); got != 0 {
		t.Fatalf("empty percentile=%d", got)
	}
}
