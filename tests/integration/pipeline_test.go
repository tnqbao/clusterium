package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	v1 "github.com/tnqbao/clusterium/api/proto/v1"
	"github.com/tnqbao/clusterium/assets"
	"github.com/tnqbao/clusterium/internal/classification"
	"github.com/tnqbao/clusterium/internal/httpapi"
	"github.com/tnqbao/clusterium/internal/identity"
	"github.com/tnqbao/clusterium/internal/ingest"
	"github.com/tnqbao/clusterium/internal/lifecycle"
	"github.com/tnqbao/clusterium/internal/model"
	"github.com/tnqbao/clusterium/internal/state"
	"github.com/tnqbao/clusterium/internal/topology"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

const (
	pipelineTimeout             = 10 * time.Second
	pipelineResponseLimit int64 = 16 << 20
	pipelineDeltaLimit          = 4096
)

type pipelineCursor struct {
	epoch    string
	sequence uint64
}

type wsEnvelope struct {
	Type     string          `json:"type"`
	Snapshot *model.Snapshot `json:"snapshot,omitempty"`
	Deltas   []model.Delta   `json:"deltas,omitempty"`
}

type pipelineEnv struct {
	store      *state.Store
	ingestSrv  *ingest.Server
	grpcClient v1.TelemetryClient
	httpSrv    *httptest.Server
	statusFn   func() map[string]bool
}

func newTestStore(t *testing.T, ttl time.Duration) *state.Store {
	t.Helper()
	classifier, err := classification.New(nil)
	if err != nil {
		t.Fatalf("classification.New: %v", err)
	}
	return state.New(
		topology.New(),
		identity.New(8, ttl),
		classifier,
		lifecycle.Changes,
		1024,
		4096,
		1024,
		ttl,
	)
}

func startBufconnIngest(t *testing.T, srv *ingest.Server) (v1.TelemetryClient, func()) {
	t.Helper()
	lis := bufconn.Listen(1024 * 1024)
	gs := grpc.NewServer()
	v1.RegisterTelemetryServer(gs, srv)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = gs.Serve(lis)
	}()

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		gs.Stop()
		_ = lis.Close()
		<-done
		t.Fatalf("grpc.NewClient: %v", err)
	}

	return v1.NewTelemetryClient(conn), func() {
		_ = conn.Close()
		gs.Stop()
		_ = lis.Close()
		<-done
	}
}

func defaultStatusFn() map[string]bool {
	return map[string]bool{
		"nodes":      true,
		"namespaces": true,
		"pods":       true,
		"services":   true,
	}
}

func startTestPipeline(t *testing.T, now time.Time) pipelineEnv {
	t.Helper()
	store := newTestStore(t, 5*time.Minute)
	seedClusterFixtures(store, now)

	// Test-only verifying callback enforcing state.Bind.
	verify := func(_ context.Context, token, node, agentID string) error {
		uid, sa, ok := strings.Cut(token, "|")
		if !ok || uid == "" || sa == "" || uid != agentID {
			return errors.New("invalid test token")
		}
		if !store.Bind(uid, node, sa) {
			return fmt.Errorf("state.Bind rejected uid=%s node=%s sa=%s", uid, node, sa)
		}
		return nil
	}

	ingestSrv := ingest.New(verify, store.Ingest)
	grpcClient, stopGRPC := startBufconnIngest(t, ingestSrv)
	t.Cleanup(stopGRPC)

	httpSrv := httptest.NewServer(httpapi.New(store, defaultStatusFn, assets.Manifest(), nil, 20*time.Millisecond))
	t.Cleanup(httpSrv.Close)

	return pipelineEnv{
		store:      store,
		ingestSrv:  ingestSrv,
		grpcClient: grpcClient,
		httpSrv:    httpSrv,
		statusFn:   defaultStatusFn,
	}
}

func makeNodeEntity(uid, ip string, now time.Time) model.Entity {
	ready := true
	ent := model.Entity{
		UID:             uid,
		Kind:            "Node",
		Name:            uid,
		Phase:           "Running",
		ResourceVersion: "1",
		Ready:           &ready,
		Created:         now,
	}
	if ip != "" {
		ent.IPs = []string{ip}
	}
	return ent
}

