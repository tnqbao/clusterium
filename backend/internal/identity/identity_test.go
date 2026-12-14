package identity

import (
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

func findLevel(aggs []model.Aggregate, level string) (model.Aggregate, bool) {
	for _, a := range aggs {
		if a.Level == level {
			return a, true
		}
	}
	return model.Aggregate{}, false
}

func TestIPReuseTimestampAndHistoryBounds(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	idx := New(2, 10*time.Minute)

	idx.Upsert(model.Entity{UID: "pod-1", Kind: "Pod", Namespace: "app", NodeName: "node-a", IPs: []string{"10.244.1.5"}}, t0)
	idx.Delete("pod-1", t0.Add(2*time.Minute))

	idx.Upsert(model.Entity{UID: "pod-2", Kind: "Pod", Namespace: "app", NodeName: "node-b", IPs: []string{"10.244.1.5"}}, t0.Add(4*time.Minute))
	idx.Delete("pod-2", t0.Add(6*time.Minute))

	idx.Upsert(model.Entity{UID: "pod-3", Kind: "Pod", Namespace: "app", NodeName: "node-c", IPs: []string{"10.244.1.5"}}, t0.Add(8*time.Minute))

	// Late observation during pod-2's interval resolves to pod-2.
	aggs := idx.Resolve(model.Flow{
		SrcIP: "10.244.1.5", DstIP: "8.8.8.8", Protocol: "tcp", SrcPort: 50001, DstPort: 443,
		Observed: t0.Add(5 * time.Minute),
	})
	podAgg, ok := findLevel(aggs, "pod")
	if !ok || podAgg.From != "pod-2" || podAgg.To != "ip:8.8.8.8" {
		t.Fatalf("expected pod-2 -> ip:8.8.8.8, got %+v", podAgg)
	}

	// Gap between pod-2 delete (6m) and pod-3 create (8m) must not guess.
	gapAggs := idx.Resolve(model.Flow{
		SrcIP: "10.244.1.5", DstIP: "8.8.8.8", Protocol: "TCP", SrcPort: 50002, DstPort: 443,
		Observed: t0.Add(7 * time.Minute),
	})
	gapPod, _ := findLevel(gapAggs, "pod")
	if gapPod.From != "ip:10.244.1.5" {
		t.Fatalf("expected unresolved ip during gap, got %q", gapPod.From)
	}

	// TTL eviction: advance past pod-1 and pod-2 TTL (10m after end).
	idx.Delete("pod-3", t0.Add(18*time.Minute))
	expiredAggs := idx.Resolve(model.Flow{
		SrcIP: "10.244.1.5", DstIP: "8.8.8.8", Protocol: "TCP", SrcPort: 50003, DstPort: 443,
		Observed: t0.Add(1 * time.Minute),
	})
	expPod, _ := findLevel(expiredAggs, "pod")
	if expPod.From != "ip:10.244.1.5" {
		t.Fatalf("expected expired history to be evicted, got %q", expPod.From)
	}

	// History limit bound: only 2 intervals retained after 3 deletes.
	idx2 := New(2, 0)
	for i, uid := range []string{"p1", "p2", "p3"} {
		start := t0.Add(time.Duration(i*2) * time.Minute)
		idx2.Upsert(model.Entity{UID: uid, Kind: "Pod", IPs: []string{"10.0.0.1"}}, start)
		idx2.Delete(uid, start.Add(time.Minute))
	}
	// p1 should be evicted by historyLimit=2, p2 still present.
	oldAgg, _ := findLevel(idx2.Resolve(model.Flow{SrcIP: "10.0.0.1", DstIP: "1.1.1.1", Observed: t0.Add(30 * time.Second)}), "pod")
	if oldAgg.From != "ip:10.0.0.1" {
		t.Fatalf("expected p1 evicted by historyLimit, got %q", oldAgg.From)
	}
	keptAgg, _ := findLevel(idx2.Resolve(model.Flow{SrcIP: "10.0.0.1", DstIP: "1.1.1.1", Observed: t0.Add(150 * time.Second)}), "pod")
	if keptAgg.From != "p2" {
		t.Fatalf("expected p2 retained, got %q", keptAgg.From)
	}
}

func TestOwnerChainAndRollupsIgnoreEphemeralSrcPort(t *testing.T) {
	t0 := time.Now()
	idx := New(8, time.Hour)

	idx.Upsert(model.Entity{UID: "deploy-web", Kind: "Deployment", Namespace: "prod"}, t0)
	idx.Upsert(model.Entity{UID: "rs-web", Kind: "ReplicaSet", Namespace: "prod", OwnerUID: "deploy-web"}, t0)
	idx.Upsert(model.Entity{
		UID: "pod-web-1", Kind: "Pod", Namespace: "prod", NodeName: "node-1", OwnerUID: "rs-web",
		IPs: []string{"2001:0db8::10"},
	}, t0)
	idx.Upsert(model.Entity{
		UID: "pod-db-1", Kind: "Pod", Namespace: "data", NodeName: "node-2", OwnerUID: "sts-db",
		IPs: []string{"2001:db8::20"},
	}, t0)

	f1 := model.Flow{
		SrcIP: "2001:db8::10", DstIP: "2001:db8::20", Protocol: "tcp",
		SrcPort: 41001, DstPort: 5432, Direction: "egress", Node: "node-1", Bytes: 120, Observed: t0,
	}
	f2 := f1
	f2.SrcPort = 41002

	a1 := idx.Resolve(f1)
	a2 := idx.Resolve(f2)

	w1, ok := findLevel(a1, "workload")
	w2, _ := findLevel(a2, "workload")
	if !ok || w1.From != "deploy-web" || w1.To != "sts-db" {
		t.Fatalf("unexpected workload rollup: %+v", w1)
	}
	if w1.Key != w2.Key {
		t.Fatalf("workload key should ignore ephemeral src port: %q vs %q", w1.Key, w2.Key)
	}

	ns1, ok := findLevel(a1, "namespace")
	if !ok || ns1.From != "ns:prod" || ns1.To != "ns:data" {
		t.Fatalf("unexpected namespace rollup: %+v", ns1)
	}
	node1, ok := findLevel(a1, "node")
	if !ok || node1.From != "node:node-1" || node1.To != "node:node-2" {
		t.Fatalf("unexpected node rollup: %+v", node1)
	}

	p1, _ := findLevel(a1, "pod")
	p2, _ := findLevel(a2, "pod")
	if p1.Key == p2.Key {
		t.Fatalf("pod key must include tuple/srcPort: %q", p1.Key)
	}
	if p1.Flow.Bytes != 120 || p1.Flow.SrcPort != 41001 {
		t.Fatalf("flow not retained on aggregate: %+v", p1.Flow)
	}
}

func TestAmbiguousHostNetworkAndCgroupDisambiguation(t *testing.T) {
	t0 := time.Now()
	idx := New(8, time.Hour)

	idx.Upsert(model.Entity{UID: "node-1", Kind: "Node", Name: "node-1", IPs: []string{"192.168.10.5"}}, t0)
	idx.Upsert(model.Entity{
		UID: "pod-host-1", Kind: "Pod", Namespace: "kube-system", NodeName: "node-1",
		HostNetwork: true, IPs: []string{"192.168.10.5"},
		Containers: []model.Container{{Name: "c1", CgroupID: 9001}},
	}, t0)

	// Without cgroup, shared node/hostNetwork IP is ambiguous.
	ambig, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "192.168.10.5", DstIP: "8.8.8.8", Protocol: "UDP", SrcPort: 53000, DstPort: 53, Node: "node-1", Observed: t0,
	}), "pod")
	if ambig.From != "ip:192.168.10.5" || ambig.Confidence >= 0.5 {
		t.Fatalf("expected ambiguous resolution with low confidence, got %+v", ambig)
	}

	// With cgroupID, exact hostNetwork pod is resolved.
	exact, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "192.168.10.5", DstIP: "8.8.8.8", Protocol: "UDP", SrcPort: 53000, DstPort: 53,
		Node: "node-1", CgroupID: 9001, Observed: t0,
	}), "pod")
	if exact.From != "pod-host-1" || exact.Confidence <= ambig.Confidence {
		t.Fatalf("expected cgroup disambiguation to pod-host-1 with higher confidence, got %+v", exact)
	}
}

