package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/tnqbao/clusterium/internal/model"
)

type fakeStore struct {
	mu        sync.RWMutex
	snap      model.Snapshot
	deltas    []model.Delta
	minSeq    uint64
	forceOK   *bool
	snapCalls atomic.Int64
}

func (f *fakeStore) Snapshot() model.Snapshot {
	f.snapCalls.Add(1)
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.snap
}

func (f *fakeStore) Cursor() (string, uint64) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.snap.Epoch, f.snap.Sequence
}

func (f *fakeStore) Since(epoch string, after uint64, limit int) ([]model.Delta, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.forceOK != nil && !*f.forceOK {
		return nil, false
	}
	if epoch != f.snap.Epoch {
		return nil, false
	}
	if after < f.minSeq {
		return nil, false
	}
	var out []model.Delta
	for _, d := range f.deltas {
		if d.Sequence > after {
			out = append(out, d)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, true
}

func (f *fakeStore) appendDelta(d model.Delta) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deltas = append(f.deltas, d)
	if d.Sequence > f.snap.Sequence {
		f.snap.Sequence = d.Sequence
	}
}

func (f *fakeStore) resetEpoch(epoch string, seq uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.Epoch = epoch
	f.snap.Sequence = seq
	f.deltas = nil
	f.minSeq = seq
}

func sampleSnapshot() model.Snapshot {
	now := time.Unix(1700000000, 0).UTC()
	return model.Snapshot{
		Epoch:    "epoch-1",
		Sequence: 10,
		Entities: []model.Entity{
			{UID: "node-1", Kind: "Node", Name: "worker-1", Created: now},
			{UID: "node-2", Kind: "Node", Name: "worker-2", Created: now},
			{UID: "ns-prod", Kind: "Namespace", Name: "prod", Created: now},
			{UID: "ns-dev", Kind: "Namespace", Name: "dev", Created: now},
			{UID: "dep-web", Kind: "Deployment", Name: "web", Namespace: "prod", Created: now},
			{UID: "rs-web", Kind: "ReplicaSet", Name: "web-rs", Namespace: "prod", OwnerUID: "dep-web", Created: now},
			{UID: "pod-web-1", Kind: "Pod", Name: "web-1", Namespace: "prod", NodeName: "worker-1", OwnerUID: "rs-web", Created: now},
			{UID: "pod-api-1", Kind: "Pod", Name: "api-1", Namespace: "dev", NodeName: "worker-2", Created: now},
			{UID: "svc-web", Kind: "Service", Name: "web-svc", Namespace: "prod", Created: now},
		},
		Edges: []model.Edge{
			{ID: "e1", From: "dep-web", To: "rs-web", Type: "owns"},
			{ID: "e2", From: "rs-web", To: "pod-web-1", Type: "owns"},
			{ID: "e3", From: "svc-web", To: "pod-web-1", Type: "routes"},
			{ID: "e4", From: "pod-web-1", To: "pod-api-1", Type: "talks"},
		},
		Flows: []model.Aggregate{
			{
				Key:   "f1",
				Level: "pod",
				From:  "pod-web-1",
				To:    "pod-api-1",
				Flow:  model.Flow{Protocol: "TCP", Direction: "egress", Node: "worker-1", Bytes: 100},
			},
			{
				Key:   "f2",
				Level: "pod",
				From:  "pod-api-1",
				To:    "external-1",
				Flow:  model.Flow{Protocol: "UDP", Direction: "ingress", Node: "worker-2", Bytes: 50},
			},
		},
		Agents: []model.Agent{
			{ID: "agent-2", Node: "worker-2", Capability: "ebpf", Sequence: 20},
			{ID: "agent-1", Node: "worker-1", Capability: "discovery-only", Sequence: 15},
		},
	}
}

func TestHealthAndReadyz(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}

	// Not ready when pods missing or false.
	srv := New(store, func() map[string]bool { return map[string]bool{"nodes": true, "pods": false} }, nil, nil, 0)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz status = %d, want 503", rec.Code)
	}

	// Ready when pods synced case-insensitively.
	srvReady := New(store, func() map[string]bool { return map[string]bool{"Pods": true} }, nil, nil, 0)
	rec = httptest.NewRecorder()
	srvReady.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("readyz status = %d, want 200", rec.Code)
	}
}

