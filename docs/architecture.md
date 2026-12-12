# Clusterium Architecture

Clusterium (`github.com/tnqbao/clusterium`) is a Kubernetes topology discovery and passive network flow observation system built as a Go modular monolith (`cmd/clusterium-core`) paired with a lightweight Linux eBPF node agent (`cmd/clusterium-agent`). It requires no external database, message broker, or extra infrastructure.

## 1. Components

```
+-------------------------------------------------------------------+
| Kubernetes API Server                                             |
|  - Dynamic Shared Informers (14 standard + optional APIs)         |
|  - GET /.well-known/openid-configuration (issuer) AND             |
|    GET /openid/v1/jwks (public signing keys) (RO)                 |
+-------------------+---------------------------+-------------------+
                    | read-only                 | projected SA token
                    | get/list/watch            | (audience-bound)
                    v                           v
+-----------------------------------+   +---------------------------+
| cmd/clusterium-core               |   | cmd/clusterium-agent      |
|  - Discovery & DTO Normalizer     |<--|  - cilium/ebpf cgroup/skb |
|  - Bounded Incremental Graph      |   |  - Node-local aggregation |
|  - Deterministic Asset Classifier |   |  - Loss & capability      |
|    (embedded assets/manifest.json)|   |    heartbeat              |
|  - gRPC v1 Ingest (TLS + JWKS)    |   |  - Degrades to discovery- |
|  - Versioned REST / OpenAPI / WS  |   |    only if eBPF blocked   |
|  - Metrics                        |   +---------------------------+
+-----------------------------------+       gRPC v1 protobuf batches
```

## 2. Kubernetes Discovery & Normalization (`clusterium-core`)
- **Informers**: Uses `client-go` dynamic shared informers for 14 standard Kubernetes resource types plus optional discovered APIs (Gateway API / Argo Rollouts when present and permitted); optional `metrics.k8s.io/v1beta1` is probed for an availability gauge only.
- **Read-Only Scope**: Strictly `get`, `list`, and `watch`. Never reads `Secret` resources or inspects container/network payloads.
- **DTO Normalization**: Incoming unstructured objects are immediately projected into strict allowlisted DTOs.
- **Ownership & Placement**: Resolves workload hierarchy via UID ownership (`ownerReferences`) and binds Pods to Nodes exclusively via `spec.nodeName`.

## 3. Bounded Incremental Graph & Deterministic Classification
- **In-Memory Graph**: Maintains a bounded, indexed in-memory graph supporting incremental updates, IP-to-workload history, and TTL-based eviction.
- **Graph Evidence & Confidence**: Declared edges (`origin: "declared"`) come from Kubernetes resources; observed endpoints and flow edges (`origin: "observed"`) come from L3/L4 flow resolution; higher-level rollups (`workload`, `namespace`, `node`) resolve via the UID `ownerReferences` chain with evidence and confidence. Entities carry no per-entity confidence outside asset classification (`entity.asset.confidence`).
- **Lifecycle Replay**: Supports deterministic state reconstruction and lifecycle replay within bounded history limits.
- **Asset Classification**: Embeds the unmodified 59-entry `assets/manifest.json` and runs deterministic classification to map workloads to visual asset entries.

## 4. Passive eBPF Observation (`clusterium-agent`)
- **eBPF Program**: Uses Linux `cilium/ebpf` with passive `cgroup/skb` hooks to observe socket/cgroup-level traffic metadata without inspecting packet payloads.
- **Node-Local Aggregation**: Aggregates flows in bounded node-local maps/rings to minimize control-plane traffic and enforce memory bounds.
- **Loss & Capability Reporting**: Tracks ring/map drops with explicit loss counters and emits periodic capability heartbeats.
- **Graceful Degradation**: If kernel/eBPF capabilities are unavailable, the agent reports its capability state and degrades cleanly to discovery-only operation.

## 5. Agent-to-Core Transport & Authentication
- **Protocol**: gRPC v1 protobuf batch streaming over TLS.
- **Authentication**: Agents authenticate using projected, audience-bound Kubernetes ServiceAccount tokens.
- **Authorization & Binding**: `clusterium-core` validates tokens against the Kubernetes OIDC issuer and public signing keys (JWKS) and verifies live Pod UID, ServiceAccount, and node binding against the active discovery graph before accepting flow batches.

## 6. External APIs & Streaming (`clusterium-core`)
- **REST & OpenAPI**: Versioned HTTP/REST API (`/api/v1/...`) backed by an OpenAPI specification.
- **WebSocket Streaming**: Provides consistent initial snapshots followed by sequenced, bounded deltas and explicit resync handling when clients fall behind.
- **Metrics**: Exposes bounded operational metrics for discovery, graph state, eBPF ingest, drops, stream health, and an optional `metrics.k8s.io/v1beta1` API availability gauge only.

## 7. Packaging & Deployment
- **Helm Chart**: Single Helm chart deploying `clusterium-core` (Deployment) and `clusterium-agent` (DaemonSet) with least-privilege RBAC, minimal Linux capabilities for eBPF, and no external infrastructure dependencies.
