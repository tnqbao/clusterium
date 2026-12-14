package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/tnqbao/clusterium/internal/model"
)

const (
	defaultListLimit = 100
	maxListLimit     = 1000
	maxFilterBytes   = 1024
	maxOwnerDepth    = 32
)

type filterParams struct {
	namespace string
	workload  string
	node      string
	typ       string
	offset    int
	limit     int
}

func (p filterParams) hasEntityFilters() bool {
	return p.namespace != "" || p.workload != "" || p.node != "" || p.typ != ""
}

func parseFilterParams(r *http.Request) (filterParams, error) {
	q := r.URL.Query()
	p := filterParams{
		namespace: strings.TrimSpace(q.Get("namespace")),
		workload:  strings.TrimSpace(q.Get("workload")),
		node:      strings.TrimSpace(q.Get("node")),
		typ:       strings.TrimSpace(q.Get("type")),
		limit:     defaultListLimit,
	}

	for _, v := range []string{p.namespace, p.workload, p.node, p.typ} {
		if len(v) > maxFilterBytes {
			return filterParams{}, fmt.Errorf("filter exceeds size limit")
		}
	}
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return filterParams{}, fmt.Errorf("invalid offset %q", raw)
		}
		p.offset = v
	}

	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return filterParams{}, fmt.Errorf("invalid limit %q", raw)
		}
		if v == 0 {
			p.limit = defaultListLimit
		} else if v > maxListLimit {
			p.limit = maxListLimit
		} else {
			p.limit = v
		}
	}

	return p, nil
}

func paginate[T any](items []T, offset, limit int) ListResponse[T] {
	total := len(items)
	if offset >= total {
		return ListResponse[T]{
			Items:  []T{},
			Total:  total,
			Offset: offset,
			Limit:  limit,
		}
	}
	end := min(offset+limit, total)
	paged := make([]T, end-offset)
	copy(paged, items[offset:end])
	return ListResponse[T]{
		Items:  paged,
		Total:  total,
		Offset: offset,
		Limit:  limit,
	}
}

func indexEntities(entities []model.Entity) map[string]model.Entity {
	byUID := make(map[string]model.Entity, len(entities))
	for _, e := range entities {
		if e.UID != "" {
			byUID[e.UID] = e
		}
	}
	return byUID
}

