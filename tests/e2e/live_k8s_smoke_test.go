package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/tnqbao/clusterium/internal/model"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	liveSyncTimeout            = 30 * time.Second
	livePollInterval           = time.Second
	httpTimeout                = 10 * time.Second
	expectedManifest           = 59
	maxLiveObjects             = 10000
	maxLivePages               = 1000
	maxLiveResponseBytes int64 = 256 << 20
)

var (
	gvrNodes       = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "nodes"}
	gvrNamespaces  = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "namespaces"}
	gvrPods        = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"}
	gvrServices    = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}
	gvrDeployments = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
)

type statusDTO struct {
	Status    string          `json:"status"`
	Ready     bool            `json:"ready"`
	Resources map[string]bool `json:"resources"`
}

type clusterSummaryDTO struct {
	Epoch    string `json:"epoch"`
	Sequence uint64 `json:"sequence"`
	Ready    bool   `json:"ready"`
	Counts   struct {
		Entities   int `json:"entities"`
		Nodes      int `json:"nodes"`
		Namespaces int `json:"namespaces"`
		Workloads  int `json:"workloads"`
		Pods       int `json:"pods"`
		Services   int `json:"services"`
		Edges      int `json:"edges"`
	} `json:"counts"`
}

type wsEnvelope struct {
	Type     string          `json:"type"`
	Snapshot *model.Snapshot `json:"snapshot,omitempty"`
	Deltas   []model.Delta   `json:"deltas,omitempty"`
}

type k8sPodInfo struct {
	uid      string
	name     string
	ns       string
	nodeName string
	ownerUID string
}

type k8sClusterState struct {
	nodeUIDs       map[string]struct{}
	nodeNameToUID  map[string]string
	namespaceUIDs  map[string]struct{}
	podUIDs        map[string]struct{}
	pods           []k8sPodInfo
	serviceUIDs    map[string]struct{}
	deploymentUIDs map[string]struct{}
	deployOwners   map[string]string
}

func TestLiveKubernetesSmoke(t *testing.T) {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("CLUSTERIUM_LIVE_URL")), "/")
	if baseURL == "" {
		t.Skip("CLUSTERIUM_LIVE_URL not set; skipping live Kubernetes smoke test")
	}

	dynClient := newReadOnlyDynamicClient(t)
	httpClient := &http.Client{Timeout: httpTimeout}

	ctx, cancel := context.WithTimeout(t.Context(), liveSyncTimeout)
	defer cancel()

	manifestIDs := fetchManifestIDs(ctx, t, httpClient, baseURL)
	pollTopologySync(ctx, t, dynClient, httpClient, baseURL, manifestIDs)

	verifyClusterSummary(ctx, t, httpClient, baseURL)
	verifyMetrics(ctx, t, httpClient, baseURL)
	verifyWebSocketStream(ctx, t, baseURL)
}

func newReadOnlyDynamicClient(t *testing.T) dynamic.Interface {
	t.Helper()
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{},
	).ClientConfig()
	if err != nil {
		t.Fatalf("load kubeconfig (set KUBECONFIG): %v", err)
	}
	client, err := dynamic.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("create dynamic client: %v", err)
	}
	return client
}

func fetchManifestIDs(ctx context.Context, t *testing.T, client *http.Client, baseURL string) map[string]struct{} {
	t.Helper()
	var entries []struct {
		ID string `json:"id"`
	}
	if err := getJSON(ctx, client, baseURL+"/api/v1/assets/manifest", &entries); err != nil {
		t.Fatalf("GET /api/v1/assets/manifest: %v", err)
	}
	if len(entries) != expectedManifest {
		t.Fatalf("manifest entry count = %d, want %d", len(entries), expectedManifest)
	}
	ids := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		if e.ID == "" {
			t.Fatal("manifest contains empty asset id")
		}
		if _, duplicate := ids[e.ID]; duplicate {
			t.Fatalf("duplicate manifest asset %q", e.ID)
		}
		ids[e.ID] = struct{}{}
	}
	return ids
}

