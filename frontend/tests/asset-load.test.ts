import test from "node:test";
import assert from "node:assert/strict";
import { fetchModelBytes } from "../src/asset-load";

test("leaving the map aborts a GLB download after headers have arrived", async (t) => {
  const scope = new AbortController();
  const reading = Promise.withResolvers<void>();
  t.mock.method(globalThis, "fetch", async (_url: string, { signal }: RequestInit) => {
    assert.ok(signal);
    return new Response(new ReadableStream<Uint8Array>({
      start(controller) {
        signal.addEventListener("abort", () => controller.error(signal.reason), { once: true });
      },
      pull() { reading.resolve(); },
    }, { highWaterMark: 0 }));
  });

  const result = assert.rejects(fetchModelBytes("/models/tree.glb", scope.signal), { name: "AbortError" });
  await reading.promise;
  scope.abort();
  await result;
});

test("a stalled model request hits its fetch deadline", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  t.mock.method(globalThis, "fetch", (_url: string, { signal }: RequestInit) => new Promise<Response>((_, reject) => {
    assert.ok(signal);
    signal.addEventListener("abort", () => reject(signal.reason), { once: true });
  }));

  const scope = new AbortController();
  const result = assert.rejects(fetchModelBytes("/models/tree.glb", scope.signal, 50), { name: "AbortError" });
  t.mock.timers.tick(50);
  await result;
  assert.equal(scope.signal.aborted, false);
});

test("finished downloads remove their deadline and unmount listener", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const bytes = new Uint8Array([1, 2, 3]);
  const fetch = t.mock.method(globalThis, "fetch", async (_url: string, _options: RequestInit) => new Response(bytes));

  const scope = new AbortController();
  assert.deepEqual(new Uint8Array(await fetchModelBytes("/models/tree.glb", scope.signal, 50)), bytes);
  t.mock.timers.tick(50);
  scope.abort();
  const signal = fetch.mock.calls[0]?.arguments[1]?.signal;
  assert.ok(signal);
  assert.equal(signal.aborted, false);
});

test("HTTP errors abort the unread response body", async (t) => {
  const bodyCanceled = Promise.withResolvers<void>();
  let requestSignal: AbortSignal | undefined;
  t.mock.method(globalThis, "fetch", async (_url: string, { signal }: RequestInit) => {
    assert.ok(signal);
    requestSignal = signal;
    return new Response(new ReadableStream<Uint8Array>({
      start(controller) {
        signal.addEventListener("abort", () => {
          controller.error(signal.reason);
          bodyCanceled.resolve();
        }, { once: true });
      },
    }, { highWaterMark: 0 }), { status: 503 });
  });

  await assert.rejects(fetchModelBytes("/models/tree.glb", new AbortController().signal), /HTTP 503/);
  assert.equal(requestSignal?.aborted, true);
  await bodyCanceled.promise;
});
