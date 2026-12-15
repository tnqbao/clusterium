"""Render optional Traefik routes offline. Never infer a host or apply resources."""

import argparse
import re
from pathlib import Path

DEPLOY = Path(__file__).resolve().parent
LABEL = re.compile(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?")


def dns_name(value):
    if len(value) > 253 or not all(LABEL.fullmatch(part) for part in value.split(".")):
        raise argparse.ArgumentTypeError("expected a lowercase DNS name")
    return value


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", choices=("console", "preview"))
    parser.add_argument("--host", required=True, type=dns_name, help="DNS hostname, without scheme or port")
    parser.add_argument("--tls-secret", type=dns_name, help="console only; default: clusterium-console-tls")
    args = parser.parse_args()
    if args.host.split(".")[-1].isdigit():
        parser.error("use a DNS hostname, not an IP address")
    if args.target == "preview":
        if args.tls_secret is not None:
            parser.error("the preview does not configure TLS")
        files = ["preview/gallery.yaml"]
    else:
        files = ["private-console/web-route.yaml", "private-console/root-map-route.yaml"]

    # Preserve the reviewed YAML structure and quote even numeric-looking names.
    bundle = "\n---\n".join((DEPLOY / name).read_text().rstrip() for name in files)
    print(bundle.replace("INGRESS_HOST_PLACEHOLDER", args.host)
                .replace("INGRESS_TLS_SECRET_PLACEHOLDER", args.tls_secret or "clusterium-console-tls"))


if __name__ == "__main__":
    main()
