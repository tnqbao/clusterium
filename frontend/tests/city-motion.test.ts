import test from "node:test";
import assert from "node:assert/strict";
import { movingPart, streetPose } from "../src/city-motion";

test("cars stay inside a two-lane road and turn continuously", () => {
  const road = {xMin:-8,xMax:12,z:5};
  let previous = streetPose(road, 0);
  for (let i = 1; i <= 5000; i++) {
    const next = streetPose(road,i/100);
    assert.ok(next.x > road.xMin && next.x < road.xMax && Math.abs(next.z-road.z) < 1);
    assert.ok(Math.hypot(next.x-previous.x,next.z-previous.z) <= 0.01001);
    previous = next;
  }
});

test("only matching parts of specialized models move", () => {
  assert.equal(movingPart("database","Fork_Tine.001"),"fork");
  assert.equal(movingPart("redis","FastDispatchDoor"),"door");
  assert.equal(movingPart("message-broker","Message_Parcel"),"parcel");
  assert.equal(movingPart("application","Message_Parcel"),"");
});
