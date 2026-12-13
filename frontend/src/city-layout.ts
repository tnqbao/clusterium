import type { Edge, Entity } from './live';

export const MAX_VISIBLE_MODELS = 120;
export const MAX_VISIBLE_LINES = 180;

// Exact 59 allowlisted GLB asset IDs from assets/manifest.json.
export const ALLOWLISTED_ASSET_IDS: ReadonlySet<string> = new Set([
  'application',
  'database',
  'message-broker',
  'control-plane',
  'ingress-controller',
  'redis',
  'vehicle-box',
  'vehicle-semi',
  'vehicle-van',
  'vehicle-pickup',
  'vehicle-car',
  'vehicle-flat',
  'island-1',
  'island-2',
  'island-3',
  'island-4',
  'tree',
  'street-lamp',
  'road-marking',
  'crosswalk-marking',
  'curb',
  'shipping-container',
  'cargo-ship',
  'port-equipment',
  'object-storage',
  'search-engine',
  'background-worker',
  'external-system',
  'application-compact',
  'application-tower',
  'application-lowrise',
  'application-campus',
  'control-plane-civic',
  'kube-apiserver',
  'kube-scheduler',
  'kube-controller-manager',
  'etcd',
  'kubelet',
  'kube-proxy',
  'cargo-ship-v2',
  'port-quay-v2',
  'kubelet-depot',
  'kube-proxy-switchyard',
  'kube-scheduler-planning',
  'kube-controller-operations',
  'etcd-vault',
  'external-lb-terminal',
  'control-plane-dome',
  'application-urban-small',
  'application-urban-tower',
  'application-industrial',
  'harbor-logistics-warehouse',
  'harbor-container-yard',
  'ingress-dispatch-center',
  'kube-proxy-utility',
  'container-runtime-workshop',
  'coredns-directory',
  'object-storage-animated',
  'container-runtime-animated',
]);

// Non-building prop IDs in the manifest; if an entity explicitly requests one we still honor it,
// otherwise fallbacks always choose architectural building models.
export type GroupMode = 'node' | 'namespace';
export type LinkTier = 'observed' | 'inferred' | 'declared';

export interface BuildingPlacement {
  uid: string;
  entity: Entity;
  kindNorm: string;
  assetId: string;
  scale: number;
  islandKey: string;
  plotIndex: number;
  x: number;
  z: number;
  localX: number;
  localZ: number;
  streetZ: number;
}

export interface StreetSpec {
  z: number;
  xMin: number;
  xMax: number;
}

export interface IslandLayout {
  key: string;
  title: string;
  subtitle: string;
  cx: number;
  cz: number;
  xMin: number;
  xMax: number;
  zMin: number;
  zMax: number;
  seed: number;
  streets: StreetSpec[];
  hasCrossAvenue: boolean;
  avenueX: number;
  buildings: BuildingPlacement[];
}

export interface VisibleLink {
  id: string;
  edge: Edge;
  tier: LinkTier;
  fromUid: string;
  toUid: string;
  lateralOffset: number;
  highlighted: boolean;
}

export interface CityLayoutResult {
  islands: IslandLayout[];
  buildings: BuildingPlacement[];
  buildingByUid: Map<string, BuildingPlacement>;
  links: VisibleLink[];
  totalEligibleModels: number;
  totalEligibleLines: number;
  modelsCapped: boolean;
  linesCapped: boolean;
  tierCounts: Record<LinkTier, number>;
  bounds: { west: number; east: number; north: number; south: number };
}

export class LayoutMemory {
  mode: GroupMode | null = null;
  readonly islandCoords = new Map<
    string,
    { gx: number; gz: number; seed: number; offsetX?: number; offsetZ?: number }
  >();
  readonly islandPlots = new Map<string, Map<string, number>>();
  gridStepX = 96;
  gridStepZ = 84;

  resetIfModeChanged(mode: GroupMode): boolean {
    if (this.mode === mode) return false;
    this.mode = mode;
    this.islandCoords.clear();
    this.islandPlots.clear();
    this.gridStepX = 96;
    this.gridStepZ = 84;
    return true;
  }
}