func pollTopologySync(
	ctx context.Context,
	t *testing.T,
	dyn dynamic.Interface,
	client *http.Client,
	baseURL string,
	manifestIDs map[string]struct{},
) {
	t.Helper()
	ticker := time.NewTicker(livePollInterval)
	defer ticker.Stop()

	var lastErr error
	for {
		lastErr = checkOnce(ctx, dyn, client, baseURL, manifestIDs)
		if lastErr == nil {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("live topology did not converge within %s: %v", liveSyncTimeout, lastErr)
		case <-ticker.C:
		}
	}
}

func checkOnce(
	ctx context.Context,
	dyn dynamic.Interface,
	client *http.Client,
	baseURL string,
	manifestIDs map[string]struct{},
) error {
	if err := checkDiscoveryReady(ctx, client, baseURL); err != nil {
		return err
	}

	k8sState, err := readK8sState(ctx, dyn)
	if err != nil {
		return err
	}

	var snap model.Snapshot
	if err := getJSON(ctx, client, baseURL+"/api/v1/topology", &snap); err != nil {
		return fmt.Errorf("GET /api/v1/topology: %w", err)
	}

	return compareTopology(k8sState, snap, manifestIDs)
}

func checkDiscoveryReady(ctx context.Context, client *http.Client, baseURL string) error {
	var readyz statusDTO
	if err := getJSON(ctx, client, baseURL+"/readyz", &readyz); err != nil {
		return fmt.Errorf("GET /readyz: %w", err)
	}
	if !readyz.Ready {
		return fmt.Errorf("/readyz not ready (status=%q)", readyz.Status)
	}

	var caps statusDTO
	if err := getJSON(ctx, client, baseURL+"/api/v1/capabilities", &caps); err != nil {
		return fmt.Errorf("GET /api/v1/capabilities: %w", err)
	}
	if !caps.Ready {
		return errors.New("/api/v1/capabilities ready=false")
	}
	for _, res := range []string{"nodes", "namespaces", "pods", "services", "deployments"} {
		if !caps.Resources[res] {
			return fmt.Errorf("discovery resource %q not synced yet", res)
		}
	}
	return nil
}

func readK8sState(ctx context.Context, dyn dynamic.Interface) (k8sClusterState, error) {
	st := k8sClusterState{
		nodeUIDs:       make(map[string]struct{}),
		nodeNameToUID:  make(map[string]string),
		namespaceUIDs:  make(map[string]struct{}),
		podUIDs:        make(map[string]struct{}),
		serviceUIDs:    make(map[string]struct{}),
		deploymentUIDs: make(map[string]struct{}),
		deployOwners:   make(map[string]string),
	}

	if err := visitLiveObjects(ctx, dyn.Resource(gvrNodes), func(u *unstructured.Unstructured) {
		uid := string(u.GetUID())
		st.nodeUIDs[uid] = struct{}{}
		st.nodeNameToUID[u.GetName()] = uid
	}); err != nil {
		return st, fmt.Errorf("list nodes: %w", err)
	}
	if err := visitLiveObjects(ctx, dyn.Resource(gvrNamespaces), func(u *unstructured.Unstructured) {
		st.namespaceUIDs[string(u.GetUID())] = struct{}{}
	}); err != nil {
		return st, fmt.Errorf("list namespaces: %w", err)
	}
	if err := visitLiveObjects(ctx, dyn.Resource(gvrPods).Namespace(metav1.NamespaceAll), func(u *unstructured.Unstructured) {
		uid := string(u.GetUID())
		nodeName, _, _ := unstructured.NestedString(u.Object, "spec", "nodeName")
		st.podUIDs[uid] = struct{}{}
		st.pods = append(st.pods, k8sPodInfo{
			uid: uid, name: u.GetName(), ns: u.GetNamespace(),
			nodeName: nodeName, ownerUID: controllerUID(u),
		})
	}); err != nil {
		return st, fmt.Errorf("list pods: %w", err)
	}
	if err := visitLiveObjects(ctx, dyn.Resource(gvrServices).Namespace(metav1.NamespaceAll), func(u *unstructured.Unstructured) {
		st.serviceUIDs[string(u.GetUID())] = struct{}{}
	}); err != nil {
		return st, fmt.Errorf("list services: %w", err)
	}
	if err := visitLiveObjects(ctx, dyn.Resource(gvrDeployments).Namespace(metav1.NamespaceAll), func(u *unstructured.Unstructured) {
		uid := string(u.GetUID())
		st.deploymentUIDs[uid] = struct{}{}
		if owner := controllerUID(u); owner != "" {
			st.deployOwners[uid] = owner
		}
	}); err != nil {
		return st, fmt.Errorf("list deployments: %w", err)
	}

	return st, nil
}

