import assert from "node:assert/strict";
import test from "node:test";
import { computeResourceMap, LayoutMemory, MAX_VISIBLE_MODELS, podAlert } from "../src/city-layout";
import { ClusterStore, normalizeSnapshot, type Entity } from "../src/live";

const pod = (uid: string, extra: Partial<Entity> = {}): Entity => ({
  uid, name: uid, kind: "Pod", namespace: "prod", node_name: "alpha", phase: "Running",
  host_network: false, terminating: false, created: "2026-12-14T00:00:00Z", ...extra,
});

test("Pod alerts distinguish current failures from pending, readiness and history", () => {
  for (const pod_failure of ["CrashLoopBackOff", "OOMKilled", "ContainerError"] as const) {
    assert.equal(podAlert(pod("app", { pod_failure })), "crash");
    assert.equal(podAlert(pod("app", { pod_failure, phase: "Pending" })), "crash");
    assert.equal(podAlert(pod("app", { pod_failure, terminating: true })), undefined);
    assert.equal(podAlert(pod("app", { pod_failure, phase: "Succeeded" })), undefined);
  }
  assert.equal(podAlert(pod("app", { phase: "Failed" })), "crash");
  assert.equal(podAlert(pod("app", { phase: "Pending" })), "pending");
  assert.equal(podAlert(pod("app", { phase: "Pending", kind: "Service" })), undefined);
  assert.equal(podAlert(pod("app", {
    ready: false, containers: [{ name: "app", state: "running", restarts: 8, ready: false, cgroup_id: 0, id: "", image: "" }],
  })), undefined);
});

test("Pod failures are validated and clear on the first healthy upsert", () => {
  const snapshot = {
    epoch: "alerts", sequence: 1, entities: [pod("api", { pod_failure: "CrashLoopBackOff" })],
    flows: [], agents: [], edges: [],
  };
  const parsed = normalizeSnapshot(snapshot);
  assert(parsed);
  assert.equal(normalizeSnapshot({ ...snapshot, entities: [{ ...pod("api"), pod_failure: "custom text" }] }), null);
  const store = new ClusterStore();
  store.replaceSnapshot(parsed);
  assert.equal(podAlert(store.getSnapshot()!.entities[0]), "crash");
  store.applyDeltas([{ type: "entity_upsert", id: "api", epoch: "alerts", sequence: 2, entity: pod("api") }], true);
  assert.equal(podAlert(store.getSnapshot()!.entities[0]), undefined);
});

test("unscheduled Pending has no lot; assignment places it without changing the existing island", () => {
  const memory = new LayoutMemory();
  const real = pod("a");
  const pending = pod("b", { node_name: undefined, phase: "Pending" });
  const unscheduled = computeResourceMap([real, pending], null, "node", memory);
  assert.equal(unscheduled.buildingByUid.has("b"), false);
  assert.equal(podAlert(pending), "pending");
  assert.deepEqual(unscheduled.islands.map(i => i.key), ["node:alpha"]);
  const scheduled = computeResourceMap([real, pod("b")], null, "node", memory);
  assert.deepEqual(scheduled.islands.map(i => i.key), ["node:alpha"]);
  assert.equal(scheduled.buildingByUid.get("b")?.islandKey, "node:alpha");
  assert.equal(computeResourceMap([pending], null, "namespace", memory).buildings.length, 0);
  const failed = pod("c", {node_name: undefined, pod_failure: "OOMKilled"});
  assert.equal(computeResourceMap([failed], null, "node", memory).buildings[0].islandKey, "virtual:unscheduled");
});

test("an alert outranks ordinary Pods under the render cap, not the selected Pod", () => {
  const many = Array.from({ length: MAX_VISIBLE_MODELS + 2 }, (_, i) => pod("a" + i));
  many.push(pod("z-pending", { phase: "Pending" }), pod("z-crash", { pod_failure: "OOMKilled" }), pod("z-selected"));
  const layout = computeResourceMap(many, "z-selected", "node", new LayoutMemory());
  assert.equal(layout.buildings.length, MAX_VISIBLE_MODELS);
  for (const id of ["z-pending", "z-crash", "z-selected"]) assert(layout.buildingByUid.has(id));
});
