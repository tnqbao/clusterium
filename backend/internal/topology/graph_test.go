package topology

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/tnqbao/clusterium/internal/model"
)

type deltaTracker struct {
	edges map[string]model.Edge
}

func newDeltaTracker() *deltaTracker {
	return &deltaTracker{edges: make(map[string]model.Edge)}
}

func (dt *deltaTracker) apply(t *testing.T, deltas []model.Delta) {
	t.Helper()
	for _, d := range deltas {
		if d.Entity != nil || d.Flow != nil || d.Agent != nil || d.Event != nil {
			t.Fatalf("unexpected non-edge payload in delta: %+v", d)
		}
		switch d.Type {
		case DeltaEdgeUpsert:
			if d.Edge == nil {
				t.Fatalf("edge_upsert missing Edge pointer: %+v", d)
			}
			if d.ID == "" || d.ID != d.Edge.ID {
				t.Fatalf("edge_upsert ID mismatch: delta=%q edge=%q", d.ID, d.Edge.ID)
			}
			if d.Edge.Origin != OriginDeclared {
				t.Fatalf("edge %q origin=%q, want %q", d.ID, d.Edge.Origin, OriginDeclared)
			}
			if d.Edge.Evidence == "" || d.Edge.Confidence <= 0 {
				t.Fatalf("edge %q missing evidence/confidence: %+v", d.ID, *d.Edge)
			}
			dt.edges[d.ID] = *d.Edge
		case DeltaEdgeRemove:
			if d.ID == "" {
				t.Fatalf("edge_remove missing ID: %+v", d)
			}
			if d.Edge != nil {
				t.Fatalf("edge_remove must not carry Edge pointer: %+v", d)
			}
			delete(dt.edges, d.ID)
		default:
			t.Fatalf("unexpected delta type %q", d.Type)
		}
	}
}

func (dt *deltaTracker) assertMatches(t *testing.T, g *Graph) {
	t.Helper()
	got := g.Edges()
	if len(got) != len(dt.edges) {
		t.Fatalf("delta-tracked edge count=%d, graph.Edges()=%d", len(dt.edges), len(got))
	}
	for _, e := range got {
		want, ok := dt.edges[e.ID]
		if !ok {
			t.Fatalf("graph edge %q missing from applied deltas", e.ID)
		}
		if !reflect.DeepEqual(e, want) {
			t.Fatalf("edge %q mismatch:\ngot:  %+v\nwant: %+v", e.ID, e, want)
		}
	}
}

func edgeKeySet(edges []model.Edge) map[string]model.Edge {
	out := make(map[string]model.Edge, len(edges))
	for _, e := range edges {
		out[e.ID] = e
	}
	return out
}

