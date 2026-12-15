#!/usr/bin/env bash
# Run from the repository root. Never render the Agent's TLS keys into a release.
set -euo pipefail

chart=deploy/helm/clusterium
out=bin/release
tag=${1:?usage: bash deploy/release/package.sh vMAJOR.MINOR.PATCH}
if [[ ! $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo 'Expected a stable vMAJOR.MINOR.PATCH tag' >&2
  exit 1
fi

if [[ $(awk '/^version:/ {print "v" $2}' "$chart/Chart.yaml") != "$tag" ]]; then
  echo 'Tag does not match Chart.yaml' >&2
  exit 1
fi
mkdir -p "$out"
helm lint "$chart" --set agent.enabled=false
helm package "$chart" --destination "$out"
archive="clusterium-${tag#v}.tgz"
cp deploy/argocd/application.yaml "$out/application.yaml"
{
  printf '%s\n' 'apiVersion: v1' 'kind: Namespace' 'metadata:' '  name: clusterium'
  helm template clusterium "$out/$archive" --namespace clusterium --set agent.enabled=false
} > "$out/install.yaml"

"${PYTHON:-python3}" deploy/release/verify.py "$tag" "$out"
"${PYTHON:-python3}" deploy/release/archives.py "$tag" "$out"
files=("$archive" install.yaml application.yaml clusterium-{core,agent}-linux-amd64.oci.tar)
demo=clusterium-v1-demo.mp4
if [[ -f docs/images/$demo ]]; then
  cp "docs/images/$demo" "$out/$demo"
  files+=("$demo")
fi
(cd "$out" && sha256sum "${files[@]}" > SHA256SUMS && sha256sum -c SHA256SUMS)
