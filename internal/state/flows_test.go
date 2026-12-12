package state

import (
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

func TestIngestAgentLossAccounting(t *testing.T) {
	t0 := time.Unix(1000, 0).UTC()

	t.Run("same session increments delta only", func(t *testing.T) {
		st := New(nil, nil, nil, nil, 10, 10, 32, time.Minute)
		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 5, LastSeen: t0}, nil)
		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 8, LastSeen: t0.Add(time.Second)}, nil)

		if got := st.Dropped(); got != 8 {
			t.Fatalf("expected Dropped() = 8, got %d", got)
		}
		snap := st.Snapshot()
		if len(snap.Agents) != 1 || snap.Agents[0].Lost != 8 {
			t.Fatalf("expected agent Lost=8, got %+v", snap.Agents)
		}
	})

	t.Run("duplicate counter in same session counts zero", func(t *testing.T) {
		st := New(nil, nil, nil, nil, 10, 10, 32, time.Minute)
		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 5, LastSeen: t0}, nil)
		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 5, LastSeen: t0.Add(time.Second)}, nil)

		if got := st.Dropped(); got != 5 {
			t.Fatalf("expected Dropped() = 5, got %d", got)
		}
		snap := st.Snapshot()
		if len(snap.Agents) != 1 || snap.Agents[0].Lost != 5 {
			t.Fatalf("expected agent Lost=5, got %+v", snap.Agents)
		}
	})

	t.Run("lower stale counter in same session is ignored and retains high-water mark", func(t *testing.T) {
		st := New(nil, nil, nil, nil, 10, 10, 32, time.Minute)
		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 10, LastSeen: t0}, nil)
		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 4, LastSeen: t0.Add(time.Second)}, nil)

		if got := st.Dropped(); got != 10 {
			t.Fatalf("expected Dropped() = 10 after stale lower counter, got %d", got)
		}
		snap := st.Snapshot()
		if len(snap.Agents) != 1 || snap.Agents[0].Lost != 10 {
			t.Fatalf("expected high-water mark Lost=10 retained, got %+v", snap.Agents)
		}

		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 12, LastSeen: t0.Add(2 * time.Second)}, nil)
		if got := st.Dropped(); got != 12 {
			t.Fatalf("expected Dropped() = 12 without re-counting, got %d", got)
		}
	})

	t.Run("session change resets baseline and counts new total", func(t *testing.T) {
		st := New(nil, nil, nil, nil, 10, 10, 32, time.Minute)
		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 10, LastSeen: t0}, nil)
		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s2", Lost: 3, LastSeen: t0.Add(time.Second)}, nil)

		if got := st.Dropped(); got != 13 {
			t.Fatalf("expected Dropped() = 13, got %d", got)
		}
		snap := st.Snapshot()
		if len(snap.Agents) != 1 || snap.Agents[0].Session != "s2" || snap.Agents[0].Lost != 3 {
			t.Fatalf("expected agent updated to session s2 Lost=3, got %+v", snap.Agents)
		}
	})
}

func TestIngestAgentMissingIDFallbackAndCapacity(t *testing.T) {
	t0 := time.Unix(1000, 0).UTC()

	t.Run("missing agent ID falls back to node", func(t *testing.T) {
		idx := newFakeIndex()
		st := New(nil, idx, nil, nil, 10, 10, 32, time.Minute)
		st.Ingest(
			model.Agent{Node: "node-1", Session: "s1", Lost: 2, LastSeen: t0},
			[]model.Flow{{SrcIP: "10.0.0.1", DstIP: "10.0.0.2", DstPort: 80, Protocol: "TCP", Bytes: 100, Packets: 1, Observed: t0}},
		)

		if got := st.Dropped(); got != 2 {
			t.Fatalf("expected Dropped() = 2, got %d", got)
		}
		snap := st.Snapshot()
		if len(snap.Agents) != 1 || snap.Agents[0].ID != "node-1" || snap.Agents[0].Node != "node-1" {
			t.Fatalf("expected agent ID fallback to node-1, got %+v", snap.Agents)
		}
		if len(snap.Flows) != 2 {
			t.Fatalf("expected 2 flow aggregates, got %d", len(snap.Flows))
		}
	})

	t.Run("missing both agent ID and node still processes flows", func(t *testing.T) {
		idx := newFakeIndex()
		st := New(nil, idx, nil, nil, 10, 10, 32, time.Minute)
		st.Ingest(
			model.Agent{LastSeen: t0},
			[]model.Flow{{SrcIP: "10.0.0.1", DstIP: "10.0.0.2", DstPort: 80, Protocol: "TCP", Bytes: 100, Packets: 1, Observed: t0}},
		)

		if got := st.Dropped(); got != 0 {
			t.Fatalf("expected Dropped() = 0, got %d", got)
		}
		snap := st.Snapshot()
		if len(snap.Agents) != 0 {
			t.Fatalf("expected 0 agents, got %+v", snap.Agents)
		}
		if len(snap.Flows) != 2 {
			t.Fatalf("expected 2 flow aggregates, got %d", len(snap.Flows))
		}
	})

	t.Run("full agent capacity drops new agent but still processes flows", func(t *testing.T) {
		idx := newFakeIndex()
		st := New(nil, idx, nil, nil, 10, 10, 32, time.Minute)
		st.maxAgents = 1

		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 1, LastSeen: t0}, nil)
		st.Ingest(
			model.Agent{ID: "ag-2", Node: "node-2", Session: "s1", Lost: 5, LastSeen: t0.Add(time.Second)},
			[]model.Flow{{SrcIP: "10.0.0.1", DstIP: "10.0.0.2", DstPort: 443, Protocol: "TCP", Bytes: 200, Packets: 2, Observed: t0}},
		)

		// 1 from ag-1 Lost + 1 for dropped new agent ag-2 = 2.
		if got := st.Dropped(); got != 2 {
			t.Fatalf("expected Dropped() = 2, got %d", got)
		}
		snap := st.Snapshot()
		if len(snap.Agents) != 1 || snap.Agents[0].ID != "ag-1" {
			t.Fatalf("expected only ag-1 retained at cap, got %+v", snap.Agents)
		}
		if len(snap.Flows) != 2 {
			t.Fatalf("expected flows still processed at full agent capacity, got %d", len(snap.Flows))
		}

		// Updating existing agent at full capacity still succeeds.
		st.Ingest(model.Agent{ID: "ag-1", Node: "node-1", Session: "s1", Lost: 4, LastSeen: t0.Add(2 * time.Second)}, nil)
		if got := st.Dropped(); got != 5 {
			t.Fatalf("expected Dropped() = 5 after existing agent delta +3, got %d", got)
		}
	})
}
