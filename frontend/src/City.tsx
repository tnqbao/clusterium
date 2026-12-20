'use client';

import { publicPath } from "./public-path";

import { AVENUE_HALF_WIDTH, STREET_HALF_WIDTH, streetSurfaces } from './city-streets';

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import * as THREE from 'three';
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js';
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js';
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js';
import type { Entity, FlowActivity } from './live';
import { PodMotion, showsWaitingRoofLamp } from './pod-motion';
import { ObservedTrips } from './ObservedTrips';
import { movingPart } from './city-motion';
import {
  ALLOWLISTED_ASSET_IDS,
  MAX_VISIBLE_MODELS,
  computeResourceMap,
  groupModeForResource,
  nodeComponentHints,
  podAlert,
  isControlPlaneNode,
  LayoutMemory,
  type BuildingPlacement,
  type CityLayoutResult,
  type GroupMode,
  type IslandLayout,
} from './city-layout';

import { fetchModelBytes } from "./asset-load";
import { AssetLoadQueue, type AssetStyle } from "./asset-style";
import { mapText, type MapLanguage } from './map-copy';
import { mapControlText } from './i18n/map-controls';

export interface CityProps {
  entities: readonly Entity[];
  selected: string | null;
  onSelect: (uid: string) => void;
  filterKey?: string;
  preferredMode: GroupMode;
  resourceKind?: string;
  systemPods?: readonly Entity[];
  observations?: readonly FlowActivity[];
  podStarts?: readonly string[];
  podEnds?: readonly string[];
  displayScope?: object;
  telemetryLive?: boolean;
  showTraffic?: boolean;
  language?: MapLanguage;
  baseline?: number;
  assetStyle?: AssetStyle;
}

const GROUND_Y = 1.615;
const ROAD_Y = 1.72;
const MAX_TREES = 180;
const MAX_LAMPS = 64;
const MAX_ROAD_DASHES = 1536;
const MAX_PAINTED_MATERIALS = 128;

const TEXTURE_KEYS = [
  'map',
  'normalMap',
  'roughnessMap',
  'metalnessMap',
  'aoMap',
  'emissiveMap',
  'alphaMap',
  'envMap',
  'lightMap',
  'bumpMap',
] as const;

function disposeMaterial(mat: THREE.Material, disposedTextures: Set<THREE.Texture>): void {
  const rec = mat as unknown as Record<string, unknown>;
  for (const key of TEXTURE_KEYS) {
    const tex = rec[key];
    if (tex instanceof THREE.Texture && !disposedTextures.has(tex)) {
      disposedTextures.add(tex);
      tex.dispose();
    }
  }
  mat.dispose();
}

function disposeObjectTree(
  root: THREE.Object3D,
  keepGeometries?: Set<THREE.BufferGeometry>,
  keepMaterials?: Set<THREE.Material>,
): void {
  const textures = new Set<THREE.Texture>();
  root.traverse((obj) => {
    if (obj instanceof THREE.InstancedMesh) obj.dispose();
    const mesh = obj as THREE.Mesh;
    if (mesh.geometry && (!keepGeometries || !keepGeometries.has(mesh.geometry))) {
      mesh.geometry.dispose();
    }
    const mat = mesh.material;
    if (Array.isArray(mat)) {
      for (const m of mat) {
        if (!keepMaterials || !keepMaterials.has(m)) disposeMaterial(m, textures);
      }
    } else if (mat && (!keepMaterials || !keepMaterials.has(mat))) {
      disposeMaterial(mat, textures);
    }
  });
}

function createIslandGeometry(xmin: number, xmax: number, zmin: number, zmax: number, seed: number): THREE.BufferGeometry {
  const cx = (xmin + xmax) / 2;
  const cz = (zmin + zmax) / 2;
  const rx = Math.max(8, (xmax - xmin) / 2);
  const rz = Math.max(8, (zmax - zmin) / 2);
  const N = 48;
  const verts: number[] = [];
  const idx: number[] = [];

  const tiers: ReadonlyArray<readonly [number, number]> = [
    [GROUND_Y, 1.0],
    [GROUND_Y - 0.26, 1.022],
    [0.08, 1.045],
  ];

  for (const [y, k] of tiers) {
    for (let i = 0; i < N; i++) {
      const a = (i * 2 * Math.PI) / N;
      const c = Math.cos(a);
      const d = Math.sin(a);
      const jitter = 1 + 0.022 * Math.sin(a * 5 + seed * 1.7) + 0.015 * Math.cos(a * 9 - seed * 0.9);
      verts.push(
        cx + Math.sign(c) * Math.pow(Math.abs(c), 0.34) * rx * k * jitter,
        y,
        cz + Math.sign(d) * Math.pow(Math.abs(d), 0.34) * rz * k * jitter,
      );
    }
  }

  verts.push(cx, GROUND_Y, cz);
  for (let i = 0; i < N; i++) {
    idx.push(3 * N, (i + 1) % N, i);
  }

  const geo = new THREE.BufferGeometry();
  geo.addGroup(0, idx.length, 0);

  for (let r = 0; r < 2; r++) {
    const start = idx.length;
    for (let i = 0; i < N; i++) {
      const j = (i + 1) % N;
      const a = r * N + i;
      const b = r * N + j;
      const c = (r + 1) * N + i;
      const d = (r + 1) * N + j;
      idx.push(a, b, c, b, d, c);
    }
    geo.addGroup(start, idx.length - start, r + 1);
  }

  geo.setAttribute('position', new THREE.Float32BufferAttribute(verts, 3));
  geo.setIndex(idx);
  geo.computeVertexNormals();
  return geo;
}

export function optimizeGltfTemplate(
  assetId: string,
  root: THREE.Object3D,
  sharedGeos: Set<THREE.BufferGeometry>,
  sharedMats: Set<THREE.Material>,
): THREE.Group {
  root.updateMatrixWorld(true);
  const result = new THREE.Group();
  const buckets = new Map<string, { material: THREE.Material; motion: string; parts: THREE.BufferGeometry[] }>();

  root.traverse((obj) => {
    const mesh = obj as THREE.Mesh;
    if (!mesh.isMesh || !mesh.geometry) return;
    if (Array.isArray(mesh.material)) {
      const copy = mesh.clone(false);
      mesh.matrixWorld.decompose(copy.position, copy.quaternion, copy.scale);
      sharedGeos.add(copy.geometry);
      for (const m of mesh.material) sharedMats.add(m);
      result.add(copy);
      return;
    }
    const mat = mesh.material;
    sharedMats.add(mat);
    const g = mesh.geometry.index ? mesh.geometry.toNonIndexed() : mesh.geometry.clone();
    g.applyMatrix4(mesh.matrixWorld);
    const motion = movingPart(assetId, mesh.name);
    const sig = Object.entries(g.attributes)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([k, v]) => `${k}:${v.itemSize}:${v.normalized}:${v.array.constructor.name}`)
      .join('|');
    const key = `${mat.uuid}|${motion}|${sig}`;
    let bucket = buckets.get(key);
    if (!bucket) {
      bucket = { material: mat, motion, parts: [] };
      buckets.set(key, bucket);
    }
    bucket.parts.push(g);
  });

  for (const { material, motion, parts } of buckets.values()) {
    const merged = parts.length > 1 ? mergeGeometries(parts, false) : parts[0];
    if (merged) {
      if (parts.length > 1) parts.forEach((p) => p.dispose());
      sharedGeos.add(merged);
      const mesh = new THREE.Mesh(merged, material);
      if (motion) mesh.userData.motion = motion;
      result.add(mesh);
    } else {
      for (const p of parts) {
        sharedGeos.add(p);
        const mesh = new THREE.Mesh(p, material);
        if (motion) mesh.userData.motion = motion;
        result.add(mesh);
      }
    }
  }
  return result;
}

// Compact templates bake opaque colors into vertices, so a building normally
// submits one draw without changing its silhouette or requiring a texture.
export function compactOpaqueTemplate(
  root: THREE.Group,
  material: THREE.MeshStandardMaterial,
  sharedGeos: Set<THREE.BufferGeometry>,
): THREE.Group {
  root.updateMatrixWorld(true);
  const parts: THREE.BufferGeometry[] = [];
  let unsupported = false;
  root.traverse((obj) => {
    const mesh = obj as THREE.Mesh;
    if (!mesh.isMesh) return;
    const source = mesh.material as THREE.MeshStandardMaterial;
    if (!source.isMeshStandardMaterial || source.transparent ||
      source.opacity !== 1 || source.map || source.alphaMap || source.alphaTest > 0) {
      unsupported = true;
      return;
    }
    const g = mesh.geometry.index ? mesh.geometry.toNonIndexed() : mesh.geometry.clone();
    g.applyMatrix4(obj.matrixWorld);
    for (const name of Object.keys(g.attributes)) {
      if (name !== 'position' && name !== 'normal') g.deleteAttribute(name);
    }
    if (!g.hasAttribute('normal')) g.computeVertexNormals();
    const colors = new Float32Array(g.getAttribute('position').count * 3);
    for (let j = 0; j < colors.length; j += 3) {
      colors[j] = source.color.r;
      colors[j + 1] = source.color.g;
      colors[j + 2] = source.color.b;
    }
    g.setAttribute('color', new THREE.BufferAttribute(colors, 3));
    parts.push(g);
  });
  const merged = !unsupported && parts.length ? mergeGeometries(parts, false) : null;
  for (const g of parts) g.dispose();
  if (!merged) return root;
  sharedGeos.add(merged);
  const compact = new THREE.Group();
  compact.add(new THREE.Mesh(merged, material));
  return compact;
}

