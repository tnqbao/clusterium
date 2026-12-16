import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { runInNewContext } from "node:vm";

async function loginPage(pathname: string, hash = "", session = false, language = "vi", search = "") {
  const source = await readFile(new URL("../private-console/sign-in.js", import.meta.url), "utf8");
  const calls: string[] = [];
  const routes: string[] = [];
  const bodies: unknown[] = [];
  const methods: (string | undefined)[] = [];
  const events: Record<string, ()=>void> = {};
  const choice = () => ({onclick: () => {}, setAttribute() {}});
  const fields = {
    title: {textContent: ""}, intro: {}, go: {}, notice: {},
    "username-title": {textContent: ""}, "password-title": {}, "back-title": {},
    username: {value: "viewer", focus() {}}, password: {value: "", focus() {}},
    "enrollment-title": {}, "enrollment-code": {value: ""}, "sign-in-options": choice(),
    "sign-in-viewer": choice(), "sign-in-member": choice(), "sign-in-setup": choice(),
    "sign-in": {} as {onsubmit: (event: {preventDefault(): void}) => Promise<void>},
  };
  runInNewContext(source, {
    location: {pathname, hash, search, replace(url: string) { routes.push(url); }, assign(url: string) { routes.push(url); }},
    history: {replaceState(_: unknown, title: string, url: string) { routes.push(url); }},
    document: {documentElement: {}, getElementById: (id: keyof typeof fields) => fields[id]},
    localStorage: {getItem: () => JSON.stringify({language})},
    window: {addEventListener(name: string, callback: ()=>void) { events[name] = callback; }},
    AbortSignal, AbortController, TextEncoder, URLSearchParams,
    fetch: async (path: string, options: RequestInit) => {
      calls.push(path);
      methods.push(options.method);
      if (options.body) bodies.push(JSON.parse(String(options.body)));
      assert.equal(options.credentials, "same-origin");
      assert.equal(options.cache, "no-store");

      return {ok: path.endsWith("/session") ? session : true};
    },
  });
  await new Promise<void>(resolve => setImmediate(resolve));

  return {
    calls, routes, bodies, methods, title: fields.title.textContent, usernameTitle: fields["username-title"].textContent,
    mode(name: "member" | "setup") { fields[name === "member" ? "sign-in-member" : "sign-in-setup"].onclick(); },
    pagehide() { events.pagehide(); },
    get code() { return fields["enrollment-code"].value; },
    async submit(username?: string, code?: string) {
      if (username) fields.username.value = username;
      if (code) fields["enrollment-code"].value = code;
      fields.password.value = "fixture for test only";
      await fields["sign-in"].onsubmit({preventDefault() {}});
    },
  };
}

test("Viewer sign-in resumes a session or signs in and opens the dashboard without reading logs", async () => {
  const active = await loginPage("/sign-in", "", true);
  assert.deepEqual(active.calls, ["/ops/private-console/v1/session"]);
  assert.deepEqual(active.routes, ["/?mode=private"]);

  const guest = await loginPage("/sign-in");
  assert.deepEqual(guest.routes, []);
  await guest.submit();
  assert.deepEqual(guest.calls, ["/ops/private-console/v1/session", "/ops/auth/view"]);
  assert.deepEqual(guest.routes, ["/?mode=private"]);
});

test("both invitation links clear the fragment and skip session resume before enrollment", async () => {
  for (const path of ["/ops/sign-in.html", "/sign-in"]) {
    const invite = await loginPage(path, "#" + "a".repeat(64), true);
    assert.deepEqual(invite.routes, ["/sign-in"]);
    assert.deepEqual(invite.calls, []);
    await invite.submit();
    assert.deepEqual(invite.calls, ["/ops/auth/enroll"]);
    assert.deepEqual(invite.routes, ["/sign-in"]);
  }
});

test("Viewer sign-in matches the dashboard language preference", async () => {
  const vi = await loginPage("/sign-in");
  assert.equal(vi.title, "Đăng nhập Viewer");
  assert.equal(vi.usernameTitle, "Tên đăng nhập");
  const en = await loginPage("/sign-in", "", false, "en");
  assert.equal(en.title, "Viewer sign-in");
  assert.equal(en.usernameTitle, "Username");
});

test("personal account login sends credentials only to the separate same-origin account API", async () => {
  const page = await loginPage("/sign-in");
  page.mode("member");
  await page.submit("ops-member");
  assert.deepEqual(page.calls, ["/ops/private-console/v1/session", "/ops/auth/account"]);
  assert.deepEqual(page.bodies, [{username:"ops-member", password:"fixture for test only"}]);
  assert.deepEqual(page.routes, ["/?mode=private"]);
});

test("one-time account code is only submitted on activation and cleared before login", async () => {
  const page = await loginPage("/sign-in", "", true, "en", "?setup=account");
  assert.deepEqual(page.calls, []);
  const code = "f".repeat(64);
  await page.submit("ops-member", code);
  assert.deepEqual(page.calls, ["/ops/auth/account"]);
  assert.deepEqual(page.methods, ["PUT"]);
  assert.deepEqual(page.bodies, [{username:"ops-member", password:"fixture for test only", code}]);
  assert.equal(page.code, "");
  assert.deepEqual(page.routes, []);
  await page.submit("ops-member");
  assert.equal(page.calls.at(-1), "/ops/auth/account");
  assert.equal(page.methods.at(-1), "POST");
  assert.equal(Object.hasOwn(page.bodies.at(-1) as object, "code"), false);
  assert.deepEqual(page.routes, ["/?mode=private"]);
});
