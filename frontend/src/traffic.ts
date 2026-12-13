import * as THREE from 'three';
import type { Aggregate } from './live';
import type { BuildingPlacement, CityLayoutResult, IslandLayout } from './city-layout';

export function controlPairs(layout: CityLayoutResult) {
  const nodes = layout.buildings.filter(b => b.kindNorm === 'node');
  const servers = nodes.filter(b => b.entity.control_plane ?? b.assetId === 'control-plane-dome');
  if (!servers.length) return [];
  return nodes.filter(b => !servers.includes(b)).map((worker,i) => ({
    server: servers[i % servers.length], worker,
  }));
}

// A flow is an L3/L4 aggregate. Never replay an initial snapshot or count rollups twice.
export function newActivity(previous: Map<string, Aggregate> | null, current: Aggregate[]) {
  if (!previous) return [];
  const updates = [];
  for (const a of current) {
    if (a.level !== 'pod' || a.from === a.to || !a.flow.packets) continue;
    const before = previous.get(a.key)?.flow;
    if (before && (before.observed >= a.flow.observed || before.packets >= a.flow.packets)) continue;
    updates.push(a);
  }
  return updates;
}

type Actor = { group: THREE.Group; update: (seconds: number) => boolean };

function release(actor: Actor) {
  actor.group.removeFromParent();
  actor.group.traverse(obj => {
    if (!obj.userData.transient) return;
    const mesh = obj as THREE.Mesh<THREE.BufferGeometry, THREE.Material>;
    mesh.geometry.dispose();
    mesh.material.dispose();
  });
}

function attach(group: THREE.Group, geometry: THREE.BufferGeometry, material: THREE.Material) {
  const mesh = new THREE.Mesh(geometry,material);
  mesh.userData.transient = true;
  group.add(mesh);
  return mesh;
}

// The management layer illustrates kubelet watch and API response, not captured packets.
function signal(server: BuildingPlacement, worker: BuildingPlacement, offset: number): Actor {
  const group = new THREE.Group();
  const start = new THREE.Vector3(server.x,11,server.z);
  const end = new THREE.Vector3(worker.x,6,worker.z);
  const mid = start.clone().lerp(end,0.5);
  mid.y += 18;
  const path = new THREE.QuadraticBezierCurve3(start,mid,end);
  const color = 0x66eaff;
  const line = new THREE.Line(new THREE.BufferGeometry().setFromPoints(path.getPoints(50)),
    new THREE.LineDashedMaterial({color, dashSize:2.2, gapSize:1.1, transparent:true, opacity:0.72}));
  line.computeLineDistances();
  line.userData.transient = true;
  group.add(line);
  const dot = attach(group,new THREE.SphereGeometry(0.82,12,10),new THREE.MeshBasicMaterial({color:0xddffff}));
  const rings = [0,1,2].map(() => attach(group,new THREE.RingGeometry(0.9,1,32),
    new THREE.MeshBasicMaterial({color,transparent:true,side:THREE.DoubleSide,depthWrite:false})));
  return {group,update(time) {
    const phase = (time + offset) % 6;
    const forward = phase >= 3;
    const progress = Math.min(1,phase % 3 / 2.1);
    path.getPointAt(forward ? progress : 1-progress,dot.position);
    dot.visible = progress < 1;
    rings.forEach((ring,i) => {
      const r = (phase % 3 - 1.8 - i*0.19);
      ring.visible = r >= 0 && r < 0.8;
      ring.position.copy(forward ? end : start);
      ring.rotation.x = Math.PI/2;
      ring.scale.setScalar(1+Math.max(0,r)*5);
      ring.material.opacity = Math.max(0,1-r/0.8);
    });
    return true;
  }};
}

// Use one shared bridge for each connected island pair. Approach from the
// nearest end of a street, using the island avenue to change rows.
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

function buildBridge(points: THREE.Vector3[]): Actor {
  const group = new THREE.Group();
  for(let i=1;i<points.length;i++){
    const a=points[i-1], b=points[i];
    const length=a.distanceTo(b);
    const yaw=Math.atan2(b.x-a.x,b.z-a.z);
    const deck=attach(group,new THREE.BoxGeometry(3.6,0.38,length+0.6),new THREE.MeshStandardMaterial({color:0x394651}));
    deck.position.lerpVectors(a,b,0.5);
    deck.position.y=1.54;
    deck.rotation.y=yaw;
    for(const side of [-1,1]){
      const curb=attach(group,new THREE.BoxGeometry(0.2,0.24,length),new THREE.MeshStandardMaterial({color:0xdad5bd}));
      curb.position.copy(deck.position);
      curb.rotation.y=yaw;
      curb.translateX(1.7*side);
      curb.position.y=1.8;
    }
    for(let d=6;d<length-2;d+=12){
      const pier=attach(group,new THREE.BoxGeometry(2.6,1.6,1.2),new THREE.MeshStandardMaterial({color:0x73828a}));
      pier.position.lerpVectors(a,b,d/length);
      pier.rotation.y=yaw;
      pier.position.y=0.8;
    }
  }
  return {group,update:()=>true};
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
  return new THREE.CatmullRomCurve3(points.filter((v,i)=>!i||!v.equals(points[i-1])),false,'catmullrom',0.04);
}

