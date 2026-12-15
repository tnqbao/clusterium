import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { runInNewContext } from "node:vm";

// Run the shipped shell and submit handler, not a second command parser. The
// only network responses are the fixture Viewer session and one Pod.
class Element {
  value = "";
  textContent = "";
  children: Element[] = [];
  dataset = {};
  lastElementChild = { textContent: "" };
  hidden = true;
  onsubmit?: (event: { preventDefault(): void }) => Promise<void>;
  setAttribute() {}
  addEventListener() {}
  querySelectorAll() { return []; }
  querySelector() { return new Element(); }
  remove() {}
  append(...nodes: Element[]) { this.children.push(...nodes); }
  replaceChildren(...nodes: Element[]) { this.children = nodes; }
  insertRow() { const row = new Element(); this.append(row); return row; }
  createTHead() { return this.insertRow(); }
  createTBody() { return this.insertRow(); }
  content(): string { return [this.textContent, ...this.children.map(node => node.content())].join(" "); }
}

async function workspace(search: string) {
  const script = await readFile(new URL("../private-console/app.js", import.meta.url), "utf8");
  const elements = new Map<string, Element>();
  function get(id: string) {
    if (!elements.has(id)) elements.set(id, new Element());
    return elements.get(id)!;
  }
  const requests: string[] = [];
  const session = { login: "viewer", namespaces: ["storefront"], logControls: ["load", "dock"] };
  const items = [{ uid: "id-1", namespace: "storefront", name: "api-0", phase: "Running",
    node_name: "worker-east", containers: [{ name: "api", ready: true, restarts: 7 }] }];
  runInNewContext(script, {
    URLSearchParams, AbortController, AbortSignal, clearTimeout, setTimeout, Option: Element,
    location: { search, origin: "https://console.example.org" },
    window: { addEventListener() {} },
    document: {
      documentElement: {}, getElementById: get, querySelectorAll: () => [], addEventListener() {},
      createElement: () => new Element(), createTextNode: () => new Element(),
    },
    fetch: async (url: string) => {
      requests.push(url);
      return { ok: true, json: async () => url.endsWith("/session") ? session : { items } };
    },
  });
  await new Promise<void>(resolve => setImmediate(resolve));
  return {
    get, requests,
    async submit(command: string) {
      get("query").value = command;
      await get("query-form").onsubmit!({ preventDefault() {} });
      return get("output").content().replace(/\s+/g, " ");
    },
  };
}

test("Viewer can list Pods and see readiness and restart counts in the actual terminal", async () => {
  const work = await workspace("?mode=private");
  const result = await work.submit("kubectl get pods -A");
  assert.match(result, /storefront api-0 Running 1\/1 7 worker-east/);
  assert.deepEqual(work.requests, [
    "/ops/private-console/v1/session",
    "/ops/private-console/v1/namespaces/storefront/pods",
    "/ops/private-console/v1/namespaces/storefront/pods",
  ]);
});

test("a shared workspace does not request Viewer data or create log controls", async () => {
  const work = await workspace("?share=view&mode=private");
  assert.match(await work.submit("kubectl logs api-0"), /not available in the shared view/);
  assert.equal(work.get("log-dock-slot").children.length, 0);
  assert.deepEqual(work.requests, []);
});
