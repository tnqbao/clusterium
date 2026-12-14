'use client';

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import * as THREE from 'three';
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js';
import { GLTFLoader } from 'three/examples/jsm/loaders/GLTFLoader.js';
import { mergeGeometries } from 'three/examples/jsm/utils/BufferGeometryUtils.js';
import type { Aggregate, Edge, Entity, FlowActivity } from './live';
import { ObservedTrips } from './ObservedTrips';
import { animateModel, CONSTRUCTION_DURATION_MS, constructionHeight, MAX_CONCURRENT_CONSTRUCTIONS, movingPart, type Motion } from './city-motion';
import {
  ALLOWLISTED_ASSET_IDS,
  computeCityLayout,
  isControlPlaneNode,
  nodeComponentHints,
  defaultGroupMode,
  LayoutMemory,
  MAX_VISIBLE_LINES,
  type BuildingPlacement,
  type CityLayoutResult,
  type GroupMode,
  type IslandLayout,
} from './city-layout';

export interface CityProps {
  entities: readonly Entity[];
  edges: readonly Edge[];
  selected: string | null;
  onSelect: (uid: string) => void;
  filterKey?: string;
  initialGroupMode?: GroupMode;
  systemPods?: readonly Entity[];
  observations?: readonly FlowActivity[];
  podStarts?: readonly string[];
  flowEvidence?: readonly Aggregate[];
  telemetryLive?: boolean;
  baseline?: number;
}

const GROUND_Y = 1.615;
const ROAD_Y = 1.72;
const MAX_TREES = 180;
const MAX_LAMPS = 64;
const MAX_ROAD_DASHES = 1536;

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

interface MountedBuilding {
  uid: string;
  assetId: string;
  root: THREE.Group;
  ring: THREE.Mesh;
  pad: THREE.Mesh;
  height: number;
  x: number;
  z: number;
  placement: BuildingPlacement;
  instance?: THREE.Group;
  animate?: Motion;
  beacon?: THREE.Mesh;
  componentModels?: Map<string, THREE.Group>;
  modelLift?: number;
  construction?: { started: number; rig: THREE.Group; arm: THREE.Group };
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
  linksGroup: THREE.Group;
  buildings: Map<string, MountedBuilding>;
  getTemplate: (assetId: string) => Template;
  trips: ObservedTrips;
  sharedGeos: Set<THREE.BufferGeometry>;
  sharedMats: Set<THREE.Material>;
  unitBox: THREE.BoxGeometry;
  ringGeo: THREE.RingGeometry;
  coneGeo: THREE.ConeGeometry;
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
  constructionMat: THREE.MeshStandardMaterial;
  islandSignature: string;
  linkSignature: string;
  bounds: { west: number; east: number; north: number; south: number };
  islands: Array<{ xMin: number; xMax: number; zMin: number; zMax: number }>;
  initialFitDone: boolean;
  fitZoom: number;
  manuallyZoomed: boolean;
  lastFitWidth: number;
  lastGroupMode: GroupMode | null;
  lastFilterKey: string | undefined;
  lastBuildingCount: number;
  needsRender: boolean;
  disposed: boolean;
  fitCamera: () => boolean;
  zoomBy: (factor: number) => void;
  requestFrame: () => void;
}

const EMPTY_SYSTEM_PODS: readonly Entity[] = [];
const componentEvidence = {
  role: 'Expected from node role; runtime health is not measured',
  'observed-pod': 'Pod discovered on this node; not a health check',
  unverified: 'Not verified; may be disabled or use an alternative',
} as const;
const componentAssets: Readonly<Record<string, string>> = {
  kubelet: 'kubelet-depot',
  'kube-proxy': 'kube-proxy-utility',
  'kube-apiserver': 'kube-apiserver',
  etcd: 'etcd-vault',
};

