import test from "node:test";
import assert from "node:assert/strict";
import {
  ClusterClient,
  ClusterStore,
  buildStreamUrl,
  normalizeSnapshot,
  parseStreamMessage,
  type Agent,
  type Aggregate,
  type Delta,
  type Edge,
  type Entity,
  type FetchLike,
  type Snapshot,
  type WebSocketLike,
} from "../src/live";

function makeEntity(uid: string, name = uid): Entity {
  return {
    uid,
    kind: "Pod",
    name,
    namespace: "default",
    host_network: false,
    terminating: false,
    created: "2026-01-01T00:00:00Z",
  };
}

function makeEdge(id: string, from: string, to: string): Edge {
  return {
    id,
    from,
    to,
    type: "CONNECTS_TO",
    origin: "observed",
    evidence: "ebpf",
    confidence: 0.95,
  };
}

function makeFlow(key: string, from: string, to: string, bytes = 100): Aggregate {
  return {
    key,
    level: "pod",
    from,
    to,
    evidence: "ebpf",
    confidence: 1,
    flow: {
      src_ip: "10.0.0.1",
      dst_ip: "10.0.0.2",
      protocol: "TCP",
      direction: "egress",
      node: "worker-1",
      src_port: 40000,
      dst_port: 8080,
      bytes,
      packets: 2,
      observed: "2026-01-01T00:00:01Z",
    },
  };
}

function makeAgent(id: string, sequence = 1): Agent {
  return {
    id,
    node: "worker-1",
    session: "sess-1",
    capability: "ebpf",
    lost: 0,
    sequence,
    last_seen: "2026-01-01T00:00:01Z",
  };
}

class MockWebSocket implements WebSocketLike {
  readyState = 0;
  closed = false;
  onopen: ((event: unknown) => void) | null = null;
  onmessage: ((event: { data: unknown }) => void) | null = null;
  onerror: ((event: unknown) => void) | null = null;
  onclose: ((event: unknown) => void) | null = null;

  constructor(public readonly url: string) {}

  open(): void {
    this.readyState = 1;
    this.onopen?.({});
  }

  emitMessage(payload: unknown): void {
    const data = typeof payload === "string" ? payload : JSON.stringify(payload);
    this.onmessage?.({ data });
  }

  emitError(): void {
    this.onerror?.({});
  }

  emitClose(): void {
    this.readyState = 3;
    this.onclose?.({});
  }

  close(): void {
    this.closed = true;
    this.readyState = 3;
  }
}

test("only newly scheduled live Pods produce construction cues", () => {
  const store = new ClusterStore();
  const pending = makeEntity("pending");
  const scheduled = { ...makeEntity("already-running"), node_name: "worker-a" };
  store.replaceSnapshot({ epoch: "construction", sequence: 0, entities: [pending, scheduled], edges: [], flows: [], agents: [] });
  const upsert = (sequence: number, entity: Entity): Delta => ({
    epoch: "construction", type: "entity_upsert", id: entity.uid, entity, sequence,
  });
  assert.deepEqual(store.applyDeltas([
    upsert(1, { ...scheduled, phase: "Running" }),
    upsert(2, { ...pending, node_name: "worker-a" }),
    upsert(3, { ...makeEntity("node"), kind: "Node" }),
    upsert(4, { ...makeEntity("new-pod"), node_name: "worker-b" }),
  ], true).podStarts, ["pending", "new-pod"]);
  assert.equal(store.applyDeltas([upsert(5, { ...makeEntity("replay"), node_name: "worker-b" })], false).podStarts, undefined);
  assert.equal(store.applyDeltas([upsert(6, { ...makeEntity("replay"), node_name: "worker-b", ready: true })], true).podStarts, undefined);
  assert.equal(store.applyDeltas([
    upsert(7, { ...makeEntity("ephemeral"), node_name: "worker-c" }),
    { epoch: "construction", type: "entity_remove", id: "ephemeral", sequence: 8 },
  ], true).podStarts, undefined);
  assert.equal(store.applyDeltas([upsert(10, { ...makeEntity("gap"), node_name: "worker-a" })], true).podStarts, undefined);
});

test("normalizeSnapshot converts null collections to empty arrays and rejects malformed inputs", () => {
  const normalized = normalizeSnapshot({
    epoch: "epoch-1",
    sequence: 4,
    entities: null,
    edges: null,
    flows: null,
    agents: null,
  });

  assert.deepEqual(normalized, {
    epoch: "epoch-1",
    sequence: 4,
    entities: [],
    edges: [],
    flows: [],
    agents: [],
  });

  assert.equal(normalizeSnapshot(null), null);
  assert.equal(normalizeSnapshot({ epoch: 123, sequence: 1 }), null);
  assert.equal(normalizeSnapshot({ epoch: "epoch-1", sequence: -1 }), null);
});

test("parseStreamMessage handles valid and malformed frames safely", () => {
  assert.equal(parseStreamMessage("not-json{"), null);
  assert.equal(parseStreamMessage({ type: "unknown" }), null);
  assert.equal(parseStreamMessage({ type: "snapshot", snapshot: null }), null);
  assert.equal(parseStreamMessage({ type: "deltas", deltas: "bad" }), null);

  const valid = parseStreamMessage(
    JSON.stringify({
      type: "snapshot",
      snapshot: {
        epoch: "e1",
        sequence: 1,
        entities: [makeEntity("pod-1")],
        edges: null,
        flows: null,
        agents: null,
      },
    }),
  );
  assert.equal(valid?.type, "snapshot");
  if (valid?.type === "snapshot") {
    assert.equal(valid.snapshot.entities.length, 1);
    assert.deepEqual(valid.snapshot.edges, []);
  }
});

