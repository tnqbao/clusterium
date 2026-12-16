"""Fail closed on drift between a release, the chart and the two install paths."""

import pathlib
import subprocess
import sys

import yaml


def require(condition, what):
    if not condition:
        raise SystemExit(f"Invalid release: {what}")


def load(command):
    return yaml.safe_load(subprocess.check_output(command))


tag, destination = sys.argv[1:]
out = pathlib.Path(destination)
archive = str(out / f"clusterium-{tag[1:]}.tgz")
metadata = load(["helm", "show", "chart", archive])
values = load(["helm", "show", "values", archive])
require(metadata["version"] == metadata["appVersion"] == tag[1:], "chart version")
require(values["agent"]["enabled"] is False, "Agent must be opt-in")
for target in ("core", "agent"):
    image = values[target]["image"]
    require(image["repository"] == f"ghcr.io/tnqbao/clusterium-{target}" and image["tag"] == tag,
            f"{target} image")
    selector = values[target]["nodeSelector"]
    require(selector["kubernetes.io/arch"] == "amd64" and selector["kubernetes.io/os"] == "linux",
            f"{target} platform")

app = yaml.safe_load((out / "application.yaml").read_text())
require(app["kind"] == "Application" and app["metadata"]["namespace"] == "argocd", "Argo CD application")
spec = app["spec"]
source = spec["source"]
require(source == {
    "repoURL": "https://github.com/tnqbao/clusterium.git",
    "targetRevision": tag,
    "path": "deploy/helm/clusterium",
    "helm": {"releaseName": "clusterium", "parameters": [{"name": "agent.enabled", "value": "false"}]},
}, "Argo CD source and agent policy")
require(spec["destination"] == {"server": "https://kubernetes.default.svc", "namespace": "clusterium"}
        and spec["syncPolicy"] == {"syncOptions": ["CreateNamespace=true"]}, "manual, in-cluster sync")

raw = (out / "install.yaml").read_text()
manifests = list(yaml.safe_load_all(raw))
defaults = subprocess.check_output(["helm", "template", "clusterium", archive, "--namespace", "clusterium"])
require(list(yaml.safe_load_all(defaults)) == manifests[1:], "chart defaults must match discovery-only install")
by_kind = {obj["kind"]: obj for obj in manifests}
require(len(by_kind) == len(manifests) and set(by_kind) == {
    "Namespace", "ServiceAccount", "ConfigMap", "ClusterRole", "ClusterRoleBinding", "Service", "Deployment"
}, "expected one of each discovery-only resource, no Agent or Secret")
require(manifests[0]["kind"] == "Namespace" and manifests[0]["metadata"]["name"] == "clusterium", "namespace first")
for kind in ("Deployment", "Service", "ConfigMap", "ServiceAccount"):
    md = by_kind[kind]["metadata"]
    require(md["namespace"] == "clusterium" and md["name"] == "clusterium-core", kind)
require("GRPC_ADDR" not in by_kind["ConfigMap"]["data"] and "PRIVATE KEY" not in raw, "no Agent or keys")
require(by_kind["Service"]["spec"]["type"] == "ClusterIP", "internal Service")
for rule in by_kind["ClusterRole"]["rules"]:
    require(set(rule["verbs"]) <= {"get", "list", "watch"} and not {"*", "secrets", "pods/log"} & set(rule["resources"]),
            "read-only discovery permissions")
pod = by_kind["Deployment"]["spec"]["template"]["spec"]
require(pod["securityContext"]["runAsNonRoot"] and len(pod["containers"]) == 1
        and pod["containers"][0]["image"] == f"ghcr.io/tnqbao/clusterium-core:{tag}", "non-root Core")
