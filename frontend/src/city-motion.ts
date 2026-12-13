import * as THREE from 'three';
import type { StreetSpec } from './city-layout';

export type Motion = (seconds: number) => void;

// A capsule-shaped circuit keeps each return trip on the opposite lane.
export function streetPose(street: StreetSpec, distance: number) {
  const radius = 0.83;
  const left = street.xMin + 1.55;
  const right = street.xMax - 1.55;
  const span = right - left;
  const turn = Math.PI * radius;
  const half = span + turn;
  const d = distance % (2 * half);
  const sign = d < half ? 1 : -1;
  const offset = d % half;
  const angle = Math.max(0, offset - span) / radius;
  return {
    x: (sign > 0 ? left : right) + sign * (Math.min(span, offset) + radius * Math.sin(angle)),
    z: street.z - sign * radius * Math.cos(angle),
    yaw: sign * Math.PI / 2 - angle,
  };
}

export function drive(car: THREE.Group, street: StreetSpec, start: number): Motion {
  return t => {
    const pose = streetPose(street, start + t * 4.8);
    car.position.x = pose.x;
    car.position.z = pose.z;
    car.rotation.y = pose.yaw;
  };
}

// Keep the demo's movable parts out of the static geometry batches.
export function movingPart(asset: string, name: string) {
  const key = name.toLowerCase().replace(/[^a-z0-9]/g, '');
  if (asset === 'database' && key.startsWith('forktine')) return 'fork';
  if (asset === 'database' && key.startsWith('forklift')) return 'lift';
  if (asset === 'redis' && key.startsWith('fastdispatchdoor')) return 'door';
  if (asset === 'message-broker' && key.startsWith('messageparcel')) return 'parcel';
  return '';
}

export function animateModel(model: THREE.Group): Motion | undefined {
  const parts = model.children.filter(c => c.userData.motion);
  if (!parts.length) return;
  return seconds => {
    const phase = seconds * 1.65;
    const travel = 0.34 * (1 - Math.cos(phase));
    const lift = 0.73 * Math.max(0, -Math.cos(phase)) ** 2;
    for (const part of parts) {
      switch (part.userData.motion) {
        case 'fork': part.position.set(0, lift, travel); break;
        case 'lift': part.position.z = travel; break;
        case 'door': part.position.y = 0.22 * (0.5 + 0.5 * Math.sin(phase)); break;
        case 'parcel': part.position.x = 0.55 * Math.sin(phase); break;
      }
    }
  };
}