type liveObjectLister interface {
	List(context.Context, metav1.ListOptions) (*unstructured.UnstructuredList, error)
}

// Keep the smoke test read-only and bounded, matching discovery's page and
// object limits. Never retain full Kubernetes objects across pages.
func visitLiveObjects(ctx context.Context, client liveObjectLister, visit func(*unstructured.Unstructured)) error {
	opts := metav1.ListOptions{Limit: 32}
	var version string
	count := 0
	for page := 0; page < maxLivePages; page++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		list, err := client.List(ctx, opts)
		if err != nil {
			return err
		}
		if page == 0 {
			version = list.GetResourceVersion()
		}
		if version == "" || list.GetResourceVersion() != version {
			return errors.New("inconsistent list resource version")
		}
		if len(list.Items) > int(opts.Limit) || len(list.Items) > maxLiveObjects-count {
			return errors.New("live inventory exceeds test capacity")
		}
		for i := range list.Items {
			visit(&list.Items[i])
		}
		count += len(list.Items)
		next := list.GetContinue()
		if next == "" {
			return nil
		}
		if next == opts.Continue {
			return errors.New("list continuation did not advance")
		}
		opts.Continue = next
	}
	return errors.New("live list exceeds page limit")
}

type snapshotIndex struct {
	byUID       map[string]model.Entity
	nodes       map[string]struct{}
	namespaces  map[string]struct{}
	pods        map[string]struct{}
	services    map[string]struct{}
	deployments map[string]struct{}
}

type edgeIndex struct {
	scheduled map[string]map[string]bool
	owned     map[string]map[string]bool
	contains  map[string]map[string]bool
}

func compareTopology(k8s k8sClusterState, snap model.Snapshot, manifestIDs map[string]struct{}) error {
	idx, err := indexSnapshotEntities(snap, manifestIDs)
	if err != nil {
		return err
	}

	if err := diffUIDSet("Node", k8s.nodeUIDs, idx.nodes); err != nil {
		return err
	}
	if err := diffUIDSet("Namespace", k8s.namespaceUIDs, idx.namespaces); err != nil {
		return err
	}
	if err := diffUIDSet("Pod", k8s.podUIDs, idx.pods); err != nil {
		return err
	}
	if err := diffUIDSet("Service", k8s.serviceUIDs, idx.services); err != nil {
		return err
	}
	if err := diffUIDSet("Deployment", k8s.deploymentUIDs, idx.deployments); err != nil {
		return err
	}

	edges := indexSnapshotEdges(snap.Edges)
	if err := verifyPodTopology(k8s, idx.byUID, edges); err != nil {
		return err
	}
	if err := verifyDeploymentOwners(k8s.deployOwners, idx.byUID, edges.owned); err != nil {
		return err
	}
	return verifyEntityHierarchyEdges(snap.Entities, idx.byUID, edges)
}

