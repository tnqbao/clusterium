import test from "node:test";
import assert from "node:assert/strict";
import * as THREE from "three";
import { optimizeGltfTemplate } from "../src/City";
import { animateModel, forkliftCycle, movingPart } from "../src/city-motion";

test("the forklift rolls and stops as an assembly before its tines lift", () => {
  assert.equal(movingPart("database", "Fork_Tine_1"), "fork");
  assert.equal(movingPart("application", "Fork_Tine_1"), "");
  assert.equal(movingPart("message-broker", "Message_parcel029"), "");
  assert.equal(movingPart("message-broker", "Message_parcel037"), "parcel:37");
  const model = new THREE.Group();
  const fork = new THREE.Object3D();
  const body = new THREE.Object3D();
  model.add(fork, body);
  assert.equal(animateModel(model), undefined);
  fork.userData.motion = "fork";
  body.userData.motion = "lift";
  const animate = animateModel(model)!;
  for (const seconds of [0, 1, 2.6, 4.1, 6, 7.2]) {
    animate(seconds);
    assert.equal(fork.position.z, body.position.z);
    assert.equal(body.position.y, 0);
  }
  assert.equal(forkliftCycle(1).lift, 0);
  assert.ok(forkliftCycle(2.6).lift > 0);
  assert.equal(forkliftCycle(2.6).travel, forkliftCycle(4.1).travel);
  assert.deepEqual(forkliftCycle(7.2), {travel: 0, lift: 0});
});

test("parcels move independently and turn along the authored conveyors", () => {
  const input = new THREE.Group();
  const mat = new THREE.MeshBasicMaterial();
  for (const [name, x, z] of [
    ["Message_parcel023", -4, 0.71],
    ["Message_parcel024", -2.02, 1.8],
    ["Wall", 0, 0],
  ] as const) {
    const mesh = new THREE.Mesh(new THREE.BoxGeometry(0.26, 0.29, 0.32), mat);
    mesh.name = name;
    mesh.position.set(x, 0.835, z);
    input.add(mesh);
  }
  const batch = optimizeGltfTemplate("message-broker", input, new Set(), new Set());
  assert.equal(batch.children.length, 3);
  const a = batch.children.find(child => child.userData.motion === "parcel:23")!;
  const b = batch.children.find(child => child.userData.motion === "parcel:24")!;
  const wall = batch.children.find(child => !child.userData.motion)!;
  const animate = animateModel(batch)!;
  const center = (part: THREE.Object3D) => new THREE.Box3().setFromObject(part).getCenter(new THREE.Vector3());
  animate(0.8);
  assert.ok(Math.abs(center(a).x + 4) < 1e-6 && center(a).z > 0.71);
  assert.ok(center(b).x > -2.02 && Math.abs(center(b).z - 1.8) < 1e-6);
  animate(1.51); // the parcel starts to turn over the joined decks
  const corner = center(a);
  assert.ok(corner.x > -4 && corner.x < -3.82);
  assert.ok(corner.z > 1.62 && corner.z < 1.8);
  assert.ok(a.rotation.y > 0 && a.rotation.y < Math.PI / 2);
  animate(2.0);
  assert.ok(center(a).x > corner.x && Math.abs(center(a).z - 1.8) < 1e-6);
  assert.equal(a.rotation.y, Math.PI / 2);
  assert.ok(Math.abs(new THREE.Box3().setFromObject(a).min.y - 0.69) < 1e-6);
  assert.equal(wall.position.lengthSq(), 0);

  // Through discharge and wrap the parcel becomes hidden-sized, then
  // visibly moves forward again from the separate intake (never reverses).
  let smallest = 1, previous = center(a), wraps = 0;
  for (let seconds = 2.01; seconds < 18; seconds += 0.01) {
    animate(seconds);
    const point = center(a);
    if (point.distanceTo(previous) > 1) {
      assert.ok(a.scale.x < 0.01);
      wraps++;
    }
    smallest = Math.min(smallest, a.scale.x);
    assert.ok(Math.abs(new THREE.Box3().setFromObject(a).min.y - 0.69) < 1e-6);
    previous = point;
  }
  assert.equal(wraps, 1);
  assert.ok(smallest < 0.001);
});
