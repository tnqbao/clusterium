#!/usr/bin/env bash
set -euo pipefail
umask 077
ROOT=$(cd -- "$(dirname -- "$0")/../.." && pwd)
OUT=${1:?absolute output directory required}
TAG=${2:?image tag required}
[[ "$OUT" = /* && "$TAG" =~ ^[a-zA-Z0-9_.-]{1,80}$ ]]
mkdir -p "$OUT"
stage=$(mktemp -d "${TMPDIR:-/tmp}/clusterium-console-build.XXXXXX")
trap 'rm -rf -- "$stage"' EXIT
cp "$ROOT/backend/go.mod" "$ROOT/backend/go.sum" "$stage/"
mkdir -p "$stage/cmd/clusterium-console/web"
cp "$ROOT/backend/cmd/clusterium-console/"*.go "$stage/cmd/clusterium-console/"
# Scratch has no public TLS roots. Embed only enabled public Mozilla roots,
# never local enterprise CAs or a private key. Non-Debian builders may provide
# a public PEM root set explicitly. Missing roots disable Cloudflare mode only.
roots="$stage/cmd/clusterium-console/access-roots.pem"
: > "$roots"
if [[ -n ${CONSOLE_PUBLIC_CA_BUNDLE:-} ]]; then
  awk '/^-----BEGIN CERTIFICATE-----$/{cert=1} cert{print} /^-----END CERTIFICATE-----$/{cert=0}' "$CONSOLE_PUBLIC_CA_BUNDLE" > "$roots"
elif [[ -f /etc/ca-certificates.conf ]]; then
  while IFS= read -r ca; do
    if [[ "$ca" = mozilla/*.crt && "${ca#mozilla/}" != */* ]]; then
      cat "/usr/share/ca-certificates/$ca" >> "$roots"
    fi
  done < /etc/ca-certificates.conf
fi
if [[ ! -s "$roots" ]]; then
  echo 'Warning: no public TLS roots; Cloudflare Access mode cannot start' >&2
fi
for p in index.html app.js style.css sign-in.html sign-in.js; do
  install -m 600 "$ROOT/frontend/private-console/$p" "$stage/cmd/clusterium-console/web/$p"
done
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C "$stage" build -tags consoleui -trimpath -ldflags="-s -w" -o "$OUT/clusterium-console" ./cmd/clusterium-console
go -C "$ROOT/backend" run ./build -binary "$OUT/clusterium-console" -output "$OUT/layout" -entrypoint /clusterium-console -arch amd64 -tag "$TAG"
tar -C "$OUT/layout" -cf "$OUT/console.oci.tar.tmp" oci-layout index.json blobs
mv "$OUT/console.oci.tar.tmp" "$OUT/console.oci.tar"
