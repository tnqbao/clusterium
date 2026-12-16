package discovery

import (
	"errors"
	"maps"
	"slices"
	"sync/atomic"

	"github.com/tnqbao/clusterium/internal/model"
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
	size := cachedEntityBytes(obj)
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

// cachedEntityBytes also accounts for identity strings retained in ObjectMeta.
func cachedEntityBytes(c *cachedEntity) int {
	return model.EstimatedEntityBytes(c.entity) + len(c.Name) + len(c.Namespace) + len(c.UID) + len(c.ResourceVersion)
}
