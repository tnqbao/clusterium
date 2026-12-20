import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { runInNewContext } from "node:vm";

// Run the shipped shell and submit handler, not a second command parser. The
// only network responses are the fixture Viewer session and one Pod.
type ClickEvent = {target: Element; button: number; detail: number; ctrlKey?: boolean; preventDefault?(): void;};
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
  onchange?: () => void;
  onkeydown?: (event: KeyEvent) => void;
  textContent = "";
  children: Element[] = [];
  dataset = {};
  lastElementChild = { textContent: "" };
  hidden = true;
  inert = false;
  offsetHeight = 0;
  scrollTop = 0;
  scrollHeight = 0;
  open = false;
  scrollIntoView() {}
  attrs = new Map<string, string>();
  classList = { toggle() {} };
  focus() {}
  contains(other: Element | null): boolean { return other === this || this.children.some(child => child.contains(other)); }
  showModal() { this.open = true; }
  close() { this.open = false; }
  download = "";
  href = "";
  click() {}
  interactive = false;
  closest() { return this.interactive ? this : null; }
  onclick?: (event?: ClickEvent) => void;
  onsubmit?: (event: { preventDefault(): void }) => Promise<void>;
  setAttribute(name: string, value: string) { this.attrs.set(name, value); }
  addEventListener() {}
  checked = false;
  disabled = false;
  querySelectorAll(selector = ""): Element[] {
    if (selector === "input:checked") return this.children.flatMap(label => label.children.filter(input => input.checked));

    return [];
  }
  querySelector() { return new Element(); }
  remove() {}
  append(...nodes: Element[]) { this.children.push(...nodes); }
  replaceChildren(...nodes: Element[]) { this.children = nodes; }
  insertRow() { const row = new Element(); this.append(row); return row; }
  createTHead() { return this.insertRow(); }
  createTBody() { return this.insertRow(); }
  content(): string { return [this.textContent, ...this.children.map(node => node.content())].join(" "); }
}

const logFixture = [
  '2026-12-20T00:00:00.123456789Z {"level":"warn","msg":"sample log","request_id":"fixture-only"}',
  '{"time":1797724800000,"level":50,"message":"standalone JSON"}',
  '2026-12-20T00:00:02Z ERROR plain log',
  '2026-12-20T00:00:03Z {"level":"bad"',
  '<div>literal text</div>',
].join("\n") + "\n";

