import test from "node:test";
import assert from "node:assert/strict";
import * as THREE from "three";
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