func makeNamespaceEntity(uid, name string, now time.Time) model.Entity {
	return model.Entity{
		UID:             uid,
		Kind:            "Namespace",
		Name:            name,
		ResourceVersion: "1",
		Created:         now,
	}
}

func makeDeploymentEntity(uid, name, ns, rv string, count int32, now time.Time) model.Entity {
	return model.Entity{
		UID:             uid,
		Kind:            "Workload",
		ResourceKind:    "Deployment",
		Name:            name,
		Namespace:       ns,
		ResourceVersion: rv,
		Desired:         &count,
		Replicas:        &count,
		Updated:         &count,
		Created:         now,
	}
}

func makeReplicaSetEntity(uid, name, ns, ownerUID string, count int32, now time.Time) model.Entity {
	return model.Entity{
		UID:             uid,
		Kind:            "Workload",
		ResourceKind:    "ReplicaSet",
		Name:            name,
		Namespace:       ns,
		OwnerUID:        ownerUID,
		ResourceVersion: "1",
		Desired:         &count,
		Replicas:        &count,
		Created:         now,
	}
}

func makeWebPodEntity(uid, name, nodeName, ip string, now time.Time, containers ...model.Container) model.Entity {
	ready := true
	return model.Entity{
		UID:             uid,
		Kind:            "Pod",
		Name:            name,
		Namespace:       "frontend",
		NodeName:        nodeName,
		OwnerUID:        "rs-web",
		Phase:           "Running",
		ResourceVersion: "1",
		ServiceAccount:  "web-sa",
		IPs:             []string{ip},
		Labels:          map[string]string{"app": "web"},
		Ready:           &ready,
		Created:         now,
		Containers:      containers,
	}
}

func makeAPIPodEntity(rv, appLabel string, now time.Time) model.Entity {
	ready := true
	return model.Entity{
		UID:             "pod-api-1",
		Kind:            "Pod",
		Name:            "api-1",
		Namespace:       "backend",
		NodeName:        "node-2",
		OwnerUID:        "rs-api",
		Phase:           "Running",
		ResourceVersion: rv,
		ServiceAccount:  "api-sa",
		IPs:             []string{"10.244.2.20"},
		Labels:          map[string]string{"app": appLabel},
		Ready:           &ready,
		Created:         now,
		Containers: []model.Container{
			{
				Name:     "postgres",
				Image:    "postgres:16",
				ID:       "ctr-api-1",
				State:    "running",
				Ready:    true,
				CgroupID: 2001,
			},
		},
	}
}

func makeAgentPodEntity(uid, name, nodeName, ip string, now time.Time) model.Entity {
	ready := true
	return model.Entity{
		UID:             uid,
		Kind:            "Pod",
		Name:            name,
		Namespace:       "clusterium",
		NodeName:        nodeName,
		Phase:           "Running",
		ResourceVersion: "1",
		ServiceAccount:  "clusterium-agent",
		IPs:             []string{ip},
		Ready:           &ready,
		Created:         now,
	}
}

