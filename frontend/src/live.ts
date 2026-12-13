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
}

export interface Entity {
  uid: string;
  kind: string;
  resource_kind?: string;
  control_plane?: boolean;
  name: string;
  namespace?: string;
  node_name?: string;
  owner_uid?: string;
  phase?: string;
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
  baseline?: number;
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

export type StreamMessage =
  | { type: "snapshot"; snapshot: Snapshot }
  | { type: "deltas"; deltas: Delta[] };

export type ClusterStatus = "connecting" | "live" | "reconnecting" | "offline";

export interface ClusterState {
  snapshot: Snapshot | null;
  status: ClusterStatus;
  error: string | null;
}

export interface ApplyDeltasResult {
  applied: number;
  skipped: number;
  resyncNeeded: boolean;
  reason?: "no_snapshot" | "epoch_mismatch" | "sequence_gap" | "malformed_delta";
}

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
  connectTimeoutMs?: number;
  offlineThreshold?: number;
  randomFn?: () => number;
}

const DEFAULT_RECONNECT_BASE_MS = 1000;
const DEFAULT_RECONNECT_MAX_MS = 30_000;
const DEFAULT_REST_FALLBACK_INTERVAL_MS = 5000;
const DEFAULT_CONNECT_TIMEOUT_MS = 10_000;
const DEFAULT_OFFLINE_THRESHOLD = 3;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isNonNegativeInt(value: unknown): value is number {
  return typeof value === "number" && Number.isInteger(value) && value >= 0;
}

function normalizeArray<T>(value: unknown): T[] {
  return Array.isArray(value) ? (value as T[]) : [];
}

/**
 * Normalizes a raw snapshot payload, converting null/missing collection fields
 * to empty arrays and validating required metadata.
 */
export function normalizeSnapshot(raw: unknown): Snapshot | null {
  if (!isRecord(raw)) {
    return null;
  }
  if (typeof raw.epoch !== "string" || !isNonNegativeInt(raw.sequence)) {
    return null;
  }
  return {
    epoch: raw.epoch,
    sequence: raw.sequence,
    entities: normalizeArray<Entity>(raw.entities),
    edges: normalizeArray<Edge>(raw.edges),
    flows: normalizeArray<Aggregate>(raw.flows),
    agents: normalizeArray<Agent>(raw.agents),
  };
}

function isValidDelta(raw: unknown): raw is Delta {
  if (!isRecord(raw)) {
    return false;
  }
  return (
    typeof raw.epoch === "string" &&
    typeof raw.type === "string" &&
    typeof raw.id === "string" &&
    isNonNegativeInt(raw.sequence)
  );
}

/**
 * Parses and validates an incoming WebSocket message frame.
 * Returns null if the frame is malformed or has an unsupported shape.
 */
export function parseStreamMessage(raw: unknown): StreamMessage | null {
  let parsed: unknown = raw;
  if (typeof raw === "string") {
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
    if (!Array.isArray(parsed.deltas)) {
      return null;
    }
    const deltas: Delta[] = [];
    for (const item of parsed.deltas) {
      if (!isValidDelta(item)) {
        return null;
      }
      deltas.push(item);
    }
    return { type: "deltas", deltas };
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
    case "entity_upsert": {
      if (!isRecord(delta.entity)) return null;
      const key =
        typeof delta.entity.uid === "string" && delta.entity.uid !== ""
          ? delta.entity.uid
          : delta.id;
      if (!key) return null;
      return { target: "entities", op: "set", key, value: delta.entity as unknown as Entity };
    }
    case "entity_remove": {
      const key = delta.id || delta.entity?.uid || "";
      if (!key) return null;
      return { target: "entities", op: "delete", key };
    }
    case "edge_upsert": {
      if (!isRecord(delta.edge)) return null;
      const key =
        typeof delta.edge.id === "string" && delta.edge.id !== ""
          ? delta.edge.id
          : delta.id;
      if (!key) return null;
      return { target: "edges", op: "set", key, value: delta.edge as unknown as Edge };
    }
    case "edge_remove": {
      const key = delta.id || delta.edge?.id || "";
      if (!key) return null;
      return { target: "edges", op: "delete", key };
    }
    case "flow_upsert": {
      if (!isRecord(delta.flow)) return null;
      const key =
        typeof delta.flow.key === "string" && delta.flow.key !== ""
          ? delta.flow.key
          : delta.id;
      if (!key) return null;
      return { target: "flows", op: "set", key, value: delta.flow as unknown as Aggregate };
    }
    case "flow_remove": {
      const key = delta.id || delta.flow?.key || "";
      if (!key) return null;
      return { target: "flows", op: "delete", key };
    }
    case "agent_upsert": {
      if (!isRecord(delta.agent)) return null;
      const key =
        typeof delta.agent.id === "string" && delta.agent.id !== ""
          ? delta.agent.id
          : delta.id;
      if (!key) return null;
      return { target: "agents", op: "set", key, value: delta.agent as unknown as Agent };
    }
    case "agent_remove": {
      const key = delta.id || delta.agent?.id || "";
      if (!key) return null;
      return { target: "agents", op: "delete", key };
    }
    case "lifecycle":
      return { target: "none" };
    default:
      return null;
  }
}

