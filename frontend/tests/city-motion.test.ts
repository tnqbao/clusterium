import test from "node:test";
import assert from "node:assert/strict";
import * as THREE from "three";
import { optimizeGltfTemplate } from "../src/City";
import { animateModel, movingPart } from "../src/city-motion";

test("only named parts of intended assets animate", () => {
  assert.equal(movingPart("database", "Fork_Tine_1"), "fork");
  assert.equal(movingPart("application", "Fork_Tine_1"), "");
  const model = new THREE.Group();
  const part = new THREE.Object3D();
  model.add(part);
  assert.equal(animateModel(model), undefined);
  part.userData.motion = "fork";
  const animate = animateModel(model);
  assert.ok(animate);
  animate(0);
  assert.equal(part.position.y, 0);
  animate(Math.PI / 1.65);
  assert.ok(part.position.y > 0 && part.position.z > 0);
});

test("shared moving parts batch together without merging with static geometry", () => {
  const input = new THREE.Group();
  const material = new THREE.MeshBasicMaterial();
  for (const name of ["MessageParcel1", "MessageParcel2", "Wall"]) {
    const mesh = new THREE.Mesh(new THREE.BoxGeometry(), material);
    mesh.name = name;
    input.add(mesh);
  }
  const batch = optimizeGltfTemplate("message-broker", input, new Set(), new Set());
  assert.equal(batch.children.length, 2);
  const parcel = batch.children.find((child) => child.userData.motion === "parcel");
  assert.ok(parcel);
  const animate = animateModel(batch);
  assert.ok(animate);
  animate(Math.PI / 3.3);
  assert.ok(parcel.position.x > 0);
  assert.equal(batch.children.find((child) => child !== parcel)?.position.x, 0);
});
