import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { runInNewContext } from "node:vm";

async function loginPage(pathname: string, hash = "", session = false) {
  const source = await readFile(new URL("../private-console/sign-in.js", import.meta.url), "utf8");
  const calls: string[] = [];
  const routes: string[] = [];
  const fields = {
    title: {}, intro: {}, go: {}, notice: {},
    username: {value: "viewer"}, password: {value: "", focus() {}},
    "sign-in": {} as {onsubmit: (event: {preventDefault(): void}) => Promise<void>},
  };
  runInNewContext(source, {
    location: {pathname, hash, replace(url: string) { routes.push(url); }, assign(url: string) { routes.push(url); }},
    history: {replaceState(_: unknown, title: string, url: string) { routes.push(url); }},
    document: {getElementById: (id: keyof typeof fields) => fields[id]},
    AbortSignal, TextEncoder,
    fetch: async (path: string, options: RequestInit) => {
      calls.push(path);
      assert.equal(options.credentials, "same-origin");
      assert.equal(options.cache, "no-store");

      return {ok: path.endsWith("/session") ? session : true};
    },
  });
  await new Promise<void>(resolve => setImmediate(resolve));

  return {
    calls, routes,
    async submit() {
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
