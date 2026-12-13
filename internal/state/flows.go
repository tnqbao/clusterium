package state

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

// Ingest records an agent heartbeat/loss update and aggregates resolved flows.
func (s *Store) Ingest(agent model.Agent, flows []model.Flow) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := agent.LastSeen
	if now.IsZero() {
		now = time.Now().UTC()
		agent.LastSeen = now
	}

	s.trackAgent(agent)
	if !s.Healthy() {
		s.addDropped(uint64(len(flows)))
		return
	}
	s.ingestFlows(flows, now)
}

func (s *Store) trackAgent(agent model.Agent) {
	agentID := agent.ID
	if agentID == "" {
		agentID = agent.Node
	}
	if agentID == "" {
		return
	}
	agent.ID = agentID
	if !boundedStrings(256, agent.ID, agent.Node, agent.Session, agent.Capability) {
		s.addDropped(1)
		return
	}

	prev, exists := s.agents[agentID]
	if !exists && len(s.agents) >= s.maxAgents {
		s.addDropped(1)
		return
	}

	if deltaLost := agentLostDelta(prev, exists, agent); deltaLost > 0 {
		s.addDropped(deltaLost)
	}
	if exists && prev.Session == agent.Session && agent.Lost < prev.Lost {
		agent.Lost = prev.Lost
	}

	s.agents[agentID] = agent
	agCopy := agent
	s.appendDelta(model.Delta{
		Type:  "agent_upsert",
		ID:    agentID,
		Agent: &agCopy,
	})
}

func agentLostDelta(prev model.Agent, exists bool, curr model.Agent) uint64 {
	if !exists || prev.Session != curr.Session {
		return curr.Lost
	}
	if curr.Lost <= prev.Lost {
		return 0
	}
	return curr.Lost - prev.Lost
}

const maxOwnerChainDepth = 16

func (s *Store) ingestFlows(flows []model.Flow, now time.Time) {
	if s.index == nil || len(flows) == 0 {
		return
	}

	for _, f := range flows {
		if f.Observed.IsZero() {
			f.Observed = now
		}
		if !validFlow(f) {
			s.addDropped(1)
			continue
		}
		resolved := s.index.Resolve(f)
		srcPodUID, dstPodUID := podEndpoints(resolved)
		for _, agg := range resolved {
			if agg.Key == "" {
				continue
			}
			if agg.Flow.Observed.IsZero() {
				agg.Flow.Observed = f.Observed
			}
			s.upsertAggregate(agg, srcPodUID, dstPodUID)
		}
	}
}

func podEndpoints(resolved []model.Aggregate) (string, string) {
	for _, agg := range resolved {
		if agg.Level == "pod" {
			return agg.From, agg.To
		}
	}
	return "", ""
}

func (s *Store) upsertAggregate(agg model.Aggregate, srcPodUID, dstPodUID string) {
	if !validAggregate(agg) {
		s.addDropped(1)
		return
	}
	if entry, exists := s.flows[agg.Key]; exists {
		if entry.agg.Flow.Bytes > math.MaxUint64-agg.Flow.Bytes || entry.agg.Flow.Packets > math.MaxUint64-agg.Flow.Packets {
			s.addDropped(1)
			return
		}
		// Evidence is the only variable-length field replaced on an update.
		next := entry.agg
		if agg.Evidence != "" {
			next.Evidence = agg.Evidence
		}
		delta := aggregateBytes(next) - aggregateBytes(entry.agg)
		if delta > s.maxFlowBytes-s.flowBytes {
			s.addDropped(1)
			return
		}
		s.flowBytes += delta
		s.updateAggregateEntry(entry, agg)
	} else {
		size := aggregateBytes(agg)
		if size > s.maxFlowBytes {
			s.addDropped(1)
			return
		}
		for len(s.flows) > 0 && (len(s.flows) >= s.maxFlows || size > s.maxFlowBytes-s.flowBytes) {
			s.evictOldestFlow()
			s.addDropped(1)
		}
		s.flowBytes += size
		s.insertAggregateEntry(agg)
	}

	s.recordFlowEdge(agg, srcPodUID, dstPodUID)
}

func (s *Store) updateAggregateEntry(entry *flowEntry, agg model.Aggregate) {
	entry.agg.Flow.Bytes += agg.Flow.Bytes
	entry.agg.Flow.Packets += agg.Flow.Packets
	if agg.Flow.Observed.After(entry.agg.Flow.Observed) {
		entry.agg.Flow.Observed = agg.Flow.Observed
	}
	if agg.Flow.Observed.After(entry.lastSeen) {
		entry.lastSeen = agg.Flow.Observed
	}
	if agg.Evidence != "" {
		entry.agg.Evidence = agg.Evidence
	}
	if agg.Confidence > 0 {
		entry.agg.Confidence = agg.Confidence
	}
	s.flowLRU.MoveToBack(entry.elem)

	aggCopy := entry.agg
	s.appendDelta(model.Delta{
		Type: "flow_upsert",
		ID:   aggCopy.Key,
		Flow: &aggCopy,
	})
}