const WORKLOAD_KINDS = new Set([
  'deployment',
  'statefulset',
  'daemonset',
  'job',
  'cronjob',
  'workload',
  'replicaset',
  'replicationcontroller',
]);

export function normalizeKind(entity: Entity): string {
  return (entity.resource_kind || entity.kind || '').trim().toLowerCase();
}

export function isRenderableEntity(entity: Entity, selected: string | null): boolean {
  if (!entity.uid) return false;
  if (selected && entity.uid === selected) return true;
  const k = normalizeKind(entity);
  if (k === 'namespace' || k === 'endpointslice') return false;
  return (
    k === 'node' ||
    k === 'pod' ||
    k === 'service' ||
    k === 'ingress' ||
    WORKLOAD_KINDS.has(k) ||
    Boolean(entity.asset?.asset_id)
  );
}

function entityPriority(entity: Entity, selected: string | null): number {
  if (selected && entity.uid === selected) return 0;
  const k = normalizeKind(entity);
  if (k === 'node') return 1;
  if (k === 'deployment' || k === 'statefulset' || k === 'daemonset' || k === 'job' || k === 'cronjob' || k === 'workload') {
    return 2;
  }
  if (k === 'ingress' || k === 'service') return 3;
  if (k === 'pod') return 4;
  if (k === 'replicaset' || k === 'replicationcontroller') return 5;
  return 6;
}

// One visual family per semantic type, independent of UID and replica order.
const demoModels = new Map([
  ['application', 'application-urban-small'],
  ['ingress-controller', 'ingress-dispatch-center'],
  ['object-storage', 'object-storage-animated'],
  ['control-plane', 'control-plane-civic'],
]);

export function resolveAssetId(entity: Entity): string {
  const candidate = entity.asset?.asset_id?.trim();
  if (candidate && ALLOWLISTED_ASSET_IDS.has(candidate)) {
    const source = entity.asset?.classification_source;
    if (source === 'override' || source === 'asset_hint') return candidate;
    return demoModels.get(candidate) ?? candidate;
  }
  const k = normalizeKind(entity);
  const name = entity.name.toLowerCase();
  if (k === 'node') {
    return (entity.control_plane ?? (name.includes('control-plane') || name.includes('master')))
      ? 'control-plane-dome'
      : 'kubelet-depot';
  }
  if (k === 'ingress') return 'ingress-dispatch-center';
  if (k === 'service') {
    const st = (entity.service_type || '').toLowerCase();
    if (st === 'loadbalancer') return 'external-lb-terminal';
    if (st === 'externalname') return 'external-system';
    return 'kube-proxy-switchyard';
  }
  if (k === 'job' || k === 'cronjob') return 'background-worker';
  return 'application';
}

function buildingScale(kindNorm: string, assetId: string): number {
  if (assetId === 'control-plane-dome') return 0.86;
  if (assetId === 'control-plane-civic' || assetId === 'control-plane') {
    return 0.72;
  }
  if (kindNorm === 'node') return 0.88;
  if (kindNorm === 'pod') return 0.78;
  if (kindNorm === 'service' || kindNorm === 'ingress') return 0.82;
  return 0.88;
}

export function classifyEdgeOrigin(edge: Edge): LinkTier {
  const origin = (edge.origin || '').trim().toLowerCase();
  if (origin === 'observed' || origin === 'ebpf') return 'observed';
  if (origin === 'inferred' || origin === 'derived') return 'inferred';
  return 'declared';
}

function edgePriority(edge: Edge, tier: LinkTier, selected: string | null): number {
  const incident = Boolean(selected && (edge.from === selected || edge.to === selected));
  if (incident && tier === 'observed') return 0;
  if (incident && tier === 'inferred') return 1;
  if (incident) return 2;
  if (tier === 'observed') return 3;
  if (tier === 'inferred') return 4;
  const t = (edge.type || '').toUpperCase();
  if (t === 'ROUTES_TO' || t === 'SELECTS' || t === 'EXPOSED_VIA') return 5;
  if (t === 'OWNED_BY' || t === 'HAS_ENDPOINT') return 6;
  return 7;
}