func filterEntities(entities []model.Entity, p filterParams, kindMatch func(model.Entity) bool) []model.Entity {
	byUID := indexEntities(entities)
	out := make([]model.Entity, 0)
	for _, e := range entities {
		if kindMatch != nil && !kindMatch(e) {
			continue
		}
		if !matchesEntity(e, p, byUID) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func matchesEntity(e model.Entity, p filterParams, byUID map[string]model.Entity) bool {
	if !matchesScopedAttr(e.Kind, "Namespace", e.Name, e.Namespace, p.namespace) {
		return false
	}
	if !matchesScopedAttr(e.Kind, "Node", e.Name, e.NodeName, p.node) {
		return false
	}
	if !matchesEntityType(e, p.typ) {
		return false
	}
	if p.workload != "" && !matchesWorkloadChain(e, p.workload, byUID) {
		return false
	}
	return true
}

func matchesScopedAttr(kind, targetKind, name, attr, want string) bool {
	if want == "" {
		return true
	}
	if strings.EqualFold(kind, targetKind) {
		return name == want || attr == want
	}
	return attr == want
}

func matchesEntityType(e model.Entity, typ string) bool {
	if typ == "" {
		return true
	}
	if strings.EqualFold(e.Kind, typ) {
		return true
	}
	return e.ResourceKind != "" && strings.EqualFold(e.ResourceKind, typ)
}

func matchesWorkloadChain(e model.Entity, workload string, byUID map[string]model.Entity) bool {
	visited := make(map[string]bool)
	cur := e
	for depth := 0; depth < maxOwnerDepth; depth++ {
		if matchesSingleWorkload(cur, workload) {
			return true
		}
		if cur.UID != "" {
			visited[cur.UID] = true
		}
		if cur.OwnerUID == "" {
			return false
		}
		if cur.OwnerUID == workload {
			return true
		}
		if visited[cur.OwnerUID] {
			return false
		}
		parent, ok := byUID[cur.OwnerUID]
		if !ok {
			return false
		}
		cur = parent
	}
	return false
}

func matchesSingleWorkload(e model.Entity, workload string) bool {
	if e.UID == workload || e.Name == workload {
		return true
	}
	if strings.Contains(workload, "/") && strings.EqualFold(e.Kind+"/"+e.Name, workload) {
		return true
	}
	return false
}

func filterTopology(snap model.Snapshot, p filterParams) model.Snapshot {
	if !p.hasEntityFilters() {
		return normalizeSnapshotSlices(snap)
	}

	byUID := indexEntities(snap.Entities)
	entities, keptUIDs := filterTopologyEntities(snap.Entities, p, byUID)
	return model.Snapshot{
		Epoch:    snap.Epoch,
		Sequence: snap.Sequence,
		Entities: entities,
		Edges:    filterTopologyEdges(snap.Edges, keptUIDs),
		Flows:    filterTopologyFlows(snap.Flows, p, byUID, keptUIDs),
		Agents:   filterTopologyAgents(snap.Agents, p),
	}
}

func filterTopologyEntities(entities []model.Entity, p filterParams, byUID map[string]model.Entity) ([]model.Entity, map[string]bool) {
	out := make([]model.Entity, 0)
	keptUIDs := make(map[string]bool)
	for _, e := range entities {
		if !matchesEntity(e, p, byUID) {
			continue
		}
		out = append(out, e)
		if e.UID != "" {
			keptUIDs[e.UID] = true
		}
	}
	return out, keptUIDs
}

func filterTopologyEdges(edges []model.Edge, keptUIDs map[string]bool) []model.Edge {
	out := make([]model.Edge, 0)
	for _, edge := range edges {
		if keptUIDs[edge.From] && keptUIDs[edge.To] {
			out = append(out, edge)
		}
	}
	return out
}

func filterTopologyFlows(flows []model.Aggregate, p filterParams, byUID map[string]model.Entity, keptUIDs map[string]bool) []model.Aggregate {
	out := make([]model.Aggregate, 0)
	for _, fl := range flows {
		_, fromKnown := byUID[fl.From]
		_, toKnown := byUID[fl.To]
		if (fromKnown && !keptUIDs[fl.From]) || (toKnown && !keptUIDs[fl.To]) {
			continue
		}
		if keptUIDs[fl.From] || keptUIDs[fl.To] || (p.node != "" && fl.Flow.Node == p.node) {
			out = append(out, fl)
		}
	}
	return out
}

func filterTopologyAgents(agents []model.Agent, p filterParams) []model.Agent {
	if p.node != "" {
		return filterAgents(agents, p)
	}
	if agents == nil {
		return []model.Agent{}
	}
	return agents
}

func normalizeSnapshotSlices(snap model.Snapshot) model.Snapshot {
	if snap.Entities == nil {
		snap.Entities = []model.Entity{}
	}
	if snap.Edges == nil {
		snap.Edges = []model.Edge{}
	}
	if snap.Flows == nil {
		snap.Flows = []model.Aggregate{}
	}
	if snap.Agents == nil {
		snap.Agents = []model.Agent{}
	}
	return snap
}

func filterFlows(snap model.Snapshot, p filterParams) []model.Aggregate {
	byUID := indexEntities(snap.Entities)
	out := make([]model.Aggregate, 0, len(snap.Flows))
	for _, fl := range snap.Flows {
		if p.node != "" && fl.Flow.Node != p.node {
			continue
		}
		if p.typ != "" &&
			!strings.EqualFold(fl.Level, p.typ) &&
			!strings.EqualFold(fl.Flow.Protocol, p.typ) &&
			!strings.EqualFold(fl.Flow.Direction, p.typ) {
			continue
		}
		if p.namespace != "" || p.workload != "" {
			if !flowEndpointMatches(fl, p, byUID) {
				continue
			}
		}
		out = append(out, fl)
	}
	return out
}

func flowEndpointMatches(fl model.Aggregate, p filterParams, byUID map[string]model.Entity) bool {
	epFilter := filterParams{
		namespace: p.namespace,
		workload:  p.workload,
	}
	if from, ok := byUID[fl.From]; ok && matchesEntity(from, epFilter, byUID) {
		return true
	}
	if to, ok := byUID[fl.To]; ok && matchesEntity(to, epFilter, byUID) {
		return true
	}
	return false
}

func filterAgents(agents []model.Agent, p filterParams) []model.Agent {
	out := make([]model.Agent, 0, len(agents))
	for _, a := range agents {
		if p.node != "" && a.Node != p.node {
			continue
		}
		out = append(out, a)
	}
	return out
}

func isWorkloadKind(kind string) bool {
	switch strings.ToLower(kind) {
	case "deployment", "replicaset", "statefulset", "daemonset", "job", "cronjob", "replicationcontroller", "workload":
		return true
	default:
		return false
	}
}

func isPodsSynced(status map[string]bool) bool {
	for k, v := range status {
		if strings.EqualFold(k, "pods") && v {
			return true
		}
	}
	return false
}
