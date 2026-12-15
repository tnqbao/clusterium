import * as THREE from 'three';
import { MAX_VISIBLE_MODELS, podAlert, type CityLayoutResult } from './city-layout';
import type { Entity } from './live';
import {
  ASSEMBLY_MS, DISMANTLE_MS, MAX_POD_MOTIONS, MODEL_GRACE_MS, SITE_HALF_X, SITE_HALF_Z,
  HoistPose, Hoists, Section,
} from './pod-hoist';

type Action = 'build' | 'remove';
export interface PodVisual {
  root: THREE.Group;
  instance?: THREE.Group;
  width: number;
  depth: number;
  roadside: number;
  height: number;
}

interface Job {
  action: Action;
  started: number;
  island: string;
  root: THREE.Group;
  model?: THREE.Group;
  base?: Section;
  load?: Section;
  height: number;
  width: number;
  depth: number;
  roadside: number;
  detached: boolean;
  clearance: number;
}

// No ghost over water, a replacement, or a plot that moved out of scope.
function emptyLot(job: Job, layout: CityLayoutResult): boolean {
  const { x, z } = job.root.position;
  const island = layout.islands.find(item => item.key === job.island);
  return !!island && x - SITE_HALF_X >= island.xMin && x + SITE_HALF_X <= island.xMax &&
    z - SITE_HALF_Z >= island.zMin && z + SITE_HALF_Z <= island.zMax &&
    !island.buildings.some(b => Math.abs(x - b.x) < 2 * SITE_HALF_X && Math.abs(z - b.z) < 2 * SITE_HALF_Z);
}

// An unready, failed or disappearing Pod never gets a green light from
// elapsed time. No readiness is inferred merely from a Running phase.
export function podLamp(entity: Entity): 'ready' | 'waiting' | undefined {
  if (!entity.node_name?.trim() || entity.terminating || podAlert(entity) === 'crash') return;
  if (entity.phase === 'Pending' || (entity.phase === 'Running' && entity.ready === false)) return 'waiting';
  if (entity.phase === 'Running' && entity.ready === true) return 'ready';
}

function progress(job: Job, now: number) {
  const elapsed = Math.max(0, now - job.started);
  return job.action === 'build' ? Math.min(1, elapsed / ASSEMBLY_MS) : Math.max(0, 1 - elapsed / DISMANTLE_MS);
}

/**
 * One shared budget, no deferred queue. Detached jobs retain a visual only,
 * never an Entity, a picking target or traffic endpoints. The City owns all
 * source resources; this class owns just the temporary clipping materials.
 */
export class PodMotion {
  private readonly jobs = new Map<string, Job>();
  private readonly hoists: Hoists;
  private readonly pose = new HoistPose();
  private detached = 0;

  constructor(
    private readonly scene: THREE.Scene,
    box: THREE.BoxGeometry,
    material: THREE.Material,
    private readonly release: (root: THREE.Group) => void,
  ) {
    this.hoists = new Hoists(scene, box, material);
  }

  get size() { return this.jobs.size; }

  get removing() {
    let count = 0;
    for (const job of this.jobs.values()) if (job.action === 'remove') count++;
    return count;
  }

  // Lift the status pin and name above the boom while it occupies the roof.
  clearance(uid: string) { return this.jobs.get(uid)?.clearance ?? 0; }

  isBuilding(uid: string) { return this.jobs.get(uid)?.action === 'build'; }

  start(uid: string, island: string, visual: PodVisual, action: Action, now: number): boolean {
    const current = this.jobs.get(uid);
    if (current) {
      if (current.detached || current.action === action || current.root !== visual.root || !current.model) return false;
      // A short-lived Pod can terminate while the crane is still lowering a floor.
      const assembled = progress(current, now);
      current.started = now - (action === 'remove' ? (1 - assembled) * DISMANTLE_MS : assembled * ASSEMBLY_MS);
      current.action = action;
      return true;
    }
    if (this.size >= MAX_POD_MOTIONS || (!visual.instance && action === 'remove')) return false;
    const { root, height, width, depth, roadside } = visual;
    this.jobs.set(uid, { island, root, height, width, depth, roadside, action, started: now, detached: false, clearance: 0 });
    this.bind(uid, visual, now);
    return true;
  }

  // Briefly wait for a cold GLB, without showing a crane or a mid-flight
  // model. After the grace window the ordinary static model wins.
  bind(uid: string, visual: PodVisual, now: number) {
    const job = this.jobs.get(uid);
    const model = visual.instance;
    if (!job || !model || job.model || job.root !== visual.root || job.detached) return;
    if (now - job.started > MODEL_GRACE_MS) {
      this.cancel(uid);
      return;
    }
    job.started = now;
    job.roadside = visual.roadside;
    job.height = visual.height;
    job.width = visual.width;
    job.depth = visual.depth;
    job.model = model;
    job.base = new Section(model);
    job.load = new Section(model);
    job.root.add(job.base.group, job.load.group);
    model.visible = false;
  }

  detach(uid: string, layout: CityLayoutResult): boolean {
    const job = this.jobs.get(uid);
    if (!job || job.action !== 'remove' || job.detached ||
        layout.buildings.length + this.detached >= MAX_VISIBLE_MODELS || !emptyLot(job, layout)) return false;
    job.detached = true;
    this.detached++;
    delete job.root.userData.uid;
    this.scene.add(job.root);
    return true;
  }

  cancel(uid: string, finished = false) {
    const job = this.jobs.get(uid);
    if (!job) return;
    this.jobs.delete(uid);
    job.base?.dispose();
    job.load?.dispose();
    if (job.detached) {
      this.detached--;
      this.scene.remove(job.root);
      this.release(job.root);
    } else if (job.model) {
      // The existing amber lot remains selectable until the actual delete.
      job.model.visible = !finished || job.action === 'build';
    }
  }

  reconcile(layout: CityLayoutResult) {
    for (const [uid, job] of this.jobs) {
      if (!job.detached) continue;
      if (layout.buildings.length + this.detached > MAX_VISIBLE_MODELS ||
          layout.buildingByUid.has(uid) || !emptyLot(job, layout)) this.cancel(uid);
    }
  }

  tick(now: number): boolean {
    this.hoists.parts.count = 0;
    for (const [uid, job] of this.jobs) {
      if (!job.model) {
        if (now - job.started > MODEL_GRACE_MS) this.cancel(uid);
        continue;
      }
      const p = progress(job, now);
      if (job.action === 'build' ? p >= 1 : p <= 0) {
        this.cancel(uid, true);
        continue;
      }
      const pose = this.pose.set(p, job.height, job.width, job.depth, job.roadside);
      job.clearance = Math.max(0, pose.boom * pose.rig + 0.59 - job.height);
      const ground = job.root.position.y;
      job.base?.seat(ground, pose.seated);
      job.load?.carry(ground, pose);
      this.hoists.draw(job.root.position, job.width, job.depth, pose);
    }
    this.hoists.commit();
    return this.size > 0;
  }

  clear() {
    for (const uid of this.jobs.keys()) this.cancel(uid);
    this.hoists.parts.visible = false;
  }

  dispose() {
    this.clear();
    this.hoists.dispose();
  }
}
