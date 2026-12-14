package state

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

type fakeGraph struct {
	mu    sync.Mutex
	edges map[string]model.Edge
}

func newFakeGraph() *fakeGraph {
	return &fakeGraph{edges: make(map[string]model.Edge)}
}

func (g *fakeGraph) Upsert(e model.Entity) []model.Delta {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e.OwnerUID == "" {
		return nil
	}
	id := fmt.Sprintf("owns:%s->%s", e.OwnerUID, e.UID)
	edge := model.Edge{
		ID:         id,
		From:       e.OwnerUID,
		To:         e.UID,
		Type:       "OWNS",
		Origin:     "declared",
		Evidence:   "owner_ref",
		Confidence: 1.0,
	}
	g.edges[id] = edge
	edgeCopy := edge
	return []model.Delta{{
		Type: "edge_upsert",
		ID:   id,
		Edge: &edgeCopy,
	}}
}

func (g *fakeGraph) Delete(uid string) []model.Delta {
	g.mu.Lock()
	defer g.mu.Unlock()
	var deltas []model.Delta
	for id, edge := range g.edges {
		if edge.From == uid || edge.To == uid {
			delete(g.edges, id)
			edgeCopy := edge
			deltas = append(deltas, model.Delta{
				Type: "edge_remove",
				ID:   id,
				Edge: &edgeCopy,
			})
		}
	}
	return deltas
}

func (g *fakeGraph) Edges() []model.Edge {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]model.Edge, 0, len(g.edges))
	for _, e := range g.edges {
		out = append(out, e)
	}
	return out
}

type fakeIndex struct {
	mu      sync.Mutex
	ipToUID map[string]string
	uidToIP map[string]string
}

func newFakeIndex() *fakeIndex {
	return &fakeIndex{
		ipToUID: make(map[string]string),
		uidToIP: make(map[string]string),
	}
}

func (idx *fakeIndex) Upsert(e model.Entity, _ time.Time) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if oldIP, ok := idx.uidToIP[e.UID]; ok {
		delete(idx.ipToUID, oldIP)
	}
	if len(e.IPs) > 0 {
		idx.ipToUID[e.IPs[0]] = e.UID
		idx.uidToIP[e.UID] = e.IPs[0]
	}
}

func (idx *fakeIndex) Delete(uid string, _ time.Time) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if ip, ok := idx.uidToIP[uid]; ok {
		delete(idx.ipToUID, ip)
		delete(idx.uidToIP, uid)
	}
}

func (idx *fakeIndex) Resolve(f model.Flow) []model.Aggregate {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	src, ok := idx.ipToUID[f.SrcIP]
	if !ok {
		src = "ip:" + f.SrcIP
	}
	dst, ok := idx.ipToUID[f.DstIP]
	if !ok {
		dst = "ip:" + f.DstIP
	}
	podKey := fmt.Sprintf("pod:%s->%s:%d/%s", src, dst, f.DstPort, f.Protocol)
	svcKey := fmt.Sprintf("workload:%s->%s", src, dst)
	return []model.Aggregate{
		{
			Key:        podKey,
			Level:      "pod",
			From:       src,
			To:         dst,
			Evidence:   "ebpf_cgroup",
			Confidence: 0.95,
			Flow:       f,
		},
		{
			Key:        svcKey,
			Level:      "workload",
			From:       src,
			To:         dst,
			Evidence:   "rollup",
			Confidence: 0.9,
			Flow:       f,
		},
	}
}

type fakeClassifier struct{}

func (fakeClassifier) Classify(e model.Entity) model.Asset {
	if e.AssetHint != "" {
		return model.Asset{
			AssetID:              e.AssetHint,
			Category:             "database",
			MatchedRule:          "hint",
			Evidence:             "asset_hint",
			ClassificationSource: "fake",
			Confidence:           1.0,
		}
	}
	return model.Asset{}
}

