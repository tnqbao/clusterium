package state

import (
	"fmt"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

// Upsert inserts or updates an entity, skipping unchanged ResourceVersions,
// classifying Workload/Pod entities, deriving Container entities from Pod statuses,
// and recording graph, index, and lifecycle deltas.
func (s *Store) Upsert(entity model.Entity) {
	if entity.UID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	prev, exists := s.entities[entity.UID]
	if exists && entity.ResourceVersion != "" && prev.ResourceVersion == entity.ResourceVersion {
		return
	}
	if !exists && len(s.entities) >= s.maxEntities {
		s.dropped.Add(1)
		return
	}

	stored := cloneEntity(entity)
	if s.classifier != nil && (stored.Kind == "Workload" || stored.Kind == "Pod") {
		if asset := s.classifier.Classify(stored); asset != (model.Asset{}) {
			stored.Asset = &asset
		}
	}

	s.entities[stored.UID] = stored

	entCopy := cloneEntity(stored)
	s.appendDelta(model.Delta{
		Type:   "entity_upsert",
		ID:     stored.UID,
		Entity: &entCopy,
	})

	now := time.Now().UTC()
	if s.index != nil {
		s.index.Upsert(cloneEntity(stored), now)
	}
	if s.graph != nil {
		for _, d := range s.graph.Upsert(cloneEntity(stored)) {
			s.appendDelta(d)
		}
	}

	var prevPtr *model.Entity
	if exists {
		prevPtr = &prev
	}
	s.emitChanges(prevPtr, &stored, now)

	if stored.Kind == "Pod" {
		s.reconcilePodContainers(stored)
	}
}

// Delete removes an entity by UID along with any derived Container entities and CONTAINS edges.
func (s *Store) Delete(uid string) {
	if uid == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	prev, exists := s.entities[uid]
	if !exists {
		return
	}

	delete(s.entities, uid)
	delete(s.externalRefs, uid)
	prevCopy := cloneEntity(prev)
	s.appendDelta(model.Delta{
		Type:   "entity_remove",
		ID:     uid,
		Entity: &prevCopy,
	})

	now := time.Now().UTC()
	if s.index != nil {
		s.index.Delete(uid, now)
	}
	if s.graph != nil {
		for _, d := range s.graph.Delete(uid) {
			s.appendDelta(d)
		}
	}
	s.removeObservedEdgesForEntity(uid)
	s.emitChanges(&prev, nil, now)

	if prev.Kind == "Pod" {
		s.removePodContainers(uid)
	}
}

func (s *Store) reconcilePodContainers(pod model.Entity) {
	prevSet := s.podContainers[pod.UID]
	nextSet := make(map[string]struct{}, len(pod.Containers))

	for _, c := range pod.Containers {
		if c.Name == "" {
			continue
		}
		cuid := fmt.Sprintf("container:%s:%s", pod.UID, c.Name)
		if _, already := s.entities[cuid]; !already && len(s.entities) >= s.maxEntities {
			s.dropped.Add(1)
			continue
		}

		nextSet[cuid] = struct{}{}
		ready := c.Ready
		cent := model.Entity{
			UID:         cuid,
			Kind:        "Container",
			Name:        c.Name,
			Namespace:   pod.Namespace,
			NodeName:    pod.NodeName,
			OwnerUID:    pod.UID,
			Phase:       c.State,
			Ready:       &ready,
			Terminating: pod.Terminating,
			Created:     pod.Created,
			Containers:  []model.Container{c},
		}
		s.entities[cuid] = cent

		centCopy := cloneEntity(cent)
		s.appendDelta(model.Delta{
			Type:   "entity_upsert",
			ID:     cuid,
			Entity: &centCopy,
		})

		edgeID := fmt.Sprintf("contains:%s:%s", pod.UID, cuid)
		if _, ok := s.containsEdges[edgeID]; !ok {
			edge := model.Edge{
				ID:         edgeID,
				From:       pod.UID,
				To:         cuid,
				Type:       "CONTAINS",
				Origin:     "derived",
				Evidence:   "pod_status",
				Confidence: 1.0,
			}
			s.containsEdges[edgeID] = edge
			edgeCopy := edge
			s.appendDelta(model.Delta{
				Type: "edge_upsert",
				ID:   edgeID,
				Edge: &edgeCopy,
			})
		}
	}

	for oldCUID := range prevSet {
		if _, keep := nextSet[oldCUID]; !keep {
			s.removeDerivedContainer(pod.UID, oldCUID)
		}
	}

	if len(nextSet) > 0 {
		s.podContainers[pod.UID] = nextSet
	} else {
		delete(s.podContainers, pod.UID)
	}
}

func (s *Store) removePodContainers(podUID string) {
	for cuid := range s.podContainers[podUID] {
		s.removeDerivedContainer(podUID, cuid)
	}
	delete(s.podContainers, podUID)
}

func (s *Store) removeDerivedContainer(podUID, cuid string) {
	edgeID := fmt.Sprintf("contains:%s:%s", podUID, cuid)
	if edge, ok := s.containsEdges[edgeID]; ok {
		delete(s.containsEdges, edgeID)
		edgeCopy := edge
		s.appendDelta(model.Delta{
			Type: "edge_remove",
			ID:   edgeID,
			Edge: &edgeCopy,
		})
	}
	if ent, ok := s.entities[cuid]; ok {
		delete(s.entities, cuid)
		s.removeObservedEdgesForEntity(cuid)
		entCopy := cloneEntity(ent)
		s.appendDelta(model.Delta{
			Type:   "entity_remove",
			ID:     cuid,
			Entity: &entCopy,
		})
	}
}