func TestNodePortNATLoadBalancerAndEndpointSliceNoImpliedService(t *testing.T) {
	t0 := time.Now()
	idx := New(8, time.Hour)

	idx.Upsert(model.Entity{UID: "node-1", Kind: "Node", Name: "node-1", IPs: []string{"192.168.1.10"}}, t0)
	idx.Upsert(model.Entity{
		UID: "svc-api", Kind: "Service", Namespace: "app", ServiceType: "LoadBalancer",
		IPs:   []string{"10.96.0.10", "34.120.1.2"},
		Ports: []model.Port{{Protocol: "TCP", Port: 80, NodePort: 30080}},
	}, t0)
	idx.Upsert(model.Entity{UID: "pod-client", Kind: "Pod", Namespace: "app", NodeName: "node-1", IPs: []string{"10.244.0.2"}}, t0)
	idx.Upsert(model.Entity{UID: "pod-api-1", Kind: "Pod", Namespace: "app", NodeName: "node-1", IPs: []string{"10.244.0.9"}}, t0)

	// EndpointSlice for a headless service; must resolve targetUID without implying service.
	idx.Upsert(model.Entity{
		UID: "eps-headless", Kind: "EndpointSlice", Namespace: "app", ServiceName: "svc-headless",
		Endpoints: []model.Endpoint{{IP: "10.244.0.99", TargetUID: "pod-headless-1", NodeName: "node-1"}},
	}, t0)

	// NodePort without backend translation resolves to service.
	npAgg, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "203.0.113.4", DstIP: "192.168.1.10", Protocol: "TCP", SrcPort: 12345, DstPort: 30080, Observed: t0,
	}), "pod")
	if npAgg.From != "ip:203.0.113.4" || npAgg.To != "svc-api" {
		t.Fatalf("expected external -> NodePort svc-api, got %+v", npAgg)
	}

	// LoadBalancer/ClusterIP with NAT backend translation preserves original DstIP and resolves To backend.
	natAgg, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.244.0.2", DstIP: "34.120.1.2", BackendIP: "10.244.0.9",
		Protocol: "TCP", SrcPort: 40000, DstPort: 80, BackendPort: 8080, Observed: t0,
	}), "pod")
	if natAgg.From != "pod-client" || natAgg.To != "pod-api-1" || natAgg.Flow.DstIP != "34.120.1.2" {
		t.Fatalf("expected NAT backend pod-api-1 with preserved DstIP, got %+v", natAgg)
	}

	// Direct flow to EndpointSlice IP resolves to pod-headless-1, never svc-headless.
	epAgg, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.244.0.2", DstIP: "10.244.0.99", Protocol: "TCP", SrcPort: 40001, DstPort: 9000, Observed: t0,
	}), "pod")
	if epAgg.To != "pod-headless-1" {
		t.Fatalf("expected EndpointSlice target pod-headless-1, got %+v", epAgg)
	}

	// NAT to unknown backend must not guess across NAT.
	unkNat, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.244.0.2", DstIP: "10.96.0.10", BackendIP: "10.244.0.250",
		Protocol: "TCP", SrcPort: 40002, DstPort: 80, BackendPort: 8080, Observed: t0,
	}), "pod")
	if unkNat.To != "ip:10.244.0.250" {
		t.Fatalf("expected unknown NAT backend ip:10.244.0.250, got %q", unkNat.To)
	}
}