function deterministicHash(text: string): number {
  let h = 2166136261;
  for (let i = 0; i < text.length; i++) {
    h ^= text.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return (h >>> 0) % 997;
}

function spiralCoord(index: number): { gx: number; gz: number } {
  if (index === 0) return { gx: 0, gz: 0 };
  let x = 0;
  let z = 0;
  let dx = 1;
  let dz = 0;
  let segLen = 1;
  let segPassed = 0;
  let turns = 0;
  for (let k = 0; k < index; k++) {
    x += dx;
    z += dz;
    segPassed++;
    if (segPassed === segLen) {
      segPassed = 0;
      const ndx = -dz;
      const ndz = dx;
      dx = ndx;
      dz = ndz;
      turns++;
      if (turns % 2 === 0) segLen++;
    }
  }
  return { gx: x, gz: z };
}

export function defaultGroupMode(entities: readonly Entity[]): GroupMode {
  for (const e of entities) {
    if (normalizeKind(e) === 'node' || e.node_name) return 'node';
  }
  return 'namespace';
}

function buildPrimaryNodeByOwner(entities: readonly Entity[]): Map<string, string> {
  const byUid = new Map<string, Entity>();
  for (const e of entities) byUid.set(e.uid, e);

  const nodeCountsByOwner = new Map<string, Map<string, number>>();
  const record = (ownerUid: string, nodeName: string) => {
    let counts = nodeCountsByOwner.get(ownerUid);
    if (!counts) {
      counts = new Map<string, number>();
      nodeCountsByOwner.set(ownerUid, counts);
    }
    counts.set(nodeName, (counts.get(nodeName) || 0) + 1);
  };

  for (const e of entities) {
    if (!e.node_name) continue;
    let curOwner = e.owner_uid;
    let hops = 0;
    while (curOwner && hops < 4) {
      record(curOwner, e.node_name);
      const parent = byUid.get(curOwner);
      if (!parent || parent.owner_uid === curOwner) break;
      curOwner = parent.owner_uid;
      hops++;
    }
  }

  for (const e of entities) {
    if (!e.endpoints?.length) continue;
    for (const ep of e.endpoints) {
      const node = ep.node_name || (ep.target_uid ? byUid.get(ep.target_uid)?.node_name : undefined);
      if (node) record(e.uid, node);
    }
  }

  const result = new Map<string, string>();
  for (const [uid, counts] of nodeCountsByOwner) {
    const best = [...counts.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))[0];
    if (best) result.set(uid, best[0]);
  }
  return result;
}

function resolveIslandIdentity(
  entity: Entity,
  mode: GroupMode,
  primaryNodeByUid: Map<string, string>,
): { key: string; title: string; subtitle: string } {
  const k = normalizeKind(entity);
  if (mode === 'node') {
    // A virtual Service IP has no physical node. Never guess the selected backend.
    if (k === 'service') return { key: 'virtual:services', title: 'Services', subtitle: 'Virtual endpoints' };
    if (k === 'node') {
      return { key: `node:${entity.name}`, title: entity.name, subtitle: 'Node Island' };
    }
    const nodeName = entity.node_name || primaryNodeByUid.get(entity.uid);
    if (nodeName) {
      return { key: `node:${nodeName}`, title: nodeName, subtitle: 'Node Island' };
    }
    const ns = entity.namespace || 'cluster';
    return { key: `ns:${ns}`, title: ns, subtitle: entity.namespace ? 'Namespace District' : 'Cluster District' };
  }

  if (entity.namespace) {
    return { key: `ns:${entity.namespace}`, title: entity.namespace, subtitle: 'Namespace Island' };
  }
  return { key: 'cluster:nodes', title: 'cluster-nodes', subtitle: 'Cluster Nodes' };
}

function slotCoordinates(plotIndex: number): { localX: number; localZ: number; streetZ: number; col: number; block: number } {
  const block = Math.floor(plotIndex / 8);
  const inBlock = plotIndex % 8;
  const col = Math.floor(inBlock / 2);
  const side = inBlock % 2 === 0 ? -1 : 1;
  const streetZ = block * 25;
  const localX = col * 13.5;
  const localZ = streetZ + side * 7.6;
  return { localX, localZ, streetZ, col, block };
}

