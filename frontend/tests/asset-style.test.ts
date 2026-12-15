import test from "node:test";
import assert from "node:assert/strict";
import manifest from "../../backend/assets/manifest.json";
import { AssetLoadQueue, assetForStyle } from "../src/asset-style";
import { computeResourceMap, LayoutMemory } from "../src/city-layout";
import type { Entity } from "../src/live";

test("Simple reduces the catalog without changing placement or visibility", () => {
  const defaults = manifest.filter((item) => item.default_for_type);
  const assetIds = new Set(manifest.map((item) => item.id));
  const compact = new Set(defaults.map((item) => assetForStyle(item.id, item.component_type, "simple")));
  assert.ok(compact.size < defaults.length / 2);
  assert.ok([...compact].every((id) => assetIds.has(id)));
  for (const item of defaults) {
    assert.equal(assetForStyle(item.id, item.component_type, "detailed"), item.id);
  }
  const entities = defaults.map((item, index): Entity => ({
    uid: "pod-" + index, kind: "Pod", name: item.id, namespace: "production", node_name: "worker",
    created: "2026-01-01T00:00:00Z", host_network: false, terminating: false,
    asset: { asset_id: item.id, component_type: item.component_type, category: item.component_category ?? "fixture",
      matched_rule: "fixture", evidence: "fixture", classification_source: "asset_hint", confidence: 1 },
  }));
  const memory = new LayoutMemory();
  const positions = (style: "simple" | "detailed") =>
    computeResourceMap(entities, "pod-0", "node", memory, "pod", style).buildings
      .map((b) => [b.uid, b.islandKey, b.plotIndex, b.x, b.z]);
  assert.deepEqual(positions("simple"), positions("detailed"));
});

test("model loading bounds concurrent work and does not start queued work after disposal", async () => {
  const jobs = new AssetLoadQueue(2);
  const ran: string[] = [];
  const deferred: (() => void)[] = [];
  const add = (id: string) => jobs.add(id, () => new Promise<void>((done) => {
    ran.push(id);
    deferred.push(done);
  }));
  for (const id of ["a", "b", "c", "d"]) add(id);
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(ran, ["a", "b"]);
  deferred.shift()!();
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(ran, ["a", "b", "c"]);
  jobs.close();
  for (const done of deferred) done();
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(ran, ["a", "b", "c"]);
});

test("compact opaque geometry uses one color-baked mesh without changing bounds", async () => {
  const THREE = await import("three");
  const { compactOpaqueTemplate } = await import("../src/City");
  const scene = new THREE.Group();
  const g = new THREE.BoxGeometry(2, 1, 2);
  const a = new THREE.Mesh(g, new THREE.MeshStandardMaterial({ color: "#54A7AD" }));
  const b = new THREE.Mesh(g, new THREE.MeshStandardMaterial({ color: "#C39146" }));
  b.position.set(2, 1, 3);
  scene.add(a, b);
  const mat = new THREE.MeshStandardMaterial({ vertexColors: true });
  const geos = new Set<import("three").BufferGeometry>();
  const compact = compactOpaqueTemplate(scene, mat, geos);
  assert.equal(compact.children.length, 1);
  assert.equal(geos.size, 1);
  assert.deepEqual(new THREE.Box3().setFromObject(compact), new THREE.Box3().setFromObject(scene));
  const mesh = compact.children[0] as import("three").Mesh;
  assert.equal(mesh.material, mat);
  assert.equal(mesh.geometry.getAttribute("color").count, mesh.geometry.getAttribute("position").count);
  b.material.transparent = true;
  assert.equal(compactOpaqueTemplate(scene, mat, geos), scene);
});
