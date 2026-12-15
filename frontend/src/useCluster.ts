"use client";

import { useEffect, useState } from "react";
import {
  createClusterClient,
  type Agent,
  type Aggregate,
  type ClusterClientOptions,
  type ClusterState,
  type ClusterStatus,
  type Edge,
  type Entity,
  type Snapshot,
} from "./live";

export type {
  Agent,
  Aggregate,
  ClusterClientOptions,
  ClusterState,
  ClusterStatus,
  Edge,
  Entity,
  Snapshot,
};

const INITIAL_STATE: ClusterState = {
  snapshot: null,
  status: "connecting",
  error: null,
};

/**
 * React hook subscribing to Clusterium's live WebSocket stream with automatic
 * resume, backoff reconnect, and read-only REST topology fallback.
 */
export function useCluster(options?: ClusterClientOptions, enabled = true): ClusterState {
  const [state, setState] = useState<ClusterState>(INITIAL_STATE);
  const baseUrl = options?.baseUrl;

  useEffect(() => {
    if (!enabled) return;
    let active = true;
    const client = createClusterClient(options);
    const unsubscribe = client.subscribe((nextState) => {
      if (active) {
        setState(nextState);
      }
    });

    setState(client.getState());
    client.start();

    return () => {
      active = false;
      unsubscribe();
      client.close();
    };
    // Intentionally keyed on baseUrl so inline options objects do not reopen the socket.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [baseUrl, enabled]);

  return state;
}
