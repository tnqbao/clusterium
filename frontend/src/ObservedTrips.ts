import * as THREE from 'three';
import type { CityLayoutResult } from './city-layout';
import type { FlowActivity } from './live';
import { journey } from './traffic-path';

const MAX_TRIPS = 24;
const WAIT_FOR_ASSET_MS = 1600;
type Asset = { state: 'pending' | 'failed' } | { state: 'ready'; root: THREE.Group };
type Pending = { key: string; path: THREE.Curve<THREE.Vector3>; bridge: THREE.Vector3[]; assetId: string; queued: number };
type Trip = { key: string; car: THREE.Group; path: THREE.Curve<THREE.Vector3>; started: number; duration: number; route: THREE.Line<THREE.BufferGeometry, THREE.LineBasicMaterial>; bridge?: THREE.Group };

function specializedVehicle(assetId: string) {
  if (assetId === 'database' || assetId === 'database-generic' || assetId === 'redis' || assetId === 'cache-express') return 'vehicle-box';
  if (assetId === 'message-broker' || assetId === 'kafka') return 'vehicle-van';
  return undefined;
}

export class ObservedTrips {
  private pending: Pending[] = [];
  private running: Trip[] = [];
  private routeMaterial = new THREE.LineBasicMaterial({ color: 0x137f86, transparent: true, opacity: 0.9 });

  private pavement = new THREE.MeshStandardMaterial({ color: 0x303638, roughness: 0.95, side: THREE.DoubleSide });
  private curb = new THREE.MeshStandardMaterial({ color: 0x818b90, roughness: 0.82, side: THREE.DoubleSide });

  get activeCount(): number { return this.running.length; }

  constructor(
    private scene: THREE.Group,
    private model: (id: string) => Asset,
  ) {}

  enqueue(layout: CityLayoutResult, data: readonly FlowActivity[], now: number) {
    const keys = new Set([...this.running.map((trip) => trip.key), ...this.pending.map((trip) => trip.key)]);
    for (const observation of data) {
      if (this.pending.length + this.running.length >= MAX_TRIPS) break;
      const { aggregate, packets } = observation;
      if (packets <= 0 || aggregate.level !== 'pod') continue;
      const source = layout.buildingByUid.get(aggregate.from);
      const destination = layout.buildingByUid.get(aggregate.to);
      if (source?.kindNorm !== 'pod' || destination?.kindNorm !== 'pod' || source.uid === destination.uid) continue;
      if (!source.entity.node_name?.trim() || !destination.entity.node_name?.trim()) continue;
      const key = JSON.stringify([source.uid, destination.uid]);
      if (keys.has(key)) continue;
      keys.add(key);
      // Keep a workload's vehicle identity on its observed return trip too.
      // This does not infer or emit an unobserved request-direction trip.
      const assetId = specializedVehicle(destination.assetId) ?? specializedVehicle(source.assetId) ?? 'vehicle-car';
      this.pending.push({ key, ...journey(layout, source, destination), assetId, queued: now });
    }
  }

  // Shared template resources are owned and disposed by City. Removing an actor
  // releases only its transform tree, never another actor's GPU resources.
  tick(now: number) {
    this.pending = this.pending.filter((item) => {
      if (now - item.queued >= WAIT_FOR_ASSET_MS) return false;
      const model = this.model(item.assetId);
      if (model.state === 'pending') return true;
      if (model.state !== 'ready') return false;
      const car = model.root.clone(true);
      car.scale.setScalar(0.7);
      const geometry = new THREE.BufferGeometry().setFromPoints(item.path.getPoints(56));
      const route = new THREE.Line(geometry, this.routeMaterial);
      route.name = 'Observed Pod traffic';
      const bridge = this.makeBridge(item.bridge);
      if (bridge) this.scene.add(bridge);
      this.scene.add(route, car);
      this.running.push({key:item.key,car,route,bridge,path:item.path,started:now,duration:Math.min(8000, Math.max(1500, 60 * item.path.getLength()))});
      return false;
    });
    this.running = this.running.filter((trip) => {
      const progress = Math.max(0, (now - trip.started) / trip.duration);
      if (progress >= 1) {
        this.release(trip);
        return false;
      }
      trip.path.getPointAt(progress, trip.car.position);
      trip.car.lookAt(trip.path.getTangentAt(progress).add(trip.car.position));
      return true;
    });
    return this.running.length > 0 || this.pending.length > 0;
  }

  private makeBridge(points: readonly THREE.Vector3[]) {
    if (points.length < 2) return;
    const model = new THREE.Group();
    model.name = 'Bridge for active Pod traffic';
    // Sweep one continuous road surface and two slim curbs along the
    // centerline. Abutting rotated boxes used to leave visible seams.
    const profiles = [
      { offsets: [-1.43, 1.43], heights: [0, 0], material: this.pavement },
      { offsets: [-1.49, -1.43, -1.43], heights: [0.09, 0.09, 0], material: this.curb },
      { offsets: [1.43, 1.43, 1.49], heights: [0, 0.09, 0.09], material: this.curb },
    ];
    for (const { offsets, heights, material } of profiles) {
      const vertices: number[] = [];
      const indices: number[] = [];
      const width = offsets.length;
      for (let i = 0; i < points.length; i++) {
        const at = points[i];
        const prev = points[Math.max(0, i - 1)];
        const next = points[Math.min(points.length - 1, i + 1)];
        const dx = next.x - prev.x, dz = next.z - prev.z;
        const len = Math.hypot(dx, dz) || 1;
        offsets.forEach((offset, column) => {
          vertices.push(at.x + offset * dz / len, 1.745 + heights[column], at.z - offset * dx / len);
          if (i && column) {
            const n = i * width + column;
            indices.push(n - 1, n - width, n - width - 1, n - 1, n, n - width);
          }
        });
      }
      const geometry = new THREE.BufferGeometry();
      geometry.setAttribute('position', new THREE.Float32BufferAttribute(vertices, 3));
      geometry.setIndex(indices);
      geometry.computeVertexNormals();
      model.add(new THREE.Mesh(geometry, material));
    }
    return model;
  }

  private release(trip: Trip) {
    trip.car.removeFromParent();
    trip.route.removeFromParent();
    trip.route.geometry.dispose();
    if (trip.bridge) {
      trip.bridge.removeFromParent();
      for (const part of trip.bridge.children) if (part instanceof THREE.Mesh) part.geometry.dispose();
    }
  }

  dispose() {
    this.clear();
    this.routeMaterial.dispose();
    this.pavement.dispose();
    this.curb.dispose();
  }

  clear() {
    for (const trip of this.running) this.release(trip);
    this.running = [];
    this.pending = [];
  }
}