func TestAllEdgeTypesAndOutOfOrderResolution(t *testing.T) {
	entities := []model.Entity{
		{UID: "ns-prod", Kind: "Namespace", Name: "prod"},
		{UID: "ns-edge", Kind: "Namespace", Name: "edge"},
		{UID: "node-1", Kind: "Node", Name: "worker-1"},
		{UID: "deploy-1", Kind: "Deployment", Name: "api", Namespace: "prod"},
		{UID: "rs-1", Kind: "ReplicaSet", Name: "api-rs", Namespace: "prod", OwnerUID: "deploy-1"},
		{
			UID:       "pod-1",
			Kind:      "Pod",
			Name:      "api-0",
			Namespace: "prod",
			NodeName:  "worker-1",
			OwnerUID:  "rs-1",
			Labels:    map[string]string{"app": "api", "env": "prod"},
		},
		{
			UID:       "svc-1",
			Kind:      "Service",
			Name:      "api-svc",
			Namespace: "prod",
			Selector:  map[string]string{"app": "api", "env": "prod"},
		},
		{
			UID:         "es-1",
			Kind:        "EndpointSlice",
			Name:        "api-svc-abc",
			Namespace:   "prod",
			ServiceName: "api-svc",
			OwnerUID:    "svc-1",
			Endpoints: []model.Endpoint{
				{IP: "10.0.0.1", TargetUID: "pod-1"},
				{IP: "fd00::1", TargetUID: "pod-1"}, // duplicate target UID (dual-stack)
			},
		},
		{
			UID:       "ing-1",
			Kind:      "Ingress",
			Name:      "api-ing",
			Namespace: "prod",
			Backends:  []string{"api-svc:80", "api-svc"},
		},
		{
			UID:       "gw-1",
			Kind:      "HTTPRoute",
			Name:      "edge-route",
			Namespace: "edge",
			Backends:  []string{"prod/api-svc"},
		},
	}

	// Insert in forward order and reverse order; resulting graphs must be identical.
	gFwd := New()
	dtFwd := newDeltaTracker()
	for _, e := range entities {
		dtFwd.apply(t, gFwd.Upsert(e))
	}
	dtFwd.assertMatches(t, gFwd)

	gRev := New()
	dtRev := newDeltaTracker()
	for i := len(entities) - 1; i >= 0; i-- {
		dtRev.apply(t, gRev.Upsert(entities[i]))
	}
	dtRev.assertMatches(t, gRev)

	fwdEdges := gFwd.Edges()
	revEdges := gRev.Edges()
	if !reflect.DeepEqual(fwdEdges, revEdges) {
		t.Fatalf("out-of-order resolution mismatch:\nfwd=%+v\nrev=%+v", fwdEdges, revEdges)
	}

	wantEdges := []struct {
		edgeType string
		from     string
		to       string
	}{
		{EdgeContains, "ns-prod", "deploy-1"},
		{EdgeContains, "ns-prod", "rs-1"},
		{EdgeContains, "ns-prod", "pod-1"},
		{EdgeContains, "ns-prod", "svc-1"},
		{EdgeContains, "ns-prod", "es-1"},
		{EdgeContains, "ns-prod", "ing-1"},
		{EdgeContains, "ns-edge", "gw-1"},
		{EdgeOwnedBy, "rs-1", "deploy-1"},
		{EdgeOwnedBy, "pod-1", "rs-1"},
		{EdgeOwnedBy, "es-1", "svc-1"},
		{EdgeScheduledOn, "pod-1", "node-1"},
		{EdgeSelects, "svc-1", "pod-1"},
		{EdgeHasEndpoint, "svc-1", "es-1"},
		{EdgeHasEndpoint, "es-1", "pod-1"},
		{EdgeRoutesTo, "ing-1", "svc-1"},
		{EdgeExposedVia, "svc-1", "ing-1"},
		{EdgeRoutesTo, "gw-1", "svc-1"},
		{EdgeExposedVia, "svc-1", "gw-1"},
	}

	gotMap := edgeKeySet(fwdEdges)
	if len(gotMap) != len(wantEdges) {
		t.Fatalf("edge count=%d, want %d\nedges=%+v", len(gotMap), len(wantEdges), fwdEdges)
	}
	for _, w := range wantEdges {
		id := w.edgeType + ":" + w.from + "->" + w.to
		edge, ok := gotMap[id]
		if !ok {
			t.Errorf("missing expected edge %q", id)
			continue
		}
		if edge.Origin != OriginDeclared || edge.Evidence == "" || edge.Confidence != 1.0 {
			t.Errorf("edge %q metadata invalid: %+v", id, edge)
		}
	}
}