/**
 * Normalized in-memory cluster state store backed by Maps for O(1) upserts and deletes.
 * Applies delta batches atomically in sequence order and detects duplicates, gaps, and epoch resets.
 */
export class ClusterStore {
  private baseline = 0;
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
        baseline: this.baseline,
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

  replaceSnapshot(raw: unknown): boolean {
    const snap = normalizeSnapshot(raw);
    if (!snap) {
      return false;
    }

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

    this.baseline++;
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
    return this.replaceSnapshot(snap);
  }

  applyDeltas(rawDeltas: unknown[]): ApplyDeltasResult {
    if (!this.hasSnapshot) {
      return {
        applied: 0,
        skipped: 0,
        resyncNeeded: true,
        reason: "no_snapshot",
      };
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

      staged.push(mutation);
      expectedSeq = delta.sequence;
    }

    if (staged.length === 0) {
      return { applied: 0, skipped, resyncNeeded: false };
    }

    for (const m of staged) {
      this.commitMutation(m);
    }

    this.sequence = expectedSeq;
    this.cachedSnapshot = null;

    return {
      applied: staged.length,
      skipped,
      resyncNeeded: false,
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
  const url = new URL(`${wsProtocol}//${parsed.host}/api/v1/stream`);

  if (cursor && cursor.epoch !== "") {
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
    return "/api/v1/topology";
  }

  const parsed = new URL(origin);
  return `${parsed.origin}/api/v1/topology`;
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
  private readonly connectTimeoutMs: number;
  private readonly offlineThreshold: number;
  private readonly randomFn: () => number;

  private ws: WebSocketLike | null = null;
  private connectTimer: ReturnType<typeof setTimeout> | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private restTimer: ReturnType<typeof setInterval> | null = null;
  private restAbortController: AbortController | null = null;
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
    this.connectTimeoutMs = options.connectTimeoutMs ?? DEFAULT_CONNECT_TIMEOUT_MS;
    this.offlineThreshold = options.offlineThreshold ?? DEFAULT_OFFLINE_THRESHOLD;
    this.randomFn = options.randomFn ?? Math.random;
  }

  getState(): ClusterState {
    return {
      snapshot: this.store.getSnapshot(),
      status: this.status,
      error: this.error,
    };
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
      if (hasResumeCursor) {
        this.clearConnectTimer();
        this.forceFreshSnapshot = false;
      }
      this.reconnectAttempts = 0;
      this.stopRestFallback();
      this.status = "live";
      this.error = null;
      this.emit();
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
    const msg = parseStreamMessage(raw);
    if (!msg) {
      this.error = "Received malformed stream message";
      this.emit();
      return;
    }

    if (msg.type === "snapshot") {
      if (this.store.replaceSnapshot(msg.snapshot)) {
        this.clearConnectTimer();
        this.forceFreshSnapshot = false;
        this.error = null;
        this.emit();
      }
      return;
    }

    const result = this.store.applyDeltas(msg.deltas);
    if (result.resyncNeeded) {
      this.forceFreshSnapshot = true;
      this.error = `Stream resync required (${result.reason ?? "unknown"})`;
      this.status = "reconnecting";
      this.emit();
      this.teardownSocket();
      this.connect();
      return;
    }

    if (result.applied > 0) {
      this.error = null;
      this.emit();
    }
  }

  private handleDisconnect(reason: string): void {
    if (this.disposed) {
      return;
    }
    this.clearConnectTimer();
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
    const delayMs = exp + jitter;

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
    if (this.restAbortController) {
      this.restAbortController.abort();
      this.restAbortController = null;
    }
  }

  private isLive(): boolean {
    return this.status === "live";
  }

  private async pollRestTopology(): Promise<void> {
    if (this.disposed || !this.fetchFn || this.isLive()) {
      return;
    }
    if (this.restAbortController) {
      this.restAbortController.abort();
    }
    const controller = new AbortController();
    this.restAbortController = controller;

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
        this.emit();
      }
    } catch {
      // Ignore abort or transient network errors during REST fallback.
    } finally {
      if (this.restAbortController === controller) {
        this.restAbortController = null;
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
