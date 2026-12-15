import * as THREE from 'three';
import { MAX_VISIBLE_MODELS, type CityLayoutResult } from './city-layout';
import { MAX_CONCURRENT_CONSTRUCTIONS } from './city-motion';

export const DISMANTLE_MS = 1150;
export const MAX_DISMANTLES = 6;
export const FOUNDATION = 0.09;

// Lower three storeys, pausing briefly at each lift. Keep a small foundation
// under a real Terminating Pod until the API reports its removal.
export function dismantleHeight(elapsed: number): number {
  const t = Math.max(0, Math.min(1, elapsed / DISMANTLE_MS)) * 3;
  const floor = Math.floor(t);
  const f = Math.min(1, (t - floor) / 0.88);
  return 1 - (1 - FOUNDATION) * (floor + f * f * (3 - 2 * f)) / 3;
}

interface Job {
  started: number;
  island: string;
  root: THREE.Group;
  model: THREE.Group;
  lift: number;
  height: number;
  detached: boolean;
}

// Never keep demolished assets over water, on an occupied lot, or in a
// different island after a layout change. This only scans the bounded map.
function emptyLot(job: Job, layout: CityLayoutResult): boolean {
  const { x, z } = job.root.position;
  const island = layout.islands.find(item => item.key === job.island);
  return !!island && x - 5 >= island.xMin && x + 5 <= island.xMax &&
    z - 4.3 >= island.zMin && z + 4.3 <= island.zMax &&
    !island.buildings.some(b => Math.abs(x - b.x) < 10 && Math.abs(z - b.z) < 8.6);
}

/**
 * One instanced safety frame for all jobs; no per-tick mesh/material creation.
 * A live Pod removal may finish a transition outside the picking group. Retain
 * only its existing model, never an Entity, inventory record, or traffic target.
 */
export class PodDismantling {
  private readonly jobs = new Map<string, Job>();
  private readonly bars: THREE.InstancedMesh;
  private readonly matrix = new THREE.Matrix4();
  private detached = 0;

  constructor(
    private readonly scene: THREE.Scene,
    box: THREE.BoxGeometry,
    material: THREE.Material,
    private readonly release: (root: THREE.Group) => void,
  ) {
    this.bars = new THREE.InstancedMesh(box, material, MAX_DISMANTLES * 4);
    this.bars.instanceMatrix.setUsage(THREE.DynamicDrawUsage);
    this.bars.frustumCulled = false;
    this.bars.visible = false;
    scene.add(this.bars);
  }

  get size(): number { return this.jobs.size; }

  start(uid: string, island: string, root: THREE.Group, model: THREE.Group,
    lift: number, height: number, constructing: number, now: number): boolean {
    if (this.jobs.has(uid) || this.size >= MAX_DISMANTLES ||
        this.size + constructing >= MAX_CONCURRENT_CONSTRUCTIONS) return false;
    this.jobs.set(uid, { island, root, model, height, lift, started: now, detached: false });
    return true;
  }

  detach(uid: string, layout: CityLayoutResult): boolean {
    const job = this.jobs.get(uid);
    if (!job) return false;
    if (layout.buildings.length + this.detached >= MAX_VISIBLE_MODELS || !emptyLot(job, layout)) {
      this.jobs.delete(uid);
      return false;
    }
    job.detached = true;
    this.detached++;
    delete job.root.userData.uid;
    this.scene.add(job.root);
    return true;
  }

  cancel(uid: string): void {
    const job = this.jobs.get(uid);
    if (!job) return;
    this.jobs.delete(uid);
    if (job.detached) {
      this.detached--;
      this.scene.remove(job.root);
      this.release(job.root);
    } else {
      job.model.scale.y = job.model.scale.x;
      job.model.position.y = job.lift;
    }
  }

  reconcile(layout: CityLayoutResult): void {
    for (const [uid, job] of this.jobs) {
      if (!job.detached) continue;
      if (layout.buildings.length + this.detached > MAX_VISIBLE_MODELS ||
          layout.buildingByUid.has(uid) || !emptyLot(job, layout)) this.cancel(uid);
    }
  }

  private beam(x: number, y: number, z: number, w: number, d: number): void {
    this.matrix.makeScale(w, 0.24, d).setPosition(x, y, z);
    this.bars.setMatrixAt(this.bars.count++, this.matrix);
  }

  tick(now: number): boolean {
    this.bars.count = 0;
    for (const [uid, job] of this.jobs) {
      const elapsed = now - job.started;
      const factor = elapsed < DISMANTLE_MS ? dismantleHeight(elapsed) : FOUNDATION;
      job.model.scale.y = job.model.scale.x * factor;
      job.model.position.y = job.lift * factor;
      if (elapsed >= DISMANTLE_MS) {
        if (job.detached) this.cancel(uid);
        else this.jobs.delete(uid);
        continue;
      }
      const { x, y, z } = job.root.position;
      const top = y + job.height * factor + 0.12;
      this.beam(x, top, z - 4.15, 9.9, 0.19);
      this.beam(x, top, z + 4.15, 9.9, 0.19);
      this.beam(x - 4.85, top, z, 0.19, 8.3);
      this.beam(x + 4.85, top, z, 0.19, 8.3);
    }
    this.bars.visible = this.size > 0;
    if (this.bars.visible) this.bars.instanceMatrix.needsUpdate = true;
    return this.bars.visible;
  }

  clear(): void {
    for (const uid of this.jobs.keys()) this.cancel(uid);
    this.bars.visible = false;
  }

  dispose(): void {
    this.clear();
    this.scene.remove(this.bars);
    this.bars.dispose();
  }
}
