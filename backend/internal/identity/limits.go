package identity

import "github.com/tnqbao/clusterium/internal/model"

const (
	defaultMaxActiveEntities = 50000
	defaultMaxActiveBindings = 250000
	maxBindingsPerEntity     = 4096
	maxIdentityFieldBytes    = 1024
)

// Healthy reports whether active inventory remains complete. Capacity failure
// is sticky until a fresh Index is constructed and populated.
func (idx *Index) Healthy() bool { return idx.dropped.Load() == 0 }

// Dropped counts capacity-rejected inventory upserts.
func (idx *Index) Dropped() uint64 { return idx.dropped.Load() }

// DroppedFlows counts flows rejected while inventory is incomplete.
func (idx *Index) DroppedFlows() uint64 { return idx.droppedFlows.Load() }

func (idx *Index) failCapacity() {
	idx.dropped.Add(1)
	idx.byUID = nil
	idx.byIP = nil
	idx.byCgroup = nil
	idx.byEndpoint = nil
	idx.byNodePort = nil
	idx.globalHistory = historyList{slot: linkGlobal}
	idx.activeBindings = 0
}

func (rec *entityRecord) bindingCount() int {
	return len(rec.ips) + len(rec.cgroups) + len(rec.endpoints) + len(rec.nodePorts)
}

// validProjection bounds the data retained by the index before allocating
// secondary indexes. Unrelated entity fields (labels, images, etc.) are not stored.
func validProjection(e model.Entity) bool {
	if len(e.IPs) > maxBindingsPerEntity || len(e.Containers) > maxBindingsPerEntity ||
		len(e.Endpoints) > maxBindingsPerEntity || len(e.Ports) > maxBindingsPerEntity {
		return false
	}
	if len(e.IPs)+len(e.Containers)+len(e.Endpoints)+len(e.Ports) > maxBindingsPerEntity {
		return false
	}
	for _, field := range []string{e.UID, e.Kind, e.Namespace, e.NodeName, e.OwnerUID} {
		if len(field) > maxIdentityFieldBytes {
			return false
		}
	}
	for _, ip := range e.IPs {
		if len(ip) > maxIdentityFieldBytes {
			return false
		}
	}
	for _, ep := range e.Endpoints {
		if len(ep.IP) > maxIdentityFieldBytes || len(ep.TargetUID) > maxIdentityFieldBytes || len(ep.NodeName) > maxIdentityFieldBytes {
			return false
		}
	}
	for _, port := range e.Ports {
		if len(port.Protocol) > maxIdentityFieldBytes {
			return false
		}
	}
	return true
}
