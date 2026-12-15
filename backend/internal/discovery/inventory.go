package discovery

import (
	"errors"
	"maps"
	"slices"
	"sync/atomic"

	"k8s.io/client-go/tools/cache"
)

const (
	maxResourceObjects = 10000
	maxResourceBytes   = 32 << 20
	maxObjectBytes     = 256 << 10
	maxDiscoveryBytes  = 128 << 20
)

var errCapacity = errors.New("discovery: inventory capacity exceeded")

// inventoryBudget is shared by all live and staging inventories. Reservations
// cover DTO payload and estimated collection overhead, not the whole Go heap.
type inventoryBudget struct {
	used  atomic.Int64
	limit int64
}

func (b *inventoryBudget) adjust(delta int) bool {
	if b == nil {
		return true
	}
	if delta <= 0 {
		b.used.Add(int64(delta))
		return true
	}
	for {
		used := b.used.Load()
		if int64(delta) > b.limit-used {
			return false
		}
		if b.used.CompareAndSwap(used, used+int64(delta)) {
			return true
		}
	}
}

type inventoryEntry struct {
	object *cachedEntity
	bytes  int
}

// inventory is owned by a single resource worker. The budget accounts for
// retained DTO fields and collection overhead, not exact Go heap usage.
type inventory struct {
	entries    map[string]inventoryEntry
	bytes      int
	maxObjects int
	maxBytes   int
	budget     *inventoryBudget
}

func newInventory(maxObjects, maxBytes int, budget *inventoryBudget) *inventory {
	return &inventory{entries: make(map[string]inventoryEntry), maxObjects: maxObjects, maxBytes: maxBytes, budget: budget}
}

func (i *inventory) put(obj *cachedEntity) (string, error) {
	key, err := cache.MetaNamespaceKeyFunc(obj)
	if err != nil || obj.Name == "" || obj.UID == "" {
		return "", errors.New("discovery: missing object identity")
	}
	size := entityBytes(obj)
	old, exists := i.entries[key]
	if size > maxObjectBytes || (!exists && len(i.entries) >= i.maxObjects) || size > i.maxBytes-i.bytes+old.bytes {
		return "", errCapacity
	}
	if !i.budget.adjust(size - old.bytes) {
		return "", errCapacity
	}
	i.entries[key] = inventoryEntry{object: obj, bytes: size}
	i.bytes += size - old.bytes
	return key, nil
}

func (i *inventory) remove(key string) {
	i.budget.adjust(-i.entries[key].bytes)
	i.bytes -= i.entries[key].bytes
	delete(i.entries, key)
}

func (i *inventory) release() {
	i.budget.adjust(-i.bytes)
	i.entries = nil
	i.bytes = 0
}

func (i *inventory) keys() []string {
	return slices.Sorted(maps.Keys(i.entries))
}

func entityBytes(c *cachedEntity) int {
	e := c.entity
	n := 1024 + len(c.Name) + len(c.Namespace) + len(c.UID) + len(c.ResourceVersion)
	n += len(e.UID) + len(e.Kind) + len(e.ResourceKind) + len(e.Name) + len(e.Namespace) + len(e.NodeName) + len(e.OwnerUID) + len(e.Phase) + len(e.PodFailure) + len(e.ResourceVersion) + len(e.ServiceName) + len(e.ServiceType) + len(e.ExternalName) + len(e.ServiceAccount) + len(e.AssetHint)
	for _, values := range [][]string{e.IPs, e.Backends} {
		for _, v := range values {
			n += 32 + len(v)
		}
	}
	for _, values := range []map[string]string{e.Labels, e.Selector} {
		for k, v := range values {
			n += 128 + len(k) + len(v)
		}
	}
	for _, v := range e.Containers {
		n += 160 + len(v.Name) + len(v.Image) + len(v.ID) + len(v.State)
	}
	for _, v := range e.Endpoints {
		n += 96 + len(v.IP) + len(v.TargetUID) + len(v.NodeName)
	}
	for _, v := range e.Ports {
		n += 48 + len(v.Protocol)
	}
	if e.Asset != nil {
		a := e.Asset
		n += 160 + len(a.AssetID) + len(a.Category) + len(a.MatchedRule) + len(a.Evidence) + len(a.ClassificationSource) + len(a.ComponentCategory) + len(a.ComponentType) + len(a.Product) + len(a.Variant) + len(a.Capabilities) + len(a.Accent) + len(a.Trim)
	}
	return n
}