func TestSelectorRulesAndIsolation(t *testing.T) {
	g := New()
	dt := newDeltaTracker()

	podLabels := map[string]string{"app": "web", "empty": ""}
	svcSel := map[string]string{"app": "web", "empty": ""}

	dt.apply(t, g.Upsert(model.Entity{
		UID: "pod-1", Kind: "Pod", Name: "web-1", Namespace: "prod", Labels: podLabels,
	}))
	dt.apply(t, g.Upsert(model.Entity{
		UID: "pod-missing-key", Kind: "Pod", Name: "web-2", Namespace: "prod", Labels: map[string]string{"app": "web"},
	}))
	dt.apply(t, g.Upsert(model.Entity{
		UID: "pod-other-ns", Kind: "Pod", Name: "web-3", Namespace: "dev", Labels: map[string]string{"app": "web", "empty": ""},
	}))
	dt.apply(t, g.Upsert(model.Entity{
		UID: "svc-match", Kind: "Service", Name: "web", Namespace: "prod", Selector: svcSel,
	}))
	dt.apply(t, g.Upsert(model.Entity{
		UID: "svc-empty-sel", Kind: "Service", Name: "headless", Namespace: "prod", Selector: map[string]string{},
	}))

	// Caller mutating maps after Upsert must not corrupt graph indexes.
	podLabels["app"] = "mutated"
	svcSel["app"] = "mutated"

	dt.assertMatches(t, g)
	edges := g.Edges()
	if len(edges) != 1 || edges[0].ID != "SELECTS:svc-match->pod-1" {
		t.Fatalf("unexpected SELECTS edges: %+v", edges)
	}

	// Clearing selector removes dangling SELECTS edge.
	deltas := g.Upsert(model.Entity{
		UID: "svc-match", Kind: "Service", Name: "web", Namespace: "prod", Selector: nil,
	})
	dt.apply(t, deltas)
	dt.assertMatches(t, g)
	if len(deltas) != 1 || deltas[0].Type != DeltaEdgeRemove || deltas[0].ID != "SELECTS:svc-match->pod-1" {
		t.Fatalf("expected single SELECTS removal, got %+v", deltas)
	}
}

