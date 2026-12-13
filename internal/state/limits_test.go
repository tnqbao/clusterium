package state

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

func TestInventoryCapacityInvalidatesBinding(t *testing.T) {
	s := New(nil, nil, nil, nil, 2, 10, 10, time.Minute)
	pod := model.Entity{UID: "pod", Kind: "Pod", Phase: "Running", NodeName: "node", ServiceAccount: "sa"}
	s.Upsert(pod)
	if !s.Bind("pod", "node", "sa") {
		t.Fatal("valid pod rejected")
	}
	s.maxEntityBytes = s.entityBytes
	pod.Phase = "Succeeded"
	s.Upsert(pod)
	if s.Healthy() || s.Bind("pod", "node", "sa") || s.Dropped() != 1 {
		t.Fatal("rejected update must invalidate binding")
	}
	s.Delete("pod")
	if s.entityBytes != 0 {
		t.Fatal("delete failed to reclaim budget")
	}
}

func TestOversizedInternalEntityFieldsRejected(t *testing.T) {
	s := New(nil, nil, nil, nil, 10, 10, 10, time.Minute)
	s.Upsert(model.Entity{UID: "one", Labels: map[string]string{"x": strings.Repeat("x", maxEntityPayloadBytes)}})
	if s.Healthy() || len(s.Snapshot().Entities) != 0 {
		t.Fatal("oversized hidden fields retained")
	}
}

func TestReplayByteEvictionAndGap(t *testing.T) {
	r := newReplayRing(10)
	d := model.Delta{Sequence: 1, Entity: &model.Entity{UID: "one"}}
	r.maxBytes = deltaBytes(d)
	r.push(d)
	d.Sequence = 2
	r.push(d)
	if r.count != 1 || r.bytes > r.maxBytes {
		t.Fatal("byte budget exceeded")
	}
	if _, ok := r.since(0, 2, 10); ok {
		t.Fatal("gap accepted")
	}
	if got, ok := r.since(1, 2, 10); !ok || len(got) != 1 || got[0].Sequence != 2 {
		t.Fatal("contiguous delta lost")
	}
	d.Sequence = 3
	d.Entity = &model.Entity{UID: "big", Name: strings.Repeat("x", r.maxBytes)}
	r.push(d)
	if r.count != 0 || r.bytes != 0 {
		t.Fatal("oversized delta did not clear history")
	}
	if _, ok := r.since(2, 3, 10); ok {
		t.Fatal("oversized gap accepted")
	}
}

func TestFlowAndLossCountersDoNotWrap(t *testing.T) {
	s := New(nil, nil, nil, nil, 10, 10, 10, time.Minute)
	a := model.Aggregate{Key: "a", Flow: model.Flow{Bytes: math.MaxUint64}}
	s.upsertAggregate(a, "", "")
	a.Flow.Bytes = 1
	s.upsertAggregate(a, "", "")
	if s.flows["a"].agg.Flow.Bytes != math.MaxUint64 || s.Dropped() != 1 {
		t.Fatal("flow counter wrapped")
	}
	s.addDropped(math.MaxUint64)
	s.addDropped(1)
	if s.Dropped() != math.MaxUint64 {
		t.Fatal("loss counter wrapped")
	}
}

func TestFlowByteBudgetEvictsLRU(t *testing.T) {
	s := New(nil, nil, nil, nil, 10, 10, 10, time.Minute)
	a := model.Aggregate{Key: "a", Flow: model.Flow{Bytes: 1}}
	s.maxFlowBytes = aggregateBytes(a)
	s.upsertAggregate(a, "", "")
	a.Key = "b"
	s.upsertAggregate(a, "", "")
	if len(s.flows) != 1 || s.flows["b"] == nil || s.flowBytes > s.maxFlowBytes || s.Dropped() != 1 {
		t.Fatal("flow byte budget was not enforced")
	}
	s.removeFlow("b", s.flows["b"])
	if s.flowBytes != 0 {
		t.Fatal("eviction did not reclaim flow budget")
	}
}
