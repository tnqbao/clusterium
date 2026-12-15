#!/usr/bin/env bash
# Run on the selected Console host against a reviewed browser manifest only.
set -euo pipefail
if [[ "$#" != 1 || ! -f "$1" ]]; then
  echo "Usage: apply-with-key.sh /path/to/reviewed-console.yaml" >&2
  exit 2
fi
kubectl config current-context
kubectl -n clusterium apply -f "$1"
kubectl -n clusterium rollout status deployment/clusterium-private-console --timeout=180s
sudo /usr/local/sbin/clusterium init-key
