import test from 'node:test';
import assert from 'node:assert/strict';
import {newActivity, controlPairs, TrafficLayer} from '../src/traffic';
import {computeCityLayout,LayoutMemory} from '../src/city-layout';
import type {Aggregate,Entity} from '../src/live';
import {Scene,Group} from 'three';

function sample(packets:number): Aggregate {
  return {key:'flow',level:'pod',from:'a',to:'b',flow:{observed:String(packets),packets}} as Aggregate;
}

test('skip history, replays, non-pod rollups and resets',()=>{
  const a=sample(2);
  const before=new Map([[a.key,a]]);
  assert.deepEqual(newActivity(null,[a]),[]);
  assert.deepEqual(newActivity(before,[a,sample(1),{...sample(3),level:'node'}]),[]);
  assert.deepEqual(newActivity(before,[sample(3)]),[sample(3)]);
});

test('control signals are separate from finite observed trips',async()=>{
  const entities=['server','worker','a','b'].map((uid,i)=>({
    uid,name:uid,kind:i<2?'Node':'Pod',control_plane:i===0,node_name:i===2?'server':'worker'
  } as Entity));
  const layout=computeCityLayout(entities,[],null,'node',new LayoutMemory());
  const scene=new Scene();
  const layer=new TrafficLayer(scene,async()=>new Group());
  assert.equal(controlPairs(layout).length,1);
  layer.reconcile(layout,true);
  layer.ingest(layout,[sample(1)],true);
  assert.equal(layer.tick(1),0);
  layer.ingest(layout,[sample(2)],true);
  await Promise.resolve();
  assert.equal(layer.tick(2),1);
  assert.equal(layer.tick(12),0);
  assert.equal(scene.children.length,2); // control signal and shared bridge
  layer.clear();
  assert.equal(scene.children.length,0);
});
