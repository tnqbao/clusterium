package topology

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/tnqbao/clusterium/internal/model"
)

const (
	// OriginDeclared marks edges derived from declared Kubernetes resources.
	OriginDeclared = "declared"

	// Edge types for declared cluster topology relationships.
	EdgeContains    = "CONTAINS"
	EdgeOwnedBy     = "OWNED_BY"
	EdgeScheduledOn = "SCHEDULED_ON"
	EdgeSelects     = "SELECTS"
	EdgeHasEndpoint = "HAS_ENDPOINT"
	EdgeRoutesTo    = "ROUTES_TO"
	EdgeExposedVia  = "EXPOSED_VIA"

	// Delta types emitted by Graph mutations.
	DeltaEdgeUpsert = "edge_upsert"
	DeltaEdgeRemove = "edge_remove"
)

type nsName struct {
	namespace string
	name      string
}

type nsLabel struct {
	namespace string
	key       string
	value     string
}

// nodeState stores only the topology-relevant projection of an entity.
type nodeState struct {
	bytes             int
	uid               string
	kind              string
	name              string
	namespace         string
	nodeName          string
	ownerUID          string
	serviceName       string
	isRouter          bool
	routeEvidence     string
	labels            map[string]string
	selector          map[string]string
	selectorAnchor    nsLabel
	hasSelectorAnchor bool
	targetUIDs        []string
	backends          []nsName
}

func (n *nodeState) equal(o *nodeState) bool {
	if n == nil || o == nil {
		return n == o
	}
	return n.uid == o.uid &&
		n.kind == o.kind &&
		n.name == o.name &&
		n.namespace == o.namespace &&
		n.nodeName == o.nodeName &&
		n.ownerUID == o.ownerUID &&
		n.serviceName == o.serviceName &&
		n.isRouter == o.isRouter &&
		n.routeEvidence == o.routeEvidence &&
		maps.Equal(n.labels, o.labels) &&
		maps.Equal(n.selector, o.selector) &&
		slices.Equal(n.targetUIDs, o.targetUIDs) &&
		slices.Equal(n.backends, o.backends)
}

// Graph maintains an incremental, indexed declared topology graph over model.Entity.
// Graph is not thread-safe; callers must synchronize concurrent access.
type Graph struct {
	maxNodes     int
	maxEdges     int
	maxNodeBytes int
	nodeBytes    int
	dropped      atomic.Uint64
	nodes        map[string]*nodeState

	edges    map[string]model.Edge
	outgoing map[string]map[string]struct{}
	incoming map[string]map[string]struct{}

	namespacesByName   map[string]map[string]struct{}
	byNamespace        map[string]map[string]struct{}
	byOwnerUID         map[string]map[string]struct{}
	nodesByName        map[string]map[string]struct{}
	podsByNodeName     map[string]map[string]struct{}
	podsByLabel        map[nsLabel]map[string]struct{}
	servicesBySelector map[nsLabel]map[string]struct{}
	servicesByName     map[nsName]map[string]struct{}
	slicesByService    map[nsName]map[string]struct{}
	slicesByTargetUID  map[string]map[string]struct{}
	routesByBackend    map[nsName]map[string]struct{}
}

// New creates an empty incremental declared topology Graph.
func New() *Graph {
	return newGraph(defaultMaxNodes, defaultMaxEdges, defaultMaxNodeBytes)
}

func newGraph(maxNodes, maxEdges, maxNodeBytes int) *Graph {
	return &Graph{
		maxNodes:           maxNodes,
		maxEdges:           maxEdges,
		maxNodeBytes:       maxNodeBytes,
		nodes:              make(map[string]*nodeState),
		edges:              make(map[string]model.Edge),
		outgoing:           make(map[string]map[string]struct{}),
		incoming:           make(map[string]map[string]struct{}),
		namespacesByName:   make(map[string]map[string]struct{}),
		byNamespace:        make(map[string]map[string]struct{}),
		byOwnerUID:         make(map[string]map[string]struct{}),
		nodesByName:        make(map[string]map[string]struct{}),
		podsByNodeName:     make(map[string]map[string]struct{}),
		podsByLabel:        make(map[nsLabel]map[string]struct{}),
		servicesBySelector: make(map[nsLabel]map[string]struct{}),
		servicesByName:     make(map[nsName]map[string]struct{}),
		slicesByService:    make(map[nsName]map[string]struct{}),
		slicesByTargetUID:  make(map[string]map[string]struct{}),
		routesByBackend:    make(map[nsName]map[string]struct{}),
	}
}

