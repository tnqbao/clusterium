import test from 'node:test';
import assert from 'node:assert/strict';
import * as THREE from 'three';
import { DISMANTLE_MS, dismantleHeight, FOUNDATION, MAX_DISMANTLES, PodDismantling } from '../src/pod-dismantling';
import { MAX_CONCURRENT_CONSTRUCTIONS } from '../src/city-motion';
import { computeResourceMap, LayoutMemory } from '../src/city-layout';
import type { Entity } from '../src/live';

function fixture() {
  const scene = new THREE.Scene();
  const box = new THREE.BoxGeometry();
  const paint = new THREE.MeshBasicMaterial();
  const released: THREE.Group[] = [];
  const renderer = new PodDismantling(scene, box, paint, group => released.push(group));
  const bars = scene.children[0] as THREE.InstancedMesh;
  const add = (uid: string, buildingJobs = 0) => {
    const root = new THREE.Group();
    root.userData.uid = uid;
    const model = new THREE.Group();
    root.add(model);
    model.scale.setScalar(2);
    model.position.y = 1;
    const started = renderer.start(uid, 'node:worker', root, model, 1, 6, buildingJobs, 0);
    return { root, model, started };
  };
  return { scene, box, paint, released, renderer, bars, add };
}

test('clear each floor without rebound; reach the foundation and stop requesting frames', () => {
  const { add, renderer, bars, released, box, paint } = fixture();
  const { model } = add('api');
  assert.equal(dismantleHeight(-1), 1);
  let prior = 1;
  for (let ms = 0; ms < DISMANTLE_MS; ms += 8) {
    assert.equal(renderer.tick(ms), true);
    assert.equal(bars.count, 4);
    assert.equal(bars.geometry, box);
    assert.equal(bars.material, paint);
    assert.ok(dismantleHeight(ms) <= prior);
    prior = dismantleHeight(ms);
    assert.equal(model.scale.y, 2 * prior);
    assert.equal(model.position.y, prior);
  }
  assert.equal(renderer.tick(DISMANTLE_MS), false);
  assert.equal(renderer.tick(DISMANTLE_MS * 10), false);
  assert.equal(model.scale.y, 2 * FOUNDATION);
  assert.equal(bars.visible, false);
  assert.equal(released.length, 0);
});

test('500 stops share one batch and bounded combined construction capacity, with no deferred queue', () => {
  const { scene, add, renderer, bars } = fixture();
  for (let i = 0; i < 500; i++) assert.equal(add('pod-' + i).started, i < MAX_DISMANTLES);
  assert.equal(renderer.size, MAX_DISMANTLES);
  assert.equal(renderer.tick(500), true);
  assert.equal(scene.children.length, 1);
  assert.equal(bars.count, MAX_DISMANTLES * 4);
  assert.equal(renderer.tick(DISMANTLE_MS), false);
  assert.equal(renderer.size, 0);
  assert.equal(add('first', MAX_CONCURRENT_CONSTRUCTIONS - 1).started, true);
  assert.equal(add('second', MAX_CONCURRENT_CONSTRUCTIONS - 1).started, false);
  renderer.clear();
  assert.equal(add('third', MAX_CONCURRENT_CONSTRUCTIONS).started, false);
  assert.equal(renderer.tick(0), false);
  renderer.dispose();
  assert.equal(scene.children.length, 0);
});

test('finish only on empty ground, release once when a replacement reuses the lot', () => {
  const pod = (uid: string): Entity => ({
    uid, name: uid, kind: 'Pod', node_name: 'worker', host_network: false, terminating: false, created: 'demo',
  });
  const memory = new LayoutMemory();
  const layout = (...names: string[]) => computeResourceMap(names.map(pod), null, 'node', memory);
  const before = layout('api', 'keep', 'stay', 'web');
  const plot = before.buildingByUid.get('api')!;
  const { scene, add, renderer, released } = fixture();
  const { root } = add('api');
  root.position.set(plot.x, 0, plot.z);
  assert.equal(renderer.detach('api', layout('keep', 'stay', 'web')), true);
  assert.equal(root.userData.uid, undefined);
  assert.equal(root.parent, scene);
  assert.equal(renderer.tick(500), true);
  const after = layout('new', 'keep', 'stay', 'web');
  renderer.reconcile(after);
  assert.equal(renderer.size, 0);
  assert.equal(root.parent, null);
  renderer.dispose();
  assert.deepEqual(released, [root]);
  const empty = fixture();
  empty.add('api');
  assert.equal(empty.renderer.detach('api', layout()), false);
  assert.equal(empty.renderer.tick(0), false);
});

test('cancellation restores a live model and disposal leaves shared GPU resources owned by the city', () => {
  const { add, renderer, bars, box, paint } = fixture();
  const { model } = add('new');
  renderer.tick(640);
  assert.ok(model.scale.y < 2);
  renderer.clear();
  assert.equal(model.scale.y, 2);
  assert.equal(model.position.y, 1);
  assert.equal(bars.visible, false);
  const hidden = add('interrupted');
  renderer.tick(400);
  assert.equal(renderer.tick(Number.POSITIVE_INFINITY), false);
  assert.equal(hidden.model.scale.y, 2 * FOUNDATION);
  assert.equal(renderer.size, 0);
  let disposed = 0;
  bars.addEventListener('dispose', () => disposed++);
  box.addEventListener('dispose', () => assert.fail('shared box'));
  paint.addEventListener('dispose', () => assert.fail('shared material'));
  renderer.dispose();
  assert.equal(disposed, 1);
});
