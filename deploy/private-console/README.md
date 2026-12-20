# Optional operator console

The v1 quick start installs neither this workload nor its permissions. The
console is separate from Core and the Agent. Choose **one** transport:

| Mode | Listener | Interface |
| --- | --- | --- |
| `tailscale` (default) | Private `view.sock` behind Tailscale Serve | Authenticated API only |
| `cloudflare` | Private `view.sock` behind Cloudflare Access | Authenticated API only |
| `browser-password` | Internal HTTP on port 8080 behind a trusted HTTPS gateway | Map, terminal and authenticated log inspector |

All modes are **read-only by default**. The sample namespaced Role grants only Pod
`get/list` and `pods/log` `get` in `clusterium`. To add a namespace, deliberately
add its Role and RoleBinding to the same ServiceAccount and include the name
in `CONSOLE_NAMESPACES` (comma-separated, up to 12). Console lists up to 100
Pods per namespace. Each requested current or previous container log snapshot
is limited to 100 lines and 64 KiB. Logs can contain secrets from applications:
grant access only to trusted viewers. Console does not persist logs, stream
them through Core, execute a shell, or fetch Kubernetes Secrets. See the
[scoped admin operations](SCOPED_OPS.md) guide for optional read permissions
and separately authorized workload actions. A key alone grants no additional
Kubernetes privileges.

## Prepare one trusted Linux/amd64 node

1. Review [manifest.yaml](manifest.yaml). Use a dedicated directory on the
   selected node: `sudo install -d -m 0700 -o 65532 -g 65532 /var/lib/clusterium-console`.
   It holds credential digests and private sockets (0600). Host root, the
   connector and anyone able to mount this directory are trusted. Never
   proxy `admin.sock` or mount the directory into another workload.
2. From the repository root, build with
   `deploy/private-console/build.sh /absolute/staging/path console-1`.
   Import `console.oci.tar` on the selected node with your container runtime.
   The OCI reference annotation is only `console-1`; make sure the image is
   tagged **`localhost/clusterium-private-console:console-1`** and visible to
   Kubernetes on that node. The sample uses `imagePullPolicy: Never`.
3. In a local copy of the manifest replace `IMAGE_TAG`, `CONSOLE_NODE_PLACEHOLDER`,
   `CONSOLE_ORIGIN_PLACEHOLDER` and `CONSOLE_LOGIN_PLACEHOLDER`. Set the
   transport-specific environment below **before** applying that copy.
   The external origin is an exact HTTPS origin, including a non-default
   port if used, without a trailing slash. Keep a single replica.

## Option A: API over a private socket

Do **not** apply either web route, create a Kubernetes Service, use Funnel
or expose TCP in this mode. In both variants preserve the exact Host header
and forward only to `/var/lib/clusterium-console/view.sock`. Authorized clients
use the header `X-Clusterium-Console: 1` and `GET /private-console/v1/session`.
The document root and UI assets are not served on this socket.

### Tailscale Serve

Set `CONSOLE_AUTH=tailscale` (or leave it unset), `CONSOLE_LOGIN` to the
allowed Tailnet login and `CONSOLE_ORIGIN` to the Serve HTTPS origin. Leave
Access variables unset. Trust only the local Serve connector to inject and
replace identity headers. Inspect existing routes first; use an unused port:

```sh
sudo tailscale serve --bg --https=8443 unix:/var/lib/clusterium-console/view.sock
```

This requires Tailnet HTTPS. Remove only this route with
`sudo tailscale serve --https=8443 off`, not `serve reset`.

### Cloudflare Access

Use a dedicated host and an owner-only self-hosted Access policy for **all**
paths before routing a tunnel. No bypass policies, edge caching, or script
injection. Never point the tunnel at a Tailscale-mode listener.

- `CONSOLE_AUTH=cloudflare`
- `CONSOLE_ORIGIN=https://console.example.org`
- `CONSOLE_LOGIN=owner@example.org` (exact verified email)
- `CONSOLE_ACCESS_ISSUER=https://example.cloudflareaccess.com`
- `CONSOLE_ACCESS_AUDIENCE` set to the application's single 64-hex AUD tag

