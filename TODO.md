# Clusterium Implementation & Verification Checklist

All unverified items remain open (`[ ]`) until implemented and directly verified.

## 1. Repository & Core Runtime
- [ ] Initialize `go.mod` (`github.com/tnqbao/clusterium`) and package layout (`cmd/clusterium-core`, `cmd/clusterium-agent`, `internal/...`)
- [ ] Implement explicit constructor-based DI wiring in `cmd/` entrypoints
- [ ] Implement structured `log/slog` configuration, context propagation, and bounded graceful shutdown (`SIGINT`/`SIGTERM`)
- [ ] Set up CI workflow (`gofmt`, `go vet`, `go build`, `go test -race ./...`)

## 2. Kubernetes Discovery & Normalization (`clusterium-core`)
- [ ] Implement bounded `client-go` paginated list/watch controllers for the 14 standard Kubernetes resource types plus optional discovered APIs; verify overflow rejection and relist reconciliation
- [ ] Enforce read-only `get`/`list`/`watch` scope (explicitly exclude `Secret` resources and container/network payloads)
- [ ] Implement allowlisted DTO normalizers with UID-based ownership resolution and `spec.nodeName`-only pod-to-node binding

## 3. Bounded Incremental Graph & Asset Classification
- [ ] Implement bounded in-memory incremental indexed graph with IP history and TTL eviction
- [ ] Track explicit evidence, confidence, and provenance (`declared`, `observed`, `inferred`) on graph entities/edges
- [ ] Implement bounded lifecycle replay support
- [ ] Embed unmodified 59-entry `assets/manifest.json` (`//go:embed`) and implement deterministic workload-to-asset classifier

## 4. Passive eBPF Agent (`cmd/clusterium-agent`)
- [ ] Implement Linux `cilium/ebpf` passive `cgroup/skb` program and loader (metadata only, no payload inspection)
- [ ] Implement node-local bounded aggregation, ring/map overflow loss accounting, and backpressure
- [ ] Implement capability heartbeat and clean degradation to discovery-only mode when eBPF is unavailable

## 5. gRPC v1 Transport & Auth
- [ ] Define protobuf v1 batch schema and generate Go bindings
- [ ] Implement TLS-secured gRPC v1 server (`clusterium-core`) and streaming batch client (`clusterium-agent`)
- [ ] Configure projected, audience-bound ServiceAccount token loading on the agent
- [ ] Implement Kubernetes public JWKS validation and live Pod UID / node binding checks on Core

## 6. External APIs & Metrics (`clusterium-core`)
- [ ] Implement versioned REST API (`/api/v1/...`) and OpenAPI specification
- [ ] Implement WebSocket streaming with consistent initial snapshots, sequenced bounded deltas, and client resync
- [ ] Expose bounded operational metrics

## 7. Helm Chart & Security
- [ ] Author Helm chart for `clusterium-core` and `clusterium-agent` with no external infrastructure dependencies
- [ ] Enforce least-privilege RBAC, non-root Core execution, and minimal Linux capabilities for Agent eBPF

## 8. Verification Gates
- [ ] **Unit & Race**: All packages pass `gofmt`, `go vet`, and `go test -race ./...`
- [ ] **Live Discovery**: Verified read-only discovery and normalization against a live Kubernetes cluster
- [ ] **Real Traffic**: Verified `clusterium-agent` `cgroup/skb` passive flow observation and Core ingestion under real pod-to-pod/service traffic
- [ ] **Rollout**: Verified rolling upgrades, reconnects, token rotation, and WebSocket snapshot/delta resync without unbounded memory growth
- [ ] **Helm**: Verified Helm lint, template rendering, and clean install/upgrade/uninstall on cluster
- [ ] **Benchmarks**: Verified memory, CPU, and latency budgets at target scale: 100 nodes / 1,000 services / 5,000 pods / 100,000 flows
