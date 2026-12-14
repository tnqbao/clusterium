package state

import (
	"strings"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/identity"
	"github.com/tnqbao/clusterium/internal/model"
)

type emptyEvidenceWorkloadIndex struct{}

func (emptyEvidenceWorkloadIndex) Upsert(model.Entity, time.Time) {}
func (emptyEvidenceWorkloadIndex) Delete(string, time.Time)       {}
func (emptyEvidenceWorkloadIndex) Resolve(f model.Flow) []model.Aggregate {
	return []model.Aggregate{
		{
			Key:        "workload|dep-web|dep-api|TCP|80|80|egress",
			Level:      "workload",
			From:       "dep-web",
			To:         "dep-api",
			Evidence:   "",
			Confidence: 0.9,
			Flow:       f,
		},
	}
}

func seedWorkloadTopology(st *Store, t0 time.Time) {
	entities := []model.Entity{
		{UID: "dep-web", Kind: "Workload", ResourceKind: "Deployment", Name: "web", Namespace: "prod", Created: t0},
		{UID: "rs-web", Kind: "ReplicaSet", Name: "web-rs", Namespace: "prod", OwnerUID: "dep-web", Created: t0},
		{UID: "pod-web-1", Kind: "Pod", Name: "web-1", Namespace: "prod", NodeName: "node-1", OwnerUID: "rs-web", IPs: []string{"10.0.1.10"}, Created: t0},
		{UID: "dep-api", Kind: "Workload", ResourceKind: "Deployment", Name: "api", Namespace: "prod", Created: t0},
		{UID: "rs-api", Kind: "ReplicaSet", Name: "api-rs", Namespace: "prod", OwnerUID: "dep-api", Created: t0},
		{UID: "pod-api-1", Kind: "Pod", Name: "api-1", Namespace: "prod", NodeName: "node-2", OwnerUID: "rs-api", IPs: []string{"10.0.2.20"}, Created: t0},
		{
			UID:       "svc-api",
			Kind:      "Service",
			Name:      "api",
			Namespace: "prod",
			IPs:       []string{"10.96.0.10"},
			Endpoints: []model.Endpoint{{IP: "10.0.2.20", TargetUID: "pod-api-1", NodeName: "node-2"}},
			Created:   t0,
		},
	}
	for _, ent := range entities {
		st.Upsert(ent)
	}
}

func findEdgeByID(edges []model.Edge, id string) (model.Edge, bool) {
	for _, e := range edges {
		if e.ID == id {
			return e, true
		}
	}
	return model.Edge{}, false
}

func TestInferredWorkloadEdgeRequiresFlowEvidence(t *testing.T) {
	t0 := time.Now().UTC().Add(time.Second)
	idx := identity.New(64, time.Minute)
	st := New(newFakeGraph(), idx, nil, nil, 64, 64, 128, time.Minute)
	seedWorkloadTopology(st, t0)

	// Declaration alone must never create observed or inferred flow edges.
	for _, e := range st.Snapshot().Edges {
		if e.Type == "OBSERVED_NETWORK_FLOW" || strings.HasPrefix(e.ID, "inferred:workload:") {
			t.Fatalf("unexpected flow edge before observation: %+v", e)
		}
	}

	// Workload aggregate without evidence must not create an inferred edge.
	noEvStore := New(nil, emptyEvidenceWorkloadIndex{}, nil, nil, 16, 16, 32, time.Minute)
	noEvStore.Upsert(model.Entity{UID: "dep-web", Kind: "Workload", Name: "web"})
	noEvStore.Upsert(model.Entity{UID: "dep-api", Kind: "Workload", Name: "api"})
	noEvStore.Ingest(model.Agent{ID: "ag-1", LastSeen: t0}, []model.Flow{{SrcIP: "10.0.1.10", DstIP: "10.0.2.20", Protocol: "TCP", Observed: t0}})
	if len(noEvStore.Snapshot().Edges) != 0 {
		t.Fatalf("expected 0 edges when workload aggregate has empty evidence, got %+v", noEvStore.Snapshot().Edges)
	}

	// Ingest an observed flow through Service VIP -> backend Pod.
	st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", LastSeen: t0}, []model.Flow{
		{
			SrcIP:       "10.0.1.10",
			DstIP:       "10.96.0.10",
			BackendIP:   "10.0.2.20",
			SrcPort:     41000,
			DstPort:     80,
			BackendPort: 8080,
			Protocol:    "TCP",
			Direction:   "egress",
			Node:        "node-1",
			Bytes:       512,
			Packets:     4,
			Observed:    t0,
		},
	})

	snap := st.Snapshot()
	obsEdge, ok := findEdgeByID(snap.Edges, "observed:pod-web-1->pod-api-1")
	if !ok {
		t.Fatalf("expected observed pod edge in %+v", snap.Edges)
	}
	infEdge, ok := findEdgeByID(snap.Edges, "inferred:workload:dep-web->dep-api")
	if !ok {
		t.Fatalf("expected inferred workload edge in %+v", snap.Edges)
	}

	if infEdge.Origin != "inferred" || infEdge.Type != "OBSERVED_NETWORK_FLOW" {
		t.Fatalf("unexpected inferred edge metadata: %+v", infEdge)
	}
	if infEdge.From != "dep-web" || infEdge.To != "dep-api" {
		t.Fatalf("unexpected inferred edge endpoints: %+v", infEdge)
	}
	if infEdge.Confidence <= 0 || infEdge.Confidence > obsEdge.Confidence {
		t.Fatalf("expected inferred confidence in (0, %v], got %v", obsEdge.Confidence, infEdge.Confidence)
	}
	for _, required := range []string{
		"pod-web-1->rs-web->dep-web",
		"pod-api-1->rs-api->dep-api",
		"src=pod_ip",
		"dst=service_ip(svc-api)",
		"backend=pod_ip",
	} {
		if !strings.Contains(infEdge.Evidence, required) {
			t.Fatalf("expected inferred evidence %q to contain %q", infEdge.Evidence, required)
		}
	}

	for _, e := range snap.Edges {
		if e.Type == "OBSERVED_NETWORK_FLOW" && (e.From == "svc-api" || e.To == "svc-api") {
			t.Fatalf("flow edge must never target Service: %+v", e)
		}
	}
}

