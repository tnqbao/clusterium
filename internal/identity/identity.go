// Package identity maintains bounded, point-in-time indexes for resolving
// observed network flows to Kubernetes and infrastructure identities.
//
// Callers are responsible for synchronization and inventory limits.
package identity

import (
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

const (
	maxOwnerChainDepth       = 16
	defaultMaxRetiredHistory = 16384
)

const (
	linkGlobal = 0
	linkKey    = 1
)

type historyKind uint8

const (
	historyIP historyKind = iota + 1
	historyCgroup
)

type entitySnapshot struct {
	uid         string
	kind        string
	namespace   string
	nodeName    string
	ownerUID    string
	hostNetwork bool
}

type activeBinding struct {
	snap  entitySnapshot
	start time.Time
}

type historyInterval struct {
	snap  entitySnapshot
	start time.Time
	end   time.Time
}

type historyLink struct {
	prev *historyEntry
	next *historyEntry
}

type historyEntry struct {
	interval historyInterval
	kind     historyKind
	ip       netip.Addr
	cgroup   uint64
	links    [2]historyLink
}

type historyList struct {
	slot int
	head *historyEntry
	tail *historyEntry
	len  int
}

func (l *historyList) pushBack(e *historyEntry) {
	e.links[l.slot].prev = l.tail
	e.links[l.slot].next = nil
	if l.tail != nil {
		l.tail.links[l.slot].next = e
	} else {
		l.head = e
	}
	l.tail = e
	l.len++
}

func (l *historyList) remove(e *historyEntry) {
	prev := e.links[l.slot].prev
	next := e.links[l.slot].next
	if prev != nil {
		prev.links[l.slot].next = next
	} else {
		l.head = next
	}
	if next != nil {
		next.links[l.slot].prev = prev
	} else {
		l.tail = prev
	}
	e.links[l.slot].prev = nil
	e.links[l.slot].next = nil
	l.len--
}

type ipBucket struct {
	active  map[string]activeBinding
	history historyList
}

type cgroupBucket struct {
	active  map[string]activeBinding
	history historyList
}

type endpointBinding struct {
	targetUID string
	nodeName  string
}

type nodePortKey struct {
	protocol string
	port     int32
}

type entityRecord struct {
	entity    model.Entity
	ips       []netip.Addr
	cgroups   []uint64
	endpoints []endpointEntry
	nodePorts []nodePortKey
	since     time.Time
}

type endpointEntry struct {
	ip        netip.Addr
	targetUID string
	nodeName  string
}

type resolution struct {
	id         string
	snap       *entitySnapshot
	evidence   string
	confidence float64
}

// Index resolves observed network flows to Kubernetes entities using UID, IP,
// bounded historical ownership, EndpointSlice, owner chain, NodePort, and
// cgroup indexes.
type Index struct {
	historyLimit       int
	globalHistoryLimit int
	ttl                time.Duration
	latestNow          time.Time

	globalHistory historyList
	byUID         map[string]*entityRecord
	byIP          map[netip.Addr]*ipBucket
	byCgroup      map[uint64]*cgroupBucket
	byEndpoint    map[netip.Addr]map[string]endpointBinding
	byNodePort    map[nodePortKey]map[string]struct{}
}

// New creates a new identity Index with bounded historical ownership retention.
// If historyLimit <= 0, historical intervals are not retained.
// If ttl <= 0, historical intervals do not expire by age.
func New(historyLimit int, ttl time.Duration) *Index {
	return NewWithGlobalLimit(historyLimit, defaultMaxRetiredHistory, ttl)
}

// NewWithGlobalLimit creates a new identity Index with both per-key and global
// bounded historical ownership retention.
func NewWithGlobalLimit(historyLimit, globalHistoryLimit int, ttl time.Duration) *Index {
	if historyLimit < 0 {
		historyLimit = 0
	}
	if globalHistoryLimit < 0 {
		globalHistoryLimit = 0
	}
	if ttl < 0 {
		ttl = 0
	}
	return &Index{
		historyLimit:       historyLimit,
		globalHistoryLimit: globalHistoryLimit,
		ttl:                ttl,
		globalHistory:      historyList{slot: linkGlobal},
		byUID:              make(map[string]*entityRecord),
		byIP:               make(map[netip.Addr]*ipBucket),
		byCgroup:           make(map[uint64]*cgroupBucket),
		byEndpoint:         make(map[netip.Addr]map[string]endpointBinding),
		byNodePort:         make(map[nodePortKey]map[string]struct{}),
	}
}

// Prune evicts retired historical entries whose age exceeds the configured TTL
// as of now, removing empty IP and cgroup buckets while preserving active bindings.
func (idx *Index) Prune(now time.Time) {
	if now.After(idx.latestNow) {
		idx.latestNow = now
	}
	if idx.ttl <= 0 {
		return
	}
	idx.pruneExpired(idx.latestNow)
}

// Upsert inserts or updates an entity in the index at time now.
func (idx *Index) Upsert(e model.Entity, now time.Time) {
	if e.UID == "" {
		return
	}
	if now.After(idx.latestNow) {
		idx.latestNow = now
		idx.pruneExpired(idx.latestNow)
	}

	snap := snapshotFromEntity(e)
	newIPs := parseAddrs(e.IPs)
	newCgroups := extractCgroups(e.Containers)
	newEndpoints := extractEndpoints(e.Endpoints)
	newNodePorts := extractNodePorts(e)

	oldRec, exists := idx.byUID[e.UID]
	if !exists {
		rec := &entityRecord{
			entity:    e,
			ips:       newIPs,
			cgroups:   newCgroups,
			endpoints: newEndpoints,
			nodePorts: newNodePorts,
			since:     now,
		}
		idx.byUID[e.UID] = rec
		for _, ip := range newIPs {
			idx.addActiveIP(ip, snap, now)
		}
		for _, cg := range newCgroups {
			idx.addActiveCgroup(cg, snap, now)
		}
		for _, ep := range newEndpoints {
			idx.addEndpoint(ep, e.UID)
		}
		for _, np := range newNodePorts {
			idx.addNodePort(np, e.UID)
		}
		return
	}

	// Update IP bindings: preserve start time for retained IPs, archive removed IPs.
	oldIPSet := make(map[netip.Addr]struct{}, len(oldRec.ips))
	for _, ip := range oldRec.ips {
		oldIPSet[ip] = struct{}{}
	}
	newIPSet := make(map[netip.Addr]struct{}, len(newIPs))
	for _, ip := range newIPs {
		newIPSet[ip] = struct{}{}
	}
	for _, ip := range oldRec.ips {
		if _, kept := newIPSet[ip]; !kept {
			idx.retireActiveIP(ip, e.UID, now)
		} else {
			idx.updateActiveIPSnap(ip, snap)
		}
	}
	for _, ip := range newIPs {
		if _, had := oldIPSet[ip]; !had {
			idx.addActiveIP(ip, snap, now)
		}
	}

	// Update Cgroup bindings: preserve start time for retained cgroups, archive removed.
	oldCGSet := make(map[uint64]struct{}, len(oldRec.cgroups))
	for _, cg := range oldRec.cgroups {
		oldCGSet[cg] = struct{}{}
	}
	newCGSet := make(map[uint64]struct{}, len(newCgroups))
	for _, cg := range newCgroups {
		newCGSet[cg] = struct{}{}
	}
	for _, cg := range oldRec.cgroups {
		if _, kept := newCGSet[cg]; !kept {
			idx.retireActiveCgroup(cg, e.UID, now)
		} else {
			idx.updateActiveCgroupSnap(cg, snap)
		}
	}
	for _, cg := range newCgroups {
		if _, had := oldCGSet[cg]; !had {
			idx.addActiveCgroup(cg, snap, now)
		}
	}

	// Replace EndpointSlice and NodePort mappings for this entity.
	for _, ep := range oldRec.endpoints {
		idx.removeEndpoint(ep.ip, e.UID)
	}
	for _, ep := range newEndpoints {
		idx.addEndpoint(ep, e.UID)
	}

	for _, np := range oldRec.nodePorts {
		idx.removeNodePort(np, e.UID)
	}
	for _, np := range newNodePorts {
		idx.addNodePort(np, e.UID)
	}

	oldRec.entity = e
	oldRec.ips = newIPs
	oldRec.cgroups = newCgroups
	oldRec.endpoints = newEndpoints
	oldRec.nodePorts = newNodePorts
}

// Delete removes an entity by UID at time now and records bounded historical
// ownership intervals for its IPs and cgroups.
func (idx *Index) Delete(uid string, now time.Time) {
	if uid == "" {
		return
	}
	if now.After(idx.latestNow) {
		idx.latestNow = now
		idx.pruneExpired(idx.latestNow)
	}

	rec, exists := idx.byUID[uid]
	if !exists {
		return
	}
	for _, ip := range rec.ips {
		idx.retireActiveIP(ip, uid, now)
	}
	for _, cg := range rec.cgroups {
		idx.retireActiveCgroup(cg, uid, now)
	}
	for _, ep := range rec.endpoints {
		idx.removeEndpoint(ep.ip, uid)
	}
	for _, np := range rec.nodePorts {
		idx.removeNodePort(np, uid)
	}
	delete(idx.byUID, uid)
}

// Resolve maps a single observed flow into a raw "pod" aggregate plus
// "workload", "namespace", and "node" rollups where supported.
func (idx *Index) Resolve(f model.Flow) []model.Aggregate {
	srcRes := idx.resolveSource(f)
	dstRes := idx.resolveDestination(f)

	rawEv := srcRes.evidence + "," + dstRes.evidence
	rawConf := minFloat(srcRes.confidence, dstRes.confidence)
	rawKey := fmt.Sprintf("pod|%s|%s|%s|%s:%d|%s:%d|%s:%d|%s|%s",
		srcRes.id, dstRes.id, normalizeProto(f.Protocol),
		canonicalOrRaw(f.SrcIP), f.SrcPort,
		canonicalOrRaw(f.DstIP), f.DstPort,
		canonicalOrRaw(f.BackendIP), f.BackendPort,
		f.Direction, f.Node,
	)

	aggs := make([]model.Aggregate, 0, 4)
	aggs = append(aggs, model.Aggregate{
		Key:        rawKey,
		Level:      "pod",
		From:       srcRes.id,
		To:         dstRes.id,
		Evidence:   rawEv,
		Confidence: rawConf,
		Flow:       f,
	})

	// Rollups: only emit when at least one side resolved to a Kubernetes entity.
	if srcRes.snap != nil || dstRes.snap != nil {
		proto := normalizeProto(f.Protocol)

		wFrom := idx.workloadID(srcRes)
		wTo := idx.workloadID(dstRes)
		aggs = append(aggs, model.Aggregate{
			Key:        fmt.Sprintf("workload|%s|%s|%s|%d|%d|%s", wFrom, wTo, proto, f.DstPort, f.BackendPort, f.Direction),
			Level:      "workload",
			From:       wFrom,
			To:         wTo,
			Evidence:   rawEv,
			Confidence: rawConf,
			Flow:       f,
		})

		nsFrom, okFrom := namespaceID(srcRes)
		nsTo, okTo := namespaceID(dstRes)
		if okFrom || okTo {
			aggs = append(aggs, model.Aggregate{
				Key:        fmt.Sprintf("namespace|%s|%s|%s|%d|%d|%s", nsFrom, nsTo, proto, f.DstPort, f.BackendPort, f.Direction),
				Level:      "namespace",
				From:       nsFrom,
				To:         nsTo,
				Evidence:   rawEv,
				Confidence: rawConf,
				Flow:       f,
			})
		}

		nFrom, okNFrom := nodeID(srcRes)
		nTo, okNTo := nodeID(dstRes)
		if okNFrom || okNTo {
			aggs = append(aggs, model.Aggregate{
				Key:        fmt.Sprintf("node|%s|%s|%s|%d|%d|%s", nFrom, nTo, proto, f.DstPort, f.BackendPort, f.Direction),
				Level:      "node",
				From:       nFrom,
				To:         nTo,
				Evidence:   rawEv,
				Confidence: rawConf,
				Flow:       f,
			})
		}
	}

	return aggs
}

func (idx *Index) resolveSource(f model.Flow) resolution {
	srcAddr, hasSrcIP := parseAddr(f.SrcIP)

	// 1. CgroupID is the strongest local source signal (disambiguates hostNetwork).
	if f.CgroupID != 0 {
		matches, historical := idx.lookupCgroup(f.CgroupID, f.Observed)
		if len(matches) == 1 {
			m := matches[0]
			if f.Node == "" || m.nodeName == "" || m.nodeName == f.Node {
				ev := "src=cgroup"
				conf := 1.0
				if historical {
					ev = "src=cgroup_history"
					conf = 0.9
				}
				return resolution{id: m.uid, snap: &m, evidence: ev, confidence: conf}
			}
		}
	}

	if !hasSrcIP {
		return resolution{id: "ip:" + f.SrcIP, evidence: "src=invalid_ip", confidence: 0.2}
	}

	// 2. IP index lookup (active + bounded history).
	matches, historical := idx.lookupIP(srcAddr, f.Observed)
	if len(matches) == 1 {
		m := matches[0]
		if m.hostNetwork {
			return resolution{id: "ip:" + srcAddr.String(), evidence: "src=host_network_ambiguous", confidence: 0.2}
		}
		ev := "src=" + kindLabel(m.kind) + "_ip"
		conf := 0.95
		if historical {
			ev += "_history"
			conf = 0.85
		}
		return resolution{id: m.uid, snap: &m, evidence: ev, confidence: conf}
	}
	if len(matches) > 1 {
		// For local egress with node context, check if exactly one non-hostNetwork
		// entity on f.Node matches (hostNetwork on same node remains ambiguous).
		if f.Direction == "egress" && f.Node != "" {
			var onNode []entitySnapshot
			for _, m := range matches {
				if m.nodeName == f.Node && !m.hostNetwork {
					onNode = append(onNode, m)
				}
			}
			if len(onNode) == 1 {
				m := onNode[0]
				ev := "src=" + kindLabel(m.kind) + "_ip_node"
				conf := 0.9
				if historical {
					ev += "_history"
					conf = 0.8
				}
				return resolution{id: m.uid, snap: &m, evidence: ev, confidence: conf}
			}
		}
		ev := "src=ambiguous_ip"
		for _, m := range matches {
			if m.hostNetwork {
				ev = "src=host_network_ambiguous"
				break
			}
		}
		return resolution{id: "ip:" + srcAddr.String(), evidence: ev, confidence: 0.2}
	}

	// 3. EndpointSlice targetUID fallback (never implies service).
	if res, ok := idx.lookupEndpoint(srcAddr, "src"); ok {
		return res
	}

	return resolution{id: "ip:" + srcAddr.String(), evidence: "src=external_ip", confidence: 0.5}
}

func (idx *Index) resolveDestination(f model.Flow) resolution {
	dstRes := idx.resolveIPOrNodePort(f.DstIP, f.DstPort, f.Protocol, f.Observed, "dst")

	if f.BackendIP == "" {
		return dstRes
	}

	// Preserve original observed destination in evidence and f.DstIP, while
	// resolving the translated backend target separately.
	backendRes := idx.resolveIPOrNodePort(f.BackendIP, f.BackendPort, f.Protocol, f.Observed, "backend")
	combinedEv := dstRes.evidence + "(" + dstRes.id + ")," + backendRes.evidence
	return resolution{
		id:         backendRes.id,
		snap:       backendRes.snap,
		evidence:   combinedEv,
		confidence: minFloat(dstRes.confidence, backendRes.confidence),
	}
}

func (idx *Index) resolveIPOrNodePort(ipStr string, port uint32, proto string, observed time.Time, role string) resolution {
	addr, ok := parseAddr(ipStr)
	if !ok {
		return resolution{id: "ip:" + ipStr, evidence: role + "=invalid_ip", confidence: 0.2}
	}

	matches, historical := idx.lookupIP(addr, observed)
	if len(matches) == 1 {
		m := matches[0]
		if m.kind == "Node" && port > 0 {
			if svcSnap, ok := idx.lookupNodePort(proto, int32(port)); ok {
				return resolution{
					id:         svcSnap.uid,
					snap:       &svcSnap,
					evidence:   role + "=nodeport_service",
					confidence: 0.85,
				}
			}
		}
		if m.hostNetwork {
			return resolution{id: "ip:" + addr.String(), evidence: role + "=host_network_ambiguous", confidence: 0.2}
		}
		ev := role + "=" + kindLabel(m.kind) + "_ip"
		conf := 0.95
		if historical {
			ev += "_history"
			conf = 0.85
		}
		return resolution{id: m.uid, snap: &m, evidence: ev, confidence: conf}
	}

	if len(matches) > 1 {
		// If IP hits a Node + hostNetwork pods, NodePort still uniquely identifies a Service.
		if port > 0 && hasKind(matches, "Node") {
			if svcSnap, ok := idx.lookupNodePort(proto, int32(port)); ok {
				return resolution{
					id:         svcSnap.uid,
					snap:       &svcSnap,
					evidence:   role + "=nodeport_service",
					confidence: 0.85,
				}
			}
		}
		ev := role + "=ambiguous_ip"
		for _, m := range matches {
			if m.hostNetwork {
				ev = role + "=host_network_ambiguous"
				break
			}
		}
		return resolution{id: "ip:" + addr.String(), evidence: ev, confidence: 0.2}
	}

	if res, ok := idx.lookupEndpoint(addr, role); ok {
		return res
	}

	return resolution{id: "ip:" + addr.String(), evidence: role + "=external_ip", confidence: 0.5}
}

func (idx *Index) lookupIP(addr netip.Addr, observed time.Time) ([]entitySnapshot, bool) {
	b, ok := idx.byIP[addr]
	if !ok {
		return nil, false
	}
	return idx.lookupBucket(b.active, &b.history, observed)
}

func (idx *Index) lookupCgroup(cg uint64, observed time.Time) ([]entitySnapshot, bool) {
	b, ok := idx.byCgroup[cg]
	if !ok {
		return nil, false
	}
	return idx.lookupBucket(b.active, &b.history, observed)
}

func (idx *Index) lookupBucket(active map[string]activeBinding, history *historyList, observed time.Time) ([]entitySnapshot, bool) {
	var out []entitySnapshot
	activeCount := 0
	for _, act := range active {
		if observed.IsZero() || !observed.Before(act.start) {
			out = append(out, act.snap)
			activeCount++
		}
	}

	if !observed.IsZero() {
		for e := history.head; e != nil; e = e.links[linkKey].next {
			h := e.interval
			if idx.ttl > 0 && idx.latestNow.Sub(h.end) > idx.ttl {
				continue
			}
			if !observed.Before(h.start) && observed.Before(h.end) {
				out = append(out, h.snap)
			}
		}
	}

	return out, activeCount == 0 && len(out) > 0
}

func (idx *Index) lookupEndpoint(addr netip.Addr, role string) (resolution, bool) {
	slices, ok := idx.byEndpoint[addr]
	if !ok || len(slices) == 0 {
		return resolution{}, false
	}

	var targetUID string
	var nodeName string
	ambiguous := false
	for _, ep := range slices {
		if ep.targetUID == "" {
			continue
		}
		if targetUID == "" {
			targetUID = ep.targetUID
			nodeName = ep.nodeName
		} else if targetUID != ep.targetUID {
			ambiguous = true
			break
		}
	}
	if ambiguous {
		return resolution{id: "ip:" + addr.String(), evidence: role + "=ambiguous_endpoint", confidence: 0.2}, true
	}
	if targetUID == "" {
		return resolution{}, false
	}

	if rec, exists := idx.byUID[targetUID]; exists {
		if rec.entity.HostNetwork {
			return resolution{id: "ip:" + addr.String(), evidence: role + "=host_network_ambiguous", confidence: 0.2}, true
		}
		snap := snapshotFromEntity(rec.entity)
		return resolution{id: targetUID, snap: &snap, evidence: role + "=endpoint_target", confidence: 0.85}, true
	}
	snap := entitySnapshot{uid: targetUID, kind: "Pod", nodeName: nodeName}
	return resolution{id: targetUID, snap: &snap, evidence: role + "=endpoint_target", confidence: 0.85}, true
}

func (idx *Index) lookupNodePort(proto string, port int32) (entitySnapshot, bool) {
	key := nodePortKey{protocol: normalizeProto(proto), port: port}
	svcs, ok := idx.byNodePort[key]
	if !ok || len(svcs) != 1 {
		return entitySnapshot{}, false
	}
	for uid := range svcs {
		if rec, exists := idx.byUID[uid]; exists {
			return snapshotFromEntity(rec.entity), true
		}
	}
	return entitySnapshot{}, false
}

func (idx *Index) workloadID(res resolution) string {
	if res.snap == nil {
		return res.id
	}
	cur := res.snap.uid
	owner := res.snap.ownerUID
	visited := make(map[string]struct{}, 4)
	visited[cur] = struct{}{}

	for depth := 0; depth < maxOwnerChainDepth && owner != ""; depth++ {
		if _, seen := visited[owner]; seen {
			break
		}
		visited[owner] = struct{}{}
		cur = owner
		rec, ok := idx.byUID[cur]
		if !ok {
			break
		}
		owner = rec.entity.OwnerUID
	}
	return cur
}

func namespaceID(res resolution) (string, bool) {
	if res.snap != nil && res.snap.namespace != "" {
		return "ns:" + res.snap.namespace, true
	}
	if res.snap != nil && res.snap.kind == "Node" {
		return "node:" + res.snap.uid, false
	}
	return res.id, false
}

func nodeID(res resolution) (string, bool) {
	if res.snap != nil {
		if res.snap.nodeName != "" {
			return "node:" + res.snap.nodeName, true
		}
		if res.snap.kind == "Node" {
			return "node:" + res.snap.uid, true
		}
	}
	return res.id, false
}

func (idx *Index) addActiveIP(addr netip.Addr, snap entitySnapshot, now time.Time) {
	b, ok := idx.byIP[addr]
	if !ok {
		b = &ipBucket{
			active:  make(map[string]activeBinding),
			history: historyList{slot: linkKey},
		}
		idx.byIP[addr] = b
	}
	b.active[snap.uid] = activeBinding{snap: snap, start: now}
}

func (idx *Index) updateActiveIPSnap(addr netip.Addr, snap entitySnapshot) {
	if b, ok := idx.byIP[addr]; ok {
		if act, exists := b.active[snap.uid]; exists {
			act.snap = snap
			b.active[snap.uid] = act
		}
	}
}

func (idx *Index) retireActiveIP(addr netip.Addr, uid string, now time.Time) {
	b, ok := idx.byIP[addr]
	if !ok {
		return
	}
	act, exists := b.active[uid]
	if !exists {
		return
	}
	delete(b.active, uid)

	if idx.historyLimit > 0 && idx.globalHistoryLimit > 0 && now.After(act.start) {
		entry := &historyEntry{
			interval: historyInterval{
				snap:  act.snap,
				start: act.start,
				end:   now,
			},
			kind: historyIP,
			ip:   addr,
		}
		idx.recordRetired(&b.history, entry)
	}

	if len(b.active) == 0 && b.history.len == 0 {
		delete(idx.byIP, addr)
	}
}

func (idx *Index) addActiveCgroup(cg uint64, snap entitySnapshot, now time.Time) {
	b, ok := idx.byCgroup[cg]
	if !ok {
		b = &cgroupBucket{
			active:  make(map[string]activeBinding),
			history: historyList{slot: linkKey},
		}
		idx.byCgroup[cg] = b
	}
	b.active[snap.uid] = activeBinding{snap: snap, start: now}
}

func (idx *Index) updateActiveCgroupSnap(cg uint64, snap entitySnapshot) {
	if b, ok := idx.byCgroup[cg]; ok {
		if act, exists := b.active[snap.uid]; exists {
			act.snap = snap
			b.active[snap.uid] = act
		}
	}
}

func (idx *Index) retireActiveCgroup(cg uint64, uid string, now time.Time) {
	b, ok := idx.byCgroup[cg]
	if !ok {
		return
	}
	act, exists := b.active[uid]
	if !exists {
		return
	}
	delete(b.active, uid)

	if idx.historyLimit > 0 && idx.globalHistoryLimit > 0 && now.After(act.start) {
		entry := &historyEntry{
			interval: historyInterval{
				snap:  act.snap,
				start: act.start,
				end:   now,
			},
			kind:   historyCgroup,
			cgroup: cg,
		}
		idx.recordRetired(&b.history, entry)
	}

	if len(b.active) == 0 && b.history.len == 0 {
		delete(idx.byCgroup, cg)
	}
}

func (idx *Index) recordRetired(bHistory *historyList, entry *historyEntry) {
	bHistory.pushBack(entry)
	idx.globalHistory.pushBack(entry)

	for bHistory.len > idx.historyLimit {
		oldestKey := bHistory.head
		if oldestKey == nil {
			break
		}
		bHistory.remove(oldestKey)
		idx.globalHistory.remove(oldestKey)
	}

	idx.pruneExpired(idx.latestNow)

	for idx.globalHistory.len > idx.globalHistoryLimit {
		oldestGlobal := idx.globalHistory.head
		if oldestGlobal == nil {
			break
		}
		idx.evictHistoryEntry(oldestGlobal)
	}
}

func (idx *Index) pruneExpired(now time.Time) {
	if idx.ttl <= 0 {
		return
	}
	for idx.globalHistory.head != nil {
		head := idx.globalHistory.head
		if now.Sub(head.interval.end) <= idx.ttl {
			break
		}
		idx.evictHistoryEntry(head)
	}
}

func (idx *Index) evictHistoryEntry(entry *historyEntry) {
	idx.globalHistory.remove(entry)
	switch entry.kind {
	case historyIP:
		if b, ok := idx.byIP[entry.ip]; ok {
			b.history.remove(entry)
			if len(b.active) == 0 && b.history.len == 0 {
				delete(idx.byIP, entry.ip)
			}
		}
	case historyCgroup:
		if b, ok := idx.byCgroup[entry.cgroup]; ok {
			b.history.remove(entry)
			if len(b.active) == 0 && b.history.len == 0 {
				delete(idx.byCgroup, entry.cgroup)
			}
		}
	}
}

func (idx *Index) addEndpoint(ep endpointEntry, sliceUID string) {
	m, ok := idx.byEndpoint[ep.ip]
	if !ok {
		m = make(map[string]endpointBinding)
		idx.byEndpoint[ep.ip] = m
	}
	m[sliceUID] = endpointBinding{targetUID: ep.targetUID, nodeName: ep.nodeName}
}

func (idx *Index) removeEndpoint(addr netip.Addr, sliceUID string) {
	m, ok := idx.byEndpoint[addr]
	if !ok {
		return
	}
	delete(m, sliceUID)
	if len(m) == 0 {
		delete(idx.byEndpoint, addr)
	}
}

func (idx *Index) addNodePort(np nodePortKey, svcUID string) {
	m, ok := idx.byNodePort[np]
	if !ok {
		m = make(map[string]struct{})
		idx.byNodePort[np] = m
	}
	m[svcUID] = struct{}{}
}

func (idx *Index) removeNodePort(np nodePortKey, svcUID string) {
	m, ok := idx.byNodePort[np]
	if !ok {
		return
	}
	delete(m, svcUID)
	if len(m) == 0 {
		delete(idx.byNodePort, np)
	}
}

func snapshotFromEntity(e model.Entity) entitySnapshot {
	return entitySnapshot{
		uid:         e.UID,
		kind:        e.Kind,
		namespace:   e.Namespace,
		nodeName:    e.NodeName,
		ownerUID:    e.OwnerUID,
		hostNetwork: e.HostNetwork,
	}
}

func parseAddr(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func parseAddrs(ips []string) []netip.Addr {
	if len(ips) == 0 {
		return nil
	}
	seen := make(map[netip.Addr]struct{}, len(ips))
	out := make([]netip.Addr, 0, len(ips))
	for _, raw := range ips {
		if addr, ok := parseAddr(raw); ok {
			if _, dup := seen[addr]; !dup {
				seen[addr] = struct{}{}
				out = append(out, addr)
			}
		}
	}
	return out
}

func extractCgroups(containers []model.Container) []uint64 {
	if len(containers) == 0 {
		return nil
	}
	seen := make(map[uint64]struct{}, len(containers))
	out := make([]uint64, 0, len(containers))
	for _, c := range containers {
		if c.CgroupID != 0 {
			if _, dup := seen[c.CgroupID]; !dup {
				seen[c.CgroupID] = struct{}{}
				out = append(out, c.CgroupID)
			}
		}
	}
	return out
}

func extractEndpoints(eps []model.Endpoint) []endpointEntry {
	if len(eps) == 0 {
		return nil
	}
	out := make([]endpointEntry, 0, len(eps))
	for _, ep := range eps {
		if addr, ok := parseAddr(ep.IP); ok {
			out = append(out, endpointEntry{
				ip:        addr,
				targetUID: ep.TargetUID,
				nodeName:  ep.NodeName,
			})
		}
	}
	return out
}

func extractNodePorts(e model.Entity) []nodePortKey {
	if e.Kind != "Service" || len(e.Ports) == 0 {
		return nil
	}
	seen := make(map[nodePortKey]struct{}, len(e.Ports))
	var out []nodePortKey
	for _, p := range e.Ports {
		if p.NodePort > 0 {
			k := nodePortKey{protocol: normalizeProto(p.Protocol), port: p.NodePort}
			if _, dup := seen[k]; !dup {
				seen[k] = struct{}{}
				out = append(out, k)
			}
		}
	}
	return out
}

func normalizeProto(p string) string {
	p = strings.ToUpper(strings.TrimSpace(p))
	if p == "" {
		return "TCP"
	}
	return p
}

func canonicalOrRaw(s string) string {
	if addr, ok := parseAddr(s); ok {
		return addr.String()
	}
	return strings.TrimSpace(s)
}

func kindLabel(kind string) string {
	switch kind {
	case "Pod":
		return "pod"
	case "Service":
		return "service"
	case "Node":
		return "node"
	default:
		if kind == "" {
			return "entity"
		}
		return strings.ToLower(kind)
	}
}

func hasKind(snaps []entitySnapshot, kind string) bool {
	for _, s := range snaps {
		if s.kind == kind {
			return true
		}
	}
	return false
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
