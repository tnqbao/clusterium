# Clusterium

![Clusterium](docs/images/clusterium-readme.png)

<p align="left">
  <img src="docs/images/clusterium-icon.png" alt="Clusterium Icon" width="48" />
</p>

**Clusterium** (`github.com/tnqbao/clusterium`) is a Go Kubernetes topology discovery and passive eBPF flow observation system. It consists of a modular monolith control-plane service (`cmd/clusterium-core`) and a lightweight Linux node daemon (`cmd/clusterium-agent`), with bounded in-memory state and no external database or message broker dependencies.

## Status

- **Implemented and locally checked on the integrated backend (develop `c91b77f`, 2026-12-14):** Go formatting, vet, build, race suite, 15 API route contract checks, static Linux binaries, OCI image layout generation, Helm lint/template, and local in-process benchmarks. CI on the reviewed head of PR #25 also passed.
- **Features:** bounded Kubernetes list/watch discovery, indexed topology and replay, deterministic 60-entry asset classification, TLS/OIDC/JWKS gRPC ingestion, read-only HTTP/REST and WebSocket streaming, Prometheus operational metrics, and passive Linux eBPF capture with discovery-only fallback.
- **Read-only dashboard:** Clusterium shows bounded topology, inventory, Pod flow aggregates and recent Agent reports. The frontend was tested in a browser using fixture data; see the open gates below for live validation.
- **Historical evidence only:** the earlier single-node Kind tests and eBPF/Helm observations recorded in [telemetry limitations](docs/telemetry-limitations.md#7-verification-scope) used a different source tree. They do not establish live verification of the current integrated backend.
- **Open gates:** live discovery/resync, real traffic, token rotation and multi-node soak on the integrated revision, clean Helm lifecycle, production performance, optional API/RBAC behavior, live fail-closed authorization during interrupted discovery. See [TODO.md](TODO.md).

## Repository layout

- `backend/`: Go module, components, API contracts, and tests.
- `frontend/`: Next.js app, models, and frontend tests.
- `deploy/`: Helm chart. Run Makefile targets from the repository root. Go package paths such as cmd/, internal/, assets/, tests/, and bpf/ in the project docs are relative to backend/.

## Contracts & Documentation

- [Engineering Rules](RULE_MUST_FOLLOW.md) — Go, concurrency, security, testing, and Git Flow standards
- [Architecture](docs/architecture.md) — system design for `clusterium-core` and `clusterium-agent`
- [OpenAPI v1 Specification](backend/api/openapi/clusterium.yaml) — HTTP/REST `/api/v1/...` schema
- [WebSocket Stream Protocol](docs/stream.md) — `/api/v1/stream` handshake, `epoch`/`after` resume, message formats, and backpressure
- [Telemetry Limitations](docs/telemetry-limitations.md) — eBPF, kernel, sampling, attribution, TLS/CA rotation, and verification boundaries
- [Local Microbenchmarks](docs/performance.md) — measured in-process benchmark results and exclusions
- [Implementation Checklist](TODO.md) — tracked build and verification gates
- [Asset Manifest](backend/assets/manifest.json) — embedded 60-entry asset catalog for deterministic classification
- [Telemetry Protobuf v1](backend/api/proto/v1/telemetry.proto) — agent-to-core gRPC batch contract

## Building (Go 1.26 and Node 22 for the UI)

Requires Go `1.26.0` (as declared in [go.mod](backend/go.mod)). The embedded dashboard also requires Node 22 and npm.

```bash
# Build static Linux binaries into bin/clusterium-core and bin/clusterium-agent
make build

# Build the embedded dashboard into bin/clusterium-core-webui
make build-webui

# Or build all Go packages for the host platform without the dashboard
go -C backend build ./...
```

## Local Read-Only Run (`KUBECONFIG`)

`clusterium-core` can run locally against the current `KUBECONFIG` context in discovery-only mode (`GRPC_ADDR` unset disables gRPC ingest; discovery uses read-only `get`/`list`/`watch` and never accesses `Secret` resources):

```bash
KUBECONFIG="${KUBECONFIG:-$HOME/.kube/config}" ./bin/clusterium-core
```

By default, `HTTP_ADDR` binds to `127.0.0.1:8080` and `WATCH_NAMESPACE` watches all namespaces.

To run with the dashboard, use `./bin/clusterium-core-webui` in the same command and open `http://127.0.0.1:8080/`. The dashboard uses same-origin WebSocket streaming with REST fallback and an inventory view when WebGL is unavailable. It shows at most 120 buildings and 180 links per view. Inventory lists have 120 rows per page.

## HTTP Verification (`curl`) & WebSocket Stream

The HTTP API has no user authentication; keep it on loopback or a trusted private network and use an authenticated reverse proxy before exposing it. Both `clusterium-core` and `clusterium-agent` expose `GET /healthz`, `GET /readyz`, and `GET /metrics` (plus `/debug/pprof/` when `PPROF_ADDR` is set to a loopback IP).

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
| `DISCOVER_GATEWAY_API` | `false` | Enable allowlisted Gateway resources when both installed and granted by RBAC |
| `DISCOVER_ROLLOUTS` | `false` | Enable Argo Rollouts when both installed and granted by RBAC |
| `WATCH_NAMESPACE` | `""` (all) | Restrict namespaced discovery controllers to a single namespace |
| `FLOW_TTL` | `5m` | Expiration TTL for flows, observed edges, and stale agents |
| `BATCH_INTERVAL` | `500ms` | WebSocket delta flush interval |
| `KUBECONFIG` | `""` | Local kubeconfig path used for discovery |
| `KUBE_CONTEXT` | `""` | Use a named kubeconfig context without changing the current context; errors if the named context has no API server |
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

Clusterium does **not** publish or claim prebuilt images on any public container registry. `make images` builds the embedded Core and Go-only Agent binaries and runs `go -C backend run ./build` to write local scratch OCI image layouts to `bin/oci-core` and `bin/oci-agent`:

```bash
make images IMAGE_TAG=local-$(git rev-parse --short HEAD)
```

Before installing the Helm chart on a cluster, use the same unique tag in the image layouts and chart values. Import those OCI layouts into your node runtime / local registry or push them to a registry accessible by your cluster, and set `core.image.repository`/`core.image.tag` and `agent.image.repository`/`agent.image.tag` accordingly.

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

Optional RBAC toggles in `values.yaml` (enable only for installed APIs you intend to observe; the chart sets the matching ConfigMap flags. For manual deployments upgrading from implicit discovery, set the appropriate opt-in only when the API is installed and permissions are granted. Disabled groups are not probed. An enabled advertised API with forbidden list/watch keeps readiness false.): `--set rbac.gatewayAPI.enabled=true` and `--set rbac.rollouts.enabled=true`.

For local access without exposing topology externally, port-forward the existing ClusterIP Service and open `http://127.0.0.1:18080/`. Replace `YOUR_CONTEXT` with an approved test cluster context.

```bash
kubectl --context YOUR_CONTEXT -n clusterium port-forward --address 127.0.0.1 svc/clusterium-core 18080:8080
```

## Testing & Performance

```bash
# Format check, go vet, static Linux build, and race-enabled unit tests
make check

# Go tests, Helm lint/template, and frontend checks
make test
make race
make helm
npm --prefix frontend ci --ignore-scripts --no-audit --no-fund
npm --prefix frontend run typecheck
npm --prefix frontend test

# In-memory store and sender benchmarks (100 nodes / 1,000 services / 5,000 pods / 100,000 flows)
go -C backend test -bench=. -benchmem ./tests/integration/...
```

Gated live tests (skipped by default):
- `CLUSTERIUM_LIVE_URL=http://127.0.0.1:8080 go -C backend test -v ./tests/e2e/...` — verifies live discovery and WebSocket sync against a running Core instance.
- `CLUSTERIUM_LIVE_BPF=1 go -C backend test -v ./internal/capture -run TestLiveLoopbackSmoke` — requires Linux with cgroup v2 and `CAP_BPF`/`CAP_NET_ADMIN` (or root).

### Performance & Memory Bounds

Clusterium bounds its store, replay, agent aggregation, WebSocket, and gRPC ingest structures (`MAX_ENTITIES=50000`, `MAX_FLOWS=150000`, `REPLAY_SIZE=8192`, `MAX_KEYS=4096`, 64 WebSocket subscribers, four shared snapshot/replay work slots, and 4096 gRPC ingest sessions). The main discovery engine uses paginated bounded list/watch controllers, with a shared 128 MiB estimated inventory budget; see [architecture](docs/architecture.md). These are not process RSS limits. A dedicated agent identity controller, when needed, shares the same inventory budget and keeps its projection out of public topology. Its count limit is the smaller of MAX_ENTITIES and 10,000 Pods, applied across the configured agent namespace; a capacity failure is logged and stops Core instead of accepting from a partial inventory. `backend/tests/integration/benchmark_test.go` measures in-process inventory ingestion, flow aggregation, and delta propagation (see [docs/performance.md](docs/performance.md) for measured numbers and exclusions); live traffic and idle targets on the integrated revision, and concurrent end-to-end benchmarks, remain unverified.
