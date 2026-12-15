import type { Asset, Edge, Entity } from "./live";

/** A Service may borrow a backend silhouette, never a traffic observation. */
export function readyBackendAssets(inventory: readonly Entity[], edges: readonly Edge[]): ReadonlyMap<string, Asset> {
  const entities = new Map(inventory.map((x) => [x.uid, x]));
  const backends = new Map<string, { asset?: Asset; invalid: boolean }>();
  for (const edge of edges) {
    if (edge.type !== "HAS_ENDPOINT" || edge.origin !== "declared" || edge.evidence !== "endpointslice.service_name") continue;
    const service = entities.get(edge.from);
    if (service?.kind !== "Service" || service.service_type?.toLowerCase() !== "clusterip" ||
      !service.namespace || (service.namespace === "kube-system" && service.name === "kube-dns")) continue;
    const source = service.asset?.classification_source;
    if (source === "override" || source === "asset_hint") continue;
    const slice = entities.get(edge.to);
    let result = backends.get(service.uid);
    if (!result) {
      result = { invalid: false };
      backends.set(service.uid, result);
    }
    if (result.invalid) continue;
    if (slice?.kind !== "EndpointSlice" || slice.namespace !== service.namespace) {
      result.invalid = true;
      continue;
    }
    for (const endpoint of slice.endpoints ?? []) {
      if (endpoint.ready !== true) continue;
      const pod = endpoint.target_uid ? entities.get(endpoint.target_uid) : undefined;
      const asset = pod?.asset;
      if (!asset || pod.kind !== "Pod" || pod.namespace !== service.namespace || pod.terminating ||
        pod.ready === false || !asset.component_type || asset.component_type === "unknown" ||
        (result.asset && (asset.asset_id !== result.asset.asset_id || asset.component_type !== result.asset.component_type))) {
        result.invalid = true;
        break;
      }
      result.asset = asset;
    }
  }
  const projected = new Map<string, Asset>();
  for (const [uid, entry] of backends) {
    const asset = entry.asset;
    if (entry.invalid || !asset) continue;
    projected.set(uid, {
      asset_id: asset.asset_id, category: asset.category,
      component_type: asset.component_type, component_category: asset.component_category, variant: asset.variant,
      matched_rule: "service/uniform-ready-endpoints", classification_source: "ready_backends",
      evidence: "Declared EndpointSlice membership, ready Pod targets, uniform role and model.",
      confidence: asset.confidence,
    });
  }
  return projected;
}