func TestGlobalHistoryCapChurnAndPrunePreservesActive(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ttl := 5 * time.Minute
	idx := New(2, ttl)

	// Keep one active pod with IP and cgroup throughout the churn.
	idx.Upsert(model.Entity{
		UID: "pod-active", Kind: "Pod", Namespace: "app", NodeName: "node-1",
		IPs:        []string{"10.250.0.1"},
		Containers: []model.Container{{Name: "c", CgroupID: 1}},
	}, t0)

	// Churn 20,000 unique pods (> defaultMaxRetiredHistory) with unique IPs and cgroups.
	const churnCount = 20000
	churnEnd := t0.Add(1 * time.Minute)
	for i := 0; i < churnCount; i++ {
		uid := "churn-" + string(rune('a'+i%26)) + "-" + time.Duration(i).String()
		ip := netipAddrFromInt(i)
		cg := uint64(100000 + i)
		idx.Upsert(model.Entity{
			UID: uid, Kind: "Pod", Namespace: "churn", NodeName: "node-2",
			IPs:        []string{ip},
			Containers: []model.Container{{Name: "c", CgroupID: cg}},
		}, t0)
		idx.Delete(uid, churnEnd)
	}

	if idx.globalHistory.len > defaultMaxRetiredHistory {
		t.Fatalf("globalHistory exceeded hard cap: got %d, want <= %d", idx.globalHistory.len, defaultMaxRetiredHistory)
	}
	if len(idx.byIP) > defaultMaxRetiredHistory+1 {
		t.Fatalf("byIP exceeded bounded cap: got %d", len(idx.byIP))
	}
	if len(idx.byCgroup) > defaultMaxRetiredHistory+1 {
		t.Fatalf("byCgroup exceeded bounded cap: got %d", len(idx.byCgroup))
	}

	// Prune after TTL with no new inventory; all retired buckets must be freed, active preserved.
	idx.Prune(churnEnd.Add(ttl + time.Second))
	if idx.globalHistory.len != 0 {
		t.Fatalf("expected globalHistory empty after Prune, got %d", idx.globalHistory.len)
	}
	if len(idx.byIP) != 1 {
		t.Fatalf("expected only active IP bucket after Prune, got %d", len(idx.byIP))
	}
	if len(idx.byCgroup) != 1 {
		t.Fatalf("expected only active cgroup bucket after Prune, got %d", len(idx.byCgroup))
	}

	activeAgg, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.250.0.1", DstIP: "8.8.8.8", Protocol: "TCP", SrcPort: 1234, DstPort: 443,
		CgroupID: 1, Node: "node-1", Observed: churnEnd.Add(ttl + time.Second),
	}), "pod")
	if activeAgg.From != "pod-active" {
		t.Fatalf("expected active pod preserved after Prune, got %+v", activeAgg)
	}

	// Verify explicit global limit + per-key historyLimit semantics together.
	idxSmall := NewWithGlobalLimit(2, 3, 0)
	for i, uid := range []string{"k1-a", "k1-b", "k1-c"} {
		start := t0.Add(time.Duration(i*2) * time.Minute)
		idxSmall.Upsert(model.Entity{UID: uid, Kind: "Pod", IPs: []string{"10.1.0.1"}}, start)
		idxSmall.Delete(uid, start.Add(time.Minute))
	}
	// Per-key limit=2 evicted k1-a, leaving k1-b and k1-c (2 global entries).
	if idxSmall.globalHistory.len != 2 {
		t.Fatalf("expected 2 global entries after per-key cap, got %d", idxSmall.globalHistory.len)
	}
	// Retiring 2 more unique keys pushes total to 4 > global limit 3, evicting k1-b.
	idxSmall.Upsert(model.Entity{UID: "k2", Kind: "Pod", IPs: []string{"10.1.0.2"}}, t0.Add(10*time.Minute))
	idxSmall.Delete("k2", t0.Add(11*time.Minute))
	idxSmall.Upsert(model.Entity{UID: "k3", Kind: "Pod", IPs: []string{"10.1.0.3"}}, t0.Add(12*time.Minute))
	idxSmall.Delete("k3", t0.Add(13*time.Minute))

	if idxSmall.globalHistory.len != 3 {
		t.Fatalf("expected globalHistory capped at 3, got %d", idxSmall.globalHistory.len)
	}
	evicted, _ := findLevel(idxSmall.Resolve(model.Flow{SrcIP: "10.1.0.1", DstIP: "1.1.1.1", Observed: t0.Add(150 * time.Second)}), "pod")
	if evicted.From != "ip:10.1.0.1" {
		t.Fatalf("expected k1-b evicted by global cap, got %q", evicted.From)
	}
	kept, _ := findLevel(idxSmall.Resolve(model.Flow{SrcIP: "10.1.0.1", DstIP: "1.1.1.1", Observed: t0.Add(270 * time.Second)}), "pod")
	if kept.From != "k1-c" {
		t.Fatalf("expected k1-c retained, got %q", kept.From)
	}
}

