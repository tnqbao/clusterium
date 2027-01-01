# Clusterium Implementation & Verification Checklist

All unverified items remain open (`[ ]`) until implemented and directly verified.

## 1. Repository & Core Runtime
- [x] Initialize `go.mod` (`github.com/tnqbao/clusterium`) and package layout (`cmd/clusterium-core`, `cmd/clusterium-agent`, `internal/...`)
- [x] Implement explicit constructor-based DI wiring in `cmd/` entrypoints
- [x] Implement structured `log/slog` configuration, context propagation, and bounded graceful shutdown (`SIGINT`/`SIGTERM`)
- [x] Set up CI workflow (`gofmt`, `go vet`, `go build`, `go -C backend test -race ./...`)

## 2. Kubernetes Discovery & Normalization (`clusterium-core`)
- [x] Implement bounded main `client-go` paginated list/watch controllers for the 14 standard Kubernetes resource types plus optional discovered APIs; local overflow/relist tests pass (live verification below)
- [x] Enforce read-only `get`/`list`/`watch` scope (explicitly exclude `Secret` resources and container/network payloads)
- [x] Implement allowlisted DTO normalizers with UID-based ownership resolution and `spec.nodeName`-only pod-to-node binding

## 3. Bounded Incremental Graph & Asset Classification
- [x] Implement bounded in-memory incremental indexed graph with IP history and TTL eviction
- [x] Track evidence, confidence and provenance on edges/flows, and classification confidence on entities
- [x] Implement bounded lifecycle replay support
- [x] Embed unmodified 59-entry `assets/manifest.json` (`//go:embed`) and implement deterministic workload-to-asset classifier

## 4. Passive eBPF Agent (`cmd/clusterium-agent`)
- [ ] Implement Linux `cilium/ebpf` passive `cgroup/skb` program and loader (metadata only, no payload inspection)
- [x] Implement node-local bounded aggregation, ring/map overflow loss accounting, and backpressure
- [x] Implement capability heartbeat and clean degradation to discovery-only mode when eBPF is unavailable

## 5. gRPC v1 Transport & Auth
- [x] Define protobuf v1 batch schema and generate Go bindings
- [x] Implement TLS-secured gRPC v1 server (`clusterium-core`) and streaming batch client (`clusterium-agent`)
- [x] Configure projected, audience-bound ServiceAccount token loading on the agent
- [ ] Implement Kubernetes public JWKS validation and live Pod UID / node binding checks on Core

## 6. External APIs & Metrics (`clusterium-core`)
- [x] Implement versioned REST API (`/api/v1/...`) and OpenAPI specification
- [x] Implement WebSocket streaming with consistent initial snapshots, sequenced bounded deltas, and client resync
- [x] Expose bounded operational metrics

## 7. Helm Chart & Security
- [x] Author Helm chart for `clusterium-core` and `clusterium-agent` with no external infrastructure dependencies
- [ ] Enforce least-privilege RBAC, non-root Core execution, and minimal Linux capabilities for Agent eBPF

## 8. Verification Gates
- [x] **Unit & Race**: On integrated develop `c91b77f`, formatting, vet, build, race tests, 15 API contract checks, OCI generation and Helm lint/template passed locally; PR #25 exact-head CI passed
- [ ] **Live Discovery**: Verified read-only discovery and normalization against a live Kubernetes cluster
- [ ] **Real Traffic**: Verified `clusterium-agent` `cgroup/skb` passive flow observation and Core ingestion under real pod-to-pod/service traffic
- [ ] **Rollout**: Verified rolling upgrades, reconnects, token rotation, and WebSocket snapshot/delta resync without unbounded memory growth
- [ ] **Helm**: Verified Helm lint, template rendering, and clean install/upgrade/uninstall on cluster
- [ ] **Benchmarks**: Verified memory, CPU, and latency budgets at target scale: 100 nodes / 1,000 services / 5,000 pods / 100,000 flows

- [x] **Local Microbenchmarks**: Inventory, flow aggregation, delta propagation and steady-state Agent Add measured on 2026-12-14 ([results](docs/performance.md)); not production performance budgets.
- [ ] **Optional APIs / RBAC**: Gateway API and Rollouts are explicit opt-ins. Verify on a live cluster that disabled groups leave Core ready and that enabled but forbidden advertised groups are reported unready, without broadening RBAC.
- [ ] **Agent Pod Binding**: Verify the bounded, fail-closed Pods controllers during live watch interruption, token rotation, namespace-scoped Helm rollout, and capacity rejection. Local tests cover watch recovery, queue freshness, capacity, and private projection.
- [ ] **Dashboard access control**: HTTP read-only API is not user-authenticated; keep private or behind an authenticated proxy.
- [x] **Frontend and monorepo layout**: Existing frontend branches are integrated; Go sources and the module are in backend/, the UI remains in frontend/, and local static export with tagged Core plus headless Go tests passed.

Historical single-node Kind/eBPF/Helm evidence is retained in [telemetry limitations](docs/telemetry-limitations.md); it does not close live gates for the current integrated revision.

## 9. Read-Only Web UI

- [x] **Local frontend**: Typecheck, unit tests, and static export; Chromium fixture checks for GLB loading, REST fallback, selection, and the no-WebGL view.
- [ ] **Live dashboard**: Verify the packaged UI via port-forward on the current integrated revision; check live WebSocket snapshots/deltas and reconcile UI counts against the API.
- [ ] **Optional console rollout**: Verify the packaged browser console behind the trusted HTTPS gateway with existing Viewer credentials, scoped server-side authorization, and restart/scale disabled unless explicitly configured. Verify host-side key provisioning and rotation on a dedicated test console.
- [ ] **Live browser performance**: Measure render calls, responsiveness, memory, and update cost on realistic topologies. Unit caps are not browser or production performance guarantees.

- [ ] **Incident Center**: Verify in an actual browser and a disposable live cluster, including current failure, recovery, off-map selection and unready discovery while WebSocket stays connected.