test("ClusterStore applies initial snapshot, upserts, deletes, lifecycle, and full replace", () => {
  const store = new ClusterStore();
  assert.equal(store.getSnapshot(), null);

  const ok = store.replaceSnapshot({
    epoch: "epoch-1",
    sequence: 10,
    entities: [makeEntity("pod-a")],
    edges: [makeEdge("edge-1", "pod-a", "svc-1")],
    flows: [makeFlow("flow-1", "pod-a", "svc-1", 500)],
    agents: [makeAgent("agent-1", 1)],
  });
  assert.equal(ok, true);
  assert.deepEqual(store.getCursor(), { epoch: "epoch-1", sequence: 10 });

  const deltas: Delta[] = [
    {
      epoch: "epoch-1",
      type: "entity_upsert",
      id: "pod-b",
      sequence: 11,
      entity: makeEntity("pod-b"),
    },
    {
      epoch: "epoch-1",
      type: "edge_remove",
      id: "edge-1",
      sequence: 12,
    },
    {
      epoch: "epoch-1",
      type: "flow_upsert",
      id: "flow-1",
      sequence: 13,
      flow: makeFlow("flow-1", "pod-a", "svc-1", 900),
    },
    {
      epoch: "epoch-1",
      type: "agent_remove",
      id: "agent-1",
      sequence: 14,
    },
    {
      epoch: "epoch-1",
      type: "lifecycle",
      id: "evt-1",
      sequence: 15,
      event: {
        id: "evt-1",
        uid: "pod-b",
        type: "Started",
        source: "lifecycle",
        observed: "2026-01-01T00:00:02Z",
        sequence: 15,
      },
    },
    {
      epoch: "epoch-1",
      type: "entity_remove",
      id: "pod-a",
      sequence: 16,
    },
  ];

  const res = store.applyDeltas(deltas);
  assert.deepEqual(res, { applied: 6, skipped: 0, resyncNeeded: false });

  const snap = store.getSnapshot();
  assert.ok(snap);
  assert.equal(snap.sequence, 16);
  assert.deepEqual(snap.entities.map((e) => e.uid), ["pod-b"]);
  assert.deepEqual(snap.edges, []);
  assert.equal(snap.flows.length, 1);
  assert.equal(snap.flows[0].flow.bytes, 900);
  assert.deepEqual(snap.agents, []);

  // Full replace resets all maps
  store.replaceSnapshot({
    epoch: "epoch-2",
    sequence: 1,
    entities: [makeEntity("pod-fresh")],
    edges: [],
    flows: [],
    agents: [],
  });
  const replaced = store.getSnapshot();
  assert.ok(replaced);
  assert.equal(replaced.epoch, "epoch-2");
  assert.equal(replaced.sequence, 1);
  assert.deepEqual(replaced.entities.map((e) => e.uid), ["pod-fresh"]);
  assert.deepEqual(replaced.flows, []);
});

test("ClusterStore skips duplicate deltas and aborts atomically on sequence gaps or epoch mismatch", () => {
  const store = new ClusterStore();
  store.replaceSnapshot({
    epoch: "epoch-1",
    sequence: 10,
    entities: [makeEntity("pod-a")],
    edges: [],
    flows: [],
    agents: [],
  });

  // Duplicate seq 10 + valid seq 11
  const dupRes = store.applyDeltas([
    {
      epoch: "epoch-1",
      type: "entity_upsert",
      id: "pod-dup",
      sequence: 10,
      entity: makeEntity("pod-dup"),
    },
    {
      epoch: "epoch-1",
      type: "entity_upsert",
      id: "pod-b",
      sequence: 11,
      entity: makeEntity("pod-b"),
    },
  ]);
  assert.deepEqual(dupRes, { applied: 1, skipped: 1, resyncNeeded: false });
  assert.deepEqual(
    store.getSnapshot()?.entities.map((e) => e.uid),
    ["pod-a", "pod-b"],
  );

  // Gap: seq 12 valid, seq 14 has gap -> must abort atomically without applying seq 12!
  const gapRes = store.applyDeltas([
    {
      epoch: "epoch-1",
      type: "entity_upsert",
      id: "pod-c",
      sequence: 12,
      entity: makeEntity("pod-c"),
    },
    {
      epoch: "epoch-1",
      type: "entity_upsert",
      id: "pod-d",
      sequence: 14,
      entity: makeEntity("pod-d"),
    },
  ]);
  assert.equal(gapRes.resyncNeeded, true);
  assert.equal(gapRes.reason, "sequence_gap");
  assert.equal(store.getSnapshot()?.sequence, 11);
  assert.deepEqual(
    store.getSnapshot()?.entities.map((e) => e.uid),
    ["pod-a", "pod-b"],
  );

  // Epoch mismatch -> resyncNeeded without mutating state
  const epochRes = store.applyDeltas([
    {
      epoch: "epoch-2",
      type: "entity_upsert",
      id: "pod-e",
      sequence: 12,
      entity: makeEntity("pod-e"),
    },
  ]);
  assert.equal(epochRes.resyncNeeded, true);
  assert.equal(epochRes.reason, "epoch_mismatch");
  assert.equal(store.getSnapshot()?.epoch, "epoch-1");
});

