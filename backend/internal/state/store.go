package state

import (
	"cmp"
	"container/list"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

const (
	defaultMaxEntities = 10000
	defaultMaxFlows    = 100000
	defaultMaxAgents   = 4096
	defaultReplayCap   = 1024
)

// Graph maintains declared topology edges derived from Kubernetes entities.
type Graph interface {
	Upsert(model.Entity) []model.Delta
	Delete(string) []model.Delta
	Edges() []model.Edge
}

// Index indexes entities and resolves raw network flows into pod and rollup aggregates.
type Index interface {
	Upsert(model.Entity, time.Time)
	Delete(string, time.Time)
	Resolve(model.Flow) []model.Aggregate
}

// Classifier assigns technology/asset metadata to Workload and Pod entities.
type Classifier interface {
	Classify(model.Entity) model.Asset
}

type flowEntry struct {
	agg      model.Aggregate
	lastSeen time.Time
	elem     *list.Element
}

type replayRing struct {
	buf      []model.Delta
	head     int
	count    int
	bytes    int
	maxBytes int
	sizes    []int
}

func newReplayRing(capacity int) replayRing {
	if capacity <= 0 {
		capacity = defaultReplayCap
	}
	return replayRing{
		buf:      make([]model.Delta, min(capacity, maxReplayEntries)),
		sizes:    make([]int, min(capacity, maxReplayEntries)),
		maxBytes: maxReplayBytes,
	}
}

func (r *replayRing) push(d model.Delta) {
	if len(r.buf) == 0 {
		return
	}
	size := deltaBytes(d)
	for r.count > 0 && (r.count == len(r.buf) || size > r.maxBytes-r.bytes) {
		r.bytes -= r.sizes[r.head]
		r.buf[r.head] = model.Delta{}
		r.sizes[r.head] = 0
		r.head = (r.head + 1) % len(r.buf)
		r.count--
	}
	// Clear the previous history if the new delta cannot fit; clients
	// must resynchronize rather than read across a gap.
	if size > r.maxBytes {
		return
	}
	pos := (r.head + r.count) % len(r.buf)
	r.buf[pos] = d
	r.sizes[pos] = size
	r.bytes += size
	r.count++
}

func (r *replayRing) since(after, currentSeq uint64, limit int) ([]model.Delta, bool) {
	if after > currentSeq {
		return nil, false
	}
	if after == currentSeq {
		return nil, true
	}
	if r.count == 0 {
		return nil, false
	}
	oldestSeq := r.buf[r.head].Sequence
	if after+1 < oldestSeq {
		return nil, false
	}

	startOffset := int((after + 1) - oldestSeq)
	available := r.count - startOffset
	if limit > 0 && available > limit {
		available = limit
	}
	out := make([]model.Delta, 0, available)
	for i := 0; i < available; i++ {
		idx := (r.head + startOffset + i) % len(r.buf)
		out = append(out, cloneDelta(r.buf[idx]))
	}
	return out, true
}

// Store is a bounded, concurrency-safe in-memory store for Clusterium state.
type Store struct {
	mu sync.RWMutex

	graph      Graph
	index      Index
	classifier Classifier
	changes    func(*model.Entity, *model.Entity, time.Time) []model.Event

	maxEntities         int
	maxFlows            int
	maxAgents           int
	flowBytes           int
	maxFlowBytes        int
	entityBytes         int
	maxEntityBytes      int
	inventoryIncomplete atomic.Bool
	ttl                 time.Duration

	epoch string
	seq   uint64

	entities      map[string]model.Entity
	podContainers map[string]map[string]struct{} // podUID -> set of derived containerUIDs
	containsEdges map[string]model.Edge          // edgeID -> CONTAINS edge

	flows            map[string]*flowEntry
	flowLRU          *list.List                     // front = LRU, back = MRU (value = key string)
	observedEdges    map[string]model.Edge          // edgeID -> OBSERVED_NETWORK_FLOW edge
	observedRefs     map[string]map[string]struct{} // edgeID -> set of flow keys
	observedByEntity map[string]map[string]struct{} // entityUID -> set of observed edgeIDs
	externalRefs     map[string]map[string]struct{} // externalUID -> set of flow keys

	agents map[string]model.Agent
	replay replayRing

	dropped atomic.Uint64
}

// New constructs a bounded in-memory Store with the supplied collaborators.
func New(
	graph Graph,
	index Index,
	classifier Classifier,
	changes func(*model.Entity, *model.Entity, time.Time) []model.Event,
	maxEntities, maxFlows, replay int,
	ttl time.Duration,
) *Store {
	if maxEntities <= 0 {
		maxEntities = defaultMaxEntities
	}
	if maxFlows <= 0 {
		maxFlows = defaultMaxFlows
	}
	if replay <= 0 {
		replay = defaultReplayCap
	}

	return &Store{
		graph:            graph,
		index:            index,
		classifier:       classifier,
		changes:          changes,
		maxEntities:      min(maxEntities, maxStoreEntities),
		maxEntityBytes:   maxStoreEntityBytes,
		maxFlows:         min(maxFlows, maxStoreFlows),
		maxFlowBytes:     maxStoreFlowBytes,
		maxAgents:        defaultMaxAgents,
		ttl:              ttl,
		epoch:            newEpoch(),
		entities:         make(map[string]model.Entity),
		podContainers:    make(map[string]map[string]struct{}),
		containsEdges:    make(map[string]model.Edge),
		flows:            make(map[string]*flowEntry),
		flowLRU:          list.New(),
		observedEdges:    make(map[string]model.Edge),
		observedRefs:     make(map[string]map[string]struct{}),
		observedByEntity: make(map[string]map[string]struct{}),
		externalRefs:     make(map[string]map[string]struct{}),
		agents:           make(map[string]model.Agent),
		replay:           newReplayRing(replay),
	}
}

func newEpoch() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// Dropped returns the total number of dropped or evicted items and agent-reported losses.
func (s *Store) Dropped() uint64 {
	return s.dropped.Load()
}

// Bind verifies that uid refers to a live, non-terminating, running Pod matching node and sa.
func (s *Store) Bind(uid, node, sa string) bool {
	if uid == "" || node == "" || sa == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.Healthy() {
		return false
	}
	ent, ok := s.entities[uid]
	if !ok {
		return false
	}
	return ent.Kind == "Pod" &&
		!ent.Terminating &&
		ent.Phase == "Running" &&
		ent.NodeName == node &&
		ent.ServiceAccount == sa
}

// Snapshot returns a consistent point-in-time copy of the store state.
func (s *Store) Snapshot() model.Snapshot {
	epoch, seq, entities, edges, flows, agents := s.copySnapshot()

	slices.SortFunc(entities, func(a, b model.Entity) int {
		return cmp.Compare(a.UID, b.UID)
	})
	slices.SortFunc(edges, func(a, b model.Edge) int {
		if c := cmp.Compare(a.ID, b.ID); c != 0 {
			return c
		}
		if c := cmp.Compare(a.From, b.From); c != 0 {
			return c
		}
		if c := cmp.Compare(a.To, b.To); c != 0 {
			return c
		}
		return cmp.Compare(a.Type, b.Type)
	})
	slices.SortFunc(flows, func(a, b model.Aggregate) int {
		return cmp.Compare(a.Key, b.Key)
	})
	slices.SortFunc(agents, func(a, b model.Agent) int {
		return cmp.Compare(a.ID, b.ID)
	})

	return model.Snapshot{
		Epoch:    epoch,
		Sequence: seq,
		Entities: entities,
		Edges:    edges,
		Flows:    flows,
		Agents:   agents,
	}
}

func (s *Store) copySnapshot() (string, uint64, []model.Entity, []model.Edge, []model.Aggregate, []model.Agent) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entities := make([]model.Entity, 0, len(s.entities))
	for _, ent := range s.entities {
		entities = append(entities, cloneEntity(ent))
	}

	var graphEdges []model.Edge
	if s.graph != nil {
		graphEdges = s.graph.Edges()
	}
	edges := make([]model.Edge, 0, len(graphEdges)+len(s.containsEdges)+len(s.observedEdges))
	edges = append(edges, graphEdges...)
	for _, e := range s.containsEdges {
		edges = append(edges, e)
	}
	for _, e := range s.observedEdges {
		edges = append(edges, e)
	}

	flows := make([]model.Aggregate, 0, len(s.flows))
	for _, entry := range s.flows {
		flows = append(flows, entry.agg)
	}

	agents := make([]model.Agent, 0, len(s.agents))
	for _, ag := range s.agents {
		agents = append(agents, ag)
	}

	return s.epoch, s.seq, entities, edges, flows, agents
}

