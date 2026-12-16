# Clusterium Telemetry & Discovery Limitations

This document describes the exact boundaries, kernel requirements, sampling/loss semantics, identity attribution limits, authentication/TLS behavior, and verification status of Clusterium (`github.com/tnqbao/clusterium`) as implemented in the repository.

## 1. eBPF Capture Scope (`bpf/cgroup_skb_egress.bpf.c` & `internal/capture`)

- **Linux cgroup v2 `cgroup_skb/egress` only**:
  - `clusterium-agent` attaches a single eBPF hook (`SEC("cgroup_skb/egress")`, `ebpf.AttachCGroupInetEgress`) at `CGROUP_ROOT` (default `/sys/fs/cgroup`).
  - Ingress packets, XDP, TC, kprobes, and socket filters are **not** attached.
  - `detectCgroupV2` checks `statfs` for `CGROUP2_SUPER_MAGIC`; cgroup v1 hierarchies are rejected.
  - Non-Linux platforms return `capture.ErrUnsupportedOS`.
- **Kernel >= 5.8 ringbuf & little endian**:
  - `probeKernelFeatures` requires kernel support for `ebpf.CGroupSKB` and `ebpf.RingBuf` (`BPF_MAP_TYPE_RINGBUF`, introduced in Linux 5.8).
  - eBPF bytecode is generated with `bpf2go -target bpfel` (`internal/capture/capture_bpfel.o`), and `internal/capture/decode.go` decodes `packet_event` records using `binary.LittleEndian`. Big-endian hosts are not supported.
- **Capabilities & kernel policies**:
  - The Helm DaemonSet grants `CAP_BPF` and `CAP_NET_ADMIN` (`privileged: false`, `allowPrivilegeEscalation: false`, `runAsUser: 0`).
  - Host LSM policies (SELinux/AppArmor), seccomp profiles, `kernel.unprivileged_bpf_disabled`, or missing capabilities/cgroup2 can still block BPF loading or attachment.
  - When capture initialization fails, `clusterium-agent` logs the error, sets its capability to `discovery-only`, marks `/readyz` ready, and continues sending capability heartbeats to `clusterium-core`.
- **Optional runtime capture switch**:
  - To opt in, pre-create a dedicated ConfigMap in the release namespace with
    `data.enabled: "false"` or `"true"`. Set `agent.captureControl.configMapName` to
    its name and use the matching Agent build. No additional Agent RBAC is needed.
    Without this setting, capture still starts as before. The ConfigMap is
    independent of Helm so an upgrade does not reset a runtime pause.
  - Kubelet projects the key into a read-only directory. Agents poll it every
    two seconds **after** propagation, which can take minutes. A missing or
    malformed local value pauses capture; an unreachable API server can leave
    the last projection in place. This is a cost control, not a security boundary.
  - Pause cancels the capture worker and waits for its eBPF link, ring buffer,
    and maps to close. Already observed packets can finish delivery
    (`draining`); old flows expire by Core TTL. Verify fresh `paused` heartbeats
    on each current Agent rather than relying on the desired setting alone.
    Discovery, Agent readiness and heartbeat traffic continue. A subsequent
    `"true"` starts capture again; a failed attach reports `discovery-only`.
    A teardown error reports `stop-failed` instead of acknowledging a pause;
    investigate the affected node before restarting the Agent.
- **Passive metadata only (no payload or packet modification)**:
  - The eBPF program reads only L3/L4 header fields via `bpf_skb_load_bytes`, `bpf_skb_cgroup_id(skb)`, and `skb->len`. It always returns `1` (allow) and never inspects application payloads or drops/modifies packets.
- **`skb->len` is not wire-exact**:
  - Reported byte counts use `skb->len` at `cgroup_skb/egress`, which reflects kernel socket-buffer length prior to NIC/driver L2 framing, GSO/TSO segmentation, or tunnel/encapsulation overhead.

## 2. Protocol & Packet Parsing Limitations

- **Supported protocols**: Only `ETH_P_IP` (IPv4) and `ETH_P_IPV6` (IPv6) carrying `IPPROTO_TCP` (6) or `IPPROTO_UDP` (17) are recorded.
- **Unsupported / ignored traffic**:
  - Non-IP traffic (e.g., ARP) and other L4 protocols (ICMP, ICMPv6, SCTP, GRE, ESP, etc.) are ignored.
  - **IPv4 fragments**: Packets with `(frag_off & 0x3FFF) != 0` are ignored.
  - **IPv6 extension headers**: Extension header traversal is bounded to at most 4 iterations over `HOPOPTS`, `ROUTING`, and `DSTOPTS`. Packets with `IPPROTO_FRAGMENT`, more than 4 extension headers, or other next-headers are ignored.
