package topology

import (
	"cmp"
	"maps"
	"slices"
	"strings"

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
	nodes map[string]*nodeState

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
	return &Graph{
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

	cur := projectEntity(e)
	old := g.nodes[cur.uid]
	if old != nil && old.equal(cur) {
		return nil
	}

	if old != nil {
		g.unindexNode(old)
	}
	g.nodes[cur.uid] = cur
	g.indexNode(cur)

	var deltas []model.Delta
	if old == nil {
		g.visitDesiredEdges(cur, func(edge model.Edge) {
			if g.putEdge(edge) {
				edgeCopy := edge
				deltas = append(deltas, model.Delta{
					Type: DeltaEdgeUpsert,
					ID:   edgeCopy.ID,
					Edge: &edgeCopy,
				})
			}
		})
	} else {
		desired := make(map[string]model.Edge, len(g.outgoing[cur.uid])+len(g.incoming[cur.uid]))
		g.visitDesiredEdges(cur, func(edge model.Edge) {
			desired[edge.ID] = edge
		})

		for _, id := range g.incidentEdgeIDs(cur.uid) {
			if _, keep := desired[id]; !keep {
				if g.removeEdge(id) {
					deltas = append(deltas, model.Delta{
						Type: DeltaEdgeRemove,
						ID:   id,
					})
				}
			}
		}

		for _, edge := range desired {
			if g.putEdge(edge) {
				edgeCopy := edge
				deltas = append(deltas, model.Delta{
					Type: DeltaEdgeUpsert,
					ID:   edgeCopy.ID,
					Edge: &edgeCopy,
				})
			}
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
		n.serviceName = e.ServiceName
		if n.serviceName == "" && e.Labels != nil {
			n.serviceName = e.Labels["kubernetes.io/service-name"]
		}
		if len(e.Endpoints) > 0 {
			targets := make([]string, 0, len(e.Endpoints))
			for _, ep := range e.Endpoints {
				if ep.TargetUID != "" && ep.TargetUID != e.UID {
					targets = append(targets, ep.TargetUID)
				}
			}
			if len(targets) > 1 {
				slices.Sort(targets)
				targets = slices.Compact(targets)
			}
			if len(targets) > 0 {
				n.targetUIDs = targets
			}
		}
	}

	if ev, ok := routerEvidence(e.Kind, e.ResourceKind); ok {
		n.isRouter = true
		n.routeEvidence = ev
		if len(e.Backends) > 0 {
			backends := make([]nsName, 0, len(e.Backends))
			for _, raw := range e.Backends {
				if parsed, valid := parseBackend(e.Namespace, raw); valid {
					backends = append(backends, parsed)
				}
			}
			if len(backends) > 1 {
				slices.SortFunc(backends, compareNSName)
				backends = slices.Compact(backends)
			}
			if len(backends) > 0 {
				n.backends = backends
			}
		}
	}

	return n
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
	if n.kind == "Namespace" {
		if n.name != "" {
			addSet(g.namespacesByName, n.name, n.uid)
		}
	} else if n.namespace != "" {
		addSet(g.byNamespace, n.namespace, n.uid)
	}

	if n.ownerUID != "" && n.ownerUID != n.uid {
		addSet(g.byOwnerUID, n.ownerUID, n.uid)
	}

	switch n.kind {
	case "Node":
		if n.name != "" {
			addSet(g.nodesByName, n.name, n.uid)
		}
	case "Pod":
		if n.nodeName != "" {
			addSet(g.podsByNodeName, n.nodeName, n.uid)
		}
		for k, v := range n.labels {
			addSet(g.podsByLabel, nsLabel{namespace: n.namespace, key: k, value: v}, n.uid)
		}
	case "Service":
		if n.name != "" {
			addSet(g.servicesByName, nsName{namespace: n.namespace, name: n.name}, n.uid)
		}
		if len(n.selector) > 0 {
			anchor := g.chooseSelectorAnchor(n.namespace, n.selector)
			n.selectorAnchor = anchor
			n.hasSelectorAnchor = true
			addSet(g.servicesBySelector, anchor, n.uid)
		}
	case "EndpointSlice":
		if n.serviceName != "" {
			addSet(g.slicesByService, nsName{namespace: n.namespace, name: n.serviceName}, n.uid)
		}
		for _, targetUID := range n.targetUIDs {
			addSet(g.slicesByTargetUID, targetUID, n.uid)
		}
	}

	if n.isRouter {
		for _, backend := range n.backends {
			addSet(g.routesByBackend, backend, n.uid)
		}
	}
}

func (g *Graph) unindexNode(n *nodeState) {
	if n.kind == "Namespace" {
		if n.name != "" {
			delSet(g.namespacesByName, n.name, n.uid)
		}
	} else if n.namespace != "" {
		delSet(g.byNamespace, n.namespace, n.uid)
	}

	if n.ownerUID != "" && n.ownerUID != n.uid {
		delSet(g.byOwnerUID, n.ownerUID, n.uid)
	}

	switch n.kind {
	case "Node":
		if n.name != "" {
			delSet(g.nodesByName, n.name, n.uid)
		}
	case "Pod":
		if n.nodeName != "" {
			delSet(g.podsByNodeName, n.nodeName, n.uid)
		}
		for k, v := range n.labels {
			delSet(g.podsByLabel, nsLabel{namespace: n.namespace, key: k, value: v}, n.uid)
		}
	case "Service":
		if n.name != "" {
			delSet(g.servicesByName, nsName{namespace: n.namespace, name: n.name}, n.uid)
		}
		if n.hasSelectorAnchor {
			delSet(g.servicesBySelector, n.selectorAnchor, n.uid)
			n.hasSelectorAnchor = false
		}
	case "EndpointSlice":
		if n.serviceName != "" {
			delSet(g.slicesByService, nsName{namespace: n.namespace, name: n.serviceName}, n.uid)
		}
		for _, targetUID := range n.targetUIDs {
			delSet(g.slicesByTargetUID, targetUID, n.uid)
		}
	}

	if n.isRouter {
		for _, backend := range n.backends {
			delSet(g.routesByBackend, backend, n.uid)
		}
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
	uid := cur.uid

	// 1. CONTAINS: Namespace -> namespaced resource
	if cur.kind == "Namespace" {
		if cur.name != "" {
			for resUID := range g.byNamespace[cur.name] {
				if resUID != uid {
					visit(declaredEdge(EdgeContains, uid, resUID, "metadata.namespace"))
				}
			}
		}
	} else if cur.namespace != "" {
		for nsUID := range g.namespacesByName[cur.namespace] {
			if nsUID != uid {
				visit(declaredEdge(EdgeContains, nsUID, uid, "metadata.namespace"))
			}
		}
	}

	// 2. OWNED_BY: child -> owner
	if cur.ownerUID != "" && cur.ownerUID != uid {
		if _, ok := g.nodes[cur.ownerUID]; ok {
			visit(declaredEdge(EdgeOwnedBy, uid, cur.ownerUID, "metadata.ownerReferences"))
		}
	}
	for childUID := range g.byOwnerUID[uid] {
		if childUID != uid {
			visit(declaredEdge(EdgeOwnedBy, childUID, uid, "metadata.ownerReferences"))
		}
	}

	// 3. SCHEDULED_ON: Pod -> Node
	switch cur.kind {
	case "Pod":
		if cur.nodeName != "" {
			for nodeUID := range g.nodesByName[cur.nodeName] {
				if nodeUID != uid {
					visit(declaredEdge(EdgeScheduledOn, uid, nodeUID, "spec.nodeName"))
				}
			}
		}
	case "Node":
		if cur.name != "" {
			for podUID := range g.podsByNodeName[cur.name] {
				if podUID != uid {
					visit(declaredEdge(EdgeScheduledOn, podUID, uid, "spec.nodeName"))
				}
			}
		}
	}

	// 4. SELECTS: Service -> Pod (non-empty selector, same namespace)
	switch cur.kind {
	case "Service":
		if len(cur.selector) > 0 {
			smallest := g.smallestPodBucket(cur.namespace, cur.selector)
			for podUID := range smallest {
				if podUID == uid {
					continue
				}
				if pod := g.nodes[podUID]; pod != nil && matchesSelector(cur.selector, pod.labels) {
					visit(declaredEdge(EdgeSelects, uid, podUID, "spec.selector"))
				}
			}
		}
	case "Pod":
		for k, v := range cur.labels {
			for svcUID := range g.servicesBySelector[nsLabel{namespace: cur.namespace, key: k, value: v}] {
				if svcUID == uid {
					continue
				}
				if svc := g.nodes[svcUID]; svc != nil && matchesSelector(svc.selector, cur.labels) {
					visit(declaredEdge(EdgeSelects, svcUID, uid, "spec.selector"))
				}
			}
		}
	}

	// 5. HAS_ENDPOINT: Service -> EndpointSlice and EndpointSlice -> target UID
	switch cur.kind {
	case "Service":
		if cur.name != "" {
			for sliceUID := range g.slicesByService[nsName{namespace: cur.namespace, name: cur.name}] {
				if sliceUID != uid {
					visit(declaredEdge(EdgeHasEndpoint, uid, sliceUID, "endpointslice.service_name"))
				}
			}
		}
	case "EndpointSlice":
		if cur.serviceName != "" {
			for svcUID := range g.servicesByName[nsName{namespace: cur.namespace, name: cur.serviceName}] {
				if svcUID != uid {
					visit(declaredEdge(EdgeHasEndpoint, svcUID, uid, "endpointslice.service_name"))
				}
			}
		}
		for _, targetUID := range cur.targetUIDs {
			if targetUID != uid {
				if _, ok := g.nodes[targetUID]; ok {
					visit(declaredEdge(EdgeHasEndpoint, uid, targetUID, "endpointslice.targetRef"))
				}
			}
		}
	}
	for sliceUID := range g.slicesByTargetUID[uid] {
		if sliceUID != uid {
			visit(declaredEdge(EdgeHasEndpoint, sliceUID, uid, "endpointslice.targetRef"))
		}
	}

	// 6. ROUTES_TO & EXPOSED_VIA: Ingress/Gateway <-> Service
	if cur.isRouter {
		for _, backend := range cur.backends {
			for svcUID := range g.servicesByName[backend] {
				if svcUID != uid {
					visit(declaredEdge(EdgeRoutesTo, uid, svcUID, cur.routeEvidence))
					visit(declaredEdge(EdgeExposedVia, svcUID, uid, cur.routeEvidence))
				}
			}
		}
	}
	if cur.kind == "Service" && cur.name != "" {
		for routerUID := range g.routesByBackend[nsName{namespace: cur.namespace, name: cur.name}] {
			if routerUID == uid {
				continue
			}
			if router := g.nodes[routerUID]; router != nil {
				visit(declaredEdge(EdgeRoutesTo, routerUID, uid, router.routeEvidence))
				visit(declaredEdge(EdgeExposedVia, uid, routerUID, router.routeEvidence))
			}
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