func seedClusterFixtures(store *state.Store, now time.Time) {
	ready := true
	fixtures := []model.Entity{
		makeNodeEntity("node-1", "10.0.0.1", now),
		makeNodeEntity("node-2", "10.0.0.2", now),
		makeNamespaceEntity("ns-frontend", "frontend", now),
		makeNamespaceEntity("ns-backend", "backend", now),
		makeNamespaceEntity("ns-clusterium", "clusterium", now),
		makeDeploymentEntity("dep-web", "web", "frontend", "1", 1, now),
		makeReplicaSetEntity("rs-web", "web-rs", "frontend", "dep-web", 1, now),
		makeWebPodEntity("pod-web-1", "web-1", "node-1", "10.244.1.10", now, model.Container{
			Name:     "nginx",
			Image:    "nginx:1.25",
			ID:       "ctr-web-1",
			State:    "running",
			Ready:    true,
			CgroupID: 1001,
		}),
		makeDeploymentEntity("dep-api", "api", "backend", "1", 1, now),
		makeReplicaSetEntity("rs-api", "api-rs", "backend", "dep-api", 1, now),
		makeAPIPodEntity("1", "api", now),
		{
			UID:             "svc-api",
			Kind:            "Service",
			Name:            "api",
			Namespace:       "backend",
			ServiceType:     "ClusterIP",
			ResourceVersion: "1",
			IPs:             []string{"10.96.0.20"},
			Selector:        map[string]string{"app": "api"},
			Ports:           []model.Port{{Protocol: "TCP", Port: 5432}},
			Created:         now,
		},
		{
			UID:             "eps-api",
			Kind:            "EndpointSlice",
			Name:            "api-slice",
			Namespace:       "backend",
			ServiceName:     "api",
			ResourceVersion: "1",
			Endpoints: []model.Endpoint{
				{
					IP:        "10.244.2.20",
					TargetUID: "pod-api-1",
					NodeName:  "node-2",
					Ready:     &ready,
				},
			},
			Created: now,
		},
		makeAgentPodEntity("agent-pod-1", "clusterium-agent-1", "node-1", "10.244.1.2", now),
		makeAgentPodEntity("agent-pod-2", "clusterium-agent-2", "node-2", "10.244.2.2", now),
	}

	for _, ent := range fixtures {
		store.Upsert(ent)
	}
}

func dialWS(t *testing.T, baseURL, query string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/api/v1/stream"
	if query != "" {
		wsURL += "?" + query
	}
	ctx, cancel := context.WithTimeout(t.Context(), pipelineTimeout)
	defer cancel()
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
		}
		t.Fatalf("websocket.Dial(%s): %v", wsURL, err)
	}
	conn.SetReadLimit(pipelineResponseLimit)
	return conn
}

func readWSMessage(t *testing.T, conn *websocket.Conn, timeout time.Duration) wsEnvelope {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	var msg wsEnvelope
	if err := conn.ReadJSON(&msg); err != nil {
		t.Fatalf("ReadJSON: %v", err)
	}
	return msg
}

func getJSON[T any](t *testing.T, url string) T {
	t.Helper()
	client := &http.Client{Timeout: pipelineTimeout}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("build GET %s: %v", url, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, pipelineResponseLimit+1))
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	if int64(len(body)) > pipelineResponseLimit {
		t.Fatalf("response exceeds test capacity: %s", url)
	}
	var out T
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return out
}

func waitForDeltas(t *testing.T, conn *websocket.Conn, cursor *pipelineCursor, timeout time.Duration, pred func([]model.Delta) bool) []model.Delta {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var collected []model.Delta
	for time.Now().Before(deadline) {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatalf("SetReadDeadline: %v", err)
		}
		var msg wsEnvelope
		if err := conn.ReadJSON(&msg); err != nil {
			t.Fatalf("timed out waiting for expected WS deltas (%v); collected %d deltas: %+v", err, len(collected), collected)
		}
		if msg.Type != "deltas" || len(msg.Deltas) == 0 {
			t.Fatalf("expected nonempty deltas without resync, got type=%q", msg.Type)
		}
		if len(msg.Deltas) > pipelineDeltaLimit-len(collected) {
			t.Fatal("delta collection exceeds test capacity")
		}
		for _, d := range msg.Deltas {
			if d.Epoch != cursor.epoch || d.Sequence != cursor.sequence+1 {
				t.Fatalf("unexpected delta epoch/sequence: got %s/%d, want %s/%d", d.Epoch, d.Sequence, cursor.epoch, cursor.sequence+1)
			}
			cursor.sequence = d.Sequence
		}
		collected = append(collected, msg.Deltas...)
		if pred(collected) {
			return collected
		}
	}
	t.Fatalf("timed out waiting for expected WS deltas; collected %d deltas: %+v", len(collected), collected)
	return nil
}