func fakeChanges(prev, curr *model.Entity, now time.Time) []model.Event {
	if prev == nil && curr != nil {
		return []model.Event{{
			UID:      curr.UID,
			Type:     "created",
			Source:   "state",
			Current:  curr.Phase,
			Observed: now,
		}}
	}
	if prev != nil && curr == nil {
		return []model.Event{{
			UID:      prev.UID,
			Type:     "deleted",
			Source:   "state",
			Previous: prev.Phase,
			Observed: now,
		}}
	}
	if prev != nil && curr != nil && prev.Phase != curr.Phase {
		return []model.Event{{
			UID:      curr.UID,
			Type:     "phase_changed",
			Source:   "state",
			Previous: prev.Phase,
			Current:  curr.Phase,
			Observed: now,
		}}
	}
	return nil
}

func TestEntityLifecycleClassifyContainersAndCaps(t *testing.T) {
	g := newFakeGraph()
	idx := newFakeIndex()
	st := New(g, idx, fakeClassifier{}, fakeChanges, 5, 10, 32, time.Minute)

	// Upsert a Workload (classified) and a Pod with two containers.
	st.Upsert(model.Entity{
		UID:             "wl-1",
		Kind:            "Workload",
		Name:            "postgres",
		Namespace:       "default",
		ResourceVersion: "1",
		AssetHint:       "postgresql",
	})
	st.Upsert(model.Entity{
		UID:             "pod-1",
		Kind:            "Pod",
		Name:            "postgres-0",
		Namespace:       "default",
		NodeName:        "node-1",
		OwnerUID:        "wl-1",
		Phase:           "Pending",
		ResourceVersion: "10",
		ServiceAccount:  "db-sa",
		IPs:             []string{"10.0.0.1"},
		Containers: []model.Container{
			{Name: "db", Image: "postgres:16", State: "waiting", Ready: false},
			{Name: "sidecar", Image: "exporter:1", State: "running", Ready: true},
		},
	})

	snap := st.Snapshot()
	if snap.Epoch == "" {
		t.Fatal("expected non-empty random epoch")
	}
	// Entities: wl-1, pod-1, 2 derived containers = 4.
	if len(snap.Entities) != 4 {
		t.Fatalf("expected 4 entities, got %d", len(snap.Entities))
	}

	var foundWL, foundC1 bool
	for _, e := range snap.Entities {
		if e.UID == "wl-1" {
			foundWL = true
			if e.Asset == nil || e.Asset.AssetID != "postgresql" {
				t.Fatalf("expected classified workload asset, got %+v", e.Asset)
			}
		}
		if e.UID == "container:pod-1:db" {
			foundC1 = true
			if e.Kind != "Container" || e.OwnerUID != "pod-1" {
				t.Fatalf("unexpected derived container: %+v", e)
			}
		}
	}
	if !foundWL || !foundC1 {
		t.Fatalf("missing expected entities: wl=%v c1=%v", foundWL, foundC1)
	}

	// Edges: 1 OWNS + 2 CONTAINS = 3.
	if len(snap.Edges) != 3 {
		t.Fatalf("expected 3 edges, got %d", len(snap.Edges))
	}

	// Skip unchanged ResourceVersion.
	seqBefore := snap.Sequence
	st.Upsert(model.Entity{
		UID:             "pod-1",
		Kind:            "Pod",
		Name:            "postgres-0",
		ResourceVersion: "10",
		Phase:           "Running", // should be ignored because RV matches
	})
	if st.Snapshot().Sequence != seqBefore {
		t.Fatal("expected unchanged ResourceVersion to be skipped")
	}

	// Update Pod with new RV and remove sidecar container.
	st.Upsert(model.Entity{
		UID:             "pod-1",
		Kind:            "Pod",
		Name:            "postgres-0",
		Namespace:       "default",
		NodeName:        "node-1",
		OwnerUID:        "wl-1",
		Phase:           "Running",
		ResourceVersion: "11",
		ServiceAccount:  "db-sa",
		IPs:             []string{"10.0.0.1"},
		Containers: []model.Container{
			{Name: "db", Image: "postgres:16", State: "running", Ready: true},
		},
	})
	snap = st.Snapshot()
	if len(snap.Entities) != 3 {
		t.Fatalf("expected 3 entities after container removal, got %d", len(snap.Entities))
	}

	// Entity cap test (maxEntities=5; currently 3 entities).
	st.Upsert(model.Entity{UID: "svc-1", Kind: "Service", Name: "s1"})
	st.Upsert(model.Entity{UID: "svc-2", Kind: "Service", Name: "s2"})
	st.Upsert(model.Entity{UID: "svc-3", Kind: "Service", Name: "s3"}) // exceeds cap 5
	if st.Dropped() != 1 {
		t.Fatalf("expected Dropped() == 1 on entity cap, got %d", st.Dropped())
	}

	// Delete pod-1 and verify derived container and edges are removed.
	st.Delete("pod-1")
	snap = st.Snapshot()
	for _, e := range snap.Entities {
		if e.UID == "pod-1" || e.UID == "container:pod-1:db" {
			t.Fatalf("expected pod and derived container deleted, still found %s", e.UID)
		}
	}
	if len(snap.Edges) != 0 {
		t.Fatalf("expected 0 edges after pod deletion, got %d", len(snap.Edges))
	}
}