- **No inferred L7, RTT, or connection counts**:
  - Emitted flows contain only L3/L4 5-tuple metadata, `cgroup_id`, `bytes`, `packets` (1 per sampled `skb`), `direction` (`"egress"`), `node`, and observation timestamp.
  - Clusterium does **not** parse L7 protocols (HTTP/gRPC/DNS), measure RTT/latency, or track TCP connection/handshake counts.

## 3. Sampling, Aggregation, and Loss Accounting

- **Sampling (`SAMPLE_EVERY`)**:
  - When `SAMPLE_EVERY > 1`, a per-CPU counter (`sample_counter`) admits 1 out of every N packets (`cur % sample_n == 0`).
  - Byte and packet counters reflect **raw sampled observations** and are not multiplied or extrapolated by `SAMPLE_EVERY`.
- **Kernel ringbuf drops**:
  - The eBPF `events` ring buffer is fixed at `256 * 1024` bytes (256 KiB). When full, `bpf_ringbuf_reserve` fails and increments `drop_counter`.
  - Userspace polls `drop_counter` every `250ms` and reports incremental drops via `Sender.Lost`.
- **Agent & Core bounds**:
  - `clusterium-agent` (`internal/sender`) aggregates flows per `BATCH_INTERVAL` up to `MAX_KEYS` (clamped to `4096`); additional keys in that window are dropped and counted as `lost`. Failed gRPC sends after `5` retries drop the batch (`batchesDropped`).
  - `clusterium-core` (`internal/state`) caps retained flows at `MAX_FLOWS` (default `150000`) and entities at `MAX_ENTITIES` (default `50000`), evicting/dropping with `clusterium_store_dropped_total`.

## 4. Identity Resolution & Ambiguity (`internal/identity`)

- **Shared / `hostNetwork` IPs**:
  - `hostNetwork: true` pods share the node's IP address. Without a unique non-hostNetwork match, `internal/identity` marks the endpoint as `ip:<addr>` with evidence `host_network_ambiguous` and low confidence (`0.2`).
- **Ambiguous IP / Endpoint mappings**:
  - When multiple active entities or endpoints share an IP at the observation timestamp, resolution falls back to `ip:<addr>` with `ambiguous_ip` or `ambiguous_endpoint` (`0.2` confidence).
- **Cgroup ID enrichment**:
  - While the eBPF program emits `cgroup_id` and `internal/identity` indexes `CgroupID` when present on container DTOs, Kubernetes Pod API objects normalized by `internal/discovery` do not include host kernel cgroup IDs, so IP + `Node` + historical interval matching is used in practice.

## 5. Authentication, Role/JWT Binding, and TLS/CA Rotation

- **Role & JWT binding (`internal/auth` & `cmd/clusterium-core`)**:
  - `clusterium-core` validates gRPC bearer tokens (RS256) against Kubernetes OIDC discovery (`/.well-known/openid-configuration`) and JWKS (`/openid/v1/jwks`), caching keys for `5m`.
  - Tokens must match `aud="clusterium"`, `sub="system:serviceaccount:<AGENT_NAMESPACE>:<AGENT_SERVICE_ACCOUNT>"`, `kubernetes.io.namespace`, `kubernetes.io.serviceaccount.name`, `kubernetes.io.pod.uid == agentID`, and (if present) `kubernetes.io.node.name == node`.
  - By default, binding uses the state store; when WATCH_NAMESPACE is nonempty and differs from AGENT_NAMESPACE, the dedicated agentPodBinder watches the agent namespace. Both check UID, Running phase, termination, node and ServiceAccount. The dedicated informer is not a bounded list/watch controller, and neither path currently guarantees immediate binding invalidation during a watch interruption. These are open hardening items, not a claim of fully fail-closed live authorization.