func indexSnapshotEntities(snap model.Snapshot, manifestIDs map[string]struct{}) (snapshotIndex, error) {
	idx := snapshotIndex{
		byUID:       make(map[string]model.Entity, len(snap.Entities)),
		nodes:       make(map[string]struct{}),
		namespaces:  make(map[string]struct{}),
		pods:        make(map[string]struct{}),
		services:    make(map[string]struct{}),
		deployments: make(map[string]struct{}),
	}
	classifiedCount := 0

	for _, e := range snap.Entities {
		if e.UID == "" {
			return snapshotIndex{}, errors.New("empty snapshot entity UID")
		}
		if _, duplicate := idx.byUID[e.UID]; duplicate {
			return snapshotIndex{}, fmt.Errorf("duplicate snapshot entity UID %s", e.UID)
		}
		idx.byUID[e.UID] = e
		switch e.Kind {
		case "Node":
			idx.nodes[e.UID] = struct{}{}
		case "Namespace":
			idx.namespaces[e.UID] = struct{}{}
		case "Pod":
			idx.pods[e.UID] = struct{}{}
		case "Service":
			idx.services[e.UID] = struct{}{}
		case "Workload":
			if e.ResourceKind == "Deployment" {
				idx.deployments[e.UID] = struct{}{}
			}
		}
		if e.Asset != nil {
			classifiedCount++
			if _, ok := manifestIDs[e.Asset.AssetID]; !ok {
				return snapshotIndex{}, fmt.Errorf("entity %s (%s/%s) has asset_id %q not in %d-entry manifest", e.UID, e.Kind, e.Name, e.Asset.AssetID, expectedManifest)
			}
		}
	}

	if classifiedCount == 0 {
		return snapshotIndex{}, errors.New("no entities in snapshot have asset classification")
	}
	return idx, nil
}

func indexSnapshotEdges(edges []model.Edge) edgeIndex {
	idx := edgeIndex{
		scheduled: make(map[string]map[string]bool),
		owned:     make(map[string]map[string]bool),
		contains:  make(map[string]map[string]bool),
	}
	addEdge := func(m map[string]map[string]bool, from, to string) {
		if m[from] == nil {
			m[from] = make(map[string]bool)
		}
		m[from][to] = true
	}
	for _, edge := range edges {
		switch edge.Type {
		case "SCHEDULED_ON":
			addEdge(idx.scheduled, edge.From, edge.To)
		case "OWNED_BY":
			addEdge(idx.owned, edge.From, edge.To)
		case "CONTAINS":
			addEdge(idx.contains, edge.From, edge.To)
		}
	}
	return idx
}

func verifyPodTopology(k8s k8sClusterState, snapByUID map[string]model.Entity, edges edgeIndex) error {
	for _, pod := range k8s.pods {
		e := snapByUID[pod.uid]
		if e.NodeName != pod.nodeName {
			return fmt.Errorf("pod %s/%s (%s) node_name=%q, want %q", pod.ns, pod.name, pod.uid, e.NodeName, pod.nodeName)
		}
		if pod.nodeName != "" {
			if nodeUID, known := k8s.nodeNameToUID[pod.nodeName]; known {
				if !edges.scheduled[pod.uid][nodeUID] {
					return fmt.Errorf("missing SCHEDULED_ON edge %s -> %s (node %s)", pod.uid, nodeUID, pod.nodeName)
				}
			} else if len(edges.scheduled[pod.uid]) > 0 {
				return fmt.Errorf("pod %s with unknown node %q unexpectedly has SCHEDULED_ON edge", pod.uid, pod.nodeName)
			}
		} else if len(edges.scheduled[pod.uid]) > 0 {
			return fmt.Errorf("unscheduled pod %s unexpectedly has SCHEDULED_ON edge", pod.uid)
		}

		if pod.ownerUID != "" {
			if e.OwnerUID != pod.ownerUID {
				return fmt.Errorf("pod %s/%s owner_uid=%q, want %q", pod.ns, pod.name, e.OwnerUID, pod.ownerUID)
			}
			if _, ok := snapByUID[pod.ownerUID]; ok && !edges.owned[pod.uid][pod.ownerUID] {
				return fmt.Errorf("missing OWNED_BY edge %s -> %s", pod.uid, pod.ownerUID)
			}
		}
	}
	return nil
}

func verifyDeploymentOwners(deployOwners map[string]string, snapByUID map[string]model.Entity, owned map[string]map[string]bool) error {
	for uid, ownerUID := range deployOwners {
		e := snapByUID[uid]
		if e.OwnerUID != ownerUID {
			return fmt.Errorf("deployment %s owner_uid=%q, want %q", uid, e.OwnerUID, ownerUID)
		}
		if _, ok := snapByUID[ownerUID]; ok && !owned[uid][ownerUID] {
			return fmt.Errorf("missing OWNED_BY edge %s -> %s", uid, ownerUID)
		}
	}
	return nil
}