export default function City({ entities, edges, selected, onSelect, filterKey, initialGroupMode, observations, podStarts, flowEvidence, telemetryLive = false, baseline = 0, systemPods = EMPTY_SYSTEM_PODS }: CityProps): React.ReactElement {
  const autoMode = useMemo(() => defaultGroupMode(entities), [entities]);
  const [manualMode, setManualMode] = useState<GroupMode | null>(initialGroupMode ?? null);
  const groupMode: GroupMode = manualMode ?? autoMode;

  const [webglUnavailable, setWebglUnavailable] = useState(false);
  const [assetError, setAssetError] = useState<string | null>(null);
  const [assetRevision, refreshAssets] = useState(0);
  const [reducedMotion, setReducedMotion] = useState(false);
  const [paused, setPaused] = useState(false);
  const [isMobile, setIsMobile] = useState(false);

  const memoryRef = useRef<LayoutMemory | null>(null);
  if (!memoryRef.current) memoryRef.current = new LayoutMemory();

  const layout: CityLayoutResult = useMemo(
    () => computeCityLayout(entities, edges, selected, groupMode, memoryRef.current!, true, flowEvidence),
    [entities, edges, selected, groupMode, flowEvidence],
  );

  const nodeHints = useMemo(() => new Map(layout.islands.map((island) => {
    const node = island.key.startsWith('node:') ? island.buildings.find((building) => building.kindNorm === 'node') : undefined;
    return [island.key, node ? nodeComponentHints(node.entity, systemPods) : []] as const;
  })), [layout, systemPods]);

  const hostRef = useRef<HTMLDivElement | null>(null);
  const labelsContainerRef = useRef<HTMLDivElement | null>(null);
  const islandLabelElsRef = useRef<Map<string, HTMLDivElement>>(new Map());
  const buildingLabelElsRef = useRef<Map<string, HTMLButtonElement>>(new Map());
  const engineRef = useRef<SceneEngine | null>(null);
  const onSelectRef = useRef(onSelect);
  onSelectRef.current = onSelect;
  const layoutRef = useRef(layout);
  layoutRef.current = layout;
  const selectedRef = useRef(selected);
  const telemetryLiveRef = useRef(telemetryLive);
  telemetryLiveRef.current = telemetryLive;
  const consumedObservations = useRef(observations);
  const trafficScope = useRef('');
  const constructionScope = useRef('');
  const consumedStarts = useRef(podStarts);
  const trafficPositions = useRef('');
  selectedRef.current = selected;
  const reducedMotionRef = useRef(reducedMotion);
  reducedMotionRef.current = reducedMotion || paused;

  // Track prefers-reduced-motion.
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)');
    const apply = () => setReducedMotion(mq.matches);
    apply();
    mq.addEventListener('change', apply);
    return () => mq.removeEventListener('change', apply);
  }, []);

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
      let py = (-vec.y * 0.5 + 0.5) * h;

      if (force) {
        px = THREE.MathUtils.clamp(px, boxW / 2 + padX, Math.max(boxW / 2 + padX, w - boxW / 2 - padX));
        py = THREE.MathUtils.clamp(py, boxH + topSafe, Math.max(boxH + topSafe, h - bottomSafe));
      }

      const box = { l: px - boxW / 2, r: px + boxW / 2, t: py - boxH, b: py };
      const outOfSafeBounds = box.l < padX || box.r > w - padX || box.t < topSafe || box.b > h - bottomSafe;
      if (
        !force &&
        (outOfSafeBounds ||
          occupied.some((q) => box.l < q.r + 6 && box.r > q.l - 6 && box.t < q.b + 4 && box.b > q.t - 4))
      ) {
        el.style.visibility = 'hidden';
        return;
      }
      occupied.push(box);
      el.style.transform = `translate3d(${Math.round(px)}px, ${Math.round(py)}px, 0) translate(-50%, -100%)`;
      el.style.visibility = 'visible';
    };

    // 1. Selected building label always gets highest priority.
    if (curSelected) {
      const b = curLayout.buildingByUid.get(curSelected);
      if (b) {
        const mounted = engine.buildings.get(b.uid);
        const y = GROUND_Y + (mounted?.height ?? 4.5) + 0.75;
        place(buildingLabelElsRef.current.get(b.uid), b.x, y, b.z, Math.min(maxLabelW, b.entity.name.length * 7 + 28), 32, true);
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
      );
    }

    // 3. Remaining building labels: at overview with >12 buildings, show island banners + selected only;
    //    reveal extra building labels when zoomed in sufficiently.
    const buildingsCount = curLayout.buildings.length;
    const isZoomedIn = engine.camera.zoom >= Math.max(1.05, engine.fitZoom * 1.35);
    const isDeepZoom = engine.camera.zoom >= Math.max(1.4, engine.fitZoom * 1.8);
    const hideAllExtra = buildingsCount > 12 && !isZoomedIn;

    if (hideAllExtra) {
      for (const b of curLayout.buildings) {
        if (b.uid === curSelected) continue;
        const el = buildingLabelElsRef.current.get(b.uid);
        if (el) el.style.visibility = 'hidden';
      }
      return;
    }

    const placeBuilding = (b: BuildingPlacement) => {
      const el = buildingLabelElsRef.current.get(b.uid);
      const mounted = engine.buildings.get(b.uid);
      const y = GROUND_Y + (mounted?.height ?? 4.2) + 0.55;
      place(el, b.x, y, b.z, Math.min(maxLabelW, b.entity.name.length * 6.6 + 22), 28, false);
    };

    // Prioritize non-pod buildings first, then pods when zoomed deep enough or small cluster.
    for (const b of curLayout.buildings) {
      if (b.uid === curSelected || b.kindNorm === 'pod') continue;
      placeBuilding(b);
    }
    for (const b of curLayout.buildings) {
      if (b.uid === curSelected || b.kindNorm !== 'pod') continue;
      if (buildingsCount > 12 && !isDeepZoom) {
        const el = buildingLabelElsRef.current.get(b.uid);
        if (el) el.style.visibility = 'hidden';
        continue;
      }
      placeBuilding(b);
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
    const linksGroup = new THREE.Group();
    const trafficGroup = new THREE.Group();
    scene.add(islandsGroup, propsGroup, buildingsGroup, linksGroup, trafficGroup);

    const sharedGeos = new Set<THREE.BufferGeometry>([waterGeo]);
    const sharedMats = new Set<THREE.Material>([waterMat]);
    const makeStdMat = (color: number, roughness = 0.86) => {
      const m = new THREE.MeshStandardMaterial({ color, roughness });
      sharedMats.add(m);
      return m;
    };

    const unitBox = new THREE.BoxGeometry(1, 1, 1);
    const ringGeo = new THREE.RingGeometry(3.4, 4.15, 40);
    const coneGeo = new THREE.ConeGeometry(0.42, 1.15, 10);
    coneGeo.rotateX(Math.PI / 2);
    const treeFallbackGeo = new THREE.IcosahedronGeometry(0.78, 0);
    sharedGeos.add(unitBox);
    sharedGeos.add(ringGeo);
    sharedGeos.add(coneGeo);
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
      void loader.loadAsync(`/models/${assetId}.glb`).then((gltf) => {
        if (engine.disposed) {
          disposeObjectTree(gltf.scene);
          return;
        }
        const root = optimizeGltfTemplate(assetId, gltf.scene, sharedGeos, sharedMats);
        disposeObjectTree(gltf.scene, sharedGeos, sharedMats);
        templateCache.set(assetId, { state: 'ready', root, bounds: new THREE.Box3().setFromObject(root) });
        assetsChanged = true;
        engine.requestFrame();
      }).catch(() => {
        if (engine.disposed) return;
        templateCache.set(assetId, { state: 'failed' });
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

    const engine: SceneEngine = {
      renderer,
      scene,
      camera,
      controls,
      buildingsGroup,
      islandsGroup,
      propsGroup,
      linksGroup,
      buildings: new Map(),
      getTemplate,
      trips: new ObservedTrips(trafficGroup, getTemplate),
      sharedGeos,
      sharedMats,
      unitBox,
      ringGeo,
      coneGeo,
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
      constructionMat: makeStdMat(0xf6ad28),
      islandSignature: '',
      linkSignature: '',
      bounds: { west: -40, east: 40, north: -35, south: 35 },
      islands: [],
      initialFitDone: false,
      fitZoom: 1,
      manuallyZoomed: false,
      lastFitWidth: 0,
      lastGroupMode: null,
      lastFilterKey: undefined,
      lastBuildingCount: 0,
      needsRender: true,
      disposed: false,
      fitCamera: () => {
        const w = host.clientWidth;
        const h = host.clientHeight;
        if (!w || !h) return false;

        const b = engine.bounds;
        const target = new THREE.Vector3((b.west + b.east) / 2, GROUND_Y, (b.north + b.south) / 2);
        const camOffset = new THREE.Vector3(96, 134, 124);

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
          const extent = Math.max(halfSpanX, halfSpanY);
          camera.zoom = THREE.MathUtils.clamp(0.86 / extent, controls.minZoom, 1.85);
        } else {
          camera.zoom = 1;
        }

        camera.updateProjectionMatrix();
        runControlsUpdate();
        engine.fitZoom = camera.zoom;
        engine.manuallyZoomed = false;
        engine.lastFitWidth = w;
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
        engine.needsRender = true;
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
          Math.abs(w - engine.lastFitWidth) / engine.lastFitWidth > 0.15
        ) {
          engine.fitCamera();
        }
      }
      engine.requestFrame();
    };

    let lastSelected: string | null = null;
    let pulseUntil = 0;
    let motionTime = 0;
    let previousMotionFrame: number | null = null;
    const tick = (now: number) => {
      rafId = 0;
      if (engine.disposed) return;
      if (assetsChanged) {
        assetsChanged = false;
        refreshAssets((revision) => revision + 1);
      }

      let constructing = false;
      for (const building of engine.buildings.values()) {
        const job = building.construction;
        if (!job) continue;
        const elapsed = now - job.started;
        const done = reducedMotionRef.current || document.hidden || elapsed >= CONSTRUCTION_DURATION_MS;
        const factor = done ? 1 : constructionHeight(elapsed);
        if (building.instance) {
          building.instance.scale.y = building.instance.scale.x * factor;
          building.instance.position.y = (building.modelLift ?? 0) * factor;
        }
        if (done) {
          building.root.remove(job.rig);
          building.construction = undefined;
          buildingLabelElsRef.current.get(building.uid)?.removeAttribute('data-constructing');
        } else {
          job.arm.rotation.y = Math.sin(elapsed / 760) * 0.7;
          constructing = true;
        }
      }

      let hasMotion = false;
      if (!reducedMotionRef.current && !document.hidden) {
        const elapsed = motionTime + (previousMotionFrame === null ? 0 : Math.min(0.05, (now - previousMotionFrame) / 1000));
        for (const building of engine.buildings.values()) {
          if (!building.placement.entity.terminating && building.animate) {
            building.animate(elapsed);
            hasMotion = true;
          }
        }
        if (hasMotion) motionTime = elapsed;
      }
      previousMotionFrame = hasMotion ? now : null;
      const canShowTraffic = telemetryLiveRef.current && !document.hidden && !reducedMotionRef.current;
      const trafficMoving = canShowTraffic ? engine.trips.tick(now) : (engine.trips.clear(), false);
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
      projectOverlayLabels();
      engine.needsRender = false;

      if ((dampingMoved || pulsing || hasMotion || trafficMoving || constructing) && !rafId && !engine.disposed) {
        rafId = window.requestAnimationFrame(tick);
      }
    };

    controls.addEventListener('start', () => {
      engine.manuallyZoomed = true;
    });
    controls.addEventListener('change', () => {
      if (!inControlsUpdate) engine.requestFrame();
    });

    // Raycast building selection on click (with 5px drag guard).
    const raycaster = new THREE.Raycaster();
    const pointer = new THREE.Vector2();
    let downPos: [number, number] | null = null;

    const onPointerDown = (e: PointerEvent) => {
      downPos = [e.clientX, e.clientY];
    };
    const onPointerUp = (e: PointerEvent) => {
      if (!downPos || Math.hypot(e.clientX - downPos[0], e.clientY - downPos[1]) > 5) return;
      const rect = renderer.domElement.getBoundingClientRect();
      if (!rect.width || !rect.height) return;
      pointer.set(((e.clientX - rect.left) / rect.width) * 2 - 1, -((e.clientY - rect.top) / rect.height) * 2 + 1);
      raycaster.setFromCamera(pointer, camera);
      const hits = raycaster.intersectObjects(buildingsGroup.children, true);
      for (const hit of hits) {
        let cur: THREE.Object3D | null = hit.object;
        while (cur && !cur.userData?.uid) cur = cur.parent;
        if (cur?.userData?.uid) {
          onSelectRef.current(String(cur.userData.uid));
          return;
        }
      }
    };

    renderer.domElement.addEventListener('pointerdown', onPointerDown);
    renderer.domElement.addEventListener('pointerup', onPointerUp);

    const ro = new ResizeObserver(resize);
    ro.observe(host);
    const onVisibilityChange = () => {
      if (document.hidden) engine.trips.clear();
      engine.requestFrame();
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    engineRef.current = engine;
    resize();

    return () => {
      engine.disposed = true;
      engineRef.current = null;
      if (rafId) window.cancelAnimationFrame(rafId);
      ro.disconnect();
      document.removeEventListener('visibilitychange', onVisibilityChange);
      renderer.domElement.removeEventListener('pointerdown', onPointerDown);
      renderer.domElement.removeEventListener('pointerup', onPointerUp);
      controls.dispose();
      engine.trips.dispose();

      disposeObjectTree(islandsGroup, sharedGeos, sharedMats);
      disposeObjectTree(propsGroup, sharedGeos, sharedMats);
      disposeObjectTree(buildingsGroup, sharedGeos, sharedMats);
      disposeObjectTree(linksGroup, sharedGeos, sharedMats);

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

  // Wake render when reducedMotion changes.
  useEffect(() => {
    engineRef.current?.requestFrame();
  }, [reducedMotion, paused]);

  // Reconcile islands, town roads/trees, buildings, and observed/inferred/declared links on telemetry updates.
  useEffect(() => {
    const engine = engineRef.current;
    if (!engine || engine.disposed) return;

    const key = JSON.stringify([baseline, groupMode, filterKey]);
    const sameScope = key === constructionScope.current;
    const freshStarts = consumedStarts.current !== podStarts;
    constructionScope.current = key;
    consumedStarts.current = podStarts;
    const allowConstruction = sameScope && telemetryLive && !reducedMotion && !paused && !document.hidden;
    const starts = new Set(allowConstruction && freshStarts ? podStarts : []);
    let constructions = 0;
    for (const building of engine.buildings.values()) {
      if (!building.construction) continue;
      if (allowConstruction) { constructions++; continue; }
      building.root.remove(building.construction.rig);
      building.construction = undefined;
      if (building.instance) {
        building.instance.scale.y = building.instance.scale.x;
        building.instance.position.y = building.modelLift ?? 0;
      }
      buildingLabelElsRef.current.get(building.uid)?.removeAttribute('data-constructing');
    }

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
      const addRoad = (x1: number, z1: number, x2: number, z2: number, width = 3.5) => {
        const dx = x2 - x1;
        const dz = z2 - z1;
        const len = Math.hypot(dx, dz);
        if (len < 0.05) return;
        const cx = (x1 + x2) / 2;
        const cz = (z1 + z2) / 2;
        const angle = Math.atan2(dx, dz);
        addBox(engine.islandsGroup, engine.curbMat, cx, ROAD_Y - 0.14, cz, width + 0.65, 0.16, len + 0.2, angle);
        addBox(engine.islandsGroup, engine.roadMat, cx, ROAD_Y - 0.045, cz, width, 0.09, len, angle);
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

        for (const st of isl.streets) {
          addRoad(st.xMin, st.z, st.xMax, st.z, 3.5);
          const span = st.xMax - st.xMin;
          const midX = (st.xMin + st.xMax) / 2;
          addBox(engine.islandsGroup, engine.plazaMat, midX, GROUND_Y + 0.04, st.z - 2.45, span, 0.07, 0.78);
          addBox(engine.islandsGroup, engine.plazaMat, midX, GROUND_Y + 0.04, st.z + 2.45, span, 0.07, 0.78);
          if (lampSpots.length < MAX_LAMPS) lampSpots.push([st.xMin + 1.2, st.z - 2.5]);
          if (treeSpots.length < MAX_TREES) treeSpots.push([st.xMax + 1.1, st.z - 2.6, isl.seed % 3]);
        }

        if (isl.hasCrossAvenue && isl.streets.length >= 2) {
          const zStart = isl.streets[0].z;
          const zEnd = isl.streets[isl.streets.length - 1].z;
          addRoad(isl.avenueX, zStart, isl.avenueX, zEnd, 3.7);
        }

        for (const b of isl.buildings) {
          addBox(engine.islandsGroup, engine.shadowMat, b.x + 0.18, GROUND_Y + 0.015, b.z + 0.16, 9.8, 0.025, 8.6);
          addBox(engine.islandsGroup, engine.plazaMat, b.x, GROUND_Y + 0.038, b.z, 9.5, 0.07, 8.3);

          const dir = b.z < b.streetZ ? 1 : -1;
          const apronStart = b.z + dir * 4.15;
          const apronEnd = b.streetZ - dir * 2.05;
          const apronLen = Math.abs(apronEnd - apronStart);
          if (apronLen > 0.2) {
            addBox(
              engine.islandsGroup,
              engine.drivewayMat,
              b.x,
              GROUND_Y + 0.055,
              (apronStart + apronEnd) / 2,
              2.5,
              0.055,
              apronLen + 0.15,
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
    const activeUids = new Set(layout.buildings.map((b) => b.uid));
    for (const [uid, mounted] of [...engine.buildings.entries()]) {
      const nextPlacement = layout.buildingByUid.get(uid);
      if (!activeUids.has(uid) || (nextPlacement && nextPlacement.assetId !== mounted.assetId)) {
        engine.buildingsGroup.remove(mounted.root);
        disposeObjectTree(mounted.root, engine.sharedGeos, engine.sharedMats);
        engine.buildings.delete(uid);
      }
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
          x: b.x,
          z: b.z,
          placement: b,
        };
        engine.buildings.set(b.uid, mounted);
      }

      const mounted = engine.buildings.get(b.uid)!;
      const hints = b.kindNorm === 'node' ? nodeHints.get(b.islandKey) ?? [] : [];
      const template = engine.getTemplate(b.assetId);
      if (template.state === 'failed') failedAsset ??= b.assetId;
      if (template.state === 'ready') {
        if (!mounted.instance) {
          mounted.instance = template.root.clone(true);
          mounted.root.add(mounted.instance);
          mounted.animate = animateModel(mounted.instance);
        }
        const size = template.bounds.getSize(new THREE.Vector3());
        const center = template.bounds.getCenter(new THREE.Vector3());
        const scale = Math.min(b.scale, (hints.length ? 7 : 9.5) / (size.x || 1), (hints.length ? 5.5 : 8.3) / (size.z || 1));
        const reversed = b.z >= b.streetZ;
        const sign = reversed ? -1 : 1;
        mounted.instance.scale.setScalar(scale);
        mounted.instance.rotation.y = reversed ? Math.PI : 0;
        mounted.modelLift = -template.bounds.min.y * scale;
        mounted.instance.position.set(-sign * center.x * scale, mounted.modelLift, -sign * center.z * scale + (hints.length ? sign * 1.0 : 0));
        mounted.height = size.y * scale;
      }
      if (b.kindNorm === 'pod' && starts.has(b.uid) && !mounted.construction && constructions < MAX_CONCURRENT_CONSTRUCTIONS) {
        const rig = new THREE.Group();
        const arm = new THREE.Group();
        rig.position.set(3.0, 0, -1.9);
        arm.position.y = 4.4;
        const bar = (parent: THREE.Group, x: number, y: number, z: number, w: number, h: number, d: number) => {
          const mesh = new THREE.Mesh(engine.unitBox, engine.constructionMat);
          mesh.position.set(x, y, z);
          mesh.scale.set(w, h, d);
          parent.add(mesh);
        };
        bar(rig, 0, 2.2, 0, 0.38, 4.4, 0.38);
        bar(rig, 0, 0.13, 0, 1.0, 0.26, 1.0);
        bar(arm, -1.2, 0, 0, 4.4, 0.27, 0.33);
        bar(arm, -2.7, -0.62, 0, 0.08, 1.24, 0.08);
        bar(arm, -2.7, -1.26, 0, 0.48, 0.1, 0.35);
        rig.add(arm);
        mounted.root.add(rig);
        mounted.construction = { started: performance.now(), rig, arm };
        buildingLabelElsRef.current.get(b.uid)?.setAttribute('data-constructing', 'true');
        constructions++;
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
    setAssetError(failedAsset ? `Failed to load model ${failedAsset}.glb` : null);

    // 3. Fit camera on initial non-empty topology or grouping/filter change; keep stable on telemetry.
    if (!engine.initialFitDone && layout.buildings.length > 0) {
      if (engine.fitCamera()) {
        engine.initialFitDone = true;
      }
    }

    // 4. Rebuild observed / inferred / declared links with distinct geometry and styling.
    const nextLinkSig = `${selected || ''}|${layout.links
      .map((l) => {
        const a = layout.buildingByUid.get(l.fromUid)!;
        const b = layout.buildingByUid.get(l.toUid)!;
        const ha = (engine.buildings.get(l.fromUid)?.height ?? 4.2).toFixed(1);
        const hb = (engine.buildings.get(l.toUid)?.height ?? 4.2).toFixed(1);
        return `${l.id}:${l.tier}:${a.x.toFixed(1)},${a.z.toFixed(1)},${ha}->${b.x.toFixed(1)},${b.z.toFixed(1)},${hb}:${l.lateralOffset}`;
      })
      .join(';')}`;

    if (nextLinkSig !== engine.linkSignature) {
      engine.linkSignature = nextLinkSig;
      disposeObjectTree(engine.linksGroup, engine.sharedGeos, engine.sharedMats);
      engine.linksGroup.clear();

      const hasActiveSelection = Boolean(selected && layout.buildingByUid.has(selected));

      for (const link of layout.links) {
        const fromB = layout.buildingByUid.get(link.fromUid);
        const toB = layout.buildingByUid.get(link.toUid);
        if (!fromB || !toB) continue;

        const hA = engine.buildings.get(link.fromUid)?.height ?? 4.0;
        const hB = engine.buildings.get(link.toUid)?.height ?? 4.0;
        const start = new THREE.Vector3(fromB.x, GROUND_Y + Math.min(6.5, hA * 0.85) + 0.5, fromB.z);
        const end = new THREE.Vector3(toB.x, GROUND_Y + Math.min(6.5, hB * 0.85) + 0.5, toB.z);
        const dist = start.distanceTo(end);
        if (dist < 0.2) continue;

        const mid = start.clone().lerp(end, 0.5);
        const dirXZ = new THREE.Vector2(end.x - start.x, end.z - start.z);
        if (dirXZ.lengthSq() > 0.001 && link.lateralOffset !== 0) {
          dirXZ.normalize();
          mid.x += -dirXZ.y * link.lateralOffset;
          mid.z += dirXZ.x * link.lateralOffset;
        }

        const tierLift = link.tier === 'observed' ? 0.24 : link.tier === 'inferred' ? 0.17 : 0.11;
        mid.y = Math.max(start.y, end.y) + Math.min(18, Math.max(2.4, dist * tierLift));

        const curve = new THREE.QuadraticBezierCurve3(start, mid, end);
        const dimmed = hasActiveSelection && !link.highlighted;

        if (link.tier === 'observed') {
          const radius = link.highlighted ? 0.23 : 0.15;
          const color = link.highlighted ? 0x06b6d4 : 0x0d9488;
          const opacity = dimmed ? 0.28 : 0.94;
          const tubeGeo = new THREE.TubeGeometry(curve, 28, radius, 6, false);
          const tubeMat = new THREE.MeshBasicMaterial({ color, transparent: true, opacity });
          engine.linksGroup.add(new THREE.Mesh(tubeGeo, tubeMat));

          const arrowMat = new THREE.MeshBasicMaterial({ color, transparent: true, opacity });
          const cone = new THREE.Mesh(engine.coneGeo, arrowMat);
          const pt = curve.getPoint(0.76);
          const tan = curve.getTangent(0.76);
          cone.position.copy(pt);
          cone.lookAt(pt.clone().add(tan));
          cone.scale.setScalar(link.highlighted ? 1.25 : 0.95);
          engine.linksGroup.add(cone);
        } else if (link.tier === 'inferred') {
          const color = link.highlighted ? 0xf59e0b : 0xd97706;
          const opacity = dimmed ? 0.24 : link.highlighted ? 0.95 : 0.82;
          const pts = curve.getPoints(32);
          const lineGeo = new THREE.BufferGeometry().setFromPoints(pts);
          const lineMat = new THREE.LineDashedMaterial({
            color,
            dashSize: 1.85,
            gapSize: 1.0,
            transparent: true,
            opacity,
          });
          const line = new THREE.Line(lineGeo, lineMat);
          line.computeLineDistances();
          engine.linksGroup.add(line);

          const cone = new THREE.Mesh(engine.coneGeo, new THREE.MeshBasicMaterial({ color, transparent: true, opacity }));
          const pt = curve.getPoint(0.74);
          const tan = curve.getTangent(0.74);
          cone.position.copy(pt);
          cone.lookAt(pt.clone().add(tan));
          cone.scale.setScalar(0.82);
          engine.linksGroup.add(cone);
        } else {
          const color = link.highlighted ? 0x3b82f6 : 0x52657a;
          const opacity = dimmed ? 0.16 : link.highlighted ? 0.88 : 0.5;
          const pts = curve.getPoints(26);
          const lineGeo = new THREE.BufferGeometry().setFromPoints(pts);
          const lineMat = new THREE.LineDashedMaterial({
            color,
            dashSize: 0.65,
            gapSize: 0.78,
            transparent: true,
            opacity,
          });
          const line = new THREE.Line(lineGeo, lineMat);
          line.computeLineDistances();
          engine.linksGroup.add(line);

          const cone = new THREE.Mesh(engine.coneGeo, new THREE.MeshBasicMaterial({ color, transparent: true, opacity }));
          const pt = curve.getPoint(0.72);
          const tan = curve.getTangent(0.72);
          cone.position.copy(pt);
          cone.lookAt(pt.clone().add(tan));
          cone.scale.setScalar(0.66);
          engine.linksGroup.add(cone);
        }
      }
    }

    engine.requestFrame();
  }, [layout, selected, groupMode, filterKey, assetRevision, nodeHints, baseline, podStarts, telemetryLive, reducedMotion, paused]);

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
    if (scope !== trafficScope.current || !telemetryLive || reducedMotion || paused || document.hidden) {
      trafficScope.current = scope;
      engine.trips.clear();
      engine.requestFrame();
      return;
    }
    if (changed && observations?.length) {
      engine.trips.enqueue(layout, observations, performance.now());
      engine.requestFrame();
    }
  }, [layout, observations, telemetryLive, baseline, groupMode, filterKey, reducedMotion, paused]);

  const handleToggleGroupMode = () => {
    const next: GroupMode = groupMode === 'node' ? 'namespace' : 'node';
    setManualMode(next);
    if (engineRef.current) {
      engineRef.current.initialFitDone = false;
    }
  };

  const handleResetView = () => {
    engineRef.current?.fitCamera();
  };

  const disclosureParts: string[] = [];
  if (layout.modelsCapped) {
    disclosureParts.push(`showing ${layout.buildings.length} of ${layout.totalEligibleModels} buildings`);
  }
  if (layout.linesCapped) {
    disclosureParts.push(`showing ${MAX_VISIBLE_LINES} of ${layout.totalEligibleLines} links`);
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
          <strong>3D WebGL view unavailable</strong> — rendering accessible island topology directory ({layout.buildings.length}{' '}
          buildings across {layout.islands.length} islands, {layout.links.length} links: {layout.tierCounts.observed} observed,{' '}
          {layout.tierCounts.inferred} inferred, {layout.tierCounts.declared} declared).
          {disclosureParts.length > 0 ? ` Capped view: ${disclosureParts.join(' · ')}.` : ''}
        </div>
        <button type="button" onClick={handleToggleGroupMode} style={{ marginBottom: 12 }}>
          {groupMode === 'node' ? 'Group by namespace' : 'Group by node'}
        </button>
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
                {nodeHints.get(isl.key)?.map(({ name, evidence }) => (
                  <small key={name} title={componentEvidence[evidence]} style={{ display: 'block', fontWeight: 500 }}>
                    {name} · {evidence === 'observed-pod' ? 'Pod discovered' : evidence === 'role' ? 'Expected' : 'Unverified'}
                  </small>
                ))}
              </div>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                {isl.buildings.map((b) => {
                  const isSel = selected === b.uid;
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
      <div ref={hostRef} style={{ position: 'absolute', inset: 0 }} />

      {/* Projected Island & Building Labels */}
      <div
        ref={labelsContainerRef}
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
              display: 'flex',
              alignItems: 'center',
              gap: isMobile ? 4 : 6,
              maxWidth: isMobile ? 166 : 230,
              lineHeight: 1.3,
              padding: isMobile ? '3px 7px' : '4px 9px',
              borderRadius: 999,
              background: '#102630',
              border: '1px solid #75bbae',
              color: '#ffffff',
              fontSize: isMobile ? 10 : 11,
              fontWeight: 700,
              letterSpacing: '0.03em',
              boxShadow: '0 2px 6px rgba(34, 58, 66, 0.14)',
              whiteSpace: 'nowrap',
              zIndex: 3,
            }}
          >
            {isl.buildings.some((b) => isControlPlaneNode(b.entity)) && (
              <span aria-label="Control plane" style={{ color: '#ffcf75', flexShrink: 0 }}>CP</span>
            )}
            <span style={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis' }}>{isl.title}</span>
            <span style={{ flexShrink: 0, fontWeight: 500, fontSize: isMobile ? 9 : 10, color: '#88e5cd' }}>
              {isl.key.startsWith('node:')
                ? `${isl.buildings.filter((building) => building.kindNorm === 'pod').length} pods`
                : `${isl.buildings.length} shown`}
            </span>
          </div>
        ))}

        {layout.buildings.map((b) => {
          const isSel = selected === b.uid;
          return (
            <button
              key={b.uid}
              type="button"
              onClick={() => onSelect(b.uid)}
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
                background: isSel ? 'rgba(13, 148, 136, 0.96)' : 'rgba(33, 53, 61, 0.86)',
                border: isSel ? '1px solid #99f6e4' : '1px solid rgba(206, 224, 226, 0.45)',
                color: '#f8fcfc',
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
                  color: isSel ? '#ccfbf1' : '#b7d4d8',
                }}
              >
                {b.entity.resource_kind || b.entity.kind}
                {b.entity.terminating ? ' · Terminating' : b.entity.phase ? ` · ${b.entity.phase}` : ''}
              </small>
            </button>
          );
        })}
      </div>

      {/* Camera & Island Grouping Controls */}
      <div
        role="toolbar"
        aria-label="3D city camera and grouping controls"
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
        <button type="button" style={btnStyle} disabled={reducedMotion} aria-pressed={paused}
          title="Pause illustrative model motion; it does not represent network traffic"
          onClick={() => setPaused((value) => !value)}>
          {reducedMotion ? 'Reduced motion' : paused ? 'Resume motion' : 'Pause motion'}
        </button>
        <button
          type="button"
          onClick={handleToggleGroupMode}
          title="Switch island grouping between Kubernetes Node and Namespace"
          style={btnStyle}
        >
          {isMobile
            ? `Islands: ${groupMode === 'node' ? 'Node' : 'NS'}`
            : `Islands: ${groupMode === 'node' ? 'By Node' : 'By Namespace'}`}
        </button>
        <button
          type="button"
          onClick={() => engineRef.current?.zoomBy(1.28)}
          aria-label="Zoom in"
          title="Zoom in"
          style={btnStyle}
        >
          +
        </button>
        <button
          type="button"
          onClick={() => engineRef.current?.zoomBy(1 / 1.28)}
          aria-label="Zoom out"
          title="Zoom out"
          style={btnStyle}
        >
          −
        </button>
        <button
          type="button"
          onClick={handleResetView}
          title="Fit isometric camera to cluster islands"
          style={btnStyle}
        >
          {isMobile ? 'Reset' : 'Reset view'}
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
            background: 'rgba(251, 247, 238, 0.93)',
            border: '1px solid rgba(182, 166, 136, 0.75)',
            color: '#263a40',
            fontSize: isMobile ? 10 : 12,
            boxShadow: '0 2px 8px rgba(32, 56, 64, 0.12)',
            zIndex: 6,
          }}
        >
          {layout.buildings.length === 0
            ? 'No matching cluster entities in current view.'
            : disclosureParts.length > 0
              ? `Capped view (${disclosureParts.join(', ')}; prioritizing selected and observed topology).`
              : null}
          {assetError ? <div style={{ color: '#9a3412', marginTop: 2 }}>{assetError}</div> : null}
        </div>
      )}

      {/* Link Origin Legend */}
      <div
        aria-label="Topology link styling legend"
        style={{
          position: 'absolute',
          bottom: isMobile ? 8 : 12,
          left: isMobile ? 8 : 12,
          maxWidth: isMobile ? 'calc(100% - 16px)' : undefined,
          display: 'flex',
          gap: isMobile ? 8 : 12,
          alignItems: 'center',
          flexWrap: 'wrap',
          padding: isMobile ? '4px 8px' : '6px 12px',
          borderRadius: 8,
          background: 'rgba(251, 247, 238, 0.92)',
          border: '1px solid rgba(182, 166, 136, 0.75)',
          color: '#253940',
          fontSize: isMobile ? 10 : 11,
          fontWeight: 600,
          boxShadow: '0 2px 8px rgba(32, 56, 64, 0.12)',
          zIndex: 6,
        }}
      >
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
          <i style={{ width: 16, height: 3, borderRadius: 2, background: '#0d9488', display: 'inline-block' }} />
          Observed ({layout.tierCounts.observed})
        </span>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
          <i style={{ width: 16, height: 0, borderTop: '2.5px dashed #d97706', display: 'inline-block' }} />
          Inferred ({layout.tierCounts.inferred})
        </span>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
          <i style={{ width: 16, height: 0, borderTop: '2px dotted #52657a', display: 'inline-block' }} />
          Declared ({layout.tierCounts.declared})
        </span>
      </div>
    </div>
  );
}

const controlBtnStyle: React.CSSProperties = {
  padding: '6px 10px',
  borderRadius: 7,
  border: '1px solid rgba(173, 157, 128, 0.85)',
  background: 'rgba(251, 247, 238, 0.94)',
  color: '#20343b',
  fontSize: 12,
  fontWeight: 600,
  cursor: 'pointer',
  boxShadow: '0 2px 6px rgba(32, 56, 64, 0.12)',
};