interface MountedBuilding {
  uid: string;
  assetId: string;
  root: THREE.Group;
  ring: THREE.Mesh;
  pad: THREE.Mesh;
  height: number;
  width: number;
  depth: number;
  roadside: number;
  x: number;
  z: number;
  placement: BuildingPlacement;
  instance?: THREE.Group;
  paintKey?: string;
  visualStyle?: AssetStyle;
  beacon?: THREE.Mesh;
  componentModels?: Map<string, THREE.Group>;
  retiring?: boolean;
}

type Template =
  | { state: 'pending' }
  | { state: 'failed' }
  | { state: 'ready'; root: THREE.Group; bounds: THREE.Box3 };

interface SceneEngine {
  renderer: THREE.WebGLRenderer;
  scene: THREE.Scene;
  camera: THREE.OrthographicCamera;
  controls: OrbitControls;
  buildingsGroup: THREE.Group;
  islandsGroup: THREE.Group;
  propsGroup: THREE.Group;
  buildings: Map<string, MountedBuilding>;
  getTemplate: (assetId: string) => Template;
  trips: ObservedTrips;
  motion: PodMotion;
  refreshLamps: () => void;
  sharedGeos: Set<THREE.BufferGeometry>;
  sharedMats: Set<THREE.Material>;
  assetPaint: Map<string, THREE.MeshStandardMaterial>;
  compactModels: WeakMap<THREE.Group, THREE.Group>;
  compactMaterial: THREE.MeshStandardMaterial;
  unitBox: THREE.BoxGeometry;
  ringGeo: THREE.RingGeometry;
  treeFallbackTrunkMat: THREE.MeshStandardMaterial;
  treeFallbackLeafMat: THREE.MeshStandardMaterial;
  treeFallbackGeo: THREE.IcosahedronGeometry;
  islandMats: THREE.MeshStandardMaterial[];
  roadMat: THREE.MeshStandardMaterial;
  curbMat: THREE.MeshStandardMaterial;
  stripeMat: THREE.MeshStandardMaterial;
  plazaMat: THREE.MeshStandardMaterial;
  shadowMat: THREE.MeshStandardMaterial;
  drivewayMat: THREE.MeshStandardMaterial;
  ringSelectedMat: THREE.MeshBasicMaterial;
  padSelectedMat: THREE.MeshBasicMaterial;
  padTerminatingMat: THREE.MeshBasicMaterial;
  islandSignature: string;
  hasUnscheduled: boolean;
  bounds: { west: number; east: number; north: number; south: number };
  islands: Array<{ xMin: number; xMax: number; zMin: number; zMax: number }>;
  initialFitDone: boolean;
  fitZoom: number;
  manuallyZoomed: boolean;
  lastFitWidth: number;
  lastFitHeight: number;
  lastGroupMode: GroupMode | null;
  lastFilterKey: string | undefined;
  lastBuildingCount: number;
  disposed: boolean;
  fitCamera: () => boolean;
  zoomBy: (factor: number) => void;
  requestFrame: () => void;
}

const EMPTY_SYSTEM_PODS: readonly Entity[] = [];
const componentAssets: Readonly<Record<string, string>> = {
  kubelet: 'kubelet-depot', 'kube-proxy': 'kube-proxy-utility',
  'kube-apiserver': 'kube-apiserver', etcd: 'etcd-vault',
};