func verifyEntityHierarchyEdges(entities []model.Entity, snapByUID map[string]model.Entity, edges edgeIndex) error {
	for _, e := range entities {
		if e.Kind == "Container" {
			if e.OwnerUID == "" {
				return fmt.Errorf("container %s missing owner_uid", e.UID)
			}
			if !edges.contains[e.OwnerUID][e.UID] {
				return fmt.Errorf("missing CONTAINS edge %s -> %s for container %s", e.OwnerUID, e.UID, e.UID)
			}
			continue
		}
		if e.OwnerUID == "" {
			continue
		}
		if _, ok := snapByUID[e.OwnerUID]; ok && !edges.owned[e.UID][e.OwnerUID] {
			return fmt.Errorf("entity %s (%s) missing OWNED_BY edge to %s", e.UID, e.Kind, e.OwnerUID)
		}
	}
	return nil
}

func verifyClusterSummary(ctx context.Context, t *testing.T, client *http.Client, baseURL string) {
	t.Helper()
	var sum clusterSummaryDTO
	if err := getJSON(ctx, client, baseURL+"/api/v1/cluster", &sum); err != nil {
		t.Fatalf("GET /api/v1/cluster: %v", err)
	}
	if !sum.Ready || sum.Epoch == "" {
		t.Fatalf("unexpected cluster summary: %+v", sum)
	}
	if sum.Counts.Nodes == 0 || sum.Counts.Namespaces == 0 || sum.Counts.Pods == 0 {
		t.Fatalf("expected non-zero nodes/namespaces/pods in summary: %+v", sum.Counts)
	}
}

func verifyMetrics(ctx context.Context, t *testing.T, client *http.Client, baseURL string) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/metrics", nil)
	if err != nil {
		t.Fatalf("build /metrics request: %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET /metrics: %v", err)
	}
	defer resp.Body.Close()

	body, err := readLiveResponse(resp.Body)
	if err != nil {
		t.Fatalf("read /metrics: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics status=%d body=%s", resp.StatusCode, string(body))
	}

	metrics := parsePromMetrics(string(body))
	for _, name := range []string{
		"clusterium_entities_total",
		"clusterium_edges_total",
		"clusterium_snapshot_duration_seconds",
		"clusterium_ws_subscribers",
		"clusterium_ws_drops_total",
		"go_goroutines",
	} {
		if _, ok := metrics[name]; !ok {
			t.Fatalf("/metrics missing %q", name)
		}
	}
	if metrics["clusterium_entities_total"] <= 0 {
		t.Fatalf("clusterium_entities_total = %g, want > 0", metrics["clusterium_entities_total"])
	}
}

func verifyWebSocketStream(ctx context.Context, t *testing.T, baseURL string) {
	t.Helper()

	// 1. Initial snapshot.
	initMsg := dialAndReadWS(ctx, t, wsURL(t, baseURL, ""), 5*time.Second)
	if initMsg.Type != "snapshot" || initMsg.Snapshot == nil || initMsg.Snapshot.Epoch == "" {
		t.Fatalf("expected initial WS snapshot with epoch, got %+v", initMsg)
	}
	if len(initMsg.Snapshot.Entities) == 0 {
		t.Fatal("initial WS snapshot returned 0 entities")
	}

	epoch := initMsg.Snapshot.Epoch
	seq := initMsg.Snapshot.Sequence

	// 2. Resume from current epoch/sequence (must not force immediate snapshot unless epoch changed).
	resumeConn, resp, err := websocket.DefaultDialer.DialContext(ctx, wsURL(t, baseURL, fmt.Sprintf("epoch=%s&after=%d", url.QueryEscape(epoch), seq)), nil)
	if err != nil {
		if resp != nil {
			t.Fatalf("WS resume dial failed (status=%d): %v", resp.StatusCode, err)
		}
		t.Fatalf("WS resume dial failed: %v", err)
	}
	defer resumeConn.Close()
	resumeConn.SetReadLimit(maxLiveResponseBytes)
	_ = resumeConn.SetReadDeadline(liveReadDeadline(ctx, 1500*time.Millisecond))
	var resumeMsg wsEnvelope
	if err := resumeConn.ReadJSON(&resumeMsg); err == nil {
		if resumeMsg.Type != "deltas" && !(resumeMsg.Type == "snapshot" && resumeMsg.Snapshot != nil && resumeMsg.Snapshot.Epoch != epoch) {
			_ = resumeConn.Close()
			t.Fatalf("unexpected WS resume message: %+v", resumeMsg)
		}
	} else {
		var timeout net.Error
		if !errors.As(err, &timeout) || !timeout.Timeout() || ctx.Err() != nil {
			t.Fatalf("WS resume read failed: %v", err)
		}
	}
	_ = resumeConn.Close()

	// 3. Epoch mismatch triggers full snapshot resync.
	epochResync := dialAndReadWS(ctx, t, wsURL(t, baseURL, "epoch=stale-e2e-epoch&after=0"), 5*time.Second)
	if epochResync.Type != "snapshot" || epochResync.Snapshot == nil || epochResync.Snapshot.Epoch == "" || epochResync.Snapshot.Epoch == "stale-e2e-epoch" {
		t.Fatalf("expected snapshot resync on epoch mismatch, got %+v", epochResync)
	}

	// 4. Sequence gap triggers full snapshot resync.
	gapQuery := fmt.Sprintf("epoch=%s&after=%d", url.QueryEscape(epochResync.Snapshot.Epoch), epochResync.Snapshot.Sequence+100000)
	gapResync := dialAndReadWS(ctx, t, wsURL(t, baseURL, gapQuery), 5*time.Second)
	if gapResync.Type != "snapshot" || gapResync.Snapshot == nil || gapResync.Snapshot.Epoch == "" {
		t.Fatalf("expected snapshot resync on sequence gap, got %+v", gapResync)
	}
}