func TestBind(t *testing.T) {
	st := New(newFakeGraph(), newFakeIndex(), nil, nil, 10, 10, 16, time.Minute)

	st.Upsert(model.Entity{
		UID:            "pod-ok",
		Kind:           "Pod",
		Phase:          "Running",
		NodeName:       "node-a",
		ServiceAccount: "agent-sa",
	})
	st.Upsert(model.Entity{
		UID:            "pod-term",
		Kind:           "Pod",
		Phase:          "Running",
		Terminating:    true,
		NodeName:       "node-a",
		ServiceAccount: "agent-sa",
	})
	st.Upsert(model.Entity{
		UID:            "pod-pending",
		Kind:           "Pod",
		Phase:          "Pending",
		NodeName:       "node-a",
		ServiceAccount: "agent-sa",
	})
	st.Upsert(model.Entity{
		UID:            "wl-1",
		Kind:           "Workload",
		Phase:          "Running",
		NodeName:       "node-a",
		ServiceAccount: "agent-sa",
	})

	if !st.Bind("pod-ok", "node-a", "agent-sa") {
		t.Fatal("expected live running pod with matching node/SA to bind")
	}
	if st.Bind("pod-ok", "node-b", "agent-sa") {
		t.Fatal("expected mismatched node to fail bind")
	}
	if st.Bind("pod-ok", "node-a", "other-sa") {
		t.Fatal("expected mismatched SA to fail bind")
	}
	if st.Bind("pod-term", "node-a", "agent-sa") {
		t.Fatal("expected terminating pod to fail bind")
	}
	if st.Bind("pod-pending", "node-a", "agent-sa") {
		t.Fatal("expected non-running pod to fail bind")
	}
	if st.Bind("wl-1", "node-a", "agent-sa") {
		t.Fatal("expected non-pod entity to fail bind")
	}
	if st.Bind("missing", "node-a", "agent-sa") {
		t.Fatal("expected missing entity to fail bind")
	}
}