export function computeCityLayout(
  entities: readonly Entity[],
  edges: readonly Edge[],
  selected: string | null,
  mode: GroupMode,
  memory: LayoutMemory,
): CityLayoutResult {
  memory.resetIfModeChanged(mode);

  const deduped = new Map<string, Entity>();
  for (const e of entities) {
    if (isRenderableEntity(e, selected)) deduped.set(e.uid, e);
  }

  const eligible = [...deduped.values()].sort(
    (a, b) =>
      entityPriority(a, selected) - entityPriority(b, selected) ||
      normalizeKind(a).localeCompare(normalizeKind(b)) ||
      a.name.localeCompare(b.name) ||
      a.uid.localeCompare(b.uid),
  );

  const totalEligibleModels = eligible.length;
  const modelsCapped = totalEligibleModels > MAX_VISIBLE_MODELS;
  const chosenEntities = modelsCapped ? eligible.slice(0, MAX_VISIBLE_MODELS) : eligible;

  const primaryNodeByUid = buildPrimaryNodeByOwner(entities);
  const grouped = new Map<string, { title: string; subtitle: string; items: Entity[] }>();

  for (const entity of chosenEntities) {
    const info = resolveIslandIdentity(entity, mode, primaryNodeByUid);
    let bucket = grouped.get(info.key);
    if (!bucket) {
      bucket = { title: info.title, subtitle: info.subtitle, items: [] };
      grouped.set(info.key, bucket);
    }
    bucket.items.push(entity);
  }

  const islandKeys = [...grouped.keys()].sort((a, b) => a.localeCompare(b));

  // Prune absent islands before allocating slots so removed islands do not leak memory or push new islands outward.
  for (const oldKey of [...memory.islandCoords.keys()]) {
    if (!grouped.has(oldKey)) memory.islandCoords.delete(oldKey);
  }
  for (const oldKey of [...memory.islandPlots.keys()]) {
    if (!grouped.has(oldKey)) memory.islandPlots.delete(oldKey);
  }

  // Assign stable spiral grid cells to any newly discovered islands.
  const usedCells = new Set<string>();
  for (const coord of memory.islandCoords.values()) {
    usedCells.add(`${coord.gx},${coord.gz}`);
  }
  let spiralIdx = 0;
  for (const key of islandKeys) {
    if (!memory.islandCoords.has(key)) {
      while (true) {
        const c = spiralCoord(spiralIdx++);
        const cellKey = `${c.gx},${c.gz}`;
        if (!usedCells.has(cellKey)) {
          usedCells.add(cellKey);
          memory.islandCoords.set(key, { gx: c.gx, gz: c.gz, seed: deterministicHash(key) });
          break;
        }
      }
    }
  }

  // First compute plot assignments per island so grid pitch monotonically accommodates larger islands.
  const rawIslands: Array<{
    key: string;
    title: string;
    subtitle: string;
    gx: number;
    gz: number;
    seed: number;
    localMinX: number;
    localMaxX: number;
    localMinZ: number;
    localMaxZ: number;
    centerOffsetX: number;
    centerOffsetZ: number;
    streets: StreetSpec[];
    hasCrossAvenue: boolean;
    avenueX: number;
    entries: Array<{ entity: Entity; plotIndex: number; localX: number; localZ: number; streetZ: number }>;
  }> = [];

  let neededStepX = memory.gridStepX;
  let neededStepZ = memory.gridStepZ;

  for (const key of islandKeys) {
    const bucket = grouped.get(key)!;
    const coord = memory.islandCoords.get(key)!;
    let plotMap = memory.islandPlots.get(key);
    if (!plotMap) {
      plotMap = new Map<string, number>();
      memory.islandPlots.set(key, plotMap);
    }

    const activeUids = new Set(bucket.items.map((e) => e.uid));
    for (const oldUid of [...plotMap.keys()]) {
      if (!activeUids.has(oldUid)) plotMap.delete(oldUid);
    }

    const usedPlots = new Set<number>(plotMap.values());
    const sortedItems = [...bucket.items].sort(
      (a, b) =>
        entityPriority(a, null) - entityPriority(b, null) ||
        a.name.localeCompare(b.name) ||
        a.uid.localeCompare(b.uid),
    );

    let nextPlot = 0;
    for (const item of sortedItems) {
      if (!plotMap.has(item.uid)) {
        while (usedPlots.has(nextPlot)) nextPlot++;
        plotMap.set(item.uid, nextPlot);
        usedPlots.add(nextPlot);
      }
    }

    const entries = sortedItems.map((entity) => {
      const plotIndex = plotMap!.get(entity.uid)!;
      const sc = slotCoordinates(plotIndex);
      return { entity, plotIndex, localX: sc.localX, localZ: sc.localZ, streetZ: sc.streetZ };
    });

    const xs = entries.map((e) => e.localX);
    const zs = entries.map((e) => e.localZ);
    const streetMap = new Map<number, { minX: number; maxX: number }>();
    for (const e of entries) {
      const cur = streetMap.get(e.streetZ);
      if (!cur) streetMap.set(e.streetZ, { minX: e.localX, maxX: e.localX });
      else {
        cur.minX = Math.min(cur.minX, e.localX);
        cur.maxX = Math.max(cur.maxX, e.localX);
      }
    }

    const hasCrossAvenue = streetMap.size > 1;
    const avenueX = -8.2;
    const streets: StreetSpec[] = [...streetMap.entries()]
      .sort((a, b) => a[0] - b[0])
      .map(([z, span]) => ({
        z,
        xMin: hasCrossAvenue ? avenueX : span.minX - 5.2,
        xMax: span.maxX + 5.2,
      }));

    const localMinX = Math.min(...xs, ...(hasCrossAvenue ? [avenueX - 2] : [])) - 9.2;
    const localMaxX = Math.max(...xs) + 9.2;
    const localMinZ = Math.min(...zs, ...streets.map((s) => s.z - 3)) - 8.6;
    const localMaxZ = Math.max(...zs, ...streets.map((s) => s.z + 3)) + 8.6;

    const width = localMaxX - localMinX;
    const depth = localMaxZ - localMinZ;
    const centerOffsetX = coord.offsetX ?? (localMinX + localMaxX) / 2;
    const centerOffsetZ = coord.offsetZ ?? (localMinZ + localMaxZ) / 2;
    coord.offsetX = centerOffsetX;
    coord.offsetZ = centerOffsetZ;

    const maxHalfX = Math.max(Math.abs(localMinX - centerOffsetX), Math.abs(localMaxX - centerOffsetX));
    const maxHalfZ = Math.max(Math.abs(localMinZ - centerOffsetZ), Math.abs(localMaxZ - centerOffsetZ));
    neededStepX = Math.max(neededStepX, Math.max(width, maxHalfX * 2) + 22);
    neededStepZ = Math.max(neededStepZ, Math.max(depth, maxHalfZ * 2) + 22);

    rawIslands.push({
      key,
      title: bucket.title,
      subtitle: bucket.subtitle,
      gx: coord.gx,
      gz: coord.gz,
      seed: coord.seed,
      localMinX,
      localMaxX,
      localMinZ,
      localMaxZ,
      centerOffsetX,
      centerOffsetZ,
      streets,
      hasCrossAvenue,
      avenueX,
      entries,
    });
  }

  memory.gridStepX = neededStepX;
  memory.gridStepZ = neededStepZ;

  const islands: IslandLayout[] = [];
  const buildings: BuildingPlacement[] = [];
  const buildingByUid = new Map<string, BuildingPlacement>();

  let west = Infinity;
  let east = -Infinity;
  let north = Infinity;
  let south = -Infinity;

  for (const raw of rawIslands) {
    const anchorX = raw.gx * memory.gridStepX - raw.centerOffsetX;
    const anchorZ = raw.gz * memory.gridStepZ - raw.centerOffsetZ;

    const xMin = anchorX + raw.localMinX;
    const xMax = anchorX + raw.localMaxX;
    const zMin = anchorZ + raw.localMinZ;
    const zMax = anchorZ + raw.localMaxZ;
    const cx = (xMin + xMax) / 2;
    const cz = (zMin + zMax) / 2;

    west = Math.min(west, xMin);
    east = Math.max(east, xMax);
    north = Math.min(north, zMin);
    south = Math.max(south, zMax);

    const islandBuildings: BuildingPlacement[] = [];
    for (const entry of raw.entries) {
      const kindNorm = normalizeKind(entry.entity);
      const assetId = resolveAssetId(entry.entity);
      const placement: BuildingPlacement = {
        uid: entry.entity.uid,
        entity: entry.entity,
        kindNorm,
        assetId,
        scale: buildingScale(kindNorm, assetId),
        islandKey: raw.key,
        plotIndex: entry.plotIndex,
        x: anchorX + entry.localX,
        z: anchorZ + entry.localZ,
        localX: entry.localX,
        localZ: entry.localZ,
        streetZ: anchorZ + entry.streetZ,
      };
      islandBuildings.push(placement);
      buildings.push(placement);
      buildingByUid.set(placement.uid, placement);
    }

    islands.push({
      key: raw.key,
      title: raw.title,
      subtitle: raw.subtitle,
      cx,
      cz,
      xMin,
      xMax,
      zMin,
      zMax,
      seed: raw.seed,
      streets: raw.streets.map((s) => ({
        z: anchorZ + s.z,
        xMin: anchorX + s.xMin,
        xMax: anchorX + s.xMax,
      })),
      hasCrossAvenue: raw.hasCrossAvenue,
      avenueX: anchorX + raw.avenueX,
      buildings: islandBuildings,
    });
  }

  if (!Number.isFinite(west)) {
    west = -40;
    east = 40;
    north = -35;
    south = 35;
  }

  // Filter and rank edges strictly between currently visible buildings.
  const seenEdgeIds = new Set<string>();
  const candidateEdges: Array<{ edge: Edge; tier: LinkTier; prio: number }> = [];
  for (const edge of edges) {
    if (!edge.from || !edge.to || edge.from === edge.to) continue;
    if (!buildingByUid.has(edge.from) || !buildingByUid.has(edge.to)) continue;
    const dedupeKey = edge.id || `${edge.from}->${edge.to}:${edge.type}:${edge.origin}`;
    if (seenEdgeIds.has(dedupeKey)) continue;
    seenEdgeIds.add(dedupeKey);
    const tier = classifyEdgeOrigin(edge);
    candidateEdges.push({ edge, tier, prio: edgePriority(edge, tier, selected) });
  }

  candidateEdges.sort(
    (a, b) =>
      a.prio - b.prio ||
      (b.edge.confidence || 0) - (a.edge.confidence || 0) ||
      (a.edge.id || '').localeCompare(b.edge.id || ''),
  );

  const totalEligibleLines = candidateEdges.length;
  const linesCapped = totalEligibleLines > MAX_VISIBLE_LINES;
  const chosenEdges = linesCapped ? candidateEdges.slice(0, MAX_VISIBLE_LINES) : candidateEdges;

  const pairCounts = new Map<string, number>();
  const tierCounts: Record<LinkTier, number> = { observed: 0, inferred: 0, declared: 0 };
  const links: VisibleLink[] = [];

  for (const { edge, tier } of chosenEdges) {
    tierCounts[tier]++;
    const pairKey = edge.from < edge.to ? `${edge.from}|${edge.to}` : `${edge.to}|${edge.from}`;
    const idx = pairCounts.get(pairKey) || 0;
    pairCounts.set(pairKey, idx + 1);
    const sign = idx % 2 === 0 ? 1 : -1;
    const mag = Math.ceil(idx / 2) * 1.65;
    const flip = edge.from < edge.to ? 1 : -1;
    links.push({
      id: edge.id || `${edge.from}->${edge.to}:${idx}`,
      edge,
      tier,
      fromUid: edge.from,
      toUid: edge.to,
      lateralOffset: idx === 0 ? 0 : sign * mag * flip,
      highlighted: Boolean(selected && (edge.from === selected || edge.to === selected)),
    });
  }

  return {
    islands,
    buildings,
    buildingByUid,
    links,
    totalEligibleModels,
    totalEligibleLines,
    modelsCapped,
    linesCapped,
    tierCounts,
    bounds: { west, east, north, south },
  };
}

// Placement comes only from the Pod spec. Owners and virtual services
// can span several nodes and belong in the namespace view.
export function nodeOverview(entities: readonly Entity[]): Entity[] {
  return entities.filter(e => e.kind === 'Node' || (e.kind === 'Pod' && !!e.node_name));
}
