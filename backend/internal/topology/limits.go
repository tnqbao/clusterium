package topology

import "github.com/tnqbao/clusterium/internal/model"

const (
	defaultMaxNodes     = 50000
	defaultMaxEdges     = 250000
	defaultMaxNodeBytes = 128 << 20
	maxProjectionBytes  = 256 << 10
	maxProjectionItems  = 4096
	maxFieldBytes       = 1024
)

// Healthy reports whether the graph has remained within its configured capacity.
// Once false, the graph must be rebuilt from an authoritative inventory. This
// method and Dropped may be read concurrently with serialized graph mutations.
func (g *Graph) Healthy() bool { return g.dropped.Load() == 0 }

// Dropped counts upserts rejected because of capacity or a previously failed graph.
func (g *Graph) Dropped() uint64 { return g.dropped.Load() }

// failCapacity invalidates the complete graph, including previously published
// edges, rather than exposing a nondeterministic or stale partial topology.
func (g *Graph) failCapacity() []model.Delta {
	g.dropped.Add(1)
	deltas := make([]model.Delta, 0, len(g.edges))
	for id := range g.edges {
		deltas = append(deltas, model.Delta{Type: DeltaEdgeRemove, ID: id})
	}
	sortDeltas(deltas)
	g.nodes = nil
	g.nodeBytes = 0
	g.edges = nil
	g.outgoing = nil
	g.incoming = nil
	g.namespacesByName = nil
	g.byNamespace = nil
	g.byOwnerUID = nil
	g.nodesByName = nil
	g.podsByNodeName = nil
	g.podsByLabel = nil
	g.servicesBySelector = nil
	g.servicesByName = nil
	g.slicesByService = nil
	g.slicesByTargetUID = nil
	g.routesByBackend = nil
	return deltas
}

// projectionBytes estimates retained strings, records and index memberships.
// It is a conservative application budget, not an exact Go heap measurement.
// Validate collection and field lengths before allocating a projected node.
func projectionBytes(e model.Entity) (int, bool) {
	n := 1024
	add := func(value string) bool {
		if len(value) > maxFieldBytes || n > maxProjectionBytes-128-len(value) {
			return false
		}
		n += 128 + len(value)
		return true
	}
	for _, value := range []string{e.UID, e.Kind, e.ResourceKind, e.Name, e.Namespace, e.NodeName, e.OwnerUID, e.ServiceName} {
		if !add(value) {
			return 0, false
		}
	}
	kind := e.Kind
	if kind == "" {
		kind = e.ResourceKind
	}
	switch kind {
	case "Pod", "Service":
		values := e.Labels
		if kind == "Service" {
			values = e.Selector
		}
		if len(values) > maxProjectionItems {
			return 0, false
		}
		for k, v := range values {
			if !add(k) || !add(v) {
				return 0, false
			}
		}
	case "EndpointSlice":
		if !add(e.Labels["kubernetes.io/service-name"]) || len(e.Endpoints) > maxProjectionItems {
			return 0, false
		}
		for _, ep := range e.Endpoints {
			if !add(ep.TargetUID) {
				return 0, false
			}
		}
	}
	if _, ok := routerEvidence(e.Kind, e.ResourceKind); ok {
		if len(e.Backends) > maxProjectionItems {
			return 0, false
		}
		for _, backend := range e.Backends {
			if !add(backend) {
				return 0, false
			}
		}
	}
	return n, true
}
