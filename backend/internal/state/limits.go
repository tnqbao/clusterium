package state

import (
	"math"

	"github.com/tnqbao/clusterium/internal/model"
)

const (
	maxStoreEntities      = 50000
	maxStoreFlows         = 150000
	maxReplayEntries      = 8192
	maxReplayBytes        = 32 << 20
	maxStoreEntityBytes   = 128 << 20
	maxEntityPayloadBytes = 256 << 10
	maxEdgeEvidenceBytes  = 4096
)

// Healthy is sticky on authoritative inventory rejection or dependent graph
// or identity capacity failure. Runtime readiness must consult this state.
func (s *Store) Healthy() bool {
	if s.inventoryIncomplete.Load() {
		return false
	}
	for _, dep := range []any{s.graph, s.index} {
		if h, ok := dep.(interface{ Healthy() bool }); ok && !h.Healthy() {
			return false
		}
	}
	return true
}

func (s *Store) rejectInventory() {
	s.inventoryIncomplete.Store(true)
	s.addDropped(1)
}

// Saturation avoids wrapping a cumulative loss counter on remote input.
func (s *Store) addDropped(n uint64) {
	for {
		old := s.dropped.Load()
		next := old + n
		if n > math.MaxUint64-old {
			next = math.MaxUint64
		}
		if s.dropped.CompareAndSwap(old, next) {
			return
		}
	}
}

func (s *Store) canStoreEntity(e model.Entity) bool {
	old, exists := s.entities[e.UID]
	if !exists && len(s.entities) >= s.maxEntities {
		return false
	}
	size := model.EstimatedEntityBytes(e)
	if size > maxEntityPayloadBytes {
		return false
	}
	previous := 0
	if exists {
		previous = model.EstimatedEntityBytes(old)
	}
	return size <= s.maxEntityBytes-s.entityBytes+previous
}

func (s *Store) putEntity(e model.Entity) bool {
	if !s.canStoreEntity(e) {
		return false
	}
	if old, exists := s.entities[e.UID]; exists {
		s.entityBytes -= model.EstimatedEntityBytes(old)
	}
	s.entities[e.UID] = e
	s.entityBytes += model.EstimatedEntityBytes(e)

	return true
}

func (s *Store) deleteEntity(uid string) {
	if old, exists := s.entities[uid]; exists {
		s.entityBytes -= model.EstimatedEntityBytes(old)
		delete(s.entities, uid)
	}
}

func deltaBytes(d model.Delta) int {
	n := 256 + len(d.Epoch) + len(d.Type) + len(d.ID)
	if e := d.Entity; e != nil {
		n += model.EstimatedEntityBytes(*e)
	}
	if e := d.Edge; e != nil {
		n += 256 + len(e.ID) + len(e.From) + len(e.To) + len(e.Type) + len(e.Origin) + len(e.Evidence)
	}
	if a := d.Flow; a != nil {
		n += 512 + len(a.Key) + len(a.Level) + len(a.From) + len(a.To) + len(a.Evidence) + len(a.Flow.SrcIP) + len(a.Flow.DstIP) + len(a.Flow.Protocol) + len(a.Flow.Direction) + len(a.Flow.Node) + len(a.Flow.BackendIP)
	}
	if a := d.Agent; a != nil {
		n += 256 + len(a.ID) + len(a.Node) + len(a.Session) + len(a.Capability)
	}
	if e := d.Event; e != nil {
		n += 256 + len(e.ID) + len(e.UID) + len(e.Type) + len(e.Source) + len(e.Previous) + len(e.Current)
	}
	return n
}

func boundedStrings(max int, fields ...string) bool {
	for _, field := range fields {
		if len(field) > max {
			return false
		}
	}
	return true
}

func validFlow(f model.Flow) bool {
	return boundedStrings(64, f.SrcIP, f.DstIP, f.BackendIP) && boundedStrings(32, f.Protocol, f.Direction) && boundedStrings(256, f.Node)
}

func validAggregate(a model.Aggregate) bool {
	return boundedStrings(4096, a.Key, a.Evidence) && boundedStrings(1024, a.From, a.To) && boundedStrings(32, a.Level) && validFlow(a.Flow)
}

// Flow budget covers retained aggregates and estimated LRU/index overhead.
// Observed edge counts are also bounded by the number of retained flow keys.
const maxStoreFlowBytes = 256 << 20

func aggregateBytes(a model.Aggregate) int {
	return 1024 + deltaBytes(model.Delta{Flow: &a})
}
