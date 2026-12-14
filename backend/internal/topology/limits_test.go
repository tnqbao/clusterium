package topology

import (
	"strings"
	"testing"

	"github.com/tnqbao/clusterium/internal/model"
)

func TestGraphCapacityInvalidatesPublishedTopology(t *testing.T) {
	g := newGraph(10, 2, defaultMaxNodeBytes)
	dt := newDeltaTracker()
	pod := func(uid string) model.Entity {
		return model.Entity{UID: uid, Kind: "Pod", Namespace: "ns", Labels: map[string]string{"app": "all"}}
	}
	dt.apply(t, g.Upsert(pod("p1")))
	dt.apply(t, g.Upsert(pod("p2")))
	dt.apply(t, g.Upsert(model.Entity{UID: "svc", Kind: "Service", Namespace: "ns", Selector: map[string]string{"app": "all"}}))
	if !g.Healthy() || len(g.Edges()) != 2 {
		t.Fatal("exact edge capacity must succeed")
	}
	dt.apply(t, g.Upsert(pod("p3")))
	dt.assertMatches(t, g)
	if g.Healthy() || g.Dropped() != 1 || len(g.Edges()) != 0 || len(g.nodes) != 0 || g.nodeBytes != 0 {
		t.Fatal("overflow must invalidate and release graph")
	}
	if d := g.Upsert(pod("p4")); len(d) != 0 || g.Dropped() != 2 {
		t.Fatal("failed graph must reject future updates")
	}
	if d := g.Delete("p1"); len(d) != 0 {
		t.Fatal("failed graph cannot publish deletes")
	}
}

func TestGraphNodeAndProjectionCapacity(t *testing.T) {
	t.Run("node count and delete reclaim", func(t *testing.T) {
		g := newGraph(1, 10, defaultMaxNodeBytes)
		g.Upsert(model.Entity{UID: "one", Kind: "Node"})
		g.Delete("one")
		g.Upsert(model.Entity{UID: "two", Kind: "Node"})
		if !g.Healthy() || len(g.nodes) != 1 {
			t.Fatal("delete must reclaim capacity")
		}
		g.Upsert(model.Entity{UID: "three", Kind: "Node"})
		if g.Healthy() || len(g.nodes) != 0 {
			t.Fatal("node limit not enforced")
		}
	})
	t.Run("projection length", func(t *testing.T) {
		g := New()
		g.Upsert(model.Entity{UID: "one", Kind: "Pod", Labels: map[string]string{"app": strings.Repeat("x", maxFieldBytes+1)}})
		if g.Healthy() || g.Dropped() != 1 {
			t.Fatal("oversized field accepted")
		}
	})
	t.Run("aggregate bytes", func(t *testing.T) {
		e := model.Entity{UID: "one", Kind: "Node"}
		size, ok := projectionBytes(e)
		if !ok {
			t.Fatal("invalid fixture")
		}
		g := newGraph(10, 10, size)
		g.Upsert(e)
		if !g.Healthy() {
			t.Fatal("exact budget rejected")
		}
		e.Name = "larger"
		g.Upsert(e)
		if g.Healthy() {
			t.Fatal("replacement exceeded byte budget")
		}
	})
}

func TestGraphDenseSelectorOverflowOnExistingUpdate(t *testing.T) {
	g := newGraph(10, 1, defaultMaxNodeBytes)
	dt := newDeltaTracker()
	dt.apply(t, g.Upsert(model.Entity{UID: "p1", Kind: "Pod", Namespace: "ns", Labels: map[string]string{"app": "one"}}))
	dt.apply(t, g.Upsert(model.Entity{UID: "p2", Kind: "Pod", Namespace: "ns", Labels: map[string]string{"app": "two"}}))
	s := model.Entity{UID: "svc", Kind: "Service", Namespace: "ns", Selector: map[string]string{"app": "one"}}
	dt.apply(t, g.Upsert(s))
	dt.apply(t, g.Upsert(model.Entity{UID: "p2", Kind: "Pod", Namespace: "ns", Labels: map[string]string{"app": "one"}}))
	dt.assertMatches(t, g)
	if g.Healthy() || len(g.Edges()) != 0 {
		t.Fatal("dense update must fail closed")
	}
}
