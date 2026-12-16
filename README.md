<h1 align="center">
  <img src="docs/images/clusterium-icon.png" width="46" alt="" />
  Clusterium
</h1>

<p align="center">
  <strong>Explore Kubernetes as a 3D city.</strong><br>
  <a href="#quick-start">Quick start</a> ·
  <a href="docs/images/clusterium-v1-demo.gif">Watch the demo</a> ·
  <a href="docs/install.md">Installation guide</a> ·
  <a href="docs/verify-release.md">Verify downloads</a> ·
  <a href="docs/architecture.md">Architecture</a>
</p>

**Did your replicas land on three nodes or just one?** Clusterium turns Kubernetes topology into a live, read-only map. Group Pods by node and each node becomes an island, each Pod a building. Kubernetes-identified control-plane nodes carry a **Control plane** badge. Pick a namespace to see where its workloads run.

[![Clusterium showing Pods grouped by node on a sample Kubernetes cluster](docs/images/clusterium-v1.png)](docs/images/clusterium-v1-demo.gif)

[Watch the 13-second crash and rollout demo](docs/images/clusterium-v1-demo.mp4).

*In a simulated cluster, a Pod enters CrashLoopBackOff. A Deployment rollout then replaces it, and Clusterium animates the replacement as it is scheduled and becomes Ready.*

## Read the map

- **Recognize workloads.** Look for the PostgreSQL warehouse, the RabbitMQ sorting depot or the globe on the CoreDNS directory. Switch between **Simple** and **Detailed** in **Settings**, or [customize the mapping](docs/asset-catalog.md#map-display-preferences-and-service-visuals) in your browser.
- **Find a stuck Pod.** A yellow clock marks a Pending Pod. A red exclamation point marks a failure such as CrashLoopBackOff. Select either to inspect the Pod.
- **Watch live rollout changes.** As a visible Pod terminates or disappears, its building dismantles; a newly scheduled replacement rises with a crane. Motion follows Pod events, not an inferred rollout, and can be paused.
- **Follow observed traffic.** With the optional eBPF Agent, vehicles show the direction of new traffic between visible Pods. If only the Service IP is known, Clusterium won’t guess the backend.

## Quick start

Choose **one** method to install v1.1.5 without node agents. You need `kubectl`, Linux/amd64 nodes and permission to install workloads and [cluster-wide read-only RBAC](deploy/helm/clusterium/templates/rbac.yaml). Verify your target with `kubectl config current-context`.

### Helm

```sh
helm upgrade --install clusterium \
  https://github.com/tnqbao/clusterium/releases/download/v1.1.5/clusterium-1.1.5.tgz \
  --namespace clusterium --create-namespace --set agent.enabled=false --wait
```

### Plain YAML

```sh
kubectl apply -f https://github.com/tnqbao/clusterium/releases/download/v1.1.5/install.yaml
```

### Argo CD

For an existing Argo CD installation in `argocd`, apply the [Application](deploy/argocd/application.yaml), then sync it in the UI or with the Argo CD CLI:

```sh
kubectl apply -f https://github.com/tnqbao/clusterium/releases/download/v1.1.5/application.yaml
argocd app sync clusterium
```

### Open the map

```sh
kubectl -n clusterium rollout status deployment/clusterium-core
kubectl -n clusterium port-forward --address 127.0.0.1 svc/clusterium-core 8080:8080
```

Open [localhost:8080](http://127.0.0.1:8080/). Choose **Pods → By node**, then pick a namespace. The map shows up to 120 models at a time. Use **Inventory** to page through the rest or browse without WebGL.

> [!IMPORTANT]
> Core has no built-in user authentication. Keep the dashboard and API private or put them behind an authenticated proxy. Read-only access still reveals cluster topology.

## Observe network traffic

The chart defaults to discovery only. For [existing Helm releases](docs/install.md#upgrading-an-existing-helm-release), choose the Agent setting explicitly on upgrade. To enable capture on a new Helm install, rerun the command with `--set agent.enabled=true` instead of `false`. The Agent DaemonSet needs cgroup v2, Linux 5.8+ with eBPF ring buffers, and the `BPF` and `NET_ADMIN` capabilities. With the Agent enabled, the chart generates fresh TLS certificates on each render. Keep the YAML and Argo CD examples in discovery-only mode.

The Agent observes outbound TCP/UDP metadata, not packet payloads. A trip shows traffic direction, not a SQL query, message delivery or latency measurement. See [capture limits](docs/telemetry-limitations.md) and the [installation guide](docs/install.md) for details.

## Optional operator console

The Quick start is discovery-only. A separate, authenticated [operator console](deploy/private-console/README.md#option-b-browser-workspace) can be built from this checkout. Its terminal supports **Tab** completion for supported `kubectl` commands, **↑/↓** for history, **Ctrl+C** to cancel, **Ctrl+L** to clear, **Ctrl+A/E** to move to the start/end of the line, and **Ctrl+U** to delete before the cursor.

The browser console is read-only by default, with scoped logs for authorized users. [Admin key setup](deploy/private-console/README.md#optional-admin-key-for-the-browser-workspace) and [scoped admin operations](deploy/private-console/SCOPED_OPS.md) are separate opt-ins. An admin key does not grant Kubernetes permissions by itself.

## Run locally

From the repository root on Linux, with Go 1.26, Node.js 22, npm, Make and a trusted kubeconfig:

```sh
make build-webui
KUBECONFIG="$HOME/.kube/config" ./bin/clusterium-core-webui
```

Open [localhost:8080](http://127.0.0.1:8080/). Core uses `get`, `list` and `watch` in your current context without installing anything in the cluster. It never requests Kubernetes Secrets. State lives in memory, with no external database or message broker.

## Project resources

- **Operate:** [Installation guide](docs/install.md) · [Chart values](deploy/helm/clusterium/values.yaml) · [Configuration](docs/configuration.md) · [Release files and checksums](https://github.com/tnqbao/clusterium/releases/tag/v1.1.5)
- **Integrate:** [REST API](backend/api/openapi/clusterium.yaml) · [WebSocket stream](docs/stream.md) · [Agent protocol](backend/api/proto/v1/telemetry.proto)
- **Contribute:** [Engineering rules](RULE_MUST_FOLLOW.md) · [Verification checklist](TODO.md) · [Local benchmarks](docs/performance.md)

Which workload deserves its own building? [Suggest one](https://github.com/tnqbao/clusterium/issues/new) with its public container image name and an idea for the design.
