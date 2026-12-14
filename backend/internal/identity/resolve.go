package identity

import (
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

type resolution struct {
	id         string
	snap       *entitySnapshot
	evidence   string
	confidence float64
}

// Resolve maps a single observed flow into a raw "pod" aggregate plus
// "workload", "namespace", and "node" rollups where supported.
func (idx *Index) Resolve(f model.Flow) []model.Aggregate {
	if !idx.Healthy() {
		idx.droppedFlows.Add(1)
		return nil
	}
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
	if srcRes.snap == nil && dstRes.snap == nil {
		return aggs
	}

	return append(aggs, idx.buildRollups(f, srcRes, dstRes, rawEv, rawConf)...)
}

func (idx *Index) buildRollups(f model.Flow, srcRes, dstRes resolution, rawEv string, rawConf float64) []model.Aggregate {
	proto := normalizeProto(f.Protocol)
	rollups := make([]model.Aggregate, 0, 3)

	wFrom := idx.workloadID(srcRes)
	wTo := idx.workloadID(dstRes)
	rollups = append(rollups, model.Aggregate{
		Key:        fmt.Sprintf("workload|%s|%s|%s|%d|%d|%s", wFrom, wTo, proto, f.DstPort, f.BackendPort, f.Direction),
		Level:      "workload",
		From:       wFrom,
		To:         wTo,
		Evidence:   rawEv,
		Confidence: rawConf,
		Flow:       f,
	})

	nsFrom, okNsFrom := namespaceID(srcRes)
	nsTo, okNsTo := namespaceID(dstRes)
	if okNsFrom || okNsTo {
		rollups = append(rollups, model.Aggregate{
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
		rollups = append(rollups, model.Aggregate{
			Key:        fmt.Sprintf("node|%s|%s|%s|%d|%d|%s", nFrom, nTo, proto, f.DstPort, f.BackendPort, f.Direction),
			Level:      "node",
			From:       nFrom,
			To:         nTo,
			Evidence:   rawEv,
			Confidence: rawConf,
			Flow:       f,
		})
	}

	return rollups
}

func (idx *Index) resolveSource(f model.Flow) resolution {
	if res, ok := idx.resolveSourceCgroup(f); ok {
		return res
	}

	srcAddr, hasSrcIP := parseAddr(f.SrcIP)
	if !hasSrcIP {
		return resolution{id: "ip:" + f.SrcIP, evidence: "src=invalid_ip", confidence: 0.2}
	}

	if res, ok := idx.resolveSourceIP(srcAddr, f); ok {
		return res
	}

	if res, ok := idx.lookupEndpoint(srcAddr, "src"); ok {
		return res
	}

	return resolution{id: "ip:" + srcAddr.String(), evidence: "src=external_ip", confidence: 0.5}
}

// resolveSourceCgroup resolves a flow's source via CgroupID, which disambiguates hostNetwork pods.
func (idx *Index) resolveSourceCgroup(f model.Flow) (resolution, bool) {
	if f.CgroupID == 0 {
		return resolution{}, false
	}
	matches, historical := lookupBucketForKey(idx, idx.byCgroup, f.CgroupID, f.Observed)
	if len(matches) != 1 {
		return resolution{}, false
	}
	m := matches[0]
	if f.Node != "" && m.nodeName != "" && m.nodeName != f.Node {
		return resolution{}, false
	}
	ev, conf := "src=cgroup", 1.0
	if historical {
		ev, conf = "src=cgroup_history", 0.9
	}
	return resolution{id: m.uid, snap: &m, evidence: ev, confidence: conf}, true
}

func (idx *Index) resolveSourceIP(addr netip.Addr, f model.Flow) (resolution, bool) {
	matches, historical := lookupBucketForKey(idx, idx.byIP, addr, f.Observed)
	switch len(matches) {
	case 0:
		return resolution{}, false
	case 1:
		return singleIPResolution(addr, matches[0], historical, "src"), true
	default:
		if f.Direction == "egress" && f.Node != "" {
			if res, ok := resolveNodeLocalEgress(matches, f.Node, historical); ok {
				return res, true
			}
		}
		return hostNetworkOrAmbiguousResolution(addr, matches, "src"), true
	}
}

func resolveNodeLocalEgress(matches []entitySnapshot, node string, historical bool) (resolution, bool) {
	var found entitySnapshot
	count := 0
	for _, m := range matches {
		if m.nodeName == node && !m.hostNetwork {
			found = m
			count++
			if count > 1 {
				return resolution{}, false
			}
		}
	}
	if count != 1 {
		return resolution{}, false
	}
	ev := "src=" + kindLabel(found.kind) + "_ip_node"
	conf := 0.9
	if historical {
		ev += "_history"
		conf = 0.8
	}
	return resolution{id: found.uid, snap: &found, evidence: ev, confidence: conf}, true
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

	if res, ok := idx.resolveDestIP(addr, port, proto, observed, role); ok {
		return res
	}

	if res, ok := idx.lookupEndpoint(addr, role); ok {
		return res
	}

	return resolution{id: "ip:" + addr.String(), evidence: role + "=external_ip", confidence: 0.5}
}

func (idx *Index) resolveDestIP(addr netip.Addr, port uint32, proto string, observed time.Time, role string) (resolution, bool) {
	matches, historical := lookupBucketForKey(idx, idx.byIP, addr, observed)
	switch len(matches) {
	case 0:
		return resolution{}, false
	case 1:
		m := matches[0]
		if m.kind == "Node" && port > 0 {
			if res, ok := idx.nodePortResolution(proto, port, role); ok {
				return res, true
			}
		}
		return singleIPResolution(addr, m, historical, role), true
	default:
		// If IP hits a Node + hostNetwork pods, NodePort still uniquely identifies a Service.
		if port > 0 && hasKind(matches, "Node") {
			if res, ok := idx.nodePortResolution(proto, port, role); ok {
				return res, true
			}
		}
		return hostNetworkOrAmbiguousResolution(addr, matches, role), true
	}
}

func (idx *Index) nodePortResolution(proto string, port uint32, role string) (resolution, bool) {
	svcSnap, ok := idx.lookupNodePort(proto, int32(port))
	if !ok {
		return resolution{}, false
	}
	return resolution{
		id:         svcSnap.uid,
		snap:       &svcSnap,
		evidence:   role + "=nodeport_service",
		confidence: 0.85,
	}, true
}

func singleIPResolution(addr netip.Addr, m entitySnapshot, historical bool, role string) resolution {
	if m.hostNetwork {
		return ambiguousResolution(addr, role+"=host_network_ambiguous")
	}
	ev := role + "=" + kindLabel(m.kind) + "_ip"
	conf := 0.95
	if historical {
		ev += "_history"
		conf = 0.85
	}
	return resolution{id: m.uid, snap: &m, evidence: ev, confidence: conf}
}

func hostNetworkOrAmbiguousResolution(addr netip.Addr, matches []entitySnapshot, role string) resolution {
	for _, m := range matches {
		if m.hostNetwork {
			return ambiguousResolution(addr, role+"=host_network_ambiguous")
		}
	}
	return ambiguousResolution(addr, role+"=ambiguous_ip")
}

func ambiguousResolution(addr netip.Addr, evidence string) resolution {
	return resolution{id: "ip:" + addr.String(), evidence: evidence, confidence: 0.2}
}

func (idx *Index) lookupEndpoint(addr netip.Addr, role string) (resolution, bool) {
	slices, ok := idx.byEndpoint[addr]
	if !ok || len(slices) == 0 {
		return resolution{}, false
	}

	targetUID, nodeName, ambiguous := uniqueEndpointTarget(slices)
	if ambiguous {
		return ambiguousResolution(addr, role+"=ambiguous_endpoint"), true
	}
	if targetUID == "" {
		return resolution{}, false
	}

	if rec, exists := idx.byUID[targetUID]; exists {
		if rec.snap.hostNetwork {
			return ambiguousResolution(addr, role+"=host_network_ambiguous"), true
		}
		snap := rec.snap
		return resolution{id: targetUID, snap: &snap, evidence: role + "=endpoint_target", confidence: 0.85}, true
	}
	snap := entitySnapshot{uid: targetUID, kind: "Pod", nodeName: nodeName}
	return resolution{id: targetUID, snap: &snap, evidence: role + "=endpoint_target", confidence: 0.85}, true
}

func uniqueEndpointTarget(slices map[string]endpointBinding) (targetUID, nodeName string, ambiguous bool) {
	for _, ep := range slices {
		if ep.ambiguous {
			return "", "", true
		}
		if ep.targetUID == "" {
			continue
		}
		if targetUID == "" {
			targetUID = ep.targetUID
			nodeName = ep.nodeName
		} else if targetUID != ep.targetUID {
			return "", "", true
		} else if nodeName != ep.nodeName {
			nodeName = ""
		}
	}
	return targetUID, nodeName, false
}

func (idx *Index) lookupNodePort(proto string, port int32) (entitySnapshot, bool) {
	key := nodePortKey{protocol: normalizeProto(proto), port: port}
	svcs, ok := idx.byNodePort[key]
	if !ok || len(svcs) != 1 {
		return entitySnapshot{}, false
	}
	for uid := range svcs {
		if rec, exists := idx.byUID[uid]; exists {
			return rec.snap, true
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
		owner = rec.snap.ownerUID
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
