import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { runInNewContext } from "node:vm";

// Run the shipped shell and submit handler, not a second command parser. The
// only network responses are the fixture Viewer session and one Pod.
type KeyModifiers = { shiftKey?: boolean; isComposing?: boolean; ctrlKey?: boolean; metaKey?: boolean };
type KeyEvent = KeyModifiers & { target: Element; key: string; preventDefault(): void };

class Element {
  value = "";
  selectionStart = 0;
  selectionEnd = 0;
  setSelectionRange(start: number, end: number) {
    this.selectionStart = start;
    this.selectionEnd = end;
  }
  oninput?: () => void;
  onkeydown?: (event: KeyEvent) => void;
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
  let pageSelection = "";
  let holdInventory: ((signal: AbortSignal) => Promise<void>) | undefined;
  const publicQueries: number[] = [];
  let onMessage: (event: object) => void;
  const mapWindow = {
    postMessage(data: {type: string; id: number}) {
      if (data.type === "clusterium:public-pods") publicQueries.push(data.id);
    },
  };
  Object.assign(get("map"), {contentWindow: mapWindow});
  const session = { login: "viewer", namespaces: ["storefront"], logControls: ["load", "dock"] };
  const items = [{ uid: "id-1", namespace: "storefront", name: "api-0", phase: "Running",
    node_name: "worker-east", containers: [{ name: "api", ready: true, restarts: 7 }] }];
  runInNewContext(script, {
    URLSearchParams, AbortController, AbortSignal, clearTimeout, setTimeout, Option: Element,
    location: { search, origin: "https://console.example.org" },
    window: { getSelection: () => pageSelection,
      addEventListener(type: string, handler: (event: object) => void) {
        if (type === "message") onMessage = handler;
      },
    },
    document: {
      activeElement: get("query"), documentElement: {}, getElementById: get, querySelectorAll: () => [], addEventListener() {},
      createElement: () => new Element(), createTextNode: () => new Element(),
    },
    fetch: async (url: string, {signal}: {signal: AbortSignal}) => {
      requests.push(url);
      if (url.endsWith("/pods") && holdInventory) {
        const wait = holdInventory;
        holdInventory = undefined;
        await wait(signal);
      }
      return { ok: true, json: async () => url.endsWith("/session") ? session : { items } };
    },
  });
  await new Promise<void>(resolve => setImmediate(resolve));
  return {
    get, requests, publicQueries,
    selectPage(text: string) { pageSelection = text; },
    resolvePublic(id: number, name: string) {
      onMessage({origin: "https://console.example.org", source: mapWindow, data: {
        type: "clusterium:public-pods-result", id, ready: true,
        items: [{name, status: "Running", namespace: "storefront", node: "worker-east"}],
      }});
    },
    delayInventory() {
      let respond!: () => void;
      let signal: AbortSignal | undefined;
      const held = new Promise<void>(resolve => respond = resolve);
      holdInventory = current => { signal = current; return held; };
      return { respond, get signal() { return signal; } };
    },
    type(value: string, caret = value.length) {
      const input = get("query");
      input.value = value;
      input.setSelectionRange(caret, caret);
      input.oninput!();
      return get("query-ghost").textContent;
    },
    key(key: string, extra: KeyModifiers = {}, target = "query") {
      let consumed = false;
      get("dock").onkeydown!({ key, ...extra, target: get(target), preventDefault() { consumed = true; } });
      return consumed;
    },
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

test("Tab accepts only an active kubectl completion and never submits it", async () => {
  const work = await workspace("?share=view");
  for (const text of ["", "get", "help", "kubectl delete", "kubectl get pods", "kubectl logs "]) {
    assert.equal(work.type(text), "");
    assert.equal(work.key("Tab"), false);
  }
  assert.equal(work.type("kubectl g", 3), "");
  assert.equal(work.key("Tab"), false);
  assert.equal(work.type("kubectl g"), "et pods");
  assert.equal(work.key("Tab", { isComposing: true }), false);
  assert.equal(work.key("Tab", { shiftKey: true }), false);
  assert.equal(work.key("Tab"), true);
  assert.equal(work.get("query").value, "kubectl get pods");
  assert.equal(work.get("query-ghost").textContent, "");
  assert.equal(work.get("output").children.length, 0);
  assert.deepEqual(work.requests, []);
});

test("Viewer completion reuses loaded Pods and namespaces without new requests", async () => {
  const work = await workspace("?mode=private");
  const before = [...work.requests];
  assert.equal(work.type("kubectl get pods -n st"), "orefront");
  assert.equal(work.key("Tab"), true);
  assert.equal(work.get("query").value, "kubectl get pods -n storefront");
  assert.equal(work.type("kubectl describe pod ap"), "i-0");
  assert.equal(work.type("kubectl logs a"), "pi-0");
  assert.equal(work.key("Tab"), true);
  assert.equal(work.get("query").value, "kubectl logs api-0");
  assert.deepEqual(work.requests, before);
  assert.equal(work.get("output").children.length, 0);
});

test("arrow history restores the unfinished command and its inline hint", async () => {
  const work = await workspace("?share=view");
  await work.submit("whoami");
  work.type("kubectl d");
  assert.equal(work.key("ArrowDown"), false);
  assert.equal(work.key("ArrowUp"), true);
  assert.equal(work.get("query").value, "whoami");
  assert.equal(work.get("query-ghost").textContent, "");
  assert.equal(work.key("ArrowDown"), true);
  assert.equal(work.get("query").value, "kubectl d");
  assert.equal(work.get("query-ghost").textContent, "escribe pod ");
});

test("terminal editing binds only unmodified Ctrl keys in the input and preserves copy", async () => {
  const work = await workspace("?share=view");
  const ctrl = {ctrlKey: true};
  const input = work.get("query");
  work.type("kubectl g");
  assert.equal(work.key("a", ctrl, "output"), false);
  assert.equal(work.key("a", {...ctrl, isComposing: true}), false);
  assert.equal(work.key("a", {metaKey: true}), false);
  assert.equal(input.selectionStart, 9);
  assert.equal(work.key("a", ctrl), true);
  assert.equal(input.selectionStart, 0);
  assert.equal(work.get("query-ghost").textContent, "");
  assert.equal(work.key("e", ctrl), true);
  assert.equal(input.selectionStart, input.value.length);
  assert.equal(work.get("query-ghost").textContent, "et pods");
  input.setSelectionRange(0, 7);
  assert.equal(work.key("c", ctrl), false);
  assert.equal(input.value, "kubectl g");
  input.setSelectionRange(8, 8);
  work.selectPage("selected output");
  assert.equal(work.key("c", ctrl), false);
  work.selectPage("");
  assert.equal(work.key("u", ctrl), true);
  assert.equal(input.value, "g");
  assert.equal(input.selectionStart, 0);
  assert.equal(work.key("c", ctrl), true);
  assert.equal(input.value, "");
  assert.equal(work.get("output").content().trim(), "^C");
});

test("Ctrl+L clears transcript without clearing the draft or history", async () => {
  const work = await workspace("?share=view");
  await work.submit("whoami");
  work.type("kubectl g");
  assert.equal(work.key("l", {ctrlKey: true}), true);
  assert.equal(work.get("output").children.length, 0);
  assert.equal(work.get("query").value, "kubectl g");
  assert.equal(work.key("ArrowUp"), true);
  assert.equal(work.get("query").value, "whoami");
});

test("Ctrl+C aborts a private read and ignores late output even after another command", async () => {
  const work = await workspace("?mode=private");
  const inFlight = work.delayInventory();
  const finishing = work.submit("kubectl get pods");
  assert.ok(inFlight.signal);
  assert.equal(work.key("c", {ctrlKey: true}), true);
  assert.equal(inFlight.signal.aborted, true);
  const next = await work.submit("whoami");
  assert.match(next, /viewer/);
  inFlight.respond();
  const settled = await finishing;
  assert.match(settled, /\^C/);
  assert.doesNotMatch(settled, /api-0|refresh private Pods/);
});

test("Ctrl+C releases a pending public query and drops the stale iframe reply", async () => {
  const work = await workspace("?share=view");
  const old = work.submit("kubectl get pods");
  assert.equal(work.publicQueries.length, 1);
  assert.equal(work.key("c", {ctrlKey: true}), true);
  const current = work.submit("kubectl get pods");
  assert.equal(work.publicQueries.length, 2);
  work.resolvePublic(work.publicQueries[0], "stale");
  work.resolvePublic(work.publicQueries[1], "fresh");
  await old;
  const output = await current;
  assert.match(output, /\^C|fresh/);
  assert.match(output, /fresh/);
  assert.doesNotMatch(output, /stale|Waiting for the public inventory/);
  assert.deepEqual(work.requests, []);
});
