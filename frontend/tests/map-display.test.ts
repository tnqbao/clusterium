import test from "node:test";
import assert from "node:assert/strict";
import { applyDisplayConfig, defaultDisplayConfig, displayConfigDraft, parseDisplayConfig } from "../src/map-display-config";
import { readyBackendAssets } from "../src/service-display";
import { computeResourceMap, LayoutMemory } from "../src/city-layout";
import type { Asset, Edge, Entity } from "../src/live";

function entity(uid: string, fields: Partial<Entity> = {}): Entity {
  return { uid, kind: "Pod", name: uid, namespace: "production", node_name: "worker",
    created: "2026-01-01T00:00:00Z", host_network: false, terminating: false, ...fields };
}

function asset(id: string, type: string): Asset {
  return { asset_id: id, component_type: type, category: type, product: id, evidence: "fixture",
    matched_rule: "fixture", classification_source: "image", confidence: .9 };
}

function edge(from: string, to: string, type = "HAS_ENDPOINT", evidence = "endpointslice.service_name"): Edge {
  return {id: from+to+type, from, to, type, origin: "declared", evidence, confidence: 1};
}

test("display JSON filters by kind, role and UID and pins overrides in either style", () => {
  const input = [
    entity("svc", { kind: "Service" }),
    entity("cache", { asset: asset("cache-express", "cache") }),
    entity("ignored", { asset: asset("database", "database") }),
    entity("generic", { asset: asset("database", "database") }),
    entity("pinned", { asset: asset("database", "database") }),
  ];
  assert.equal(applyDisplayConfig(input, defaultDisplayConfig()), input);
  const config = parseDisplayConfig(JSON.stringify({
    version: 1, hiddenKinds: ["Service"], hiddenTypes: ["cache"],
    typeAssets: { database: "database-generic" },
    objects: { ignored: { hidden: true }, pinned: { asset: "secure-vault" } },
  }));
  const visible = applyDisplayConfig(input, config);
  assert.deepEqual(visible.map((e) => [e.uid, e.asset?.asset_id]), [["generic", "database-generic"], ["pinned", "secure-vault"]]);
  assert.deepEqual(input.map((e) => e.asset?.asset_id), [undefined, "cache-express", "database", "database", "database"]);
  const simple = computeResourceMap(visible, null, "node", new LayoutMemory(), "pod", "simple");
  assert.equal(simple.buildingByUid.get("pinned")?.assetId, "secure-vault");
});

test("invalid settings cannot request remote model URLs or mutate configuration prototypes", () => {
  for (const json of [
    '{"version":2}',
    '{"version":1,"unknown":42}',
    '{"version":1,"objects":{"__proto__":{"hidden":true}}}',
    '{"version":1,"typeAssets":{"database":"https://host.invalid/model.glb"}}',
    '{"version":1,"hiddenTypes":["misspelled"]}',
    '{"version":1,"objects":{"pod":{"hidden":"true"}}}',
  ]) assert.throws(() => parseDisplayConfig(json));
});

test("Service models require uniform ready EndpointSlice Pod targets, not selectors or names", () => {
  const p = entity("db", { asset: asset("database", "database"), ready: true });
  const q = entity("rb", { asset: asset("message-broker", "message_broker"), ready: true });
  const svc = entity("svc", { kind: "Service", service_type: "ClusterIP" });
  const lb = entity("lb", { kind: "Service", service_type: "LoadBalancer" });
  const slice = entity("slice", { kind: "EndpointSlice", endpoints: [{ip: "10.0.0.2", target_uid: "db", ready: true}] });
  let index = readyBackendAssets([svc, lb, p, q, slice], [edge("svc","slice"), edge("lb","slice")]);
  assert.equal(index.get("svc")?.asset_id, "database");
  assert.equal(index.get("svc")?.product, undefined);
  assert.equal(index.has("lb"), false);
  assert.equal(readyBackendAssets([svc, { ...p, ready: undefined }, slice], [edge("svc","slice")]).size, 0);
  assert.equal(readyBackendAssets([svc, p], [edge("svc","db","SELECTS","spec.selector")]).size, 0);
  const mixed = { ...slice, endpoints: [...(slice.endpoints ?? []), {ip: "10.0.0.3", target_uid: "rb", ready: true}] };
  assert.equal(readyBackendAssets([svc, p, q, mixed], [edge("svc","slice")]).size, 0);
  assert.equal(readyBackendAssets([svc, p, { ...slice, endpoints: [] }], [edge("svc","slice")]).size, 0);
  assert.equal(readyBackendAssets([svc, p, { ...slice, namespace: "other" }], [edge("svc","slice")]).size, 0);
});

test("opening JSON shows existing mappings without pinning product assets on unchanged Apply", () => {
  const pod = entity("uid-postgres", { name: "postgresql-0", asset: asset("database", "database") });
  const blank = defaultDisplayConfig();
  const text = displayConfigDraft(blank, [pod], "detailed");
  const visible = JSON.parse(text);
  assert.equal(visible.typeAssets.database, "database-generic");
  assert.equal(visible.objects[pod.uid].name, "production/postgresql-0");
  assert.equal(visible.objects[pod.uid].asset, "database");
  assert.ok(visible.defaultTypes.length >= 40);
  assert.deepEqual(parseDisplayConfig(text), blank);
  visible.typeAssets.database = "secure-vault";
  const typed = parseDisplayConfig(JSON.stringify(visible));
  assert.deepEqual(typed.typeAssets, { database: "secure-vault" });
  assert.deepEqual(typed.objects, {});
  visible.objects[pod.uid].asset = "cache-express";
  const changed = parseDisplayConfig(JSON.stringify(visible));
  assert.equal(changed.objects[pod.uid].asset, "cache-express");
  const older = parseDisplayConfig('{"version":1,"typeAssets":{"database":"database-generic"}}');
  assert.deepEqual(parseDisplayConfig(displayConfigDraft(older, [pod], "detailed")), older);
});

test("Simple mapping export matches the Service and node models on the map", () => {
  const dns = entity("dns", { kind: "Service", namespace: "kube-system", name: "kube-dns" });
  const lb = entity("lb", { kind: "Service", service_type: "LoadBalancer" });
  const node = entity("node", { kind: "Node", control_plane: true });
  const config = parseDisplayConfig('{"version":1,"typeAssets":{"unknown":"cache-express"}}');
  const entries = JSON.parse(displayConfigDraft(config, [dns, lb, node], "simple")).objects;
  for (const [item, kind, expected] of [
    [dns, "service", "coredns-directory"], [lb, "service", "external-lb-terminal"],
    [node, "node", "control-plane-dome"],
  ] as const) {
    const projected = applyDisplayConfig([item], config);
    const map = computeResourceMap(projected, null, "node", new LayoutMemory(), kind, "simple");
    assert.equal(map.buildingByUid.get(item.uid)?.assetId, expected);
    assert.equal(entries[item.uid].autoAsset, expected);
  }
});

test("reopening Simple preserves explicit pins and hiding a rendered Simple asset works", () => {
  const pod = entity("pg", { asset: asset("database", "database") });
  const pin = parseDisplayConfig('{"version":1,"objects":{"pg":{"asset":"database-generic"}}}');
  assert.deepEqual(parseDisplayConfig(displayConfigDraft(pin, [pod], "simple")), pin);
  const hidden = parseDisplayConfig('{"version":1,"hiddenAssets":["database-generic"]}');
  assert.equal(applyDisplayConfig([pod], hidden, "simple").length, 0);
  assert.equal(applyDisplayConfig([pod], hidden, "detailed").length, 1);
});
