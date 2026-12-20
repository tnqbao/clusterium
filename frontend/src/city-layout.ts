import { assetForStyle, type AssetStyle } from "./asset-style";
import manifest from "../../backend/assets/manifest.json";
import type { Aggregate, Edge, Entity } from './live';

export const MAX_VISIBLE_MODELS = 120;
export const MAX_VISIBLE_LINES = 180;
const MAX_VIRTUAL_SERVICES = 12;

// Model IDs come from the same registry used by the Core classifier.
export const ALLOWLISTED_ASSET_IDS: ReadonlySet<string> = new Set(
  manifest.map((asset) => asset.id).filter((id) => /^[a-z0-9-]+$/.test(id)),
);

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

const MIN_ISLAND_PITCH = 48;
const ISLAND_CLEARANCE = 16;

export class LayoutMemory {
  mode: GroupMode | null = null;
  readonly islandCoords = new Map<
    string,
    { gx: number; gz: number; seed: number; offsetX?: number; offsetZ?: number }
  >();
  readonly islandPlots = new Map<string, Map<string, number>>();
  gridStepX = MIN_ISLAND_PITCH;
  gridStepZ = MIN_ISLAND_PITCH;

  resetIfModeChanged(mode: GroupMode): boolean {
    if (this.mode === mode) return false;
    this.mode = mode;
    this.islandCoords.clear();
    this.islandPlots.clear();
    this.gridStepX = MIN_ISLAND_PITCH;
    this.gridStepZ = MIN_ISLAND_PITCH;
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
  'rollout',
]);

export function normalizeKind(entity: Entity): string {
  return (entity.resource_kind || entity.kind || '').trim().toLowerCase();
}

/** Current evidence only: restarts, an unready probe or a previous exit are not a crash. */
export function podAlert(entity: Entity): 'crash' | 'pending' | undefined {
  if (normalizeKind(entity) !== 'pod' || entity.terminating || entity.phase === 'Succeeded') return;
  if (entity.pod_failure || entity.phase === 'Failed' || entity.phase === 'CrashLoopBackOff') return 'crash';
  if (entity.phase === 'Pending') return 'pending';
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
  if (k === 'deployment' || k === 'statefulset' || k === 'daemonset' || k === 'job' || k === 'cronjob' || k === 'workload' || k === 'rollout') {
    return 2;
  }
  if (k === 'ingress' || k === 'service') return 3;
  if (k === 'pod') {
    // Keep alerts inside the model cap, without displacing the user's selection.
    const alert = podAlert(entity);
    return alert === 'crash' ? 4 : alert === 'pending' ? 5 : 6;
  }
  if (k === 'replicaset' || k === 'replicationcontroller') return 7;
  return 8;
}

const visualVariants = new Map([
  ['application', 'application-urban-small'],
  ['ingress-controller', 'ingress-dispatch-center'],
  ['object-storage', 'object-storage-animated'],
  ['control-plane', 'control-plane-civic'],
]);

/** Keep node infrastructure separate from the workload/namespace filter. */
export function scopeCityEntities(
  matching: readonly Entity[],
  inventory: readonly Entity[],
  namespace: string,
  searchActive = false,
): Entity[] {
  const workloads = matching.filter((entity) => {
    const kind = normalizeKind(entity);
    return kind !== 'node' && (!namespace || (kind === 'pod' && entity.namespace === namespace));
  });
  const occupiedNodes = new Set(workloads.flatMap((entity) => {
    const name = physicalNodeName(entity);
    return name ? [name] : [];
  }));
  const matchingNodes = new Set(matching.filter((entity) => normalizeKind(entity) === 'node').map((entity) => entity.uid));
  const nodes = inventory.filter((entity) =>
    normalizeKind(entity) === 'node' &&
    (occupiedNodes.has(entity.name) || (!namespace && (!searchActive || matchingNodes.has(entity.uid)))));
  return [...workloads, ...nodes];
}

export type ComponentHint = { name: string; evidence: 'role' | 'observed-pod' | 'unverified' };