func TestInferredWorkloadEdgeSkipsNonWorkloadEndpoints(t *testing.T) {
	t0 := time.Now().UTC().Add(time.Second)
	idx := identity.New(64, time.Minute)
	st := New(nil, idx, nil, nil, 64, 64, 128, time.Minute)
	seedWorkloadTopology(st, t0)
	st.Upsert(model.Entity{UID: "pod-standalone", Kind: "Pod", Name: "standalone", Namespace: "prod", NodeName: "node-1", IPs: []string{"10.0.1.99"}, Created: t0})

	st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", LastSeen: t0}, []model.Flow{
		// Workload -> External IP
		{SrcIP: "10.0.1.10", DstIP: "8.8.8.8", DstPort: 53, Protocol: "UDP", Direction: "egress", Node: "node-1", Observed: t0},
		// Standalone Pod -> Workload
		{SrcIP: "10.0.1.99", DstIP: "10.0.2.20", DstPort: 80, Protocol: "TCP", Direction: "egress", Node: "node-1", Observed: t0},
		// Workload -> Service IP without BackendIP (resolved to Service)
		{SrcIP: "10.0.1.10", DstIP: "10.96.0.10", DstPort: 80, Protocol: "TCP", Direction: "egress", Node: "node-1", Observed: t0},
	})

	for _, e := range st.Snapshot().Edges {
		if strings.HasPrefix(e.ID, "inferred:workload:") || e.Origin == "inferred" {
			t.Fatalf("expected no inferred workload edge for non-Workload endpoints, got %+v", e)
		}
	}
}

func TestInferredWorkloadEdgeStableReplay(t *testing.T) {
	t0 := time.Now().UTC().Add(time.Second)
	idx := identity.New(64, time.Minute)
	st := New(nil, idx, nil, nil, 64, 64, 128, time.Minute)
	seedWorkloadTopology(st, t0)

	flow := model.Flow{
		SrcIP:     "10.0.1.10",
		DstIP:     "10.0.2.20",
		SrcPort:   42000,
		DstPort:   8080,
		Protocol:  "TCP",
		Direction: "egress",
		Node:      "node-1",
		Bytes:     128,
		Packets:   1,
		Observed:  t0,
	}

	st.Ingest(model.Agent{ID: "ag-1", LastSeen: t0}, []model.Flow{flow})
	snap1 := st.Snapshot()

	flow.Observed = t0.Add(time.Second)
	st.Ingest(model.Agent{ID: "ag-1", LastSeen: t0.Add(time.Second)}, []model.Flow{flow})

	deltas, ok := st.Since(snap1.Epoch, snap1.Sequence, 64)
	if !ok {
		t.Fatal("expected Since to succeed")
	}
	for _, d := range deltas {
		if d.Type == "edge_upsert" && (d.ID == "inferred:workload:dep-web->dep-api" || d.ID == "observed:pod-web-1->pod-api-1") {
			t.Fatalf("expected stable replay without duplicate edge_upsert, got %+v", d)
		}
	}
}