func assertUnauthenticatedAgent(t *testing.T, client v1.TelemetryClient, now time.Time) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "bearer agent-pod-1|wrong-sa"))
	stream, err := client.StreamFlows(ctx)
	if err != nil {
		t.Fatalf("StreamFlows (unauth): %v", err)
	}
	err = stream.Send(&v1.Batch{
		AgentId:      "agent-pod-1",
		Node:         "node-1",
		Session:      "sess-bad",
		Capability:   "ebpf",
		Sequence:     1,
		Version:      1,
		SentUnixNano: now.UnixNano(),
	})
	if err == nil {
		_, err = stream.Recv()
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected Unauthenticated for wrong SA, got %v", err)
	}
}

func openAgentStream(t *testing.T, ctx context.Context, client v1.TelemetryClient, token string) v1.Telemetry_StreamFlowsClient {
	t.Helper()
	agentCtx := metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "bearer "+token))
	stream, err := client.StreamFlows(agentCtx)
	if err != nil {
		t.Fatalf("StreamFlows: %v", err)
	}
	return stream
}

func sendBatchAndExpectAck(t *testing.T, stream v1.Telemetry_StreamFlowsClient, batch *v1.Batch, label string) {
	t.Helper()
	if err := stream.Send(batch); err != nil {
		t.Fatalf("Send %s: %v", label, err)
	}
	ack, err := stream.Recv()
	if err != nil || ack == nil || ack.Sequence != batch.Sequence {
		t.Fatalf("Recv ack %s: ack=%+v err=%v", label, ack, err)
	}
}

func sendInitialFlowAndHeartbeat(t *testing.T, stream v1.Telemetry_StreamFlowsClient, now, flowTime time.Time) {
	t.Helper()
	flowBatch := &v1.Batch{
		AgentId:      "agent-pod-1",
		Node:         "node-1",
		Session:      "sess-node1-1",
		Capability:   "ebpf",
		Sequence:     1,
		Lost:         0,
		Version:      1,
		SentUnixNano: flowTime.UnixNano(),
		Flows: []*v1.Flow{
			{
				SrcIp:            "10.244.1.10",
				DstIp:            "10.244.2.20",
				Protocol:         "tcp",
				Direction:        "egress",
				SrcPort:          41000,
				DstPort:          5432,
				Bytes:            2048,
				Packets:          16,
				CgroupId:         1001,
				ObservedUnixNano: flowTime.UnixNano(),
			},
		},
	}

	sendBatchAndExpectAck(t, stream, flowBatch, "seq 1")
	// Duplicate retry (same session + sequence): must ACK without double counting.
	sendBatchAndExpectAck(t, stream, flowBatch, "duplicate seq 1")

	// Heartbeat (empty flows, updated capability & loss counter).
	sendBatchAndExpectAck(t, stream, &v1.Batch{
		AgentId:      "agent-pod-1",
		Node:         "node-1",
		Session:      "sess-node1-1",
		Capability:   "ebpf+conntrack",
		Sequence:     2,
		Lost:         1,
		Version:      1,
		SentUnixNano: now.UnixNano(),
	}, "heartbeat seq 2")
}

func assertPodFlowTotals(t *testing.T, baseURL string, ingestSrv *ingest.Server) {
	t.Helper()
	if got := ingestSrv.Accepted(); got != 1 {
		t.Fatalf("expected ingest Accepted() == 1 (no double count), got %d", got)
	}

	allFlows := getJSON[httpapi.ListResponse[model.Aggregate]](t, baseURL+"/api/v1/flows")
	var podFlows []model.Aggregate
	for _, f := range allFlows.Items {
		if f.From == "svc-api" || f.To == "svc-api" {
			t.Fatalf("flow resolution by UID must never imply Service: %+v", f)
		}
		if f.Level == "pod" {
			podFlows = append(podFlows, f)
		}
	}
	if len(podFlows) != 1 {
		t.Fatalf("expected 1 pod-level flow, got %d: %+v", len(podFlows), podFlows)
	}
	podFlow := podFlows[0]
	if podFlow.From != "pod-web-1" || podFlow.To != "pod-api-1" {
		t.Fatalf("expected pod-web-1 -> pod-api-1 (never Service), got %s -> %s", podFlow.From, podFlow.To)
	}
	if podFlow.Flow.Bytes != 2048 || podFlow.Flow.Packets != 16 {
		t.Fatalf("expected no double count (2048B/16P), got %dB/%dP", podFlow.Flow.Bytes, podFlow.Flow.Packets)
	}
}