func (s *Store) insertAggregateEntry(agg model.Aggregate) {
	elem := s.flowLRU.PushBack(agg.Key)
	s.flows[agg.Key] = &flowEntry{
		agg:      agg,
		lastSeen: agg.Flow.Observed,
		elem:     elem,
	}
	aggCopy := agg
	s.appendDelta(model.Delta{
		Type: "flow_upsert",
		ID:   aggCopy.Key,
		Flow: &aggCopy,
	})
}

func (s *Store) evictOldestFlow() {
	front := s.flowLRU.Front()
	if front == nil {
		return
	}
	evictKey := front.Value.(string)
	evictEntry, ok := s.flows[evictKey]
	if !ok {
		s.flowLRU.Remove(front)
		return
	}
	s.removeFlow(evictKey, evictEntry)
}

func (s *Store) recordFlowEdge(agg model.Aggregate, srcPodUID, dstPodUID string) {
	if agg.Level == "pod" {
		s.ensureExternalEndpoint(agg.From, agg.Key, agg.Flow.Observed)
		s.ensureExternalEndpoint(agg.To, agg.Key, agg.Flow.Observed)
	}

	nextEdge, ok := s.buildFlowEdge(agg, srcPodUID, dstPodUID)
	if !ok {
		return
	}

	if len(nextEdge.Evidence) > maxEdgeEvidenceBytes {
		s.addDropped(1)
		return
	}
	refs := s.observedRefs[nextEdge.ID]
	if refs == nil {
		refs = make(map[string]struct{})
		s.observedRefs[nextEdge.ID] = refs
	}
	refs[agg.Key] = struct{}{}

	prevEdge, exists := s.observedEdges[nextEdge.ID]
	if !exists || prevEdge.Evidence != nextEdge.Evidence || prevEdge.Confidence != nextEdge.Confidence {
		s.observedEdges[nextEdge.ID] = nextEdge
		if !exists {
			s.indexObservedEdge(nextEdge)
		}
		edgeCopy := nextEdge
		s.appendDelta(model.Delta{
			Type: "edge_upsert",
			ID:   nextEdge.ID,
			Edge: &edgeCopy,
		})
	}
}

func (s *Store) buildFlowEdge(agg model.Aggregate, srcPodUID, dstPodUID string) (model.Edge, bool) {
	edgeID, ok := flowEdgeID(agg.Level, agg.From, agg.To)
	if !ok {
		return model.Edge{}, false
	}

	fromEnt, okFrom := s.entities[agg.From]
	toEnt, okTo := s.entities[agg.To]
	if !okFrom || !okTo {
		return model.Edge{}, false
	}

	switch agg.Level {
	case "pod":
		return model.Edge{
			ID:         edgeID,
			From:       agg.From,
			To:         agg.To,
			Type:       "OBSERVED_NETWORK_FLOW",
			Origin:     "observed",
			Evidence:   agg.Evidence,
			Confidence: agg.Confidence,
		}, true
	case "workload":
		if fromEnt.Kind != "Workload" || toEnt.Kind != "Workload" || agg.Evidence == "" {
			return model.Edge{}, false
		}
		return model.Edge{
			ID:         edgeID,
			From:       agg.From,
			To:         agg.To,
			Type:       "OBSERVED_NETWORK_FLOW",
			Origin:     "inferred",
			Evidence:   s.inferredWorkloadEvidence(agg, srcPodUID, dstPodUID),
			Confidence: agg.Confidence,
		}, true
	default:
		return model.Edge{}, false
	}
}

func (s *Store) inferredWorkloadEvidence(agg model.Aggregate, srcPodUID, dstPodUID string) string {
	srcChain := s.ownerChain(srcPodUID, agg.From)
	dstChain := s.ownerChain(dstPodUID, agg.To)
	return fmt.Sprintf("owner_chain(src=%s,dst=%s);%s", srcChain, dstChain, agg.Evidence)
}

func (s *Store) ownerChain(startUID, targetUID string) string {
	if startUID == "" {
		return targetUID
	}
	chain := make([]string, 0, 4)
	chain = append(chain, startUID)
	if startUID == targetUID {
		return startUID
	}

	visited := make(map[string]struct{}, 4)
	visited[startUID] = struct{}{}
	cur := startUID

	for depth := 0; depth < maxOwnerChainDepth; depth++ {
		ent, ok := s.entities[cur]
		if !ok || ent.OwnerUID == "" {
			break
		}
		if _, seen := visited[ent.OwnerUID]; seen {
			break
		}
		visited[ent.OwnerUID] = struct{}{}
		cur = ent.OwnerUID
		chain = append(chain, cur)
		if cur == targetUID {
			break
		}
	}

	return strings.Join(chain, "->")
}

func (s *Store) indexObservedEdge(edge model.Edge) {
	for _, uid := range []string{edge.From, edge.To} {
		set := s.observedByEntity[uid]
		if set == nil {
			set = make(map[string]struct{})
			s.observedByEntity[uid] = set
		}
		set[edge.ID] = struct{}{}
	}
}

