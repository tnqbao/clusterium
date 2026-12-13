// Package identity maintains bounded, point-in-time indexes for resolving
// observed network flows to Kubernetes and infrastructure identities.
//
// Callers are responsible for synchronization.
package identity

import (
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

const (
	maxOwnerChainDepth       = 16
	defaultMaxRetiredHistory = 16384
)

type entitySnapshot struct {
	uid         string
	kind        string
	namespace   string
	nodeName    string
	ownerUID    string
	hostNetwork bool
}

type endpointBinding struct {
	targetUID string
	nodeName  string
	ambiguous bool
}

type nodePortKey struct {
	protocol string
	port     int32
}

type entityRecord struct {
	snap      entitySnapshot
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

// Index resolves observed network flows to Kubernetes entities using UID, IP,
// bounded historical ownership, EndpointSlice, owner chain, NodePort, and
// cgroup indexes.
type Index struct {
	maxEntities        int
	maxBindings        int
	activeBindings     int
	dropped            atomic.Uint64
	droppedFlows       atomic.Uint64
	historyLimit       int
	globalHistoryLimit int
	ttl                time.Duration
	latestNow          time.Time

	globalHistory historyList
	byUID         map[string]*entityRecord
	byIP          map[netip.Addr]*bindingBucket
	byCgroup      map[uint64]*bindingBucket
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
		maxEntities:        defaultMaxActiveEntities,
		maxBindings:        defaultMaxActiveBindings,
		historyLimit:       historyLimit,
		globalHistoryLimit: globalHistoryLimit,
		ttl:                ttl,
		globalHistory:      historyList{slot: linkGlobal},
		byUID:              make(map[string]*entityRecord),
		byIP:               make(map[netip.Addr]*bindingBucket),
		byCgroup:           make(map[uint64]*bindingBucket),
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
	if !idx.Healthy() {
		idx.dropped.Add(1)
		return
	}
	oldRec, exists := idx.byUID[e.UID]
	if !validProjection(e) || (!exists && len(idx.byUID) >= idx.maxEntities) {
		idx.failCapacity()
		return
	}
	idx.advanceTime(now)

	snap := snapshotFromEntity(e)
	newIPs := parseAddrs(e.IPs)
	newCgroups := extractCgroups(e.Containers)
	newEndpoints := extractEndpoints(e.Endpoints)
	newNodePorts := extractNodePorts(e)

	newCount := len(newIPs) + len(newCgroups) + len(newEndpoints) + len(newNodePorts)
	oldCount := 0
	if exists {
		oldCount = oldRec.bindingCount()
	}
	if newCount > idx.maxBindings-idx.activeBindings+oldCount {
		idx.failCapacity()
		return
	}
	idx.activeBindings += newCount - oldCount
	if !exists {
		idx.insertEntity(snap, newIPs, newCgroups, newEndpoints, newNodePorts, now)
		return
	}

	// Preserve start time for retained bindings and retire removed ones.
	reconcileBindings(
		oldRec.ips, newIPs,
		func(ip netip.Addr) { addActiveBinding(idx.byIP, ip, snap, now) },
		func(ip netip.Addr) { updateActiveBindingSnap(idx.byIP, ip, snap) },
		func(ip netip.Addr) { idx.retireActiveIP(ip, e.UID, now) },
	)
	reconcileBindings(
		oldRec.cgroups, newCgroups,
		func(cg uint64) { addActiveBinding(idx.byCgroup, cg, snap, now) },
		func(cg uint64) { updateActiveBindingSnap(idx.byCgroup, cg, snap) },
		func(cg uint64) { idx.retireActiveCgroup(cg, e.UID, now) },
	)

	idx.replaceEndpoints(e.UID, oldRec.endpoints, newEndpoints)
	idx.replaceNodePorts(e.UID, oldRec.nodePorts, newNodePorts)

	oldRec.snap = snap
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
	idx.advanceTime(now)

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
	idx.activeBindings -= rec.bindingCount()
}

func (idx *Index) advanceTime(now time.Time) {
	if now.After(idx.latestNow) {
		idx.latestNow = now
		idx.pruneExpired(idx.latestNow)
	}
}

func (idx *Index) insertEntity(
	snap entitySnapshot,
	ips []netip.Addr,
	cgroups []uint64,
	endpoints []endpointEntry,
	nodePorts []nodePortKey,
	now time.Time,
) {
	idx.byUID[snap.uid] = &entityRecord{
		snap:      snap,
		ips:       ips,
		cgroups:   cgroups,
		endpoints: endpoints,
		nodePorts: nodePorts,
		since:     now,
	}
	for _, ip := range ips {
		addActiveBinding(idx.byIP, ip, snap, now)
	}
	for _, cg := range cgroups {
		addActiveBinding(idx.byCgroup, cg, snap, now)
	}
	for _, ep := range endpoints {
		idx.addEndpoint(ep, snap.uid)
	}
	for _, np := range nodePorts {
		idx.addNodePort(np, snap.uid)
	}
}

func (idx *Index) replaceEndpoints(uid string, oldEPs, newEPs []endpointEntry) {
	for _, ep := range oldEPs {
		idx.removeEndpoint(ep.ip, uid)
	}
	for _, ep := range newEPs {
		idx.addEndpoint(ep, uid)
	}
}

func (idx *Index) replaceNodePorts(uid string, oldNPs, newNPs []nodePortKey) {
	for _, np := range oldNPs {
		idx.removeNodePort(np, uid)
	}
	for _, np := range newNPs {
		idx.addNodePort(np, uid)
	}
}

func (idx *Index) addEndpoint(ep endpointEntry, sliceUID string) {
	m, ok := idx.byEndpoint[ep.ip]
	if !ok {
		m = make(map[string]endpointBinding)
		idx.byEndpoint[ep.ip] = m
	}
	if prev, exists := m[sliceUID]; exists {
		if prev.targetUID != ep.targetUID {
			prev.ambiguous = true
		}
		if prev.nodeName != ep.nodeName {
			prev.nodeName = ""
		}
		m[sliceUID] = prev
		return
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

func reconcileBindings[K comparable](
	oldKeys, newKeys []K,
	onAdd func(K),
	onKeep func(K),
	onRetire func(K),
) {
	oldSet := keySet(oldKeys)
	newSet := keySet(newKeys)
	for _, k := range oldKeys {
		if _, kept := newSet[k]; kept {
			onKeep(k)
		} else {
			onRetire(k)
		}
	}
	for _, k := range newKeys {
		if _, had := oldSet[k]; !had {
			onAdd(k)
		}
	}
}

func keySet[K comparable](keys []K) map[K]struct{} {
	s := make(map[K]struct{}, len(keys))
	for _, k := range keys {
		s[k] = struct{}{}
	}
	return s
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
		addr, ok := parseAddr(raw)
		if !ok {
			continue
		}
		if _, dup := seen[addr]; !dup {
			seen[addr] = struct{}{}
			out = append(out, addr)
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
		if c.CgroupID == 0 {
			continue
		}
		if _, dup := seen[c.CgroupID]; !dup {
			seen[c.CgroupID] = struct{}{}
			out = append(out, c.CgroupID)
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
		if p.NodePort <= 0 {
			continue
		}
		k := nodePortKey{protocol: normalizeProto(p.Protocol), port: p.NodePort}
		if _, dup := seen[k]; !dup {
			seen[k] = struct{}{}
			out = append(out, k)
		}
	}
	return out
}