function vehicle(template: THREE.Group, path: THREE.CatmullRomCurve3, start: number): Actor {
  const group = new THREE.Group();
  const car = template.clone(true);
  car.scale.setScalar(0.83);
  group.add(car);
  const duration = THREE.MathUtils.clamp(path.getLength()/16,1.5,8);
  return {group,update(time) {
    const t = (time-start)/duration;
    if (t>=1) return false;
    path.getPointAt(t,car.position);
    car.lookAt(path.getTangentAt(t).add(car.position));
    car.translateX(0.68);
    return true;
  }};
}

export class TrafficLayer {
  private bridges = new Map<string,Actor>();
  private actors: Actor[] = [];
  private previous: Map<string,Aggregate> | null = null;
  private time = 0;
  private generation = 0;
  private signature = '';
  private pending = 0;
  private signals: Actor[] = [];

  constructor(private scene: THREE.Scene, private load: (id:string)=>Promise<THREE.Group>) {}

  reconcile(layout: CityLayoutResult, nodeMode: boolean) {
    const signature = String(nodeMode)+layout.buildings.map(b=>[b.uid,b.x,b.z,b.assetId].join(':')).sort().join('|');
    if (this.signature===signature) return;
    this.clear();
    this.signature=signature;
    if (!nodeMode) return;
    this.signals=controlPairs(layout).slice(0,64).map(({server,worker},i)=>signal(server,worker,i*1.4));
    for(const s of this.signals) this.scene.add(s.group);
  }

  ingest(layout: CityLayoutResult, flows: Aggregate[], enabled: boolean) {
    const changes = enabled ? newActivity(this.previous,flows) : [];
    this.previous = new Map(flows.map(f=>[f.key,f]));
    const generation = this.generation;
    const pairs = new Set<string>();
    for(const flow of changes) {
      if(this.pending+this.actors.length>=24) break;
      const a=layout.buildingByUid.get(flow.from), b=layout.buildingByUid.get(flow.to);
      if(!a||!b||a.kindNorm!=='pod'||b.kindNorm!=='pod') continue;
      if(a.islandKey!==b.islandKey){
        const pair=JSON.stringify([a.islandKey,b.islandKey].sort());
        if(!this.bridges.has(pair)){
          if(this.bridges.size>=48) continue;
          const source=layout.islands.find(i=>i.key===a.islandKey)!;
          const dest=layout.islands.find(i=>i.key===b.islandKey)!;
          const bridge=buildBridge(crossing(source,dest));
          this.bridges.set(pair,bridge);
          this.scene.add(bridge.group);
        }
      }
      const key=JSON.stringify([flow.from,flow.to]);
      if(pairs.has(key)) continue;
      pairs.add(key);
      const id = ['database','redis'].includes(b.assetId) ? 'vehicle-box' :
        b.assetId==='message-broker' ? 'vehicle-van' : 'vehicle-car';
      this.pending++;
      this.load(id).then(template=>{
        if (this.generation!==generation) return;
        const actor=vehicle(template,journey(layout,a,b),this.time);
        this.scene.add(actor.group);
        this.actors.push(actor);
      }).catch(()=>console.warn('Vehicle asset unavailable',id)).finally(()=>this.pending--);
    }
  }

  tick(seconds: number) {
    this.time=seconds;
    for(const s of this.signals) s.update(seconds);
    for(let i=this.actors.length-1;i>=0;i--) {
      const actor=this.actors[i];
      if(!actor.update(seconds)) {
        release(actor);
        this.actors.splice(i,1);
      }
    }
    return this.actors.length;
  }

  clear() {
    this.generation++;
    for(const bridge of this.bridges.values()) release(bridge);
    this.bridges.clear();
    for(const actor of [...this.actors,...this.signals]) release(actor);
    this.actors=[];
    this.signals=[];
  }
}