func assertObservedTopologyEdge(t *testing.T, baseURL string) {
	t.Helper()
	topoSnap := getJSON[model.Snapshot](t, baseURL+"/api/v1/topology")
	var foundObservedEdge bool
	for _, e := range topoSnap.Edges {
		if e.Type != "OBSERVED_NETWORK_FLOW" {
			continue
		}
		if e.From == "svc-api" || e.To == "svc-api" {
			t.Fatalf("observed flow edge must never target Service: %+v", e)
		}
		if e.From == "pod-web-1" && e.To == "pod-api-1" {
			foundObservedEdge = true
		}
	}
	if !foundObservedEdge {
		t.Fatalf("expected OBSERVED_NETWORK_FLOW edge pod-web-1 -> pod-api-1 in %+v", topoSnap.Edges)
	}
}

func assertAgentState(t *testing.T, baseURL string) {
	t.Helper()
	agentsResp := getJSON[httpapi.ListResponse[model.Agent]](t, baseURL+"/api/v1/agents")
	if agentsResp.Total != 1 || len(agentsResp.Items) != 1 {
		t.Fatalf("unexpected agent count: total=%d items=%d", agentsResp.Total, len(agentsResp.Items))
	}
	agent := agentsResp.Items[0]
	if agent.ID != "agent-pod-1" || agent.Node != "node-1" || agent.Sequence != 2 || agent.Capability != "ebpf+conntrack" || agent.Lost != 1 {
		t.Fatalf("unexpected agent state after heartbeat: %+v", agentsResp.Items)
	}
}

func readInitialSnapshot(t *testing.T, ws *websocket.Conn) (string, uint64) {
	t.Helper()
	initMsg := readWSMessage(t, ws, 2*time.Second)
	if initMsg.Type != "snapshot" || initMsg.Snapshot == nil || initMsg.Snapshot.Epoch == "" {
		t.Fatalf("expected initial WS snapshot, got %+v", initMsg)
	}
	return initMsg.Snapshot.Epoch, initMsg.Snapshot.Sequence
}

func applyScaleAndRolloutMutations(store *state.Store, now time.Time) {
	store.Upsert(makeDeploymentEntity("dep-web", "web", "frontend", "2", 2, now))
	store.Upsert(makeWebPodEntity("pod-web-2", "web-2", "node-2", "10.244.2.11", now))
	store.Upsert(makeAPIPodEntity("2", "api-v2", now))
}

func isLifecycleEvent(d model.Delta, eventType, uid string) bool {
	return d.Type == "lifecycle" && d.Event != nil && d.Event.Type == eventType && d.Event.UID == uid
}

func hasRolloutAndEdgeDeltas(deltas []model.Delta) bool {
	var hasDesired, hasReplicas, hasRollout, hasPodRunning, hasEdgeUpsert, hasEdgeRemove bool
	for _, d := range deltas {
		hasDesired = hasDesired || isLifecycleEvent(d, "workload.desired_changed", "dep-web")
		hasReplicas = hasReplicas || isLifecycleEvent(d, "workload.replicas_changed", "dep-web")
		hasRollout = hasRollout || isLifecycleEvent(d, "workload.rollout_progress", "dep-web")
		hasPodRunning = hasPodRunning || isLifecycleEvent(d, "pod.running", "pod-web-2")
		if d.Type == "edge_upsert" && d.Edge != nil && d.Edge.Type == "SCHEDULED_ON" && d.Edge.From == "pod-web-2" && d.Edge.To == "node-2" {
			hasEdgeUpsert = true
		}
		if d.Type == "edge_remove" && d.ID == "SELECTS:svc-api->pod-api-1" {
			hasEdgeRemove = true
		}
	}
	return hasDesired && hasReplicas && hasRollout && hasPodRunning && hasEdgeUpsert && hasEdgeRemove
}