func TestFlowsAggregationEvictionObservedEdgesAndTTL(t *testing.T) {
	g := newFakeGraph()
	idx := newFakeIndex()
	// maxFlows = 3: pod+workload for flow1 (2) + flow2 pushes out LRU.
	st := New(g, idx, nil, nil, 20, 4, 64, 10*time.Second)

	t0 := time.Unix(1000, 0).UTC()
	st.Upsert(model.Entity{
		UID:            "pod-src",
		Kind:           "Pod",
		Name:           "src",
		Phase:          "Running",
		NodeName:       "node-1",
		ServiceAccount: "sa",
		IPs:            []string{"10.0.0.2"},
	})

	ag := model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 2, LastSeen: t0}
	f1 := model.Flow{SrcIP: "10.0.0.2", DstIP: "8.8.8.8", DstPort: 53, Protocol: "UDP", Bytes: 100, Packets: 1, Observed: t0}
	st.Ingest(ag, []model.Flow{f1})

	// Same agent heartbeat with cumulative Lost=2 should not double-count; Lost=5 adds 3.
	ag.Lost = 2
	st.Ingest(ag, []model.Flow{f1})
	ag.Lost = 5
	st.Ingest(ag, nil)

	if st.Dropped() != 5 {
		t.Fatalf("expected Dropped() == 5 from agent lost, got %d", st.Dropped())
	}

	snap := st.Snapshot()
	if len(snap.Flows) != 2 {
		t.Fatalf("expected 2 aggregated flows (pod + workload), got %d", len(snap.Flows))
	}
	for _, fl := range snap.Flows {
		if fl.Flow.Bytes != 200 || fl.Flow.Packets != 2 {
			t.Fatalf("expected aggregated bytes=200 packets=2, got %+v", fl.Flow)
		}
	}

	// Verify ExternalEndpoint and OBSERVED_NETWORK_FLOW edge exist.
	var hasExt, hasObsEdge bool
	for _, e := range snap.Entities {
		if e.UID == "ip:8.8.8.8" && e.Kind == "ExternalEndpoint" {
			hasExt = true
		}
	}
	for _, ed := range snap.Edges {
		if ed.Type == "OBSERVED_NETWORK_FLOW" && ed.From == "pod-src" && ed.To == "ip:8.8.8.8" && ed.Confidence == 0.95 {
			hasObsEdge = true
		}
	}
	if !hasExt || !hasObsEdge {
		t.Fatalf("expected ExternalEndpoint (%v) and OBSERVED_NETWORK_FLOW edge (%v)", hasExt, hasObsEdge)
	}

	// Add two more distinct flows (4 more aggregates -> exceeds maxFlows=4, evicts 2 LRU).
	t1 := t0.Add(2 * time.Second)
	ag.LastSeen = t1
	f2 := model.Flow{SrcIP: "10.0.0.2", DstIP: "1.1.1.1", DstPort: 443, Protocol: "TCP", Bytes: 50, Packets: 1, Observed: t1}
	f3 := model.Flow{SrcIP: "10.0.0.2", DstIP: "9.9.9.9", DstPort: 443, Protocol: "TCP", Bytes: 60, Packets: 1, Observed: t1}
	st.Ingest(ag, []model.Flow{f2, f3})

	if len(st.Snapshot().Flows) != 4 {
		t.Fatalf("expected flow count capped at 4, got %d", len(st.Snapshot().Flows))
	}
	if st.Dropped() < 7 {
		t.Fatalf("expected Dropped() >= 7 after evictions, got %d", st.Dropped())
	}

	// Prune after TTL (t1 + 11s): all flows and agent should expire, plus ExternalEndpoints.
	st.Prune(t1.Add(11 * time.Second))
	snap = st.Snapshot()
	if len(snap.Flows) != 0 {
		t.Fatalf("expected 0 flows after TTL prune, got %d", len(snap.Flows))
	}
	if len(snap.Agents) != 0 {
		t.Fatalf("expected 0 agents after TTL prune, got %d", len(snap.Agents))
	}
	for _, e := range snap.Entities {
		if e.Kind == "ExternalEndpoint" {
			t.Fatalf("expected ExternalEndpoint %s to be deleted on expiry", e.UID)
		}
	}
	for _, ed := range snap.Edges {
		if ed.Type == "OBSERVED_NETWORK_FLOW" {
			t.Fatalf("expected OBSERVED_NETWORK_FLOW edge %s to be deleted on expiry", ed.ID)
		}
	}
}

