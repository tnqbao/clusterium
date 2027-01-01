import { normalizeKind, podAlert } from "./city-layout";
import type { ClusterStatus, Entity } from "./live";

export type Incident = {
  entity: Entity;
  severity: "error" | "warning";
  reason: "Pod failure" | "Pod pending" | "Node not ready" | "Replica deficit";
  detail?: string;
};

export type IncidentFreshness = "sample" | "waiting" | "stale" | "current";

export function incidentFreshness(sample: boolean, hasSnapshot: boolean, status: ClusterStatus, discoveryReady: boolean): IncidentFreshness {
  if (sample) return "sample";
  if (!hasSnapshot) return "waiting";
  return status === "live" && discoveryReady ? "current" : "stale";
}

export function isDiscoveryReady(payload: unknown): boolean {
  return typeof payload === "object" && payload !== null && "ready" in payload && payload.ready === true;
}

function classify(entity: Entity): Incident | undefined {
  if (entity.terminating) return;
  const kind = normalizeKind(entity);
  const alert = podAlert(entity);
  if (alert === "crash") return { entity, severity: "error", reason: "Pod failure", detail: entity.pod_failure ?? entity.phase };
  if (alert === "pending") return { entity, severity: "warning", reason: "Pod pending" };
  if (kind === "node" && entity.ready === false) return { entity, severity: "error", reason: "Node not ready" };
  if (["deployment", "statefulset", "daemonset", "rollout"].includes(kind) && entity.ready === false
      && Number.isSafeInteger(entity.replicas) && Number.isSafeInteger(entity.desired)
      && entity.replicas! >= 0 && entity.replicas! < entity.desired!) {
    return { entity, severity: "warning", reason: "Replica deficit", detail: `${entity.replicas}/${entity.desired}` };
  }
}

export function collectIncidents(entities: readonly Entity[]): Incident[] {
  return entities.flatMap(entity => {
    const incident = classify(entity);
    return incident ? [incident] : [];
  }).sort((a, b) => Number(a.severity === "warning") - Number(b.severity === "warning")
    || (a.entity.namespace ?? "").localeCompare(b.entity.namespace ?? "")
    || a.entity.name.localeCompare(b.entity.name) || a.entity.uid.localeCompare(b.entity.uid));
}

export function incidentTarget(entity: Entity): "topology" | "inventory" {
  return normalizeKind(entity) === "pod" && !entity.node_name?.trim() && podAlert(entity) === "pending"
    ? "inventory" : "topology";
}
