import test from 'node:test';
import assert from 'node:assert/strict';
import * as THREE from 'three';
import { ASSEMBLY_MS, DISMANTLE_MS, MAX_POD_MOTIONS, MODEL_GRACE_MS, SITE_HALF_X, SITE_HALF_Z, HoistPose } from '../src/pod-hoist';
import { PodMotion, showsWaitingRoofLamp } from '../src/pod-motion';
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
    return {root, instance, height: 6, width: 7, depth: 6, roadside: 1};
  };
  const add = (uid: string, action: 'build' | 'remove' = 'remove') => {
    const part = visual(uid);
    const started = motion.start(uid, 'node:worker', part, action, 0);
    return {...part, started};
  };
  return { scene, box, paint, released, motion, parts, add, visual };
}

test('hoist makes two continuous trips with pickup/placement holds; mirrored loads stay inside the lot', () => {
  for (const side of [-1, 1]) {
    for (const [height, width, depth] of [[2.4, 3, 2.6], [6, 7, 6], [13, 9.5, 8.3]]) {
      const pose = new HoistPose();
      const samples = Array.from({length: 1001}, (_, n) => ({...pose.set(n / 1000, height, width, depth, side)}));
      assert.equal(samples[0].seated, 0);
      assert.equal(samples.at(-1)!.seated, height);
      assert.equal(samples[0].rig, 0);
      assert.equal(samples.at(-1)!.rig, 0);
      let previous = samples[0];
      for (const f of samples.slice(1)) {
        assert.ok(f.seated >= previous.seated - 1e-7);
        assert.ok(Math.hypot(f.hookX - previous.hookX, f.hookY - previous.hookY, f.hookZ - previous.hookZ) < 0.8);
        assert.ok(f.hookY <= f.boom);
        if (f.loaded) {
          assert.equal(f.hookX, f.cargoX);
          assert.equal(f.hookZ, f.cargoZ);
          assert.ok(Math.abs(f.hookY - (f.bottom + (f.top - f.cut) * f.scaleY + 0.25)) < 1e-7);
          assert.ok(Math.abs(f.cargoX) + width * f.scaleX / 2 <= SITE_HALF_X + 1e-7);
          assert.ok(Math.abs(f.cargoZ) + depth * f.scaleZ / 2 <= SITE_HALF_Z + 1e-7);
        }
        previous = f;
      }
      for (const floor of [0, 1]) {
        const attached = samples.filter(f => f.loaded && f.floor === floor);
        assert.ok(attached.some(f => f.cargoX < -5 && f.cargoZ * side < -1));
        assert.ok(attached.some(f => f.cargoX > -5 && f.cargoX < -1 && f.bottom > height));
        assert.ok(attached.filter(f => f.hookX === 0 && f.bottom === f.cut &&
          f.scaleX === 1 && f.scaleY === 1 && f.scaleZ === 1).length > 10, 'hold at full-size landing');
        const picking = samples.filter(f => !f.loaded && f.floor === floor && f.hookX < -5 &&
          Math.abs(f.hookY - (f.bottom + (f.top - f.cut) * f.scaleY + 0.25)) < 1e-7 && f.bottom < 0.4);
        assert.ok(picking.length > 18, 'hold at pickup before attachment');
      }
    }
  }
});

test('clipped materials retain shared geometry and authored position at release', () => {
  const {add, motion, paint, box} = fixture();
  const {root, instance} = add('new', 'build');
  motion.tick(ASSEMBLY_MS * 0.32);
  const [original, base, moving] = root.children;
  assert.deepEqual(instance.scale.toArray(), [2, 2, 2]);
  assert.equal(original.visible, false);
  assert.equal(base.visible, true);
  assert.equal(moving.visible, true);
  assert.ok(moving.position.x < original.position.x - 1);
  assert.ok(moving.position.z < original.position.z - 0.3);
  assert.ok(moving.scale.y <= original.scale.y);
  assert.ok(moving.position.y > base.position.y);
  const mesh = moving.children[0] as THREE.Mesh<THREE.BoxGeometry, THREE.Material>;
  assert.equal(mesh.geometry, box);
  assert.notEqual(mesh.material, paint);
  assert.equal(paint.clippingPlanes, null);
  const planes = mesh.material.clippingPlanes!;
  assert.equal(planes.length, 2);
  const pose = new HoistPose().set(0.32, 6, 7, 6, 1);
  assert.ok(Math.abs(-planes[0].constant - (root.position.y + pose.bottom)) < 0.001);
  assert.ok(Math.abs(planes[1].constant - (root.position.y + pose.hookY - 0.25)) < 0.001);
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
  const at = 1025;
  motion.tick(at);
  const xyz = item.root.children[2].position.clone();
  assert.equal(motion.start('new', 'node:worker', item, 'remove', at), true);
  motion.tick(at);
  assert.ok(item.root.children[2].position.distanceTo(xyz) < 1e-6);
  assert.equal(motion.tick(at + DISMANTLE_MS / 2), false);
  assert.equal(item.instance.visible, false);
  const restored = add('restored');
  motion.tick(200);
  motion.clear();
  assert.equal(restored.instance.visible, true);
  assert.equal(restored.root.children.length, 1);
  assert.equal(parts.visible, false);
  const cold = visual('cold');
  assert.equal(motion.start('cold', 'node:worker', {...cold, instance: undefined}, 'build', 0), true);
  motion.tick(MODEL_GRACE_MS - 1);
  assert.equal(parts.visible, false);
  motion.bind('cold', cold, MODEL_GRACE_MS + 10);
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

test('only assigned, waiting Pods get a roof lamp', () => {
  const pod: Entity = {name: 'api', uid: 'api', kind: 'Pod', node_name: 'worker', phase: 'Running',
    ready: true, host_network: false, terminating: false, created: 'demo'};

  assert.equal(showsWaitingRoofLamp(pod), false);
  assert.equal(showsWaitingRoofLamp({...pod, ready: undefined}), false);
  assert.equal(showsWaitingRoofLamp({...pod, ready: false}), true);
  assert.equal(showsWaitingRoofLamp({...pod, phase: 'Pending'}), true);
  assert.equal(showsWaitingRoofLamp({...pod, ready: false, node_name: ''}), false);
  assert.equal(showsWaitingRoofLamp({...pod, ready: false, terminating: true}), false);
  assert.equal(showsWaitingRoofLamp({...pod, ready: false, pod_failure: 'CrashLoopBackOff'}), false);
});
