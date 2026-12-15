import type * as THREE from 'three';

export type Motion = (seconds: number) => void;

export const CONSTRUCTION_DURATION_MS = 2400;
export const MAX_CONCURRENT_CONSTRUCTIONS = 12;

export function constructionHeight(elapsedMs: number): number {
  const t = Math.max(0, Math.min(1, elapsedMs / CONSTRUCTION_DURATION_MS));
  return 0.12 + 0.88 * (t * t * (3 - 2 * t));
}

// Moving parcel IDs stay separate during mesh batching. Each object moves on
// the conveyor authored for it in message-broker.glb, not along a global axis.
export function movingPart(asset: string, name: string) {
  const key = name.toLowerCase().replace(/[^a-z0-9]/g, '');
  if (asset === 'database' && key.startsWith('forktine')) return 'fork';
  if (asset === 'database' && key.startsWith('forklift')) return 'lift';
  if (asset === 'message-broker' && /^messageparcel0?(2[2-5]|3[4-9]|4[0-3])$/.test(key)) {
    return 'parcel:' + Number(key.slice('messageparcel'.length));
  }
  return '';
}

type Point = readonly [x: number, z: number];

// Only animate feed-to-dispatch lanes. The red return conveyor and short
// green stub show staged stock, not packages reversing in the active run.
const belts: readonly (readonly Point[])[] = [
  [[-4, -1.90], [-4, 1.80], [3.72, 1.80]],
  [[-1.1, -2.12], [-1.1, 0.45], [4.12, 0.45]],
  [[1.1, -2.12], [1.1, -1.55], [-3.5, -1.55], [-3.5, 2.40]],
];

function toward(at: Point, other: Point, distance: number): Point {
  const dx = other[0] - at[0], dz = other[1] - at[1];
  const u = distance / Math.hypot(dx, dz);
  return [at[0] + dx * u, at[1] + dz * u];
}

/** Ease around real belt junctions without cutting across unsupported space. */
function roundedBelt(points: readonly Point[]): Point[] {
  const samples: Point[] = [points[0]];
  const radius = 0.17;
  for (let i = 1; i < points.length - 1; i++) {
    const [x, z] = points[i];
    const before = toward(points[i], points[i - 1], radius);
    const after = toward(points[i], points[i + 1], radius);
    for (let n = 0; n <= 8; n++) {
      const t = n / 8, u = 1 - t;
      samples.push([
        u * u * before[0] + 2 * u * t * x + t * t * after[0],
        u * u * before[1] + 2 * u * t * z + t * t * after[1],
      ]);
    }
  }
  samples.push(points[points.length - 1]);
  return samples;
}
const conveyorTracks = belts.map(roundedBelt);

const smooth = (t: number) => {
  const u = Math.max(0, Math.min(1, t));
  return u * u * (3 - 2 * u);
};
const across = (start: number, end: number, time: number) => smooth((time - start) / (end - start));

export function forkliftCycle(seconds: number) {
  const time = seconds % 7.2;
  // Ease in, stop, lift/lower, then back out: the mast/wheels always
  // roll with the tines, and only the tines move vertically.
  return {
    travel: 0.64 * (across(0.0, 1.8, time) - across(5.1, 7.0, time)),
    lift: 0.71 * (across(2.0, 3.2, time) - across(3.9, 4.9, time)),
  };
}

function parcelMotion(part: THREE.Mesh, id: number): Motion | undefined {
  const deck = conveyorTracks[id < 26 ? 0 : id < 38 ? 1 : 2];
  if (!part.geometry.boundingBox) part.geometry.computeBoundingBox();
  const bounds = part.geometry.boundingBox;
  if (!bounds || bounds.isEmpty()) return;
  const x0 = (bounds.min.x + bounds.max.x) * 0.5;
  const base = bounds.min.y;
  const z0 = (bounds.min.z + bounds.max.z) * 0.5;
  let length = 0, offset = 0, nearest = Infinity;
  const segments = deck.slice(1).map(([x, z], i) => {
    const [x1, z1] = deck[i];
    const dx = x - x1, dz = z - z1, distance = Math.hypot(dx, dz);
    const u = Math.max(0, Math.min(1, ((x0 - x1) * dx + (z0 - z1) * dz) / (distance * distance)));
    const gap = Math.hypot(x0 - x1 - u * dx, z0 - z1 - u * dz);
    if (gap < nearest) { nearest = gap; offset = length + u * distance; }
    const from = length;
    length += distance;
    return { x1, z1, dx, dz, distance, from, end: length };
  });
  return seconds => {
    const d = (offset + seconds * 0.68) % length;
    const segment = segments.find(s => d <= s.end) ?? segments[segments.length - 1];
    const u = (d - segment.from) / segment.distance;
    const x = segment.x1 + segment.dx * u;
    const z = segment.z1 + segment.dz * u;
    // Pivot around the parcel's contact patch, not the GLB origin. Rest it
    // on the rollers even at intake/discharge, and turn with the track.
    const scale = 0.9 * smooth(Math.min(d, length - d) / 0.28);
    const sin = segment.dx / segment.distance;
    const cos = segment.dz / segment.distance;
    part.scale.setScalar(scale);
    part.rotation.y = Math.atan2(sin, cos);
    part.position.set(
      x - scale * (cos * x0 + sin * z0),
      base * (1 - scale),
      z - scale * (cos * z0 - sin * x0),
    );
  };
}

export function animateModel(model: THREE.Group): Motion | undefined {
  const parts = model.children.flatMap(part => {
    const motion: unknown = part.userData.motion;
    if (typeof motion !== 'string') return [];
    if (motion.startsWith('parcel:')) {
      const animate = parcelMotion(part as THREE.Mesh, Number(motion.slice(7)));
      return animate ? [animate] : [];
    }
    if (motion !== 'fork' && motion !== 'lift') return [];
    return [(seconds: number) => {
      const { travel, lift } = forkliftCycle(seconds);
      if (motion === 'fork') part.position.set(0, lift, travel);
      else part.position.z = travel;
    }];
  });
  return parts.length ? seconds => { for (const part of parts) part(seconds); } : undefined;
}

export const MAX_WAREHOUSE_ANIMATIONS = 4;
export const MAX_WAREHOUSE_MOTION_SCENE_MODELS = 24;

/** Bounded visual budget. New actors start parked; switching views doesn't replay traffic. */
export class WarehouseMotionBudget<T> {
  private readonly starts = new Map<T, number>();
  private readonly current = new Set<T>();
  beginFrame() { this.current.clear(); }
  get full() { return this.current.size >= MAX_WAREHOUSE_ANIMATIONS; }
  admit(actor: T, now: number): number | undefined {
    if (this.current.has(actor) || this.full) return;
    this.current.add(actor);
    const start = this.starts.get(actor) ?? now;
    this.starts.set(actor, start);
    return now - start;
  }
  finishFrame(park: (actor: T) => void) {
    for (const actor of this.starts.keys()) if (!this.current.has(actor)) {
      this.starts.delete(actor);
      park(actor);
    }
    return this.current.size;
  }
}
