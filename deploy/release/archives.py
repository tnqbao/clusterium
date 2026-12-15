"""Build portable OCI archives from only the blobs referenced by each release index."""

import hashlib
import io
import json
import pathlib
import sys
import tarfile


def read_blob(layout, descriptor):
    digest = descriptor["digest"]
    algorithm, _, hexdigest = digest.partition(":")
    if algorithm != "sha256" or len(hexdigest) != 64 or not all(c in "0123456789abcdef" for c in hexdigest):
        raise SystemExit("Invalid image descriptor")
    path = f"blobs/sha256/{hexdigest}"
    payload = (layout / path).read_bytes()
    if len(payload) != descriptor["size"] or hashlib.sha256(payload).hexdigest() != hexdigest:
        raise SystemExit(f"Image digest mismatch: {path}")
    return path, payload


def add(archive, name, payload):
    member = tarfile.TarInfo(name)
    member.size = len(payload)
    archive.addfile(member, io.BytesIO(payload))


def package(component, tag, out):
    layout = pathlib.Path(f"bin/oci-{component}")
    index = json.loads((layout / "index.json").read_text())
    desc, = index["manifests"]
    if desc["annotations"]["org.opencontainers.image.ref.name"] != tag:
        raise SystemExit(f"Unexpected {component} tag, run make images ARCH=amd64 IMAGE_TAG={tag}")
    if desc["platform"] != {"architecture": "amd64", "os": "linux"}:
        raise SystemExit(f"Unexpected {component} image platform")
    # Keep the OCI tag for Skopeo and the qualified name for containerd import.
    desc["annotations"]["io.containerd.image.name"] = f"ghcr.io/tnqbao/clusterium-{component}:{tag}"
    manifest = read_blob(layout, desc)
    image = json.loads(manifest[1])
    config = read_blob(layout, image["config"])
    metadata = json.loads(config[1])["config"]
    if metadata["Entrypoint"] != [f"/clusterium-{component}"] or metadata["Labels"]["org.opencontainers.image.version"] != tag:
        raise SystemExit(f"Unexpected {component} image configuration")
    with tarfile.open(out / f"clusterium-{component}-linux-amd64.oci.tar", "w") as archive:
        add(archive, "oci-layout", (layout / "oci-layout").read_bytes())
        add(archive, "index.json", json.dumps(index, separators=(",", ":")).encode())
        add(archive, *manifest)
        add(archive, *config)
        for layer in image["layers"]:
            add(archive, *read_blob(layout, layer))


for target in ("core", "agent"):
    package(target, sys.argv[1], pathlib.Path(sys.argv[2]))