The API verifies the [signed application assertion](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/application-token/).
Service and organization tokens are rejected. Permit DNS and HTTPS to the
[team signing keys](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/validating-json/).
Key sets expire after five minutes. A missing signed assertion must return 403.
The scratch build uses the enabled Mozilla roots on Debian-family systems;
otherwise supply a trusted public PEM bundle as `CONSOLE_PUBLIC_CA_BUNDLE`
at build time. Rebuild when roots change. Missing roots disable Access startup.

## Option B: browser workspace

Use a **dedicated, access-restricted HTTPS host**. Anyone who can reach the
host can see the map and topology, even without a Viewer session. Keep Core
and the internal HTTP hop private, restrict upstream access to the trusted
gateway, disable proxy caching and request-body logging, and preserve Host,
Origin and WebSocket upgrades. Do not serve this host over plain HTTP.

1. Choose the host once. For standard HTTPS, derive the exact origin for
   your local copy of [manifest.yaml](manifest.yaml) from that same value:

   ```sh
   INGRESS_HOST=clusterium.example.com  # replace with your DNS name
   CONSOLE_ORIGIN="https://$INGRESS_HOST"
   ```

   Set `CONSOLE_AUTH=browser-password`, `CONSOLE_LOGIN=viewer` and the computed
   `CONSOLE_ORIGIN` in that copy. Shell variables are **not** substituted by
   kubectl. Leave Access variables unset. Apply the configured manifest and
   confirm the console starts. Before exposing a route, verify an unauthenticated
   `GET /ops/private-console/v1/session` with the configured Host returns 401.
2. The examples assume the standard Core Service in namespace `clusterium`,
   Traefik with its Middleware CRD, HTTPS entrypoint `websecure` and an
   existing TLS Secret covering the host. From the repo root render both
   [web-route.yaml](web-route.yaml) and [root-map-route.yaml](root-map-route.yaml)
   together. Do **not** apply these templates directly.

   ```sh
   python3 deploy/render-ingress.py console --host "$INGRESS_HOST" \
     --tls-secret clusterium-console-tls > console-routes.yaml
   kubectl diff -f console-routes.yaml
   # Only after reviewing the diff, target context and access restrictions:
   kubectl apply -f console-routes.yaml
   ```

   The renderer is offline and does not create DNS records, certificates or
   a console Deployment. When changing hosts update the console origin too.
   Do not overlap existing host routes. The dashboard (`/`), Settings
   (`/settings`), Users & Access (`/settings/access`) and Viewer sign-in
   (`/sign-in`) each need an **Exact** route to the console, including on
   existing installations.
   Keep the `/ops` prefix for console assets, sign-in and authenticated APIs.
   Exact `/__map` rewrites to Core `/`; static assets, models and
   topology/stream requests go directly to Core. Keep access restrictions
   consistent across both routes.
3. On the selected host, from an authorized private terminal, issue a single-use
   Viewer enrollment link. Treat the output as a credential; do not share or
   log it. Issuing a new invite replaces the previous one.

   ```sh
   sudo curl --fail --silent --show-error --unix-socket /var/lib/clusterium-console/admin.sock -X POST http://localhost/view-invite
   ```

4. Open the returned HTTPS link within 15 minutes. Use username `viewer`,
   set a unique password (15–128 UTF-8 bytes), then sign in at `/sign-in`. After sign-in,
   select a Pod on the main dashboard, choose **Logs** and **Load logs**.
   A Viewer session lasts up to ten minutes and grants scoped Pod logs.
   Check the logged-out map has no log controls and the signed-in terminal
   can list authorized Pods. Signing in again replaces the prior session.

The guest terminal uses only the existing map snapshot. A share link
`/?share=view` contains no credentials. The private presentation
`/?mode=private` does not itself grant permissions: the server checks each
session, log and Control request. Browser cookies are Secure, HttpOnly,
SameSite=Strict and scoped to `/ops/`.

### Export nonsecret settings

An authenticated owner can open **Settings → Export settings** and download
`clusterium-settings.json` for review. It includes configured Console policy
and the current browser's applied display preferences. Optional settings are
omitted when their source is unavailable; an unavailable map is marked as such.
The export does not include credentials, runtime inventory, or unapplied JSON
edits. It is not an import format or a credential backup.

## Read-only access keys

