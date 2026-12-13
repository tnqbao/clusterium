# Clusterium

![Clusterium](docs/images/clusterium-readme.png)

<p align="left">
  <img src="docs/images/clusterium-icon.png" alt="Clusterium Icon" width="48" />
</p>

**Clusterium** (`github.com/tnqbao/clusterium`) is a Go Kubernetes topology discovery and passive eBPF flow observation system. It consists of a modular monolith control-plane service (`cmd/clusterium-core`) and a lightweight Linux node daemon (`cmd/clusterium-agent`), with bounded in-memory state and no external database or message broker dependencies.

## Status

- **Implemented & locally verified**:
  - **Build, tests & Clean Code**: `gofmt`, `go build`, `go vet`, `go test -race ./...`, static Linux binaries (`bin/clusterium-core`, `bin/clusterium-agent`), Clean Code review (agent loss counter regression tests, early returns, complexity review), and in-process microbenchmarks ([docs/performance.md](docs/performance.md)).
  - **Artifacts & contracts**: both local scratch OCI image layouts (`bin/oci-core`, `bin/oci-agent`, including every blob hash and executable), OpenAPI validator ([api/openapi/clusterium.yaml](api/openapi/clusterium.yaml)), and Helm chart lint/template for both modes (`agent.enabled=true` and `agent.enabled=false`) including TLS service DNS.
  - **Core & Agent**: read-only Kubernetes discovery (declared edges from Kubernetes resources; optional `metrics.k8s.io/v1beta1` exposed as an availability gauge only), bounded store/replay, L3/L4 observed flow endpoints with UID-owner-chain rollups and confidence (no per-entity confidence outside 59-entry asset classification), TLS + OIDC/JWKS-authenticated gRPC v1 ingest, HTTP/REST + WebSocket `/api/v1/stream`, Prometheus `/metrics`, and Linux `cgroup_skb/egress` eBPF loader with `discovery-only` fallback.
  - **Live read-only Kind verification**: read-only discovery and WebSocket sync verified twice against Kubernetes `v1.32.2` local Kind (`14` types synced, `6` namespaces, `10` pods, `12` workload records, `3` services, `45` entities / `76` edges / `10` placements, WebSocket resume/gap recovery) plus a scoped `WATCH_NAMESPACE=kube-system` run; `clusterium-agent` also verified in `discovery-only` fallback mode.
  - **Live Kind eBPF & Helm verification (2026-12-13, local Kind `v1.32.2`, Linux `6.8`)**: Agent DaemonSet attached `cgroup_skb/egress` BPF with `BPF` and `NET_ADMIN` capabilities (`privileged=false`), and Helm Revision 3 observed and mapped `10/10` unprivileged `Job` test `TCP/8080` flows; direct host unprivileged `CLUSTERIUM_LIVE_BPF=1` still fails with `EPERM`. See [docs/telemetry-limitations.md](docs/telemetry-limitations.md#7-verification-scope) for full evidence.
  - **Read-only Web UI (`frontend/`) & Embedded Build (2026-12-13)**: Verified in a clean archive with Node 22 `npm ci`, `typecheck`, `16` unit tests, Next 15 static export via `make images` (includes `make build-webui`), both Go suites (`gofmt`, `go vet`, `go test -race`), and Helm lint/template. Deployed on Kind release `clusterium` revision 4 with embedded UI: Core and Agent rolled `Ready` (same agent image), and eBPF `cgroup_skb` sender recorded `18/18` ACK (`0` lost at sample). Over `kubectl port-forward` (`http://127.0.0.1:18080`), Chromium received live WebSocket `snapshot`/`deltas`, loaded `11` unique GLBs, matched API node/pod/service counts, sampled `600` pod-level aggregates, paged to `121-240`, and verified selection/filter/group/zoom at `390`/`768`/`1024`/`1440` widths. With WebSocket blocked and WebGL disabled, `HTTP 200 GET /api/v1/topology` and Inventory worked. Scene caps (`120` buildings / `180` links) are verified by unit tests only.
- **Pending verification gates** (see [TODO.md](TODO.md)): Helm uninstall, live workload scale/rollout, token rotation, multi-node soak, production-scale performance/idle targets, and remote CI execution.

## Contracts & Documentation

- [Engineering Rules](RULE_MUST_FOLLOW.md) — Go, concurrency, security, testing, and Git Flow standards
- [Architecture](docs/architecture.md) — system design for `clusterium-core` and `clusterium-agent`
- [OpenAPI v1 Specification](api/openapi/clusterium.yaml) — HTTP/REST `/api/v1/...` schema
- [WebSocket Stream Protocol](docs/stream.md) — `/api/v1/stream` handshake, `epoch`/`after` resume, message formats, and backpressure
- [Telemetry Limitations](docs/telemetry-limitations.md) — eBPF, kernel, sampling, attribution, TLS/CA rotation, and verification boundaries
- [Local Microbenchmarks](docs/performance.md) — measured in-process benchmark results and exclusions
- [Implementation Checklist](TODO.md) — tracked build and verification gates
- [Asset Manifest](assets/manifest.json) — embedded 59-entry asset catalog for deterministic classification
- [Telemetry Protobuf v1](api/proto/v1/telemetry.proto) — agent-to-core gRPC batch contract

## Building (Go 1.26 & Node 22 Web UI)

Requires Go `1.26.0` (as declared in [go.mod](go.mod)). Building the embedded read-only Web UI (`frontend/`, Next 15) additionally requires Node `22` and `npm`.

```bash
# Build Go-only static Linux binaries into bin/clusterium-core and bin/clusterium-agent (no UI)
make build

# Install frontend deps (npm ci), run UI tests/typecheck/Next 15 build, and embed UI into bin/clusterium-core (-tags webui)
make build-webui

# Or build all Go packages for the host platform (no UI)
go build ./...
```

## Local Read-Only Run (`KUBECONFIG`)

`clusterium-core` can run locally against an explicit `KUBECONFIG` in discovery-only mode (`GRPC_ADDR` unset disables gRPC ingest; discovery uses read-only `get`/`list`/`watch` and never accesses `Secret` resources):

```bash
HTTP_ADDR=127.0.0.1:18080 KUBE_CONTEXT=default KUBECONFIG="${KUBECONFIG:-$HOME/.kube/config}" ./bin/clusterium-core
```

Use the context name from `kubectl config get-contexts` in place of `default`. Open http://127.0.0.1:18080 after `make build-webui` and startup. Local discovery leaves the current context unchanged. Traffic requires connected agents.

By default, `HTTP_ADDR` binds to `127.0.0.1:8080` and `WATCH_NAMESPACE` watches all namespaces. Keep `HTTP_ADDR` bound to loopback for local runs: the read-only API and UI have no user authentication.

When built with `make build-webui`, `clusterium-core` serves the read-only UI on same-origin `/` using WebSocket `/api/v1/stream` with REST `/api/v1/...` fallback. The UI enforces `120`/`180` scene caps, `120` rows/page table pagination, pod flow inspection, camera grouping controls, and a GLB WebGL fallback.

## HTTP Verification (`curl`) & WebSocket Stream

Both `clusterium-core` and `clusterium-agent` expose `GET /healthz`, `GET /readyz`, and `GET /metrics` (plus `/debug/pprof/` when `PPROF_ADDR` is set to a loopback IP).

```bash
# Health, readiness, and metrics
curl -s http://127.0.0.1:8080/healthz
curl -s http://127.0.0.1:8080/readyz
curl -s http://127.0.0.1:8080/metrics | head -n 30

# Cluster summary, inventory, topology, flows, agents, capabilities, and asset manifest
curl -s http://127.0.0.1:8080/api/v1/cluster
curl -s "http://127.0.0.1:8080/api/v1/pods?limit=10&offset=0"
curl -s "http://127.0.0.1:8080/api/v1/services?limit=10&offset=0"
curl -s http://127.0.0.1:8080/api/v1/topology
curl -s http://127.0.0.1:8080/api/v1/flows
curl -s http://127.0.0.1:8080/api/v1/agents
curl -s http://127.0.0.1:8080/api/v1/capabilities
curl -s http://127.0.0.1:8080/api/v1/assets/manifest
```

Additional inventory endpoints: `GET /api/v1/nodes`, `GET /api/v1/namespaces`, `GET /api/v1/workloads`.

### WebSocket (`/api/v1/stream`)

`GET /api/v1/stream` upgrades to WebSocket (`101 Switching Protocols`), sends an initial `snapshot` frame, and streams sequenced `deltas` frames every `BATCH_INTERVAL`. Reconnecting clients can pass `?epoch=<epoch>&after=<seq>` to resume from the retained replay buffer, falling back to a fresh `snapshot` if out of range. Non-empty `Origin` headers must match `Request.Host`, and active subscribers are capped at `64`. See [docs/stream.md](docs/stream.md) for the full protocol.

## Configuration (Environment Variables)

Both binaries are configured exclusively via environment variables (no CLI flags).

### `cmd/clusterium-core`

| Variable | Default | Notes |
| --- | --- | --- |
| `HTTP_ADDR` | `127.0.0.1:8080` | HTTP REST/WS/metrics listen address (Helm chart sets `:8080`) |
| `GRPC_ADDR` | `""` (disabled) | gRPC ingest listen address (Helm chart sets `:9090`) |
| `TLS_CERT_FILE` | `""` | Server TLS certificate PEM (required if `GRPC_ADDR` is set) |
| `TLS_KEY_FILE` | `""` | Server TLS private key PEM (required if `GRPC_ADDR` is set) |
| `AGENT_NAMESPACE` | `""` | Allowed agent Pod/SA namespace (required if `GRPC_ADDR` is set) |
| `AGENT_SERVICE_ACCOUNT` | `""` | Allowed agent ServiceAccount name (required if `GRPC_ADDR` is set) |
| `WATCH_NAMESPACE` | `""` (all) | Restrict namespaced informers to a single namespace |
| `FLOW_TTL` | `5m` | Expiration TTL for flows, observed edges, and stale agents |
| `BATCH_INTERVAL` | `500ms` | WebSocket delta flush interval |
| `KUBE_CONTEXT` | `""` | Explicit kubeconfig context for discovery. Unknown names fail at startup. |
| `KUBECONFIG` | `""` | Local kubeconfig path; falls back to in-cluster, then default rules |
| `ASSET_OVERRIDES` | `""` | Optional JSON file path (`map[string]string`) for asset classification overrides |
| `MAX_ENTITIES` | `50000` | Maximum entities retained in the in-memory store |
| `MAX_FLOWS` | `150000` | Maximum aggregated flows retained in the in-memory store |
| `REPLAY_SIZE` | `8192` | Maximum deltas retained in the replay ring buffer |
| `PPROF_ADDR` | `""` (disabled) | Optional pprof server address; must be a loopback IP (`127.0.0.1:port` / `[::1]:port`) |

### `cmd/clusterium-agent`

| Variable | Default | Notes |
| --- | --- | --- |
| `HTTP_ADDR` | `:8081` | HTTP `/healthz`, `/readyz`, `/metrics` listen address |
| `CORE_ADDR` | *(required)* | Core gRPC `host:port` (Helm chart sets `<core-service-dns>:9090`) |
| `CA_FILE` | *(required)* | Core TLS CA certificate PEM path |
| `TOKEN_FILE` | *(required)* | Projected ServiceAccount JWT token path (`audience: clusterium`) |
| `POD_UID` | *(required)* | Agent Pod UID (used for JWT/Pod binding) |
| `NODE_NAME` | *(required)* | Kubernetes node name |
| `CGROUP_ROOT` | `/sys/fs/cgroup` | Host cgroup v2 mount path |
| `SAMPLE_EVERY` | `1` | Sample 1 out of every N egress packets (`>= 1`) |
| `BATCH_INTERVAL` | `500ms` | Batch flush interval to Core |
| `MAX_KEYS` | `4096` | Maximum distinct flow keys aggregated per batch window |
| `PPROF_ADDR` | `""` (disabled) | Optional pprof server address; must be a loopback IP |

## Packaging & Helm Chart

### OCI Image Layouts (`make images`)

Clusterium does **not** publish or claim prebuilt images on any public container registry. `make images` runs `make build-webui` (so `bin/clusterium-core` includes the embedded Next 15 UI) and `go run ./build` to write local scratch OCI image layouts to `bin/oci-core` and `bin/oci-agent`:

```bash
make images IMAGE_TAG=dev
```

Deploying to a cluster requires loading or publishing the built images separately by the owner (import those OCI layouts into your node runtime / local registry or push them to a registry accessible by your cluster, and set `core.image.repository`/`core.image.tag` and `agent.image.repository`/`agent.image.tag` accordingly).

### Helm Installation (`deploy/helm/clusterium`)

- **Discovery-only** (`clusterium-core` only; no DaemonSet, TLS secret, or gRPC ingest):

```bash
helm install clusterium ./deploy/helm/clusterium \
  --namespace clusterium --create-namespace \
  --set agent.enabled=false
```

- **Full** (`clusterium-core` + Linux eBPF `clusterium-agent` DaemonSet):

```bash
helm install clusterium ./deploy/helm/clusterium \
  --namespace clusterium --create-namespace
```

Optional RBAC toggles in `values.yaml`: `--set rbac.gatewayAPI.enabled=true` and `--set rbac.rollouts.enabled=true`.

To reach the same-origin UI and read-only API on a cluster without adding any extra Service or external exposure (the read-only API lacks user authentication), port-forward to the existing `clusterium-core` Service and open `http://127.0.0.1:18080`:

```bash
KUBECTL_PORT_FORWARD_WEBSOCKETS=false kubectl --context kind-kubereel-dev -n clusterium port-forward --address 127.0.0.1 svc/clusterium-core 18080:8080
```

## Testing & Performance

```bash
# Format check, go vet, static Linux build, and race-enabled unit tests
make check

# Unit tests / race tests / Helm lint & template / Web UI typecheck & tests
make test
make race
make helm
npm --prefix frontend run typecheck
npm --prefix frontend test

# In-memory store and sender benchmarks (100 nodes / 1,000 services / 5,000 pods / 100,000 flows)
go test -bench=. -benchmem ./tests/integration/...
```

Gated live tests (skipped by default):
- `CLUSTERIUM_LIVE_URL=http://127.0.0.1:8080 go test -v ./tests/e2e/...` — verifies live discovery and WebSocket sync against a running Core instance.
- `CLUSTERIUM_LIVE_BPF=1 go test -v ./internal/capture -run TestLiveLoopbackSmoke` — requires Linux with cgroup v2 and `CAP_BPF`/`CAP_NET_ADMIN` (or root).

### Performance & Memory Bounds

Clusterium bounds its store, replay, agent aggregation, WebSocket, and gRPC ingest structures (`MAX_ENTITIES=50000`, `MAX_FLOWS=150000`, `REPLAY_SIZE=8192`, `MAX_KEYS=4096`, `64` WebSocket subscribers with `16`-message send buffers, and `4096` gRPC ingest sessions); `client-go` informer caches follow live cluster inventory. `tests/integration/benchmark_test.go` measures in-process inventory ingestion, flow aggregation, and delta propagation (see [docs/performance.md](docs/performance.md) for measured numbers and exclusions); live cluster traffic, idle targets, and concurrent end-to-end benchmarks have not been executed.
