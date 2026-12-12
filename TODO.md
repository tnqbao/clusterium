# Clusterium Implementation & Verification Checklist

All unverified items remain open (`[ ]`) until implemented and directly verified.

## 1. Repository & Core Runtime
- [x] Initialize `go.mod` (`github.com/tnqbao/clusterium`) and package layout (`cmd/clusterium-core`, `cmd/clusterium-agent`, `internal/...`)
- [x] Implement explicit constructor-based DI wiring in `cmd/` entrypoints
- [x] Implement structured `log/slog` configuration, context propagation, and bounded graceful shutdown (`SIGINT`/`SIGTERM`)
- [x] Set up CI workflow (`gofmt`, `go vet`, `go build`, `go test -race ./...`) *(workflow definition checked in; remote CI pending)*

## 2. Kubernetes Discovery & Normalization (`clusterium-core`)
- [x] Implement `client-go` dynamic shared informers for the 14 standard Kubernetes resource types plus optional discovered APIs (with optional `metrics.k8s.io/v1beta1` exposed as an availability gauge only)
- [x] Enforce read-only `get`/`list`/`watch` scope (explicitly exclude `Secret` resources and container/network payloads)
- [x] Implement allowlisted DTO normalizers with UID-based ownership resolution and `spec.nodeName`-only pod-to-node binding

## 3. Bounded Incremental Graph & Asset Classification
- [x] Implement bounded in-memory incremental indexed graph with IP history and TTL eviction
- [x] Track explicit evidence and confidence on declared Kubernetes edges, observed L3/L4 flow endpoints/edges, UID-owner-chain rollups, and asset classification (no per-entity confidence outside classification)
- [x] Implement bounded lifecycle replay support
- [x] Embed unmodified 59-entry `assets/manifest.json` (`//go:embed`) and implement deterministic workload-to-asset classifier

## 4. Passive eBPF Agent (`cmd/clusterium-agent`)
- [x] Implement Linux `cilium/ebpf` passive `cgroup/skb` program and loader (metadata only, no payload inspection) *(checked-in eBPF program/loader; `CLUSTERIUM_LIVE_BPF=1` failed with kernel `operation not permitted`)*
- [x] Implement node-local bounded aggregation, ring/map overflow loss accounting, and backpressure
- [x] Implement capability heartbeat and clean degradation to discovery-only mode when eBPF is unavailable *(verified with agent binary)*

## 5. gRPC v1 Transport & Auth
- [x] Define protobuf v1 batch schema and generate Go bindings
- [x] Implement TLS-secured gRPC v1 server (`clusterium-core`) and streaming batch client (`clusterium-agent`)
- [x] Configure projected, audience-bound ServiceAccount token loading on the agent
- [x] Implement Kubernetes public JWKS validation and live Pod UID / node binding checks on Core

## 6. External APIs & Metrics (`clusterium-core`)
- [x] Implement versioned REST API (`/api/v1/...`) and OpenAPI specification ([api/openapi/clusterium.yaml](api/openapi/clusterium.yaml))
- [x] Implement WebSocket streaming with consistent initial snapshots, sequenced bounded deltas, and client resync
- [x] Expose bounded operational metrics (including optional `metrics.k8s.io/v1beta1` availability gauge only)

## 7. Helm Chart & Security
- [x] Author Helm chart for `clusterium-core` and `clusterium-agent` with no external infrastructure dependencies *(lint/template verified for both modes and TLS service DNS; live cluster deployment pending)*
- [x] Enforce least-privilege RBAC, non-root Core execution, and minimal Linux capabilities for Agent eBPF *(lint/template verified; live cluster deployment pending)*

## 8. Verification Gates
- [x] **Unit & Race**: Verified locally (`gofmt`, `go build`, `go vet`, `go test -race ./...`), static binaries, both local OCI image layouts (every blob hash and executable), OpenAPI validator, and Helm lint/template (both modes and TLS service DNS)
- [x] **Clean Code Review**: Completed with agent loss counter regression tests, early returns, and complexity review
- [x] **Live Discovery**: Verified read-only discovery and WebSocket sync twice against local Kind Kubernetes `v1.32.2` (`14` types synced, `6` namespaces, `10` pods, `12` workload records, `3` services, `45` entities / `76` edges / `10` placements, WebSocket resume/gap recovery) plus a scoped `WATCH_NAMESPACE=kube-system` run
- [ ] **Real Traffic**: Verified `clusterium-agent` `cgroup/skb` passive flow observation and Core ingestion under real pod-to-pod/service traffic *(`CLUSTERIUM_LIVE_BPF=1` failed with kernel `operation not permitted`)*
- [ ] **Rollout**: Verified rolling upgrades, reconnects, token rotation, multi-node behavior, and WebSocket snapshot/delta resync without unbounded memory growth *(WebSocket resume/gap recovery verified on single-node Kind; live rollout, multi-node, and token rotation pending)*
- [ ] **Helm**: Verified Helm lint, template rendering, and clean install/upgrade/uninstall on cluster *(lint/template verified for `agent.enabled=true`, `agent.enabled=false`, and TLS service DNS; live cluster install/upgrade/uninstall pending)*
- [x] **Local Microbenchmarks**: Measured in-process inventory, flow aggregation, delta propagation, and agent `Add` microbenchmarks (see [docs/performance.md](docs/performance.md))
- [ ] **Benchmarks**: Verified production memory, CPU (including idle targets), concurrent load, and live-cluster latency budgets at target scale: 100 nodes / 1,000 services / 5,000 pods / 100,000 flows *(pending)*
- [ ] **Remote CI**: Remote CI workflow execution *(workflow definition checked in; pending)*
