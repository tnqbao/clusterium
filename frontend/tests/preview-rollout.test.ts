import assert from "node:assert/strict";
import test from "node:test";
import { createRolloutSample } from "../src/useRolloutPreview";
import { ASSEMBLY_MS, DISMANTLE_MS } from "../src/pod-hoist";

test("the bounded sample uses live deltas for CrashLoop, dismantle and replacement construction", () => {
  const sample = createRolloutSample(7);
  const entity = (state: typeof sample.ready, uid: string) => state.snapshot?.entities.find(pod => pod.uid === uid);
  assert.equal(sample.ready.baseline, 7);
  assert.equal(entity(sample.ready, "sample-api-v1")?.ready, true);

  const crash = sample.advance()!;
  assert.equal(entity(crash.state, "sample-api-v1")?.pod_failure, "CrashLoopBackOff");
  assert.equal(crash.state.podEnds, undefined);

  const pending = sample.advance()!;
  assert.equal(entity(pending.state, "sample-api-v1")?.terminating, false);
  assert.equal(entity(pending.state, "sample-api-v2")?.node_name, "");
  assert.equal(pending.state.podStarts, undefined);

  const scheduled = sample.advance()!;
  assert.deepEqual(scheduled.state.podStarts, ["sample-api-v2"]);
  assert.equal(entity(scheduled.state, "sample-api-v2")?.ready, false);

  assert.ok(sample.nextDelay()! > ASSEMBLY_MS + 300);
  const ready = sample.advance()!;
  assert.equal(entity(ready.state, "sample-api-v2")?.ready, true);
  assert.equal(ready.state.podStarts, undefined);
  assert.equal(entity(ready.state, "sample-api-v1")?.terminating, false);
  assert.ok(sample.nextDelay()! >= 1000);
  const retiring = sample.advance()!;
  assert.equal(entity(retiring.state, "sample-api-v1")?.terminating, true);
  assert.deepEqual(retiring.state.podEnds, ["sample-api-v1"]);
  assert.equal(entity(retiring.state, "sample-api-v2")?.ready, true);
  assert.ok(sample.nextDelay()! > DISMANTLE_MS + 300);
  const completed = sample.advance()!;
  assert.equal(entity(completed.state, "sample-api-v1"), undefined);
  assert.equal(entity(completed.state, "sample-api-v2")?.ready, true);
  assert.equal(sample.nextDelay(), undefined);
  assert.equal(sample.advance(), null);

  const replay = createRolloutSample(8);
  assert.equal(replay.ready.baseline, 8);
  assert.equal(entity(replay.ready, "sample-api-v1")?.ready, true);
  assert.equal(entity(replay.ready, "sample-api-v2"), undefined);
});
