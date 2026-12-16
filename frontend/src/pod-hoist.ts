import * as THREE from 'three';

export const ASSEMBLY_MS = 3180;
export const DISMANTLE_MS = 2720;
export const MAX_POD_MOTIONS = 6;
export const MODEL_GRACE_MS = 450;

// Neighboring lot centers are at least 13.5 units apart on X and 9.8 on Z.
export const SITE_HALF_X = 6.69;
export const SITE_HALF_Z = 4.73;
const STAGE_X = -5.65;
const STAGE_Z = -1.66;
const STAGE_DECK = 0.31;
const MAST_X = -5.72;
const MAST_Z = 3.13;
const SPREADER = 0.25;
const FOUNDATION_END = 0.133;
const PARK_START = 0.944;

// Normalized progress within each of the two trips.
const PICKUP_END = 0.175;
const LOWERING_START = 0.610;
const MODULE_RELEASE = 0.815;

const cuts = [0.14, 0.68, 1] as const;

const { clamp, lerp } = THREE.MathUtils;

function beat(value: number, start: number, end: number) {
  const t = clamp((value - start) / (end - start), 0, 1);
  return t * t * (3 - 2 * t);
}

/**
 * One reversible tape: erect the foundation, make two trips from the staging
 * pallet, park the empty hook. Demolition plays this same spatial path back
 * with its own duration, which also makes an interrupted build continuous.
 */
export class HoistPose {
  floor = 0;
  seated = 0;
  cut = 0;
  top = 0;
  cargoX = STAGE_X;
  cargoZ = 0;
  bottom = STAGE_DECK;
  scaleX = 1;
  scaleY = 1;
  scaleZ = 1;
  loaded = false;
  hookX = STAGE_X;
  hookY = 0;
  hookZ = 0;
  boom = 0;
  rig = 0;
  mastZ = 0;
  stageZ = 0;

  set(p: number, height: number, width: number, depth: number, side: number) {
    this.mastZ = MAST_Z * side;
    this.stageZ = STAGE_Z * side;
    this.boom = height + Math.max(3.2, height * 0.54 + 1.9);
    this.rig = beat(p, 0, 0.079) * (1 - beat(p, PARK_START, 1));
    this.loaded = false;
    this.hookX = this.cargoX = STAGE_X;
    this.hookZ = this.cargoZ = this.stageZ;
    const liftHook = this.boom - 0.50;
    this.hookY = liftHook;
    this.bottom = STAGE_DECK;
    this.scaleX = this.scaleY = this.scaleZ = 1;

    if (p < FOUNDATION_END || p >= PARK_START) {
      this.floor = p < FOUNDATION_END ? 0 : 2;
      this.seated = height * (p < FOUNDATION_END ? cuts[0] * beat(p, 0.044, FOUNDATION_END) : 1);
      this.cut = this.top = this.seated;
      return this;
    }

    const step = 2 * (p - FOUNDATION_END) / (PARK_START - FOUNDATION_END);
    this.floor = Math.min(1, Math.floor(step));
    const q = step - this.floor;
    this.cut = cuts[this.floor] * height;
    this.top = cuts[this.floor + 1] * height;
    this.seated = q >= MODULE_RELEASE ? this.top : this.cut;

    const moduleHeight = this.top - this.cut;
    const packedX = Math.min(1, 1.50 / width);
    const packedY = Math.min(1, 0.94 / moduleHeight);
    const packedZ = Math.min(1, 2.12 / depth);
    const packedHeight = moduleHeight * packedY;
    const pickupHook = STAGE_DECK + packedHeight + SPREADER;
    if (q < PICKUP_END) {
      // A packed module is raised onto the deck as the empty spreader lowers,
      // followed by a short hold as it grips. No mid-air spawn.
      this.scaleX = packedX;
      this.scaleY = packedY;
      this.scaleZ = packedZ;
      this.bottom = STAGE_DECK - packedHeight * (1 - beat(q, 0.005, 0.10));
      this.hookY = lerp(liftHook, pickupHook, beat(q, 0, 0.113));
    } else if (q < MODULE_RELEASE) {
      this.loaded = true;
      const swing = beat(q, 0.309, 0.604);
      const open = beat(q, 0.384, 0.609);
      this.cargoX = this.hookX = lerp(STAGE_X, 0, swing);
      this.cargoZ = this.hookZ = lerp(this.stageZ, 0, swing);
      // A packed prefabricated section can fit in the side bay even on a
      // big warehouse lot; it unfolds overhead, not into the next building.
      this.scaleX = Math.min(lerp(packedX, 1, open), (SITE_HALF_X - Math.abs(this.cargoX)) * 2 / width);
      this.scaleY = lerp(packedY, 1, open);
      this.scaleZ = Math.min(lerp(packedZ, 1, open), (SITE_HALF_Z - Math.abs(this.cargoZ)) * 2 / depth);
      const air = this.boom - 0.55 - moduleHeight - SPREADER;
      this.bottom = q < LOWERING_START ? lerp(STAGE_DECK, air, beat(q, PICKUP_END, 0.334))
        : lerp(air, this.cut, beat(q, LOWERING_START, 0.766));
      this.hookY = this.bottom + moduleHeight * this.scaleY + SPREADER;
    } else {
      // The empty hook clears the just-seated cut before slewing back.
      const back = beat(q, 0.860, 1);
      this.hookX = lerp(0, STAGE_X, back);
      this.hookZ = this.stageZ * back;
      this.hookY = lerp(this.top + SPREADER, liftHook, beat(q, MODULE_RELEASE, 0.874));
    }
    return this;
  }
}