test("buildStreamUrl builds same-origin ws/wss URLs with optional resume cursor", () => {
  assert.equal(
    buildStreamUrl("http://clusterium.local:8080"),
    "ws://clusterium.local:8080/api/v1/stream",
  );
  assert.equal(
    buildStreamUrl("https://clusterium.local", { epoch: "ep-1", sequence: 42 }),
    "wss://clusterium.local/api/v1/stream?epoch=ep-1&after=42",
  );
});

test("ClusterClient handles reconnect resume, gap resync, REST fallback freshness, and cleanup", async () => {
  const sockets: MockWebSocket[] = [];
  let fetchCalls = 0;
  let restPayload: Snapshot = {
    epoch: "epoch-1",
    sequence: 5, // older than stream seq 10
    entities: [makeEntity("stale-pod")],
    edges: [],
    flows: [],
    agents: [],
  };

  const fetchFn: FetchLike = async () => {
    fetchCalls += 1;
    return {
      ok: true,
      status: 200,
      json: async () => restPayload,
    };
  };

  const client = new ClusterClient({
    baseUrl: "http://localhost:8080",
    webSocketFactory: (url) => {
      const ws = new MockWebSocket(url);
      sockets.push(ws);
      return ws;
    },
    fetchFn,
    reconnectBaseMs: 20,
    reconnectMaxMs: 40,
    restFallbackIntervalMs: 50,
    offlineThreshold: 2,
    randomFn: () => 0,
  });

  const statuses: string[] = [];
  client.subscribe((s) => statuses.push(s.status));

  client.start();
  assert.equal(sockets.length, 1);
  assert.equal(sockets[0].url, "ws://localhost:8080/api/v1/stream");

  sockets[0].open();
  assert.equal(client.getState().status, "connecting");

  sockets[0].emitMessage({
    type: "snapshot",
    snapshot: {
      epoch: "epoch-1",
      sequence: 10,
      entities: [makeEntity("live-pod")],
      edges: [],
      flows: [],
      agents: [],
    },
  });
  assert.equal(client.getState().snapshot?.sequence, 10);

  // Drop connection -> reconnecting, triggers REST fallback, preserves last snapshot
  sockets[0].emitClose();
  assert.equal(client.getState().status, "reconnecting");
  assert.deepEqual(
    client.getState().snapshot?.entities.map((e) => e.uid),
    ["live-pod"],
  );

  // Wait for REST fallback + reconnect attempt
  await new Promise((r) => setTimeout(r, 40));
  assert.ok(fetchCalls >= 1);
  // Stale REST response (seq 5) MUST NOT overwrite stream seq 10
  assert.equal(client.getState().snapshot?.sequence, 10);
  assert.deepEqual(
    client.getState().snapshot?.entities.map((e) => e.uid),
    ["live-pod"],
  );

  // Reconnect socket should include epoch & after cursor
  assert.ok(sockets.length >= 2);
  assert.equal(
    sockets[1].url,
    "ws://localhost:8080/api/v1/stream?epoch=epoch-1&after=10",
  );

  // Simulate failed reconnect -> offline threshold (2)
  sockets[1].emitClose();
  assert.equal(client.getState().status, "offline");

  // Newer REST fallback (seq 15) SHOULD update snapshot while offline
  restPayload = {
    epoch: "epoch-1",
    sequence: 15,
    entities: [makeEntity("rest-newer-pod")],
    edges: [],
    flows: [],
    agents: [],
  };
  await new Promise((r) => setTimeout(r, 60));
  assert.equal(client.getState().snapshot?.sequence, 15);
  assert.deepEqual(
    client.getState().snapshot?.entities.map((e) => e.uid),
    ["rest-newer-pod"],
  );

  // Reconnect succeeds
  const latestWs = sockets[sockets.length - 1];
  latestWs.open();
  assert.equal(client.getState().status, "live");

  // Gap drops live status and schedules a fresh-snapshot reconnect (no epoch/after)
  latestWs.emitMessage({
    type: "deltas",
    deltas: [
      {
        epoch: "epoch-1",
        type: "entity_upsert",
        id: "gap-pod",
        sequence: 99,
        entity: makeEntity("gap-pod"),
      },
    ],
  });

  assert.equal(client.getState().status, "reconnecting");
  await new Promise((r) => setTimeout(r, 40));
  const resyncWs = sockets[sockets.length - 1];
  assert.notEqual(resyncWs, latestWs);
  assert.equal(resyncWs.url, "ws://localhost:8080/api/v1/stream");

  // Close releases socket and timers
  client.close();
  assert.equal(resyncWs.closed, true);
  assert.ok(statuses.includes("live"));
  assert.ok(statuses.includes("reconnecting"));
  assert.ok(statuses.includes("offline"));
});

