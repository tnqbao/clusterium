"use client";

import { useEffect, useRef, useState } from "react";
import {
  createClusterClient,
  type Agent,
  type Aggregate,
  type ClusterClient,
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
  const clientRef = useRef<ClusterClient | null>(null);

  useEffect(() => {
    if (!enabled) return;
    let active = true;
    const client = createClusterClient(options);
    clientRef.current = client;
    const unsubscribe = client.subscribe((nextState) => {
      if (active) {
        setState(nextState);
      }
    });

    setState(client.getState());
    client.start();

    return () => {
      active = false;
      clientRef.current = null;
      unsubscribe();
      client.close();
    };
    // Intentionally keyed on baseUrl so inline options objects do not reopen the socket.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [baseUrl, enabled]);

  // Acknowledge only after the consuming tree commits. Any newer cues that
  // arrived before this effect remain pending for that newer snapshot.
  useEffect(() => {
    clientRef.current?.acknowledgePodMotion(state);
  }, [state]);

  return state;
}