/** Two transient copies borrow each GLB's meshes and textures, never its materials. */
export class Section {
  readonly group: THREE.Group;
  private readonly lower = new THREE.Plane(new THREE.Vector3(0, 1, 0));
  private readonly upper = new THREE.Plane(new THREE.Vector3(0, -1, 0));
  private readonly materials = new Map<THREE.Material, THREE.Material>();
  private readonly origin: THREE.Vector3;
  private readonly scale: THREE.Vector3;

  constructor(source: THREE.Group) {
    this.origin = source.position.clone();
    this.scale = source.scale.clone();
    this.group = source.clone();
    const clipped = (source: THREE.Material) => {
      let material = this.materials.get(source);
      if (!material) {
        material = source.clone();
        material.clippingPlanes = [this.lower, this.upper];
        this.materials.set(source, material);
      }
      return material;
    };
    this.group.traverse(child => {
      if (!(child instanceof THREE.Mesh)) return;
      child.material = Array.isArray(child.material) ? child.material.map(clipped) : clipped(child.material);
    });
    this.group.visible = false;
  }

  private show(ground: number, cut: number, top: number, bottom: number,
    x: number, z: number, sx: number, sy: number, sz: number, clipFloor: number) {
    const cap = bottom + (top - cut) * sy;
    this.group.visible = cap > Math.max(bottom, clipFloor) + 0.002;
    if (!this.group.visible) return;
    this.group.position.set(this.origin.x * sx + x, (this.origin.y - cut) * sy + bottom, this.origin.z * sz + z);
    this.group.scale.set(this.scale.x * sx, this.scale.y * sy, this.scale.z * sz);
    this.lower.constant = -(ground + Math.max(bottom, clipFloor)) + 0.0001;
    this.upper.constant = ground + cap + 0.0001;
  }

  seat(ground: number, top: number) {
    this.show(ground, 0, top, 0, 0, 0, 1, 1, 1, 0);
  }

  carry(ground: number, pose: HoistPose) {
    this.show(ground, pose.cut, pose.seated < pose.top ? pose.top : pose.cut,
      pose.bottom, pose.cargoX, pose.cargoZ, pose.scaleX, pose.scaleY, pose.scaleZ,
      pose.loaded ? 0 : STAGE_DECK);
  }