test("ClusterStore preserves entity and edge array references when only flows, agents, or lifecycle change", () => {
  const store = new ClusterStore();
  store.replaceSnapshot({
    epoch: "epoch-1",
    sequence: 1,
    entities: [makeEntity("pod-a")],
    edges: [makeEdge("edge-1", "pod-a", "svc-1")],
    flows: [makeFlow("flow-1", "pod-a", "svc-1", 100)],
    agents: [makeAgent("agent-1", 1)],
  });

  const snap1 = store.getSnapshot();
  assert.ok(snap1);

  const flowRes = store.applyDeltas([
    {
      epoch: "epoch-1",
      type: "flow_upsert",
      id: "flow-1",
      sequence: 2,
      flow: makeFlow("flow-1", "pod-a", "svc-1", 250),
    },
  ]);
  assert.equal(flowRes.applied, 1);
  const snap2 = store.getSnapshot();
  assert.ok(snap2);
  assert.notEqual(snap2, snap1);
  assert.equal(snap2.entities, snap1.entities);
  assert.equal(snap2.edges, snap1.edges);
  assert.equal(snap2.agents, snap1.agents);
  assert.notEqual(snap2.flows, snap1.flows);

  const agentRes = store.applyDeltas([
    {
      epoch: "epoch-1",
      type: "agent_upsert",
      id: "agent-1",
      sequence: 3,
      agent: makeAgent("agent-1", 2),
    },
  ]);
  assert.equal(agentRes.applied, 1);
  const snap3 = store.getSnapshot();
  assert.ok(snap3);
  assert.equal(snap3.entities, snap2.entities);
  assert.equal(snap3.edges, snap2.edges);
  assert.equal(snap3.flows, snap2.flows);
  assert.notEqual(snap3.agents, snap2.agents);

  const lifecycleRes = store.applyDeltas([
    {
      epoch: "epoch-1",
      type: "lifecycle",
      id: "evt-1",
      sequence: 4,
      event: {
        id: "evt-1",
        uid: "pod-a",
        type: "Started",
        source: "lifecycle",
        observed: "2026-01-01T00:00:02Z",
        sequence: 4,
      },
    },
  ]);
  assert.equal(lifecycleRes.applied, 1);
  const snap4 = store.getSnapshot();
  assert.ok(snap4);
  assert.equal(snap4.entities, snap3.entities);
  assert.equal(snap4.edges, snap3.edges);
  assert.equal(snap4.flows, snap3.flows);
  assert.equal(snap4.agents, snap3.agents);

  const entityRes = store.applyDeltas([
    {
      epoch: "epoch-1",
      type: "entity_upsert",
      id: "pod-b",
      sequence: 5,
      entity: makeEntity("pod-b"),
    },
  ]);
  assert.equal(entityRes.applied, 1);
  const snap5 = store.getSnapshot();
  assert.ok(snap5);
  assert.notEqual(snap5.entities, snap4.entities);
  assert.equal(snap5.edges, snap4.edges);
});

