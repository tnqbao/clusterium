# Clusterium Architecture

Clusterium (`github.com/tnqbao/clusterium`) is a Kubernetes topology discovery and passive network flow observation system built as a Go modular monolith (`cmd/clusterium-core`) paired with a lightweight Linux eBPF node agent (`cmd/clusterium-agent`). It requires no external database, message broker, or extra infrastructure.

## 1. Components

```
+-------------------------------------------------------------------+
| Kubernetes API Server                                             |
|  - Dynamic Shared Informers (14 standard + optional APIs)         |
|  - GET /openid/v1/jwks or /.well-known/openid-configuration (RO)  |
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
- **Informers**: Uses `client-go` dynamic shared informers for 14 standard Kubernetes resource types plus optional discovered APIs.
- **Read-Only Scope**: Strictly `get`, `list`, and `watch`. Never reads `Secret` resources or inspects container/network payloads.
- **DTO Normalization**: Incoming unstructured objects are immediately projected into strict allowlisted DTOs.
- **Ownership & Placement**: Resolves workload hierarchy via UID ownership (`ownerReferences`) and binds Pods to Nodes exclusively via `spec.nodeName`.

## 3. Bounded Incremental Graph & Deterministic Classification
- **In-Memory Graph**: Maintains a bounded, indexed in-memory graph supporting incremental updates, IP-to-workload history, and TTL-based eviction.
- **Provenance & Confidence**: Every node and edge records explicit evidence, confidence score, and origin (`declared`, `observed`, or `inferred`).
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
- **Authorization & Binding**: `clusterium-core` validates tokens against Kubernetes public JWKS and verifies live Pod UID and node binding against the active discovery graph before accepting flow batches.

## 6. External APIs & Streaming (`clusterium-core`)
- **REST & OpenAPI**: Versioned HTTP/REST API (`/api/v1/...`) backed by an OpenAPI specification.
- **WebSocket Streaming**: Provides consistent initial snapshots followed by sequenced, bounded deltas and explicit resync handling when clients fall behind.
- **Metrics**: Exposes bounded operational metrics for discovery, graph state, eBPF ingest, drops, and stream health.

## 7. Packaging & Deployment
- **Helm Chart**: Single Helm chart deploying `clusterium-core` (Deployment) and `clusterium-agent` (DaemonSet) with least-privilege RBAC, minimal Linux capabilities for eBPF, and no external infrastructure dependencies.

### Declared topology capacity
The declared graph limits retained nodes to 50,000, edges to 250,000, and estimated node/index storage to 128 MiB, with a 256 KiB per-node projection limit. Projection field and collection lengths are validated before allocation. An overflow invalidates the graph, emits deterministic removal deltas for all published edges, and rejects further upserts until rebuilt from an authoritative inventory. The graph exposes sticky health and a rejected-upsert counter; Core must propagate the degraded condition to operational readiness and metrics during runtime integration. These bounds are not an exact process RSS limit. Live scale and recovery remain unverified.