  dispose() {
    this.group.removeFromParent();
    for (const material of this.materials.values()) material.dispose();
    this.materials.clear();
  }
}
const gold = 0xffad2e, pale = 0xffdb84, steel = 0x43535f, decking = 0x70878a, slab = 0x9baaae;
const PARTS_PER_SITE = 56;

/** One draw for foundations, staging bays, tower, booms, hook and slings at all moving lots. */
export class Hoists {
  readonly parts: THREE.InstancedMesh;
  private readonly position = new THREE.Vector3();
  private readonly direction = new THREE.Vector3();
  private readonly up = new THREE.Vector3(0, 1, 0);
  private readonly size = new THREE.Vector3();
  private readonly rotation = new THREE.Quaternion();
  private readonly matrix = new THREE.Matrix4();
  private readonly colour = new THREE.Color();
  constructor(scene: THREE.Scene, box: THREE.BoxGeometry, material: THREE.Material) {
    this.parts = new THREE.InstancedMesh(box, material, MAX_POD_MOTIONS * PARTS_PER_SITE);
    this.parts.count = 0;
    this.parts.instanceMatrix.setUsage(THREE.DynamicDrawUsage);
    this.parts.frustumCulled = false;
    this.parts.visible = false;
    scene.add(this.parts);
  }

  private bar(x: number, y: number, z: number, w: number, h: number, d: number, colour: number) {
    if (w <= 0 || h <= 0 || d <= 0) return;
    this.write(x, y, z, w, h, d, colour, this.rotation.identity());
  }

  private span(ax: number, ay: number, az: number, bx: number, by: number, bz: number, w: number, colour: number) {
    this.direction.set(bx - ax, by - ay, bz - az);
    const length = this.direction.length();
    if (length < 0.002 || w <= 0) return;
    this.rotation.setFromUnitVectors(this.up, this.direction.multiplyScalar(1 / length));
    this.write((ax + bx) / 2, (ay + by) / 2, (az + bz) / 2, w, length, w, colour, this.rotation);
  }

  private write(x: number, y: number, z: number, w: number, h: number, d: number, colour: number, rotation: THREE.Quaternion) {
    if (this.parts.count === this.parts.instanceMatrix.count) return;
    this.matrix.compose(this.position.set(x, y, z), rotation, this.size.set(w, h, d));
    this.parts.setMatrixAt(this.parts.count, this.matrix);
    this.parts.setColorAt(this.parts.count++, this.colour.setHex(colour));
  }