type FixtureCall = {url: string; body?: string; method: string; headers: Record<string,string>};
type FixtureResponse = {status: number; data?: unknown; actionError?: string};
async function workspace(search: string, options: {pathname?: string; admin?: boolean; display?: string; reply?: (call: FixtureCall) => FixtureResponse | undefined} = {}) {
  const script = await readFile(new URL("../private-console/app.js", import.meta.url), "utf8");
  const shell = await readFile(new URL("../private-console/index.html", import.meta.url), "utf8");
  const embeddedDiagnostics = shell.match(/<script type="application\/json" id="diagnostics-copy">([\s\S]*?)<\/script>/)![1];
  const elements = new Map<string, Element>();
  let focused: Element;
  function focusable() {
    const element = new Element();
    element.focus = () => { focused = element; };
    return element;
  }
  function get(id: string) {
    if (!elements.has(id)) elements.set(id, focusable());
    return elements.get(id)!;
  }
  get("diagnostics-copy").textContent = embeddedDiagnostics;
  focused = get("query");
  get("dock").append(get("query"), get("output"));
  get("dock").inert = true;
  get("terminal-dock").dataset = {mode: "closed"};
  const selector = get("container");
  Object.assign(selector, {
    add(option: Element) { selector.append(option); if (selector.children.length === 1) selector.value = option.value; },
    replaceChildren() { selector.children = []; selector.value = ""; },
  });
  const viewport = {
    matches: false,
    change: () => {},
    addEventListener(type: string, fn: () => void) { if (type === "change") this.change = fn; },
  };
  const requests: string[] = [];
  const calls: FixtureCall[] = [];
  const navigations: string[] = [];
  let pageSelection = "";
  let holdInventory: ((signal: AbortSignal) => Promise<void>) | undefined;
  const publicQueries: number[] = [];
  const dockMessages: {mode: string; inset: number}[] = [];
  let syncInset = () => {};
  let onMessage: (event: object) => void;
  let popstate: () => void;
  const route = {
    pathname: options.pathname ?? "/", search, hash: "", origin: "https://console.example.org",
    assign(url: string) { navigations.push(url); },
    replace(url: string) { navigations.push(url); },
  };
  const settingsReads: number[] = [];
  const downloads: Blob[] = [];
  const downloadLinks: Element[] = [];
  const mapWindow = {
    postMessage(data: {type: string; id: number; mode: string; inset: number; theme: string}) {
      if (data.type === "clusterium:display") themes.push(data.theme);
      if (data.type === "clusterium:map-settings") settingsReads.push(data.id);
      if (data.type === "clusterium:public-pods") publicQueries.push(data.id);
      if (data.type === "clusterium:terminal-dock") dockMessages.push({mode: data.mode, inset: data.inset});
    },
  };
  Object.assign(get("map"), {contentWindow: mapWindow});
  const session = { login: options.admin ? "admin" : "viewer", admin: options.admin === true, namespaces: ["storefront"], logControls: ["load", "dock", "inspector"] };
  const items = [{ uid: "id-1", namespace: "storefront", name: "api-0", phase: "Running",
    node_name: "worker-east", containers: [{ name: "api", ready: true, restarts: 7 }] }];
  const sectionLink = focusable();
  sectionLink.dataset = {settingsSection: "appearance"};
  get("settings-section-links").querySelectorAll = () => [sectionLink];
  const themes: string[] = [];
  let display = options.display ?? "{}";
  const documentElement = {dataset: {} as Record<string,string>};
  runInNewContext(script, {
    localStorage: {getItem: () => display, setItem: (_: string, value: string) => { display = value; }},
    URLSearchParams, Blob, URL: class extends URL {
      static createObjectURL(blob: Blob) { downloads.push(blob); return "blob:test"; }
      static revokeObjectURL() {}
    }, AbortController, AbortSignal, TextEncoder, TextDecoder, Date, clearTimeout, setTimeout,
    Option: class extends Element {
      constructor(label: string, value: string) { super(); this.textContent = label; this.value = value; }
    },
    location: route,
    history: {
      state: null as unknown,
      pushState(state: unknown, _: string, path: string) { this.replaceState(state, _, path); },
      replaceState(state: unknown, _: string, path: string) {
        this.state = state;
        navigations.push(path);
        route.pathname = path.split(/[?#]/)[0];
        route.hash = path.includes("#") ? "#" + path.split("#")[1] : "";
      },
      back() { route.pathname = "/"; popstate(); },
      go(delta: number) { assert.equal(delta, -2); this.back(); },
    },
    window: { getSelection: () => pageSelection, matchMedia: () => viewport,
      ResizeObserver: class {
        constructor(fn: () => void) { syncInset = fn; }
        observe() {}
      },
      addEventListener(type: string, handler: (event: object) => void) {
        if (type === "message") onMessage = handler;
        if (type === "popstate") popstate = () => handler({});
      },
    },
    document: {
      get activeElement() { return focused; }, documentElement,
      getElementById: get, querySelector: get, querySelectorAll: () => [], addEventListener() {},
      createElement: focusable, createTextNode: () => new Element(),
      body: {append: (anchor: Element) => { downloadLinks.push(anchor); }},
    },
    fetch: async (url: string, {signal, method, body, headers}: FixtureCall & {signal: AbortSignal}) => {
      requests.push(url);
      const call = {url, method, body, headers};
      calls.push(call);
      const custom = options.reply?.(call);
      if (custom) return {status: custom.status, ok: custom.status < 300, json: async () => custom.data,
        headers: {get(name: string) { return name === "X-Clusterium-Action-Error" ? custom.actionError ?? null : null; }},
      };
      if (url.endsWith("/pods") && holdInventory) {
        const wait = holdInventory;
        holdInventory = undefined;
        await wait(signal);
      }
      if (url.includes("/logs?")) {
        const line = new TextEncoder().encode(logFixture);
        return {
          ok: true,
          headers: new Headers({"Content-Type": "text/plain; charset=utf-8"}),
          body: new ReadableStream({start(controller) { controller.enqueue(line); controller.close(); }}),
        };
      }
      return { ok: true, json: async () => url.endsWith("/session") ? session : { items } };
    },
  });
  await new Promise<void>(resolve => setImmediate(resolve));
  return {
    get, requests, calls, navigations, publicQueries, dockMessages, settingsReads, downloads, downloadLinks, documentElement, themes, sectionLink,
    display: () => display,
    clickLink(id: string, ctrlKey = false) {
      let prevented = false;
      get(id).onclick!({target: get(id), button: 0, detail: 1, ctrlKey, preventDefault() { prevented = true; }});
      return prevented;
    },
    mapMessage(data: object) { onMessage({origin: route.origin, source: mapWindow, data}); },
    navigate(pathname: string) { route.pathname = pathname; popstate(); },
    focused: () => focused,
    resizeInset(height: number) { get("terminal-inset").offsetHeight = height; syncInset(); },
    setMobile(matches: boolean) { viewport.matches = matches; viewport.change(); },
    selectPage(text: string) { pageSelection = text; },
    clickDock(target: Element, extra: Partial<ClickEvent> = {}) {
      get("dock").onclick!({target, button: 0, detail: 1, ...extra});
    },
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

test("map Pod selection loads current logs once, using the verified inventory and container", async () => {
  const work = await workspace("?mode=private");
  const select = {type: "clusterium:pod-selected", uid: "id-1", namespace: "storefront"};
  work.mapMessage({...select, namespace: "not-allowed"});
  work.mapMessage(select);
  work.mapMessage(select);
  const reads = work.calls.filter(call => call.url.includes("/logs?"));
  assert.equal(reads.length, 1);
  assert.equal(reads[0].method, "GET");
  const url = new URL(reads[0].url, "https://console.example.org");
  assert.equal(url.pathname, "/ops/private-console/v1/namespaces/storefront/pods/api-0/logs");
  assert.deepEqual(Object.fromEntries(url.searchParams), {uid: "id-1", container: "api", previous: "false"});
  assert.equal(work.get("logs").hidden, false);
  await new Promise<void>(resolve => setImmediate(resolve));
  const rows = work.get("log-body").children;
  assert.equal(rows.length, 5);
  assert.deepEqual(Array.from(rows[0].children, cell => cell.textContent), ["1", "00:00:00.123", "WARN", "sample log"]);
  assert.equal(rows[1].children[2].textContent, "ERROR");
  assert.equal(rows[1].children[3].textContent, "standalone JSON");
  assert.equal(rows[2].children[3].textContent, "plain log");
  assert.equal(rows[3].children[3].textContent, '{"level":"bad"');
  assert.equal(rows[4].children[3].textContent, "<div>literal text</div>");
  work.get("raw-log").checked = true;
  work.get("raw-log").onchange?.();
  assert.equal(work.get("log-raw-output").children.map(row => row.textContent).join(""), logFixture);
  assert.equal(work.calls.filter(call => call.url.includes("/logs?")).length, 1);
});

test("switching the diagnostics language retains the loaded log and overview", async () => {
  const work = await workspace("?mode=private");
  work.mapMessage({type: "clusterium:pod-selected", uid: "id-1", namespace: "storefront"});
  await new Promise<void>(resolve => setImmediate(resolve));
  const rows = work.get("log-body").children;
  const initialCalls = work.calls.length;
  const language = work.get("language");
  assert.match(work.get("log-note").textContent, /^Current/);
  assert.match(work.get("pod-summary").content(), /Status.*Ready.*Restarts/);

  language.value = "vi";
  language.onchange?.();
  assert.equal(work.get("load").textContent, "Tải log");
  assert.match(work.get("log-note").textContent, /^Hiện tại/);
  assert.match(work.get("pod-summary").content(), /Trạng thái.*Sẵn sàng.*Lần khởi động lại/);
  assert.equal(work.get("log-body").children, rows);
  assert.equal(work.get("logs").hidden, false);
  assert.equal(work.calls.length, initialCalls);

  language.value = "en";
  language.onchange?.();
  assert.equal(work.get("load").textContent, "Load logs");
  assert.match(work.get("log-note").textContent, /^Current/);
  assert.equal(work.calls.length, initialCalls);
});

test("map Pod selection never requests logs without permission", async () => {
  const work = await workspace("?mode=private", {
    reply: call => call.url.endsWith("/session") ? {status: 200, data: {
      login: "scoped", namespaces: ["storefront"], permissions: ["pods"], logControls: ["load", "inspector"],
    }} : undefined,
  });
  work.mapMessage({type: "clusterium:pod-selected", uid: "id-1", namespace: "storefront"});
  assert.equal(work.get("info").hidden, false);
  assert.equal(work.get("logs").hidden, true);
  assert.equal(work.calls.some(call => call.url.includes("/logs?")), false);
});

test("Settings is a separate route; Back and Forward preserve the terminal", async () => {
  const work = await workspace("?mode=private");
  const get = work.get;
  get("toggle").onclick!();
  get("open-settings").onclick!();
  assert.deepEqual(work.navigations, ["/settings?mode=private"]);
  assert.equal(get("settings").hidden, false);
  assert.equal(get("settings").open, false);
  assert.equal(get("workspace").hidden, true);
  assert.equal(get("terminal-dock").hidden, true);
  assert.equal(work.focused(), get("settings-title"));

  get("close-settings").onclick!();
  assert.equal(get("workspace").hidden, false);
  assert.equal(get("terminal-dock").hidden, false);
  assert.equal(work.focused(), get("open-settings"));
  work.type("kubectl get pods");
  work.navigate("/settings");
  assert.equal(get("settings").hidden, false);
  work.navigate("/");
  assert.equal(get("settings").hidden, true);
  assert.equal(get("query").value, "kubectl get pods");
});

test("Settings sidebar keeps mode, switches to a dedicated access route, and exits to the map", async () => {
  const work = await workspace("?share=view");
  const get = work.get;
  get("open-settings").onclick!();
  assert.equal(get("settings-general-page").hidden, false);
  assert.equal(get("settings-access-page").hidden, true);
  assert.equal(get("settings-access-link").href, "/settings/access?share=view");
  assert.equal(work.clickLink("settings-access-link", true), false, "preserve modified clicks");
  assert.equal(work.clickLink("settings-access-link"), true);
  assert.equal(work.navigations.at(-1), "/settings/access?share=view");
  assert.equal(get("settings-general-page").hidden, true);
  assert.equal(get("settings-access-page").hidden, false);
  assert.equal(get("settings-access-link").attrs.get("aria-current"), "page");
  assert.equal(get("settings-title").textContent, "Users & Access");
  assert.equal(get("settings-access-empty").hidden, false);
  assert.deepEqual(work.requests, [], "shared links never make access API requests");
  get("close-settings").onclick!();
  assert.equal(get("workspace").hidden, false);
});

test("Settings subsection stays on General and focuses its section", async () => {
  const work = await workspace("?mode=guest", {pathname: "/settings"});
  let handled = false;
  work.sectionLink.onclick!({target: work.sectionLink, button: 0, detail: 1, preventDefault() { handled = true; }});
  assert.equal(handled, true);
  assert.equal(work.navigations.at(-1), "/settings?mode=guest#appearance");
  assert.equal(work.sectionLink.attrs.get("aria-current"), "location");
  assert.equal(work.focused(), work.get("appearance"));
  work.navigate("/");
});

test("Website theme selection is browser-local, restored on reload, and validated", async () => {
  const work = await workspace("?mode=guest", {pathname: "/settings"});
  assert.equal(work.documentElement.dataset.consoleTheme, "console");
  work.get("theme-contrast").onclick!();
  assert.equal(work.documentElement.dataset.consoleTheme, "contrast");
  assert.equal(work.get("theme-contrast").attrs.get("aria-pressed"), "true");
  assert.equal(work.get("theme-console").attrs.get("aria-pressed"), "false");
  assert.equal(work.themes.at(-1), "contrast");
  for (const theme of ["landing", "dusk", "sand"]) {
    work.get("theme-" + theme).onclick!();
    assert.equal(work.documentElement.dataset.consoleTheme, theme);
    assert.equal(work.get("theme-" + theme).attrs.get("aria-pressed"), "true");
    assert.equal(work.themes.at(-1), theme);
  }
  work.get("theme-contrast").onclick!();
  const reloaded = await workspace("?mode=guest", {display: work.display()});
  assert.equal(reloaded.documentElement.dataset.consoleTheme, "contrast");
  const invalid = await workspace("?mode=guest", {display: '{"theme":"unknown"}'});
  assert.equal(invalid.documentElement.dataset.consoleTheme, "console");
  assert.deepEqual(work.requests, []);
  work.navigate("/");
});

test("Settings deep links wait for the map, preserve shared mode and ignore stale mapping replies", async () => {
  const work = await workspace("?share=view", {pathname: "/settings"});
  assert.equal(work.get("settings").hidden, false);
  work.mapMessage({type: "clusterium:map-ready"});
  const [first, second] = work.settingsReads;
  assert.ok(second > first);
  work.mapMessage({type: "clusterium:map-settings-result", id: first, text: "stale"});
  assert.equal(work.get("settings-map-draft").value, "");
  work.mapMessage({type: "clusterium:map-settings-result", id: second, text: "{}"});
  assert.equal(work.get("settings-map-draft").value, "{}");
  work.get("close-settings").onclick!();
  assert.deepEqual(work.navigations, ["/?share=view"]);
  assert.equal(work.get("settings").hidden, true);
  assert.deepEqual(work.requests, []);
});

test("capture control is absent in public, shared and viewer settings, and never follows map visibility", async () => {
  for (const search of ["", "?share=view&mode=private", "?mode=private"]) {
    const work = await workspace(search, {pathname: "/settings"});
    assert.equal(work.get("capture-control").hidden, true);
    work.get("show-traffic").onclick!();
    work.get("capture-refresh").onclick!();
    assert.ok(!work.requests.some(url => url.includes("traffic-capture") || url.includes("/agents")));
    work.navigate("/");
  }
});

test("capture changes require inline confirmation and distinguish requested state from recent node reports", async () => {
  const path = "/ops/private-console/v1/traffic-capture";
  const work = await workspace("?mode=private", {admin: true, reply: ({url, method}) => {
    if (url === path) return {status: 200, data: {enabled: method === "GET", resourceVersion: method === "GET" ? "v7" : "v8"}};
    if (url === "/api/v1/agents?limit=100") {
      const report = (node: string, capability: string, age: number) => ({
        node, capability, last_seen: new Date(Date.now() - age).toISOString(),
      });
      const items = [
        report("a", "paused", 4000), report("a", "ebpf:cgroup_skb", 100),
        report("b", "draining", 100), report("c", "paused", 100),
        report("gone", "paused", 80_000),
      ];

      return {status: 200, data: {items, total: items.length, offset: 0}};
    }
  }});
  assert.ok(!work.requests.includes(path));
  work.get("open-settings").onclick!();
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(work.get("capture-target").textContent, "Requested: on");
  assert.match(work.get("capture-observed").textContent, /1 capturing, 1 paused, 1 other/);
  const writes = () => work.calls.filter(call => call.method === "PUT");
  work.get("show-traffic").onclick!();
  work.get("capture-change").onclick!();
  assert.match(work.get("capture-question").textContent, /Pause/);
  work.get("capture-cancel").onclick!();
  work.get("capture-confirm").onclick!();
  assert.equal(writes().length, 0);
  work.get("capture-change").onclick!();
  await work.get("capture-confirm").onclick!();
  assert.equal(writes().length, 1);
  assert.equal(writes()[0].url, path);
  assert.equal(writes()[0].headers["X-Clusterium-Console"], "1");
  assert.equal(writes()[0].headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(writes()[0].body!), {enabled: false, resourceVersion: "v7"});
  assert.equal(work.get("capture-target").textContent, "Requested: paused");
  assert.match(work.get("capture-observed").textContent, /Cluster-wide status unverified/);
  work.get("capture-change").onclick!();
  work.navigate("/");
  assert.equal(work.get("capture-control").hidden, true);
  work.get("capture-confirm").onclick!();
  assert.equal(writes().length, 1);
});

test("capture confirmation waits for new reports and expires the oldest heartbeat without polling", async t => {
  const start = Date.now();
  t.mock.timers.enable({apis: ["Date", "setTimeout"], now: start});
  let enabled = true;
  let version = "v1";
  let seen = start - 59_000;
  const work = await workspace("?mode=private", {pathname: "/settings", admin: true, reply: ({url, method}) => {
    if (url.endsWith("/traffic-capture")) {
      if (method === "PUT") { enabled = false; version = "v2"; }

      return {status: 200, data: {enabled, resourceVersion: version}};
    }
    if (url.includes("/agents")) {
      const items = [
        {node: "worker", capability: "paused", last_seen: new Date(seen).toISOString()},
        {node: "other", capability: "draining", last_seen: new Date(start).toISOString()},
      ];

      return {status: 200, data: {items, total: items.length, offset: 0}};
    }
  }});
  const reports = () => work.get("capture-observed").textContent;
  assert.match(reports(), /1 paused.*Cluster-wide status unverified/);
  const reads = work.requests.length;
  t.mock.timers.tick(1_000);
  assert.equal(reports(), "Cluster-wide status unverified.");
  assert.match(work.get("capture-feedback").textContent, /Reports expired/);
  assert.equal(work.requests.length, reads);

  seen = Date.now();
  work.get("capture-change").onclick!();
  await work.get("capture-confirm").onclick!();
  assert.equal(work.get("capture-target").textContent, "Requested: paused");
  assert.match(work.get("capture-feedback").textContent, /Awaiting fresh reports/);
  assert.equal(reports(), "Cluster-wide status unverified.");
  t.mock.timers.tick(10);
  await work.get("capture-refresh").onclick!();
  assert.equal(reports(), "Cluster-wide status unverified.");
  seen = Date.now();
  await work.get("capture-refresh").onclick!();
  assert.match(reports(), /1 paused.*Cluster-wide status unverified/);

  version = "v3";
  enabled = true;
  await work.get("capture-refresh").onclick!();
  assert.equal(reports(), "Cluster-wide status unverified.");
  work.navigate("/");
});

test("capture settings reject stale writes and hide the action when the control is unavailable", async () => {
  let status = 200;
  const work = await workspace("?mode=private", {pathname: "/settings", admin: true, reply: ({url, method}) => {
    if (url.endsWith("/traffic-capture")) return {status: method === "PUT" ? 409 : status,
      data: {enabled: false, resourceVersion: "opaque"}};
    if (url.includes("/agents")) return {status: 503};
  }});
  assert.equal(work.get("capture-observed").textContent, "Cluster-wide status unverified.");
  work.get("capture-change").onclick!();
  await work.get("capture-confirm").onclick!();
  const change = work.calls.find(call => call.method === "PUT");
  assert.deepEqual(JSON.parse(change!.body!), {enabled: true, resourceVersion: "opaque"});
  assert.match(work.get("capture-feedback").textContent, /Another change/);
  assert.equal(work.get("capture-change").hidden, true);
  status = 503;
  await work.get("capture-refresh").onclick!();
  assert.match(work.get("capture-feedback").textContent, /not configured/);
  assert.equal(work.get("capture-change").hidden, true);
  work.navigate("/");
});

test("Settings export suppresses uncommitted, unknown and credential fields", async () => {
  const work = await workspace("?mode=private", {admin: true, pathname: "/settings", reply({url}) {
    if (url.endsWith("/settings-export")) return {status: 200, data: {
      version: 1, namespaces: ["storefront"], controlConfigured: true,
      scopedReadsEnabled: true, viewerLogSupport: true, password: "SENSITIVE",
      workloadGrants: [{kind: "deployment", namespace: "storefront", name: "api", action: "restart", token: "SENSITIVE"}],
    }};
    if (url.endsWith("/keys")) return {status: 200, data: {items: [{
      id: "SENSITIVE", name: "auditor", namespaces: ["storefront"], permissions: ["pods", "logs", "SENSITIVE"],
      key: "SENSITIVE", digest: "SENSITIVE",
    }]}};
    if (url.endsWith("/traffic-capture")) return {status: 200, data: {enabled: true, resourceVersion: "SENSITIVE"}};
  }});
  assert.equal(work.get("settings-export").hidden, false);
  work.mapMessage({type: "clusterium:map-settings-result", id: work.settingsReads.at(-1), style: "simple", text: JSON.stringify({
    version: 1, kubeconfig: "SENSITIVE", hiddenKinds: ["pod", "SENSITIVE"], hiddenTypes: ["database"],
    hiddenAssets: ["database"], typeAssets: {application: "application", database: "warehouse"}, defaultTypes: ["application"],
    objects: {
      automatic: {name: "SENSITIVE", asset: "database", autoAsset: "database"},
      customized: {name: "SENSITIVE", hidden: true, asset: "warehouse"},
    },
  })});
  work.get("settings-map-draft").value = "SENSITIVE";
  await work.get("settings-export-download").onclick!();
  assert.equal(work.downloads.length, 1);
  assert.equal(work.downloadLinks[0].download, "clusterium-settings.json");
  const file = await work.downloads[0].text();
  assert.doesNotMatch(file, /SENSITIVE|automatic|password|token|digest|kubeconfig/);
  assert.deepEqual(JSON.parse(file), {
    schema: "clusterium-settings",
    version: 1,
    console: {namespaces: ["storefront"], viewerLogSupport: true, controlConfigured: true, scopedReadsEnabled: true,
      workloadGrants: [{kind: "deployment", namespace: "storefront", name: "api", action: "restart"}]},
    browser: {language: "en", showTraffic: true, mappingAvailable: true, map: {style: "simple", config: {
      version: 1, hiddenKinds: ["pod"], hiddenTypes: ["database"], hiddenAssets: ["database"],
      typeAssets: {database: "warehouse"}, objects: {customized: {hidden: true, asset: "warehouse"}},
    }}},
    clusterCapture: {requestedEnabled: true},
    delegatedGrants: [{name: "auditor", namespaces: ["storefront"], permissions: ["pods", "logs"]}],
  });
});

test("Settings export requires server authorization and can omit an unavailable map", async () => {
  const guest = await workspace("?share=view", {pathname: "/settings"});
  await guest.get("settings-export-download").onclick!();
  assert.equal(guest.get("settings-export").hidden, true);
  assert.deepEqual(guest.requests, []);
  guest.navigate("/");

  let allowed = false;
  const owner = await workspace("?mode=private", {admin: true, pathname: "/settings", reply({url}) {
    if (url.endsWith("/settings-export")) return allowed
      ? {status: 200, data: {version: 1, namespaces: ["storefront"], workloadGrants: []}} : {status: 403};
    if (url.endsWith("/traffic-capture")) return {status: 403};
    if (url.endsWith("/keys")) return {status: 404};
  }});
  await owner.get("settings-export-download").onclick!();
  assert.equal(owner.downloads.length, 0);
  allowed = true;
  await owner.get("settings-export-download").onclick!();
  const file = JSON.parse(await owner.downloads[0].text());
  assert.equal(file.browser.mappingAvailable, false);
  assert.equal(file.browser.map, undefined);
  assert.equal(file.clusterCapture, undefined);
  owner.navigate("/");
});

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

test("describe Pod shows read-only inventory metadata and per-container state", async () => {
  const work = await workspace("?mode=private");
  const output = await work.submit("kubectl describe pod api-0 -n storefront");
  assert.match(output, /storefront\/api-0 .*Node: worker-east .*UID: id-1 .*Containers: api · Ready · Restarts: 7/);
  assert.equal(work.calls.some(call => call.url.includes("/logs?") || call.method !== "GET"), false);
});

test("owner keys are scoped before issue, disclosed once, and cleared on Back", async () => {
  const item = {id: "0".repeat(32), name: "support", namespaces: ["storefront"], permissions: ["pods", "logs"], expiresAt: "2030-01-01T01:00:00Z"};
  const raw = "a".repeat(64);
  let issued = false;
  const work = await workspace("?mode=private", {pathname: "/settings/access", reply(call) {
    if (call.url.endsWith("/session")) return {status: 200, data: {login: "admin", admin: true, keyManagement: true, namespaces: item.namespaces}};
    if (!call.url.endsWith("/keys")) return;
    if (call.method === "GET") return {status: 200, data: {
      namespaces: ["storefront", "billing"], permissions: ["pods", "logs", "events"], items: issued ? [item] : [],
    }};
    if (call.method === "DELETE") return {status: 204};
    issued = true;

    return {status: 200, data: {key: raw, item}};
  }});
  const get = work.get;
  assert.equal(get("access-keys").hidden, false);
  get("key-name").value = item.name;
  get("key-hours").value = "12";
  const grant = get("key-grant");
  await grant.onsubmit!({ preventDefault() {} });
  assert.equal(issued, false);
  assert.match(get("keys-note").textContent, /namespace/);
  const pods = get("key-permissions").children[0].children[0];
  assert.equal(pods.checked && pods.disabled, true);
  get("key-scopes").children[0].children[0].checked = true;
  get("key-permissions").children[1].children[0].checked = true;
  await grant.onsubmit!({ preventDefault() {} });
  const post = work.calls.find(call => call.method === "POST")!;
  assert.equal(post.url, "/ops/private-console/v1/keys");
  assert.equal(post.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(post.body!), {name: item.name, ttlHours: 12, namespaces: item.namespaces, permissions: item.permissions});
  assert.equal(get("issued-value").textContent, raw);
  assert.ok(!get("output").content().includes(raw));
  assert.ok(!JSON.stringify(work.calls).includes(raw));
  work.navigate("/");
  assert.equal(get("issued-value").textContent, "");
  assert.equal(get("access-keys").hidden, true);
  work.navigate("/settings/access");
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(get("issued-value").textContent, "");
  assert.ok(get("key-list").content().includes(item.name));
  const confirm = get("key-list").children[0].children[2];
  await confirm.children[2].onclick!();
  const revoke = work.calls.find(call => call.method === "DELETE")!;
  assert.deepEqual(JSON.parse(revoke.body!), {id: item.id});
  work.navigate("/");
});

test("a scoped key gets only its allowed reads, not owner, write or log controls", async () => {
  const work = await workspace("?mode=private", {reply(call) {
    if (call.url.endsWith("/session")) return {status: 200, data: {
      login: "scoped", admin: false, keyManagement: true, namespaces: ["storefront"],
      permissions: ["pods", "events"], logControls: ["load", "dock"],
    }};
    if (call.url.endsWith("/auth/key")) return {status: 204};
  }});
  work.navigate("/settings/access");
  assert.equal(work.get("access-keys").hidden, true);
  work.navigate("/");
  const help = await work.submit("help");
  assert.match(help, /kubectl get events -n NAMESPACE/);
  assert.match(help, /clusterium logout/);
  assert.doesNotMatch(help, /kubectl (logs|scale|rollout|get (deployments|services))|update-key|init-key/);
  assert.equal(work.get("log-dock-slot").children.length, 0);
  const before = work.requests.length;
  await work.submit("kubectl get services -n storefront");
  await work.submit("kubectl scale deployment api --replicas=2 -n storefront");
  await work.submit("kubectl get events -n billing");
  assert.equal(work.requests.length, before);
  await work.submit("kubectl get events -n storefront");
  assert.equal(work.requests.at(-1), "/ops/private-console/v1/namespaces/storefront/events");
  await work.submit("clusterium logout");
  assert.equal(work.calls.at(-1)?.url, "/ops/auth/key");
  assert.equal(work.calls.at(-1)?.method, "DELETE");
});

test("a shared workspace does not request Viewer data or create log controls", async () => {
  const work = await workspace("?share=view&mode=private");
  assert.match(await work.submit("kubectl logs api-0"), /not available in the shared view/);
  assert.equal(work.get("log-dock-slot").children.length, 0);
  assert.deepEqual(work.requests, []);
});

test("dock retargets rapidly, restores expanded mode and retains the transcript and draft", async () => {
  const work = await workspace("");
  const mode = () => (work.get("terminal-dock").dataset as {mode: string}).mode;
  const toggle = work.get("toggle");
  const dock = work.get("dock");
  const query = work.get("query");
  assert.equal(mode(), "closed");
  assert.equal(dock.inert, true);
  toggle.onclick!();
  assert.equal(mode(), "compact");
  assert.equal(toggle.attrs.get("aria-expanded"), "true");
  assert.equal(work.focused(), query);
  assert.equal(dock.inert, false);
  await work.submit("whoami");
  work.type("kubectl get po");
  work.get("terminal-expand").onclick!();
  assert.equal(mode(), "expanded");
  assert.equal(work.get("terminal-expand").attrs.get("aria-pressed"), "true");
  assert.equal(work.key("Escape"), true);
  assert.equal(mode(), "closed");
  assert.equal(toggle.attrs.get("aria-expanded"), "false");
  assert.equal(dock.attrs.get("aria-hidden"), "true");
  assert.equal(dock.inert, true);
  assert.equal(work.focused(), toggle);
  toggle.onclick!();
  toggle.onclick!();
  toggle.onclick!();
  assert.equal(mode(), "expanded");
  assert.equal(work.focused(), query);
  assert.equal(dock.attrs.get("aria-hidden"), "false");
  assert.equal(query.value, "kubectl get po");
  assert.match(work.get("output").content(), /guest/);
  assert.deepEqual(work.dockMessages.map(message => message.mode), ["compact", "expanded", "closed", "expanded", "closed", "expanded"]);
  work.resizeInset(320);
  work.resizeInset(320);
  assert.equal(work.dockMessages.length, 7);
  assert.deepEqual(work.dockMessages.at(-1), {mode: "expanded", inset: 320});
});

test("opening mobile logs closes the tray without stealing focus", async () => {
  const work = await workspace("?mode=private");
  const toggle = work.get("toggle");
  const sideButton = work.get("log-dock-slot").children[0];
  toggle.onclick!();
  const mode = work.get("terminal-dock").dataset as {mode: string};
  work.setMobile(true);
  sideButton.focus();
  sideButton.onclick!();
  assert.equal(mode.mode, "closed");
  assert.equal(work.get("side").hidden, false);
  assert.equal(work.focused(), sideButton);
  toggle.onclick!();
  assert.equal(mode.mode, "compact");
  assert.equal(work.get("side").hidden, true);
  assert.equal(work.focused(), work.get("query"));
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

test("terminal opens the key sign-in page without sending or retaining inline credentials", async () => {
  const guest = await workspace("?mode=guest");
  await guest.submit("clusterium login");
  assert.deepEqual(guest.navigations, ["/sign-in?method=key"]);
  assert.deepEqual(guest.requests, []);

  const key = "a".repeat(64);
  const accidentalPaste = await workspace("?mode=guest");
  assert.equal(accidentalPaste.type("clusterium login " + key), "");
  assert.equal(accidentalPaste.get("query").value, "");
  assert.equal(accidentalPaste.key("ArrowUp"), false);
  assert.deepEqual(accidentalPaste.requests, []);
  assert.deepEqual(accidentalPaste.navigations, ["/sign-in?method=key"]);
  assert.doesNotMatch(accidentalPaste.get("output").content(), /a{64}/);
});

test("guest, share and Viewer cannot open privileged resources or prepare writes", async () => {
  for (const search of ["", "?mode=private", "?mode=private&share=view"]) {
    const work = await workspace(search);
    const requests = work.requests.length;
    assert.match(await work.submit("kubectl get events -n storefront"), /Admin access required/);
    assert.match(await work.submit("kubectl rollout restart deployment api -n storefront"), /Admin access required/);
    assert.match(await work.submit("kubectl rollout restart statefulset/postgresql-test -n storefront"), /Admin access required/);
    assert.match(await work.submit("kubectl scale deployment api --replicas=3 -n storefront"), /Admin access required/);
    assert.equal(work.requests.length, requests);
    if (search.includes("share")) {
      assert.match(await work.submit("clusterium login"), /unavailable in the shared view/);
      assert.deepEqual(work.navigations, []);
    }
  }
});

function scaleFixture(call: FixtureCall, overrides = {}): FixtureResponse | undefined {
  if (call.url.endsWith("/prepare")) return {status: 200, data: {
    ...JSON.parse(call.body!), confirmation: "f".repeat(64), currentReplicas: 2,
    expiresAt: new Date(Date.now() + 30000).toISOString(), ...overrides,
  }};
  if (call.url.endsWith("/confirm")) return {status: 200, data: {
    accepted: true, action: "scale", namespace: "storefront", name: "api", replicas: 3,
  }};
}
const scale = "kubectl scale deployment api --replicas=3 -n storefront";

test("admin scale preview shows target and current→desired and makes one confirm after user intent", async () => {
  const work = await workspace("?mode=private", {admin: true, reply: scaleFixture});
  assert.equal(work.get("terminal-role").textContent, "Admin");
  const canceled = work.submit(scale);
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(work.get("admin-confirm").open, true);
  assert.equal(work.get("admin-confirm-target").textContent, "Deployment storefront/api");
  assert.match(work.get("admin-confirm-impact").textContent, /2 → 3/);
  assert.equal(work.calls.filter(call => call.url.endsWith("/confirm")).length, 0);
  work.get("admin-confirm-cancel").onclick!();
  assert.match(await canceled, /No change sent/);
  assert.equal(work.calls.filter(call => call.url.endsWith("/confirm")).length, 0);

  const accepted = work.submit(scale);
  await new Promise<void>(resolve => setImmediate(resolve));
  const confirm = work.get("admin-confirm-form").onsubmit!;
  await confirm({preventDefault() {}});
  await confirm({preventDefault() {}});
  assert.match(await accepted, /Scale accepted/);
  const writes = work.calls.filter(call => call.url.endsWith("/confirm"));
  assert.equal(writes.length, 1);
  assert.deepEqual(JSON.parse(writes[0].body!), {confirmation: "f".repeat(64)});
  assert.doesNotMatch(work.get("output").content(), /f{64}/);
});

const statefulRestart = "kubectl rollout restart statefulset/postgresql-test -n storefront";
function statefulFixture(call: FixtureCall, overrides = {}): FixtureResponse | undefined {
  if (call.url.endsWith("/prepare")) return {status: 200, data: {
    ...JSON.parse(call.body!), confirmation: "f".repeat(64), currentReplicas: 2, replicas: 2,
    expiresAt: new Date(Date.now() + 30000).toISOString(), ...overrides,
  }};
  if (call.url.endsWith("/confirm")) return {status: 200, data: {
    accepted: true, kind: "statefulset", action: "restart", namespace: "storefront", name: "postgresql-test", replicas: 2,
  }};
}

test("StatefulSet restart submits a typed named target and waits for explicit confirmation", async () => {
  const work = await workspace("?mode=private", {admin: true, reply: statefulFixture});
  const waiting = work.submit(statefulRestart);
  await new Promise<void>(resolve => setImmediate(resolve));
  const prepare = work.calls.filter(call => call.url.endsWith("/prepare"));
  assert.deepEqual(prepare.map(call => JSON.parse(call.body!)), [
    {kind:"statefulset", action:"restart", namespace:"storefront", name:"postgresql-test"},
  ]);
  assert.equal(work.get("admin-confirm").open, true);
  assert.equal(work.get("admin-confirm-target").textContent, "StatefulSet storefront/postgresql-test");
  assert.match(work.get("admin-confirm-impact").textContent, /replicas remain 2/i);
  assert.equal(work.calls.filter(call => call.url.endsWith("/confirm")).length, 0);
  await work.get("admin-confirm-form").onsubmit!({preventDefault() {}});
  assert.match(await waiting, /Watch the StatefulSet rollout/);
  assert.deepEqual(work.calls.filter(call => call.url.endsWith("/confirm")).map(call => JSON.parse(call.body!)),
    [{confirmation: "f".repeat(64)}]);
});

test("StatefulSet restart rejects the wrong preview kind, malformed command and unauthorized namespace", async () => {
  const work = await workspace("?mode=private", {admin: true, reply: call => statefulFixture(call, {kind: "deployment"})});
  const requests = work.calls.length;
  assert.match(await work.submit("kubectl rollout restart statefulset postgresql-test -n storefront"), /statefulset\/NAME -n NAMESPACE/);
  assert.match(await work.submit("kubectl rollout restart statefulset/postgresql-test -n other"), /authorized namespace/);
  assert.match(await work.submit("kubectl scale statefulset/postgresql-test --replicas=3 -n storefront"), /Unsupported command/);
  assert.equal(work.calls.length, requests);
  assert.match(await work.submit(statefulRestart), /Could not read/);
  assert.equal(work.get("admin-confirm").open, false);
  assert.equal(work.calls.filter(call => call.url.endsWith("/confirm")).length, 0);
});

test("action failures distinguish missing grant, Kubernetes RBAC and unsupported rollout strategy", async () => {
  for (const [status, actionError, message] of [
    [403, "grant-required", /not enabled for the named target/],
    [403, "rbac-denied", /ServiceAccount permissions/],
    [409, "restart-strategy", /unpartitioned RollingUpdate/],
  ] as const) {
    const work = await workspace("?mode=private", {admin: true, reply: call =>
      call.url.endsWith("/prepare") ? {status, actionError} : undefined});
    assert.match(await work.submit(statefulRestart), message);
    assert.equal(work.get("admin-confirm").open, false);
    assert.equal(work.calls.filter(call => call.url.endsWith("/confirm")).length, 0);
  }
});

test("malformed, mismatched or expired previews cannot be confirmed", async () => {
  for (const patch of [{name: "different"}, {replicas: 4}, {expiresAt: "2000-01-01T00:00:00Z"}]) {
    const work = await workspace("?mode=private", {admin: true, reply: call => scaleFixture(call, patch)});
    assert.match(await work.submit(scale), /Could not read/);
    assert.equal(work.get("admin-confirm").open, false);
    assert.equal(work.calls.filter(call => call.url.endsWith("/confirm")).length, 0);
  }
});

test("Admin read commands use only named resource list paths in an allowed namespace", async () => {
  const work = await workspace("?mode=private", {admin: true, reply: call =>
    /\/(?:deployments|events|services)$/.test(call.url) ? {status: 200, data: {items: []}} : undefined,
  });
  for (const resource of ["deployments", "events", "services"]) {
    assert.match(await work.submit("kubectl get " + resource + " -n storefront"), /No matching resources/);
    assert.match(work.calls.at(-1)!.url, new RegExp("/namespaces/storefront/" + resource + "$"));
    assert.equal(work.calls.at(-1)!.method, "GET");
  }
  const count = work.calls.length;
  assert.match(await work.submit("kubectl get services -n forbidden"), /authorized namespace/);
  assert.match(await work.submit("kubectl scale deployment api --replicas=0 -n storefront"), /Unsupported command/);
  assert.match(await work.submit("kubectl delete deployment api -n storefront"), /Unsupported command/);
  assert.equal(work.calls.length, count);
});

test("Admin asks for operator CLI rotation and logout uses an exact endpoint", async () => {
  const work = await workspace("?mode=private", {admin: true, reply: call =>
    call.url === "/ops/auth/key" ? {status: 204} : undefined,
  });
  const count = work.calls.length;
  assert.match(await work.submit("clusterium update-key"), /clusterium update-key/);
  assert.equal(work.calls.length, count);
  await work.submit("clusterium logout");
  assert.equal(work.calls.at(-1)?.method, "DELETE");
  assert.equal(work.calls.at(-1)?.url, "/ops/auth/key");
  assert.deepEqual(work.navigations, ["/sign-in"]);
});


test("clicking terminal output focuses the active input without stealing selection or control clicks", async () => {
  const work = await workspace("");
  const output = work.get("output");
  const line = new Element();
  output.append(line);
  const query = work.get("query");
  work.clickDock(line);
  work.get("toggle").onclick!();
  work.type("kubectl g");
  const dock = work.get("dock");
  dock.scrollHeight = 1200;
  dock.scrollTop = 30;
  output.focus();
  work.clickDock(line);
  assert.equal(work.focused(), query);
  assert.equal(query.value, "kubectl g");
  assert.equal(dock.scrollTop, 30);
  work.clickDock(dock);
  assert.equal(dock.scrollTop, 1200);

  output.focus();
  work.selectPage("copied text");
  work.clickDock(line);
  assert.equal(work.focused(), output);
  work.selectPage("");
  work.clickDock(line, {detail: 2});
  work.clickDock(line, {ctrlKey: true});
  work.clickDock(line, {button: 2});
  const control = new Element();
  control.interactive = true;
  work.clickDock(control);
  assert.equal(work.focused(), output);

  work.get("toggle").onclick!();
  work.clickDock(line);
  assert.equal(work.focused(), work.get("toggle"));
});

test("the command guide and typed help share the same role-scoped commands", async () => {
  for (const [search, options, expected] of [
    ["", {}, "guest"],
    ["?share=view&mode=private", {}, "shared"],
    ["?mode=private", {}, "viewer"],
    ["?mode=private", {admin: true}, "admin"],
  ] as const) {
    const work = await workspace(search, options);
    work.get("toggle").onclick!();
    const requestCount = work.requests.length;
    const draft = "kubectl get po";
    work.type(draft);
    const toggle = work.get("open-command-guide");
    toggle.onclick!();
    const guide = work.get("terminal-command-list").textContent;
    assert.equal(work.get("terminal-command-guide").open, true);
    assert.equal(work.get("query").value, draft, "opening the guide preserves the draft");
    assert.equal(work.get("output").children.length, 0, "the guide does not change the transcript");
    assert.match(guide, /kubectl get pods/);
    assert.match(guide, /Ctrl\+L: Clear screen/);
    assert.equal(guide.includes("kubectl logs"), expected === "viewer" || expected === "admin");
    assert.equal(guide.includes("clusterium login"), expected === "guest" || expected === "viewer");
    assert.equal(guide.includes("sudo /usr/local/sbin/clusterium init-key"), expected === "guest" || expected === "viewer");
    assert.equal(guide.includes("masked login prompt"), expected === "guest" || expected === "viewer");
    assert.equal(guide.includes("clusterium update-key"), expected === "admin");
    assert.equal(guide.includes("kubectl scale deployment"), expected === "admin");
    assert.equal(guide.includes("kubectl rollout restart statefulset/NAME -n NAMESPACE"), expected === "admin");
    assert.equal(guide.includes("StatefulSet restart requires an exact per-object grant"), expected === "admin");
    if (expected === "admin") assert.match(guide, /Optional: the server must allow the target and you must confirm/);
    work.get("close-command-guide").onclick!();
    assert.equal(work.get("terminal-command-guide").open, false);
    const output = await work.submit("help");
    assert.ok(output.includes(guide.replace(/\s+/g, " ")), "typed help prints the same guide");
    assert.equal(work.requests.length, requestCount, "help does not fetch cluster data");
    assert.equal(work.get("terminal-clear").onclick, undefined, "the toolbar no longer duplicates clear");
    assert.equal(work.key("l", {ctrlKey: true}), true);
    assert.equal(work.get("output").children.length, 0, "Ctrl+L still clears the terminal");
  }
});

test("owner sets named user scope before receiving a code that clears on Back", async () => {
  const code = "f".repeat(64);
  const account = {username:"ops-member", owner:false, namespaces:["storefront"], permissions:["pods","logs"]};
  let created = false;
  const work = await workspace("?mode=private", {pathname:"/settings/access", reply(call) {
    if (call.url.endsWith("/session")) return {status:200, data:{login:"admin", admin:true, userManagement:true, namespaces:["storefront"]}};
    if (!call.url.endsWith("/users")) return;
    if (call.method === "GET") return {status:200, data:{items:created ? [{id:"1".repeat(64), role:"member", active:false, ...account}] : [], namespaces:["storefront","billing"], permissions:["pods","logs"]}};
    if (call.method === "POST") {
      assert.deepEqual(JSON.parse(call.body!), account);
      created = true;
      return {status:200, data:{code, item:{id:"1".repeat(64), role:"member", active:false, ...account}}};
    }
  }});

  const get = work.get;
  assert.equal(get("console-users").hidden, false);
  assert.equal(get("account-access").hidden, true);
  get("new-username").value = account.username;
  const create = get("user-create").onsubmit!;
  await create({preventDefault() {}});
  assert.equal(created, false);
  get("user-namespaces").children[0].children[0].checked = true;
  get("user-permissions").children[1].children[0].checked = true;
  await create({preventDefault() {}});
  assert.equal(get("account-secret").textContent, code);
  assert.doesNotMatch(JSON.stringify(work.navigations), new RegExp(code));
  work.navigate("/");
  assert.equal(get("account-secret").textContent, "");
  assert.equal(get("console-users").hidden, true);
});

test("personal account only displays its allowed controls and ends the account session at sign-out", async () => {
  const work = await workspace("?mode=private", {reply(call) {
    if (call.url.endsWith("/session")) return {status:200, data:{
      login:"scoped", admin:false, accountId:"1".repeat(64), username:"ops-member", userManagement:true, accountManagement:true,
      namespaces:["storefront"], permissions:["pods","events"], logControls:["load","dock"],
    }};
    if (call.url.endsWith("/account/tokens")) return {status:200, data:{items:[]}};
    if (call.url.endsWith("/ops/auth/account")) return {status:204};
  }});

  const help = await work.submit("help");
  assert.doesNotMatch(help, /kubectl (logs|scale|rollout|get (deployments|services))|update-key|init-key/);
  assert.match(help, /kubectl get events/);
  assert.equal(work.get("log-dock-slot").children.length, 0);
  work.navigate("/settings/access");
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(work.get("console-users").hidden, true);
  assert.equal(work.get("account-access").hidden, false);
  assert.equal(work.get("token-create").hidden, false);
  assert.equal(work.calls.some(call => call.url.endsWith("/users")), false);
  work.navigate("/");
  await work.submit("clusterium logout");
  assert.equal(work.calls.at(-1)?.url, "/ops/auth/account");
  assert.equal(work.calls.at(-1)?.method, "DELETE");
});

test("only a bootstrap owner can enroll the first named owner, never revoke one", async () => {
  const namedOwner = {id:"1".repeat(64), username:"team-owner", role:"owner", active:true, namespaces:[], permissions:[]};
  for (const [passwordSession, existingOwner, offerOwner] of [[false,false,true],[false,true,false],[true,false,false]]) {
    const work = await workspace("?mode=private", {pathname:"/settings/access", reply(call) {
      if (call.url.endsWith("/session")) return {status:200, data:{
        login:"admin", admin:true, accountManagement:passwordSession, userManagement:true,
        username:passwordSession ? namedOwner.username : undefined, accountId:passwordSession ? namedOwner.id : undefined, namespaces:["storefront"],
      }};
      if (call.url.endsWith("/users")) return {status:200, data:{
        items:existingOwner ? [namedOwner] : [], namespaces:["storefront"], permissions:["pods"],
      }};
      if (call.url.endsWith("/account/tokens")) return {status:200, data:{items:[]}};
    }});
    assert.equal(!work.get("user-role-settings").hidden, offerOwner);
    assert.equal(work.get("account-tokens").hidden, true);
    assert.equal(work.calls.some(call => call.url.endsWith("/account/tokens")), false);
    assert.doesNotMatch(work.get("user-list").content(), /Confirm revocation/);
    work.navigate("/");
  }
});

test("a named session creates an inherited read token and changes its password via typed endpoints", async () => {
  const key = "a".repeat(64);
  const work = await workspace("?mode=private", {pathname:"/settings/access", reply(call) {
    if (call.url.endsWith("/session")) return {status:200, data:{
      login:"scoped", admin:false, accountId:"2".repeat(64), accountManagement:true, username:"ops-member", namespaces:["storefront"], permissions:["pods"],
    }};
    if (call.url.endsWith("/account/tokens")) return call.method === "GET"
      ? {status:200, data:{items:[]}}
      : {status:200, data:{key}};
    if (call.url.endsWith("/account/password")) return {status:204};
  }});
  const get = work.get;
  get("app-token-name").value = "diagnostics";
  Object.assign(get("app-token-hours"), {valueAsNumber:6});
  await get("token-create").onsubmit!({preventDefault() {}});
  const issued = work.calls.at(-1)!;
  assert.equal(issued.url, "/ops/private-console/v1/account/tokens");
  assert.equal(issued.method, "POST");
  assert.deepEqual(JSON.parse(issued.body!), {name:"diagnostics", ttlHours:6});
  assert.equal(get("account-secret").textContent, key);
  get("dismiss-account-secret").onclick!();
  await new Promise<void>(resolve => setImmediate(resolve));
  get("current-password").value = "current test fixture";
  get("new-password").value = "different test fixture";
  await get("password-change").onsubmit!({preventDefault() {}});
  const change = work.calls.at(-1)!;
  assert.equal(change.url, "/ops/private-console/v1/account/password");
  assert.equal(change.method, "PUT");
  assert.deepEqual(JSON.parse(change.body!), {currentPassword:"current test fixture", password:"different test fixture"});
  assert.equal(get("current-password").value + get("new-password").value + get("account-secret").textContent, "");
  assert.equal(work.navigations.at(-1), "/sign-in?method=account");
});

test("owner can issue and revoke a token for an active member, never for owner or invited users", async () => {
  const owner = {id:"1".repeat(64), username:"team-owner", role:"owner", active:true, namespaces:[], permissions:[]};
  const invited = {id:"2".repeat(64), username:"not-ready", role:"member", active:false, namespaces:["storefront"], permissions:["pods"]};
  const member = {id:"3".repeat(64), username:"ops-member", role:"member", active:true, namespaces:["storefront"], permissions:["pods","logs"]};
  const path = "/ops/private-console/v1/users/" + member.id + "/tokens";
  const key = "a".repeat(64);
  const token = {id:"4".repeat(32), name:"monitor", namespaces:member.namespaces, permissions:member.permissions, expiresAt:"2031-01-01T00:00:00Z"};
  let issued = false;

  const work = await workspace("?mode=private", {pathname:"/settings/access", reply(call) {
    if (call.url.endsWith("/session")) return {status:200, data:{
      login:"admin", admin:true, username:owner.username, accountId:owner.id, accountManagement:true,
      userManagement:true, namespaces:["storefront"],
    }};
    if (call.url.endsWith("/users")) return {status:200, data:{
      items:[owner, invited, member], namespaces:["storefront"], permissions:["pods","logs"],
    }};
    if (call.url !== path) return;
    if (call.method === "GET") return {status:200, data:{items:issued ? [token] : []}};
    if (call.method === "POST") {
      assert.deepEqual(JSON.parse(call.body!), {name:"monitor", ttlHours:4});
      issued = true;
      return {status:200, data:{item:token, key}};
    }
    assert.equal(call.method, "DELETE");
    assert.deepEqual(JSON.parse(call.body!), {id:token.id});
    issued = false;
    return {status:204};
  }});

  const [ownerRow, invitedRow, memberRow] = work.get("user-list").children;
  assert.doesNotMatch(ownerRow.content(), /Reset password|Confirm revocation|Manage tokens/);
  assert.match(invitedRow.content(), /Awaiting password setup/);
  assert.doesNotMatch(invitedRow.content(), /Manage tokens/);
  assert.equal(work.get("account-access").hidden, false);
  assert.equal(work.get("account-tokens").hidden, true);
  assert.deepEqual(work.calls.filter(call => call.url.includes("/tokens")), []);
  memberRow.children.find(child => child.textContent === "Manage tokens")!.onclick!();
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(work.get("token-owner-name").textContent, member.username);
  assert.equal(work.get("account-tokens").hidden, false);
  work.get("app-token-name").value = "monitor";
  Object.assign(work.get("app-token-hours"), {valueAsNumber:4});
  await work.get("token-create").onsubmit!({preventDefault() {}});
  assert.equal(work.get("account-secret").textContent, key);
  assert.equal(work.get("account-tokens").hidden, true);
  work.get("dismiss-account-secret").onclick!();
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(work.get("account-secret").textContent, "");
  assert.match(work.get("token-list").content(), /monitor/);
  const revoke = work.get("token-list").children[0].children.at(-1)!;
  await revoke.children[2].onclick!();
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(issued, false);
  assert.match(work.get("token-list").content(), /No app tokens/);
});
