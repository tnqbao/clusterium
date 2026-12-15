"use client";

import { useEffect, useState } from "react";
import type { ClusterState, Entity, Snapshot } from "./live";
import { publicPath } from "./public-path";

type PreviewRecord = { id: string; key: string; accent?: string; trim?: string; product?: string; title: string; category: string; type: string };

export function useCatalogPreview(enabled = true): ClusterState {
  const [state, setState] = useState<ClusterState>({ snapshot: null, status: "connecting", error: null });
  useEffect(() => {
    if (!publicPath || !enabled) return;
    const abort = new AbortController();
    void fetch(publicPath + "/catalog.json", { signal: abort.signal })
      .then(async (response) => {
        if (!response.ok) throw new Error("Catalog unavailable");
        return response.json() as Promise<PreviewRecord[]>;
      })
      .then((items) => {
        if (abort.signal.aborted) return;
        const entities: Entity[] = items.map((item) => ({
          uid: "gallery-" + item.key, kind: "Pod", name: item.title, namespace: item.category,
          node_name: "asset-gallery", phase: "Running", ready: true,
          host_network: false, terminating: false, created: "2026-01-01T00:00:00Z",
          asset: {
            asset_id: item.id, category: item.type, component_type: item.type, component_category: item.category, product: item.product, accent: item.accent, trim: item.trim, matched_rule: "catalog",
            evidence: "sample", classification_source: "asset_hint", confidence: 1,
          },
        }));
        const snapshot: Snapshot = { epoch: "asset-gallery", sequence: 0, entities, edges: [], agents: [], flows: [] };
        setState({ snapshot, status: "live", error: null });
      })
      .catch(() => {
        if (!abort.signal.aborted) setState({ snapshot: null, status: "connecting", error: "Catalog unavailable" });
      });
    return () => abort.abort();
  }, [enabled]);
  return state;
}
