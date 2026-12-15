import * as THREE from 'three';

export const ASSEMBLY_MS = 800;
export const DISMANTLE_MS = 650;
export const MAX_POD_MOTIONS = 6;

const ease = (v: number) => {
  const t = Math.min(1, Math.max(0, v));
  return t * t * (3 - 2 * t);
};

// Work in units of assembled height. Reversing the clock during a fast
// create/delete continues from the exact same pose, not a finished tower.
const cuts = [0, 0.34, 0.73, 1] as const;
export class HoistPose {
  floor = 0;
  seated = 0;
  top = 0;
  lift = 0;
  hook = 0;
  frame = 0;
  rig = 0;
  set(progress: number, height: number) {
    const step = THREE.MathUtils.clamp((progress - 0.1) / 0.27, 0, 3);
    this.floor = Math.min(2, Math.floor(step));
    const phase = step - this.floor;
    this.seated = cuts[this.floor] * height;
    const full = cuts[this.floor + 1] * height;
    this.top = THREE.MathUtils.lerp(this.seated, full, ease(phase / 0.28));
    const travel = THREE.MathUtils.clamp(height * 0.46, 1.7, 3.2);
    this.lift = (1 - ease(phase / 0.82)) * travel;
    // After each landing, return the hook to the next pick-up point.
    this.hook = this.top + this.lift + (this.floor < 2 ? travel * ease((phase - 0.82) / 0.18) : 0);
    this.frame = ease(progress / 0.15) * (1 - ease((progress - 0.7) / 0.21));
    this.rig = ease(progress / 0.09) * (1 - ease((progress - 0.91) / 0.09));
    return this;
  }
}

// Keep all authored meshes, textures, accent overrides, normals and pivots.
// Only the seated section and the one in transit are ever drawn; each has
// its own two WORLD-space planes. Never mutate a cached GLB material.
export class Section {
  readonly group: THREE.Group;
  private readonly lower = new THREE.Plane(new THREE.Vector3(0, 1, 0));
  private readonly upper = new THREE.Plane(new THREE.Vector3(0, -1, 0));
  private readonly materials = new Map<THREE.Material, THREE.Material>();
  private readonly baseY: number;

  constructor(source: THREE.Group) {
    this.baseY = source.position.y;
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

  show(ground: number, bottom: number, top: number, lift: number) {
    this.group.visible = top > bottom;
    this.group.position.y = this.baseY + lift;
    this.lower.constant = -(ground + bottom + lift) + 0.0001;
    this.upper.constant = ground + top + lift + 0.0001;
  }

  dispose() {
    this.group.removeFromParent();
    for (const material of this.materials.values()) material.dispose();
    this.materials.clear();
  }
}

const gold = 0xffb630, pale = 0xffde85, steel = 0x384655, slab = 0x9baaae;
const PARTS_PER_SITE = 32;

// One draw call for all work sites: footprint corners, a braced tower,
// counterweight, cable, hook and moving spreader. The boom stays over the
// centre of the model; it never sweeps sideways through a neighbouring lot.
export class Hoists {
  readonly parts: THREE.InstancedMesh;
  private readonly matrix = new THREE.Matrix4();
  private readonly scale = new THREE.Matrix4();
  private readonly colour = new THREE.Color();
  constructor(scene: THREE.Scene, box: THREE.BoxGeometry, material: THREE.Material) {
    this.parts = new THREE.InstancedMesh(box, material, MAX_POD_MOTIONS * PARTS_PER_SITE);
    this.parts.count = 0;
    this.parts.instanceMatrix.setUsage(THREE.DynamicDrawUsage);
    this.parts.frustumCulled = false;
    this.parts.visible = false;
    scene.add(this.parts);
  }

  private bar(x: number, y: number, z: number, w: number, h: number, d: number, colour: number, angle = 0) {
    if (w <= 0 || h <= 0 || d <= 0) return;
    this.matrix.makeRotationZ(angle).multiply(this.scale.makeScale(w, h, d)).setPosition(x, y, z);
    this.parts.setMatrixAt(this.parts.count, this.matrix);
    this.parts.setColorAt(this.parts.count++, this.colour.setHex(colour));
  }

  draw(position: THREE.Vector3, height: number, width: number, depth: number, pose: HoistPose) {
    const {x, y, z} = position;
    const w = Math.min(4.82, width / 2 + 0.20);
    const d = Math.min(4.25, depth / 2 + 0.20);
    const r = pose.rig;
    for (let i = -1; i <= 1; i += 2) {
      for (let j = -1; j <= 1; j += 2) {
        this.bar(x + i * (w - 0.56), y + 0.16, z + j * d, 1.32 * r, 0.16, 0.18, gold);
        this.bar(x + i * w, y + 0.16, z + j * (d - 0.56), 0.18, 0.16, 1.32 * r, gold);
        const post = Math.min(1.75, height * 0.37) * pose.frame;
        this.bar(x + i * w, y + post / 2, z + j * d, 0.12, post, 0.12, pale);
      }
    }
    const mast = x - Math.min(5.12, Math.max(3.9, w + 0.4));
    const reach = x - mast;
    const rise = height + THREE.MathUtils.clamp(height * 0.46, 1.7, 3.2) + 1.24;
    const boom = y + rise;
    const gauge = 0.17 * r;
    this.bar(mast, y + 0.18, z, 0.94 * r, 0.36, 0.9 * r, steel);
    for (let sign = -1; sign <= 1; sign += 2) {
      this.bar(mast + sign * 0.22, y + rise / 2, z, gauge, rise, gauge, gold);
    }
    const step = rise / 5;
    for (let n = 0; n < 5; n++) {
      this.bar(mast, y + (n + 0.5) * step, z, gauge * 0.6, Math.hypot(step, 0.44), gauge * 0.6,
        pale, (n % 2 ? 1 : -1) * Math.atan2(0.44, step));
    }
    this.bar(mast + reach / 2 - 0.33, boom, z, reach + 2.3, 0.29 * r, 0.33 * r, gold);
    this.bar(mast - 1.08, boom - 0.32, z, 0.81 * r, 0.47 * r, 0.63 * r, steel);
    this.bar(mast + 0.49, boom - 0.44, z, 0.78 * r, 0.66 * r, 0.75 * r, pale);
    this.bar(mast, boom + 0.55, z, gauge, 1.1, gauge, gold);
    this.bar(mast + reach / 2, boom + 0.55, z, Math.hypot(reach, 1.1), gauge * 0.52, gauge * 0.52,
      steel, -Math.atan2(1.1, reach));
    const hook = y + pose.hook + 0.28;
    this.bar(x, (hook + boom) / 2, z, 0.08 * r, boom - hook, 0.08 * r, steel);
    this.bar(x, hook, z, 0.45 * r, 0.36 * r, 0.41 * r, gold);
    this.bar(x, hook - 0.14, z, w * 0.86, gauge, 0.26 * r, steel);
    // A neutral slab covers the horizontal cut while the next storey is lifted.
    if (pose.seated > 0 && pose.lift > 0.02) {
      this.bar(x, y + pose.seated, z, width * 0.89, 0.075, depth * 0.89, slab);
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