func TestReplayRingSinceAndGaps(t *testing.T) {
	st := New(nil, nil, nil, fakeChanges, 20, 20, 3, time.Minute)

	snap := st.Snapshot()
	epoch := snap.Epoch

	// Up-to-date at seq 0.
	if deltas, ok := st.Since(epoch, 0, 10); !ok || len(deltas) != 0 {
		t.Fatalf("expected empty ok=true at seq 0, got len=%d ok=%v", len(deltas), ok)
	}
	// Epoch mismatch.
	if _, ok := st.Since("wrong-epoch", 0, 10); ok {
		t.Fatal("expected false on epoch mismatch")
	}
	// Invalid future sequence.
	if _, ok := st.Since(epoch, 5, 10); ok {
		t.Fatal("expected false on future sequence")
	}

	// Emit 2 entities (each emits entity_upsert + lifecycle = 4 deltas total; ring cap = 3).
	st.Upsert(model.Entity{UID: "e1", Kind: "Pod", Phase: "Pending"})
	st.Upsert(model.Entity{UID: "e2", Kind: "Pod", Phase: "Running"})

	// Ring has sequences [2, 3, 4]. Sequence 1 was overwritten.
	if _, ok := st.Since(epoch, 0, 10); ok {
		t.Fatal("expected false on replay gap (after=0, oldest=2)")
	}
	// after=1 means caller wants >=2, which is in the ring.
	deltas, ok := st.Since(epoch, 1, 2)
	if !ok || len(deltas) != 2 {
		t.Fatalf("expected 2 limited deltas from after=1, got len=%d ok=%v", len(deltas), ok)
	}
	if deltas[0].Sequence != 2 || deltas[1].Sequence != 3 {
		t.Fatalf("unexpected delta sequences: %d, %d", deltas[0].Sequence, deltas[1].Sequence)
	}
	// Verify lifecycle event has monotonic sequence and non-empty ID.
	if deltas[0].Type != "lifecycle" || deltas[0].Event == nil || deltas[0].Event.ID == "" || deltas[0].Event.Sequence != 2 {
		t.Fatalf("unexpected lifecycle delta: %+v", deltas[0])
	}
}

func TestConcurrentAccessAndImmutability(t *testing.T) {
	st := New(newFakeGraph(), newFakeIndex(), fakeClassifier{}, fakeChanges, 50, 50, 64, 5*time.Second)

	var wg sync.WaitGroup
	for w := 0; w < 6; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				uid := fmt.Sprintf("pod-%d-%d", id, i%5)
				st.Upsert(model.Entity{
					UID:             uid,
					Kind:            "Pod",
					Name:            uid,
					Namespace:       "default",
					NodeName:        "node-1",
					ServiceAccount:  "sa",
					Phase:           "Running",
					ResourceVersion: fmt.Sprintf("%d", i+1),
					IPs:             []string{fmt.Sprintf("10.0.%d.%d", id, i%5)},
					Containers:      []model.Container{{Name: "app", State: "running", Ready: true}},
				})
				st.Bind(uid, "node-1", "sa")
				st.Ingest(
					model.Agent{ID: fmt.Sprintf("ag-%d", id), Node: "node-1", LastSeen: time.Now().UTC()},
					[]model.Flow{{
						SrcIP:    fmt.Sprintf("10.0.%d.%d", id, i%5),
						DstIP:    "1.1.1.1",
						DstPort:  443,
						Protocol: "TCP",
						Bytes:    100,
						Packets:  1,
					}},
				)
				snap := st.Snapshot()
				if len(snap.Entities) > 0 {
					snap.Entities[0].Name = "mutated"
				}
				_, _ = st.Since(snap.Epoch, snap.Sequence, 10)
				if i%10 == 0 {
					st.Prune(time.Now().UTC().Add(10 * time.Second))
					st.Delete(uid)
				}
			}
		}(w)
	}
	wg.Wait()
}

type prunableFakeIndex struct {
	*fakeIndex
	prunedAt []time.Time
}