func dialAndReadWS(ctx context.Context, t *testing.T, target string, timeout time.Duration) wsEnvelope {
	t.Helper()
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, target, nil)
	if err != nil {
		if resp != nil {
			t.Fatalf("WS dial %s failed (status=%d): %v", target, resp.StatusCode, err)
		}
		t.Fatalf("WS dial %s failed: %v", target, err)
	}
	defer conn.Close()

	conn.SetReadLimit(maxLiveResponseBytes)
	_ = conn.SetReadDeadline(liveReadDeadline(ctx, timeout))
	var msg wsEnvelope
	if err := conn.ReadJSON(&msg); err != nil {
		t.Fatalf("WS read %s: %v", target, err)
	}
	return msg
}

func liveReadDeadline(ctx context.Context, timeout time.Duration) time.Time {
	deadline := time.Now().Add(timeout)
	if parent, ok := ctx.Deadline(); ok && parent.Before(deadline) {
		return parent
	}
	return deadline
}

func readLiveResponse(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxLiveResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxLiveResponseBytes {
		return nil, errors.New("live response exceeds test capacity")
	}
	return data, nil
}

func wsURL(t *testing.T, baseURL, rawQuery string) string {
	t.Helper()
	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("parse CLUSTERIUM_LIVE_URL %q: %v", baseURL, err)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		t.Fatalf("unsupported CLUSTERIUM_LIVE_URL scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/v1/stream"
	u.RawQuery = rawQuery
	return u.String()
}

func getJSON(ctx context.Context, client *http.Client, target string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := readLiveResponse(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	return nil
}

func controllerUID(u *unstructured.Unstructured) string {
	for _, ref := range u.GetOwnerReferences() {
		if ref.Controller != nil && *ref.Controller {
			return string(ref.UID)
		}
	}
	return ""
}

func diffUIDSet(kind string, want, got map[string]struct{}) error {
	var missing, extra []string
	for uid := range want {
		if _, ok := got[uid]; !ok {
			missing = append(missing, uid)
		}
	}
	for uid := range got {
		if _, ok := want[uid]; !ok {
			extra = append(extra, uid)
		}
	}
	if len(missing) == 0 && len(extra) == 0 {
		return nil
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return fmt.Errorf("%s UID mismatch (want=%d got=%d missing=%v extra=%v)", kind, len(want), len(got), missing, extra)
}

func parsePromMetrics(raw string) map[string]float64 {
	out := make(map[string]float64)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseFloat(fields[1], 64)
		if err == nil {
			out[fields[0]] = v
		}
	}
	return out
}