// Cursor returns the current epoch and sequence without copying the topology.
func (s *Store) Cursor() (string, uint64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.epoch, s.seq
}

// Since returns deltas strictly after the given sequence for the matching epoch.
// It returns false on epoch mismatch, replay gap, or invalid future sequence.
func (s *Store) Since(epoch string, after uint64, limit int) ([]model.Delta, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if epoch != s.epoch {
		return nil, false
	}
	return s.replay.since(after, s.seq, limit)
}

func (s *Store) appendDelta(d model.Delta) {
	s.seq++
	d.Epoch = s.epoch
	d.Sequence = s.seq
	if d.Event != nil {
		d.Event.Sequence = s.seq
		if d.Event.ID == "" {
			d.Event.ID = fmt.Sprintf("%s-%d", s.epoch, s.seq)
		}
		if d.ID == "" {
			d.ID = d.Event.ID
		}
	}
	if d.ID == "" {
		switch {
		case d.Entity != nil:
			d.ID = d.Entity.UID
		case d.Edge != nil:
			d.ID = d.Edge.ID
		case d.Flow != nil:
			d.ID = d.Flow.Key
		case d.Agent != nil:
			d.ID = d.Agent.ID
		}
	}
	s.replay.push(d)
}

func (s *Store) emitChanges(prev, curr *model.Entity, now time.Time) {
	if s.changes == nil {
		return
	}
	for _, ev := range s.changes(cloneEntityPtr(prev), cloneEntityPtr(curr), now) {
		evCopy := ev
		s.appendDelta(model.Delta{
			Type:  "lifecycle",
			ID:    evCopy.ID,
			Event: &evCopy,
		})
	}
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneEndpoints(eps []model.Endpoint) []model.Endpoint {
	if eps == nil {
		return nil
	}
	out := slices.Clone(eps)
	for i := range out {
		out[i].Ready = clonePtr(out[i].Ready)
	}
	return out
}

func cloneEntity(e model.Entity) model.Entity {
	c := e
	c.IPs = slices.Clone(e.IPs)
	c.Backends = slices.Clone(e.Backends)
	c.Labels = maps.Clone(e.Labels)
	c.Selector = maps.Clone(e.Selector)
	c.Containers = slices.Clone(e.Containers)
	c.Endpoints = cloneEndpoints(e.Endpoints)
	c.Ports = slices.Clone(e.Ports)
	c.Ready = clonePtr(e.Ready)
	c.ControlPlane = clonePtr(e.ControlPlane)
	c.Replicas = clonePtr(e.Replicas)
	c.Desired = clonePtr(e.Desired)
	c.Updated = clonePtr(e.Updated)
	c.Asset = clonePtr(e.Asset)
	return c
}

func cloneEntityPtr(e *model.Entity) *model.Entity {
	if e == nil {
		return nil
	}
	c := cloneEntity(*e)
	return &c
}

func cloneDelta(d model.Delta) model.Delta {
	c := d
	c.Entity = cloneEntityPtr(d.Entity)
	c.Edge = clonePtr(d.Edge)
	c.Flow = clonePtr(d.Flow)
	c.Agent = clonePtr(d.Agent)
	c.Event = clonePtr(d.Event)
	return c
}