func TestClusterCapabilitiesAndManifest(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}
	manifest := []byte(`{"assets":[{"id":"postgres"}]}`)
	srv := New(store, func() map[string]bool { return map[string]bool{"PODS": true, "nodes": true} }, manifest, nil, 0)

	// Manifest
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/assets/manifest", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != string(manifest) {
		t.Fatalf("manifest = (%d, %q), want (200, %q)", rec.Code, rec.Body.String(), string(manifest))
	}

	// Cluster summary
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/cluster", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("cluster status = %d, want 200", rec.Code)
	}
	var summary ClusterSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("unmarshal cluster summary: %v", err)
	}
	if !summary.Ready || summary.Epoch != "epoch-1" || summary.Counts.Nodes != 2 || summary.Counts.Workloads != 2 || summary.Counts.Pods != 2 || summary.Counts.Services != 1 {
		t.Fatalf("unexpected cluster summary: %+v", summary)
	}

	// Capabilities
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities status = %d, want 200", rec.Code)
	}
	var caps CapabilitiesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &caps); err != nil {
		t.Fatalf("unmarshal capabilities: %v", err)
	}
	if !caps.Ready || len(caps.Agents) != 2 || caps.Agents[0].ID != "agent-1" || !caps.Resources["PODS"] {
		t.Fatalf("unexpected capabilities: %+v", caps)
	}
}

func TestListEndpointsAndPagination(t *testing.T) {
	snap := sampleSnapshot()
	// Add 105 extra pods to verify default limit 100 and max limit 1000.
	for i := range 105 {
		snap.Entities = append(snap.Entities, model.Entity{
			UID:       fmt.Sprintf("extra-pod-%03d", i),
			Kind:      "Pod",
			Name:      fmt.Sprintf("extra-%03d", i),
			Namespace: "bulk",
		})
	}
	store := &fakeStore{snap: snap}
	srv := New(store, nil, nil, nil, 0)

	// Default limit 100
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pods", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("pods status = %d", rec.Code)
	}
	var podList ListResponse[model.Entity]
	if err := json.Unmarshal(rec.Body.Bytes(), &podList); err != nil {
		t.Fatalf("unmarshal pods: %v", err)
	}
	if podList.Total != 107 || podList.Limit != 100 || len(podList.Items) != 100 {
		t.Fatalf("default pagination = total:%d limit:%d items:%d", podList.Total, podList.Limit, len(podList.Items))
	}

	// Max limit clamped to 1000
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pods?offset=100&limit=5000", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &podList); err != nil {
		t.Fatalf("unmarshal pods: %v", err)
	}
	if podList.Limit != 1000 || podList.Offset != 100 || len(podList.Items) != 7 {
		t.Fatalf("clamped pagination = offset:%d limit:%d items:%d", podList.Offset, podList.Limit, len(podList.Items))
	}

	// Invalid offset returns 400
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nodes?offset=-1", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid offset status = %d, want 400", rec.Code)
	}

	// Check remaining list routes
	for _, route := range []string{"/api/v1/nodes", "/api/v1/namespaces", "/api/v1/workloads", "/api/v1/services", "/api/v1/flows", "/api/v1/agents"} {
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", route, rec.Code)
		}
	}
}

func TestFilteringOwnerChainAndTopologyNoDanglingEdges(t *testing.T) {
	snap := sampleSnapshot()
	// Add a cyclic owner chain to verify cycle safety.
	snap.Entities = append(snap.Entities,
		model.Entity{UID: "cyc-a", Kind: "Pod", Name: "cyc-a", OwnerUID: "cyc-b"},
		model.Entity{UID: "cyc-b", Kind: "ReplicaSet", Name: "cyc-b", OwnerUID: "cyc-a"},
	)
	store := &fakeStore{snap: snap}
	srv := New(store, nil, nil, nil, 0)

	// Filter pods by workload name through owner chain: dep-web -> rs-web -> pod-web-1.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/pods?workload=web", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("pods?workload=web status = %d", rec.Code)
	}
	var pods ListResponse[model.Entity]
	if err := json.Unmarshal(rec.Body.Bytes(), &pods); err != nil {
		t.Fatalf("unmarshal pods: %v", err)
	}
	if pods.Total != 1 || pods.Items[0].UID != "pod-web-1" {
		t.Fatalf("expected only pod-web-1 via owner chain, got %+v", pods.Items)
	}

	// Filter topology by workload=web: keeps dep-web, rs-web, pod-web-1 and edges e1, e2 (no e3/e4 dangling!).
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/topology?workload=web", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("topology?workload=web status = %d", rec.Code)
	}
	var topo model.Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &topo); err != nil {
		t.Fatalf("unmarshal topology: %v", err)
	}
	if len(topo.Entities) != 3 {
		t.Fatalf("filtered topology entities = %d, want 3", len(topo.Entities))
	}
	if len(topo.Edges) != 2 {
		t.Fatalf("filtered topology edges = %d, want 2 (no dangling edges)", len(topo.Edges))
	}
	if len(topo.Flows) != 0 {
		t.Fatalf("filtered topology flows = %d, want 0 (pod-api-1 was filtered out)", len(topo.Flows))
	}

	// Filter flows by namespace=dev and type=UDP.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/flows?namespace=dev&type=udp", nil))
	var flows ListResponse[model.Aggregate]
	if err := json.Unmarshal(rec.Body.Bytes(), &flows); err != nil {
		t.Fatalf("unmarshal flows: %v", err)
	}
	if flows.Total != 1 || flows.Items[0].Key != "f2" {
		t.Fatalf("expected flow f2, got %+v", flows.Items)
	}
}

