# Install Clusterium

Choose **one** installer for a given cluster and namespace. The examples below all start in discovery mode: one non-root Core, the embedded web UI, a ClusterIP Service and cluster-wide read-only discovery. No node agent, generated keys, private console, log access or external database is required. The release images target **Linux/amd64**. You need permission to create the namespace, a ClusterRole and a ClusterRoleBinding.

Check your Kubernetes context first. Read-only discovery can still reveal workload and network metadata. The HTTP API and UI are not an authentication boundary. Keep the Service private and use port-forwarding or your own authenticated proxy.

The default installers create **no Ingress**. The optional [browser console](../deploy/private-console/README.md#option-b-browser-workspace) and [asset preview](asset-catalog.md) have separate Traefik templates. Each requires an explicit hostname; neither is part of the discovery-only install.

## Helm

```sh
kubectl config current-context
helm upgrade --install clusterium https://github.com/tnqbao/clusterium/releases/download/v1.1.6/clusterium-1.1.6.tgz \
  --namespace clusterium --create-namespace --set agent.enabled=false --wait
```

From a checkout of the same tag, substitute `./deploy/helm/clusterium` for the chart URL.

### Upgrading an existing Helm release

Earlier charts enabled the Agent by default. Review your saved overrides (`helm get values clusterium -n clusterium`) and explicitly choose `--set agent.enabled=true` to retain the DaemonSet or `--set agent.enabled=false` to remove it. Use a Boolean, not a quoted YAML string or `--set-string`. Reusing old values can preserve an earlier opt-in and old image tags, so also verify the image versions. A runtime pause is not the same as removing the Agent.

### Optional: watch observed traffic

The chart defaults to **discovery only**. To opt in after the discovery-only install, use a compatible Linux cluster with cgroup v2, the default `cluster.local` DNS suffix and admission policies permitting the Agent's read-only cgroup mount plus `BPF` and `NET_ADMIN` capabilities. The Agent runs as root, not privileged. Review [capture and authentication requirements](telemetry-limitations.md) first. Discovery alone does not generate traffic lines.

```sh
helm upgrade clusterium https://github.com/tnqbao/clusterium/releases/download/v1.1.6/clusterium-1.1.6.tgz \
  --namespace clusterium --reuse-values --set agent.enabled=true --wait
kubectl -n clusterium rollout status daemonset/clusterium-agent
```

Helm generates fresh TLS material for each Agent-enabled release revision. Core and Agents restart to load it. Renew before expiry (365 days by default); never commit or distribute rendered Agent manifests. Do not use the Agent-enabled chart with a renderer that repeatedly generates new certificates outside Helm's release lifecycle.

## Plain Kubernetes YAML

```sh
kubectl apply -f https://github.com/tnqbao/clusterium/releases/download/v1.1.6/install.yaml
```

The file includes the `clusterium` namespace and the same discovery-only resources as the Helm command. To inspect the source of the manifests, run `helm template clusterium ./deploy/helm/clusterium -n clusterium --set agent.enabled=false` at the release tag (the namespace is added separately).

## Argo CD

This assumes Argo CD in `argocd` managing the local cluster. The [Application](../deploy/argocd/application.yaml) pins the Git tag, uses the chart in this repository and requests namespace creation. Review the `default` project and target before applying; your project must allow the repository, destination and cluster-scoped RBAC resources. Sync is manual, without automatic pruning or self-heal.

```sh
kubectl apply -f https://github.com/tnqbao/clusterium/releases/download/v1.1.6/application.yaml
argocd app sync clusterium
```

You can also select **Sync** in the Argo CD UI.

## Open the map

```sh
kubectl -n clusterium rollout status deployment/clusterium-core
kubectl -n clusterium port-forward svc/clusterium-core 8080:8080
```

Open [localhost:8080](http://localhost:8080/). In another terminal, check `curl -fsS http://localhost:8080/readyz`. If no node matches the selector, check the node architecture and taints. If an image cannot be pulled, verify the registry is accessible from **all** eligible nodes.

## Optional operator console

The standard Helm, YAML and Argo CD examples do not install the console, add log permissions, or enroll an admin key. For a separate source build on a trusted node and HTTPS origin, see [console installation](../deploy/private-console/README.md) and [scoped admin operations](../deploy/private-console/SCOPED_OPS.md).

## Verify or mirror offline images

Download the assets from the [v1.1.6 release](https://github.com/tnqbao/clusterium/releases/tag/v1.1.6) into a fresh directory. The checksum file covers the Helm package, both YAML files, the two OCI archives and the demo video when included. Verify before extracting:

```sh
sha256sum -c SHA256SUMS
```

For a cluster with no access to GHCR, either import the archives on each eligible node using your container runtime or copy them to a registry those nodes can reach. The archives carry the normal image names `ghcr.io/tnqbao/clusterium-core:v1.1.6` and `ghcr.io/tnqbao/clusterium-agent:v1.1.6`. Discovery-only needs just Core. For a private mirror, log in using your registry's normal tooling, then replace the example registry:

```sh
registry=registry.example.com/observability
for image in clusterium-core clusterium-agent; do
  mkdir "$image"
  tar -xf "$image-linux-amd64.oci.tar" -C "$image"
  skopeo copy "oci:$image:v1.1.6" "docker://$registry/$image:v1.1.6"
done
helm upgrade --install clusterium ./clusterium-1.1.6.tgz \
  --namespace clusterium --create-namespace --set agent.enabled=false \
  --set-string core.image.repository="$registry/clusterium-core" \
  --set-string agent.image.repository="$registry/clusterium-agent" --wait
```

Set `imagePullSecrets` for a registry that requires authentication. For another architecture, build your own images for that platform and override both components' `nodeSelector` and image repositories.

## Remove Clusterium

Use only the commands for the installer you selected. Check Argo CD's managed resources before cascading deletion.

```sh
# Helm
helm uninstall clusterium -n clusterium

# Plain YAML: exclude the Namespace, which might contain unrelated resources.
kubectl -n clusterium delete deployment/clusterium-core svc/clusterium-core configmap/clusterium-core serviceaccount/clusterium-core
kubectl delete clusterrole/clusterium-core-clusterium clusterrolebinding/clusterium-core-clusterium

# Argo CD
argocd app delete clusterium --cascade
```

## Build release files locally

From the repository root at the release tag, with the project's Go and Node toolchains, Helm 3, Python 3 with PyYAML, GNU SHA256 utilities and Bash:

```sh
make images ARCH=amd64 IMAGE_TAG=v1.1.6
bash deploy/release/package.sh v1.1.6
(cd bin/release && sha256sum -c SHA256SUMS)
```

The script does not connect to a cluster or publish anything. Use a clean build directory. The CI check validates the chart, image references, Argo CD source and discovery-only install path.

**Maintainers:** Complete install smoke tests first. Push a stable tag only on a reviewed, green `master` commit intended for public release. The [release workflow](../.github/workflows/release.yml) creates a draft with the checksummed assets, pushes both images, then pulls them on a fresh runner without credentials and compares the manifests to the archives. The first GHCR publication can be private. If anonymous pulls fail due to visibility, set **both** intended [container packages to Public](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility) and re-run **failed jobs**. Do not retag, rebuild or publish the draft to bypass a failed check. The workflow publishes the stable release automatically only after both anonymous pulls succeed and the draft assets and tag still match the verified build.
