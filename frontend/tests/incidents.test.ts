import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { IncidentList } from "../src/IncidentList";
import { collectIncidents, incidentFreshness, incidentTarget, isDiscoveryReady } from "../src/incidents";
import { ClusterStore, type Entity } from "../src/live";

const entity = (uid: string, extra: Partial<Entity> = {}): Entity => ({ uid, name: uid, kind: "Pod", namespace: "demo", phase: "Running", host_network: false, terminating: false, created: "2026-12-14T00:00:00Z", ...extra });

test("current incident classification excludes normal lifecycle and unknown readiness", () => {
  const items = collectIncidents([
    entity("pending", { phase: "Pending" }), entity("failure", { pod_failure: "OOMKilled" }),
    entity("node", { kind: "Node", ready: false }), entity("workload", { kind: "Workload", resource_kind: "Deployment", ready: false, replicas: 1, desired: 2 }),
    entity("complete", { phase: "Succeeded", pod_failure: "ContainerError" }), entity("terminating", { terminating: true, pod_failure: "CrashLoopBackOff" }),
    entity("unknown", { kind: "Node" }), entity("job", { kind: "Workload", resource_kind: "Job", ready: false, replicas: 0, desired: 1 }),
    entity("old-rs", { kind: "Workload", resource_kind: "ReplicaSet", ready: false, replicas: 0, desired: 1 }),
    entity("unproven", { kind: "Workload", resource_kind: "Deployment", ready: false, desired: 1 }),
  ]);
  assert.deepEqual(items.map(item => [item.entity.uid, item.severity]), [["failure", "error"], ["node", "error"], ["pending", "warning"], ["workload", "warning"]]);
  assert.equal(incidentTarget(items[2].entity), "inventory");
  assert.equal(incidentTarget(items[0].entity), "topology");
});

test("recovery from a sequenced WebSocket upsert clears an observed condition", () => {
  const store = new ClusterStore();
  assert.equal(store.applyStreamFrame({ type: "snapshot", snapshot: { epoch: "incident-test", sequence: 1, entities: [entity("api", { pod_failure: "CrashLoopBackOff" })], edges: [], flows: [], agents: [] } }, "live"), "snapshot");
  assert.equal(collectIncidents(store.getSnapshot()!.entities).length, 1);
  store.applyStreamFrame({ type: "deltas", live: true, deltas: [{ type: "entity_upsert", id: "api", epoch: "incident-test", sequence: 2, entity: entity("api", { ready: true }) }] }, "live");
  assert.equal(collectIncidents(store.getSnapshot()!.entities).length, 0);
});

test("readiness and transport both required for current incident results", () => {
  assert.equal(isDiscoveryReady({ ready: true }), true);
  for (const payload of [{ ready: false }, { ready: "true" }, null, {}]) assert.equal(isDiscoveryReady(payload), false);
  assert.equal(incidentFreshness(false, true, "live", false), "stale");
  assert.equal(incidentFreshness(false, true, "offline", true), "stale");
  assert.equal(incidentFreshness(false, true, "live", true), "current");
  assert.equal(incidentFreshness(false, false, "connecting", false), "waiting");
});

test("view distinguishes no incidents, sample, missing and stale observations", () => {
  const view = (freshness: Parameters<typeof IncidentList>[0]["freshness"]) => renderToStaticMarkup(createElement(IncidentList, { incidents: [], freshness, language: "en", page: 0, onPageChange: () => {}, onSelect: () => {} }));
  assert.match(view("current"), /No matching incidents in the current snapshot/);
  assert.match(view("sample"), /Sample only/);
  assert.match(view("waiting"), /Waiting for cluster inventory/);
  assert.match(view("stale"), /Discovery not confirmed/);
  assert.doesNotMatch(view("stale"), /No matching incidents|0 Errors/);
});

test("incident triage presents the severity controls, resource condition and locate action", () => {
  const items = collectIncidents([entity("api", { pod_failure: "CrashLoopBackOff", namespace: "production" })]);
  const markup = renderToStaticMarkup(createElement(IncidentList, { incidents: items, freshness: "current", language: "en", page: 0, onPageChange: () => {}, onSelect: () => {} }));
  assert.match(markup, /Incident Center/);
  assert.match(markup, /aria-pressed="true"/);
  assert.match(markup, /Discovery ready/);
  assert.match(markup, /Pod · production/);
  assert.match(markup, /CrashLoopBackOff/);
  assert.match(markup, /Locate/);
});