func netipAddrFromInt(n int) string {
	b2 := (n >> 16) & 0xff
	b3 := (n >> 8) & 0xff
	b4 := n & 0xff
	return "10." + itoa(b2) + "." + itoa(b3) + "." + itoa(b4)
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func TestSingleHostNetworkPodIPAmbiguousWithoutVerifiedCgroup(t *testing.T) {
	t0 := time.Now()
	idx := New(8, time.Hour)

	idx.Upsert(model.Entity{
		UID: "pod-host-only", Kind: "Pod", Namespace: "kube-system", NodeName: "node-x",
		HostNetwork: true, IPs: []string{"10.10.10.5"},
		Containers: []model.Container{{Name: "c1", CgroupID: 7777}},
	}, t0)
	idx.Upsert(model.Entity{
		UID: "pod-normal", Kind: "Pod", Namespace: "app", NodeName: "node-y",
		IPs: []string{"10.244.1.2"},
	}, t0)
	idx.Upsert(model.Entity{
		UID: "svc-host", Kind: "Service", Namespace: "kube-system",
		IPs: []string{"10.96.5.5"},
	}, t0)

	// Src IP alone (no cgroup) must not attribute to hostNetwork pod.
	srcNoCg, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.10.10.5", DstIP: "8.8.8.8", Protocol: "TCP", SrcPort: 50000, DstPort: 443,
		Node: "node-x", Observed: t0,
	}), "pod")
	if srcNoCg.From != "ip:10.10.10.5" || srcNoCg.Confidence >= 0.5 {
		t.Fatalf("expected single hostNetwork src IP without cgroup to be ambiguous, got %+v", srcNoCg)
	}

	// Src IP with mismatched node cgroup must not attribute to hostNetwork pod.
	srcWrongNode, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.10.10.5", DstIP: "8.8.8.8", Protocol: "TCP", SrcPort: 50001, DstPort: 443,
		Node: "node-other", CgroupID: 7777, Observed: t0,
	}), "pod")
	if srcWrongNode.From != "ip:10.10.10.5" || srcWrongNode.Confidence >= 0.5 {
		t.Fatalf("expected unverified node cgroup to remain ambiguous, got %+v", srcWrongNode)
	}

	// Src IP with verified cgroup attributes to hostNetwork pod.
	srcVerified, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.10.10.5", DstIP: "10.244.1.2", Protocol: "TCP", SrcPort: 50002, DstPort: 8080,
		Node: "node-x", CgroupID: 7777, Observed: t0,
	}), "pod")
	if srcVerified.From != "pod-host-only" || srcVerified.Confidence <= srcNoCg.Confidence {
		t.Fatalf("expected verified cgroup attribution to pod-host-only, got %+v", srcVerified)
	}

	// Dst IP alone must not attribute to hostNetwork pod.
	dstAmbig, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.244.1.2", DstIP: "10.10.10.5", Protocol: "TCP", SrcPort: 40000, DstPort: 8080,
		Observed: t0,
	}), "pod")
	if dstAmbig.To != "ip:10.10.10.5" || dstAmbig.Confidence >= 0.5 {
		t.Fatalf("expected single hostNetwork dst IP to be ambiguous, got %+v", dstAmbig)
	}

	// Backend IP alone must not attribute to hostNetwork pod.
	backendAmbig, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.244.1.2", DstIP: "10.96.5.5", BackendIP: "10.10.10.5",
		Protocol: "TCP", SrcPort: 40001, DstPort: 80, BackendPort: 8080, Observed: t0,
	}), "pod")
	if backendAmbig.To != "ip:10.10.10.5" || backendAmbig.Confidence >= 0.5 {
		t.Fatalf("expected single hostNetwork backend IP to be ambiguous, got %+v", backendAmbig)
	}
}