func (p *prunableFakeIndex) Prune(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prunedAt = append(p.prunedAt, now)
}

func TestSnapshotSortedDeterministic(t *testing.T) {
	st := New(newFakeGraph(), newFakeIndex(), nil, nil, 50, 50, 64, time.Minute)
	t0 := time.Unix(1000, 0).UTC()

	// Insert entities, edges, flows, and agents in non-sorted order.
	for _, uid := range []string{"pod-c", "pod-a", "pod-b"} {
		st.Upsert(model.Entity{
			UID:        uid,
			Kind:       "Pod",
			Name:       uid,
			OwnerUID:   "wl-" + uid,
			IPs:        []string{"10.0.0." + uid[len(uid)-1:]},
			Containers: []model.Container{{Name: "app", State: "running", Ready: true}},
		})
	}
	st.Ingest(
		model.Agent{ID: "ag-z", Node: "node-z", LastSeen: t0},
		[]model.Flow{
			{SrcIP: "10.0.0.c", DstIP: "8.8.8.8", DstPort: 53, Protocol: "UDP", Bytes: 10, Packets: 1, Observed: t0},
			{SrcIP: "10.0.0.a", DstIP: "1.1.1.1", DstPort: 443, Protocol: "TCP", Bytes: 20, Packets: 1, Observed: t0},
		},
	)
	st.Ingest(model.Agent{ID: "ag-a", Node: "node-a", LastSeen: t0}, nil)
	st.Ingest(model.Agent{ID: "ag-m", Node: "node-m", LastSeen: t0}, nil)

	first := st.Snapshot()
	if !slices.IsSortedFunc(first.Entities, func(a, b model.Entity) int {
		if a.UID < b.UID {
			return -1
		}
		if a.UID > b.UID {
			return 1
		}
		return 0
	}) {
		t.Fatalf("entities not sorted by UID: %+v", first.Entities)
	}
	if !slices.IsSortedFunc(first.Edges, func(a, b model.Edge) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	}) {
		t.Fatalf("edges not sorted by ID: %+v", first.Edges)
	}
	if !slices.IsSortedFunc(first.Flows, func(a, b model.Aggregate) int {
		if a.Key < b.Key {
			return -1
		}
		if a.Key > b.Key {
			return 1
		}
		return 0
	}) {
		t.Fatalf("flows not sorted by Key: %+v", first.Flows)
	}
	if !slices.IsSortedFunc(first.Agents, func(a, b model.Agent) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	}) {
		t.Fatalf("agents not sorted by ID: %+v", first.Agents)
	}

	// Verify identical ordering across repeated calls (pagination stability).
	for i := 0; i < 20; i++ {
		next := st.Snapshot()
		if len(next.Entities) != len(first.Entities) || len(next.Edges) != len(first.Edges) ||
			len(next.Flows) != len(first.Flows) || len(next.Agents) != len(first.Agents) {
			t.Fatalf("snapshot length mismatch on iteration %d", i)
		}
		for j := range first.Entities {
			if next.Entities[j].UID != first.Entities[j].UID {
				t.Fatalf("entity order mismatch at %d: %s vs %s", j, next.Entities[j].UID, first.Entities[j].UID)
			}
		}
		for j := range first.Edges {
			if next.Edges[j].ID != first.Edges[j].ID {
				t.Fatalf("edge order mismatch at %d: %s vs %s", j, next.Edges[j].ID, first.Edges[j].ID)
			}
		}
		for j := range first.Flows {
			if next.Flows[j].Key != first.Flows[j].Key {
				t.Fatalf("flow order mismatch at %d: %s vs %s", j, next.Flows[j].Key, first.Flows[j].Key)
			}
		}
		for j := range first.Agents {
			if next.Agents[j].ID != first.Agents[j].ID {
				t.Fatalf("agent order mismatch at %d: %s vs %s", j, next.Agents[j].ID, first.Agents[j].ID)
			}
		}
	}
}

