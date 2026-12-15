# Private operator console
Separate optional workload; production dashboard, Core/Agent Helm release, Ingress and RBAC are not involved. By default the only network listener is Tailscale Serve; Cloudflare Access is an explicit alternative, not a fallback. Do not configure Funnel, a Kubernetes Service or Ingress, or proxy the admin socket. The two application sockets are mode 0600 in a dedicated mode 0700 directory on the selected node, owned by UID/GID 65532. Host root (including tailscaled) is a trust boundary. Serve must replace its injected identity headers, and the console accepts the configured Tailnet login only. External origin must match its configured HTTPS host and port exactly.

Kubernetes grants only get/list on Pods and get on pods/log in the explicitly listed namespaces. The UI lists at most 100 Pods and reads one current/previous container log snapshot at a time, at most 100 lines and 64 KiB, requested on demand. Log text is not cached, stored, proxied through Core, or written to application logs. Console cannot execute a shell, read Secrets, exec into a Pod, or write Kubernetes resources.

View is default. To configure Control credentials, install `set-password.py` root-owned as `/usr/local/sbin/clusterium-console-password` on the console host. Run `sudo /usr/local/sbin/clusterium-console-password` from an authorized SSH session. Set the username/password at the terminal prompts (do not send them in messages). Only the salted PBKDF2 digest and username are persisted locally. A 15-minute lockout follows five invalid attempts. The browser receives a Secure, HttpOnly cookie valid for at most ten minutes. Locking, rotating credentials, or restarting invalidates it. There are no write actions even when unlocked. Username/password replaces the earlier one-time code; it does not expose the private console or turn on a public log route.

Build an offline OCI image with `deploy/private-console/build.sh /absolute/staging/path console-1`. Import it on the target node, set IMAGE_TAG and the origin/login placeholders in the manifest, verify RBAC, then for the default mode point Tailscale Serve only at the view socket:
```sh
sudo tailscale serve --bg --https=8443 unix:/var/lib/clusterium-console/view.sock
```
Serve requires tailnet HTTPS opt-in. Before setup inspect existing routes; never overwrite an unrelated port. Unpublish this route with its exact port (`sudo tailscale serve --https=8443 off`), not `serve reset`, then remove only the console manifests if desired.


## Alternative: Cloudflare Access

Use a dedicated HTTPS host and a self-hosted Access application, separate from
the public dashboard. Apply an owner-only identity policy to **all paths** before
routing its tunnel. Do not use a bypass policy. Preserve the original Host and
forward only to the protected `view.sock`, **never** `admin.sock`. Disable edge
caching and script injection for this host. An Access-protected host must never
be pointed at a Tailscale-mode listener, even temporarily during upgrades.

Configure the console with these deployment environment variables:

- `CONSOLE_AUTH=cloudflare` (unset or `tailscale` by default, with no Access settings)
- `CONSOLE_ORIGIN=https://console.example.org` (exact private origin, no trailing slash)
- `CONSOLE_LOGIN=owner@example.org` (exact verified email, no list or wildcard)
- `CONSOLE_ACCESS_ISSUER=https://example.cloudflareaccess.com` (team domain)
- `CONSOLE_ACCESS_AUDIENCE` set to the application's single 64-hex AUD tag
- `CONSOLE_NAMESPACES` unchanged, constrained to the existing read-only RBAC

The application verifies the [signed application assertion](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/application-token/)
before serving the UI, APIs or logs. It rejects service and organization tokens.
The existing local password still gates Control. Permit outbound DNS and HTTPS
to the [team signing keys](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/validating-json/).
Key sets expire after five minutes. Unknown key IDs can trigger refresh at most
once every 15 seconds. Failure to refresh never extends trust in stale keys.

The scratch image embeds the builder's enabled Mozilla roots on Debian-family
systems. Elsewhere set `CONSOLE_PUBLIC_CA_BUNDLE` at build time to a trusted
public PEM bundle. Rebuild when the root set changes. Missing roots prevent
Access startup, not Tailscale startup. Check that signed-out browsers hit Access,
the allowed identity arrives in View, Control needs its own password, and a
request lacking the signed assertion to the view socket returns 403.

### Single-page workspace at `/`

For browser-password mode, route only the exact public `/` path to the
console's HTTP Service and apply `root-map-route.yaml`. Keep the Core's
asset and telemetry routes intact. The map iframe uses `/__map` for its
document. The public shell displays a map and a limited read-only terminal
without a cookie. The `/ops/` route redirects signed-out users to the Viewer
sign-in page; a valid Viewer session adds scoped access to Pod logs. Session, enrollment and authenticated APIs remain
under `/ops/` with path-scoped cookies. The terminal does not run a shell.

### Public share and private access

The root workspace and canonical share link `/?share=view` are unauthenticated
views of the existing public topology. The guest terminal reads a bounded Pod
summary from that same map snapshot. It does not call the console API. The
share link contains no credential and is not an access secret.

After Viewer sign-in, `/ops/` opens `/?mode=private`. An authorized session
in that mode displays private log and verification controls. The browser-side mode is a presentation choice,
not an authorization boundary: all session, log, and Control APIs still apply
their server-side authorization checks. The console ServiceAccount remains read-only.


This is an optional operator feature, not installed by the v1 quick start. The sample
manifest grants Pod/log access only in the Clusterium namespace. Before applying,
set the node selector to the host where you intentionally created the private
console socket directory, set the origin/login placeholders, and add roles only
for namespaces you explicitly want to expose to authenticated viewers. The
example host names in the supplemental manifests are placeholders.