func TestMetrics(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}
	srv := New(store, nil, nil, func() string {
		return "# TYPE custom_metric counter\ncustom_metric 42\n"
	}, 0)

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"clusterium_entities_total 9",
		"clusterium_edges_total 4",
		"clusterium_flows_total 2",
		"clusterium_agents_total 2",
		"clusterium_snapshot_duration_seconds",
		"clusterium_ws_subscribers 0",
		"clusterium_ws_drops_total 0",
		"go_goroutines",
		"go_memstats_alloc_bytes",
		"custom_metric 42",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %q in:\n%s", want, body)
		}
	}
}

func TestStreamSnapshotDeltasResumeAndOrigin(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}
	srv := New(store, nil, nil, nil, 15*time.Millisecond)
	ts := httptest.NewServer(srv)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/stream"

	// Cross-origin rejected.
	_, resp, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{"https://evil.example"}})
	if err == nil {
		t.Fatalf("expected cross-origin dial to fail")
	}
	if resp != nil && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", resp.StatusCode)
	}

	// Same-origin accepted and receives initial snapshot.
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{ts.URL}})
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var msg wsMessage
	if err := conn.ReadJSON(&msg); err != nil {
		t.Fatalf("read initial snapshot: %v", err)
	}
	if msg.Type != "snapshot" || msg.Snapshot == nil || msg.Snapshot.Epoch != "epoch-1" || msg.Snapshot.Sequence != 10 {
		t.Fatalf("unexpected initial message: %+v", msg)
	}

	// Append delta and verify batch delivery.
	store.appendDelta(model.Delta{Epoch: "epoch-1", Type: "entity_upsert", ID: "pod-new", Sequence: 11})
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := conn.ReadJSON(&msg); err != nil {
		t.Fatalf("read delta batch: %v", err)
	}
	if msg.Type != "deltas" || len(msg.Deltas) != 1 || msg.Deltas[0].Sequence != 11 {
		t.Fatalf("unexpected delta message: %+v", msg)
	}

	// Epoch reset during active stream triggers fresh snapshot recovery.
	store.resetEpoch("epoch-2", 1)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := conn.ReadJSON(&msg); err != nil {
		t.Fatalf("read recovery snapshot: %v", err)
	}
	if msg.Type != "snapshot" || msg.Snapshot == nil || msg.Snapshot.Epoch != "epoch-2" {
		t.Fatalf("expected epoch-2 recovery snapshot, got %+v", msg)
	}
	_ = conn.Close()

	// Resume with valid epoch+after receives deltas directly without snapshot.
	store.appendDelta(model.Delta{Epoch: "epoch-2", Type: "entity_upsert", ID: "pod-2", Sequence: 2})
	connResume, _, err := websocket.DefaultDialer.Dial(wsURL+"?epoch=epoch-2&after=1", nil)
	if err != nil {
		t.Fatalf("dial resume ws: %v", err)
	}
	defer connResume.Close()
	_ = connResume.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := connResume.ReadJSON(&msg); err != nil {
		t.Fatalf("read resumed delta: %v", err)
	}
	if msg.Type != "deltas" || len(msg.Deltas) != 1 || msg.Deltas[0].Sequence != 2 {
		t.Fatalf("expected resumed delta seq 2, got %+v", msg)
	}

	// Resume with mismatched epoch falls back to fresh snapshot.
	connGap, _, err := websocket.DefaultDialer.Dial(wsURL+"?epoch=old-epoch&after=99", nil)
	if err != nil {
		t.Fatalf("dial gap ws: %v", err)
	}
	defer connGap.Close()
	_ = connGap.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := connGap.ReadJSON(&msg); err != nil {
		t.Fatalf("read gap fallback snapshot: %v", err)
	}
	if msg.Type != "snapshot" || msg.Snapshot == nil || msg.Snapshot.Epoch != "epoch-2" {
		t.Fatalf("expected gap fallback snapshot, got %+v", msg)
	}
}