func TestPruneInvokesIndexPrune(t *testing.T) {
	idx := &prunableFakeIndex{fakeIndex: newFakeIndex()}
	st := New(nil, idx, nil, nil, 10, 10, 16, 10*time.Second)

	t1 := time.Unix(2000, 0).UTC()
	st.Prune(t1)

	idx.mu.Lock()
	defer idx.mu.Unlock()
	if len(idx.prunedAt) != 1 || !idx.prunedAt[0].Equal(t1) {
		t.Fatalf("expected index.Prune(%v) to be called once, got %v", t1, idx.prunedAt)
	}
}

func TestObservedEdgesSkipMissingEnds(t *testing.T) {
	t0 := time.Unix(1000, 0).UTC()

	t.Run("maxEntities hit for ExternalEndpoint", func(t *testing.T) {
		idx := newFakeIndex()
		st := New(nil, idx, nil, nil, 1, 10, 32, time.Minute)
		st.Upsert(model.Entity{
			UID: "pod-src", Kind: "Pod", Name: "src", IPs: []string{"10.0.0.1"},
		})

		// Entity cap is 1 (pod-src). ExternalEndpoint ip:8.8.8.8 will be dropped.
		st.Ingest(model.Agent{ID: "ag-1", LastSeen: t0}, []model.Flow{
			{SrcIP: "10.0.0.1", DstIP: "8.8.8.8", DstPort: 53, Protocol: "UDP", Bytes: 100, Packets: 1, Observed: t0},
		})

		snap := st.Snapshot()
		if len(snap.Entities) != 1 {
			t.Fatalf("expected 1 entity at cap, got %d", len(snap.Entities))
		}
		if len(snap.Edges) != 0 {
			t.Fatalf("expected no observed edge when endpoint entity was dropped, got %+v", snap.Edges)
		}
		if len(snap.Flows) != 2 {
			t.Fatalf("expected historical flow aggregates to be recorded, got %d", len(snap.Flows))
		}
		if st.Dropped() == 0 {
			t.Fatal("expected Dropped() > 0 when ExternalEndpoint hit maxEntities")
		}
	})

	t.Run("UID already deleted from store", func(t *testing.T) {
		idx := newFakeIndex()
		st := New(nil, idx, nil, nil, 10, 10, 32, time.Minute)

		st.Upsert(model.Entity{UID: "pod-src", Kind: "Pod", Name: "src", IPs: []string{"10.0.0.1"}})
		st.Upsert(model.Entity{UID: "pod-dst", Kind: "Pod", Name: "dst", IPs: []string{"10.0.0.2"}})
		st.Delete("pod-dst")

		// Re-seed stale IP->UID mapping in index to simulate historical resolution after delete.
		idx.Upsert(model.Entity{UID: "pod-dst", IPs: []string{"10.0.0.2"}}, t0)

		st.Ingest(model.Agent{ID: "ag-1", LastSeen: t0}, []model.Flow{
			{SrcIP: "10.0.0.1", DstIP: "10.0.0.2", DstPort: 80, Protocol: "TCP", Bytes: 50, Packets: 1, Observed: t0},
		})

		snap := st.Snapshot()
		if len(snap.Edges) != 0 {
			t.Fatalf("expected no observed edge when target UID is missing, got %+v", snap.Edges)
		}
		if len(snap.Flows) != 2 {
			t.Fatalf("expected flow aggregates to be preserved, got %d", len(snap.Flows))
		}
	})
}

