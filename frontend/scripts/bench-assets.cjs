const fs=require('node:fs'), os=require('node:os'), path=require('node:path'),http=require('node:http'),crypto=require('node:crypto'),assert=require('node:assert/strict'),{spawn}=require('node:child_process');
const root=path.resolve(process.argv[3]), profile=fs.mkdtempSync(path.join(os.tmpdir(),'clusterium-webgl-'));
const e=(uid,kind,node_name,namespace='production')=>({uid,kind,name:uid,node_name,namespace,created:'2026-12-14T00:00:00Z',host_network:false,terminating:false});
const epoch='pod-resource-fixture';
const total=Number(process.argv[4]);
assert([100,500,1000].includes(total));
const proxy=process.argv[5]==='candidate'?'reverse-proxy-transit':'ingress-controller';
const defaults=process.env.CATALOG_MANIFEST
  ? JSON.parse(fs.readFileSync(process.env.CATALOG_MANIFEST, 'utf8')).filter(item=>item.default_for_type)
  : null;
const oldModel={
  'database-generic':'database', 'cache-express':'redis', 'search-library':'search-engine',
  'reverse-proxy-transit':'ingress-controller', 'api-gateway':'ingress-controller',
  'cni-infrastructure':'kube-proxy', 'scheduler-dispatch':'kube-scheduler',
  'generic-building':'application',
};
const ids=defaults ? defaults.map(item=>process.argv[5]==='candidate' ? item.id
  : oldModel[item.id] ?? (fs.existsSync(path.join(root,'models',item.file)) ? item.id : 'application'))
  : ['kafka',proxy,'object-storage-animated','database','application','application','application','application'];