export default function City({ entities, selected, onSelect, filterKey, preferredMode, resourceKind = "pod", systemPods = EMPTY_SYSTEM_PODS, observations, podStarts, podEnds, displayScope, telemetryLive = false, showTraffic = true, language = "en", baseline = 0, assetStyle = "detailed" }: CityProps): React.ReactElement {
  const t = (label: string) => mapText(language, label);
  const groupMode = groupModeForResource(resourceKind, preferredMode);

  const [webglUnavailable, setWebglUnavailable] = useState(false);
  const [assetError, setAssetError] = useState<string | null>(null);
  const [assetRevision, refreshAssets] = useState(0);
  const [reducedMotion, setReducedMotion] = useState(false);
  const [paused, setPaused] = useState(false);
  const [showPodNames, setShowPodNames] = useState(true);
  const showPodNamesRef = useRef(showPodNames);
  showPodNamesRef.current = showPodNames;
  const [isMobile, setIsMobile] = useState(false);
  // Leave enough space for node names when the role text is wider.
  const stackIslandRole = isMobile || language === 'vi';

  const memoryRef = useRef<LayoutMemory | null>(null);
  if (!memoryRef.current) memoryRef.current = new LayoutMemory();

  const layout: CityLayoutResult = useMemo(
    () => computeResourceMap(entities, selected, preferredMode, memoryRef.current!, resourceKind, assetStyle),
    [entities, selected, preferredMode, resourceKind, assetStyle],
  );

  const controlPlaneIslands = useMemo(() => new Set(
    entities.filter(isControlPlaneNode).map((node) => 'node:' + node.name),
  ), [entities]);

  const hostRef = useRef<HTMLDivElement | null>(null);
  const labelsContainerRef = useRef<HTMLDivElement | null>(null);
  const islandLabelElsRef = useRef<Map<string, HTMLDivElement>>(new Map());
  const buildingLabelElsRef = useRef<Map<string, HTMLButtonElement>>(new Map());
  const alertElsRef = useRef(new Map<string, HTMLButtonElement>());
  const engineRef = useRef<SceneEngine | null>(null);
  const onSelectRef = useRef(onSelect);
  onSelectRef.current = onSelect;
  const layoutRef = useRef(layout);
  layoutRef.current = layout;
  const selectedRef = useRef(selected);
  const hoveredBuildingRef = useRef<string | null>(null);
  const telemetryLiveRef = useRef(telemetryLive);
  telemetryLiveRef.current = telemetryLive;
  const showTrafficRef = useRef(showTraffic);
  showTrafficRef.current = showTraffic;
  const consumedObservations = useRef(observations);
  const trafficScope = useRef('');
  const constructionScope = useRef('');
  const consumedStarts = useRef(podStarts);
  const consumedEnds = useRef(podEnds);
  const displayScopeRef = useRef(displayScope);
  const trafficPositions = useRef('');
  selectedRef.current = selected;
  const reducedMotionRef = useRef(reducedMotion);
  reducedMotionRef.current = reducedMotion || paused;

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)');
    const apply = () => setReducedMotion(mq.matches);
    apply();
    mq.addEventListener('change', apply);
    return () => mq.removeEventListener('change', apply);
  }, []);

  useEffect(() => {
    try {
      setShowPodNames(window.localStorage.getItem('clusterium.pod-names') !== 'off');
    } catch {
      // A restricted browser can still toggle names for this tab.
    }
  }, []);

  function togglePodNames() {
    const enabled = !showPodNames;
    setShowPodNames(enabled);
    try {
      window.localStorage.setItem('clusterium.pod-names', enabled ? 'on' : 'off');
    } catch {
      // Keep the current preference even when it cannot be saved.
    }
  }

  const projectOverlayLabels = useCallback(() => {
    const engine = engineRef.current;
    const host = hostRef.current;
    if (!engine || !host) return;
    const w = host.clientWidth;
    const h = host.clientHeight;
    if (!w || !h) return;

    engine.camera.updateMatrixWorld(true);
    const curLayout = layoutRef.current;
    const curSelected = selectedRef.current;
    const hoveredBuilding = hoveredBuildingRef.current;
    const mobile = w <= 500;
    const padX = mobile ? 6 : 10;
    const topSafe = mobile ? 50 : 52;
    const bottomSafe = mobile ? 44 : 48;
    const maxLabelW = mobile ? 132 : 196;
    const vec = new THREE.Vector3();
    const occupied: Array<{ l: number; r: number; t: number; b: number }> = [];

    const place = (
      el: HTMLElement | undefined,
      wx: number,
      wy: number,
      wz: number,
      estW: number,
      estH: number,
      force: boolean,
      lift = 0,
      keepInView = false,
    ) => {
      if (!el) return;
      vec.set(wx, wy, wz).project(engine.camera);
      const inFrustum = vec.z >= -1 && vec.z <= 1 && Math.abs(vec.x) < 1.06 && Math.abs(vec.y) < 1.06;
      if (!inFrustum) {
        el.style.visibility = 'hidden';
        return;
      }
      const boxW = el.offsetWidth || Math.min(maxLabelW, estW);
      const boxH = el.offsetHeight || estH;
      let px = (vec.x * 0.5 + 0.5) * w;
      let py = (-vec.y * 0.5 + 0.5) * h - lift;

      const minY = boxH + topSafe;
      const maxY = h - bottomSafe;
      const overlaps = (box: (typeof occupied)[number]) =>
        occupied.some((q) => box.l < q.r + 6 && box.r > q.l - 6 && box.t < q.b + 4 && box.b > q.t - 4);
      const badgeBox = (y: number) => ({ l: px - boxW / 2, r: px + boxW / 2, t: y - boxH, b: y });

      if (force || keepInView) {
        px = THREE.MathUtils.clamp(px, boxW / 2 + padX, Math.max(boxW / 2 + padX, w - boxW / 2 - padX));
        py = THREE.MathUtils.clamp(py, minY, Math.max(minY, maxY));
      }

      if (!force) {
        // At narrow widths, give island and incident badges a nearby clear row.
        const step = boxH + 5;
        const candidates = keepInView ? [py, py - step, py + step, py - 2 * step, py + 2 * step] : [py];
        const safeY = candidates.find((y) =>
          y >= minY && y <= maxY && px - boxW / 2 >= padX &&
          px + boxW / 2 <= w - padX && !overlaps(badgeBox(y)));
        if (safeY === undefined) {
          el.style.visibility = 'hidden';
          return;
        }
        py = safeY;
      }

      occupied.push(badgeBox(py));
      el.style.transform = `translate3d(${Math.round(px)}px, ${Math.round(py)}px, 0) translate(-50%, -100%)`;
      el.style.visibility = 'visible';
    };

    // Avoid occluding the crane or a lifted roof with the Pod label.
    const roof = (uid: string) => GROUND_Y + (engine.buildings.get(uid)?.height ?? 4.2) + engine.motion.clearance(uid);

    // Health pins stay on the roof even when all normal labels are culled.
    // Reserve their screen space before placing names, banners and other text.
    for (const [uid, el] of alertElsRef.current) {
      const b = curLayout.buildingByUid.get(uid);
      if (!b) continue;
      const y = roof(uid) + 0.55;
      place(el, b.x, y, b.z, 26, 26, true);
    }
    const liftForAlert = (uid: string) => alertElsRef.current.has(uid) ? 32 : 0;

    // 1. Selected building label always gets highest priority.
    if (curSelected) {
      const b = curLayout.buildingByUid.get(curSelected);
      if (b) {
        const y = roof(b.uid) + 0.75;
        const label = buildingLabelElsRef.current.get(b.uid);
        if (label) label.style.pointerEvents = 'auto';
        place(label, b.x, y, b.z, Math.min(maxLabelW, b.entity.name.length * 7 + 28), 32, true, liftForAlert(b.uid));
      }
    }

    // 2. Island district banners.
    for (const isl of curLayout.islands) {
      place(
        islandLabelElsRef.current.get(isl.key),
        isl.cx,
        GROUND_Y + 0.35,
        isl.zMax - 1.4,
        Math.min(maxLabelW, isl.title.length * 7.2 + 34),
        28,
        false,
        0,
        true,
      );
    }

    const isZoomedIn = engine.camera.zoom >= Math.max(1.05, engine.fitZoom * 1.35);
    const showOtherResources = curLayout.buildings.length <= 12 || isZoomedIn;

    const placeBuilding = (b: BuildingPlacement, force = false) => {
      const el = buildingLabelElsRef.current.get(b.uid);
      const y = roof(b.uid) + 0.55;
      place(el, b.x, y, b.z, Math.min(maxLabelW, b.entity.name.length * 6.6 + 22), 28, force, liftForAlert(b.uid), alertElsRef.current.has(b.uid));
    };

    // Leave room for incident names before laying out ordinary Pod labels.
    for (const uid of alertElsRef.current.keys()) {
      const b = curLayout.buildingByUid.get(uid);
      if (b && uid !== curSelected) placeBuilding(b);
    }

    for (const b of curLayout.buildings) {
      if (b.uid === curSelected || alertElsRef.current.has(b.uid)) continue;
      const el = buildingLabelElsRef.current.get(b.uid);
      if (!el) continue;
      el.style.pointerEvents = 'auto';
      if (b.kindNorm === 'pod' ? showPodNamesRef.current : showOtherResources) {
        placeBuilding(b);
      } else {
        el.style.visibility = 'hidden';
      }
      if (b.uid === hoveredBuilding && el.style.visibility !== 'visible') {
        // A label revealed by hover must not take the pointer away from its building.
        el.style.pointerEvents = 'none';
        placeBuilding(b, true);
      }
    }

  }, []);

  // Initialize Three.js renderer, scene, controls, and clean unmount disposal once.
  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;

    let renderer: THREE.WebGLRenderer;
    try {
      renderer = new THREE.WebGLRenderer({ antialias: true, powerPreference: 'high-performance' });
    } catch {
      setWebglUnavailable(true);
      return;
    }

    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.5));
    renderer.localClippingEnabled = true;
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.NoToneMapping;
    renderer.toneMappingExposure = 1.02;
    renderer.domElement.style.display = 'block';
    renderer.domElement.style.width = '100%';
    renderer.domElement.style.height = '100%';
    renderer.domElement.style.touchAction = 'none';
    host.appendChild(renderer.domElement);

    // Light sea / warm island town palette.
    const scene = new THREE.Scene();
    scene.background = new THREE.Color('#336f79');

    const camera = new THREE.OrthographicCamera(-65, 65, 45, -45, -300, 1600);
    const controls = new OrbitControls(camera, renderer.domElement);
    controls.enableDamping = !reducedMotionRef.current;
    controls.dampingFactor = 0.14;
    controls.minZoom = 0.08;
    controls.maxZoom = 4.5;
    controls.maxPolarAngle = Math.PI * 0.46;

    const hemi = new THREE.HemisphereLight(0xf6fcff, 0x9ca982, 1.55);
    const sun = new THREE.DirectionalLight(0xfff0d4, 2.4);
    sun.position.set(-52, 84, 42);
    const fill = new THREE.DirectionalLight(0xdaf0f7, 0.55);
    fill.position.set(48, 42, -45);
    scene.add(hemi, sun, fill);

    const waterGeo = new THREE.PlaneGeometry(1800, 1800);
    const waterMat = new THREE.MeshBasicMaterial({ color: 0x336f79 });
    const water = new THREE.Mesh(waterGeo, waterMat);
    water.rotation.x = -Math.PI / 2;
    water.position.y = 0.12;
    scene.add(water);

    const islandsGroup = new THREE.Group();
    const propsGroup = new THREE.Group();
    const buildingsGroup = new THREE.Group();
    const trafficGroup = new THREE.Group();
    scene.add(islandsGroup, propsGroup, buildingsGroup, trafficGroup);

    const sharedGeos = new Set<THREE.BufferGeometry>([waterGeo]);
    const sharedMats = new Set<THREE.Material>([waterMat]);
    const makeStdMat = (color: number, roughness = 0.86) => {
      const m = new THREE.MeshStandardMaterial({ color, roughness });
      sharedMats.add(m);
      return m;
    };

    const unitBox = new THREE.BoxGeometry(1, 1, 1);
    const ringGeo = new THREE.RingGeometry(3.4, 4.15, 40);
    const treeFallbackGeo = new THREE.IcosahedronGeometry(0.78, 0);
    sharedGeos.add(unitBox);
    sharedGeos.add(ringGeo);
    sharedGeos.add(treeFallbackGeo);

    const ringSelectedMat = new THREE.MeshBasicMaterial({
      color: 0x0d9488,
      side: THREE.DoubleSide,
      transparent: true,
      opacity: 0.92,
    });
    const padSelectedMat = new THREE.MeshBasicMaterial({
      color: 0x5eead4,
      transparent: true,
      opacity: 0.24,
    });
    const padTerminatingMat = new THREE.MeshBasicMaterial({
      color: 0xea580c,
      transparent: true,
      opacity: 0.28,
    });
    sharedMats.add(ringSelectedMat);
    sharedMats.add(padSelectedMat);
    sharedMats.add(padTerminatingMat);

    const loader = new GLTFLoader();
    const loads = new AssetLoadQueue();
    const modelRequests = new AbortController();
    const modelsPath = `${publicPath}/models/`;
    // Only manifest IDs can enter the cache. One completion handler per ID;
    // changing layout while a request is pending cannot accumulate callbacks.
    const templateCache = new Map<string, Template>();
    let assetsChanged = false;

    const getTemplate = (assetId: string): Template => {
      if (!ALLOWLISTED_ASSET_IDS.has(assetId)) return { state: 'failed' };
      const cached = templateCache.get(assetId);
      if (cached) return cached;
      const pending = { state: 'pending' } as const;
      templateCache.set(assetId, pending);
      loads.add(assetId, async () => {
        try {
          const bytes = await fetchModelBytes(`${modelsPath}${assetId}.glb`, modelRequests.signal);
          if (engine.disposed) return;
          // Three.js cannot abort an already-running parse. Discard its output on teardown.
          const gltf = await loader.parseAsync(bytes, modelsPath);
          if (engine.disposed) {
            disposeObjectTree(gltf.scene);
            return;
          }
          const root = optimizeGltfTemplate(assetId, gltf.scene, sharedGeos, sharedMats);
          disposeObjectTree(gltf.scene, sharedGeos, sharedMats);
          templateCache.set(assetId, { state: 'ready', root, bounds: new THREE.Box3().setFromObject(root) });
        } catch {
          if (engine.disposed) return;
          templateCache.set(assetId, { state: 'failed' });
        }
        assetsChanged = true;
        engine.requestFrame();
      });

      return pending;
    };

    let rafId = 0;
    let inControlsUpdate = false;

    const runControlsUpdate = () => {
      inControlsUpdate = true;
      try {
        return controls.update();
      } finally {
        inControlsUpdate = false;
      }
    };

    const compactMaterial = makeStdMat(0xffffff);
    compactMaterial.vertexColors = true;
    const lampMaterial = new THREE.MeshBasicMaterial({ color: 0xffc53d });
    sharedMats.add(lampMaterial);
    const lamps = new THREE.InstancedMesh(unitBox, lampMaterial, MAX_VISIBLE_MODELS);
    lamps.frustumCulled = false;
    lamps.visible = false;
    scene.add(lamps);
    const lampMatrix = new THREE.Matrix4().makeScale(0.50, 0.38, 0.50);
    const refreshLamps = () => {
      lamps.count = 0;
      for (const building of engine.buildings.values()) {
        if (!building.instance?.visible || building.placement.kindNorm !== 'pod' || engine.motion.isBuilding(building.uid)) continue;
        if (!showsWaitingRoofLamp(building.placement.entity)) continue;

        lamps.setMatrixAt(lamps.count++, lampMatrix.setPosition(building.x, GROUND_Y + building.height + 0.19, building.z));
      }
      lamps.visible = lamps.count > 0;
      lamps.instanceMatrix.needsUpdate = true;
    };
    const engine: SceneEngine = {
      renderer,
      scene,
      camera,
      controls,
      buildingsGroup,
      islandsGroup,
      propsGroup,
      buildings: new Map(),
      getTemplate,
      trips: new ObservedTrips(trafficGroup, getTemplate),
      sharedGeos,
      sharedMats,
      assetPaint: new Map(),
      compactModels: new WeakMap(),
      compactMaterial,
      unitBox,
      ringGeo,
      treeFallbackTrunkMat: makeStdMat(0x7d654e),
      treeFallbackLeafMat: makeStdMat(0x5f884b),
      treeFallbackGeo,
      islandMats: [makeStdMat(0xa5b67b), makeStdMat(0xe2d2b0), makeStdMat(0x8a9488)],
      roadMat: makeStdMat(0x303638),
      curbMat: makeStdMat(0xcfc4ae),
      stripeMat: makeStdMat(0xf3e4b7),
      plazaMat: makeStdMat(0xe0d6c2),
      shadowMat: makeStdMat(0x7f9368),
      drivewayMat: makeStdMat(0x91978f),
      ringSelectedMat,
      padSelectedMat,
      padTerminatingMat,
      refreshLamps,
      motion: new PodMotion(scene, unitBox, makeStdMat(0xffffff),
        root => disposeObjectTree(root, sharedGeos, sharedMats)),
      islandSignature: '',
      hasUnscheduled: false,
      bounds: { west: -40, east: 40, north: -35, south: 35 },
      islands: [],
      initialFitDone: false,
      fitZoom: 1,
      manuallyZoomed: false,
      lastFitWidth: 0,
      lastFitHeight: 0,
      lastGroupMode: null,
      lastFilterKey: undefined,
      lastBuildingCount: 0,
      disposed: false,
      fitCamera: () => {
        const w = host.clientWidth;
        const h = host.clientHeight;
        if (!w || !h) return false;

        const b = engine.bounds;
        const target = new THREE.Vector3((b.west + b.east) / 2, GROUND_Y, (b.north + b.south) / 2);
        const camOffset = new THREE.Vector3(105, 115, 120);

        const spanW = Math.max(20, b.east - b.west);
        const spanD = Math.max(20, b.south - b.north);
        const sceneRadius = Math.hypot(spanW / 2, spanD / 2) + 20;
        camera.near = -Math.max(300, sceneRadius * 1.5);
        camera.far = Math.max(1600, sceneRadius * 3 + 600);

        controls.target.copy(target);
        camera.position.copy(target).add(camOffset);
        camera.zoom = 1;
        camera.updateProjectionMatrix();
        runControlsUpdate();
        camera.updateMatrixWorld(true);

        const boxes =
          engine.islands.length > 0
            ? engine.islands
            : [{ xMin: b.west, xMax: b.east, zMin: b.north, zMax: b.south }];

        let minX = Infinity;
        let maxX = -Infinity;
        let minY = Infinity;
        let maxY = -Infinity;
        const pt = new THREE.Vector3();

        for (const isl of boxes) {
          const xs = [isl.xMin - 2, isl.xMax + 2];
          const zs = [isl.zMin - 2, isl.zMax + 2];
          for (const x of xs) {
            for (const z of zs) {
              for (const y of [0.2, GROUND_Y + 7.5]) {
                pt.set(x, y, z).project(camera);
                if (pt.x < minX) minX = pt.x;
                if (pt.x > maxX) maxX = pt.x;
                if (pt.y < minY) minY = pt.y;
                if (pt.y > maxY) maxY = pt.y;
              }
            }
          }
        }

        if (Number.isFinite(minX) && Number.isFinite(maxX) && Number.isFinite(minY) && Number.isFinite(maxY)) {
          const centerNdcX = (minX + maxX) / 2;
          const centerNdcY = (minY + maxY) / 2;
          const rayOrigin = new THREE.Vector3(centerNdcX, centerNdcY, -1).unproject(camera);
          const rayDir = new THREE.Vector3();
          camera.getWorldDirection(rayDir);
          if (Math.abs(rayDir.y) > 1e-4) {
            const t = (GROUND_Y - rayOrigin.y) / rayDir.y;
            const centeredTarget = rayOrigin.addScaledVector(rayDir, t);
            controls.target.copy(centeredTarget);
            camera.position.copy(centeredTarget).add(camOffset);
            camera.updateMatrixWorld(true);
          }

          const halfSpanX = Math.max(0.05, (maxX - minX) / 2);
          const halfSpanY = Math.max(0.05, (maxY - minY) / 2);
          const fitZoom = Math.min(0.94 / halfSpanX, 0.86 / halfSpanY);
          camera.zoom = THREE.MathUtils.clamp(fitZoom, controls.minZoom, controls.maxZoom);
        } else {
          camera.zoom = 1;
        }

        camera.updateProjectionMatrix();
        runControlsUpdate();
        engine.fitZoom = camera.zoom;
        engine.manuallyZoomed = false;
        engine.lastFitWidth = w;
        engine.lastFitHeight = h;
        engine.requestFrame();
        return true;
      },
      zoomBy: (factor: number) => {
        engine.manuallyZoomed = true;
        camera.zoom = THREE.MathUtils.clamp(camera.zoom * factor, controls.minZoom, controls.maxZoom);
        camera.updateProjectionMatrix();
        runControlsUpdate();
        engine.requestFrame();
      },
      requestFrame: () => {
        if (!rafId && !engine.disposed) {
          rafId = window.requestAnimationFrame(tick);
        }
      },
    };

    const resize = () => {
      const w = host.clientWidth;
      const h = host.clientHeight;
      if (!w || !h) return;
      const mobile = w <= 500;
      setIsMobile((prev) => (prev === mobile ? prev : mobile));
      renderer.setSize(w, h);
      const aspect = w / h;
      const half = Math.max(48, 68 / Math.max(0.35, aspect));
      camera.left = -half * aspect;
      camera.right = half * aspect;
      camera.top = half;
      camera.bottom = -half;
      camera.updateProjectionMatrix();

      if (engine.lastBuildingCount > 0) {
        if (!engine.initialFitDone) {
          if (engine.fitCamera()) {
            engine.initialFitDone = true;
          }
        } else if (
          !engine.manuallyZoomed &&
          engine.lastFitWidth > 0 &&
          engine.lastFitHeight > 0 &&
          (Math.abs(w - engine.lastFitWidth) / engine.lastFitWidth > 0.1 ||
           Math.abs(h - engine.lastFitHeight) / engine.lastFitHeight > 0.1)
        ) {
          engine.fitCamera();
        }
      }
      engine.requestFrame();
    };

    let lastSelected: string | null = null;
    let pulseUntil = 0;
    const tick = (now: number) => {
      rafId = 0;
      if (engine.disposed) return;
      if (assetsChanged) {
        assetsChanged = false;
        refreshAssets((revision) => revision + 1);
      }

      const previousSites = engine.motion.size;
      const movingSites = engine.motion.tick(reducedMotionRef.current || document.hidden ? Infinity : now);
      if (previousSites !== engine.motion.size) refreshLamps();
      const removing = engine.motion.removing;
      const data = renderer.domElement.dataset;
      if (data.activeDismantles !== String(removing)) data.activeDismantles = String(removing);
      const building = String(engine.motion.size - removing);
      if (data.activeAssemblies !== building) data.activeAssemblies = building;
      const canShowTraffic = showTrafficRef.current && telemetryLiveRef.current && !document.hidden && !reducedMotionRef.current;
      const trafficMoving = canShowTraffic ? engine.trips.tick(now) : (engine.trips.clear(), false);
      const activeTraffic = String(engine.trips.activeCount);
      if (renderer.domElement.dataset.activeTraffic !== activeTraffic) renderer.domElement.dataset.activeTraffic = activeTraffic;
      controls.enableDamping = !reducedMotionRef.current;
      const dampingMoved = runControlsUpdate();

      const uid = selectedRef.current;
      const selectedUid = uid && engine.buildings.has(uid) ? uid : null;
      if (selectedUid !== lastSelected) {
        lastSelected = selectedUid;
        pulseUntil = now + 850;
      }
      const pulsing = selectedUid !== null && !reducedMotionRef.current && now < pulseUntil;
      if (pulsing) {
        const pulse = 0.76 + 0.2 * Math.sin(now * 0.004);
        engine.ringSelectedMat.opacity = pulse;
      } else {
        engine.ringSelectedMat.opacity = 0.92;
      }

      renderer.render(scene, camera);
      if (hoverAt && (hoverDirty || dampingMoved)) {
        hoveredBuildingRef.current = findBuildingAt(...hoverAt);
        hoverDirty = false;
      }
      projectOverlayLabels();

      if ((dampingMoved || pulsing || trafficMoving || movingSites) && !rafId && !engine.disposed) {
        rafId = window.requestAnimationFrame(tick);
      }
    };

    controls.addEventListener('start', () => {
      engine.manuallyZoomed = true;
    });
    controls.addEventListener('change', () => {
      if (!inControlsUpdate) engine.requestFrame();
    });

    // Reuse hit testing for clicks and mouse hover. Touch only selects on tap.
    const raycaster = new THREE.Raycaster();
    const pointer = new THREE.Vector2();
    let downPos: [number, number] | null = null;
    let hoverAt: [number, number] | null = null;
    let hoverDirty = false;

    const findBuildingAt = (clientX: number, clientY: number): string | null => {
      const rect = renderer.domElement.getBoundingClientRect();
      if (!rect.width || !rect.height) return null;
      pointer.set(((clientX - rect.left) / rect.width) * 2 - 1, -((clientY - rect.top) / rect.height) * 2 + 1);
      raycaster.setFromCamera(pointer, camera);
      const hits = raycaster.intersectObjects(buildingsGroup.children, true);

      for (const hit of hits) {
        let cur: THREE.Object3D | null = hit.object;
        while (cur?.visible && !cur.userData?.uid) cur = cur.parent;

        if (cur?.visible && cur.userData?.uid && layoutRef.current.buildingByUid.has(cur.userData.uid)) {
          return String(cur.userData.uid);
        }
      }

      return null;
    };

    const clearHover = () => {
      hoverAt = null;
      hoverDirty = false;
      if (hoveredBuildingRef.current === null) return;

      hoveredBuildingRef.current = null;
      engine.requestFrame();
    };

    const onPointerMove = (e: PointerEvent) => {
      if (e.pointerType !== 'mouse' || e.buttons) {
        clearHover();
        return;
      }

      hoverAt = [e.clientX, e.clientY];
      hoverDirty = true;
      engine.requestFrame();
    };

    const onPointerDown = (e: PointerEvent) => {
      clearHover();
      downPos = [e.clientX, e.clientY];
    };

    const onPointerUp = (e: PointerEvent) => {
      const start = downPos;
      downPos = null;
      if (!start || e.button !== 0 || Math.hypot(e.clientX - start[0], e.clientY - start[1]) > 5) return;
      const uid = findBuildingAt(e.clientX, e.clientY);
      if (uid) onSelectRef.current(uid);
    };

    const onPointerCancel = () => {
      downPos = null;
      clearHover();
    };

    renderer.domElement.addEventListener('pointerdown', onPointerDown);
    renderer.domElement.addEventListener('pointerup', onPointerUp);
    renderer.domElement.addEventListener('pointermove', onPointerMove);
    renderer.domElement.addEventListener('pointerleave', clearHover);
    renderer.domElement.addEventListener('pointercancel', onPointerCancel);

    const ro = new ResizeObserver(resize);
    ro.observe(host);
    const onVisibilityChange = () => {
      if (document.hidden) {
        engine.trips.clear();
        engine.motion.tick(Infinity);
        refreshLamps();
        renderer.domElement.dataset.activeAssemblies = '0';
        renderer.domElement.dataset.activeDismantles = '0';
      }
      engine.requestFrame();
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    engineRef.current = engine;
    resize();

    return () => {
      engine.disposed = true;
      loads.close();
      modelRequests.abort();
      engineRef.current = null;
      if (rafId) window.cancelAnimationFrame(rafId);
      ro.disconnect();
      document.removeEventListener('visibilitychange', onVisibilityChange);
      renderer.domElement.removeEventListener('pointerdown', onPointerDown);
      renderer.domElement.removeEventListener('pointerup', onPointerUp);
      renderer.domElement.removeEventListener('pointermove', onPointerMove);
      renderer.domElement.removeEventListener('pointerleave', clearHover);
      renderer.domElement.removeEventListener('pointercancel', onPointerCancel);
      hoveredBuildingRef.current = null;
      controls.dispose();
      engine.trips.dispose();
      engine.motion.dispose();
      lamps.removeFromParent();
      lamps.dispose();

      disposeObjectTree(islandsGroup, sharedGeos, sharedMats);
      disposeObjectTree(propsGroup, sharedGeos, sharedMats);
      disposeObjectTree(buildingsGroup, sharedGeos, sharedMats);

      const textures = new Set<THREE.Texture>();
      for (const g of sharedGeos) g.dispose();
      for (const m of sharedMats) disposeMaterial(m, textures);

      templateCache.clear();

      renderer.renderLists?.dispose();
      renderer.dispose();
      renderer.forceContextLoss();
      renderer.domElement.remove();
    };
  }, [projectOverlayLabels]);

  // No WebGL context or camera reset when changing appearance.
  useEffect(() => {
    const engine = engineRef.current;
    if (!engine) return;
    const ratio = assetStyle === 'simple' ? 1 : Math.min(window.devicePixelRatio || 1, 1.5);
    if (engine.renderer.getPixelRatio() !== ratio) engine.renderer.setPixelRatio(ratio);
    engine.requestFrame();
  }, [assetStyle]);

  // Reproject measured badges when the label text or layout changes.
  useEffect(() => {
    engineRef.current?.requestFrame();
  }, [reducedMotion, paused, language, isMobile, showPodNames]);

  // Reconcile land, decorative streets, and Pod buildings.
  useEffect(() => {
    const engine = engineRef.current;
    if (!engine || engine.disposed) return;

    const key = JSON.stringify([baseline, groupMode, filterKey, assetStyle]);
    const sameScope = key === constructionScope.current && displayScopeRef.current === displayScope;
    displayScopeRef.current = displayScope;
    const freshStarts = consumedStarts.current !== podStarts;
    constructionScope.current = key;
    consumedStarts.current = podStarts;
    const allowConstruction = sameScope && telemetryLive && !reducedMotion && !paused && !document.hidden;
    const starts = new Set(allowConstruction && freshStarts ? podStarts : []);
    const ends = new Set(allowConstruction && consumedEnds.current !== podEnds ? podEnds : []);
    consumedEnds.current = podEnds;
    if (!allowConstruction) engine.motion.clear();
    else engine.motion.reconcile(layout);
    const frustum = (starts.size || ends.size) ? new THREE.Frustum().setFromProjectionMatrix(
      new THREE.Matrix4().multiplyMatrices(engine.camera.projectionMatrix, engine.camera.matrixWorldInverse),
    ) : null;
    const lot = new THREE.Sphere(new THREE.Vector3(), 7);
    const onScreen = (building: MountedBuilding) => {
      lot.center.copy(building.root.position);
      lot.center.y += building.height / 2;
      return frustum?.intersectsSphere(lot);
    };

    // A previously absent holding area may appear outside the fitted camera.
    // Don't move the camera if the user has already panned or zoomed.
    const hasUnscheduled = layout.islands.some((island) => island.key === 'virtual:unscheduled');
    if (!engine.manuallyZoomed && hasUnscheduled !== engine.hasUnscheduled) {
      engine.initialFitDone = false;
    }
    engine.hasUnscheduled = hasUnscheduled;
    engine.bounds = layout.bounds;
    engine.islands = layout.islands.map((isl) => ({
      xMin: isl.xMin,
      xMax: isl.xMax,
      zMin: isl.zMin,
      zMax: isl.zMax,
    }));

    if (
      (engine.lastGroupMode !== null && engine.lastGroupMode !== groupMode) ||
      engine.lastFilterKey !== filterKey ||
      (engine.lastBuildingCount === 0 && layout.buildings.length > 0)
    ) {
      engine.initialFitDone = false;
      engine.manuallyZoomed = false;
    }
    engine.lastGroupMode = groupMode;
    engine.lastFilterKey = filterKey;
    engine.lastBuildingCount = layout.buildings.length;

    // 1. Rebuild island terrain, streets, sidewalks, driveways, and trees only when island/plot topology changes.
    const tree = layout.islands.length ? engine.getTemplate('tree') : null;
    const lamp = layout.islands.length ? engine.getTemplate('street-lamp') : null;
    const nextIslandSig = layout.islands
      .map(
        (isl) =>
          `${isl.key}:${isl.xMin.toFixed(1)},${isl.xMax.toFixed(1)},${isl.zMin.toFixed(1)},${isl.zMax.toFixed(1)}:${isl.buildings.map((b) => b.plotIndex).join('.')}`,
      )
      .join('|') + `|${tree?.state ?? ''}|${lamp?.state ?? ''}`;

    if (nextIslandSig !== engine.islandSignature) {
      engine.islandSignature = nextIslandSig;
      disposeObjectTree(engine.islandsGroup, engine.sharedGeos, engine.sharedMats);
      disposeObjectTree(engine.propsGroup, engine.sharedGeos, engine.sharedMats);
      engine.islandsGroup.clear();
      engine.propsGroup.clear();

      const boxes = new Map<THREE.Group, Map<THREE.Material, THREE.Matrix4[]>>();
      const dummy = new THREE.Object3D();
      const addBox = (
        parent: THREE.Group,
        mat: THREE.Material,
        x: number,
        y: number,
        z: number,
        w: number,
        h: number,
        d: number,
        rotY = 0,
      ) => {
        dummy.position.set(x, y, z);
        dummy.scale.set(w, h, d);
        dummy.rotation.set(0, rotY, 0);
        dummy.updateMatrix();
        let batch = boxes.get(parent);
        if (!batch) boxes.set(parent, batch = new Map());
        let matrices = batch.get(mat);
        if (!matrices) batch.set(mat, matrices = []);
        matrices.push(dummy.matrix.clone());
      };

      const dashes: Array<[number, number, number]> = [];
      const addDashes = (x1: number, z1: number, x2: number, z2: number) => {
        const dx = x2 - x1;
        const dz = z2 - z1;
        const len = Math.hypot(dx, dz);
        if (len < 0.05) return;
        const angle = Math.atan2(dx, dz);
        for (let d = 1.3; d < len - 0.6 && dashes.length < MAX_ROAD_DASHES; d += 3.0) {
          dashes.push([x1 + (dx * d) / len, z1 + (dz * d) / len, angle]);
        }
      };

      const treeSpots: Array<[number, number, number]> = [];
      const lampSpots: Array<[number, number]> = [];

      const buildIslandTown = (isl: IslandLayout) => {
        const terrainGeo = createIslandGeometry(isl.xMin, isl.xMax, isl.zMin, isl.zMax, isl.seed);
        const terrainMesh = new THREE.Mesh(terrainGeo, engine.islandMats);
        engine.islandsGroup.add(terrainMesh);

        const hasAvenue = isl.hasCrossAvenue && isl.streets.length > 1;
        for (const curb of [true, false]) {
          for (const { xMin, xMax, zMin, zMax } of streetSurfaces(isl, curb)) {
            addBox(engine.islandsGroup, curb ? engine.curbMat : engine.roadMat,
              (xMin + xMax) / 2, ROAD_Y - (curb ? 0.07 : 0.045), (zMin + zMax) / 2,
              xMax - xMin, curb ? 0.075 : 0.09, zMax - zMin);
          }
        }
        for (const [i, st] of isl.streets.entries()) {
          addDashes(hasAvenue ? isl.avenueX + AVENUE_HALF_WIDTH : st.xMin, st.z, st.xMax, st.z);
          const prev = isl.streets[i - 1];
          if (hasAvenue && prev) {
            addDashes(isl.avenueX, prev.z + STREET_HALF_WIDTH, isl.avenueX, st.z - STREET_HALF_WIDTH);
          }
          if (lampSpots.length < MAX_LAMPS) lampSpots.push([st.xMin + (hasAvenue ? 3.6 : 1.2), st.z - 2.5]);
          if (treeSpots.length < MAX_TREES) treeSpots.push([st.xMax + 1.1, st.z - 2.6, isl.seed % 3]);
        }

        for (const b of isl.buildings) {
          addBox(engine.islandsGroup, engine.shadowMat, b.x + 0.18, GROUND_Y + 0.015, b.z + 0.16, 9.8, 0.025, 8.6);
          addBox(engine.islandsGroup, engine.plazaMat, b.x, GROUND_Y + 0.038, b.z, 9.5, 0.07, 8.3);

          const dir = b.z < b.streetZ ? 1 : -1;
          const apronStart = b.z + dir * 4.04;
          const apronEnd = b.streetZ - dir * (STREET_HALF_WIDTH - 0.06);
          const apronLen = Math.abs(apronEnd - apronStart);
          if (apronLen > 0.2) {
            addBox(
              engine.islandsGroup,
              engine.drivewayMat,
              b.x,
              GROUND_Y + 0.055,
              (apronStart + apronEnd) / 2,
              2.05,
              0.055,
              apronLen,
            );
          }

          if (treeSpots.length < MAX_TREES) {
            treeSpots.push([b.x - 5.2, b.z - dir * 3.1, (b.plotIndex + isl.seed) % 4]);
          }
        }
      };

      for (const isl of layout.islands) buildIslandTown(isl);

      if (dashes.length > 0) {
        const dashInst = new THREE.InstancedMesh(engine.unitBox, engine.stripeMat, dashes.length);
        const dummy = new THREE.Object3D();
        dashes.forEach(([x, z, a], idx) => {
          dummy.position.set(x, ROAD_Y + 0.012, z);
          dummy.rotation.set(0, a, 0);
          dummy.scale.set(0.09, 0.025, 1.18);
          dummy.updateMatrix();
          dashInst.setMatrixAt(idx, dummy.matrix);
        });
        dashInst.instanceMatrix.needsUpdate = true;
        engine.islandsGroup.add(dashInst);
      }

      const propInstances = (template: THREE.Group, transforms: THREE.Matrix4[]) => {
        if (!transforms.length) return;
        template.updateMatrixWorld(true);
        template.traverse((object) => {
          if (!(object instanceof THREE.Mesh)) return;
          const instances = new THREE.InstancedMesh(object.geometry, object.material, transforms.length);
          const matrix = new THREE.Matrix4();
          transforms.forEach((transform, index) => {
            instances.setMatrixAt(index, matrix.multiplyMatrices(transform, object.matrixWorld));
          });
          instances.instanceMatrix.needsUpdate = true;
          engine.propsGroup.add(instances);
        });
      };
      const propTransform = (x: number, z: number, scale: number, rotation: number) => {
        dummy.position.set(x, GROUND_Y, z);
        dummy.scale.setScalar(scale);
        dummy.rotation.set(0, rotation, 0);
        dummy.updateMatrix();
        return dummy.matrix.clone();
      };
      if (tree?.state === 'ready') {
        propInstances(tree.root, treeSpots.map(([x, z, variant]) =>
          propTransform(x, z, 0.88 + (variant % 3) * 0.11, variant * 1.57)));
      } else {
        const crowns = new THREE.InstancedMesh(engine.treeFallbackGeo, engine.treeFallbackLeafMat, treeSpots.length);
        treeSpots.forEach(([tx, tz, variant], i) => {
          addBox(engine.propsGroup, engine.treeFallbackTrunkMat, tx, GROUND_Y + 0.45, tz, 0.16, 0.9, 0.16);
          dummy.position.set(tx, GROUND_Y + 1.15, tz);
          dummy.rotation.set(0, 0, 0);
          dummy.scale.setScalar(0.9 + (variant % 3) * 0.08);
          dummy.updateMatrix();
          crowns.setMatrixAt(i, dummy.matrix);
        });
        crowns.instanceMatrix.needsUpdate = true;
        engine.propsGroup.add(crowns);
      }

      if (lamp?.state === 'ready') {
        propInstances(lamp.root, lampSpots.map(([x, z]) => propTransform(x, z, 0.92, 0)));
      }

      for (const [parent, batch] of boxes) {
        for (const [material, matrices] of batch) {
          const instances = new THREE.InstancedMesh(engine.unitBox, material, matrices.length);
          matrices.forEach((matrix, index) => instances.setMatrixAt(index, matrix));
          instances.instanceMatrix.needsUpdate = true;
          parent.add(instances);
        }
      }
    }

    // 2. Reconcile buildings by real entity UID without reloading unchanged models.
    // Start only on a live transition from a previously visible, placed Pod.
    // Visual churn (cap, re-ranking, search) is never a removal signal.
    for (const [uid, mounted] of engine.buildings) {
      const next = layout.buildingByUid.get(uid);
      const endsHere = ends.has(uid) && mounted.placement.kindNorm === 'pod' &&
        !!mounted.placement.entity.node_name?.trim() &&
        (!next || (next.entity.terminating && next.assetId === mounted.assetId));
      if ((next && (next.assetId !== mounted.assetId || next.islandKey !== mounted.placement.islandKey)) ||
          (mounted.retiring && next && !next.entity.terminating)) {
        engine.motion.cancel(uid);
        mounted.retiring = false;
        if (mounted.instance) mounted.instance.visible = true;
      }
      // An event may arrive before a cold model has finished loading.
      // Never carry a build into Terminating or play a late GLB as a start.
      if (engine.motion.isBuilding(uid) && next &&
          (!next.entity.node_name?.trim() || (next.entity.terminating &&
            (!endsHere || !mounted.instance || !onScreen(mounted))))) {
        engine.motion.cancel(uid);
      }
      if (endsHere && !mounted.placement.entity.terminating && mounted.instance && !mounted.retiring &&
          (!next || next.islandKey === mounted.placement.islandKey) && onScreen(mounted)) {
        mounted.retiring = engine.motion.start(uid, mounted.placement.islandKey, mounted, 'remove', performance.now());
      }
      if (next) continue;
      engine.buildingsGroup.remove(mounted.root);
      engine.buildings.delete(uid);
      mounted.ring.visible = false;
      mounted.pad.visible = false;
      if (endsHere && engine.motion.detach(uid, layout)) continue;
      engine.motion.cancel(uid);
      disposeObjectTree(mounted.root, engine.sharedGeos, engine.sharedMats);
    }

    let failedAsset: string | null = null;
    for (const b of layout.buildings) {
      const existing = engine.buildings.get(b.uid);
      const isSelected = Boolean(selected && b.uid === selected);
      const isTerm = Boolean(b.entity.terminating);

      if (existing) {
        existing.placement = b;
        existing.x = b.x;
        existing.z = b.z;
        existing.roadside = b.z >= b.streetZ ? 1 : -1;
        existing.root.position.set(b.x, GROUND_Y, b.z);
        existing.ring.visible = isSelected;
        existing.pad.visible = isSelected || isTerm;
        existing.pad.material = isTerm ? engine.padTerminatingMat : engine.padSelectedMat;
      } else {

        const root = new THREE.Group();
        root.position.set(b.x, GROUND_Y, b.z);
        root.userData.uid = b.uid;

        const ring = new THREE.Mesh(engine.ringGeo, engine.ringSelectedMat);
        ring.rotation.x = -Math.PI / 2;
        ring.position.y = 0.095;
        ring.visible = isSelected;
        root.add(ring);

        const pad = new THREE.Mesh(engine.unitBox, isTerm ? engine.padTerminatingMat : engine.padSelectedMat);
        pad.position.y = 0.085;
        pad.scale.set(9.7, 0.03, 8.5);
        pad.visible = isSelected || isTerm;
        root.add(pad);

        engine.buildingsGroup.add(root);
        const mounted: MountedBuilding = {
          uid: b.uid,
          assetId: b.assetId,
          root,
          ring,
          pad,
          height: 4.2,
          width: 6.0,
          depth: 5.0,
          roadside: b.z >= b.streetZ ? 1 : -1,
          x: b.x,
          z: b.z,
          placement: b,
        };
        engine.buildings.set(b.uid, mounted);
      }

      const mounted = engine.buildings.get(b.uid)!;
      const hints = b.kindNorm === 'node' ? nodeComponentHints(b.entity, systemPods) : [];
      const template = engine.getTemplate(b.assetId);
      if (template.state === 'failed') failedAsset ??= b.assetId;
      if (template.state === 'ready') {
        let visual = template.root;
        if (assetStyle === 'simple') {
          let compact = engine.compactModels.get(template.root);
          if (!compact) {
            compact = compactOpaqueTemplate(template.root, engine.compactMaterial, engine.sharedGeos);
            engine.compactModels.set(template.root, compact);
          }
          visual = compact;
        }
        if (mounted.instance && (mounted.assetId !== b.assetId || mounted.visualStyle !== assetStyle)) {
          mounted.root.remove(mounted.instance);
          disposeObjectTree(mounted.instance, engine.sharedGeos, engine.sharedMats);
          mounted.instance = undefined;
          mounted.paintKey = undefined;
        }
        mounted.assetId = b.assetId;
        mounted.visualStyle = assetStyle;
        if (!mounted.instance) {
          mounted.instance = visual.clone(true);
          mounted.root.add(mounted.instance);
        }
        const paint = assetStyle === "detailed" ? b.entity.asset : undefined;
        const paintKey = (paint?.accent ?? '') + ':' + (paint?.trim ?? '');
        if (paintKey !== mounted.paintKey) {
          mounted.paintKey = paintKey;
          mounted.instance.children.forEach((child, i) => {
            const source = visual.children[i];
            if (!(child instanceof THREE.Mesh) || !(source instanceof THREE.Mesh)) return;
            child.material = source.material;
            if (!(source.material instanceof THREE.MeshStandardMaterial)) return;
            const label = source.material.name.replace(/\.\d+$/, '');
            const slot = label.split(/\s+/).at(-1);
            const color = slot === 'trim' ? paint?.trim
              : slot === 'accent' || slot === 'tint' || slot === 'amber' || label === 'KV2 route blue' ? paint?.accent
                : undefined;
            if (!color || !/^#[0-9a-f]{6}$/i.test(color)) return;
            const key = source.material.uuid + ':' + color.toLowerCase();
            let material = engine.assetPaint.get(key);
            if (!material && engine.assetPaint.size < MAX_PAINTED_MATERIALS) {
              material = source.material.clone();
              material.color.set(color);
              engine.assetPaint.set(key, material);
              engine.sharedMats.add(material);
            }
            if (material) child.material = material;
          });
        }
        const size = template.bounds.getSize(new THREE.Vector3());
        const center = template.bounds.getCenter(new THREE.Vector3());
        const scale = Math.min(b.scale, (hints.length ? 7 : 9.5) / (size.x || 1), (hints.length ? 5.5 : 8.3) / (size.z || 1));
        const reversed = b.z >= b.streetZ;
        const sign = reversed ? -1 : 1;
        mounted.instance.scale.setScalar(scale);
        mounted.instance.rotation.y = reversed ? Math.PI : 0;
        const modelLift = -template.bounds.min.y * scale;
        mounted.instance.position.set(-sign * center.x * scale, modelLift, -sign * center.z * scale + (hints.length ? sign * 1.0 : 0));
        mounted.height = size.y * scale;
        mounted.width = size.x * scale;
        mounted.depth = size.z * scale;
        if (mounted.retiring) mounted.instance.visible = false;
        if (engine.motion.isBuilding(b.uid)) engine.motion.bind(b.uid, mounted, performance.now());
      }
      if (b.kindNorm === 'pod' && starts.has(b.uid) && b.entity.node_name?.trim() &&
          !isTerm && !mounted.retiring && template.state !== 'failed' && onScreen(mounted)) {
        engine.motion.start(b.uid, b.islandKey, mounted, 'build', performance.now());
      }
      // Decorative components on the Node plot. They are not entities, do not
      // have traffic endpoints, and share the bounded GLB cache.
      if (hints.length) {
        const models = mounted.componentModels ??= new Map();
        const streetSign = b.z >= b.streetZ ? -1 : 1;
        for (const [index, hint] of hints.entries()) {
          const asset = componentAssets[hint.name];
          if (!asset) continue;
          const part = engine.getTemplate(asset);
          if (part.state !== 'ready') continue;
          let model = models.get(hint.name);
          if (!model) {
            model = part.root.clone(true);
            models.set(hint.name, model);
            mounted.root.add(model);
          }
          const bounds = part.bounds.getSize(new THREE.Vector3());
          const center = part.bounds.getCenter(new THREE.Vector3());
          const scale = Math.min(1.65 / (bounds.x || 1), 1.65 / (bounds.z || 1), 2.2 / (bounds.y || 1));
          model.scale.setScalar(scale);
          model.position.set((index - (hints.length - 1) / 2) * 2.1 - center.x * scale,
            -part.bounds.min.y * scale, -streetSign * 3.3 - center.z * scale);
        }
        for (const [name, model] of models) {
          if (!hints.some((hint) => hint.name === name)) {
            mounted.root.remove(model);
            models.delete(name);
          }
        }
      } else if (mounted.componentModels) {
        for (const model of mounted.componentModels.values()) mounted.root.remove(model);
        mounted.componentModels = undefined;
      }
      if (isControlPlaneNode(b.entity)) {
        if (!mounted.beacon) {
          mounted.beacon = new THREE.Mesh(new THREE.OctahedronGeometry(0.74), new THREE.MeshBasicMaterial({ color: 0xffcb61 }));
          mounted.root.add(mounted.beacon);
        }
        mounted.beacon.position.y = mounted.height + 1.2;
      } else if (mounted.beacon) {
        mounted.root.remove(mounted.beacon);
        disposeObjectTree(mounted.beacon);
        mounted.beacon = undefined;
      }
    }
    engine.refreshLamps();
    setAssetError(failedAsset ? `Failed to load model ${failedAsset}.glb` : null);

    // 3. Fit camera on initial non-empty topology or grouping/filter change; keep stable on telemetry.
    if (!engine.initialFitDone && layout.buildings.length > 0) {
      if (engine.fitCamera()) {
        engine.initialFitDone = true;
      }
    }

    engine.requestFrame();
  }, [layout, selected, groupMode, filterKey, assetRevision, baseline, podStarts, podEnds, displayScope, telemetryLive, reducedMotion, paused, systemPods, assetStyle]);

  useEffect(() => {
    const engine = engineRef.current;
    const changed = consumedObservations.current !== observations;
    consumedObservations.current = observations;
    if (!engine) return;
    const positions = JSON.stringify(layout.buildings.map((b) => [b.uid, b.islandKey, b.x, b.z]));
    if (positions !== trafficPositions.current) {
      trafficPositions.current = positions;
      engine.trips.clear();
    }
    // Geometry can legitimately change in the same batch as a brand-new
    // observation. Only a change of view or baseline invalidates that batch.
    const scope = JSON.stringify([baseline, groupMode, filterKey]);
    if (scope !== trafficScope.current || !showTraffic || !telemetryLive || reducedMotion || paused || document.hidden) {
      trafficScope.current = scope;
      engine.trips.clear();
      engine.requestFrame();
      return;
    }
    if (changed && observations?.length) {
      engine.trips.enqueue(layout, observations, performance.now());
      engine.requestFrame();
    }
  }, [layout, observations, telemetryLive, showTraffic, baseline, groupMode, filterKey, reducedMotion, paused]);

  const handleResetView = () => {
    engineRef.current?.fitCamera();
  };

  const disclosureParts: string[] = [];
  if (layout.modelsCapped) {
    disclosureParts.push(`showing ${layout.buildings.length} of ${layout.totalEligibleModels} buildings`);
  }
  if (webglUnavailable) {
    return (
      <div
        style={{
          position: 'relative',
          width: '100%',
          height: '100%',
          overflow: 'auto',
          padding: 20,
          background: 'linear-gradient(180deg, #d8edf0 0%, #c1e0e7 100%)',
          color: '#1e333b',
          fontFamily: 'system-ui, -apple-system, sans-serif',
        }}
      >
        <div
          role="status"
          aria-live="polite"
          style={{
            padding: '12px 16px',
            borderRadius: 10,
            background: '#fbf7ee',
            border: '1px solid #cbbda2',
            marginBottom: 16,
          }}
        >
          <strong>{t("3D WebGL view unavailable.")}</strong> Showing {layout.buildings.length} resources across {layout.islands.length} islands.
          {disclosureParts.length > 0 ? ` Capped view: ${disclosureParts.join(' · ')}.` : ''}
        </div>
        <div style={{ display: 'grid', gap: 12, gridTemplateColumns: 'repeat(auto-fill, minmax(240px, 1fr))' }}>
          {layout.islands.map((isl) => (
            <section
              key={isl.key}
              aria-label={`${isl.title} (${isl.subtitle})`}
              style={{
                padding: 12,
                borderRadius: 10,
                background: '#f7f2e6',
                border: '1px solid #d4c7ad',
              }}
            >
              <div style={{ fontWeight: 700, fontSize: 13, marginBottom: 8 }}>
                {isl.title} <span style={{ fontWeight: 500, color: '#5b6f75', fontSize: 11 }}>· {isl.subtitle}</span>
              </div>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                {isl.buildings.map((b) => {
                  const isSel = selected === b.uid;
                  const alert = podAlert(b.entity);
                  return (
                    <button
                      key={b.uid}
                      type="button"
                      onClick={() => onSelect(b.uid)}
                      aria-pressed={isSel}
                      style={{
                        padding: '5px 8px',
                        fontSize: 12,
                        borderRadius: 6,
                        cursor: 'pointer',
                        border: isSel ? '2px solid #0d9488' : '1px solid #c5b99f',
                        background: isSel ? '#d7f5ef' : '#fffdf8',
                        color: '#1b2e35',
                      }}
                    >
                      {b.entity.name} <small style={{ color: '#5c7078' }}>({b.entity.kind})</small>
                      {alert && <strong className="pod-status" data-pod-alert={alert}>{b.entity.pod_failure || b.entity.phase}</strong>}
                    </button>
                  );
                })}
              </div>
            </section>
          ))}
        </div>
      </div>
    );
  }

  const btnStyle: React.CSSProperties = isMobile
    ? { ...controlBtnStyle, padding: '4px 7px', fontSize: 11 }
    : controlBtnStyle;

  return (
    <div
      style={{
        position: 'relative',
        width: '100%',
        height: '100%',
        overflow: 'hidden',
        background: '#d8edf0',
        fontFamily: 'system-ui, -apple-system, sans-serif',
        userSelect: 'none',
      }}
    >
      <div ref={hostRef} data-asset-style={assetStyle} style={{ position: 'absolute', inset: 0 }} />

      {/* Projected Island & Building Labels */}
      <div
        ref={labelsContainerRef}
        data-motion-paused={paused}
        style={{ position: 'absolute', inset: 0, pointerEvents: 'none', overflow: 'hidden', zIndex: 2 }}
      >
        {layout.islands.map((isl) => (
          <div
            key={isl.key}
            data-island-badge={isl.key}
            ref={(el) => {
              if (el) islandLabelElsRef.current.set(isl.key, el);
              else islandLabelElsRef.current.delete(isl.key);
            }}
            style={{
              position: 'absolute',
              left: 0,
              top: 0,
              visibility: 'hidden',
              willChange: 'transform',
              display: 'grid',
              gridTemplateColumns: !stackIslandRole && controlPlaneIslands.has(isl.key)
                ? 'auto minmax(0, 1fr) auto'
                : 'minmax(0, 1fr) auto',
              alignItems: 'center',
              columnGap: isMobile ? 4 : 6,
              rowGap: 1,
              maxWidth: isMobile ? 'min(166px, calc(100% - 12px))' : 230,
              lineHeight: 1.3,
              padding: isMobile ? '3px 7px' : '4px 9px',
              borderRadius: 999,
              background: 'var(--map-control-bg, #102630)',
              border: '1px solid var(--map-control-border, #75bbae)',
              color: 'var(--map-control-text, #fff)',
              fontSize: isMobile ? 10 : 11,
              fontWeight: 700,
              letterSpacing: '0.03em',
              boxShadow: '0 2px 6px rgba(34, 58, 66, 0.14)',
              whiteSpace: 'nowrap',
              zIndex: 3,
            }}
          >
            {controlPlaneIslands.has(isl.key) && (
              <span className="island-badge-role" style={{ color: 'var(--map-role, #ffcf75)', gridColumn: stackIslandRole ? '1 / -1' : undefined }}>
                {t("Control plane")}
              </span>
            )}
            <span title={isl.title} style={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis' }}>{isl.title}</span>
            <span style={{ fontWeight: 500, fontSize: isMobile ? 9 : 10, color: 'var(--cyan-500, #88e5cd)' }}>
              {resourceKind === 'pod' && isl.key.startsWith('node:')
                ? `${isl.buildings.filter((building) => building.kindNorm === 'pod').length} pods`
                : `${isl.buildings.length} shown`}
            </span>
          </div>
        ))}

        {layout.buildings.map(({ uid, entity }) => {
          const alert = podAlert(entity);
          if (!alert) return null;
          const label = [entity.namespace, entity.name].filter(Boolean).join('/') + ': ' + (entity.pod_failure || entity.phase);
          return (
            <button
              key={uid}
              type="button"
              className="pod-pin"
              data-pod-alert={alert}
              aria-label={label}
              title={label}
              onClick={() => onSelect(uid)}
              ref={(el) => {
                if (el) alertElsRef.current.set(uid, el);
                else alertElsRef.current.delete(uid);
              }}
            >
              <svg aria-hidden="true" width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeLinecap="round">
                {alert === 'crash'
                  ? <path d="M10 4v7 M10 15.5v.1" strokeWidth="3.1" />
                  : <g strokeWidth="1.9"><circle cx="10" cy="10" r="7.6" /><path d="M10 5.6v4.7l3 1.7" /></g>}
              </svg>
            </button>
          );
        })}

        {layout.buildings.map((b) => {
          const isSel = selected === b.uid;
          const isContextOnly = b.kindNorm === 'pod' && !showPodNames && !isSel && !podAlert(b.entity);
          return (
            <button
              key={b.uid}
              type="button"
              onClick={() => onSelect(b.uid)}
              data-building-label={b.uid}
              tabIndex={isContextOnly ? -1 : undefined}
              ref={(el) => {
                if (el) buildingLabelElsRef.current.set(b.uid, el);
                else buildingLabelElsRef.current.delete(b.uid);
              }}
              style={{
                position: 'absolute',
                left: 0,
                top: 0,
                visibility: 'hidden',
                willChange: 'transform',
                pointerEvents: 'auto',
                cursor: 'pointer',
                maxWidth: isMobile ? 124 : 184,
                overflow: 'hidden',
                textAlign: 'center',
                padding: isMobile ? '2px 5px' : '3px 7px',
                borderRadius: 6,
                background: isSel ? 'var(--map-selection-bg, #0d9488)' : 'var(--map-control-bg, rgba(33, 53, 61, 0.86))',
                border: isSel ? '1px solid var(--cyan-500, #99f6e4)' : '1px solid var(--map-control-border, rgba(206, 224, 226, 0.45))',
                color: 'var(--map-control-text, #f8fcfc)',
                fontSize: isMobile ? 10 : 11,
                fontWeight: 600,
                lineHeight: 1.15,
                boxShadow: '0 2px 5px rgba(20, 39, 48, 0.24)',
                whiteSpace: 'nowrap',
                zIndex: isSel ? 4 : 2,
              }}
            >
              <span
                style={{
                  display: 'block',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                  maxWidth: '100%',
                }}
              >
                {b.entity.name}
              </span>
              <small
                style={{
                  display: 'block',
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                  maxWidth: '100%',
                  fontSize: isMobile ? 8 : 9,
                  fontWeight: 500,
                  color: isSel ? 'var(--map-control-text, #ccfbf1)' : 'var(--map-control-text, #b7d4d8)',
                }}
              >
                {b.entity.resource_kind || b.entity.kind}
                {b.entity.asset?.classification_source === "ready_backends" && (" · " + t("Backend asset"))}
                {b.entity.terminating ? ' · ' + t('Terminating') : b.entity.pod_failure || b.entity.phase ? ` · ${b.entity.pod_failure || b.entity.phase}` : ''}
              </small>
            </button>
          );
        })}
      </div>

      {/* Camera controls */}
      <div
        role="toolbar"
        aria-label={t("3D city camera controls")}
        style={{
          position: 'absolute',
          top: isMobile ? 8 : 12,
          right: isMobile ? 8 : 12,
          maxWidth: isMobile ? 'calc(100% - 16px)' : undefined,
          display: 'flex',
          gap: isMobile ? 4 : 6,
          alignItems: 'center',
          justifyContent: 'flex-end',
          flexWrap: 'wrap',
          zIndex: 6,
        }}
      >
        {resourceKind === 'pod' && (
          <button type="button" aria-pressed={showPodNames} onClick={togglePodNames}
            title={mapControlText(language, "podNames.hint")}
            style={showPodNames ? { ...btnStyle, background: '#d1fae5', borderColor: '#78af9b' } : btnStyle}>
            {mapControlText(language, "podNames.label")}
          </button>
        )}
        <button type="button" style={btnStyle} disabled={reducedMotion} aria-pressed={paused}
          title={t("Pause illustrative model motion; it does not represent network traffic")}
          onClick={() => setPaused((value) => !value)}>
          {t(reducedMotion ? "Reduced motion" : paused ? "Resume motion" : "Pause motion")}
        </button>
        <button
          type="button"
          onClick={() => engineRef.current?.zoomBy(1.28)}
          aria-label={t("Zoom in")}
          title={t("Zoom in")}
          style={btnStyle}
        >
          +
        </button>
        <button
          type="button"
          onClick={() => engineRef.current?.zoomBy(1 / 1.28)}
          aria-label={t("Zoom out")}
          title={t("Zoom out")}
          style={btnStyle}
        >
          −
        </button>
        <button
          type="button"
          onClick={handleResetView}
          title={t("Fit isometric camera to cluster islands")}
          style={btnStyle}
        >
          {t(isMobile ? "Reset" : "Reset view")}
        </button>
      </div>

      {/* Accessible Status & Cap Disclosure */}
      {(layout.buildings.length === 0 || disclosureParts.length > 0 || assetError) && (
        <div
          role="status"
          aria-live="polite"
          style={{
            position: 'absolute',
            top: isMobile ? 42 : 12,
            left: isMobile ? 8 : 12,
            maxWidth: isMobile ? 'calc(100% - 16px)' : 'min(460px, calc(100% - 290px))',
            padding: isMobile ? '5px 8px' : '7px 11px',
            borderRadius: 8,
            background: 'var(--map-control-bg, rgba(251, 247, 238, 0.93))',
            border: '1px solid var(--map-control-border, rgba(182, 166, 136, 0.75))',
            color: 'var(--map-control-text, #263a40)',
            fontSize: isMobile ? 10 : 12,
            boxShadow: '0 2px 8px rgba(32, 56, 64, 0.12)',
            zIndex: 6,
          }}
        >
          {layout.buildings.length === 0
            ? t('No matching cluster entities in current view.')
            : disclosureParts.length > 0
              ? `Capped view (${disclosureParts.join(', ')}; prioritizing the selected resource).`
              : null}
          {assetError ? <div style={{ color: '#9a3412', marginTop: 2 }}>{assetError}</div> : null}
        </div>
      )}

    </div>
  );
}

const controlBtnStyle: React.CSSProperties = {
  padding: '6px 10px',
  borderRadius: 7,
  border: '1px solid var(--map-control-border, rgba(173, 157, 128, 0.85))',
  background: 'var(--map-control-bg, rgba(251, 247, 238, 0.94))',
  color: 'var(--map-control-text, #20343b)',
  fontSize: 12,
  fontWeight: 600,
  cursor: 'pointer',
  boxShadow: '0 2px 6px rgba(32, 56, 64, 0.12)',
};