test("ClusterClient binds default globalThis.fetch to avoid Illegal invocation", async () => {
  const originalFetch = globalThis.fetch;
  let receivedThis: unknown = null;
  let calls = 0;

  globalThis.fetch = function (this: unknown) {
    receivedThis = this;
    if (this !== globalThis) {
      return Promise.reject(new TypeError("Illegal invocation"));
    }
    calls += 1;
    return Promise.resolve({
      ok: true,
      status: 200,
      json: async () => ({
        epoch: "epoch-1",
        sequence: 3,
        entities: [makeEntity("rest-pod")],
        edges: [],
        flows: [],
        agents: [],
      }),
    } as Response);
  } as typeof fetch;

  try {
    const sockets: MockWebSocket[] = [];
    const client = new ClusterClient({
      baseUrl: "http://localhost:8080",
      webSocketFactory: (url) => {
        const ws = new MockWebSocket(url);
        sockets.push(ws);
        return ws;
      },
      connectTimeoutMs: 25,
      reconnectBaseMs: 100,
      reconnectMaxMs: 100,
      restFallbackIntervalMs: 100,
      randomFn: () => 0,
    });

    client.start();
    await new Promise((r) => setTimeout(r, 45));

    assert.equal(calls, 1);
    assert.equal(receivedThis, globalThis);
    assert.deepEqual(
      client.getState().snapshot?.entities.map((e) => e.uid),
      ["rest-pod"],
    );

    client.close();
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("ClusterClient connect watchdog tears down stalled opening and malformed first frames, triggering fallback and backoff", async () => {
  const sockets: MockWebSocket[] = [];
  let fetchCalls = 0;

  const client = new ClusterClient({
    baseUrl: "http://localhost:8080",
    webSocketFactory: (url) => {
      const ws = new MockWebSocket(url);
      sockets.push(ws);
      return ws;
    },
    fetchFn: async () => {
      fetchCalls += 1;
      return {
        ok: true,
        status: 200,
        json: async () => ({
          epoch: "epoch-1",
          sequence: 1,
          entities: [makeEntity("fallback-pod")],
          edges: [],
          flows: [],
          agents: [],
        }),
      };
    },
    connectTimeoutMs: 30,
    reconnectBaseMs: 20,
    reconnectMaxMs: 40,
    restFallbackIntervalMs: 100,
    offlineThreshold: 3,
    randomFn: () => 0,
  });

  client.start();
  assert.equal(sockets.length, 1);
  assert.equal(sockets[0].closed, false);

  // Stalled CONNECTING socket -> watchdog tears down, runs REST fallback, schedules reconnect
  await new Promise((r) => setTimeout(r, 45));
  assert.equal(sockets[0].closed, true);
  assert.equal(client.getState().status, "reconnecting");
  assert.ok(fetchCalls >= 1);
  assert.deepEqual(
    client.getState().snapshot?.entities.map((e) => e.uid),
    ["fallback-pod"],
  );

  await new Promise((r) => setTimeout(r, 25));
  assert.ok(sockets.length >= 2);
  client.close();

  // Open without snapshot + malformed first frame (no REST snapshot) must not cancel watchdog or leave UI permanently live
  const blankSockets: MockWebSocket[] = [];
  const blankClient = new ClusterClient({
    baseUrl: "http://localhost:8080",
    webSocketFactory: (url) => {
      const ws = new MockWebSocket(url);
      blankSockets.push(ws);
      return ws;
    },
    fetchFn: async () => ({
      ok: false,
      status: 503,
      json: async () => null,
    }),
    connectTimeoutMs: 30,
    reconnectBaseMs: 20,
    reconnectMaxMs: 40,
    restFallbackIntervalMs: 100,
    offlineThreshold: 3,
    randomFn: () => 0,
  });

  blankClient.start();
  blankSockets[0].open();
  blankSockets[0].emitMessage("not-json{");
  assert.equal(blankClient.getState().snapshot, null);
  await new Promise((r) => setTimeout(r, 45));
  assert.equal(blankSockets[0].closed, true);
  assert.notEqual(blankClient.getState().status, "live");

  blankClient.close();
});

test("ClusterClient cancels connect watchdog on valid initial snapshot, silent resumed open, and close", async () => {
  const sockets: MockWebSocket[] = [];
  let fetchCalls = 0;

  const client = new ClusterClient({
    baseUrl: "http://localhost:8080",
    webSocketFactory: (url) => {
      const ws = new MockWebSocket(url);
      sockets.push(ws);
      return ws;
    },
    fetchFn: async () => {
      fetchCalls += 1;
      return {
        ok: true,
        status: 200,
        json: async () => ({
          epoch: "epoch-1",
          sequence: 1,
          entities: [],
          edges: [],
          flows: [],
          agents: [],
        }),
      };
    },
    connectTimeoutMs: 35,
    reconnectBaseMs: 15,
    reconnectMaxMs: 30,
    restFallbackIntervalMs: 100,
    randomFn: () => 0,
  });

  client.start();
  sockets[0].open();
  sockets[0].emitMessage({
    type: "snapshot",
    snapshot: {
      epoch: "epoch-1",
      sequence: 7,
      entities: [makeEntity("init-pod")],
      edges: [],
      flows: [],
      agents: [],
    },
  });

  // Wait past connectTimeoutMs -> watchdog must have been cancelled
  await new Promise((r) => setTimeout(r, 55));
  assert.equal(sockets[0].closed, false);
  assert.equal(sockets.length, 1);
  assert.equal(fetchCalls, 0);
  assert.equal(client.getState().status, "live");

  // Drop and reconnect with prior cursor; silent open cancels watchdog
  sockets[0].emitClose();
  await new Promise((r) => setTimeout(r, 25));
  assert.equal(sockets.length, 2);
  assert.equal(
    sockets[1].url,
    "ws://localhost:8080/api/v1/stream?epoch=epoch-1&after=7",
  );
  sockets[1].open();

  await new Promise((r) => setTimeout(r, 55));
  assert.equal(sockets[1].closed, false);
  assert.equal(sockets.length, 2);
  assert.equal(client.getState().status, "live");

  client.close();
  assert.equal(sockets[1].closed, true);

  // Separate client: close() before watchdog fires cancels timer cleanly
  const stalledSockets: MockWebSocket[] = [];
  let stalledFetches = 0;
  const client2 = new ClusterClient({
    baseUrl: "http://localhost:8080",
    webSocketFactory: (url) => {
      const ws = new MockWebSocket(url);
      stalledSockets.push(ws);
      return ws;
    },
    fetchFn: async () => {
      stalledFetches += 1;
      return { ok: true, status: 200, json: async () => ({}) };
    },
    connectTimeoutMs: 25,
  });
  client2.start();
  client2.close();
  await new Promise((r) => setTimeout(r, 45));
  assert.equal(stalledSockets[0].closed, true);
  assert.equal(stalledFetches, 0);
  assert.equal(stalledSockets.length, 1);
});

test("a socket snapshot validates each entity once and accepts an equal cursor", () => {
  const socket = new MockWebSocket("ws://localhost/api/v1/stream");
  const client = new ClusterClient({ baseUrl: "http://localhost", webSocketFactory: () => socket });
  const snapshot = { epoch: "e", sequence: 7, entities: [makeEntity("old")], edges: [], flows: [], agents: [] };
  try {
    client.start();
    socket.open();
    socket.emitMessage({ type: "snapshot", snapshot });
    let reads = 0;
    const row = { ...makeEntity("new"), get host_network() { reads++; return false; } };
    // Pass an object directly so JSON serialization does not read the getter.
    socket.onmessage?.({ data: { type: "snapshot", snapshot: { ...snapshot, entities: [row] } } });
    assert.equal(reads, 1);
    assert.equal(client.getState().snapshot?.entities[0].uid, "new");
    assert.equal(client.getState().baseline, 2);
  } finally {
    client.close();
  }
});

test("stream snapshots cannot regress and equal REST cursors never replace the baseline", () => {
  const store = new ClusterStore();
  const snapshot = { epoch: "e", sequence: 7, entities: [makeEntity("pod")], edges: [], flows: [], agents: [] };
  assert.ok(store.replaceSnapshot(snapshot));
  const previous = store.getSnapshot();
  assert.equal(store.applyRestFallback(snapshot), false);
  assert.equal(store.applyStreamFrame({ type: "deltas", deltas: [null] }, "snapshot-only"), "malformed");
  assert.equal(store.applyStreamFrame({ type: "deltas", deltas: [] }, "snapshot-only"), "snapshot_required");
  assert.equal(store.applyStreamFrame({ type: "snapshot", snapshot: { ...snapshot, sequence: 6 } }, "live"), "stale");
  assert.equal(store.applyStreamFrame({ type: "snapshot", snapshot: { ...snapshot, agents: [null] } }, "live"), "malformed");
  assert.equal(store.getSnapshot(), previous);
});

test("invalid snapshots and unsafe cursors do not replace the last good state", () => {
  const store = new ClusterStore();
  const snapshot = { epoch: "epoch-1", sequence: 10, entities: [makeEntity("good")], edges: [], flows: [], agents: [] };
  assert.ok(store.replaceSnapshot(snapshot));
  const previous = store.getSnapshot();
  for (const invalid of [
    { ...snapshot, sequence: 9 },
    { ...snapshot, sequence: Number.MAX_SAFE_INTEGER + 1 },
    { ...snapshot, sequence: 11, entities: [makeEntity("other"), null] },
    { ...snapshot, sequence: 11, entities: [makeEntity("duplicate"), makeEntity("duplicate")] },
    { ...snapshot, sequence: 11, edges: undefined },
    { ...snapshot, sequence: 11, entities: [{ ...makeEntity("other"), host_network: undefined }] },
    { ...snapshot, sequence: 11, entities: [{ ...makeEntity("other"), ports: "wrong" }] },
    { ...snapshot, sequence: 11, edges: [{ ...makeEdge("edge", "a", "b"), origin: 1 }] },
    { ...snapshot, sequence: 11, agents: [{ ...makeAgent("agent"), lost: "0" }] },
  ]) {
    assert.equal(store.replaceSnapshot(invalid), false);
    assert.equal(store.getSnapshot(), previous);
    assert.equal(store.getCursor()?.sequence, 10);
  }
  assert.throws(() => buildStreamUrl("https://clusterium.local", {
    epoch: "epoch-1", sequence: Number.MAX_SAFE_INTEGER + 1,
  }), /Invalid stream cursor/);
});

test("over-capacity and mismatched deltas roll back the entire staged batch", () => {
  const store = new ClusterStore();
  const agents = Array.from({length: 4096}, (_, i) => makeAgent("agent-" + i));
  assert.ok(store.replaceSnapshot({ epoch: "e", sequence: 1, entities: [], edges: [], flows: [], agents }));
  const previous = store.getSnapshot();
  const remove = { epoch: "e", type: "agent_remove", id: "agent-0", sequence: 2 };
  const add = { epoch: "e", type: "agent_upsert", id: "new-agent", sequence: 3, agent: makeAgent("new-agent") };
  const extra = { epoch: "e", type: "agent_upsert", id: "extra", sequence: 4, agent: makeAgent("extra") };
  assert.equal(store.applyDeltas([remove, add, extra]).reason, "capacity");
  assert.equal(store.getSnapshot(), previous);
  assert.equal(store.applyDeltas([remove, { ...add, agent: makeAgent("wrong") }]).reason, "malformed_delta");
  assert.equal(store.getSnapshot(), previous);
  const oversized = Array.from({length: 501}, () => remove);
  assert.equal(parseStreamMessage({ type: "deltas", deltas: oversized }), null);
  assert.equal(store.applyDeltas(oversized).reason, "capacity");
  assert.equal(store.applyDeltas([remove, add]).applied, 2);
  assert.equal(store.getCursor()?.sequence, 3);
  assert.equal(store.getSnapshot()?.agents.length, 4096);
});

test("malformed live frames force bounded fresh reconnect without losing valid state", async () => {
  const sockets: MockWebSocket[] = [];
  const client = new ClusterClient({
    baseUrl: "http://localhost:8080",
    webSocketFactory: (url) => {
      const socket = new MockWebSocket(url);
      sockets.push(socket);
      return socket;
    },
    fetchFn: async () => ({ ok: false, status: 503, json: async () => null }),
    reconnectBaseMs: 15, reconnectMaxMs: 30, connectTimeoutMs: 120,
    restFallbackIntervalMs: 100, randomFn: () => 0,
  });
  const snapshot = { epoch: "e", sequence: 10, entities: [makeEntity("good")], edges: [], flows: [], agents: [] };
  const next = async (index: number) => {
    const deadline = Date.now() + 1000;
    while (sockets.length <= index && Date.now() < deadline) {
      await new Promise((resolve) => setTimeout(resolve, 5));
    }
    assert.ok(sockets[index], "expected retry socket");
    return sockets[index];
  };
  try {
    client.start();
    sockets[0].open();
    assert.equal(client.getState().status, "connecting");
    sockets[0].emitMessage({ type: "snapshot", snapshot });
    assert.equal(client.getState().status, "live");
    const previous = client.getState().snapshot;
    sockets[0].emitMessage("invalid frame");
    assert.equal(sockets[0].closed, true);
    assert.notEqual(client.getState().status, "live");
    assert.equal(client.getState().snapshot, previous);
    assert.equal(sockets.length, 1, "retry must not spin synchronously");
    const retry = await next(1);
    assert.equal(retry.url, "ws://localhost:8080/api/v1/stream");
    retry.open();
    assert.notEqual(client.getState().status, "live");
    retry.emitMessage({ type: "snapshot", snapshot: { ...snapshot, sequence: 9 } });
    assert.equal(retry.closed, true);
    assert.equal(client.getState().snapshot, previous);
    const recovered = await next(2);
    recovered.open();
    recovered.emitMessage({ type: "snapshot", snapshot: { ...snapshot, sequence: 11 } });
    assert.equal(client.getState().status, "live");
    assert.equal(client.getState().snapshot?.sequence, 11);
  } finally {
    client.close();
  }
});

test("slow fallback survives poll intervals and expired completions cannot replace later data", async () => {
  const sockets: MockWebSocket[] = [];
  const reads: Array<{ signal?: AbortSignal; finish: (snapshot: Snapshot) => void }> = [];
  const client = new ClusterClient({
    baseUrl: "http://localhost:8080",
    webSocketFactory: (url) => { const s = new MockWebSocket(url); sockets.push(s); return s; },
    fetchFn: (_url, init) => new Promise((resolve) => {
      reads.push({ signal: init?.signal, finish: (snapshot) => resolve({
        ok: true, status: 200, json: async () => snapshot,
      }) });
    }),
    restFallbackIntervalMs: 5, restTimeoutMs: 200, reconnectBaseMs: 2000, randomFn: () => 0,
  });
  const waitUntil = async (ready: () => boolean) => {
    const deadline = Date.now() + 1000;
    while (!ready() && Date.now() < deadline) await new Promise((resolve) => setTimeout(resolve, 5));
    assert.ok(ready(), "expected state to settle");
  };
  const snap = { epoch: "e", sequence: 1, entities: [], edges: [], flows: [], agents: [] };
  try {
    client.start();
    sockets[0].emitClose();
    await new Promise((resolve) => setTimeout(resolve, 25));
    assert.equal(reads.length, 1);
    assert.equal(reads[0].signal?.aborted, false);
    reads[0].finish(snap);
    await waitUntil(() => client.getState().snapshot?.sequence === 1);
    await waitUntil(() => reads.length >= 2);
    const expired = reads[1];
    await waitUntil(() => expired.signal?.aborted === true && reads.length >= 3);
    reads[2].finish({ ...snap, sequence: 2 });
    await waitUntil(() => client.getState().snapshot?.sequence === 2);
    expired.finish({ ...snap, epoch: "late", sequence: 99 });
    await new Promise((resolve) => setTimeout(resolve, 10));
    assert.equal(client.getState().snapshot?.epoch, "e");
    assert.equal(client.getState().snapshot?.sequence, 2);
  } finally {
    client.close();
  }
});

test("packet increments use the committed replay baseline, never the previous UI render", () => {
  const store = new ClusterStore();
  const flow = makeFlow("traffic", "a", "b");
  assert.ok(store.replaceSnapshot({epoch:"e",sequence:1,entities:[],edges:[],flows:[flow],agents:[]}));
  const delta = (sequence:number, packets:number, observed = flow.flow.observed) => ({
    type:"flow_upsert", id:flow.key, epoch:"e", sequence, flow:{...flow,flow:{...flow.flow,packets,observed}},
  });
  assert.equal(store.applyDeltas([delta(2, 20)]).observations, undefined);
  const live = store.applyDeltas([delta(3, 25)], true);
  assert.equal(live.observations?.[0].packets, 5);
  assert.equal(store.applyDeltas([delta(4, 30, "2000-01-01T00:00:00Z")], true).observations, undefined);
  assert.equal(store.applyDeltas([delta(5, 42), delta(7, 55)], true).observations, undefined);
  assert.equal(store.getSnapshot()?.sequence, 4);
});

test("only explicit valid live delta markers are parsed as live", () => {
  assert.deepEqual(parseStreamMessage({type:"deltas",deltas:[],live:true}), {type:"deltas",deltas:[],live:true});
  assert.deepEqual(parseStreamMessage({type:"deltas",deltas:[],live:false}), {type:"deltas",deltas:[]});
  assert.equal(parseStreamMessage({type:"deltas",deltas:[],live:"true"}), null);
});

test("dismantle cues require an actual placed Pod ending in a committed live frame", () => {
  const store = new ClusterStore();
  const pod = { ...makeEntity("api-v1"), node_name: "node-1" };
  const other = { ...makeEntity("service"), kind: "Service", node_name: "node-1" };
  const entity = (sequence: number, value: Entity): Delta => ({
    epoch: "roll", sequence, type: "entity_upsert", id: value.uid, entity: value,
  });
  const remove = (sequence: number, id: string): Delta => ({ epoch: "roll", sequence, type: "entity_remove", id });
  store.replaceSnapshot({ epoch: "roll", sequence: 0, entities: [pod, other, makeEntity("unplaced")],
    edges: [], flows: [], agents: [] });
  const retiring = { ...pod, terminating: true };
  assert.equal(store.applyDeltas([entity(1, retiring)], false).podEnds, undefined);
  assert.equal(store.applyDeltas([entity(2, pod)], true).podStarts, undefined);
  assert.equal(store.applyDeltas([remove(3, other.uid), remove(4, "unplaced"), remove(5, "missing")], true).podEnds, undefined);
  assert.equal(store.applyDeltas([remove(6, pod.uid), entity(7, pod)], true).podEnds, undefined);
  assert.equal(store.applyDeltas([entity(8, retiring), entity(9, pod)], true).podEnds, undefined);
  assert.deepEqual(store.applyDeltas([entity(10, retiring)], true).podEnds, [pod.uid]);
  assert.equal(store.applyDeltas([entity(11, retiring)], true).podEnds, undefined);
  assert.equal(store.applyDeltas([remove(12, pod.uid), remove(14, "gap")], true).podEnds, undefined);
  const replacement = { ...pod, uid: "api-v2" };
  const batch = store.applyDeltas([remove(12, pod.uid), entity(13, replacement)], true);
  assert.deepEqual(batch.podEnds, [pod.uid]);
  assert.deepEqual(batch.podStarts, [replacement.uid]);
  assert.equal(store.applyDeltas([remove(12, pod.uid)], true).podEnds, undefined);
  assert.deepEqual(store.applyDeltas([remove(14, replacement.uid)], true).podEnds, [replacement.uid]);
});

test("pod motion survives unrelated live frames until the presented snapshot is acknowledged", () => {
  const socket = new MockWebSocket("ws://clusterium.local/api/v1/stream");
  const client = new ClusterClient({ baseUrl: "http://clusterium.local", webSocketFactory: () => socket });
  const pod = { ...makeEntity("retiring"), node_name: "worker-1" };
  const snapshot = (sequence: number) => ({
    type: "snapshot", snapshot: { epoch: "roll", sequence, entities: [pod], edges: [], flows: [], agents: [] },
  });
  const emit = (sequence: number, entity: Entity, live = true) => socket.emitMessage({
    type: "deltas", live, deltas: [{ epoch: "roll", sequence, id: entity.uid, type: "entity_upsert", entity }],
  });
  client.start();
  try {
    socket.open();
    socket.emitMessage(snapshot(0));
    emit(1, { ...pod, terminating: true });
    const first = client.getState();
    assert.deepEqual(first.podEnds, [pod.uid]);
    emit(2, { ...makeEntity("workload"), kind: "Deployment" });
    assert.strictEqual(client.getState().podEnds, first.podEnds, "stream churn retains the exact cue reference");
    emit(3, { ...makeEntity("replacement"), node_name: "worker-1" });
    assert.deepEqual(client.getState().podStarts, ["replacement"]);
    client.acknowledgePodMotion(first);
    assert.equal(client.getState().podEnds, undefined);
    assert.deepEqual(client.getState().podStarts, ["replacement"], "older acknowledgement cannot remove a newer cue");
    const presented = client.getState();
    client.acknowledgePodMotion(presented);
    assert.equal(client.getState().podStarts, undefined);
    emit(4, { ...makeEntity("historical"), node_name: "worker-1" }, false);
    assert.equal(client.getState().podStarts, undefined);

    socket.emitMessage(snapshot(5));
    emit(6, { ...pod, terminating: true });
    assert.deepEqual(client.getState().podEnds, [pod.uid]);
    socket.emitMessage(snapshot(7));
    assert.equal(client.getState().podEnds, undefined, "fresh snapshots clear old cues");
    emit(8, { ...pod, terminating: true });
    assert.deepEqual(client.getState().podEnds, [pod.uid]);
    socket.emitClose();
    assert.equal(client.getState().podEnds, undefined, "disconnect does not leave old cues for replay");
  } finally {
    client.close();
  }
});

test("unpresented lifecycle cues keep the latest state per UID and stay within one batch", () => {
  const socket = new MockWebSocket("ws://clusterium.local/api/v1/stream");
  const client = new ClusterClient({ baseUrl: "http://clusterium.local", webSocketFactory: () => socket });
  client.start();
  try {
    socket.open();
    socket.emitMessage({ type: "snapshot", snapshot: {
      epoch: "roll", sequence: 0, entities: [], edges: [], flows: [], agents: [],
    } });
    const pod = (uid: string) => ({ ...makeEntity(uid), node_name: "worker-1" });
    const upsert = (entity: Entity, sequence: number) => ({
      epoch: "roll", sequence, id: entity.uid, type: "entity_upsert", entity,
    });
    socket.emitMessage({ type: "deltas", live: true, deltas: Array.from({ length: 500 },
      (_, i) => upsert(pod("pod-" + i), i + 1),
    ) });
    assert.equal(client.getState().podStarts?.length, 500);
    const oldState = client.getState();
    socket.emitMessage({ type: "deltas", live: true, deltas: [
      upsert({ ...pod("pod-499"), terminating: true }, 501),
      upsert(pod("replacement"), 502),
    ] });
    const latest = client.getState();
    assert.equal(latest.podStarts?.length, 499);
    assert.equal(latest.podStarts?.includes("pod-0"), false, "the oldest cue is dropped");
    assert.equal(latest.podStarts?.includes("pod-499"), false, "a terminal cue supersedes unpresented construction");
    assert.deepEqual(latest.podEnds, ["pod-499"]);
    client.acknowledgePodMotion(oldState);
    assert.deepEqual(client.getState().podStarts, ["replacement"]);
    assert.deepEqual(client.getState().podEnds, ["pod-499"]);
  } finally {
    client.close();
  }
});
