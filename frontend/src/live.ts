import { publicPath } from "./public-path";
export interface Container {
  name: string;
  image: string;
  id: string;
  state: string;
  restarts: number;
  ready: boolean;
  cgroup_id: number;
}

export interface Endpoint {
  ip: string;
  target_uid?: string;
  node_name?: string;
  ready?: boolean;
}

export interface Port {
  protocol: string;
  port: number;
  node_port?: number;
}

export interface Asset {
  asset_id: string;
  category: string;
  matched_rule: string;
  evidence: string;
  classification_source: string;
  confidence: number;
  component_category?: string;
  component_type?: string;
  product?: string;
  variant?: string;
  capabilities?: string;
  accent?: string;
  trim?: string;
}

export interface Entity {
  control_plane?: boolean;
  uid: string;
  kind: string;
  resource_kind?: string;
  name: string;
  namespace?: string;
  node_name?: string;
  owner_uid?: string;
  phase?: string;
  pod_failure?: "CrashLoopBackOff" | "OOMKilled" | "ContainerError";
  service_name?: string;
  service_type?: string;
  external_name?: string;
  ips?: string[];
  backends?: string[];
  containers?: Container[];
  endpoints?: Endpoint[];
  ports?: Port[];
  ready?: boolean;
  replicas?: number;
  desired?: number;
  updated?: number;
  host_network: boolean;
  terminating: boolean;
  created: string;
  asset?: Asset;
}

export interface Edge {
  id: string;
  from: string;
  to: string;
  type: string;
  origin: string;
  evidence: string;
  confidence: number;
}

export interface Flow {
  src_ip: string;
  dst_ip: string;
  protocol: string;
  direction: string;
  node: string;
  backend_ip?: string;
  src_port: number;
  dst_port: number;
  backend_port?: number;
  bytes: number;
  packets: number;
  cgroup_id?: number;
  observed: string;
}

export interface Aggregate {
  key: string;
  level: string;
  from: string;
  to: string;
  evidence: string;
  confidence: number;
  flow: Flow;
}

export interface Agent {
  id: string;
  node: string;
  session: string;
  capability: string;
  lost: number;
  sequence: number;
  last_seen: string;
}

export interface Event {
  id: string;
  uid: string;
  type: string;
  source: string;
  previous?: string;
  current?: string;
  observed: string;
  sequence: number;
}

export interface Snapshot {
  epoch: string;
  sequence: number;
  entities: Entity[];
  edges: Edge[];
  flows: Aggregate[];
  agents: Agent[];
}

export type DeltaType =
  | "entity_upsert"
  | "entity_remove"
  | "edge_upsert"
  | "edge_remove"
  | "flow_upsert"
  | "flow_remove"
  | "agent_upsert"
  | "agent_remove"
  | "lifecycle"
  | (string & {});

export interface Delta {
  epoch: string;
  type: DeltaType;
  id: string;
  sequence: number;
  entity?: Entity;
  edge?: Edge;
  flow?: Aggregate;
  agent?: Agent;
  event?: Event;
}

export interface FlowActivity {
  aggregate: Aggregate;
  packets: number;
}

export type StreamMessage =
  | { type: "snapshot"; snapshot: Snapshot }
  | { type: "deltas"; deltas: Delta[]; live?: true };

export type ClusterStatus = "connecting" | "live" | "reconnecting" | "offline";

export interface ClusterState {
  snapshot: Snapshot | null;
  observations?: readonly FlowActivity[];
  podStarts?: readonly string[];
  podEnds?: readonly string[];
  baseline?: number;
  status: ClusterStatus;
  error: string | null;
}

export interface ApplyDeltasResult {
  observations?: FlowActivity[];
  podStarts?: string[];
  podEnds?: string[];
  applied: number;
  skipped: number;
  resyncNeeded: boolean;
  reason?: "no_snapshot" | "epoch_mismatch" | "sequence_gap" | "malformed_delta" | "capacity";
}

type FrameResult = "malformed" | "stale" | "snapshot" | "snapshot_required" | ApplyDeltasResult;

export interface WebSocketLike {
  readonly readyState: number;
  onopen: ((event: unknown) => void) | null;
  onmessage: ((event: { data: unknown }) => void) | null;
  onerror: ((event: unknown) => void) | null;
  onclose: ((event: unknown) => void) | null;
  close(code?: number, reason?: string): void;
}

export type FetchLike = (
  input: string,
  init?: { signal?: AbortSignal; headers?: Record<string, string> },
) => Promise<{
  ok: boolean;
  status: number;
  json(): Promise<unknown>;
}>;

export interface ClusterClientOptions {
  baseUrl?: string;
  webSocketFactory?: (url: string) => WebSocketLike;
  fetchFn?: FetchLike;
  reconnectBaseMs?: number;
  reconnectMaxMs?: number;
  restFallbackIntervalMs?: number;
  restTimeoutMs?: number;
  connectTimeoutMs?: number;
  offlineThreshold?: number;
  randomFn?: () => number;
}

