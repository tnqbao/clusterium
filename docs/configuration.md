# Clusterium configuration reference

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
| `CAPTURE_CONTROL_FILE` | unset | Optional projected switch. Only the exact file contents `true` permit capture. |
| `BATCH_INTERVAL` | `500ms` | Batch flush interval to Core |
| `MAX_KEYS` | `4096` | Maximum distinct flow keys aggregated per batch window |
| `PPROF_ADDR` | `""` (disabled) | Optional pprof server address; must be a loopback IP |