func TestInferredWorkloadEdgeReferenceSurvivalAndEviction(t *testing.T) {
	t0 := time.Now().UTC().Add(time.Second)
	idx := identity.New(64, time.Minute)
	st := New(nil, idx, nil, nil, 64, 64, 128, 10*time.Second)
	seedWorkloadTopology(st, t0)

	// Two distinct ports produce two workload aggregate keys referencing the same inferred edge.
	st.Ingest(model.Agent{ID: "ag-1", LastSeen: t0}, []model.Flow{
		{SrcIP: "10.0.1.10", DstIP: "10.0.2.20", SrcPort: 40001, DstPort: 80, Protocol: "TCP", Direction: "egress", Node: "node-1", Observed: t0},
	})
	t1 := t0.Add(6 * time.Second)
	st.Ingest(model.Agent{ID: "ag-1", LastSeen: t1}, []model.Flow{
		{SrcIP: "10.0.1.10", DstIP: "10.0.2.20", SrcPort: 40002, DstPort: 443, Protocol: "TCP", Direction: "egress", Node: "node-1", Observed: t1},
	})

	// First flow expires at t0+11s; second flow is still alive so inferred edge must survive.
	st.Prune(t0.Add(11 * time.Second))
	if _, ok := findEdgeByID(st.Snapshot().Edges, "inferred:workload:dep-web->dep-api"); !ok {
		t.Fatal("expected inferred workload edge to survive while second flow reference remains")
	}

	// Second flow expires at t1+11s; inferred edge must now be removed.
	st.Prune(t1.Add(11 * time.Second))
	if _, ok := findEdgeByID(st.Snapshot().Edges, "inferred:workload:dep-web->dep-api"); ok {
		t.Fatal("expected inferred workload edge to be removed after all references expired")
	}

	// Verify LRU eviction also cleans up inferred workload edge.
	evictStore := New(nil, identity.New(64, time.Minute), nil, nil, 64, 4, 128, time.Minute)
	seedWorkloadTopology(evictStore, t0)
	evictStore.Ingest(model.Agent{ID: "ag-1", LastSeen: t0}, []model.Flow{
		{SrcIP: "10.0.1.10", DstIP: "10.0.2.20", DstPort: 80, Protocol: "TCP", Direction: "egress", Node: "node-1", Observed: t0},
	})
	if _, ok := findEdgeByID(evictStore.Snapshot().Edges, "inferred:workload:dep-web->dep-api"); !ok {
		t.Fatal("expected inferred workload edge before LRU eviction")
	}
	// Trigger LRU eviction of the initial pod+workload+namespace+node aggregates.
	evictStore.Ingest(model.Agent{ID: "ag-1", LastSeen: t0.Add(time.Second)}, []model.Flow{
		{SrcIP: "10.0.1.10", DstIP: "8.8.8.8", DstPort: 53, Protocol: "UDP", Direction: "egress", Node: "node-1", Observed: t0.Add(time.Second)},
	})
	if _, ok := findEdgeByID(evictStore.Snapshot().Edges, "inferred:workload:dep-web->dep-api"); ok {
		t.Fatal("expected inferred workload edge to be removed when its flow aggregate is evicted")
	}
}

func TestInferredWorkloadEdgeDeleteEntityCleanup(t *testing.T) {
	t0 := time.Now().UTC().Add(time.Second)
	idx := identity.New(64, time.Minute)
	st := New(nil, idx, nil, nil, 64, 64, 128, time.Minute)
	seedWorkloadTopology(st, t0)

	st.Ingest(model.Agent{ID: "ag-1", LastSeen: t0}, []model.Flow{
		{SrcIP: "10.0.1.10", DstIP: "10.0.2.20", DstPort: 80, Protocol: "TCP", Direction: "egress", Node: "node-1", Observed: t0},
	})

	snapBefore := st.Snapshot()
	if _, ok := findEdgeByID(snapBefore.Edges, "inferred:workload:dep-web->dep-api"); !ok {
		t.Fatal("expected inferred workload edge before delete")
	}

	st.Delete("dep-api")
	snapAfter := st.Snapshot()
	if _, ok := findEdgeByID(snapAfter.Edges, "inferred:workload:dep-web->dep-api"); ok {
		t.Fatal("expected inferred workload edge removed on workload delete")
	}
	if _, ok := findEdgeByID(snapAfter.Edges, "observed:pod-web-1->pod-api-1"); !ok {
		t.Fatal("expected observed pod edge preserved when workload entity is deleted")
	}
	if len(snapAfter.Flows) != len(snapBefore.Flows) {
		t.Fatalf("expected historical flows preserved on entity delete, got %d want %d", len(snapAfter.Flows), len(snapBefore.Flows))
	}

	deltas, ok := st.Since(snapAfter.Epoch, snapBefore.Sequence, 64)
	if !ok {
		t.Fatal("expected Since to succeed")
	}
	var removedInferred bool
	for _, d := range deltas {
		if d.Type == "edge_remove" && d.ID == "inferred:workload:dep-web->dep-api" {
			removedInferred = true
		}
	}
	if !removedInferred {
		t.Fatalf("expected edge_remove delta for inferred workload edge, got %+v", deltas)
	}
}
