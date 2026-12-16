import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { runInNewContext } from "node:vm";

async function loginPage(pathname: string, hash = "", session = false, language = "vi", search = "") {
  const source = await readFile(new URL("../private-console/sign-in.js", import.meta.url), "utf8");
  const calls: string[] = [];
  const routes: string[] = [];
  const keyBodies: string[] = [];
  const authRequests: {path:string; method?:string; body:unknown}[] = [];
  const fields = {
    title: {textContent: ""}, intro: {}, go: {}, notice: {},
    "username-title": {textContent: ""}, "password-title": {}, "back-title": {},
    username: {value: "viewer"}, password: {value: "", focus() {}},
    "enrollment-title": {}, "enrollment-code": {value:"", focus() {}}, "setup-link": {},
    "access-key": {value: "", focus() {}}, "key-title": {}, "key-go": {}, "key-notice": {}, "other-sign-in": {},
    "key-sign-in": {hidden: true} as {hidden: boolean; onsubmit: (event: {preventDefault(): void}) => Promise<void>},
    "sign-in": {} as {onsubmit: (event: {preventDefault(): void}) => Promise<void>},
  };
  runInNewContext(source, {
    location: {pathname, hash, search, replace(url: string) { routes.push(url); }, assign(url: string) { routes.push(url); }},
    history: {replaceState(_: unknown, title: string, url: string) { routes.push(url); }},
    document: {documentElement: {}, getElementById: (id: keyof typeof fields) => fields[id]},
    localStorage: {getItem: () => JSON.stringify({language})},
    window: {addEventListener() {}},
    URLSearchParams, AbortController, AbortSignal, TextEncoder,
    fetch: async (path: string, options: RequestInit) => {
      calls.push(path);
      assert.equal(options.credentials, "same-origin");
      assert.equal(options.cache, "no-store");

      if (path === "/ops/auth/key") {
        assert.equal(options.method, "POST");
        assert.equal((options.headers as Record<string,string>)["X-Clusterium-Console"], "1");
        assert.equal(options.redirect, "error");
        keyBodies.push(String(options.body));
        return {status: 204, ok: true};
      }
      if (path.endsWith("/session")) return {ok:session, status:session ? 200 : 401};
      authRequests.push({path, method:options.method, body:JSON.parse(String(options.body))});
      assert.equal(options.redirect, "error");
      return {ok:true, status:204};
    },
  });
  await new Promise<void>(resolve => setImmediate(resolve));

  return {
    calls, routes, keyBodies, authRequests, title: fields.title.textContent, usernameTitle: fields["username-title"].textContent,
    async submitKey(value: string) {
      fields["access-key"].value = value;
      await fields["key-sign-in"].onsubmit({preventDefault() {}});
      assert.equal(fields["access-key"].value, "");
    },
    async submit(username = "viewer", code = "") {
      fields.username.value = username;
      fields["enrollment-code"].value = code;
      fields.password.value = "fixture for test only";
      await fields["sign-in"].onsubmit({preventDefault() {}});
      assert.equal(fields.password.value + fields["enrollment-code"].value, "");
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
  assert.equal(vi.title, "Đăng nhập Clusterium");
  assert.equal(vi.usernameTitle, "Tên đăng nhập");
  const en = await loginPage("/sign-in", "", false, "en");
  assert.equal(en.title, "Sign in to Clusterium");
  assert.equal(en.usernameTitle, "Username");
});

test("explicit key mode works even with a Viewer session and never sends the key in the URL", async () => {
  const key = "c".repeat(64);
  const page = await loginPage("/sign-in", "", true, "en", "?method=key");
  assert.deepEqual(page.calls, []);
  assert.equal(page.title, "Sign in with a key");
  await page.submitKey("not a valid key");
  assert.deepEqual(page.calls, []);
  await page.submitKey(key);
  assert.deepEqual(page.calls, ["/ops/auth/key"]);
  assert.deepEqual(page.keyBodies.map(value => JSON.parse(value)), [{key}]);
  assert.deepEqual(page.routes, ["/?mode=private"]);
});

test("the sign-in page links directly to explicit guest mode and masks access keys", async () => {
  const html = await readFile(new URL("../private-console/sign-in.html", import.meta.url), "utf8");
  assert.match(html, /href="\/\?mode=guest"/);
  assert.match(html, /id="access-key" type="password" autocomplete="off"/);
});

test("a personal username uses the account API from the same password form", async () => {
  const page = await loginPage("/sign-in");
  await page.submit("ops-member");
  assert.deepEqual(page.calls, ["/ops/private-console/v1/session", "/ops/auth/account"]);
  assert.deepEqual(page.authRequests, [
    {path:"/ops/auth/account", method:"POST", body:{username:"ops-member", password:"fixture for test only"}},
  ]);
  assert.deepEqual(page.routes, ["/?mode=private"]);
});

test("named setup sends one-time code only in the PUT body and opens the authenticated map", async () => {
  const page = await loginPage("/sign-in", "", true, "en", "?setup=account");
  assert.deepEqual(page.calls, []);
  await page.submit("ops-member", "bad code");
  assert.deepEqual(page.calls, []);
  const code = "f".repeat(64);
  await page.submit("ops-member", code);
  assert.deepEqual(page.authRequests, [
    {path:"/ops/auth/account", method:"PUT", body:{username:"ops-member", password:"fixture for test only", code}},
  ]);
  assert.deepEqual(page.routes, ["/?mode=private"]);
});
