import { resourceViewTab } from "../src/dashboard-state";
import test from "node:test";
import assert from "node:assert/strict";
import { collectRelated, MAX_ROWS, namespaceScope, paginate } from "../src/dashboard-state";

test("missing namespace is disclosed and no longer filters a fresh snapshot", () => {
  assert.deepEqual(namespaceScope(["a", "b"], "gone", ""), {
    active: "", unavailable: true, choices: ["a", "b"],
  });
});

test("namespace choices are capped and the current selection stays available during search", () => {
  const all = Array.from({ length: 500 }, (_, i) => `ns-${i}`);
  assert.equal(namespaceScope(all, "", "").choices.length, MAX_ROWS);
  assert.deepEqual(namespaceScope(all, "ns-0", "ns-499").choices, ["ns-0", "ns-499"]);
});

test("related rows retain exact totals without retaining a large matched array", () => {
  const result = collectRelated(Array.from({ length: 500 }, (_, i) => i), (n) => n % 2 === 0);
  assert.equal(result.items.length, MAX_ROWS);
  assert.equal(result.total, 250);
});

test("pagination clamps a page when a replacement snapshot has fewer rows", () => {
  assert.deepEqual(paginate(["only"], 99), { items: ["only"], page: 0, totalPages: 1, total: 1, start: 1, end: 1 });
});

test("a search entered for a large namespace list cannot hide options after it shrinks", () => {
  assert.deepEqual(namespaceScope(["a","b"], "", "gone").choices, ["a","b"]);
});

test("embedded workspace returns from inventory-only kinds to the map", () => {
  const namespace = resourceViewTab("topology", false, true);
  assert.equal(namespace, "inventory");
  assert.equal(resourceViewTab(namespace, true, true), "topology");
  assert.equal(resourceViewTab("inventory", true, false), "inventory");
});