func TestIPReuseActiveAndOverlappingRetiredIsAmbiguous(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)
	idx := New(4, time.Hour)

	idx.Upsert(model.Entity{UID: "pod-old", Kind: "Pod", Namespace: "app", NodeName: "node-1", IPs: []string{"10.244.9.9"}}, t0)
	idx.Upsert(model.Entity{UID: "pod-new", Kind: "Pod", Namespace: "app", NodeName: "node-2", IPs: []string{"10.244.9.9"}}, t0.Add(2*time.Minute))
	idx.Delete("pod-old", t0.Add(5*time.Minute))

	// At t0+3m, pod-old is in retired history [0m, 5m) and pod-new is active [2m, inf).
	overlapSrc, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.244.9.9", DstIP: "8.8.8.8", Protocol: "TCP", SrcPort: 30001, DstPort: 443,
		Observed: t0.Add(3 * time.Minute),
	}), "pod")
	if overlapSrc.From != "ip:10.244.9.9" || overlapSrc.Confidence >= 0.5 {
		t.Fatalf("expected overlapping active+retired src IP to be ambiguous, got %+v", overlapSrc)
	}

	overlapDst, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "8.8.8.8", DstIP: "10.244.9.9", Protocol: "TCP", SrcPort: 443, DstPort: 8080,
		Observed: t0.Add(3 * time.Minute),
	}), "pod")
	if overlapDst.To != "ip:10.244.9.9" || overlapDst.Confidence >= 0.5 {
		t.Fatalf("expected overlapping active+retired dst IP to be ambiguous, got %+v", overlapDst)
	}

	// At t0+5m (after pod-old retired), only pod-new is active.
	afterOverlap, _ := findLevel(idx.Resolve(model.Flow{
		SrcIP: "10.244.9.9", DstIP: "8.8.8.8", Protocol: "TCP", SrcPort: 30002, DstPort: 443,
		Observed: t0.Add(5 * time.Minute),
	}), "pod")
	if afterOverlap.From != "pod-new" {
		t.Fatalf("expected pod-new after overlap ended, got %+v", afterOverlap)
	}
}