func verifyUIDAndIPReuse(t *testing.T, store *state.Store, stream v1.Telemetry_StreamFlowsClient, baseURL string) time.Time {
	t.Helper()
	store.Delete("pod-web-1")
	store.Delete("agent-pod-2")
	if store.Bind("agent-pod-2", "node-2", "clusterium-agent") {
		t.Fatalf("expected Bind to fail for deleted agent-pod-2")
	}

	reuseTime := time.Now().UTC()
	store.Upsert(makeWebPodEntity("pod-web-reused", "web-reused", "node-1", "10.244.1.10", reuseTime))

	reuseFlowTime := time.Now().UTC()
	sendBatchAndExpectAck(t, stream, &v1.Batch{
		AgentId:      "agent-pod-1",
		Node:         "node-1",
		Session:      "sess-node1-1",
		Capability:   "ebpf+conntrack",
		Sequence:     3,
		Lost:         1,
		Version:      1,
		SentUnixNano: reuseFlowTime.UnixNano(),
		Flows: []*v1.Flow{
			{
				SrcIp:            "10.244.1.10",
				DstIp:            "10.244.2.20",
				Protocol:         "tcp",
				Direction:        "egress",
				SrcPort:          41001,
				DstPort:          5432,
				Bytes:            512,
				Packets:          4,
				ObservedUnixNano: reuseFlowTime.UnixNano(),
			},
		},
	}, "seq 3 (UID reuse)")

	reusedFlows := getJSON[httpapi.ListResponse[model.Aggregate]](t, baseURL+"/api/v1/flows")
	for _, f := range reusedFlows.Items {
		if f.Level == "pod" && f.From == "pod-web-reused" && f.To == "pod-api-1" {
			if f.Flow.Bytes != 512 || f.Flow.Packets != 4 {
				t.Fatalf("unexpected totals for reused pod flow: %+v", f)
			}
			return reuseTime
		}
	}
	t.Fatalf("expected flow from reused IP to resolve to pod-web-reused, got %+v", reusedFlows.Items)
	return reuseTime
}

func hasPruneDeltas(deltas []model.Delta) bool {
	var hasFlowRemove, hasObservedEdgeRemove, hasAgentRemove bool
	for _, d := range deltas {
		switch d.Type {
		case "flow_remove":
			hasFlowRemove = true
		case "edge_remove":
			if d.Edge != nil && d.Edge.Type == "OBSERVED_NETWORK_FLOW" && d.Edge.From == "pod-web-reused" && d.Edge.To == "pod-api-1" {
				hasObservedEdgeRemove = true
			}
		case "agent_remove":
			if d.ID == "agent-pod-1" {
				hasAgentRemove = true
			}
		}
	}
	return hasFlowRemove && hasObservedEdgeRemove && hasAgentRemove
}

func verifyTTLExpiry(t *testing.T, store *state.Store, ws *websocket.Conn, cursor *pipelineCursor, baseURL string, pruneAt time.Time) {
	t.Helper()
	before := store.Snapshot().Sequence
	store.Prune(pruneAt)
	waitForDeltas(t, ws, cursor, 2*time.Second, func(deltas []model.Delta) bool {
		first := 0
		for first < len(deltas) && deltas[first].Sequence <= before {
			first++
		}
		return hasPruneDeltas(deltas[first:])
	})

	afterPruneFlows := getJSON[httpapi.ListResponse[model.Aggregate]](t, baseURL+"/api/v1/flows")
	if afterPruneFlows.Total != 0 {
		t.Fatalf("expected 0 flows after TTL prune, got %d", afterPruneFlows.Total)
	}
	afterPruneAgents := getJSON[httpapi.ListResponse[model.Agent]](t, baseURL+"/api/v1/agents")
	if afterPruneAgents.Total != 0 {
		t.Fatalf("expected 0 agents after TTL prune, got %d", afterPruneAgents.Total)
	}
	for _, edge := range getJSON[model.Snapshot](t, baseURL+"/api/v1/topology").Edges {
		if edge.Type == "OBSERVED_NETWORK_FLOW" {
			t.Fatalf("observed edge survived TTL prune: %+v", edge)
		}
	}
}