func TestStreamSubscriberCapAndSlowConsumer(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}
	srv := New(store, nil, nil, nil, 10*time.Millisecond)
	srv.maxSubscribers = 2
	srv.sendBuffer = 1
	srv.writeWait = 100 * time.Millisecond

	ts := httptest.NewServer(srv)
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/stream"

	// Slow consumer: connects, reads nothing, so sendBuffer fills and drops accumulate.
	slowConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial slow ws: %v", err)
	}
	defer slowConn.Close()

	// Fast consumer: connects and continues receiving deltas unobstructed.
	fastConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial fast ws: %v", err)
	}
	defer fastConn.Close()

	// 3rd subscriber is rejected with 503 due to cap=2.
	_, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err == nil {
		t.Fatalf("expected 3rd subscriber to fail")
	}
	if resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("capped status = %v, want 503", resp)
	}

	// Drain fast consumer initial snapshot.
	var msg wsMessage
	_ = fastConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := fastConn.ReadJSON(&msg); err != nil {
		t.Fatalf("fast read initial: %v", err)
	}

	// Push several deltas; fast consumer gets them while slow consumer drops without blocking.
	for seq := uint64(11); seq <= 15; seq++ {
		store.appendDelta(model.Delta{Epoch: "epoch-1", Type: "entity_upsert", ID: fmt.Sprintf("p-%d", seq), Sequence: seq})
		time.Sleep(15 * time.Millisecond)
	}

	_ = fastConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	gotSeq15 := false
	for !gotSeq15 {
		if err := fastConn.ReadJSON(&msg); err != nil {
			t.Fatalf("fast read deltas: %v", err)
		}
		if msg.Type == "deltas" {
			for _, d := range msg.Deltas {
				if d.Sequence == 15 {
					gotSeq15 = true
				}
			}
		}
	}

	// Verify non-blocking drop + snapshot resync when a subscriber's outbound queue is full.
	ctx, cancel := t.Context(), func() {}
	_ = cancel
	ctx, cancel = context.WithCancel(t.Context())
	fullCh := make(chan wsMessage, 1)
	fullCh <- wsMessage{Type: "blocker"} // fill buffer so initial snapshot & delta ticks drop
	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.runStreamLoop(ctx, fullCh, "", 0)
	}()
	// Wait for at least one drop to be recorded.
	deadline := time.Now().Add(500 * time.Millisecond)
	for srv.wsDrops.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if srv.wsDrops.Load() == 0 {
		cancel()
		<-done
		t.Fatalf("expected wsDrops > 0 when outbound queue is full")
	}
	// Drain the blocker and verify resync sends a fresh snapshot.
	<-fullCh
	select {
	case resync := <-fullCh:
		if resync.Type != "snapshot" || resync.Snapshot == nil {
			cancel()
			<-done
			t.Fatalf("expected resync snapshot after drop, got %+v", resync)
		}
	case <-time.After(500 * time.Millisecond):
		cancel()
		<-done
		t.Fatalf("timed out waiting for resync snapshot after drop")
	}
	cancel()
	<-done
}

func TestStreamAvoidsResnapshotWhileQueueFull(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}
	srv := New(store, nil, nil, nil, 5*time.Millisecond)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	fullCh := make(chan wsMessage, 1)
	fullCh <- wsMessage{Type: "blocker"}

	done := make(chan struct{})
	go func() {
		defer close(done)
		srv.runStreamLoop(ctx, fullCh, "", 0)
	}()

	deadline := time.Now().Add(300 * time.Millisecond)
	for srv.wsDrops.Load() < 5 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if drops := srv.wsDrops.Load(); drops < 5 {
		t.Fatalf("expected multiple drops while queue full, got %d", drops)
	}
	if calls := store.snapCalls.Load(); calls != 0 {
		t.Fatalf("expected 0 Snapshot() calls while queue full, got %d", calls)
	}

	<-fullCh
	select {
	case msg := <-fullCh:
		if msg.Type != "snapshot" || msg.Snapshot == nil {
			t.Fatalf("expected snapshot after draining queue, got %+v", msg)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatalf("timed out waiting for resync snapshot")
	}
	if calls := store.snapCalls.Load(); calls != 1 {
		t.Fatalf("expected 1 Snapshot() call after queue drained, got %d", calls)
	}

	cancel()
	<-done
}