func (s *Store) unindexObservedEdge(edge model.Edge) {
	for _, uid := range []string{edge.From, edge.To} {
		if set := s.observedByEntity[uid]; set != nil {
			delete(set, edge.ID)
			if len(set) == 0 {
				delete(s.observedByEntity, uid)
			}
		}
	}
}

func (s *Store) removeObservedEdge(edgeID string) {
	delete(s.observedRefs, edgeID)
	edge, ok := s.observedEdges[edgeID]
	if !ok {
		return
	}
	delete(s.observedEdges, edgeID)
	s.unindexObservedEdge(edge)
	edgeCopy := edge
	s.appendDelta(model.Delta{
		Type: "edge_remove",
		ID:   edgeID,
		Edge: &edgeCopy,
	})
}

func (s *Store) removeObservedEdgesForEntity(uid string) {
	edgeIDs := s.observedByEntity[uid]
	if len(edgeIDs) == 0 {
		return
	}
	ids := make([]string, 0, len(edgeIDs))
	for id := range edgeIDs {
		ids = append(ids, id)
	}
	for _, id := range ids {
		s.removeObservedEdge(id)
	}
}

func (s *Store) ensureExternalEndpoint(uid, flowKey string, observed time.Time) {
	if !strings.HasPrefix(uid, "ip:") {
		return
	}
	if _, exists := s.entities[uid]; exists {
		refs := s.externalRefs[uid]
		if refs == nil {
			refs = make(map[string]struct{})
			s.externalRefs[uid] = refs
		}
		refs[flowKey] = struct{}{}
		return
	}
	if len(s.entities) >= s.maxEntities {
		s.addDropped(1)
		return
	}

	ip := strings.TrimPrefix(uid, "ip:")
	ent := model.Entity{
		UID:     uid,
		Kind:    "ExternalEndpoint",
		Name:    ip,
		IPs:     []string{ip},
		Created: observed,
	}
	if !s.putEntity(ent) {
		s.addDropped(1)
		return
	}
	s.externalRefs[uid] = map[string]struct{}{flowKey: {}}
	entCopy := cloneEntity(ent)
	s.appendDelta(model.Delta{
		Type:   "entity_upsert",
		ID:     uid,
		Entity: &entCopy,
	})
}

func (s *Store) removeFlow(key string, entry *flowEntry) {
	if entry.elem != nil {
		s.flowLRU.Remove(entry.elem)
	}
	delete(s.flows, key)
	s.flowBytes -= aggregateBytes(entry.agg)

	aggCopy := entry.agg
	s.appendDelta(model.Delta{
		Type: "flow_remove",
		ID:   key,
		Flow: &aggCopy,
	})

	if edgeID, ok := flowEdgeID(entry.agg.Level, entry.agg.From, entry.agg.To); ok {
		if refs := s.observedRefs[edgeID]; refs != nil {
			delete(refs, key)
			if len(refs) == 0 {
				s.removeObservedEdge(edgeID)
			}
		}
	}

	if entry.agg.Level == "pod" {
		s.releaseExternalEndpoint(entry.agg.From, key)
		s.releaseExternalEndpoint(entry.agg.To, key)
	}
}

func (s *Store) releaseExternalEndpoint(uid, flowKey string) {
	if !strings.HasPrefix(uid, "ip:") {
		return
	}
	refs := s.externalRefs[uid]
	if refs == nil {
		return
	}
	delete(refs, flowKey)
	if len(refs) > 0 {
		return
	}
	delete(s.externalRefs, uid)

	if ent, ok := s.entities[uid]; ok && ent.Kind == "ExternalEndpoint" {
		s.deleteEntity(uid)
		s.removeObservedEdgesForEntity(uid)
		entCopy := cloneEntity(ent)
		s.appendDelta(model.Delta{
			Type:   "entity_remove",
			ID:     uid,
			Entity: &entCopy,
		})
	}
}

// Prune expires flows, flow-derived edges, external endpoints, and stale agents older than TTL.
func (s *Store) Prune(now time.Time) {
	if s.ttl <= 0 {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if pruner, ok := s.index.(interface{ Prune(time.Time) }); ok {
		pruner.Prune(now)
	}

	for key, entry := range s.flows {
		if now.Sub(entry.lastSeen) > s.ttl {
			s.removeFlow(key, entry)
		}
	}

	for id, ag := range s.agents {
		if now.Sub(ag.LastSeen) > s.ttl {
			delete(s.agents, id)
			agCopy := ag
			s.appendDelta(model.Delta{
				Type:  "agent_remove",
				ID:    id,
				Agent: &agCopy,
			})
		}
	}
}

func flowEdgeID(level, from, to string) (string, bool) {
	if from == "" || to == "" {
		return "", false
	}
	switch level {
	case "pod":
		return fmt.Sprintf("observed:%s->%s", from, to), true
	case "workload":
		return fmt.Sprintf("inferred:workload:%s->%s", from, to), true
	default:
		return "", false
	}
}
