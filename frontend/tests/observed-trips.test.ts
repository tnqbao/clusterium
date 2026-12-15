import test from "node:test";
import assert from "node:assert/strict";
import { Group, Line, Mesh } from "three";
import { ObservedTrips } from "../src/ObservedTrips";
import { computeCityLayout, computeResourceMap, groupModeForResource, LayoutMemory } from "../src/city-layout";
import type { Aggregate, Edge, Entity } from "../src/live";
import { journey } from "../src/traffic-path";

const entity = (uid: string, kind: string, node_name?: string): Entity => ({
  uid, kind, name: uid, node_name, namespace: "ns", host_network: false, terminating: false,
  created:"2026-12-14T00:00:00Z",
});
const data = (from:string,to:string,packets=4) => ({
  packets,
  aggregate: {
    key:`${from}:${to}`,level:"pod",from,to,evidence:"pod-ip_to_service-vip",confidence:1,
    flow:{src_ip:"10.0.0.1",dst_ip:"10.0.0.2",protocol:"TCP",direction:"egress",node:"worker",
      src_port:1,dst_port:2,bytes:12,packets,observed:"2026-12-14T00:00:01Z"},
  } as Aggregate,
});
const observed = (from:string,to:string): Edge => ({
  id:`${from}:${to}`,from,to,type:"OBSERVED_NETWORK_FLOW",origin:"observed",evidence:"pod-ip_to_service-vip",confidence:1,
});

test("does not mount an actor after its queue is cleared or the model wait expires", () => {
  const layout = computeCityLayout([entity("p","Pod","a"), entity("q","Pod","b")], [], null, "node", new LayoutMemory());
  const scene = new Group();
  let ready = false;
  const traffic = new ObservedTrips(scene, () => ready ? {state:"ready",root:new Group()} : {state:"pending"});
  traffic.enqueue(layout,[data("p","q")],0);
  assert.equal(traffic.tick(50), true);
  traffic.clear();
  ready = true;
  assert.equal(traffic.tick(55), false);
  assert.equal(scene.children.length, 0);
  ready = false;
  traffic.enqueue(layout,[data("p","q")],100);
  ready = true;
  assert.equal(traffic.tick(2000), false);
  traffic.dispose();
});

test("Pod map excludes non-Pods and static links; a live route retires with its car", () => {
  const layout = computeCityLayout([entity("p","Pod","a"),entity("svc","Service"),entity("replica","Pod","b")],
    [observed("p","svc")], null, "node", new LayoutMemory(), true);
  for (const mode of ["node", "namespace"] as const) {
    const podMap = computeResourceMap([
      entity("p","Pod","a"), entity("replica","Pod","b"), entity("svc","Service"),
      entity("controller","Deployment"), entity("a","Node"), entity("route","Ingress"),
    ], "svc", mode, new LayoutMemory());
    assert.deepEqual(podMap.buildings.map(b => b.uid), ["p","replica"]);
    assert.deepEqual(podMap.links, []);
  }
  const svcMap = computeResourceMap([entity("p","Pod","a"),entity("svc","Service")],
    "p", "node", new LayoutMemory(), "service");
  assert.deepEqual(svcMap.buildings.map(b => b.uid), ["svc"]);
  assert.equal(svcMap.islands[0]?.key, "ns:ns");
  assert.equal(groupModeForResource("node", "namespace"), "node");
  assert.equal(groupModeForResource("pod", "node"), "node");
  const scene = new Group();
  const traffic = new ObservedTrips(scene, () => ({state:"ready",root:new Group()}));
  traffic.enqueue(layout,[data("p","svc"),data("p","replica",0)],0);
  assert.equal(traffic.tick(2), false);
  assert.equal(scene.children.length, 0);
  traffic.enqueue(layout,[data("p","replica"),data("p","replica")],3);
  assert.equal(traffic.tick(5), true);
  assert.equal(scene.children.length, 3);
  const bridge = scene.children.find(x => x.name === "Bridge for active Pod traffic");
  assert(bridge);
  assert.equal(bridge.children.length, 3);
  let bridgeGeometriesDisposed = 0;
  for (const surface of bridge.children) {
    assert(surface instanceof Mesh);
    const { geometry } = surface;
    assert.ok(geometry.getAttribute("position").count > 8);
    assert.ok(geometry.index && geometry.index.count > 12);
    geometry.addEventListener("dispose", () => { bridgeGeometriesDisposed++; });
  }
  assert(scene.children.some(x => x instanceof Line && x.name === "Observed Pod traffic"));
  assert.equal(traffic.activeCount, 1);
  assert.equal(traffic.tick(9_000), false);
  assert.equal(traffic.activeCount, 0);
  assert.equal(bridgeGeometriesDisposed, 3);
  assert.equal(scene.children.length, 0);
  traffic.dispose();
});

test("bridge follows the path between islands and same-island trips need no bridge", () => {
  const layout = computeResourceMap([
    entity("a","Pod","worker-a"), entity("b","Pod","worker-b"), entity("c","Pod","worker-a"),
  ], null, "node", new LayoutMemory());
  const a=layout.buildingByUid.get("a")!, b=layout.buildingByUid.get("b")!, c=layout.buildingByUid.get("c")!;
  assert.deepEqual(journey(layout,a,c).bridge, []);
  const { path, bridge } = journey(layout,a,b);
  assert(bridge.length >= 9 && bridge.length <= 65);
  const samples=path.getPoints(4096);
  for (const point of bridge) assert(samples.some((sample) => sample.distanceTo(point) < 0.20));
});

test("observed database and broker return flows use distinct vehicles without inventing a request", () => {
  const forAsset = (name: string, asset_id: string) => ({
    ...entity(name, "Pod", "worker-b"),
    asset: {asset_id,category:asset_id,confidence:1,matched_rule:"fixture",evidence:"fixture",classification_source:"override"},
  });
  const layout = computeResourceMap([
    entity("api","Pod","worker-a"), forAsset("db","database"), forAsset("broker","message-broker"),
  ], null, "node", new LayoutMemory());
  const requested: string[] = [];
  const trips = new ObservedTrips(new Group(), id => {
    requested.push(id);
    return {state:"ready",root:new Group()};
  });
  trips.enqueue(layout,[data("api","service-vip"), data("db","api"), data("broker","api")],0);
  trips.tick(1);
  assert.deepEqual(requested, ["vehicle-box","vehicle-van"]);
  assert.equal(trips.activeCount, 2);
  trips.dispose();
});

test("a pending Pod without a node never gets a trip", () => {
  const scene = new Group();
  const traffic = new ObservedTrips(scene, () => ({ state: "ready", root: new Group() }));
  for (const mode of ["node", "namespace"] as const) {
    const pods = [entity("app", "Pod", "a"), { ...entity("queue", "Pod"), phase: "Pending" }];
    assert.equal(computeResourceMap(pods, null, mode, new LayoutMemory()).buildingByUid.has("queue"), false);
    // Exercise traffic's independent guard even with a raw layout that
    // includes an unassigned Pod in a virtual group.
    const map = computeCityLayout(pods, [], null, mode, new LayoutMemory());
    assert.equal(map.buildings.length, 2);
    traffic.enqueue(map, [data("app", "queue"), data("queue", "app")], 1);
    assert.equal(traffic.tick(50), false);
    assert.equal(scene.children.length, 0);
  }
  traffic.dispose();
});