func TestIncrementalUpdatesDeletesAndCleanup(t *testing.T) {
	g := New()
	dt := newDeltaTracker()

	up := func(e model.Entity) []model.Delta {
		d := g.Upsert(e)
		dt.apply(t, d)
		dt.assertMatches(t, g)
		return d
	}
	del := func(uid string) []model.Delta {
		d := g.Delete(uid)
		dt.apply(t, d)
		dt.assertMatches(t, g)
		return d
	}

	// Empty / unknown UIDs are safe no-ops.
	if d := g.Upsert(model.Entity{}); len(d) != 0 {
		t.Fatalf("expected nil delta for empty UID upsert, got %+v", d)
	}
	if d := g.Delete(""); len(d) != 0 {
		t.Fatalf("expected nil delta for empty UID delete, got %+v", d)
	}
	if d := g.Delete("nonexistent"); len(d) != 0 {
		t.Fatalf("expected nil delta for unknown UID delete, got %+v", d)
	}

	up(model.Entity{UID: "ns-1", Kind: "Namespace", Name: "ns1"})
	up(model.Entity{UID: "ns-2", Kind: "Namespace", Name: "ns2"})
	up(model.Entity{UID: "node-1", Kind: "Node", Name: "n1"})
	up(model.Entity{UID: "node-2", Kind: "Node", Name: "n2"})
	up(model.Entity{UID: "rs-1", Kind: "ReplicaSet", Name: "rs1", Namespace: "ns1"})
	up(model.Entity{UID: "rs-2", Kind: "ReplicaSet", Name: "rs2", Namespace: "ns1"})
	pod := model.Entity{
		UID: "pod-1", Kind: "Pod", Name: "p1", Namespace: "ns1",
		NodeName: "n1", OwnerUID: "rs-1", Labels: map[string]string{"app": "a"},
	}
	up(pod)
	up(model.Entity{UID: "svc-a", Kind: "Service", Name: "svc-a", Namespace: "ns1", Selector: map[string]string{"app": "a"}})
	up(model.Entity{UID: "svc-b", Kind: "Service", Name: "svc-b", Namespace: "ns1", Selector: map[string]string{"app": "b"}})
	up(model.Entity{
		UID: "es-1", Kind: "EndpointSlice", Name: "es-1", Namespace: "ns1",
		Labels:    map[string]string{"kubernetes.io/service-name": "svc-a"},
		Endpoints: []model.Endpoint{{IP: "10.0.0.1", TargetUID: "pod-1"}},
	})
	up(model.Entity{UID: "ing-1", Kind: "Ingress", Name: "ing-1", Namespace: "ns1", Backends: []string{"svc-a"}})

	// Idempotent re-upsert (non-topology field change only) must emit zero deltas.
	podResync := pod
	podResync.Phase = "Running"
	podResync.ResourceVersion = "42"
	if d := up(podResync); len(d) != 0 {
		t.Fatalf("expected zero deltas on non-topology update, got %+v", d)
	}

	// Mutate Pod: change node, owner, and label.
	podMoved := pod
	podMoved.NodeName = "n2"
	podMoved.OwnerUID = "rs-2"
	podMoved.Labels = map[string]string{"app": "b"}
	d := up(podMoved)
	// Expect 3 removes (n1, rs-1, svc-a) and 3 upserts (n2, rs-2, svc-b); CONTAINS and HAS_ENDPOINT untouched.
	if len(d) != 6 {
		t.Fatalf("expected 6 deltas on pod update, got %d: %+v", len(d), d)
	}

	// Mutate Ingress backend from svc-a to svc-b.
	d = up(model.Entity{UID: "ing-1", Kind: "Ingress", Name: "ing-1", Namespace: "ns1", Backends: []string{"svc-b"}})
	if len(d) != 4 {
		t.Fatalf("expected 4 deltas (2 remove, 2 upsert) on ingress backend switch, got %d: %+v", len(d), d)
	}

	// Delete svc-b, verify dangling SELECTS, ROUTES_TO, EXPOSED_VIA, CONTAINS removed.
	del("svc-b")
	edges := edgeKeySet(g.Edges())
	for _, removedID := range []string{
		"CONTAINS:ns-1->svc-b",
		"SELECTS:svc-b->pod-1",
		"ROUTES_TO:ing-1->svc-b",
		"EXPOSED_VIA:svc-b->ing-1",
	} {
		if _, exists := edges[removedID]; exists {
			t.Errorf("dangling edge %q survived delete", removedID)
		}
	}

	// Re-insert svc-b and verify stable edge IDs are restored.
	up(model.Entity{UID: "svc-b", Kind: "Service", Name: "svc-b", Namespace: "ns1", Selector: map[string]string{"app": "b"}})
	edges = edgeKeySet(g.Edges())
	for _, restoredID := range []string{
		"CONTAINS:ns-1->svc-b",
		"SELECTS:svc-b->pod-1",
		"ROUTES_TO:ing-1->svc-b",
		"EXPOSED_VIA:svc-b->ing-1",
	} {
		if _, exists := edges[restoredID]; !exists {
			t.Errorf("expected edge %q to be restored", restoredID)
		}
	}

	// Delete all remaining entities and ensure zero residual state in indexes.
	for _, uid := range []string{"ns-1", "ns-2", "node-1", "node-2", "rs-1", "rs-2", "pod-1", "svc-a", "svc-b", "es-1", "ing-1"} {
		del(uid)
	}
	if len(g.Edges()) != 0 {
		t.Fatalf("expected 0 edges after deleting all entities, got %d", len(g.Edges()))
	}
	if len(g.nodes) != 0 || len(g.edges) != 0 || len(g.outgoing) != 0 || len(g.incoming) != 0 ||
		len(g.namespacesByName) != 0 || len(g.byNamespace) != 0 || len(g.byOwnerUID) != 0 ||
		len(g.nodesByName) != 0 || len(g.podsByNodeName) != 0 || len(g.podsByLabel) != 0 ||
		len(g.servicesBySelector) != 0 || len(g.servicesByName) != 0 || len(g.slicesByService) != 0 ||
		len(g.slicesByTargetUID) != 0 || len(g.routesByBackend) != 0 {
		t.Fatalf("non-empty internal index maps after deleting all entities")
	}
}

