import * as THREE from 'three';
import type { BuildingPlacement, CityLayoutResult, IslandLayout } from './city-layout';

function approach(island: IslandLayout, other: IslandLayout) {
  const side = other.cx >= island.cx ? 1 : -1;
  const street = other.cz > island.cz ? island.streets.at(-1)! : island.streets[0];
  const x = side > 0 ? island.xMax : island.xMin;
  const port = new THREE.Vector3(x,1.80,street.z);
  const gate = port.clone();
  gate.x += side * 4;
  const corner = gate.clone();
  if (Math.abs(other.cz-island.cz)>Math.abs(other.cx-island.cx)*0.5) {
    corner.z = other.cz > island.cz ? island.zMax+5 : island.zMin-5;
  }
  return [new THREE.Vector3(side>0?street.xMax:street.xMin,1.80,street.z),port,gate,corner];
}

function crossing(a: IslandLayout,b: IslandLayout) {
  const left = approach(a,b);
  const right = approach(b,a);
  const points = [...left,...right.reverse()];
  return points.filter((v,i)=>!i||!v.equals(points[i-1]));
}

function approachPod(b: BuildingPlacement, island: IslandLayout, row:number) {
  const points=[new THREE.Vector3(b.x,1.8,b.z+Math.sign(b.streetZ-b.z)*4.1),new THREE.Vector3(b.x,1.8,b.streetZ)];
  if(b.streetZ!==row) points.push(new THREE.Vector3(island.avenueX,1.8,b.streetZ),new THREE.Vector3(island.avenueX,1.8,row));
  return points;
}

export function journey(layout:CityLayoutResult,a:BuildingPlacement,b:BuildingPlacement) {
  const source=layout.islands.find(i=>i.key===a.islandKey)!;
  const dest=layout.islands.find(i=>i.key===b.islandKey)!;
  const bridge=source===dest?[]:crossing(source,dest);
  const points=[
    ...approachPod(a,source,bridge[0]?.z??b.streetZ),
    ...bridge,
    ...approachPod(b,dest,bridge.at(-1)?.z??b.streetZ).reverse(),
  ];
  const controls = points.filter((v, i) => !i || !v.equals(points[i - 1]));
  const path = new THREE.CatmullRomCurve3(controls, false, 'catmullrom', 0.04);
  // Sample the same curve the vehicle follows, not the straight port chords.
  const start = bridge.length ? controls.findIndex((v) => v.equals(bridge[0])) : -1;
  const end = bridge.length ? controls.findIndex((v) => v.equals(bridge[bridge.length - 1])) : -1;
  const deckSamples = Math.min(64, Math.max(8, Math.ceil(path.getLength() / 2)));
  const deck = start >= 0 && end > start ? Array.from({ length: deckSamples + 1 }, (_, i) =>
    path.getPoint((start + (end - start) * i / deckSamples) / (controls.length - 1))) : [];
  return { path, bridge: deck };
}
