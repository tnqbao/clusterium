package identity

import (
	"net/netip"
	"time"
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

type bindingBucket struct {
	active  map[string]activeBinding
	history historyList
}

func addActiveBinding[K comparable](buckets map[K]*bindingBucket, key K, snap entitySnapshot, now time.Time) {
	b, ok := buckets[key]
	if !ok {
		b = &bindingBucket{
			active:  make(map[string]activeBinding),
			history: historyList{slot: linkKey},
		}
		buckets[key] = b
	}
	b.active[snap.uid] = activeBinding{snap: snap, start: now}
}

func updateActiveBindingSnap[K comparable](buckets map[K]*bindingBucket, key K, snap entitySnapshot) {
	b, ok := buckets[key]
	if !ok {
		return
	}
	if act, exists := b.active[snap.uid]; exists {
		act.snap = snap
		b.active[snap.uid] = act
	}
}

func (idx *Index) retireActiveIP(addr netip.Addr, uid string, now time.Time) {
	retireActiveBinding(idx, idx.byIP, addr, uid, now, func(act activeBinding) *historyEntry {
		return &historyEntry{
			interval: historyInterval{snap: act.snap, start: act.start, end: now},
			kind:     historyIP,
			ip:       addr,
		}
	})
}

func (idx *Index) retireActiveCgroup(cg uint64, uid string, now time.Time) {
	retireActiveBinding(idx, idx.byCgroup, cg, uid, now, func(act activeBinding) *historyEntry {
		return &historyEntry{
			interval: historyInterval{snap: act.snap, start: act.start, end: now},
			kind:     historyCgroup,
			cgroup:   cg,
		}
	})
}

func retireActiveBinding[K comparable](
	idx *Index,
	buckets map[K]*bindingBucket,
	key K,
	uid string,
	now time.Time,
	makeEntry func(activeBinding) *historyEntry,
) {
	b, ok := buckets[key]
	if !ok {
		return
	}
	act, exists := b.active[uid]
	if !exists {
		return
	}
	delete(b.active, uid)

	if idx.historyLimit > 0 && idx.globalHistoryLimit > 0 && now.After(act.start) {
		idx.recordRetired(&b.history, makeEntry(act))
	}

	if len(b.active) == 0 && b.history.len == 0 {
		delete(buckets, key)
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
		removeFromBucket(idx.byIP, entry.ip, entry)
	case historyCgroup:
		removeFromBucket(idx.byCgroup, entry.cgroup, entry)
	}
}

func removeFromBucket[K comparable](buckets map[K]*bindingBucket, key K, entry *historyEntry) {
	b, ok := buckets[key]
	if !ok {
		return
	}
	b.history.remove(entry)
	if len(b.active) == 0 && b.history.len == 0 {
		delete(buckets, key)
	}
}

func lookupBucketForKey[K comparable](idx *Index, buckets map[K]*bindingBucket, key K, observed time.Time) ([]entitySnapshot, bool) {
	b, ok := buckets[key]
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