Only a signed-in owner can manage keys at `/ops/private-console/v1/keys`.
The owner chooses a unique name (1-48 characters), one or more configured
namespaces, and a lifetime of 1-720 hours. Pod inventory is required; logs,
event summaries, Deployments, and Services are separate opt-ins. Kubernetes
RBAC is still the upper bound. Never grant logs to untrusted readers.
These keys cannot control workloads, manage keys, or restrict the public
Core map. Use an authenticated gateway to make the map private.

- GET lists active policies, never keys or digests. POST with JSON such as
  `{"name":"debug","namespaces":["clusterium"],"permissions":["pods","logs"],"ttlHours":4}`
  returns the key **once**. Transfer it securely, not in URLs or chat.
  DELETE with `{"id":"<key ID>"}` revokes that key and its active session.
  Use the same-origin Console client, JSON and `X-Clusterium-Console: 1`.
- Use `clusterium login` and the masked prompt. Each key has one independent
  session, bounded by ten minutes and key expiry. A Console restart closes
  sessions without resetting grants. Owner key rotation invalidates **all**
  delegated keys and sessions, including after a restart. Owner and delegated
  sign-in share the five-failure limit per 15-minute window. A successful
  delegated sign-in does not reset the failure count.
- At most 32 active keys are stored as SHA-256 verifiers and policy metadata
  in `/console/access-keys.json` (0600). The directory must remain private
  on one node. If the registry cannot be opened or saved, delegated access
  is disabled; owner access remains available. A failed revocation is not
  durable: repair storage and retry, or rotate the owner key before restart.

## Optional Control verification

Control is an additional identity check, **not** write access. Install
`set-password.py` root-owned as `/usr/local/sbin/clusterium-console-password`
and run it with sudo from an authorized interactive terminal. Only the username
and salted PBKDF2 digest persist. Five failed attempts within a 15-minute window
block further attempts for the rest of that window. Control expires after ten
minutes or on lock, credential rotation or restart.


## Optional admin key for the browser workspace

Use a **dedicated trusted host and HTTPS origin**. Do not enable this on
an origin that serves untrusted content. Scope Kubernetes permissions **before**
enrolling a key; restrict requests at the edge, including rate limits for
`/ops/auth/key`. Disable gateway body, cookie and query-string logging.

A plain `kubectl apply` cannot create a private text file on the operator's
computer. For the first Console installation, run the following on the trusted
Linux **Console node**, not in a Pod, public build runner or the in-app terminal.
Prepare a browser-mode manifest as in Option B, verify that its selected node
is this machine, then use the wrapper instead of the plain apply step:

```sh
kubectl config current-context
sudo install -m 0755 -o root -g root deploy/private-console/clusterium /usr/local/sbin/clusterium
deploy/private-console/apply-with-key.sh /absolute/path/to/reviewed-console.yaml
```

The wrapper applies **only the supplied local manifest** in the current
context, waits for its Console rollout and runs `sudo /usr/local/sbin/clusterium init-key`.
For an existing Console with the key feature installed, run that last command
alone. If already configured, initialization does not replace or export the
key. This is independent from Helm installation of the read-only Core/Agent.

The privileged helper generates 32 random bytes and saves a **new**, root-only
`/root/.clusterium/admin-key-<random>.txt` (0600, directory 0700) without
overwriting any prior file. It displays only the file path. The plaintext file
must never be mounted in a Pod, added to Git or printed in logs. Transfer it
only through an approved private channel to the operator's password manager.
Only a SHA-256 verifier goes to the mode-0600 admin Unix socket and persists
in the existing Console state directory. Never proxy that socket. Keep the
single-replica Recreate strategy and the same private node storage on upgrade.

1. In the browser terminal, type `clusterium login` **without arguments**.
   Paste the key only into the masked prompt, never into a shell command or
   URL. Sign-in requires HTTPS and a matching origin.
2. A separate Secure, HttpOnly, Strict session under `/ops/` lasts at most
   10 minutes. The Console permits one admin session; a new login, explicit
   logout, restart, or rotation ends it. Five failed attempts lock key sign-in
   for the rest of a 15-minute window. Viewer and Control passwords cannot
   authorize admin actions. Use `clusterium logout` when finished.
