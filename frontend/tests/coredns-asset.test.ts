import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { Box3 } from 'three';
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js';
import { optimizeGltfTemplate } from '../src/City';

test('CoreDNS remains a static, batched station within the established map footprint', async () => {
  const bin = await readFile(new URL('../public/models/coredns-directory.glb', import.meta.url));
  assert.equal(bin.toString('ascii', 0, 4), 'glTF');
  assert.equal(bin.readUInt32LE(4), 2);
  const json = JSON.parse(bin.subarray(20, 20 + bin.readUInt32LE(12)).toString());
  assert.equal(json.scenes.length, 1);
  assert.equal(json.nodes.length, 1);
  assert.equal(json.meshes.length, 1);
  assert.equal(json.animations?.length ?? 0, 0);
  assert.equal(json.images?.length ?? 0, 0);
  assert.equal(json.buffers.length, 1);
  assert.equal(json.buffers[0].uri, undefined);
  assert.ok(json.materials.length <= 7);
  const triangles = json.meshes[0].primitives.reduce((n: number, p: { indices: number }) =>
    n + json.accessors[p.indices].count / 3, 0);
  assert.ok(bin.length <= 120_000 && triangles <= 2_200);
  const entries = JSON.parse(await readFile(new URL('../../backend/assets/manifest.json', import.meta.url), 'utf8'));
  const entry = entries.find((record: { id: string }) => record.id === 'coredns-directory');
  assert.equal(entry.bytes, bin.length);
  assert.equal(entry.exported_nodes, json.nodes.length);
  assert.equal(entry.exported_triangles, triangles);

  const gltf = await new GLTFLoader().parseAsync(new Uint8Array(bin).buffer, '');
  const { min, max } = new Box3().setFromObject(gltf.scene);
  const expected = [-3.4, 0, -2.85, 3.4, 4.425, 2.85];
  [...min.toArray(), ...max.toArray()].forEach((n, i) =>
    assert.ok(Math.abs(n - expected[i]) < .001, 'unchanged bottom-center bounds'));
  const optimized = optimizeGltfTemplate('coredns-directory', gltf.scene, new Set(), new Set());
  assert.ok(optimized.children.length > 0 && optimized.children.length <= 7);
  assert.ok(optimized.children.every((mesh) => !mesh.userData.motion));
});
