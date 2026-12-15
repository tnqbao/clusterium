import test from 'node:test';
import assert from 'node:assert/strict';
import * as THREE from 'three';
import { ASSEMBLY_MS, DISMANTLE_MS, MAX_POD_MOTIONS, HoistPose } from '../src/pod-hoist';
import { PodMotion, podLamp } from '../src/pod-motion';
import { computeResourceMap, LayoutMemory } from '../src/city-layout';
import type { Entity } from '../src/live';

function fixture() {
  const scene = new THREE.Scene();
  const box = new THREE.BoxGeometry();
  const paint = new THREE.MeshBasicMaterial();
  const released: THREE.Group[] = [];
  const motion = new PodMotion(scene, box, paint, group => released.push(group));
  const parts = scene.children[0] as THREE.InstancedMesh;
  const visual = (uid: string) => {
    const root = new THREE.Group();
    root.userData.uid = uid;
    root.position.y = 1.6;
    const instance = new THREE.Group();
    instance.add(new THREE.Mesh(box, paint));
    instance.scale.setScalar(2);
    instance.position.set(0.5, 1, -0.5);
    root.add(instance);
    return {root, instance, height: 6, width: 7, depth: 6};
  };
  const add = (uid: string, action: 'build' | 'remove' = 'remove') => {
    const part = visual(uid);
    const started = motion.start(uid, 'node:worker', part, action, 0);
    return {...part, started};
  };
  return { scene, box, paint, released, motion, parts, add, visual };
}

test('centred hoist lands the lower body, upper floor and roof in order without vertically crushing the model', () => {
  const pose = new HoistPose();
  const height = 6;
  assert.equal(pose.set(0, height).top, 0);
  let prior = 0;
  for (let n = 0; n <= 100; n++) {
    pose.set(n / 100, height);
    assert.ok(pose.top >= prior - 1e-9);
    assert.ok(pose.seated <= pose.top && pose.top <= height);
    prior = pose.top;
  }
  assert.equal(pose.lift, 0);
  assert.equal(pose.top, 6);
  assert.equal(pose.rig, 0);
  assert.deepEqual([0.85, 0.50, 0.25].map(p => pose.set(p, height).floor), [2, 1, 0]);

  const {add, motion, paint, box} = fixture();
  const {root, instance} = add('new', 'build');
  motion.tick(ASSEMBLY_MS * 0.5);
  const [original, base, moving] = root.children;
  assert.deepEqual(instance.scale.toArray(), [2, 2, 2]);
  assert.equal(original.visible, false);
  assert.equal(base.visible, true);
  assert.equal(moving.visible, true);
  assert.equal(moving.position.x, original.position.x);
  assert.equal(moving.position.z, original.position.z);
  assert.equal(moving.scale.y, original.scale.y);
  assert.ok(moving.position.y > base.position.y);
  const mesh = moving.children[0] as THREE.Mesh<THREE.BoxGeometry, THREE.Material>;
  assert.equal(mesh.geometry, box);
  assert.notEqual(mesh.material, paint);
  assert.equal(paint.clippingPlanes, null);
  const planes = mesh.material.clippingPlanes!;
  assert.equal(planes.length, 2);
  const offset = moving.position.y - original.position.y;
  assert.ok(Math.abs(-planes[0].constant - (root.position.y + offset + 6 * 0.34)) < 0.001);
  let disposed = 0;
  mesh.material.addEventListener('dispose', () => disposed++);
  assert.equal(motion.tick(ASSEMBLY_MS), false);
  assert.equal(instance.visible, true);
  assert.deepEqual(root.children, [instance]);
  assert.equal(disposed, 1);
});

test('a 500-Pod burst shares exactly six moving lots and one rig draw across both directions; no deferred queue', () => {
  const {scene, add, motion, parts, box, paint} = fixture();
  for (let i = 0; i < 500; i++) assert.equal(add('pod-' + i, i % 2 ? 'build' : 'remove').started, i < 6);
  assert.equal(motion.size, MAX_POD_MOTIONS);
  assert.equal(motion.removing, 3);
  assert.equal(scene.children.length, 1);
  assert.equal(parts.geometry, box);
  assert.equal(parts.material, paint);
  for (let ms = 0; ms < ASSEMBLY_MS; ms += 6) {
    assert.equal(motion.tick(ms), true);
    assert.ok(parts.count <= parts.instanceMatrix.count);
  }
  assert.equal(motion.tick(ASSEMBLY_MS), false);
  assert.equal(motion.size, 0);
  assert.equal(parts.visible, false);
  assert.equal(motion.tick(8000), false);
  motion.dispose();
  assert.equal(scene.children.length, 0);
});