func verifyRestartFreshEpoch(t *testing.T, statusFn func() map[string]bool, initialEpoch string, initialSeq uint64) {
	t.Helper()
	restartedStore := newTestStore(t, 5*time.Minute)
	restartedStore.Upsert(makeNodeEntity("node-1", "", time.Now().UTC()))

	restartedHTTP := httptest.NewServer(httpapi.New(restartedStore, statusFn, assets.Manifest(), nil, 20*time.Millisecond))
	defer restartedHTTP.Close()

	resumeQuery := fmt.Sprintf("epoch=%s&after=%d", initialEpoch, initialSeq)
	wsRestarted := dialWS(t, restartedHTTP.URL, resumeQuery)
	defer wsRestarted.Close()

	restartMsg := readWSMessage(t, wsRestarted, 2*time.Second)
	if restartMsg.Type != "snapshot" || restartMsg.Snapshot == nil {
		t.Fatalf("expected fresh snapshot on epoch mismatch, got %+v", restartMsg)
	}
	if restartMsg.Snapshot.Epoch == "" || restartMsg.Snapshot.Epoch == initialEpoch {
		t.Fatalf("expected new epoch different from %q, got %q", initialEpoch, restartMsg.Snapshot.Epoch)
	}
	if len(restartMsg.Snapshot.Entities) != 1 || restartMsg.Snapshot.Entities[0].UID != "node-1" {
		t.Fatalf("unexpected entities in restarted snapshot: %+v", restartMsg.Snapshot.Entities)
	}
}

func TestPipelineIntegration(t *testing.T) {
	now := time.Now().UTC()
	env := startTestPipeline(t, now)
	flowTime := time.Now().UTC()

	// 1. Verify unbound/invalid agent is rejected by state.Bind.
	assertUnauthenticatedAgent(t, env.grpcClient, now)

	// 2. Send batch with flow, duplicate retry, and heartbeat over bufconn gRPC v1.
	ctx, cancel := context.WithTimeout(t.Context(), pipelineTimeout)
	defer cancel()
	stream := openAgentStream(t, ctx, env.grpcClient, "agent-pod-1|clusterium-agent")
	sendInitialFlowAndHeartbeat(t, stream, now, flowTime)

	// 3. Assert no double count and flow resolution by UID never implies Service.
	assertPodFlowTotals(t, env.httpSrv.URL, env.ingestSrv)
	assertObservedTopologyEdge(t, env.httpSrv.URL)
	assertAgentState(t, env.httpSrv.URL)

	// 4. Connect gorilla WebSocket and verify initial snapshot + lifecycle scale/rollout + edge deltas.
	ws := dialWS(t, env.httpSrv.URL, "")
	defer ws.Close()
	initialEpoch, initialSeq := readInitialSnapshot(t, ws)
	cursor := &pipelineCursor{epoch: initialEpoch, sequence: initialSeq}
	applyScaleAndRolloutMutations(env.store, now)
	waitForDeltas(t, ws, cursor, 2*time.Second, hasRolloutAndEdgeDeltas)

	// 5. UID / IP reuse: delete pod-web-1, reuse IP 10.244.1.10 with pod-web-reused, and verify deleted agent UID cannot bind.
	reuseTime := verifyUIDAndIPReuse(t, env.store, stream, env.httpSrv.URL)

	// 6. TTL expiry: prune past TTL and verify flow_remove, edge_remove, and agent_remove deltas.
	verifyTTLExpiry(t, env.store, ws, cursor, env.httpSrv.URL, reuseTime.Add(10*time.Minute))

	// 7. Restart fresh epoch gap snapshot: simulate core restart with a new Store and resume with old epoch/seq.
	verifyRestartFreshEpoch(t, env.statusFn, initialEpoch, initialSeq)
}