func TestDeleteEntityRemovesObservedEdgesPreservesFlows(t *testing.T) {
	idx := newFakeIndex()
	st := New(newFakeGraph(), idx, nil, nil, 20, 20, 64, 10*time.Second)
	t0 := time.Unix(1000, 0).UTC()

	st.Upsert(model.Entity{UID: "pod-a", Kind: "Pod", Name: "a", IPs: []string{"10.0.0.1"}})
	st.Upsert(model.Entity{UID: "pod-b", Kind: "Pod", Name: "b", IPs: []string{"10.0.0.2"}})

	st.Ingest(model.Agent{ID: "ag-1", LastSeen: t0}, []model.Flow{
		{SrcIP: "10.0.0.1", DstIP: "10.0.0.2", DstPort: 80, Protocol: "TCP", Bytes: 100, Packets: 2, Observed: t0},
		{SrcIP: "10.0.0.1", DstIP: "8.8.8.8", DstPort: 53, Protocol: "UDP", Bytes: 60, Packets: 1, Observed: t0},
		{SrcIP: "10.0.0.2", DstIP: "1.1.1.1", DstPort: 443, Protocol: "TCP", Bytes: 200, Packets: 3, Observed: t0},
	})

	snap := st.Snapshot()
	if len(snap.Edges) != 3 {
		t.Fatalf("expected 3 observed edges before delete, got %d", len(snap.Edges))
	}
	if len(snap.Flows) != 6 {
		t.Fatalf("expected 6 flow aggregates before delete, got %d", len(snap.Flows))
	}

	seqBeforeDelete := snap.Sequence
	st.Delete("pod-a")
	snap = st.Snapshot()

	// Only pod-b -> ip:1.1.1.1 should remain.
	if len(snap.Edges) != 1 || snap.Edges[0].ID != "observed:pod-b->ip:1.1.1.1" {
		t.Fatalf("expected only pod-b->ip:1.1.1.1 edge remaining, got %+v", snap.Edges)
	}
	// Historical flow aggregates must be preserved.
	if len(snap.Flows) != 6 {
		t.Fatalf("expected all 6 historical flow aggregates preserved, got %d", len(snap.Flows))
	}

	// Verify edge_remove deltas were emitted for both pod-a incident edges.
	deltas, ok := st.Since(snap.Epoch, seqBeforeDelete, 20)
	if !ok {
		t.Fatal("expected Since to succeed")
	}
	removedEdges := make(map[string]bool)
	for _, d := range deltas {
		if d.Type == "edge_remove" {
			removedEdges[d.ID] = true
		}
	}
	if !removedEdges["observed:pod-a->pod-b"] || !removedEdges["observed:pod-a->ip:8.8.8.8"] {
		t.Fatalf("expected edge_remove deltas for pod-a incident edges, got %v", removedEdges)
	}

	// Subsequent TTL prune should clean up flows, remaining edge, and ExternalEndpoints cleanly.
	st.Prune(t0.Add(11 * time.Second))
	snap = st.Snapshot()
	if len(snap.Flows) != 0 || len(snap.Edges) != 0 {
		t.Fatalf("expected 0 flows and 0 edges after prune, got flows=%d edges=%d", len(snap.Flows), len(snap.Edges))
	}
}

func TestControlPlaneRoleIsCopiedOnIngressSnapshotAndReplay(t *testing.T) {
	st := New(nil, nil, nil, nil, 10, 10, 16, time.Minute)
	role := true
	initial := st.Snapshot()
	st.Upsert(model.Entity{UID: "node-1", Kind: "Node", Name: "role-tested", ControlPlane: &role})
	role = false
	snapshot := st.Snapshot()
	if len(snapshot.Entities) != 1 || snapshot.Entities[0].ControlPlane == nil || !*snapshot.Entities[0].ControlPlane {
		t.Fatal("ingress mutated role")
	}
	*snapshot.Entities[0].ControlPlane = false
	for i := range 2 {
		deltas, ok := st.Since(initial.Epoch, initial.Sequence, 16)
		if !ok || len(deltas) != 1 || deltas[0].Entity == nil || deltas[0].Entity.ControlPlane == nil || !*deltas[0].Entity.ControlPlane {
			t.Fatalf("role in replay changed during read %d", i)
		}
		*deltas[0].Entity.ControlPlane = false
	}
	if !*st.Snapshot().Entities[0].ControlPlane {
		t.Fatal("snapshot or replay mutated stored role")
	}
}
