"use client";

import { useEffect, useRef, useState } from "react";
import { ClusterStore, type ClusterState, type Delta, type Entity } from "./live";
import { publicPath } from "./public-path";
import { ASSEMBLY_MS, DISMANTLE_MS } from "./pod-hoist";

const EPOCH = "sample-rollout";
const NS = "sample-storefront";
const NODE = "sample-worker";
const OLD = "sample-api-v1";
const NEXT = "sample-api-v2";
const created = "2026-01-01T00:00:00Z";
const initial: ClusterState = { snapshot: null, status: "connecting", error: null };

function pod(uid: string, nodeName: string, extra: Partial<Entity> = {}): Entity {
  return {
    uid, kind: "Pod", name: uid, namespace: NS, node_name: nodeName,
    host_network: false, terminating: false, created, phase: "Running", ready: true,
    asset: {
      asset_id: "application", category: "application", component_type: "application",
      component_category: "compute", evidence: "sample", classification_source: "asset_hint",
      matched_rule: "sample-rollout", confidence: 1,
    },
    ...extra,
  };
}

const oldPod = pod(OLD, NODE);
const pending = pod(NEXT, "", {phase: "Pending", ready: false});
const failure = {...oldPod, ready: false, pod_failure: "CrashLoopBackOff"} satisfies Entity;
const events: ReadonlyArray<{
  delay: number;
  label: string;
  changes: ReadonlyArray<{ uid: string; entity?: Entity }>;
}> = [
  {delay: 850, label: "Old Pod: CrashLoopBackOff", changes: [{uid: OLD, entity: failure}]},
  {delay: 1250, label: "Replacement Pending · awaiting node", changes: [{uid: NEXT, entity: pending}]},
  {delay: 950, label: "Replacement scheduled · assembling", changes: [{uid: NEXT, entity: {...pending, node_name: NODE}}]},
  {delay: ASSEMBLY_MS + 540, label: "Replacement Ready · both Pods present", changes: [{uid: NEXT, entity: pod(NEXT, NODE)}]},
  {delay: 1050, label: "Old Pod Terminating · roof first", changes: [{uid: OLD, entity: {...failure, terminating: true}}]},
  {delay: DISMANTLE_MS + 370, label: "Rollout complete · replacement Ready", changes: [{uid: OLD}]},
];

export function createRolloutSample(baseline = 0) {
  const store = new ClusterStore();
  const nodes: Entity[] = [
    { uid: "sample-control-plane", kind: "Node", name: "sample-control-plane", control_plane: true, host_network: false, terminating: false, created },
    { uid: NODE, kind: "Node", name: NODE, control_plane: false, host_network: false, terminating: false, created },
  ];
  if (!store.replaceSnapshot({
    epoch: EPOCH, sequence: 0,
    // Seed both columns so the replacement occupies a vacant, in-frame
    // lot without moving the original Pod or changing the camera.
    entities: [...nodes, oldPod, pod("sample-worker-app", NODE), pod("sample-worker-queue", NODE)],
    edges: [], agents: [], flows: [],
  })) throw new Error("Invalid rollout preview snapshot");
  let sequence = 0;
  let step = 0;
  return {
    ready: { snapshot: store.getSnapshot(), status: "live", error: null, baseline } satisfies ClusterState,
    nextDelay: () => events[step]?.delay,
    advance() {
      const event = events[step++];
      if (!event) return null;
      const deltas: Delta[] = event.changes.map(({uid, entity}) => ({
        epoch: EPOCH, sequence: ++sequence, id: uid,
        type: entity ? "entity_upsert" : "entity_remove", ...(entity ? {entity} : {}),
      }));
      const result = store.applyDeltas(deltas, true);
      if (result.resyncNeeded || result.applied !== deltas.length) throw new Error("Invalid rollout preview delta");
      return {
        label: event.label,
        state: {
          baseline, status: "live", error: null, snapshot: store.getSnapshot(),
          podStarts: result.podStarts, podEnds: result.podEnds,
        } satisfies ClusterState,
      };
    },
  };
}

export function useRolloutPreview() {
  const [enabled, setEnabled] = useState(false);
  const [frame, setFrame] = useState({ state: initial, label: "Ready to play" });
  const [playing, setPlaying] = useState(false);
  const [started, setStarted] = useState(false);
  const [finished, setFinished] = useState(false);
  const run = useRef<ReturnType<typeof createRolloutSample> | null>(null);
  const generation = useRef(0);
  const playback = useRef(false);

  useEffect(() => {
    if (!publicPath || location.pathname.replace(/\/$/, "") !== publicPath ||
        new URLSearchParams(location.search).get("scenario") !== "rollout") return;
    const sample = createRolloutSample();
    run.current = sample;
    setFrame({ state: sample.ready, label: "Ready to play" });
    setEnabled(true);
    const onVisibility = () => {
      if (document.hidden && playback.current) {
        playback.current = false;
        setPlaying(false);
      }
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      run.current = null;
      playback.current = false;
    };
  }, []);

  useEffect(() => {
    const sample = run.current;
    const delay = sample?.nextDelay();
    if (!enabled || !playing || !sample || delay === undefined) return;
    const timer = setTimeout(() => {
      if (run.current !== sample || !playback.current) return;
      const next = sample.advance();
      if (!next) return;
      setFrame(next);
      if (sample.nextDelay() === undefined) {
        playback.current = false;
        setPlaying(false);
        setFinished(true);
      }
    }, delay);
    return () => clearTimeout(timer);
  }, [enabled, playing, frame]);

  return {
    enabled, frame, playing, started, finished,
    replay() {
      if (!enabled) return;
      const sample = createRolloutSample(++generation.current);
      run.current = sample;
      playback.current = true;
      setFrame({ state: sample.ready, label: "Old Pod Running" });
      setFinished(false);
      setStarted(true);
      setPlaying(true);
    },
    togglePause() {
      if (!enabled || !started || finished) return;
      playback.current = !playback.current;
      setPlaying(playback.current);
    },
  };
}
