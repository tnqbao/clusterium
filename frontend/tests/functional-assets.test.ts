import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js';
import { Box3 } from 'three';
import { optimizeGltfTemplate } from '../src/City';
import { resolveAssetId } from '../src/city-layout';
import type { Entity } from '../src/live';

const budget = [
  ['kafka', 'event_streaming', [9.35, 4.748, 6]],
  ['reverse-proxy-transit', 'reverse_proxy', [8.6, 3.82, 6.6]],
] as const;

test('functional transit assets load, remain grounded, and draw in at most six batches', async () => {
  const records = JSON.parse(await readFile(new URL('../../backend/assets/manifest.json', import.meta.url), 'utf8'));
  for (const [id, type, extent] of budget) {
    const manifest = records.find((row: { id: string }) => row.id === id);
    assert.equal(manifest.component_type, type);
    const file = await readFile(new URL('../public/models/' + manifest.file, import.meta.url));
    assert.equal(file.length, manifest.bytes);
    assert.ok(file.length < 90_000);
    const gltf = await new GLTFLoader().parseAsync(new Uint8Array(file).buffer, '');
    const box = new Box3().setFromObject(gltf.scene);
    const measure = [box.max.x - box.min.x, box.max.y - box.min.y, box.max.z - box.min.z];
    assert.ok(Math.abs(box.min.y) < .001 && Math.abs(box.max.x + box.min.x) < .001 && Math.abs(box.max.z + box.min.z) < .001);
    measure.forEach((value, i) => assert.ok(Math.abs(value - extent[i]) < .001));
    assert.equal(gltf.animations.length, 0);
    const meshes = optimizeGltfTemplate(id, gltf.scene, new Set(), new Set()).children;
    assert.ok(meshes.length >= 1 && meshes.length <= 6);
    assert.ok(meshes.every((obj) => !obj.userData.motion));
    const entity = { kind: 'Pod', name: 'example', asset: { asset_id: id, classification_source: 'image' } } as Entity;
    assert.equal(resolveAssetId(entity), id);
  }
});