func buildScaleFixtures() []model.Entity {
	const (
		numNamespaces = 10
		numNodes      = 100
		numServices   = 1000
		numPods       = 5000
	)

	entities := make([]model.Entity, 0, numNamespaces+numNodes+numServices+numPods)
	for i := 0; i < numNamespaces; i++ {
		name := fmt.Sprintf("ns-%d", i)
		entities = append(entities, model.Entity{
			UID:  "uid-" + name,
			Kind: "Namespace",
			Name: name,
		})
	}
	for i := 0; i < numNodes; i++ {
		name := fmt.Sprintf("node-%d", i)
		entities = append(entities, model.Entity{
			UID:  "uid-" + name,
			Kind: "Node",
			Name: name,
		})
	}
	for i := 0; i < numServices; i++ {
		ns := fmt.Sprintf("ns-%d", i%numNamespaces)
		app := fmt.Sprintf("app-%d", i)
		entities = append(entities, model.Entity{
			UID:       fmt.Sprintf("uid-svc-%d", i),
			Kind:      "Service",
			Name:      fmt.Sprintf("svc-%d", i),
			Namespace: ns,
			Selector: map[string]string{
				"tier": "workload", // shared across all services
				"app":  app,        // distributed across 1,000 services
			},
		})
	}
	for i := 0; i < numPods; i++ {
		svcIdx := i % numServices
		ns := fmt.Sprintf("ns-%d", svcIdx%numNamespaces)
		entities = append(entities, model.Entity{
			UID:       fmt.Sprintf("uid-pod-%d", i),
			Kind:      "Pod",
			Name:      fmt.Sprintf("pod-%d", i),
			Namespace: ns,
			NodeName:  fmt.Sprintf("node-%d", i%numNodes),
			Labels: map[string]string{
				"tier": "workload",
				"app":  fmt.Sprintf("app-%d", svcIdx),
				"zone": fmt.Sprintf("zone-%d", i%3),
			},
		})
	}
	return entities
}

func verifyScaleEdgeCounts(tb testing.TB, g *Graph) {
	tb.Helper()
	counts := make(map[string]int)
	edges := g.Edges()
	for _, e := range edges {
		counts[e.Type]++
	}
	if counts[EdgeContains] != 6000 {
		tb.Fatalf("CONTAINS count=%d, want 6000", counts[EdgeContains])
	}
	if counts[EdgeScheduledOn] != 5000 {
		tb.Fatalf("SCHEDULED_ON count=%d, want 5000", counts[EdgeScheduledOn])
	}
	if counts[EdgeSelects] != 5000 {
		tb.Fatalf("SELECTS count=%d, want 5000", counts[EdgeSelects])
	}
	if len(edges) != 16000 {
		tb.Fatalf("total edge count=%d, want 16000", len(edges))
	}
}

func TestScale100Nodes1kServices5kPods(t *testing.T) {
	entities := buildScaleFixtures()

	gFwd := New()
	for _, e := range entities {
		gFwd.Upsert(e)
	}
	verifyScaleEdgeCounts(t, gFwd)

	gRev := New()
	for i := len(entities) - 1; i >= 0; i-- {
		gRev.Upsert(entities[i])
	}
	verifyScaleEdgeCounts(t, gRev)
}

func BenchmarkGraphScale100Nodes1kServices5kPods(b *testing.B) {
	entities := buildScaleFixtures()
	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		g := New()
		for _, e := range entities {
			g.Upsert(e)
		}
		if i == 0 {
			b.StopTimer()
			verifyScaleEdgeCounts(b, g)
			b.StartTimer()
		}
	}
}
