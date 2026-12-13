import test from 'node:test';
import assert from 'node:assert/strict';
import {newActivity, TrafficLayer} from '../src/traffic';
import {computeCityLayout,LayoutMemory} from '../src/city-layout';
import type {Aggregate,Entity} from '../src/live';
import {Scene,Group} from 'three';

function sample(packets:number): Aggregate {
  return {key:'flow',level:'pod',from:'a',to:'b',flow:{observed:new Date(packets*1000).toISOString(),packets}} as Aggregate;
}

test('skip history, replays, non-pod rollups and resets',()=>{
  const a=sample(2);
  const before=new Map([[a.key,a]]);
  assert.deepEqual(newActivity(null,[a]),[]);
  assert.deepEqual(newActivity(before,[a,sample(1),{...sample(3),level:'node'}]),[]);
  assert.deepEqual(newActivity(before,[sample(3)]),[sample(3)]);
});

test('only new observations create finite trips',async()=>{
  const entities=['server','worker','a','b'].map((uid,i)=>({
    uid,name:uid,kind:i<2?'Node':'Pod',control_plane:i===0,node_name:i===2?'server':'worker'
  } as Entity));
  const layout=computeCityLayout(entities,[],null,'node',new LayoutMemory());
  const scene=new Scene();
  const layer=new TrafficLayer(scene,async()=>new Group());
  assert.equal(scene.children.length,0);
  layer.reconcile(layout,true);
  layer.ingest(layout,[sample(1)],true);
  assert.equal(layer.tick(1),0);
  layer.ingest(layout,[sample(2)],true);
  await Promise.resolve();
  assert.equal(layer.tick(2),1);
  assert.equal(layer.tick(12),0);
  assert.equal(scene.children.length,1); // shared bridge
  layer.clear();
  assert.equal(scene.children.length,0);
});

test('ClusterIP trips end at the Service, never at a guessed replica or on resync',async()=>{
  const records = [
    {uid:'a',name:'caller',kind:'Pod',node_name:'node-a'},
    {uid:'b',name:'api',kind:'Service',service_type:'ClusterIP'},
    {uid:'c',name:'replica',kind:'Pod',node_name:'node-b'},
  ] as Entity[];
  const layout=computeCityLayout(records,[],null,'node',new LayoutMemory());
  assert.equal(layout.buildingByUid.get('b')?.islandKey,'virtual:services');
  const layer=new TrafficLayer(new Scene(), async()=>new Group());
  const trips: string[]=[];
  function update(count:number,baseline=1,enabled=true) {
    layer.ingest(layout,[sample(count)],enabled,baseline,(agg,n)=>trips.push(agg.from+'>'+agg.to+'+'+n));
  }
  layer.reconcile(layout,true);
  update(20);
  update(20);
  update(25,2);
  await Promise.resolve();
  assert.deepEqual(trips,[]);
  update(29,2);
  await Promise.resolve();
  assert.deepEqual(trips,['a>b+4']);
  update(40,2,false);
  update(40,2);
  await Promise.resolve();
  assert.equal(trips.length,1);
  assert.equal(layer.tick(15),0);
});