const entities=Array.from({length:total},(_,i)=>{
 const name='workload-'+String(i).padStart(4,'0');
 const pod=e(name,'Pod','worker-'+(i%4),'bench');
 pod.asset={asset_id:ids[i%ids.length],category:'test',matched_rule:'fixture',evidence:'fixture',classification_source:'image',confidence:1};
 return pod;
});
const snapshot={epoch,sequence:1,entities,edges:[],flows:[],agents:[]};
const sockets=new Set();
function send(s,j){const b=Buffer.from(JSON.stringify(j)),h=b.length<=125?Buffer.from([129,b.length]):b.length<=65535?Buffer.from([129,126,b.length>>8,b.length&255]):Buffer.from([129,127,0,0,0,0,b.length>>>24,(b.length>>>16)&255,(b.length>>>8)&255,b.length&255]);s.write(Buffer.concat([h,b]));}
const requests=[];
const server=http.createServer((req,res)=>{const p=new URL(req.url,'http://127.0.0.1').pathname;requests.push(p);if(p==='/api/v1/topology'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify(snapshot));return;}const f=path.resolve(root,'.'+(p==='/'?'/index.html':p));if(!f.startsWith(root+path.sep)||!fs.existsSync(f)||!fs.statSync(f).isFile()){res.writeHead(404).end();return}const m={'.html':'text/html','.js':'application/javascript','.css':'text/css','.glb':'model/gltf-binary','.png':'image/png'};res.setHeader('Content-Type',m[path.extname(f)]||'application/octet-stream');fs.createReadStream(f).pipe(res);});
server.on('upgrade',(q,s)=>{const a=crypto.createHash('sha1').update(q.headers['sec-websocket-key']+'258EAFA5-E914-47DA-95CA-C5AB0DC85B11').digest('base64');s.write('HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: '+a+'\r\n\r\n');sockets.add(s);send(s,{type:'snapshot',snapshot});s.on('close',()=>sockets.delete(s));s.on('error',()=>s.destroy());s.on('data',()=>s.destroy());});
const wait=ms=>new Promise(r=>setTimeout(r,ms));
async function until(fn,label){let last;const end=Date.now()+14000;while(Date.now()<end){try{last=await fn();if(last)return last;}catch(e){last=e}await wait(100);}throw Error(label+': '+last);}
let browser, ws;
(async()=>{
await new Promise(r=>server.listen(0,'127.0.0.1',r));const base='http://127.0.0.1:'+server.address().port;
browser=spawn(process.argv[2],['--headless=new','--disable-dev-shm-usage','--disable-background-networking','--use-gl=angle','--use-angle=swiftshader','--enable-unsafe-swiftshader','--window-size=1300,860','--remote-debugging-port=0','--user-data-dir='+profile,base],{stdio:'ignore'});
const port=await until(()=>fs.readFileSync(path.join(profile,'DevToolsActivePort'),'utf8').split('\n')[0].trim(),'Chrome');
const tab=await until(async()=>{const a=await(await fetch('http://127.0.0.1:'+port+'/json/list')).json();return a.find(x=>x.url===base+'/');},'tab');
ws=new WebSocket(tab.webSocketDebuggerUrl);await new Promise((r,j)=>{ws.addEventListener('open',r,{once:true});ws.addEventListener('error',j,{once:true})});
let id=0;const pending=new Map();
ws.addEventListener('message',ev=>{const v=JSON.parse(ev.data);const cb=pending.get(v.id);if(cb){pending.delete(v.id);cb(v)}});
const evaluate=x=>new Promise((r,j)=>{const i=++id;pending.set(i,m=>m.error||m.result.exceptionDetails?j(JSON.stringify(m.error||m.result.exceptionDetails)):r(m.result.result.value));ws.send(JSON.stringify({id:i,method:'Runtime.evaluate',params:{expression:x,returnByValue:true}}))});


await until(()=>evaluate(`document.querySelector('canvas') && document.querySelector('[aria-label="Cluster topology map"]')?.textContent.includes('workload-0000')`),'map populated');
const presented = {'application':'application-urban-small','ingress-controller':'ingress-dispatch-center','object-storage':'object-storage-animated','control-plane':'control-plane-civic'};
const expected=defaults ? [...new Set(ids.map(id=>presented[id]??id))]
 : ['kafka',proxy==='ingress-controller'?'ingress-dispatch-center':proxy,'object-storage-animated','database'];
await until(()=>expected.every(a=>requests.includes('/models/'+a+'.glb')),'all model families fetched');
await wait(1150);
assert(await evaluate('!!document.querySelector("canvas") && !document.body.textContent.includes("failed to load")'));
assert(expected.every(a=>requests.filter(p=>p==='/models/'+a+'.glb').length===1),'shared asset URLs load once');
const cdp=(method,params={})=>new Promise((done,err)=>{const i=++id;pending.set(i,v=>v.error?err(v.error):done(v.result));ws.send(JSON.stringify({id:i,method,params}));});
const data=await cdp('Runtime.evaluate',{awaitPromise:true,returnByValue:true,expression:`(async()=>{
 const counts={draws:0,triangles:0,clears:0};
 const proto=WebGL2RenderingContext.prototype;
 for(const [name,count,instances] of [['drawElements',1,-1],['drawElementsInstanced',1,4],['drawArrays',2,-1],['drawArraysInstanced',2,3],['clear',-1,-1]]) {
  const original=proto[name];
  proto[name]=function(...p){
   if(name==='clear') counts.clears++;
   else {counts.draws++; if(p[0]===4) counts.triangles+=(p[count]/3)*(instances<0?1:p[instances]);}
   return original.apply(this,p);
  };
 }
 await new Promise(r=>setTimeout(r,720));
 const idle={...counts};
 for(const key of Object.keys(counts)) counts[key]=0;
 const canvas=document.querySelector('canvas');
 const area=canvas.getBoundingClientRect();
 const gaps=[];let prev;
 await new Promise(resolve=>{
  function go(t){
   if(prev!==undefined) gaps.push(t-prev);prev=t;
   if(gaps.length===20){resolve();return}
   canvas.dispatchEvent(new WheelEvent('wheel',{deltaY:gaps.length%2?35:-35,bubbles:true,cancelable:true,clientX:area.x+area.width/2,clientY:area.y+area.height/2}));
   requestAnimationFrame(go);
  }
  requestAnimationFrame(go);
 });
 gaps.sort((a,b)=>a-b);
 const names=${JSON.stringify(expected)};
 const loads=performance.getEntriesByType('resource').filter(e=>names.some(n=>e.name.endsWith('/'+n+'.glb'))).map(e=>[e.decodedBodySize,Number(e.duration.toFixed(1))]);
 return {idle,active:{...counts,p50:+gaps[10].toFixed(1),p95:+gaps[18].toFixed(1)},loads};
})()`});
assert(data.result.value.active.draws>0,JSON.stringify(data));
if(process.argv[5]==='candidate') assert.equal(data.result.value.idle.draws,0,'static architecture should not draw continuously');
console.log(JSON.stringify({variant:process.argv[5],entities:total,...data.result.value}));
})().catch(e=>{console.error(e);process.exitCode=1;}).finally(()=>{
 ws?.close();browser?.kill();for(const s of sockets)s.destroy();server.close();
});