test('finish only on empty ground; release once when a replacement reuses the lot', () => {
  const pod = (uid: string): Entity => ({
    uid, name: uid, kind: 'Pod', node_name: 'worker', host_network: false, terminating: false, created: 'demo',
  });
  const memory = new LayoutMemory();
  const layout = (...names: string[]) => computeResourceMap(names.map(pod), null, 'node', memory);
  const before = layout('api', 'keep', 'stay', 'web');
  const plot = before.buildingByUid.get('api')!;
  const {scene, add, motion, released} = fixture();
  const {root} = add('api');
  root.position.set(plot.x, 0, plot.z);
  assert.equal(motion.detach('api', layout('keep', 'stay', 'web')), true);
  assert.equal(root.userData.uid, undefined);
  assert.equal(root.parent, scene);
  assert.equal(motion.tick(500), true);
  motion.reconcile(layout('new', 'keep', 'stay', 'web'));
  assert.equal(motion.size, 0);
  assert.equal(root.parent, null);
  motion.dispose();
  assert.deepEqual(released, [root]);
  const empty = fixture();
  empty.add('api');
  assert.equal(empty.motion.detach('api', layout()), false);
  empty.motion.cancel('api');
  assert.equal(empty.motion.tick(0), false);
});

test('reversal is continuous; interruption, hidden document and delayed GLBs never replay', () => {
  const {add, motion, parts, box, paint, visual} = fixture();
  const item = add('new', 'build');
  motion.tick(400);
  const liftedY = item.root.children[2].position.y;
  assert.equal(motion.start('new', 'node:worker', item, 'remove', 400), true);
  motion.tick(400);
  assert.equal(item.root.children[2].position.y, liftedY);
  assert.equal(motion.tick(400 + DISMANTLE_MS / 2), false);
  assert.equal(item.instance.visible, false);
  const restored = add('restored');
  motion.tick(200);
  motion.clear();
  assert.equal(restored.instance.visible, true);
  assert.equal(restored.root.children.length, 1);
  assert.equal(parts.visible, false);
  const cold = visual('cold');
  assert.equal(motion.start('cold', 'node:worker', {...cold, instance: undefined}, 'build', 0), true);
  motion.bind('cold', cold, ASSEMBLY_MS + 10);
  assert.equal(motion.size, 0);
  assert.equal(cold.instance.visible, true);
  const end = add('end');
  const begin = add('begin', 'build');
  assert.equal(motion.tick(Number.POSITIVE_INFINITY), false);
  assert.equal(end.instance.visible, false);
  assert.equal(begin.instance.visible, true);
  let disposed = 0;
  parts.addEventListener('dispose', () => disposed++);
  box.addEventListener('dispose', () => assert.fail('shared box'));
  paint.addEventListener('dispose', () => assert.fail('shared material'));
  motion.dispose();
  assert.equal(disposed, 1);
});

test('only current, assigned, Running and explicitly Ready Pods light green', () => {
  const pod: Entity = {name: 'api', uid: 'api', kind: 'Pod', node_name: 'worker', phase: 'Running',
    ready: true, host_network: false, terminating: false, created: 'demo'};
  assert.equal(podLamp(pod), 'ready');
  assert.equal(podLamp({...pod, ready: undefined}), undefined);
  assert.equal(podLamp({...pod, ready: false}), 'waiting');
  assert.equal(podLamp({...pod, phase: 'Pending'}), 'waiting');
  assert.equal(podLamp({...pod, node_name: ''}), undefined);
  assert.equal(podLamp({...pod, terminating: true}), undefined);
  assert.equal(podLamp({...pod, pod_failure: 'CrashLoopBackOff'}), undefined);
});
