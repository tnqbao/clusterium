import * as THREE from 'three';
import type { CityLayoutResult } from './city-layout';
import type { FlowActivity } from './live';
import { journey } from './traffic-path';

const MAX_TRIPS = 24;
const WAIT_FOR_ASSET_MS = 1600;
type Asset = { state: 'pending' | 'failed' } | { state: 'ready'; root: THREE.Group };
type Pending = { key: string; path: THREE.Curve<THREE.Vector3>; bridge: THREE.Vector3[]; assetId: string; queued: number };
type Trip = { key: string; car: THREE.Group; path: THREE.Curve<THREE.Vector3>; started: number; duration: number; bridge?: THREE.InstancedMesh };

export class ObservedTrips {
  private pending: Pending[] = [];
  private running: Trip[] = [];
  private deckGeometry = new THREE.BoxGeometry(1, 1, 1);
  private deckMaterial = new THREE.MeshBasicMaterial({ color: 0xa8d4d2, transparent: true, opacity: 0.55 });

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
      if (source?.kindNorm !== 'pod' || !destination || (destination.kindNorm !== 'pod' && destination.kindNorm !== 'service') || source.uid === destination.uid) continue;
      const key = JSON.stringify([source.uid, destination.uid]);
      if (keys.has(key)) continue;
      keys.add(key);
      const assetId = ['database', 'redis'].includes(destination.assetId) ? 'vehicle-box'
        : destination.assetId === 'message-broker' ? 'vehicle-van' : 'vehicle-car';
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
      const bridge = this.deck(item.bridge);
      if (bridge) this.scene.add(bridge);
      this.scene.add(car);
      this.running.push({key:item.key,car,bridge,path:item.path,started:now,duration:Math.min(8000, Math.max(1500, 60 * item.path.getLength()))});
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

  private deck(points: THREE.Vector3[]) {
    if (points.length <= 1) return;
    const segments = new THREE.InstancedMesh(this.deckGeometry, this.deckMaterial, points.length - 1);
    const object = new THREE.Object3D();
    for (let i = 1; i < points.length; i++) {
      const a = points[i - 1];
      const b = points[i];
      object.position.lerpVectors(a, b, 0.5);
      object.position.y = 1.54;
      object.rotation.y = Math.atan2(b.x - a.x, b.z - a.z);
      object.scale.set(3.6, 0.16, a.distanceTo(b));
      object.updateMatrix();
      segments.setMatrixAt(i - 1, object.matrix);
    }
    segments.instanceMatrix.needsUpdate = true;
    return segments;
  }

  private release(trip: Trip) {
    trip.car.removeFromParent();
    trip.bridge?.removeFromParent();
    trip.bridge?.dispose();
  }

  dispose() {
    this.clear();
    this.deckGeometry.dispose();
    this.deckMaterial.dispose();
  }

  clear() {
    for (const trip of this.running) this.release(trip);
    this.running = [];
    this.pending = [];
  }
}
