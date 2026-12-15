import test from 'node:test';
import assert from 'node:assert/strict';
import { streetSurfaces } from '../src/city-streets';
const streets = [{ z: 0, xMin: -8.2, xMax: 12 }, { z: 25, xMin: -8.2, xMax: 24 }];
const island = { streets, avenueX: -8.2, hasCrossAvenue: true };
test('avenue meets both roads at their edges without overlapping', () => {
  for (const curb of [false, true]) {
    const [first, avenue, last] = streetSurfaces(island, curb);
    assert.equal(first.zMax, avenue.zMin);
    assert.equal(avenue.zMax, last.zMin);
    assert.equal(first.xMin, avenue.xMin);
    assert.equal(last.xMin, avenue.xMin);
    assert(avenue.xMax < first.xMax && avenue.xMax < last.xMax);
  }
});
test('a single street has no avenue extension', () => {
  const row = { z: 0, xMin: -5.2, xMax: 5.2 };
  assert.deepEqual(streetSurfaces({ ...island, streets: [row] }), [
    { xMin: row.xMin, xMax: row.xMax, zMin: -1.75, zMax: 1.75 },
  ]);
});