3. To rotate or recover a lost key, run `sudo /usr/local/sbin/clusterium update-key`
   **on the trusted Console node**. Confirm in its interactive terminal.
   Rotation creates a fresh protected file, disables the previous key, and
   revokes the admin session and all delegated keys. Confirm the new key works before securely
   retiring old files. If acknowledgement was lost, keep both files and
   repeat authorized rotation to establish a known active key.

Logout and rotation wait for already admitted, bounded changes. Remaining
requests tied to the revoked session are canceled. A change already accepted
by Kubernetes cannot be undone by logout; check resource status before retry.

## Optional: switch cluster-wide eBPF capture

This is separate from hiding traffic in one tab. Requires the browser Console,
Agent builds with the projected capture switch, and operator opt-in. The
owner's Admin session controls it; Viewer and namespace grants do not.
No new endpoint is exposed by Core or the Agents.

1. Create a **dedicated** switch once in the Agent release namespace. Example
   below starts paused; use `true` instead to start with capture on.

   ```sh
   kubectl -n clusterium create configmap clusterium-capture-control --from-literal=enabled=false
   kubectl -n clusterium label configmap clusterium-capture-control clusterium.io/capture-control=true
   ```

2. Set `agent.captureControl.configMapName=clusterium-capture-control` in
   the reviewed Agent Helm values; roll out matching Agents and check each
   node's reported capability. Do not use a subPath mount or let a GitOps
   controller continuously overwrite `data.enabled`.
3. Review [capture-control.yaml](capture-control.yaml) separately. This
   optional Role grants the Console `get` and `patch` on **only** the named
   ConfigMap. Kubernetes RBAC cannot constrain a patch to one key: do not
   share this object with other configuration. Adjust namespaces, subject
   and resource name together as needed. Leave the Role unbound to disable
   the feature. The default manifest includes neither the grant nor the opt-in.
4. Configure the Console with
   `CONSOLE_CAPTURE_CONFIGMAP=clusterium/clusterium-capture-control`
   (namespace/name). Use a dedicated restricted HTTPS origin.

`GET /ops/private-console/v1/traffic-capture` reads the desired setting.
A same-origin `PUT` accepts exactly the new boolean `enabled` and the last
`resourceVersion` string. Both require the Console session and
`X-Clusterium-Console: 1`. No browser-supplied patch, object name or namespace
is accepted. Refresh on 409 (stale) or 503 (unavailable or uncertain result).

A successful write **does not** prove the fleet has converged. Kubelet
projection can take minutes or stall on a disconnected node. Check fresh
`/api/v1/agents` heartbeats from each current Agent, excluding old sessions:
`draining` is the final buffered data, `paused` confirms capture stopped,
`ebpf:cgroup_skb` means active, and `initializing` is pending.
`discovery-only` means attachment failed; `stop-failed` means teardown could
not be verified. Investigate the affected node before restarting the Agent.
Discovery and Agent heartbeats continue; old observations expire by Core TTL.

## Optional personal accounts

Browser Console installations can set `CONSOLE_NAMED_ACCOUNTS=true`
to enable **Settings > Users & Access**. This is off by default. Apply the
existing HTTPS protections and preserve the Console's private state directory
across restarts. No new Kubernetes permissions or public map restrictions
are added by this setting.

Sign in with the trusted operator's device key first. It can enroll at most
one named Owner and is required to reset that Owner. An Owner can invite or
revoke members and set their allowed namespaces and read permissions. Share
the one-time setup or reset code privately; it expires after 30 minutes.
The recipient opens `/sign-in`, enters the code and sets their own password.
No default password is installed. Named Owners retain the Console's existing
bounded Admin actions; members get only the intersection of their grants and
the Kubernetes RBAC of the Console ServiceAccount.

An active member or an Owner managing that member can issue or revoke that
member's expiring app tokens. Tokens inherit the member's read scope and
cannot manage users, credentials or workloads. A token is displayed only
once and is used in the same masked key form as the device key. Resetting or
changing a password revokes the user's existing sessions and app tokens.
Revoking the user also invalidates those credentials. Rotating the trusted
device key invalidates named accounts, sessions and tokens associated with
its previous verifier; re-enroll accounts afterward.