// Upsert indexes e and incrementally reconciles all declared edges incident to e.UID.
// It returns only edge_upsert and edge_remove deltas.
func (g *Graph) Upsert(e model.Entity) []model.Delta {
	if e.UID == "" {
		return nil
	}
	if !g.Healthy() {
		g.dropped.Add(1)
		return nil
	}

	old := g.nodes[e.UID]
	size, ok := projectionBytes(e)
	if !ok || (old == nil && len(g.nodes) >= g.maxNodes) {
		return g.failCapacity()
	}
	oldBytes := 0
	if old != nil {
		oldBytes = old.bytes
	}
	if size > g.maxNodeBytes-g.nodeBytes+oldBytes {
		return g.failCapacity()
	}

	cur := projectEntity(e)
	cur.bytes = size
	if old != nil && old.equal(cur) {
		return nil
	}
	if old != nil {
		g.unindexNode(old)
	}
	g.nodes[cur.uid] = cur
	g.nodeBytes += size - oldBytes
	g.indexNode(cur)

	// Stage the desired incident edges before mutating the published edge set.
	// If a dense selector exceeds the budget, never retain an arbitrary subset.
	incident := g.incidentEdgeIDs(cur.uid)
	available := g.maxEdges - (len(g.edges) - len(incident))
	desired := make(map[string]model.Edge, len(incident))
	overflow := false
	g.visitDesiredEdges(cur, func(edge model.Edge) {
		if overflow {
			return
		}
		if _, exists := desired[edge.ID]; !exists && len(desired) >= available {
			overflow = true
			return
		}
		desired[edge.ID] = edge
	})
	if overflow {
		return g.failCapacity()
	}

	var deltas []model.Delta
	for _, id := range incident {
		if _, keep := desired[id]; !keep && g.removeEdge(id) {
			deltas = append(deltas, model.Delta{Type: DeltaEdgeRemove, ID: id})
		}
	}
	for _, edge := range desired {
		if g.putEdge(edge) {
			edgeCopy := edge
			deltas = append(deltas, model.Delta{Type: DeltaEdgeUpsert, ID: edge.ID, Edge: &edgeCopy})
		}
	}
	sortDeltas(deltas)
	return deltas
}

// Delete removes the entity identified by uid from indexes and deletes all incident edges.
// It returns only edge_remove deltas.
func (g *Graph) Delete(uid string) []model.Delta {
	if uid == "" {
		return nil
	}
	old, ok := g.nodes[uid]
	if !ok {
		return nil
	}

	g.unindexNode(old)
	delete(g.nodes, uid)
	g.nodeBytes -= old.bytes

	ids := g.incidentEdgeIDs(uid)
	if len(ids) == 0 {
		return nil
	}

	deltas := make([]model.Delta, 0, len(ids))
	for _, id := range ids {
		if g.removeEdge(id) {
			deltas = append(deltas, model.Delta{
				Type: DeltaEdgeRemove,
				ID:   id,
			})
		}
	}

	sortDeltas(deltas)
	return deltas
}

