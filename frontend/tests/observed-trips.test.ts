import test from "node:test";
import assert from "node:assert/strict";
import { Group } from "three";
import { ObservedTrips } from "../src/ObservedTrips";
import { computeCityLayout, LayoutMemory } from "../src/city-layout";
import type { Aggregate, Edge, Entity } from "../src/live";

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

test("trip reaches the actual Service and its own bridge retires with it", () => {
  const layout = computeCityLayout([entity("p","Pod","a"),entity("svc","Service"),entity("replica","Pod","b")],
    [observed("p","svc")], null, "node", new LayoutMemory(), true);
  const scene = new Group();
  const traffic = new ObservedTrips(scene, () => ({state:"ready",root:new Group()}));
  traffic.enqueue(layout,[data("p","svc"),data("p","svc"),data("p","replica",0)],0);
  assert.equal(traffic.tick(5), true);
  assert.equal(scene.children.length, 2);
  assert.equal(traffic.tick(9_000), false);
  assert.equal(scene.children.length, 0);
  traffic.dispose();
});
