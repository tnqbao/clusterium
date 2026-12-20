import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import {
  ALLOWLISTED_ASSET_IDS,
  LayoutMemory,
  MAX_VISIBLE_LINES,
  MAX_VISIBLE_MODELS,
  classifyEdgeOrigin,
  computeCityLayout,
  defaultGroupMode,
  isRenderableEntity,
  nodeComponentHints,
  resolveAssetId,
  resolveStyledAssetId,
  scopeCityEntities,
} from "../src/city-layout";
import type { Aggregate, Edge, Entity } from "../src/live";

function makeEntity(
  uid: string,
  overrides: Partial<Entity> = {},
): Entity {
  return {
    uid,
    kind: "Pod",
    name: uid,
    namespace: "default",
    node_name: "worker-1",
    host_network: false,
    terminating: false,
    created: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

function makeEdge(
  id: string,
  from: string,
  to: string,
  overrides: Partial<Edge> = {},
): Edge {
  return {
    id,
    from,
    to,
    type: "CONNECTS_TO",
    origin: "observed",
    evidence: "ebpf",
    confidence: 0.95,
    ...overrides,
  };
}

test("namespace filter keeps only its Pods and their real nodes, independently of grouping", () => {
  const node = makeEntity("node-uid", { kind: "Node", name: "master", namespace: undefined, control_plane: true });
  const otherNode = makeEntity("other-node", { kind: "Node", name: "worker-2", namespace: undefined });
  const pod = makeEntity("db-0", { namespace: "production", node_name: "master" });
  const pending = makeEntity("pending", { namespace: "production", node_name: undefined });
  const stateful = makeEntity("db", { kind: "StatefulSet", namespace: "production" });
  const service = makeEntity("svc", { kind: "Service", namespace: "production" });
  const other = makeEntity("other", { namespace: "dev", node_name: "worker-2" });
  const inventory = [node, otherNode, pod, pending, stateful, service, other];
  const scoped = scopeCityEntities(inventory, inventory, "production");
  assert.deepEqual(scoped.map((entity) => entity.uid), ["db-0", "pending", "node-uid"]);

  const memory = new LayoutMemory();
  const byNode = computeCityLayout(scoped, [], null, "node", memory, true);
  assert.deepEqual(byNode.islands.map((island) => island.title), ["master"]);
  assert.deepEqual(byNode.buildings.map((building) => building.uid), ["node-uid", "db-0"]);
  const byNamespace = computeCityLayout(scoped, [], null, "namespace", memory, true);
  assert.deepEqual(byNamespace.islands.map((island) => island.title), ["production"]);
  assert.deepEqual(byNamespace.buildings.map((building) => building.uid).sort(), ["db-0", "pending"]);
  assert.deepEqual(scopeCityEntities(inventory, inventory, "missing"), []);
  assert.deepEqual(scopeCityEntities([pod], inventory, "", true).map((entity) => entity.uid), ["db-0", "node-uid"]);
});

test("node infrastructure is role information, not guessed Pods or health", () => {
  const master = makeEntity("master-uid", { kind: "Node", name: "master", control_plane: true });
  const worker = makeEntity("worker-uid", { kind: "Node", name: "worker-1" });
  const etcd = makeEntity("etcd-uid", { name: "etcd-master", namespace: "kube-system", node_name: "master" });
  const proxy = makeEntity("proxy-uid", { name: "kube-proxy-abcd", namespace: "kube-system", node_name: "worker-1" });
  assert.deepEqual(nodeComponentHints(master, [etcd, proxy]), [
    { name: "kubelet", evidence: "role" },
    { name: "kube-proxy", evidence: "unverified" },
    { name: "kube-apiserver", evidence: "role" },
    { name: "etcd", evidence: "observed-pod" },
  ]);
  assert.deepEqual(nodeComponentHints(worker, [etcd, proxy]), [
    { name: "kubelet", evidence: "role" }, { name: "kube-proxy", evidence: "observed-pod" },
  ]);
  assert.equal(nodeComponentHints(master, [proxy]).at(-1)?.evidence, "unverified");
  assert.deepEqual(nodeComponentHints(etcd, [etcd]), []);
});

test("ALLOWLISTED_ASSET_IDS matches assets/manifest.json exactly", () => {
  const manifestPath = fileURLToPath(
    new URL("../../backend/assets/manifest.json", import.meta.url),
  );
  const manifest = JSON.parse(readFileSync(manifestPath, "utf8")) as Array<{
    id: string;
    file: string;
  }>;

  const manifestIds = new Set(manifest.map((entry) => entry.id));
  assert.equal(manifestIds.size, manifest.length, "manifest has duplicate IDs");
  assert.equal(ALLOWLISTED_ASSET_IDS.size, manifestIds.size);

  for (const id of manifestIds) {
    assert.equal(
      ALLOWLISTED_ASSET_IDS.has(id),
      true,
      `Missing manifest asset id in allowlist: ${id}`,
    );
  }
  for (const id of ALLOWLISTED_ASSET_IDS) {
    assert.equal(
      manifestIds.has(id),
      true,
      `Extra allowlisted asset id not in manifest: ${id}`,
    );
  }
});

test("system Pods use stable architectural landmarks without overriding explicit or specialized models", () => {
  const generic = {
    asset_id: "application", category: "application", matched_rule: "default", evidence: "default",
    classification_source: "rule", confidence: 1,
  };
  const fixtures = [
    ["argocd", "argocd-application-controller-0", "application-campus"],
    ["argocd", "argocd-applicationset-controller-75fcc-6kl2p", "application-lowrise"],
    ["argocd", "argocd-server-988f-kqm5z", "application-urban-tower"],
    ["argocd", "argocd-repo-server-75fcc-6kl2p", "application-industrial"],
    ["keda", "keda-operator-6f5fbc-hdc4p", "background-worker"],
    ["keda", "keda-operator-metrics-apiserver-6f5fbc-hdc4p", "application-tower"],
    ["kube-system", "karpenter-provider-proxmox-6f5fbc-hdc4p", "application-campus"],
    ["kube-system", "local-path-provisioner-86866d-6kl2p", "application-industrial"],
    ["clusterium", "clusterium-agent-9v99d", "application-compact"],
  ] as const;
  for (const [namespace, name, expected] of fixtures) {
    const pod = makeEntity("old-uid", { namespace, name, asset: generic });
    assert.equal(resolveAssetId(pod), expected);
    assert.equal(resolveAssetId({ ...pod, uid: "new-uid" }), expected);
    assert.equal(ALLOWLISTED_ASSET_IDS.has(expected), true);
    assert.equal(resolveAssetId({ ...pod, namespace: "workload" }), "application-urban-small");
    assert.equal(resolveAssetId({ ...pod, asset: { ...generic, classification_source: "override" } }), "application");
    assert.equal(resolveAssetId({ ...pod, asset: { ...generic, asset_id: "redis" } }), "redis");
  }
  assert.equal(resolveAssetId(makeEntity("pod", {
    namespace: "argocd", name: "argocd-proxy-server-7fc8-96dn5", asset: generic,
  })), "application-urban-small");
});

test("resolveAssetId rejects hostile or non-allowlisted IDs and falls back safely", () => {
  const hostileIds = [
    "../../etc/passwd",
    "<script>alert(1)</script>",
    "application.glb",
    "javascript:alert(1)",
    "../control-plane",
    "application\u0000",
    "not-in-manifest",
    "",
    "   ",
  ];

  for (const hostile of hostileIds) {
    const pod = makeEntity("pod-1", {
      kind: "Pod",
      asset: {
        asset_id: hostile,
        category: "app",
        matched_rule: "test",
        evidence: "test",
        classification_source: "test",
        confidence: 1,
      },
    });
    const resolved = resolveAssetId(pod);
    assert.equal(resolved, "application");
    assert.equal(ALLOWLISTED_ASSET_IDS.has(resolved), true);
  }

  // Kind-specific fallbacks when asset_id is hostile
  assert.equal(
    resolveAssetId(
      makeEntity("cp-node", {
        kind: "Node",
        name: "kind-control-plane",
        asset: {
          asset_id: "../evil",
          category: "node",
          matched_rule: "test",
          evidence: "test",
          classification_source: "test",
          confidence: 1,
        },
      }),
    ),
    "application",
  );
  assert.equal(
    resolveAssetId(
      makeEntity("worker-node", {
        kind: "Node",
        name: "worker-1",
      }),
    ),
    "application",
  );
  assert.equal(
    resolveAssetId(makeEntity("ing-1", { kind: "Ingress" })),
    "ingress-dispatch-center",
  );
  assert.equal(
    resolveAssetId(
      makeEntity("svc-lb", { kind: "Service", service_type: "LoadBalancer" }),
    ),
    "external-lb-terminal",
  );
  assert.equal(
    resolveAssetId(
      makeEntity("svc-ext", { kind: "Service", service_type: "ExternalName" }),
    ),
    "external-system",
  );
  assert.equal(
    resolveAssetId(
      makeEntity("svc-cluster", { kind: "Service", service_type: "ClusterIP" }),
    ),
    "kube-proxy-switchyard",
  );
  assert.equal(
    resolveAssetId(makeEntity("job-1", { kind: "CronJob" })),
    "background-worker",
  );

  // Valid allowlisted ID (even with surrounding whitespace) is honored
  assert.equal(
    resolveAssetId(
      makeEntity("redis-pod", {
        kind: "Pod",
        asset: {
          asset_id: "  redis  ",
          category: "cache",
          matched_rule: "name",
          evidence: "name",
          classification_source: "rule",
          confidence: 0.9,
        },
      }),
    ),
    "redis",
  );

  // computeCityLayout never emits a non-allowlisted assetId
  const memory = new LayoutMemory();
  const layout = computeCityLayout(
    [
      makeEntity("hostile-pod", {
        asset: {
          asset_id: "../../malicious.glb",
          category: "app",
          matched_rule: "test",
          evidence: "test",
          classification_source: "test",
          confidence: 1,
        },
      }),
    ],
    [],
    null,
    "node",
    memory,
  );
  assert.equal(layout.buildings.length, 1);
  assert.equal(layout.buildings[0].assetId, "application");
  assert.equal(ALLOWLISTED_ASSET_IDS.has(layout.buildings[0].assetId), true);
});

test("layout map stays stable under selection changes and entity updates", () => {
  const memory = new LayoutMemory();
  const baseEntities: Entity[] = [
    makeEntity("node-1", { kind: "Node", name: "node-1", node_name: undefined }),
    makeEntity("node-2", { kind: "Node", name: "node-2", node_name: undefined }),
    makeEntity("pod-a", { node_name: "node-1" }),
    makeEntity("pod-b", { node_name: "node-1" }),
    makeEntity("pod-c", { node_name: "node-2" }),
  ];

  assert.equal(defaultGroupMode(baseEntities), "node");

  const first = computeCityLayout(baseEntities, [], null, "node", memory);
  const firstPos = new Map(
    first.buildings.map((b) => [
      b.uid,
      { x: b.x, z: b.z, plotIndex: b.plotIndex, islandKey: b.islandKey },
    ]),
  );

  // Selection changes must not move any building or island
  for (const selected of ["pod-a", "pod-c", "node-2", null]) {
    const res = computeCityLayout(baseEntities, [], selected, "node", memory);
    for (const b of res.buildings) {
      assert.deepEqual(
        { x: b.x, z: b.z, plotIndex: b.plotIndex, islandKey: b.islandKey },
        firstPos.get(b.uid),
      );
    }
    assert.deepEqual(
      res.islands.map((i) => ({ key: i.key, cx: i.cx, cz: i.cz })),
      first.islands.map((i) => ({ key: i.key, cx: i.cx, cz: i.cz })),
    );
  }

  // Updating entity state and adding/removing a sibling preserves surviving plots and island coords
  const updatedEntities: Entity[] = [
    makeEntity("node-1", { kind: "Node", name: "node-1", node_name: undefined }),
    makeEntity("node-2", { kind: "Node", name: "node-2", node_name: undefined }),
    makeEntity("pod-a", { node_name: "node-1", terminating: true }),
    // pod-b removed, pod-d added on node-1
    makeEntity("pod-d", { node_name: "node-1" }),
    makeEntity("pod-c", { node_name: "node-2" }),
  ];
  const updated = computeCityLayout(updatedEntities, [], "pod-a", "node", memory);
  for (const uid of ["node-1", "node-2", "pod-a", "pod-c"]) {
    const prev = firstPos.get(uid)!;
    const curr = updated.buildingByUid.get(uid)!;
    assert.equal(curr.islandKey, prev.islandKey);
    assert.equal(curr.plotIndex, prev.plotIndex);
    assert.equal(curr.x, prev.x);
    assert.equal(curr.z, prev.z);
  }

  assert.equal(memory.resetIfModeChanged("namespace"), true);
  assert.equal(memory.islandCoords.size, 0);
  assert.equal(memory.islandPlots.size, 0);
});

test("stale plot entries are bounded and slots are reused under entity churn", () => {
  const memory = new LayoutMemory();
  const waveSize = 20;

  for (let wave = 0; wave < 10; wave++) {
    const entities: Entity[] = [
      makeEntity("node-1", { kind: "Node", name: "node-1", node_name: undefined }),
    ];
    for (let i = 0; i < waveSize; i++) {
      entities.push(
        makeEntity(`pod-w${wave}-${i}`, {
          name: `pod-${i}`,
          node_name: "node-1",
        }),
      );
    }

    const result = computeCityLayout(entities, [], null, "node", memory);
    const plotMap = memory.islandPlots.get("node:node-1");
    assert.ok(plotMap);
    // Only the active 21 entities (1 node + 20 pods) remain in plotMap
    assert.equal(plotMap.size, waveSize + 1);
    assert.equal(result.buildings.length, waveSize + 1);

    for (const b of result.buildings) {
      assert.ok(
        b.plotIndex < waveSize + 1,
        `Expected reused bounded plotIndex < ${waveSize + 1}, got ${b.plotIndex}`,
      );
    }
  }
});

test("filters endpoints and enforces model and edge caps with selected UID priority", () => {
  const epSlice = makeEntity("es-1", {
    kind: "EndpointSlice",
    resource_kind: "EndpointSlice",
  });
  const nsEntity = makeEntity("ns-1", {
    kind: "Namespace",
    resource_kind: "Namespace",
  });
  assert.equal(isRenderableEntity(epSlice, null), false);
  assert.equal(isRenderableEntity(nsEntity, null), false);
  assert.equal(isRenderableEntity(epSlice, "es-1"), true);

  const totalPods = MAX_VISIBLE_MODELS + 25;
  const entities: Entity[] = [epSlice, nsEntity];
  for (let i = 0; i < totalPods; i++) {
    entities.push(
      makeEntity(`pod-${String(i).padStart(3, "0")}`, {
        node_name: "worker-1",
      }),
    );
  }

  // Without selection: EndpointSlice/Namespace are excluded, pods capped at MAX_VISIBLE_MODELS
  const memory = new LayoutMemory();
  const uncappedCheck = computeCityLayout(entities, [], null, "node", memory);
  assert.equal(uncappedCheck.totalEligibleModels, totalPods);
  assert.equal(uncappedCheck.modelsCapped, true);
  assert.equal(uncappedCheck.buildings.length, MAX_VISIBLE_MODELS);
  assert.equal(uncappedCheck.buildingByUid.has("es-1"), false);
  assert.equal(uncappedCheck.buildingByUid.has("pod-144"), false);

  // Selecting a normally-filtered or capped-out UID prioritizes it into the visible set
  const selectedPod = `pod-${String(totalPods - 1).padStart(3, "0")}`;
  const withSelectedPod = computeCityLayout(
    entities,
    [],
    selectedPod,
    "node",
    memory,
  );
  assert.equal(withSelectedPod.buildings.length, MAX_VISIBLE_MODELS);
  assert.equal(withSelectedPod.buildingByUid.has(selectedPod), true);

  const withSelectedEndpointSlice = computeCityLayout(
    entities,
    [],
    "es-1",
    "namespace",
    memory,
  );
  assert.equal(withSelectedEndpointSlice.totalEligibleModels, totalPods + 1);
  assert.equal(withSelectedEndpointSlice.buildingByUid.has("es-1"), true);

  // Edge filtering & cap with selected UID priority
  const smallEntities: Entity[] = [];
  for (let i = 0; i < 30; i++) {
    smallEntities.push(makeEntity(`svc-${i}`, { kind: "Service" }));
  }

  const edges: Edge[] = [
    // Self-loop and edge to invisible/filtered endpoint must be dropped
    makeEdge("self-loop", "svc-0", "svc-0"),
    makeEdge("to-hidden-ep", "svc-0", "es-1"),
  ];

  // Create 210 valid edges (> MAX_VISIBLE_LINES = 180)
  let edgeIdx = 0;
  for (let i = 0; i < 29 && edgeIdx < 210; i++) {
    for (let j = i + 1; j < 30 && edgeIdx < 210; j++) {
      const isLowPrioSelected = edgeIdx === 209;
      edges.push(
        makeEdge(
          isLowPrioSelected ? "low-prio-incident" : `obs-${edgeIdx}`,
          `svc-${i}`,
          `svc-${j}`,
          isLowPrioSelected
            ? { origin: "declared", type: "CUSTOM", confidence: 0.1 }
            : { origin: "observed", confidence: 0.9 },
        ),
      );
      edgeIdx++;
    }
  }

  const lastEdge = edges[edges.length - 1];
  assert.equal(lastEdge.id, "low-prio-incident");

  const edgeMem = new LayoutMemory();
  const cappedEdgesNoSelect = computeCityLayout(
    smallEntities,
    edges,
    null,
    "namespace",
    edgeMem,
  );
  assert.equal(cappedEdgesNoSelect.totalEligibleLines, 210);
  assert.equal(cappedEdgesNoSelect.linesCapped, true);
  assert.equal(cappedEdgesNoSelect.links.length, MAX_VISIBLE_LINES);
  assert.equal(
    cappedEdgesNoSelect.links.some((l) => l.id === "self-loop"),
    false,
  );
  assert.equal(
    cappedEdgesNoSelect.links.some((l) => l.id === "to-hidden-ep"),
    false,
  );
  assert.equal(
    cappedEdgesNoSelect.links.some((l) => l.id === "low-prio-incident"),
    false,
  );

  // Selecting either endpoint of the low-priority declared edge prioritizes it into links
  const cappedEdgesWithSelect = computeCityLayout(
    smallEntities,
    edges,
    lastEdge.to,
    "namespace",
    edgeMem,
  );
  assert.equal(cappedEdgesWithSelect.links.length, MAX_VISIBLE_LINES);
  const prioritized = cappedEdgesWithSelect.links.find(
    (l) => l.id === "low-prio-incident",
  );
  assert.ok(prioritized);
  assert.equal(prioritized.highlighted, true);
  assert.equal(prioritized.tier, "declared");
});

test("differentiates link evidence tiers, counts, priority, and parallel offsets", () => {
  assert.equal(classifyEdgeOrigin(makeEdge("1", "a", "b", { origin: "observed" })), "observed");
  assert.equal(classifyEdgeOrigin(makeEdge("2", "a", "b", { origin: "  eBPF " })), "observed");
  assert.equal(classifyEdgeOrigin(makeEdge("3", "a", "b", { origin: "inferred" })), "inferred");
  assert.equal(classifyEdgeOrigin(makeEdge("4", "a", "b", { origin: "derived" })), "inferred");
  assert.equal(classifyEdgeOrigin(makeEdge("5", "a", "b", { origin: "declared" })), "declared");
  assert.equal(classifyEdgeOrigin(makeEdge("6", "a", "b", { origin: "" })), "declared");

  const entities = [
    makeEntity("pod-a"),
    makeEntity("pod-b"),
    makeEntity("svc-c", { kind: "Service" }),
  ];

  const edges = [
    makeEdge("e-declared", "pod-a", "pod-b", { origin: "declared", type: "ROUTES_TO", confidence: 1 }),
    makeEdge("e-inferred", "pod-a", "pod-b", { origin: "inferred", type: "CONNECTS_TO", confidence: 0.7 }),
    makeEdge("e-observed", "pod-a", "pod-b", { origin: "ebpf", type: "CONNECTS_TO", confidence: 0.5 }),
    makeEdge("e-other", "pod-b", "svc-c", { origin: "declared", type: "OWNED_BY", confidence: 0.8 }),
  ];

  const memory = new LayoutMemory();
  const res = computeCityLayout(entities, edges, "pod-a", "namespace", memory);

  assert.deepEqual(res.tierCounts, {
    observed: 1,
    inferred: 1,
    declared: 2,
  });

  // Sorted by tier priority: observed -> inferred -> declared (incident first) -> declared (non-incident)
  assert.deepEqual(
    res.links.map((l) => l.id),
    ["e-observed", "e-inferred", "e-declared", "e-other"],
  );
  assert.deepEqual(
    res.links.map((l) => l.tier),
    ["observed", "inferred", "declared", "declared"],
  );
  assert.deepEqual(
    res.links.map((l) => l.highlighted),
    [true, true, true, false],
  );

  // Parallel links between the same pair (pod-a, pod-b) get distinct lateral offsets
  const pairOffsets = res.links.slice(0, 3).map((l) => l.lateralOffset);
  assert.equal(pairOffsets[0], 0);
  assert.equal(new Set(pairOffsets).size, 3);
  assert.equal(res.links[3].lateralOffset, 0);
});

test("physical islands use only Node names and scheduled Pod placement", () => {
  const node = makeEntity("n1", { kind: "Node", name: "worker-1" });
  const workload = makeEntity("deploy", { kind: "Deployment", node_name: undefined });
  const pod = makeEntity("p1", { owner_uid: workload.uid });
  const pending = makeEntity("p2", { owner_uid: workload.uid, node_name: undefined });
  const service = makeEntity("svc", { kind: "Service", endpoints: [{ ip: "10.0.0.1", target_uid: pod.uid, node_name: "worker-1" }] });
  const memory = new LayoutMemory();
  const entities = [node, workload, pod, pending, service];
  assert.equal(defaultGroupMode([service, pending]), "namespace");
  for (const selected of [null, pending.uid, workload.uid, service.uid]) {
    const result = computeCityLayout(entities, [], selected, "node", memory);
    assert.equal(result.totalEligibleModels, 2);
    assert.deepEqual(result.buildings.map((b) => b.uid).sort(), ["n1", "p1"]);
    assert.deepEqual(result.islands.map((island) => island.key), ["node:worker-1"]);
  }
  const namespaced = computeCityLayout(entities, [], pending.uid, "namespace", memory);
  for (const uid of [workload.uid, pending.uid, service.uid]) {
    assert.equal(namespaced.buildingByUid.get(uid)?.islandKey, "ns:default");
  }
});

test("a surviving building keeps its coordinates when one sibling joins and leaves", () => {
  const memory = new LayoutMemory();
  const first = makeEntity("first");
  const second = makeEntity("second");
  const at = (entities: Entity[]) => {
    const building = computeCityLayout(entities, [], null, "node", memory).buildingByUid.get(first.uid)!;
    return [building.x, building.z];
  };
  const before = at([first]);
  assert.deepEqual(at([first, second]), before);
  assert.deepEqual(at([first]), before);
});

test("only positive Node label evidence picks the control-plane landmark", () => {
  assert.equal(resolveAssetId(makeEntity("role", {kind:"Node", name:"known", control_plane:true})), "control-plane-dome");
  assert.equal(resolveAssetId(makeEntity("unverified", {kind:"Node", name:"master-like", control_plane:false})), "application");
  assert.equal(resolveAssetId(makeEntity("non-node", {kind:"Pod", control_plane:true})), "application");
});

test("an observed Service uses a virtual island and does not displace its visible caller", () => {
  const nodes = Array.from({length: 100}, (_, i) => makeEntity(`node-${i}`, {kind:"Node", node_name:undefined}));
  const pods = Array.from({length: 25}, (_, i) => makeEntity(`pod-${String(i).padStart(2, "0")}`, {node_name:"node-1"}));
  const service = makeEntity("target", {kind:"Service", node_name:undefined});
  const unobserved = makeEntity("declared", {kind:"Service", node_name:undefined});
  const edges = [
    makeEdge("a", "pod-19", service.uid, {type:"OBSERVED_NETWORK_FLOW"}),
    makeEdge("b", "pod-19", unobserved.uid, {type:"OBSERVED_NETWORK_FLOW", origin:"inferred"}),
  ];
  const records = [...nodes, ...pods, service, unobserved];
  const layout = computeCityLayout(records, edges, null, "node", new LayoutMemory(), true);
  assert.equal(layout.buildings.length, MAX_VISIBLE_MODELS);
  assert.equal(layout.buildingByUid.get(service.uid)?.islandKey, "virtual:services");
  assert.equal(layout.buildingByUid.get("pod-19")?.islandKey, "node:node-1");
  assert.equal(layout.buildingByUid.has(unobserved.uid), false);
  const namespaced = computeCityLayout([pods[19], service, unobserved], edges, null, "namespace", new LayoutMemory(), true);
  assert.equal(namespaced.buildingByUid.get(service.uid)?.islandKey, "ns:default");
});

test("a measured flow admits its actual Service before the derived edge", () => {
  const pods = [makeEntity("caller")];
  const services = Array.from({length: 13}, (_, i) => makeEntity("service-" + i, {kind:"Service"}));
  const flows = services.map((service, i): Aggregate => ({
    key: "flow-" + i, from:"caller", to:service.uid, level:"pod", evidence:"service-vip", confidence:1,
    flow:{src_ip:"10.0.0.1",dst_ip:"10.0.0.2",protocol:"TCP",direction:"egress",node:"worker-1",
      src_port:1,dst_port:2,bytes:64,packets:1,observed:"2026-12-14T00:00:00Z"},
  }));
  const memory = new LayoutMemory();
  const absent = computeCityLayout([...pods,...services], [], null, "node", memory, true);
  assert.equal(absent.buildings.length, 1);
  const present = computeCityLayout([...pods,...services], [], null, "node", memory, true, flows);
  assert.equal(present.buildingByUid.get("service-0")?.islandKey, "virtual:services");
  assert.equal(present.buildings.length, 13);
  assert.equal(present.totalEligibleModels, 14);
  assert.equal(present.modelsCapped, true);
});

test("only the system kube-dns Service shares CoreDNS architecture", () => {
  assert.equal(resolveAssetId(makeEntity("dns", { kind: "Service", name: "kube-dns", namespace: "kube-system" })), "coredns-directory");
  assert.equal(resolveAssetId(makeEntity("same-name", { kind: "Service", name: "kube-dns", namespace: "production" })), "kube-proxy-switchyard");
});

test("small maps use compact island spacing without sacrificing clearance as islands grow", () => {
  const memory = new LayoutMemory();
  const small = [
    makeEntity("pod-a", { node_name: "node-a" }),
    makeEntity("pod-b", { node_name: "node-b" }),
    makeEntity("pod-c", { node_name: "node-b" }),
    makeEntity("pod-d", { node_name: "node-b" }),
  ];
  const first = computeCityLayout(small, [], null, "node", memory);
  const [left, right] = first.islands;
  assert.ok(right.cx - left.cx < 64, "a two-node map should not default to wide spacing");
  assert.ok(right.xMin - left.xMax >= 16, "leave room between island shores");

  const extra = Array.from({ length: 72 }, (_, i) =>
    makeEntity(`extra-${i}`, { node_name: i % 2 ? "node-a" : "node-b" }),
  );
  const expanded = computeCityLayout([...small, ...extra], [], null, "node", memory);
  assert.ok(expanded.islands[1].xMin - expanded.islands[0].xMax >= 16);
  const entry = expanded.buildingByUid.get("pod-b");
  const selected = computeCityLayout([...small, ...extra], [], "pod-b", "node", memory).buildingByUid.get("pod-b");
  assert.deepEqual(selected, entry, "selection should not move the building");
});

test("Pod annotation hints choose allowlisted models independently of names and map styles", () => {
  const asset = {
    asset_id: "application-urban-tower", classification_source: "asset_hint",
    category: "Application", matched_rule: "asset-hint", evidence: "fixture", confidence: 1,
  };
  const pod = makeEntity("custom-release-pod", {namespace: "custom-namespace", asset});
  for (const style of ["simple", "detailed"] as const) {
    assert.equal(resolveStyledAssetId(pod, style), asset.asset_id);
  }

  const invalid = {...pod, asset: {...asset, asset_id: "../../external.glb"}};
  assert.notEqual(resolveStyledAssetId(invalid, "simple"), invalid.asset.asset_id);
});
