import test from "node:test";
import assert from "node:assert/strict";
import { movingPart } from "../src/city-motion";

test("only matching parts of specialized models move", () => {
  assert.equal(movingPart("database","Fork_Tine.001"),"fork");
  assert.equal(movingPart("redis","FastDispatchDoor"),"door");
  assert.equal(movingPart("message-broker","Message_Parcel"),"parcel");
  assert.equal(movingPart("application","Message_Parcel"),"");
});