const DEFAULT_RECONNECT_BASE_MS = 1000;
const DEFAULT_RECONNECT_MAX_MS = 30_000;
const DEFAULT_REST_FALLBACK_INTERVAL_MS = 5000;
const DEFAULT_REST_TIMEOUT_MS = 15_000;
const DEFAULT_CONNECT_TIMEOUT_MS = 10_000;
const DEFAULT_OFFLINE_THRESHOLD = 3;

// Client admission budgets, not wire-byte limits. Edges include graph edges,
// derived container links, and observed flow edges at default Core settings.
const COLLECTION_LIMITS = { entities: 50_000, edges: 450_000, flows: 150_000, agents: 4_096 } as const;
const MAX_DELTA_BATCH = 500;
const MAX_WS_FRAME_CHARS = 256 * 1024 * 1024;
const encoder = new TextEncoder();
type Collection = keyof typeof COLLECTION_LIMITS;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isSafeCursor(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

function isEpoch(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= 128
    && value.trim() === value && (value.length <= 42 || encoder.encode(value).length <= 128);
}

function isString(value: unknown): value is string {
  return typeof value === "string";
}

function isBoolean(value: unknown): value is boolean {
  return typeof value === "boolean";
}

function isInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isInteger(value);
}

function isCount(value: unknown): value is number {
  return isInteger(value) && value >= 0;
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value);
}

function optional(value: unknown, valid: (value: unknown) => boolean): boolean {
  return value === undefined || valid(value);
}

function rows(value: unknown, valid: (value: unknown) => boolean): boolean {
  return Array.isArray(value) && value.every(valid);
}

function isContainer(value: unknown): boolean {
  return isRecord(value) && isString(value.name) && isString(value.image) && isString(value.id)
    && isString(value.state) && isCount(value.restarts) && isBoolean(value.ready) && isCount(value.cgroup_id);
}

function isEndpoint(value: unknown): boolean {
  return isRecord(value) && isString(value.ip) && optional(value.target_uid, isString)
    && optional(value.node_name, isString) && optional(value.ready, isBoolean);
}

function isPort(value: unknown): boolean {
  return isRecord(value) && isString(value.protocol) && isCount(value.port) && optional(value.node_port, isCount);
}

