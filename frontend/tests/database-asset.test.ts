import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { Box3, Mesh, Vector3 } from 'three';
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js';
import { optimizeGltfTemplate } from '../src/City';
import { forkliftCycle, MAX_WAREHOUSE_ANIMATIONS, WarehouseMotionBudget } from '../src/city-motion';

// Only image decoding is stubbed. Chromium decodes the actual image.
Object.defineProperty(globalThis, 'self', { configurable: true, value: globalThis });
Object.defineProperty(globalThis, 'createImageBitmap', {
  configurable: true, value: async () => ({ width: 62, height: 64, close() {} }),
});

test('PostgreSQL warehouse retains the footprint and two forklift motion groups', async (t) => {
  const bin = await readFile(new URL('../public/models/database.glb', import.meta.url));
  assert.equal(bin.toString('ascii', 0, 4), 'glTF');
  assert.equal(bin.readUInt32LE(4), 2);
  const json = JSON.parse(bin.subarray(20, 20 + bin.readUInt32LE(12)).toString());
  assert.equal(json.scenes.length, 1);
  assert.equal(json.animations?.length ?? 0, 0);
  assert.equal(json.images.length, 1);
  assert.equal(json.images[0].uri, undefined);
  assert.ok(json.materials.length <= 8);
  assert.ok(json.nodes.length <= 12);
  assert.ok(bin.length <= 225_000);
  const triangles = json.meshes.reduce((sum: number, m: {primitives: {indices: number}[]}) =>
    sum + m.primitives.reduce((n, p) => n + json.accessors[p.indices].count / 3, 0), 0);
  assert.ok(triangles <= 3800, triangles.toString());
  const inventory = JSON.parse(await readFile(new URL('../../backend/assets/manifest.json', import.meta.url), 'utf8'));
  const record = inventory.find((a: { id: string }) => a.id === 'database');
  assert.equal(record.bytes, bin.length);
  assert.equal(record.exported_triangles, triangles);
  assert.equal(record.exported_nodes, json.nodes.length);

  const gltf = await new GLTFLoader().parseAsync(new Uint8Array(bin).buffer, '');
  const bounds = new Box3().setFromObject(gltf.scene);
  const check = (a: Vector3, b: number[]) => a.toArray().forEach((value, i) =>
    assert.ok(Math.abs(value - b[i]) <= .001, JSON.stringify(a.toArray())));
  check(bounds.min, [-4.5, 0, -2.74]);
  check(bounds.max, [4.5, 4.14, 2.74]);

  const batched = optimizeGltfTemplate('database', gltf.scene, new Set(), new Set());
  t.diagnostic('Warehouse: ' + batched.children.length + ' batched draw groups, ' + triangles + ' triangles.');
  assert.ok(batched.children.length <= 14, batched.children.length.toString());
  const rigid = batched.children.filter(m => m.userData.motion === 'lift');
  const forks = batched.children.filter(m => m.userData.motion === 'fork');
  assert.ok(rigid.length >= 1);
  assert.equal(forks.length, 1);
  const fork = forks[0] as Mesh;
  fork.geometry.computeBoundingBox();
  const full = forkliftCycle(3.4);
  assert.ok(fork.geometry.boundingBox!.max.z + full.travel < 2.74, 'fork lift cycle stays inside the loading apron');
});

test('a city with many warehouses runs at most four visible forklift cycles', () => {
  const budget = new WarehouseMotionBudget<number>();
  budget.beginFrame();
  for (let id = 0; id < 120; id++) {
    const elapsed = budget.admit(id, 12);
    assert.equal(elapsed, id < MAX_WAREHOUSE_ANIMATIONS ? 0 : undefined);
  }
  assert.equal(budget.finishFrame(() => assert.fail('nothing should park on the first frame')), 4);

  const parked: number[] = [];
  budget.beginFrame();
  assert.equal(budget.admit(0, 13), 1);
  assert.equal(budget.admit(73, 13), 0);
  assert.equal(budget.finishFrame(id => parked.push(id)), 2);
  assert.deepEqual(parked, [1, 2, 3]);
});