  draw(position: THREE.Vector3, width: number, depth: number, pose: HoistPose) {
    const {x, y, z} = position;
    const r = pose.rig;
    if (r < 0.002) return;
    const w = width / 2 + 0.17;
    const d = depth / 2 + 0.17;
    for (let i = -1; i <= 1; i += 2) {
      for (let j = -1; j <= 1; j += 2) {
        this.bar(x + i * (w - 0.39), y + 0.115, z + j * d, 0.94 * r, 0.13 * r, 0.13, gold);
        this.bar(x + i * w, y + 0.115, z + j * (d - 0.39), 0.13, 0.13 * r, 0.94 * r, gold);
      }
    }
    const px = x + STAGE_X;
    const pz = z + pose.stageZ;
    const deck = STAGE_DECK * r;
    this.bar(px, y + deck / 2, pz, 1.76, deck, 2.54, decking);
    this.bar(px + 0.84, y + deck + 0.035, pz, 0.07, 0.07 * r, 2.44, steel);
    this.bar(px - 0.84, y + deck + 0.035, pz, 0.07, 0.07 * r, 2.44, steel);
    for (let i = -1; i <= 1; i++) {
      this.bar(px + i * 0.52, y + deck + 0.035, pz - 1.15, 0.36, 0.07 * r, 0.19, gold);
      this.bar(px + i * 0.52, y + deck + 0.035, pz + 1.15, 0.36, 0.07 * r, 0.19, gold);
    }

    const mx = x + MAST_X;
    const mz = z + pose.mastZ;
    const top = y + pose.boom * r;
    const gauge = 0.18 * r;
    this.bar(mx, y + 0.12, mz, 1.13, 0.24 * r, 1.13, steel);
    for (let i = -1; i <= 1; i += 2) {
      for (let j = -1; j <= 1; j += 2) {
        this.bar(mx + i * 0.245, (top + y) / 2, mz + j * 0.245, gauge, top - y, gauge, gold);
      }
    }
    const storey = (top - y) / 5;
    for (let n = 0; n < 5; n++) {
      const low = y + n * storey, high = low + storey;
      const s = n % 2 ? -0.245 : 0.245;
      this.span(mx - s, low, mz + 0.245, mx + s, high, mz + 0.245, gauge * 0.66, pale);
      this.span(mx + 0.245, low, mz + s, mx + 0.245, high, mz - s, gauge * 0.66, pale);
    }

    const hx = x + pose.hookX, hz = z + pose.hookZ;
    const reach = Math.hypot(hx - mx, hz - mz);
    const ux = (hx - mx) / reach;
    const uz = (hz - mz) / reach;
    const tip = Math.max(Math.hypot(MAST_X, MAST_Z), Math.hypot(STAGE_X - MAST_X, STAGE_Z - MAST_Z)) + 0.52;
    this.span(mx - ux * 0.86, top, mz - uz * 0.86, mx + tip * ux, top, mz + tip * uz, gauge * 1.36, gold);
    this.span(mx, top + 0.46 * r, mz, mx + tip * ux, top + 0.46 * r, mz + tip * uz, gauge * 0.61, pale);
    // The laced boom and counterweight rotate around the same tower.
    for (let i = 0; i < 5; i++) {
      const a = i * tip / 5, b = (i + 1) * tip / 5;
      this.span(mx + a * ux, top + (i % 2 ? 0.46 * r : 0), mz + a * uz,
        mx + b * ux, top + (i % 2 ? 0 : 0.46 * r), mz + b * uz, gauge * 0.5, pale);
    }
    this.bar(mx - ux * 0.62, top - 0.27 * r, mz - uz * 0.62, 0.64 * r, 0.54 * r, 0.64 * r, steel);
    this.bar(mx, top - 0.33 * r, mz, 0.61 * r, 0.66 * r, 0.65 * r, steel);
    const hook = y + pose.hookY * r;
    this.bar(hx, top - 0.04 * r, hz, 0.40 * r, 0.28 * r, 0.39 * r, steel);
    this.span(hx, top, hz, hx, hook, hz, 0.095 * r, steel);
    this.bar(hx, hook, hz, 0.37 * r, 0.29 * r, 0.37 * r, gold);
    const slingWidth = pose.loaded ? Math.min(width * pose.scaleX * 0.33, 1.46) : 0.46;
    this.bar(hx, hook - 0.12 * r, hz, slingWidth * 2, 0.14 * r, 0.24 * r, steel);
    if (pose.loaded) {
      // The top face of the moving GLB is exactly SPREADER below the hook.
      this.span(hx, hook, hz, hx - slingWidth, hook - SPREADER, hz, 0.08, steel);
      this.span(hx, hook, hz, hx + slingWidth, hook - SPREADER, hz, 0.08, steel);
    }
    if (pose.seated > 0 && pose.floor < 2 && pose.seated < pose.top &&
        (!pose.loaded || pose.bottom - pose.cut > 0.11)) {
      this.bar(x, y + pose.seated - 0.021, z, width * 0.83, 0.075, depth * 0.83, slab);
    }
  }

  commit() {
    this.parts.visible = this.parts.count > 0;
    if (!this.parts.visible) return;
    this.parts.instanceMatrix.needsUpdate = true;
    if (this.parts.instanceColor) this.parts.instanceColor.needsUpdate = true;
  }

  dispose() {
    this.parts.removeFromParent();
    this.parts.dispose();
  }
}