function isAsset(value: unknown): boolean {
  return isRecord(value) && isString(value.asset_id) && isString(value.category) && isString(value.matched_rule)
    && isString(value.evidence) && isString(value.classification_source) && isFiniteNumber(value.confidence)
    && optional(value.component_category, isString) && optional(value.component_type, isString)
    && optional(value.product, isString) && optional(value.variant, isString) && optional(value.capabilities, isString)
    && optional(value.accent, (c) => typeof c === "string" && /^#[0-9a-f]{6}$/i.test(c))
    && optional(value.trim, (c) => typeof c === "string" && /^#[0-9a-f]{6}$/i.test(c));
}

function isEntity(value: unknown): value is Entity {
  if (!isRecord(value) || !isString(value.uid) || value.uid === ""
    || !isString(value.kind) || value.kind === "" || !isString(value.name)
    || !isBoolean(value.host_network) || !isBoolean(value.terminating) || !isString(value.created)) return false;
  return [value.resource_kind, value.namespace, value.node_name, value.owner_uid, value.phase,
    value.service_name, value.service_type, value.external_name].every((item) => optional(item, isString))
    && optional(value.ips, (item) => rows(item, isString)) && optional(value.backends, (item) => rows(item, isString))
    && optional(value.containers, (item) => rows(item, isContainer)) && optional(value.endpoints, (item) => rows(item, isEndpoint))
    && optional(value.ports, (item) => rows(item, isPort)) && optional(value.ready, isBoolean)
    && optional(value.control_plane, isBoolean)
    && optional(value.pod_failure, (reason) =>
      reason === "CrashLoopBackOff" || reason === "OOMKilled" || reason === "ContainerError")
    && [value.replicas, value.desired, value.updated].every((item) => optional(item, isInteger))
    && optional(value.asset, isAsset);
}

function isEdge(value: unknown): value is Edge {
  return isRecord(value) && isString(value.id) && value.id !== "" && isString(value.from) && value.from !== ""
    && isString(value.to) && value.to !== "" && isString(value.type) && value.type !== ""
    && isString(value.origin) && isString(value.evidence) && isFiniteNumber(value.confidence);
}

function isFlow(value: unknown): boolean {
  return isRecord(value) && isString(value.src_ip) && isString(value.dst_ip)
    && isString(value.protocol) && isString(value.direction) && isString(value.node)
    && isCount(value.src_port) && isCount(value.dst_port) && isCount(value.bytes) && isCount(value.packets)
    && isString(value.observed) && optional(value.backend_ip, isString) && optional(value.backend_port, isCount)
    && optional(value.cgroup_id, isCount);
}

function isAggregate(value: unknown): value is Aggregate {
  return isRecord(value) && isString(value.key) && value.key !== "" && isString(value.level)
    && isString(value.from) && isString(value.to) && isString(value.evidence)
    && isFiniteNumber(value.confidence) && isFlow(value.flow);
}

function isAgent(value: unknown): value is Agent {
  return isRecord(value) && isString(value.id) && value.id !== "" && isString(value.node)
    && isString(value.session) && isString(value.capability) && isString(value.last_seen)
    && isCount(value.sequence) && isCount(value.lost);
}

function normalizeRows<T>(
  value: unknown, limit: number, isRow: (value: unknown) => value is T, keyOf: (row: T) => string,
): T[] | null {
  if (value === null) return [];
  if (!Array.isArray(value) || value.length > limit) return null;
  const seen = new Set<string>();
  const rows: T[] = [];
  for (const row of value) {
    if (!isRow(row)) return null;
    const key = keyOf(row);
    if (seen.has(key)) return null;
    seen.add(key);
    rows.push(row);
  }
  return rows;
}

/** Rejects malformed or oversized snapshots without advancing the cursor. */
export function normalizeSnapshot(raw: unknown): Snapshot | null {
  if (!isRecord(raw) || !isEpoch(raw.epoch) || !isSafeCursor(raw.sequence)) return null;

  const entities = normalizeRows(raw.entities, COLLECTION_LIMITS.entities, isEntity, (row) => row.uid);
  const edges = normalizeRows(raw.edges, COLLECTION_LIMITS.edges, isEdge, (row) => row.id);
  const flows = normalizeRows(raw.flows, COLLECTION_LIMITS.flows, isAggregate, (row) => row.key);
  const agents = normalizeRows(raw.agents, COLLECTION_LIMITS.agents, isAgent, (row) => row.id);
  if (!entities || !edges || !flows || !agents) return null;

  return { epoch: raw.epoch, sequence: raw.sequence, entities, edges, flows, agents };
}

function isValidDelta(raw: unknown): raw is Delta {
  if (!isRecord(raw)) {
    return false;
  }
  return (
    isEpoch(raw.epoch) &&
    typeof raw.type === "string" &&
    typeof raw.id === "string" && raw.id !== "" &&
    isSafeCursor(raw.sequence)
  );
}

/**
 * Parses and validates an incoming WebSocket message frame.
 * Returns null if the frame is malformed or has an unsupported shape.
 */
export function parseStreamMessage(raw: unknown): StreamMessage | null {
  let parsed: unknown = raw;
  if (typeof raw === "string") {
    if (raw.length > MAX_WS_FRAME_CHARS) return null;
    try {
      parsed = JSON.parse(raw);
    } catch {
      return null;
    }
  }
  if (!isRecord(parsed) || typeof parsed.type !== "string") {
    return null;
  }
  if (parsed.type === "snapshot") {
    const snapshot = normalizeSnapshot(parsed.snapshot);
    return snapshot ? { type: "snapshot", snapshot } : null;
  }
  if (parsed.type === "deltas") {
    if (!optional(parsed.live, isBoolean)) return null;
    if (!Array.isArray(parsed.deltas) || parsed.deltas.length > MAX_DELTA_BATCH) {
      return null;
    }
    const deltas: Delta[] = [];
    for (const item of parsed.deltas) {
      if (!isValidDelta(item)) {
        return null;
      }
      deltas.push(item);
    }
    return parsed.live === true ? { type: "deltas", deltas, live: true } : { type: "deltas", deltas };
  }
  return null;
}

type StagedMutation =
  | { target: "entities"; op: "set"; key: string; value: Entity }
  | { target: "entities"; op: "delete"; key: string }
  | { target: "edges"; op: "set"; key: string; value: Edge }
  | { target: "edges"; op: "delete"; key: string }
  | { target: "flows"; op: "set"; key: string; value: Aggregate }
  | { target: "flows"; op: "delete"; key: string }
  | { target: "agents"; op: "set"; key: string; value: Agent }
  | { target: "agents"; op: "delete"; key: string }
  | { target: "none" };

function stageDeltaMutation(delta: Delta): StagedMutation | null {
  switch (delta.type) {
    case "entity_upsert":
      return isEntity(delta.entity) && delta.entity.uid === delta.id
        ? { target: "entities", op: "set", key: delta.id, value: delta.entity } : null;
    case "entity_remove":
      return { target: "entities", op: "delete", key: delta.id };
    case "edge_upsert":
      return isEdge(delta.edge) && delta.edge.id === delta.id
        ? { target: "edges", op: "set", key: delta.id, value: delta.edge } : null;
    case "edge_remove":
      return { target: "edges", op: "delete", key: delta.id };
    case "flow_upsert":
      return isAggregate(delta.flow) && delta.flow.key === delta.id
        ? { target: "flows", op: "set", key: delta.id, value: delta.flow } : null;
    case "flow_remove":
      return { target: "flows", op: "delete", key: delta.id };
    case "agent_upsert":
      return isAgent(delta.agent) && delta.agent.id === delta.id
        ? { target: "agents", op: "set", key: delta.id, value: delta.agent } : null;
    case "agent_remove":
      return { target: "agents", op: "delete", key: delta.id };
    case "lifecycle":
      return isRecord(delta.event) && delta.event.id === delta.id && delta.event.sequence === delta.sequence
        && isString(delta.event.uid) && isString(delta.event.type) && isString(delta.event.source) && isString(delta.event.observed)
        && optional(delta.event.previous, isString) && optional(delta.event.current, isString)
        ? { target: "none" } : null;
    default:
      return null;
  }
}

/**
 * Normalized in-memory cluster state store backed by Maps for O(1) upserts and deletes.
 * Applies delta batches atomically in sequence order and detects duplicates, gaps, and epoch resets.
 */
export class ClusterStore {
  private entities = new Map<string, Entity>();
  private edges = new Map<string, Edge>();
  private flows = new Map<string, Aggregate>();
  private agents = new Map<string, Agent>();
  private epoch = "";
  private sequence = 0;
  private hasSnapshot = false;
  private cachedEntities: Entity[] | null = null;
  private cachedEdges: Edge[] | null = null;
  private cachedFlows: Aggregate[] | null = null;
  private cachedAgents: Agent[] | null = null;
  private cachedSnapshot: Snapshot | null = null;

  getCursor(): { epoch: string; sequence: number } | null {
    if (!this.hasSnapshot || this.epoch === "") {
      return null;
    }
    return { epoch: this.epoch, sequence: this.sequence };
  }

  getSnapshot(): Snapshot | null {
    if (!this.hasSnapshot) {
      return null;
    }
    if (!this.cachedSnapshot) {
      if (!this.cachedEntities) {
        this.cachedEntities = Array.from(this.entities.values());
      }
      if (!this.cachedEdges) {
        this.cachedEdges = Array.from(this.edges.values());
      }
      if (!this.cachedFlows) {
        this.cachedFlows = Array.from(this.flows.values());
      }
      if (!this.cachedAgents) {
        this.cachedAgents = Array.from(this.agents.values());
      }
      this.cachedSnapshot = {
        epoch: this.epoch,
        sequence: this.sequence,
        entities: this.cachedEntities,
        edges: this.cachedEdges,
        flows: this.cachedFlows,
        agents: this.cachedAgents,
      };
    }
    return this.cachedSnapshot;
  }

  applyStreamFrame(raw: unknown, mode: "snapshot-only" | "live"): FrameResult {
    const msg = parseStreamMessage(raw);
    if (!msg) return "malformed";
    if (msg.type === "snapshot") {
      return this.replaceValidatedSnapshot(msg.snapshot) ? "snapshot" : "stale";
    }
    if (mode === "snapshot-only") return "snapshot_required";

    return this.applyDeltas(msg.deltas, msg.live === true);
  }

  replaceSnapshot(raw: unknown): boolean {
    const snap = normalizeSnapshot(raw);

    return snap !== null && this.replaceValidatedSnapshot(snap);
  }

  private replaceValidatedSnapshot(snap: Snapshot): boolean {
    if (this.hasSnapshot && snap.epoch === this.epoch && snap.sequence < this.sequence) return false;

    this.entities.clear();
    for (const entity of snap.entities) {
      if (entity && typeof entity.uid === "string" && entity.uid !== "") {
        this.entities.set(entity.uid, entity);
      }
    }

    this.edges.clear();
    for (const edge of snap.edges) {
      if (edge && typeof edge.id === "string" && edge.id !== "") {
        this.edges.set(edge.id, edge);
      }
    }

    this.flows.clear();
    for (const flow of snap.flows) {
      if (flow && typeof flow.key === "string" && flow.key !== "") {
        this.flows.set(flow.key, flow);
      }
    }

    this.agents.clear();
    for (const agent of snap.agents) {
      if (agent && typeof agent.id === "string" && agent.id !== "") {
        this.agents.set(agent.id, agent);
      }
    }

    this.epoch = snap.epoch;
    this.sequence = snap.sequence;
    this.hasSnapshot = true;
    this.cachedEntities = null;
    this.cachedEdges = null;
    this.cachedFlows = null;
    this.cachedAgents = null;
    this.cachedSnapshot = null;
    return true;
  }

  /**
   * Applies a REST topology fallback snapshot only if it does not regress
   * an already-newer stream state in the same epoch.
   */
  applyRestFallback(raw: unknown): boolean {
    const snap = normalizeSnapshot(raw);
    if (!snap) {
      return false;
    }
    if (this.hasSnapshot && snap.epoch === this.epoch && snap.sequence <= this.sequence) {
      return false;
    }
    return this.replaceValidatedSnapshot(snap);
  }

  applyDeltas(rawDeltas: unknown[], live = false): ApplyDeltasResult {
    if (!this.hasSnapshot) {
      return {
        applied: 0,
        skipped: 0,
        resyncNeeded: true,
        reason: "no_snapshot",
      };
    }

    if (rawDeltas.length > MAX_DELTA_BATCH) {
      return { applied: 0, skipped: 0, resyncNeeded: true, reason: "capacity" };
    }
    if (rawDeltas.length === 0) {
      return { applied: 0, skipped: 0, resyncNeeded: false };
    }

    const deltas: Delta[] = [];
    for (const item of rawDeltas) {
      if (!isValidDelta(item)) {
        return {
          applied: 0,
          skipped: 0,
          resyncNeeded: true,
          reason: "malformed_delta",
        };
      }
      deltas.push(item);
    }

    deltas.sort((a, b) => a.sequence - b.sequence);

    let expectedSeq = this.sequence;
    let skipped = 0;
    const staged: StagedMutation[] = [];
    const projected = { entities: this.entities.size, edges: this.edges.size, flows: this.flows.size, agents: this.agents.size };
    const presence = new Map<string, boolean>();

    for (const delta of deltas) {
      if (delta.epoch !== this.epoch) {
        return {
          applied: 0,
          skipped: 0,
          resyncNeeded: true,
          reason: "epoch_mismatch",
        };
      }

      if (delta.sequence <= expectedSeq) {
        skipped++;
        continue;
      }

      if (delta.sequence > expectedSeq + 1) {
        return {
          applied: 0,
          skipped: 0,
          resyncNeeded: true,
          reason: "sequence_gap",
        };
      }

      const mutation = stageDeltaMutation(delta);
      if (!mutation) {
        return {
          applied: 0,
          skipped: 0,
          resyncNeeded: true,
          reason: "malformed_delta",
        };
      }

      if (mutation.target !== "none") {
        const { target, key } = mutation;
        const slot = target + ":" + key;
        const wasPresent = presence.get(slot) ?? this[target].has(key);
        const willBePresent = mutation.op === "set";
        projected[target] += Number(willBePresent) - Number(wasPresent);
        if (projected[target] > COLLECTION_LIMITS[target]) {
          return { applied: 0, skipped: 0, resyncNeeded: true, reason: "capacity" };
        }
        presence.set(slot, willBePresent);
      }
      staged.push(mutation);
      expectedSeq = delta.sequence;
    }

    if (staged.length === 0) {
      return { applied: 0, skipped, resyncNeeded: false };
    }

    const activity = new Map<string, FlowActivity>();
    // Compare the committed before/after state for a whole frame. No transient
    // starts/ends for same-frame churn, replay, or snapshot replacement.
    const beforePods = new Map<string, Entity | undefined>();
    for (const m of staged) {
      if (live && m.target === "entities" && !beforePods.has(m.key)) {
        beforePods.set(m.key, this.entities.get(m.key));
      }
      if (live && m.target === "flows") {
        if (m.op === "delete") activity.delete(m.key);
        else {
          const packets = observedPacketIncrease(this.flows.get(m.key), m.value);
          const previous = activity.get(m.key);
          if (packets > 0) {
            activity.delete(m.key);
            activity.set(m.key, { aggregate: m.value, packets: packets + (previous?.packets ?? 0) });
            if (activity.size > 24) {
              const oldest = activity.keys().next();
              if (!oldest.done) activity.delete(oldest.value);
            }
          } else {
            // Counter resets and identity/time regressions invalidate an earlier sample of this key.
            activity.delete(m.key);
          }
        }
      }
      this.commitMutation(m);
    }

    const placed = (entity: Entity | undefined) => entity &&
      (entity.resource_kind || entity.kind).toLowerCase() === "pod" && Boolean(entity.node_name?.trim());
    const podStarts: string[] = [];
    const podEnds: string[] = [];
    for (const [key, previous] of beforePods) {
      const next = this.entities.get(key);
      if (!placed(previous) && placed(next) && !next?.terminating) podStarts.push(key);
      if (placed(previous) && (!next || (placed(next) && next.terminating && !previous?.terminating))) {
        podEnds.push(key);
      }
    }

    this.sequence = expectedSeq;
    this.cachedSnapshot = null;

    return {
      applied: staged.length,
      skipped,
      resyncNeeded: false,
      ...(activity.size ? { observations: [...activity.values()] } : {}),
      ...(podStarts.length ? { podStarts } : {}),
      ...(podEnds.length ? { podEnds } : {}),
    };
  }

  private commitMutation(m: StagedMutation): void {
    switch (m.target) {
      case "entities":
        if (m.op === "set") {
          this.entities.set(m.key, m.value);
          this.cachedEntities = null;
        } else if (this.entities.delete(m.key)) {
          this.cachedEntities = null;
        }
        break;
      case "edges":
        if (m.op === "set") {
          this.edges.set(m.key, m.value);
          this.cachedEdges = null;
        } else if (this.edges.delete(m.key)) {
          this.cachedEdges = null;
        }
        break;
      case "flows":
        if (m.op === "set") {
          this.flows.set(m.key, m.value);
          this.cachedFlows = null;
        } else if (this.flows.delete(m.key)) {
          this.cachedFlows = null;
        }
        break;
      case "agents":
        if (m.op === "set") {
          this.agents.set(m.key, m.value);
          this.cachedAgents = null;
        } else if (this.agents.delete(m.key)) {
          this.cachedAgents = null;
        }
        break;
      case "none":
        break;
    }
  }
}

function observedPacketIncrease(previous: Aggregate | undefined, next: Aggregate): number {
  if (next.level !== "pod" || next.from === next.to || !Number.isSafeInteger(next.flow.packets) || next.flow.packets <= 0) return 0;
  const seen = Date.parse(next.flow.observed);
  if (!Number.isFinite(seen)) return 0;
  if (!previous) return next.flow.packets;
  const oldSeen = Date.parse(previous.flow.observed);
  if (previous.level !== "pod" || previous.from !== next.from || previous.to !== next.to
    || !Number.isSafeInteger(previous.flow.packets) || !Number.isFinite(oldSeen) || seen < oldSeen) return 0;
  return Math.max(0, next.flow.packets - previous.flow.packets);
}

export function buildStreamUrl(
  baseUrl?: string,
  cursor?: { epoch: string; sequence: number } | null,
): string {
  const origin =
    baseUrl ??
    (typeof window !== "undefined" && window.location ? window.location.origin : "");

  if (!origin) {
    throw new Error("Cannot determine same-origin WebSocket URL");
  }

  const parsed = new URL(origin);
  const wsProtocol = parsed.protocol === "https:" ? "wss:" : "ws:";
  const url = new URL(`${wsProtocol}//${parsed.host}${publicPath}/api/v1/stream`);

  if (cursor) {
    if (!isEpoch(cursor.epoch) || !isSafeCursor(cursor.sequence)) throw new Error("Invalid stream cursor");
    url.searchParams.set("epoch", cursor.epoch);
    url.searchParams.set("after", String(cursor.sequence));
  }

  return url.toString();
}

export function buildTopologyUrl(baseUrl?: string): string {
  const origin =
    baseUrl ??
    (typeof window !== "undefined" && window.location ? window.location.origin : "");

  if (!origin) {
    return `${publicPath}/api/v1/topology`;
  }

  const parsed = new URL(origin);
  return `${parsed.origin}${publicPath}/api/v1/topology`;
}

/**
 * Manages a single same-origin WebSocket connection to /api/v1/stream with
 * exponential backoff resume, gap/epoch resync, and periodic read-only
 * /api/v1/topology REST fallback while disconnected.
 */
export class ClusterClient {
  private readonly store = new ClusterStore();
  private readonly listeners = new Set<(state: ClusterState) => void>();
  private readonly baseUrl?: string;
  private readonly webSocketFactory: (url: string) => WebSocketLike;
  private readonly fetchFn: FetchLike | null;
  private readonly reconnectBaseMs: number;
  private readonly reconnectMaxMs: number;
  private readonly restFallbackIntervalMs: number;
  private readonly restTimeoutMs: number;
  private readonly connectTimeoutMs: number;
  private readonly offlineThreshold: number;
  private readonly randomFn: () => number;

  private ws: WebSocketLike | null = null;
  private connectTimer: ReturnType<typeof setTimeout> | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private restTimer: ReturnType<typeof setInterval> | null = null;
  private restAbortController: AbortController | null = null;
  private restRequestTimer: ReturnType<typeof setTimeout> | null = null;
  private disposed = false;
  private started = false;
  private forceFreshSnapshot = false;
  private reconnectAttempts = 0;

  private status: ClusterStatus = "connecting";
  private error: string | null = null;

  constructor(options: ClusterClientOptions = {}) {
    this.baseUrl = options.baseUrl;
    this.webSocketFactory =
      options.webSocketFactory ??
      ((url: string) => {
        if (typeof WebSocket === "undefined") {
          throw new Error("WebSocket is not available in this environment");
        }
        return new WebSocket(url) as unknown as WebSocketLike;
      });
    this.fetchFn =
      options.fetchFn ??
      (typeof fetch !== "undefined"
        ? (fetch.bind(globalThis) as unknown as FetchLike)
        : null);
    this.reconnectBaseMs = options.reconnectBaseMs ?? DEFAULT_RECONNECT_BASE_MS;
    this.reconnectMaxMs = options.reconnectMaxMs ?? DEFAULT_RECONNECT_MAX_MS;
    this.restFallbackIntervalMs =
      options.restFallbackIntervalMs ?? DEFAULT_REST_FALLBACK_INTERVAL_MS;
    this.restTimeoutMs = options.restTimeoutMs ?? DEFAULT_REST_TIMEOUT_MS;
    this.connectTimeoutMs = options.connectTimeoutMs ?? DEFAULT_CONNECT_TIMEOUT_MS;
    this.offlineThreshold = options.offlineThreshold ?? DEFAULT_OFFLINE_THRESHOLD;
    this.randomFn = options.randomFn ?? Math.random;
  }

  private observations: readonly FlowActivity[] = [];
  // At most one unpresented cue per Pod. A later packet-only frame must
  // not replace lifecycle metadata before React commits the visible state.
  private pendingPodMotion = new Map<string, { sequence: number; kind: "start" | "end" }>();
  private podStarts: readonly string[] = [];
  private podEnds: readonly string[] = [];
  private baseline = 0;

  getState(): ClusterState {
    return {
      snapshot: this.store.getSnapshot(),
      ...(this.baseline ? { baseline: this.baseline } : {}),
      ...(this.observations.length ? { observations: this.observations } : {}),
      ...(this.podStarts.length ? { podStarts: this.podStarts } : {}),
      ...(this.podEnds.length ? { podEnds: this.podEnds } : {}),
      status: this.status,
      error: this.error,
    };
  }

  acknowledgePodMotion(state: ClusterState): void {
    if (!state.snapshot || (!state.podStarts?.length && !state.podEnds?.length) ||
        state.baseline !== this.baseline || state.snapshot.epoch !== this.store.getCursor()?.epoch) return;
    let changed = false;
    for (const [uid, cue] of this.pendingPodMotion) {
      if (cue.sequence > state.snapshot.sequence) continue;
      this.pendingPodMotion.delete(uid);
      changed = true;
    }
    if (changed) this.refreshPodMotion();
  }

  private recordPodMotion(result: ApplyDeltasResult): void {
    if (!result.podStarts?.length && !result.podEnds?.length) return;
    const cursor = this.store.getCursor();
    if (!cursor) return;
    const { sequence } = cursor;
    const record = (ids: string[] | undefined, kind: "start" | "end") => {
      for (const uid of ids ?? []) {
        this.pendingPodMotion.delete(uid);
        this.pendingPodMotion.set(uid, { sequence, kind });
      }
    };
    record(result.podStarts, "start");
    record(result.podEnds, "end");
    while (this.pendingPodMotion.size > MAX_DELTA_BATCH) {
      this.pendingPodMotion.delete(this.pendingPodMotion.keys().next().value!);
    }
    this.refreshPodMotion();
  }

  private refreshPodMotion(): void {
    const starts: string[] = [];
    const ends: string[] = [];
    for (const [uid, cue] of this.pendingPodMotion) {
      (cue.kind === "start" ? starts : ends).push(uid);
    }
    this.podStarts = starts;
    this.podEnds = ends;
  }

  private clearPodMotion(): void {
    this.pendingPodMotion.clear();
    this.podStarts = [];
    this.podEnds = [];
  }

  subscribe(listener: (state: ClusterState) => void): () => void {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  }

  start(): void {
    if (this.disposed || this.started) {
      return;
    }
    this.started = true;
    this.connect();
  }

  close(): void {
    if (this.disposed) {
      return;
    }
    this.disposed = true;
    this.clearConnectTimer();
    this.clearReconnectTimer();
    this.stopRestFallback();
    this.teardownSocket();
    this.listeners.clear();
  }

  private emit(): void {
    if (this.disposed) {
      return;
    }
    const state = this.getState();
    for (const listener of this.listeners) {
      listener(state);
    }
  }

  private connect(): void {
    if (this.disposed) {
      return;
    }
    this.clearReconnectTimer();
    this.teardownSocket();

    const cursor = this.forceFreshSnapshot ? null : this.store.getCursor();
    const hasResumeCursor = cursor !== null;
    let url: string;
    try {
      url = buildStreamUrl(this.baseUrl, cursor);
    } catch (err) {
      this.status = "offline";
      this.error = err instanceof Error ? err.message : "Invalid stream URL";
      this.emit();
      return;
    }

    let socket: WebSocketLike;
    try {
      socket = this.webSocketFactory(url);
    } catch (err) {
      this.handleDisconnect(err instanceof Error ? err.message : "WebSocket connection failed");
      return;
    }

    this.ws = socket;
    this.startConnectWatchdog(socket);

    socket.onopen = () => {
      if (this.disposed || this.ws !== socket) {
        return;
      }
      // An idle successful resume need not send another frame. A fresh socket
      // is not live until it has supplied a valid snapshot.
      if (hasResumeCursor) this.markLive();
    };

    socket.onmessage = (event) => {
      if (this.disposed || this.ws !== socket) {
        return;
      }
      this.handleMessage(event.data);
    };

    socket.onerror = () => {
      if (this.disposed || this.ws !== socket) {
        return;
      }
      this.error = "WebSocket stream error";
      this.emit();
    };

    socket.onclose = () => {
      if (this.disposed || this.ws !== socket) {
        return;
      }
      this.clearConnectTimer();
      this.ws = null;
      this.handleDisconnect(this.error ?? "WebSocket connection closed");
    };
  }

  private handleMessage(raw: unknown): void {
    const mode = this.status === "live" && !this.forceFreshSnapshot ? "live" : "snapshot-only";
    const result = this.store.applyStreamFrame(raw, mode);
    switch (result) {
      case "malformed":
        return this.requestFreshSnapshot("Received malformed stream message");
      case "stale":
        return this.requestFreshSnapshot("Received a stale snapshot");
      case "snapshot_required":
        return this.requestFreshSnapshot("Expected a fresh snapshot before deltas");
      case "snapshot":
        this.observations = [];
        this.clearPodMotion();
        this.baseline++;
        return this.markLive();
    }

    if (result.resyncNeeded) {
      this.requestFreshSnapshot("Stream resync required (" + (result.reason ?? "unknown") + ")");
      return;
    }

    if (result.applied > 0) {
      this.observations = result.observations ?? [];
      this.recordPodMotion(result);
      this.error = null;
      this.emit();
    }
  }

  private markLive(): void {
    this.clearConnectTimer();
    this.forceFreshSnapshot = false;
    this.reconnectAttempts = 0;
    this.stopRestFallback();
    this.status = "live";
    this.error = null;
    this.emit();
  }

  private requestFreshSnapshot(reason: string): void {
    this.forceFreshSnapshot = true;
    this.teardownSocket();
    this.handleDisconnect(reason);
  }

  private handleDisconnect(reason: string): void {
    if (this.disposed) {
      return;
    }
    this.clearConnectTimer();
    this.observations = [];
    this.clearPodMotion();
    this.reconnectAttempts += 1;
    const isBrowserOffline =
      typeof navigator !== "undefined" && navigator.onLine === false;

    this.status =
      isBrowserOffline || this.reconnectAttempts >= this.offlineThreshold
        ? "offline"
        : "reconnecting";
    this.error = reason;
    this.emit();

    this.startRestFallback();
    this.scheduleReconnect();
  }

  private scheduleReconnect(): void {
    if (this.disposed || this.reconnectTimer !== null) {
      return;
    }
    const exp = Math.min(
      this.reconnectMaxMs,
      this.reconnectBaseMs * Math.pow(2, Math.max(0, this.reconnectAttempts - 1)),
    );
    const jitter = Math.floor(exp * 0.2 * this.randomFn());
    const delayMs = Math.min(this.reconnectMaxMs, exp + jitter);

    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      if (!this.disposed) {
        this.connect();
      }
    }, delayMs);
  }

  private startRestFallback(): void {
    if (this.disposed || !this.fetchFn || this.restTimer !== null) {
      return;
    }
    void this.pollRestTopology();
    this.restTimer = setInterval(() => {
      void this.pollRestTopology();
    }, this.restFallbackIntervalMs);
  }

  private stopRestFallback(): void {
    if (this.restTimer !== null) {
      clearInterval(this.restTimer);
      this.restTimer = null;
    }
    this.clearRestRequest(true);
  }

  private isLive(): boolean {
    return this.status === "live";
  }

  private clearRestRequest(abort: boolean): void {
    const controller = this.restAbortController;
    this.restAbortController = null;
    if (this.restRequestTimer !== null) {
      clearTimeout(this.restRequestTimer);
      this.restRequestTimer = null;
    }
    if (abort) controller?.abort();
  }

  private async pollRestTopology(): Promise<void> {
    if (this.disposed || !this.fetchFn || this.isLive() || this.restAbortController) return;
    const controller = new AbortController();
    this.restAbortController = controller;
    this.restRequestTimer = setTimeout(() => {
      if (this.restAbortController === controller) this.clearRestRequest(true);
    }, this.restTimeoutMs);

    try {
      const res = await this.fetchFn(buildTopologyUrl(this.baseUrl), {
        signal: controller.signal,
        headers: { Accept: "application/json" },
      });
      if (this.disposed || controller.signal.aborted || this.isLive()) {
        return;
      }
      if (!res.ok) {
        return;
      }
      const data = await res.json();
      if (this.disposed || controller.signal.aborted || this.isLive()) {
        return;
      }
      if (this.store.applyRestFallback(data)) {
        this.baseline++;
        this.emit();
      }
    } catch {
      // Ignore abort or transient network errors during REST fallback.
    } finally {
      if (this.restAbortController === controller) {
        this.clearRestRequest(false);
      }
    }
  }

  private startConnectWatchdog(socket: WebSocketLike): void {
    this.clearConnectTimer();
    this.connectTimer = setTimeout(() => {
      this.connectTimer = null;
      if (this.disposed || this.ws !== socket) {
        return;
      }
      this.teardownSocket();
      this.handleDisconnect("WebSocket connection timed out");
    }, this.connectTimeoutMs);
  }

  private clearConnectTimer(): void {
    if (this.connectTimer !== null) {
      clearTimeout(this.connectTimer);
      this.connectTimer = null;
    }
  }

  private clearReconnectTimer(): void {
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }

  private teardownSocket(): void {
    this.clearConnectTimer();
    const socket = this.ws;
    if (!socket) {
      return;
    }
    this.ws = null;
    socket.onopen = null;
    socket.onmessage = null;
    socket.onerror = null;
    socket.onclose = null;
    try {
      socket.close();
    } catch {
      // Ignore close errors on already-closed sockets.
    }
  }
}

export function createClusterClient(options?: ClusterClientOptions): ClusterClient {
  return new ClusterClient(options);
}