/** These are annotations, never synthetic Pods or live health. */
export function nodeComponentHints(node: Entity, systemPods: readonly Entity[]): ComponentHint[] {
  if (normalizeKind(node) !== 'node') return [];
  const seen = (name: string) => systemPods.some((entity) =>
    normalizeKind(entity) === 'pod' && entity.namespace === 'kube-system' && entity.node_name === node.name &&
    (entity.name === name || (name === 'kube-proxy' ? entity.name.startsWith('kube-proxy-') : entity.name === `etcd-${node.name}`)));
  const hints: ComponentHint[] = [
    { name: 'kubelet', evidence: 'role' },
    { name: 'kube-proxy', evidence: seen('kube-proxy') ? 'observed-pod' : 'unverified' },
  ];
  if (isControlPlaneNode(node)) {
    hints.push({ name: 'kube-apiserver', evidence: 'role' });
    hints.push({ name: 'etcd', evidence: seen('etcd') ? 'observed-pod' : 'unverified' });
  }
  return hints;
}

export function isControlPlaneNode(entity: Entity): boolean {
  return normalizeKind(entity) === 'node' && entity.control_plane === true;
}

// Only change generic Pod architecture. These name + namespace pairs provide
// visual landmarks, not inferred runtime identity, health, or network roles.
const systemPodLandmarks: readonly [readonly string[], RegExp, string][] = [
  [['argocd'], /^argocd-application-controller(?:-[a-z0-9]+)*$/, 'application-campus'],
  [['argocd'], /^argocd-applicationset-controller(?:-[a-z0-9]+)*$/, 'application-lowrise'],
  [['argocd'], /^argocd-server(?:-[a-z0-9]+)*$/, 'application-urban-tower'],
  [['argocd'], /^argocd-repo-server(?:-[a-z0-9]+)*$/, 'application-industrial'],
  [['argocd'], /^argocd-dex-server(?:-[a-z0-9]+)*$/, 'application-compact'],
  [['argocd'], /^argocd-(?:notifications-controller|image-updater)(?:-[a-z0-9]+)*$/, 'background-worker'],
  [['keda', 'kube-system'], /^keda-operator-metrics-apiserver(?:-[a-z0-9]+)*$/, 'application-tower'],
  [['keda', 'kube-system'], /^keda-admission-webhooks(?:-[a-z0-9]+)*$/, 'application-compact'],
  [['keda', 'kube-system'], /^keda-operator(?:-[a-z0-9]+)*$/, 'background-worker'],
  [['karpenter', 'kube-system'], /^karpenter(?:-provider-proxmox)?(?:-[a-z0-9]+)*$/, 'application-campus'],
  [['clusterium'], /^clusterium-agent(?:-[a-z0-9]+)*$/, 'application-compact'],
  [['clusterium'], /^clusterium-private-console(?:-[a-z0-9]+)*$/, 'application-lowrise'],
  [['kube-system'], /^local-path-provisioner(?:-[a-z0-9]+)*$/, 'application-industrial'],
];

function resolveSystemPodLandmark(entity: Entity): string | undefined {
  const namespace = entity.namespace;
  if (!namespace) return;
  return systemPodLandmarks.find(([namespaces, names]) =>
    namespaces.includes(namespace) && names.test(entity.name))?.[2];
}

export function resolveAssetId(entity: Entity): string {
  const k = normalizeKind(entity);
  const candidate = entity.asset?.asset_id?.trim();
  if (candidate && ALLOWLISTED_ASSET_IDS.has(candidate)) {
    const source = entity.asset?.classification_source;
    if (source === 'override' || source === 'asset_hint' || source === 'view_override') return candidate;
    if (candidate === 'application' && k === 'pod') {
      return resolveSystemPodLandmark(entity) ?? visualVariants.get(candidate) ?? candidate;
    }
    return visualVariants.get(candidate) ?? candidate;
  }
  if (!candidate && k === 'pod') return resolveSystemPodLandmark(entity) ?? 'application';
  if (k === 'node') return isControlPlaneNode(entity) ? 'control-plane-dome' : 'application';
  if (k === 'ingress') return 'ingress-dispatch-center';
  if (k === 'service') {
    if (entity.namespace === 'kube-system' && entity.name === 'kube-dns') return 'coredns-directory';
    const st = (entity.service_type || '').toLowerCase();
    if (st === 'loadbalancer') return 'external-lb-terminal';
    if (st === 'externalname') return 'external-system';
    return 'kube-proxy-switchyard';
  }
  if (k === 'job' || k === 'cronjob') return 'background-worker';
  return 'application';
}

