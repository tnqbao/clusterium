import type * as THREE from 'three';

export type Motion = (seconds: number) => void;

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
