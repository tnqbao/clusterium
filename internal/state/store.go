package state

import (
	"cmp"
	"container/list"
	"crypto/rand"
	"encoding/hex"
	"fmt"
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
	buf   []model.Delta
	head  int
	count int
}

func newReplayRing(capacity int) replayRing {
	if capacity <= 0 {
		capacity = defaultReplayCap
	}
	return replayRing{
		buf: make([]model.Delta, capacity),
	}
}

func (r *replayRing) push(d model.Delta) {
	if len(r.buf) == 0 {
		return
	}
	if r.count < len(r.buf) {
		idx := (r.head + r.count) % len(r.buf)
		r.buf[idx] = d
		r.count++
		return
	}
	r.buf[r.head] = d
	r.head = (r.head + 1) % len(r.buf)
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

	maxEntities int
	maxFlows    int
	maxAgents   int
	ttl         time.Duration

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
		maxEntities:      maxEntities,
		maxFlows:         maxFlows,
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
	var prevCopy, currCopy *model.Entity
	if prev != nil {
		c := cloneEntity(*prev)
		prevCopy = &c
	}
	if curr != nil {
		c := cloneEntity(*curr)
		currCopy = &c
	}
	for _, ev := range s.changes(prevCopy, currCopy, now) {
		evCopy := ev
		s.appendDelta(model.Delta{
			Type:  "lifecycle",
			ID:    evCopy.ID,
			Event: &evCopy,
		})
	}
}

func cloneEntity(e model.Entity) model.Entity {
	c := e
	if e.IPs != nil {
		c.IPs = append([]string(nil), e.IPs...)
	}
	if e.Backends != nil {
		c.Backends = append([]string(nil), e.Backends...)
	}
	if e.Labels != nil {
		c.Labels = make(map[string]string, len(e.Labels))
		for k, v := range e.Labels {
			c.Labels[k] = v
		}
	}
	if e.Selector != nil {
		c.Selector = make(map[string]string, len(e.Selector))
		for k, v := range e.Selector {
			c.Selector[k] = v
		}
	}
	if e.Containers != nil {
		c.Containers = append([]model.Container(nil), e.Containers...)
	}
	if e.Endpoints != nil {
		c.Endpoints = make([]model.Endpoint, len(e.Endpoints))
		for i, ep := range e.Endpoints {
			c.Endpoints[i] = ep
			if ep.Ready != nil {
				r := *ep.Ready
				c.Endpoints[i].Ready = &r
			}
		}
	}
	if e.Ports != nil {
		c.Ports = append([]model.Port(nil), e.Ports...)
	}
	if e.Ready != nil {
		v := *e.Ready
		c.Ready = &v
	}
	if e.Replicas != nil {
		v := *e.Replicas
		c.Replicas = &v
	}
	if e.Desired != nil {
		v := *e.Desired
		c.Desired = &v
	}
	if e.Updated != nil {
		v := *e.Updated
		c.Updated = &v
	}
	if e.Asset != nil {
		v := *e.Asset
		c.Asset = &v
	}
	return c
}

func cloneDelta(d model.Delta) model.Delta {
	c := d
	if d.Entity != nil {
		e := cloneEntity(*d.Entity)
		c.Entity = &e
	}
	if d.Edge != nil {
		e := *d.Edge
		c.Edge = &e
	}
	if d.Flow != nil {
		f := *d.Flow
		c.Flow = &f
	}
	if d.Agent != nil {
		a := *d.Agent
		c.Agent = &a
	}
	if d.Event != nil {
		ev := *d.Event
		c.Event = &ev
	}
	return c
}