const manifestTypes = new Map<string, string>(manifest.flatMap((asset) =>
  asset.component_type ? [[asset.id, asset.component_type]] : [],
));

export function visualComponentType(entity: Entity, baseAsset = resolveAssetId(entity)): string | undefined {
  return entity.asset?.component_type || manifestTypes.get(entity.asset?.asset_id || '') ||
    manifestTypes.get(baseAsset) || (normalizeKind(entity) === 'pod' ? 'unknown' : undefined);
}

export function resolveStyledAssetId(entity: Entity, style: AssetStyle): string {
  const asset = resolveAssetId(entity);
  const source = entity.asset?.classification_source;
  if ((source === "view_override" || source === "asset_hint") && entity.asset?.asset_id.trim() === asset) {
    return asset;
  }

  return assetForStyle(asset, visualComponentType(entity, asset), style);
}

function buildingScale(kindNorm: string, assetId: string): number {
  if (assetId === 'control-plane-dome' || assetId === 'control-plane-civic' || assetId === 'control-plane') {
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

function physicalNodeName(entity: Entity): string | undefined {
  const kind = normalizeKind(entity);
  if (kind === 'node') return entity.name || undefined;
  if (kind === 'pod') return entity.node_name?.trim() || undefined;
}

export function defaultGroupMode(entities: readonly Entity[]): GroupMode {
  return entities.some(physicalNodeName) ? 'node' : 'namespace';
}

function resolveIslandIdentity(
  entity: Entity,
  nodeName: string | undefined,
): { key: string; title: string; subtitle: string } {
  if (nodeName) {
    return { key: `node:${nodeName}`, title: nodeName, subtitle: 'Node Island' };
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

/** Inventory and static topology remain available outside the Pod map. */
export const PRIMARY_RESOURCE_KINDS = [
  ['pod', 'Pods'], ['node', 'Nodes'], ['service', 'Services'], ['ingress', 'Ingresses'],
  ['deployment', 'Deployments'], ['statefulset', 'StatefulSets'], ['daemonset', 'DaemonSets'],
  ['replicaset', 'ReplicaSets'], ['job', 'Jobs'], ['cronjob', 'CronJobs'],
] as const;

export function groupModeForResource(kind: string, preferred: GroupMode): GroupMode {
  return kind === 'pod' ? preferred : kind === 'node' ? 'node' : 'namespace';
}

export function computeResourceMap(
  entities: readonly Entity[],
  selected: string | null,
  mode: GroupMode,
  memory: LayoutMemory,
  kind = 'pod',
  assetStyle: AssetStyle = 'detailed',
): CityLayoutResult {
  return computeCityLayout(
    // Keep unscheduled Pending Pods in inventory, not on a provisional
    // island. Assignment places the foundation without re-fitting the camera.
    entities.filter((entity) => normalizeKind(entity) === kind && isRenderableEntity(entity, null)
      && !(kind === 'pod' && !entity.node_name?.trim() && podAlert(entity) === 'pending')),
    [], selected, groupModeForResource(kind, mode), memory, false, [], assetStyle,
  );
}

export function computeCityLayout(
  entities: readonly Entity[],
  edges: readonly Edge[],
  selected: string | null,
  mode: GroupMode,
  memory: LayoutMemory,
  includeObservedServices = false,
  flowEvidence: readonly Aggregate[] = [],
  assetStyle: AssetStyle = "detailed",
): CityLayoutResult {
  memory.resetIfModeChanged(mode);

  const deduped = new Map<string, Entity>();
  for (const e of entities) {
    const eligibleInMode = mode === 'node' ? physicalNodeName(e) || podAlert(e) : normalizeKind(e) !== 'node';
    if (isRenderableEntity(e, selected) && eligibleInMode) {
      deduped.set(e.uid, e);
    }
  }

  const eligible = [...deduped.values()].sort(
    (a, b) =>
      entityPriority(a, selected) - entityPriority(b, selected) ||
      normalizeKind(a).localeCompare(normalizeKind(b)) ||
      a.name.localeCompare(b.name) ||
      a.uid.localeCompare(b.uid),
  );

  const chosenEntities = eligible.slice(0, MAX_VISIBLE_MODELS);
  let virtualEligible = 0;
  const virtualServices = new Set<string>();
  if (includeObservedServices && mode === 'node') {
    const visiblePods = new Set(chosenEntities.filter((e) => normalizeKind(e) === 'pod').map((e) => e.uid));
    const serviceByUid = new Map(entities.filter((e) => e.uid && normalizeKind(e) === 'service').map((e) => [e.uid, e]));
    const observedTargets = new Map<string, string>();
    const record = (from: string, to: string) => {
      if (visiblePods.has(from) && serviceByUid.has(to) && !observedTargets.has(to)) {
        observedTargets.set(to, from);
      }
    };
    for (const edge of edges) {
      if (edge.type === 'OBSERVED_NETWORK_FLOW' && edge.origin === 'observed') record(edge.from, edge.to);
    }
    // Core can publish the accepted flow before its derived edge. The
    // measured aggregate carries the actual destination UID on its own.
    for (const flow of flowEvidence) {
      if (flow.level === 'pod' && flow.flow.packets > 0) record(flow.from, flow.to);
    }
    virtualEligible = observedTargets.size;
    const protectedSources = new Set<string>();
    const orderedTargets = [...observedTargets];
    if (selected && observedTargets.has(selected)) {
      const selectedIndex = orderedTargets.findIndex(([uid]) => uid === selected);
      orderedTargets.unshift(orderedTargets.splice(selectedIndex, 1)[0]);
    }
    for (const [uid, source] of orderedTargets) {
      if (virtualServices.size >= MAX_VIRTUAL_SERVICES) break;
      if (!visiblePods.has(source)) continue;
      if (chosenEntities.length >= MAX_VISIBLE_MODELS) {
        const removable = chosenEntities.findLastIndex((e) => e.uid !== selected && e.uid !== source
          && visiblePods.has(e.uid) && !protectedSources.has(e.uid));
        if (removable < 0) continue;
        visiblePods.delete(chosenEntities[removable].uid);
        chosenEntities.splice(removable, 1);
      }
      protectedSources.add(source);
      virtualServices.add(uid);
      chosenEntities.push(serviceByUid.get(uid)!);
    }
  }
  const totalEligibleModels = eligible.length + virtualEligible;
  const modelsCapped = chosenEntities.length < totalEligibleModels;

  const grouped = new Map<string, { title: string; subtitle: string; items: Entity[] }>();

  for (const entity of chosenEntities) {
    const node = mode === 'node' ? physicalNodeName(entity) : undefined;
    const info = virtualServices.has(entity.uid)
      ? { key: 'virtual:services', title: 'Observed Services', subtitle: 'Virtual · not a node' }
      : mode === 'node' && !node
        ? { key: 'virtual:unscheduled', title: 'Unscheduled', subtitle: 'No node assigned' }
        : resolveIslandIdentity(entity, node);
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
    neededStepX = Math.max(neededStepX, Math.max(width, maxHalfX * 2) + ISLAND_CLEARANCE);
    neededStepZ = Math.max(neededStepZ, Math.max(depth, maxHalfZ * 2) + ISLAND_CLEARANCE);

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
      const assetId = resolveStyledAssetId(entry.entity, assetStyle);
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
