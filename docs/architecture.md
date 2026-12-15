# Clusterium Architecture

Clusterium (`github.com/tnqbao/clusterium`) is a Kubernetes topology discovery and passive network flow observation system built as a Go modular monolith (`cmd/clusterium-core`) paired with a lightweight Linux eBPF node agent (`cmd/clusterium-agent`). It requires no external database, message broker, or extra infrastructure.

## 1. Components

```
+-------------------------------------------------------------------+
| Kubernetes API Server                                             |
|  - Bounded List/Watch (14 standard + optional APIs)               |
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
- **Bounded controllers**: Uses `client-go` dynamic clients with one synchronous list/watch controller per allowlisted resource (14 standard plus at most seven optional resources). No application event FIFO or shared-informer notification ring is retained.
- **Inventory bounds**: LIST requests use pages of 32 objects and at most two pages are processed concurrently. Each controller retains at most 10,000 projected objects and 32 MiB of estimated DTO/collection bytes; individual projected objects are limited to 256 KiB. All controllers share a 128 MiB estimated-byte budget for live and staging inventories together. These are application inventory limits, not a measurement or exact upper bound on process RSS, transient API decoding, or downstream graph memory.
- **Reconciliation and overflow**: A complete paginated LIST with a consistent collection resource version is staged before opening WATCH at that version. Reconcile by namespace/name and UID; remove missing and replaced objects before upserting changed objects. WATCH events are consumed synchronously. On interruption, readiness becomes false and the controller relists; discovery errors count interruptions (not a guessed number of missed events). Intermediate transitions during an outage may be missed. Capacity exhaustion returns a fatal error rather than silently dropping objects or claiming complete inventory. The Core runtime propagates this error through its fatal component error channel and starts shutdown. Live scale, reconnect and memory measurements remain verification gates.
- **Read-Only Scope**: Strictly `get`, `list`, and `watch`. Never reads `Secret` resources or inspects container/network payloads.
- **DTO Normalization**: Incoming unstructured objects are immediately projected into strict allowlisted DTOs.
- **Ownership & Placement**: Resolves workload hierarchy via UID ownership (`ownerReferences`) and binds Pods to Nodes exclusively via `spec.nodeName`.

## 3. Bounded Incremental Graph & Deterministic Classification
- **In-Memory Graph**: Maintains a bounded, indexed in-memory graph supporting incremental updates, IP-to-workload history, and TTL-based eviction.
- **Provenance & Confidence**: Declared and observed edges and aggregate flows carry explicit evidence, confidence, and provenance where applicable. Entities do not have a general confidence field; classification has its own confidence.
- **Lifecycle Replay**: Supports deterministic state reconstruction and lifecycle replay within bounded history limits.
- **Asset Classification**: Embeds the asset catalog `backend/assets/manifest.json` and runs deterministic classification to map workloads to visual asset entries.
- **Functional asset catalog**: See [the first batch](asset-catalog.md) for model identity, static rendering policy, and validation scope.
- **Pod model families**: Application buildings are shared by generic workloads; databases use the warehouse, RabbitMQ uses the sorting depot, Kafka uses a railway terminal where tracks stand for partitions, and Redis/Valkey/Memcached share an express cache depot. These visuals are illustrative and do not describe the workload’s physical architecture or message contents.

## 4. Passive eBPF Observation (`clusterium-agent`)
- **eBPF Program**: Uses Linux `cilium/ebpf` with passive `cgroup/skb` hooks to observe socket/cgroup-level traffic metadata without inspecting packet payloads.
- **Node-Local Aggregation**: Aggregates flows in bounded node-local maps/rings to minimize control-plane traffic and enforce memory bounds.
- **Loss & Capability Reporting**: Tracks ring/map drops with explicit loss counters and emits periodic capability heartbeats.
- **Graceful Degradation**: If kernel/eBPF capabilities are unavailable, the agent reports its capability state and degrades cleanly to discovery-only operation.

## 5. Agent-to-Core Transport & Authentication
- **Protocol**: gRPC v1 protobuf batch streaming over TLS.
- **Authentication**: Agents authenticate using projected, audience-bound Kubernetes ServiceAccount tokens.
- **Authorization & Binding**: `clusterium-core` validates tokens against the Kubernetes OIDC issuer and public JWKS and checks Pod UID, node, ServiceAccount, phase and termination before accepting batches. Core reads identity from the active Pods controller. When discovery watches a different namespace, a separate identity-only Pods controller uses the same bounded list/watch implementation, shared page slots, and shared inventory budget. The private projection does not enter the topology. Binding closes when the controller is unready, cancelled or out of capacity.

## 6. External APIs & Streaming (`clusterium-core`)
- **REST & OpenAPI**: Versioned HTTP/REST API (`/api/v1/...`) backed by an OpenAPI specification.
- **WebSocket Streaming**: Provides consistent initial snapshots followed by sequenced, bounded deltas and explicit resync handling when clients fall behind.
- **Metrics**: Exposes bounded operational metrics for discovery, graph state, eBPF ingest, drops, stream health, and the optional metrics.k8s.io/v1beta1 API availability gauge (not resource utilization).

## 7. Packaging & Deployment
- **Helm Chart**: Single Helm chart deploying `clusterium-core` (Deployment) and `clusterium-agent` (DaemonSet) with least-privilege RBAC, minimal Linux capabilities for eBPF, and no external infrastructure dependencies.

### Declared topology capacity
The declared graph limits retained nodes to 50,000, edges to 250,000, and estimated node/index storage to 128 MiB, with a 256 KiB per-node projection limit. Projection field and collection lengths are validated before allocation. An overflow invalidates the graph, emits deterministic removal deltas for all published edges, and rejects further upserts until rebuilt from an authoritative inventory. The graph exposes sticky health and a rejected-upsert counter; The store exposes dependent graph/index health and the HTTP readiness endpoint checks that health. Detailed capacity/loss counters and authentication invalidation on interrupted discovery still require verification and follow-up. These bounds are not an exact process RSS limit. Live scale and recovery remain unverified.