// Edges returns a deterministic snapshot of all declared edges in the graph.
func (g *Graph) Edges() []model.Edge {
	out := make([]model.Edge, 0, len(g.edges))
	for _, edge := range g.edges {
		out = append(out, edge)
	}
	slices.SortFunc(out, func(a, b model.Edge) int {
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

func projectEntity(e model.Entity) *nodeState {
	kind := e.Kind
	if kind == "" {
		kind = e.ResourceKind
	}

	n := &nodeState{
		uid:       e.UID,
		kind:      kind,
		name:      e.Name,
		namespace: e.Namespace,
		ownerUID:  e.OwnerUID,
	}

	switch kind {
	case "Pod":
		n.nodeName = e.NodeName
		if len(e.Labels) > 0 {
			n.labels = maps.Clone(e.Labels)
		}
	case "Service":
		if len(e.Selector) > 0 {
			n.selector = maps.Clone(e.Selector)
		}
	case "EndpointSlice":
		projectEndpointSlice(e, n)
	}

	if ev, ok := routerEvidence(e.Kind, e.ResourceKind); ok {
		n.isRouter = true
		n.routeEvidence = ev
		n.backends = projectBackends(e.Namespace, e.Backends)
	}

	return n
}

func projectEndpointSlice(e model.Entity, n *nodeState) {
	n.serviceName = e.ServiceName
	if n.serviceName == "" && e.Labels != nil {
		n.serviceName = e.Labels["kubernetes.io/service-name"]
	}
	n.targetUIDs = uniqueTargetUIDs(e.UID, e.Endpoints)
}

func uniqueTargetUIDs(selfUID string, endpoints []model.Endpoint) []string {
	if len(endpoints) == 0 {
		return nil
	}
	targets := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		if ep.TargetUID != "" && ep.TargetUID != selfUID {
			targets = append(targets, ep.TargetUID)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	if len(targets) > 1 {
		slices.Sort(targets)
		targets = slices.Compact(targets)
	}
	return targets
}

func projectBackends(defaultNS string, rawBackends []string) []nsName {
	if len(rawBackends) == 0 {
		return nil
	}
	backends := make([]nsName, 0, len(rawBackends))
	for _, raw := range rawBackends {
		if parsed, valid := parseBackend(defaultNS, raw); valid {
			backends = append(backends, parsed)
		}
	}
	if len(backends) == 0 {
		return nil
	}
	if len(backends) > 1 {
		slices.SortFunc(backends, compareNSName)
		backends = slices.Compact(backends)
	}
	return backends
}

func routerEvidence(kind, resourceKind string) (string, bool) {
	for _, k := range [2]string{kind, resourceKind} {
		switch k {
		case "Ingress":
			return "ingress.backend", true
		case "Gateway", "HTTPRoute", "GRPCRoute", "TCPRoute", "UDPRoute", "TLSRoute", "Route":
			return "gateway.backend", true
		}
	}
	return "", false
}

func parseBackend(defaultNS, raw string) (nsName, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nsName{}, false
	}

	ns := defaultNS
	name := raw
	if strings.ContainsRune(raw, '/') {
		parts := strings.Split(raw, "/")
		switch len(parts) {
		case 2:
			ns = strings.TrimSpace(parts[0])
			name = strings.TrimSpace(parts[1])
			if ns == "" {
				return nsName{}, false
			}
		case 3:
			if !strings.EqualFold(strings.TrimSpace(parts[0]), "service") {
				return nsName{}, false
			}
			ns = strings.TrimSpace(parts[1])
			name = strings.TrimSpace(parts[2])
			if ns == "" {
				return nsName{}, false
			}
		default:
			return nsName{}, false
		}
	}

	if idx := strings.LastIndexByte(name, ':'); idx > 0 && isAllDigits(name[idx+1:]) {
		name = name[:idx]
	}
	if name == "" {
		return nsName{}, false
	}
	return nsName{namespace: ns, name: name}, true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (g *Graph) indexNode(n *nodeState) {
	g.syncNodeIndexes(n, true)
}

func (g *Graph) unindexNode(n *nodeState) {
	g.syncNodeIndexes(n, false)
}

func (g *Graph) syncNodeIndexes(n *nodeState, add bool) {
	g.syncNamespaceAndOwnerIndexes(n, add)

	switch n.kind {
	case "Node":
		if n.name != "" {
			updateSet(g.nodesByName, n.name, n.uid, add)
		}
	case "Pod":
		g.syncPodIndexes(n, add)
	case "Service":
		g.syncServiceIndexes(n, add)
	case "EndpointSlice":
		g.syncEndpointSliceIndexes(n, add)
	}

	if n.isRouter {
		for _, backend := range n.backends {
			updateSet(g.routesByBackend, backend, n.uid, add)
		}
	}
}

func (g *Graph) syncNamespaceAndOwnerIndexes(n *nodeState, add bool) {
	if n.kind == "Namespace" {
		if n.name != "" {
			updateSet(g.namespacesByName, n.name, n.uid, add)
		}
	} else if n.namespace != "" {
		updateSet(g.byNamespace, n.namespace, n.uid, add)
	}

	if n.ownerUID != "" && n.ownerUID != n.uid {
		updateSet(g.byOwnerUID, n.ownerUID, n.uid, add)
	}
}

func (g *Graph) syncPodIndexes(n *nodeState, add bool) {
	if n.nodeName != "" {
		updateSet(g.podsByNodeName, n.nodeName, n.uid, add)
	}
	for k, v := range n.labels {
		updateSet(g.podsByLabel, nsLabel{namespace: n.namespace, key: k, value: v}, n.uid, add)
	}
}

func (g *Graph) syncServiceIndexes(n *nodeState, add bool) {
	if n.name != "" {
		updateSet(g.servicesByName, nsName{namespace: n.namespace, name: n.name}, n.uid, add)
	}
	if !add {
		if n.hasSelectorAnchor {
			delSet(g.servicesBySelector, n.selectorAnchor, n.uid)
			n.hasSelectorAnchor = false
		}
		return
	}
	if len(n.selector) > 0 {
		anchor := g.chooseSelectorAnchor(n.namespace, n.selector)
		n.selectorAnchor = anchor
		n.hasSelectorAnchor = true
		addSet(g.servicesBySelector, anchor, n.uid)
	}
}

func (g *Graph) syncEndpointSliceIndexes(n *nodeState, add bool) {
	if n.serviceName != "" {
		updateSet(g.slicesByService, nsName{namespace: n.namespace, name: n.serviceName}, n.uid, add)
	}
	for _, targetUID := range n.targetUIDs {
		updateSet(g.slicesByTargetUID, targetUID, n.uid, add)
	}
}

// chooseSelectorAnchor picks the least-populated service selector bucket so pod
// lookups avoid scanning services that only share a broad common label.
func (g *Graph) chooseSelectorAnchor(namespace string, selector map[string]string) nsLabel {
	var best nsLabel
	bestSvcCount := 0
	bestPodCount := 0
	first := true

	for k, v := range selector {
		cand := nsLabel{namespace: namespace, key: k, value: v}
		svcCount := len(g.servicesBySelector[cand])
		podCount := len(g.podsByLabel[cand])
		if first ||
			svcCount < bestSvcCount ||
			(svcCount == bestSvcCount && podCount < bestPodCount) ||
			(svcCount == bestSvcCount && podCount == bestPodCount && (k < best.key || (k == best.key && v < best.value))) {
			best = cand
			bestSvcCount = svcCount
			bestPodCount = podCount
			first = false
		}
	}
	return best
}

func (g *Graph) visitDesiredEdges(cur *nodeState, visit func(model.Edge)) {
	g.visitContainsEdges(cur, visit)
	g.visitOwnedByEdges(cur, visit)
	g.visitScheduledOnEdges(cur, visit)
	g.visitSelectsEdges(cur, visit)
	g.visitHasEndpointEdges(cur, visit)
	g.visitRouteEdges(cur, visit)
}

func (g *Graph) visitContainsEdges(cur *nodeState, visit func(model.Edge)) {
	if cur.kind == "Namespace" {
		g.visitNamespaceContains(cur, visit)
		return
	}
	if cur.namespace == "" {
		return
	}
	for nsUID := range g.namespacesByName[cur.namespace] {
		if nsUID != cur.uid {
			visit(declaredEdge(EdgeContains, nsUID, cur.uid, "metadata.namespace"))
		}
	}
}

func (g *Graph) visitNamespaceContains(ns *nodeState, visit func(model.Edge)) {
	if ns.name == "" {
		return
	}
	for resUID := range g.byNamespace[ns.name] {
		if resUID != ns.uid {
			visit(declaredEdge(EdgeContains, ns.uid, resUID, "metadata.namespace"))
		}
	}
}

func (g *Graph) visitOwnedByEdges(cur *nodeState, visit func(model.Edge)) {
	if cur.ownerUID != "" && cur.ownerUID != cur.uid {
		if _, ok := g.nodes[cur.ownerUID]; ok {
			visit(declaredEdge(EdgeOwnedBy, cur.uid, cur.ownerUID, "metadata.ownerReferences"))
		}
	}
	for childUID := range g.byOwnerUID[cur.uid] {
		if childUID != cur.uid {
			visit(declaredEdge(EdgeOwnedBy, childUID, cur.uid, "metadata.ownerReferences"))
		}
	}
}

func (g *Graph) visitScheduledOnEdges(cur *nodeState, visit func(model.Edge)) {
	switch cur.kind {
	case "Pod":
		g.visitPodScheduledOn(cur, visit)
	case "Node":
		g.visitNodeScheduledPods(cur, visit)
	}
}

func (g *Graph) visitPodScheduledOn(pod *nodeState, visit func(model.Edge)) {
	if pod.nodeName == "" {
		return
	}
	for nodeUID := range g.nodesByName[pod.nodeName] {
		if nodeUID != pod.uid {
			visit(declaredEdge(EdgeScheduledOn, pod.uid, nodeUID, "spec.nodeName"))
		}
	}
}

func (g *Graph) visitNodeScheduledPods(node *nodeState, visit func(model.Edge)) {
	if node.name == "" {
		return
	}
	for podUID := range g.podsByNodeName[node.name] {
		if podUID != node.uid {
			visit(declaredEdge(EdgeScheduledOn, podUID, node.uid, "spec.nodeName"))
		}
	}
}

func (g *Graph) visitSelectsEdges(cur *nodeState, visit func(model.Edge)) {
	switch cur.kind {
	case "Service":
		g.visitServiceSelectsPods(cur, visit)
	case "Pod":
		g.visitPodSelectedByServices(cur, visit)
	}
}

func (g *Graph) visitServiceSelectsPods(svc *nodeState, visit func(model.Edge)) {
	if len(svc.selector) == 0 {
		return
	}
	smallest := g.smallestPodBucket(svc.namespace, svc.selector)
	for podUID := range smallest {
		if podUID == svc.uid {
			continue
		}
		pod := g.nodes[podUID]
		if pod == nil || !matchesSelector(svc.selector, pod.labels) {
			continue
		}
		visit(declaredEdge(EdgeSelects, svc.uid, podUID, "spec.selector"))
	}
}

func (g *Graph) visitPodSelectedByServices(pod *nodeState, visit func(model.Edge)) {
	for k, v := range pod.labels {
		bucket := g.servicesBySelector[nsLabel{namespace: pod.namespace, key: k, value: v}]
		for svcUID := range bucket {
			if svcUID == pod.uid {
				continue
			}
			svc := g.nodes[svcUID]
			if svc == nil || !matchesSelector(svc.selector, pod.labels) {
				continue
			}
			visit(declaredEdge(EdgeSelects, svcUID, pod.uid, "spec.selector"))
		}
	}
}

func (g *Graph) visitHasEndpointEdges(cur *nodeState, visit func(model.Edge)) {
	switch cur.kind {
	case "Service":
		g.visitServiceEndpointSlices(cur, visit)
	case "EndpointSlice":
		g.visitEndpointSliceServices(cur, visit)
		g.visitEndpointSliceTargets(cur, visit)
	}
	g.visitTargetEndpointSlices(cur, visit)
}

func (g *Graph) visitServiceEndpointSlices(svc *nodeState, visit func(model.Edge)) {
	if svc.name == "" {
		return
	}
	for sliceUID := range g.slicesByService[nsName{namespace: svc.namespace, name: svc.name}] {
		if sliceUID != svc.uid {
			visit(declaredEdge(EdgeHasEndpoint, svc.uid, sliceUID, "endpointslice.service_name"))
		}
	}
}

func (g *Graph) visitEndpointSliceServices(slice *nodeState, visit func(model.Edge)) {
	if slice.serviceName == "" {
		return
	}
	for svcUID := range g.servicesByName[nsName{namespace: slice.namespace, name: slice.serviceName}] {
		if svcUID != slice.uid {
			visit(declaredEdge(EdgeHasEndpoint, svcUID, slice.uid, "endpointslice.service_name"))
		}
	}
}

func (g *Graph) visitEndpointSliceTargets(slice *nodeState, visit func(model.Edge)) {
	for _, targetUID := range slice.targetUIDs {
		if targetUID == slice.uid {
			continue
		}
		if _, ok := g.nodes[targetUID]; ok {
			visit(declaredEdge(EdgeHasEndpoint, slice.uid, targetUID, "endpointslice.targetRef"))
		}
	}
}

func (g *Graph) visitTargetEndpointSlices(target *nodeState, visit func(model.Edge)) {
	for sliceUID := range g.slicesByTargetUID[target.uid] {
		if sliceUID != target.uid {
			visit(declaredEdge(EdgeHasEndpoint, sliceUID, target.uid, "endpointslice.targetRef"))
		}
	}
}

func (g *Graph) visitRouteEdges(cur *nodeState, visit func(model.Edge)) {
	if cur.isRouter {
		g.visitRouterToServices(cur, visit)
	}
	if cur.kind == "Service" {
		g.visitServiceFromRouters(cur, visit)
	}
}

func (g *Graph) visitRouterToServices(router *nodeState, visit func(model.Edge)) {
	for _, backend := range router.backends {
		for svcUID := range g.servicesByName[backend] {
			if svcUID == router.uid {
				continue
			}
			visit(declaredEdge(EdgeRoutesTo, router.uid, svcUID, router.routeEvidence))
			visit(declaredEdge(EdgeExposedVia, svcUID, router.uid, router.routeEvidence))
		}
	}
}

func (g *Graph) visitServiceFromRouters(svc *nodeState, visit func(model.Edge)) {
	if svc.name == "" {
		return
	}
	for routerUID := range g.routesByBackend[nsName{namespace: svc.namespace, name: svc.name}] {
		if routerUID == svc.uid {
			continue
		}
		if router := g.nodes[routerUID]; router != nil {
			visit(declaredEdge(EdgeRoutesTo, routerUID, svc.uid, router.routeEvidence))
			visit(declaredEdge(EdgeExposedVia, svc.uid, routerUID, router.routeEvidence))
		}
	}
}

func (g *Graph) smallestPodBucket(namespace string, selector map[string]string) map[string]struct{} {
	var smallest map[string]struct{}
	first := true
	for k, v := range selector {
		bucket := g.podsByLabel[nsLabel{namespace: namespace, key: k, value: v}]
		if len(bucket) == 0 {
			return nil
		}
		if first || len(bucket) < len(smallest) {
			smallest = bucket
			first = false
		}
	}
	return smallest
}

func matchesSelector(selector, labels map[string]string) bool {
	if len(selector) == 0 || len(labels) < len(selector) {
		return false
	}
	for k, v := range selector {
		lv, ok := labels[k]
		if !ok || lv != v {
			return false
		}
	}
	return true
}

func declaredEdge(edgeType, from, to, evidence string) model.Edge {
	return model.Edge{
		ID:         edgeType + ":" + from + "->" + to,
		From:       from,
		To:         to,
		Type:       edgeType,
		Origin:     OriginDeclared,
		Evidence:   evidence,
		Confidence: 1.0,
	}
}

func (g *Graph) putEdge(edge model.Edge) bool {
	if existing, ok := g.edges[edge.ID]; ok && existing == edge {
		return false
	}
	g.edges[edge.ID] = edge
	addSet(g.outgoing, edge.From, edge.ID)
	addSet(g.incoming, edge.To, edge.ID)
	return true
}

func (g *Graph) removeEdge(id string) bool {
	edge, ok := g.edges[id]
	if !ok {
		return false
	}
	delete(g.edges, id)
	delSet(g.outgoing, edge.From, id)
	delSet(g.incoming, edge.To, id)
	return true
}

func (g *Graph) incidentEdgeIDs(uid string) []string {
	out := g.outgoing[uid]
	in := g.incoming[uid]
	total := len(out) + len(in)
	if total == 0 {
		return nil
	}
	ids := make([]string, 0, total)
	for id := range out {
		ids = append(ids, id)
	}
	for id := range in {
		if _, dup := out[id]; !dup {
			ids = append(ids, id)
		}
	}
	return ids
}

func updateSet[K comparable](m map[K]map[string]struct{}, key K, val string, add bool) {
	if add {
		addSet(m, key, val)
		return
	}
	delSet(m, key, val)
}

func addSet[K comparable](m map[K]map[string]struct{}, key K, val string) {
	s := m[key]
	if s == nil {
		s = make(map[string]struct{}, 1)
		m[key] = s
	}
	s[val] = struct{}{}
}

func delSet[K comparable](m map[K]map[string]struct{}, key K, val string) {
	s := m[key]
	if s == nil {
		return
	}
	delete(s, val)
	if len(s) == 0 {
		delete(m, key)
	}
}

func compareNSName(a, b nsName) int {
	if c := cmp.Compare(a.namespace, b.namespace); c != 0 {
		return c
	}
	return cmp.Compare(a.name, b.name)
}

func sortDeltas(deltas []model.Delta) {
	if len(deltas) < 2 {
		return
	}
	slices.SortFunc(deltas, func(a, b model.Delta) int {
		if c := cmp.Compare(a.Type, b.Type); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
}