- **TLS & CA rotation**:
  - `clusterium-core` loads `TLS_CERT_FILE` and `TLS_KEY_FILE` once at startup (`tls.LoadX509KeyPair`); there is no in-process certificate hot-reload.
  - `clusterium-agent` loads `CA_FILE` once at startup in `sender.New`; there is no CA hot-reload.
  - `TOKEN_FILE` is read on dial/reconnect and polled independently while streaming; a changed token causes a replacement stream while preserving session and sequence. Local rotation regression tests passed; live projected token rotation and recovery from stalled credential reads remain open. Rotating Core's TLS certificate or CA requires restarting the affected pods (the Helm chart annotates pod templates with `clusterium.io/tls-revision`).

## 6. Optional Kubernetes Discovery (`internal/discovery`)

- `clusterium-core` watches 14 built-in Kubernetes resource types using read-only `get`/`list`/`watch` and never accesses `Secret` resources.
- Optional allowlisted APIs (Gateway API `gateways`, `httproutes`, `grpcroutes`, `tcproutes`, `tlsroutes`, `udproutes`, and Argo `rollouts`) are selected when advertised by discovery. RBAC is separately controlled by `rbac.gatewayAPI.enabled` and `rbac.rollouts.enabled` (both default false). If advertised but forbidden, the controller retries, reports not ready and logs errors; automatic optional API permission gating is still open.

## 7. Verification Scope

The Kind observations below are historical records from 2026-12-13, not tests re-executed against the integrated backend. On develop `c91b77f` (2026-12-14), the local Go suite, static binaries, OCI generation, Helm lint/template and API contract tests passed, and PR #25 CI passed. Live gates remain open for this integrated revision.

- **Historical verification evidence**:
  - Go build, `go vet`, and the local unit and `-race` test suite passed.
  - Live read-only Kubernetes `v1.32.2` local Kind single-node discovery & WebSocket verification passed: `14` resource types synced, `6` namespaces, `10` pods, `12` workload records, `3` services, `45` total entities / `76` edges / `10` placements, and WebSocket resume and gap recovery against real UID sets.
  - `clusterium-agent` binary ran and degraded cleanly to `discovery-only` fallback mode.
  - Helm lint/template rendering (`agent.enabled=true` and `agent.enabled=false`) and local in-process microbenchmarks ([docs/performance.md](performance.md)) have been executed. In-process benchmarks do not represent live cluster eBPF traffic. The historical discovery implementation differs from the current bounded list/watch engine.
  - Live Kind eBPF & Helm verification (`2026-12-13`, local single-node Kind `v1.32.2`, Linux `6.8`, `containerd 2.0.2`):
    - Local images loaded via `kind load image-archive`; Helm install followed by two upgrades in the `clusterium` namespace succeeded (rolling updates of Clusterium components succeeded).
    - Agent DaemonSet attached `cgroup_skb/egress` BPF with `BPF` and `NET_ADMIN` capabilities and `privileged=false`.
    - Core fix `6f72712` requests `application/jwk-set+json` (initial JWKS `406` rejected telemetry); Revision 3 accepted authenticated batches.
    - An unprivileged Go `Job` issued `5` `GET /healthz` requests directly to the Core Pod IP and `5` via Service DNS with keepalive disabled, receiving `10` HTTP `200` responses at the client. At L3/L4, eBPF observed `10` distinct egress `TCP/8080` tuples matching UIDs and destination IPs, `2` observed edges plus inferred `Job -> Deployment`, with node-wide final Agent counters at snapshot: `204/204` batches ACKed and `0` lost (eBPF observes L3/L4 metadata only, not HTTP response status).
    - Deployed WebSocket verification: direct in-cluster `Job` to Core Service passed `3/3` rounds (initial `snapshot`, resumed increasing `deltas`, and `resync` on stale `epoch` and future cursor). Via local `kubectl port-forward`, `TestLiveKubernetesSmoke` passed in isolation with `KUBECTL_PORT_FORWARD_WEBSOCKETS=false`, but repeated tunnel runs timed out on both transports, and via Kubernetes API service proxy resume returned `snapshot` instead of `deltas` (open transport limitations).
- **Not verified / failed in current environment**:
  - Direct host unprivileged `CLUSTERIUM_LIVE_BPF=1` still fails with `EPERM` (`operation not permitted`).
  - Helm uninstall, live workload scale/rollout, token rotation, multi-node soak, production performance / idle CPU/memory targets, and live re-verification of the integrated revision remain open (see [TODO.md](../TODO.md)).
