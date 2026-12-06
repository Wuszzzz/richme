import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {randomUUID} from 'node:crypto';
import {IDBFactory} from 'fake-indexeddb';

const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve}};
const table=rows=>({rows,total:rows.length,columns:[{name:'id',pk:1}]});
function snapshot(cursor=1){const objects={Account:table([{id:'cash',AccountName:'钱包'}]),Trans:table([{id:'transaction'}]),Subject:table([]),Currency:table([{id:'CNY'}])};return {cursor,objects,operations:{transaction:{kind:'income',amount:String(cursor)}},total_rows:3,failures:{}}}
function harness(shared={indexedDB:new IDBFactory()}){
 const notices=[],calls=[],intervals=new Map(),elements=new Map(),state={book:{id:'A'},bookEpoch:1,start:'2026-12-01',end:'2026-12-31',user:{id:'qa'},token:'session'},get=key=>{if(!elements.has(key))elements.set(key,{textContent:'',disabled:false,hidden:true,classList:{toggle(){},add(){}}});return elements.get(key)};
 let user='qa',read=()=>({});const scope=vm.createContext({indexedDB:shared.indexedDB,state,crypto:{randomUUID},URL,URLSearchParams,structuredClone,AbortController,setTimeout,clearTimeout,setInterval:fn=>{const id=randomUUID();intervals.set(id,fn);return id},clearInterval:id=>intervals.delete(id),navigator:{onLine:true},sessionStorage:{getItem:()=>user},document:{querySelector:()=>null,body:{classList:{toggle(){},add(){}}}},$:get,notice:value=>notices.push(value),fetch:async(url,options={})=>{calls.push(url);if(options.signal?.aborted)throw Error('aborted');const data=await read(url,options);return {ok:data.status?data.status<400:true,status:data.status||200,json:async()=>structuredClone(data.status?data.body:data)}}});
 for(const name of ['data-loading.js','offline-lock.js','offline-read-cache.js','offline.js','offline-snapshot.js'])vm.runInContext(source(name),scope);
 scope.syncPending=async()=>{};scope.updateSyncBadge=async()=>{};
 return {scope,state,notices,calls,elements,intervals,read:fn=>read=fn,switchUser:()=>{user='other';state.token='other-token'},async close(){(await scope.richmeDB()).close()}};
}
function server(h,{churn=false,optionalFailure=false}={}){
 let reads=0,checks=0;h.read(url=>{
  if(url.endsWith('/sync/snapshot'))return snapshot(++reads);
  if(url.includes('/sync/changes?')){checks++;return {head:churn?reads+1:reads,changes:churn?[{seq:reads+1}]:[]}}
  if(url.includes('/dashboard?'))return {start:h.state.start,end:h.state.end};
  if(url.endsWith('/contracts')||url.endsWith('/schedules'))return [];
  if(url.endsWith('/templates'))return {templates:[]};
  if(optionalFailure&&url.endsWith('/portfolio'))return {status:404,body:{error:'not available'}};
  return {};
 });return {reads:()=>reads,checks:()=>checks};
}

test('download publishes a complete bundle only after verifying its version and shows progress',async()=>{
 const h=harness(),remote=server(h);const result=await h.scope.downloadOfflineBook(),saved=await h.scope.localRecords('snapshots','get','qa:A');
 assert.equal(saved.data.cursor,1);assert.equal(result.cursor,1);assert.equal(remote.checks(),1);assert.ok(saved.at<=saved.cached_at);assert.equal(h.state.offlineDownload.phase,'complete');assert.equal(h.state.downloadingOffline,false);assert.match(h.notices.at(-1),/3 行/);assert.equal(h.elements.get('#cancelOfflineDownload').hidden,true);await h.close();
});

test('a changing book retries the entire bundle and never publishes mixed versions',async()=>{
 const h=harness();let reads=0;h.read(url=>{if(url.endsWith('/sync/snapshot'))return snapshot(++reads);if(url.includes('/sync/changes?'))return reads===1?{head:2,changes:[{seq:2}]}:{head:2,changes:[]};if(url.includes('/dashboard?'))return {version:reads};if(url.endsWith('/contracts'))return [];return {}});
 await h.scope.downloadOfflineBook();const saved=await h.scope.localRecords('snapshots','get','qa:A');assert.equal(reads,2);assert.equal(saved.data.cursor,2);assert.equal(saved.data.dashboard.version,2);await h.close();
});

test('continuous changes, invalid snapshots and failed downloads retain the prior usable book',async()=>{
 for(const failure of ['churn','shape','network']){
  const h=harness(),old={key:'qa:A',user:'qa',at:1,data:snapshot(0)};await h.scope.localRecords('snapshots','put',old);
  if(failure==='churn')server(h,{churn:true});else h.read(()=>{if(failure==='network')throw TypeError('disconnected');return {...snapshot(1),total_rows:99}});
  await assert.rejects(h.scope.downloadOfflineBook(),failure==='network'?/网络连接中断/:undefined);assert.deepEqual(await h.scope.localRecords('snapshots','get','qa:A'),old);assert.equal(h.state.downloadingOffline,false);await h.close();
 }
});

test('missing optional queries are recorded and are not presented as fully available offline',async()=>{
 const h=harness();server(h,{optionalFailure:true});const data=await h.scope.downloadOfflineBook();assert.deepEqual(Array.from(data.download_warnings),['投资组合']);assert.match(h.notices.at(-1),/1 项附加查询.*仍需联网/);await h.close();
});

for(const action of ['cancel','book','logout'])test(action+' during the download cannot replace an earlier snapshot',async()=>{
 const h=harness(),entered=deferred(),release=deferred(),old={key:'qa:A',user:'qa',data:snapshot(0),at:1};await h.scope.localRecords('snapshots','put',old);
 h.read(async(url,options)=>{entered.resolve();await release.promise;if(options.signal.aborted)throw Error('aborted');return snapshot(1)});
 const loading=h.scope.downloadOfflineBook();await entered.promise;if(action==='cancel')h.scope.cancelOfflineBookDownload();if(action==='book'){h.state.book.id='B';h.state.bookEpoch++}if(action==='logout')h.switchUser();release.resolve();await loading;assert.deepEqual(await h.scope.localRecords('snapshots','get','qa:A'),old);assert.equal(h.state.downloadingOffline,false);await h.close();
});

test('publication never regresses another page newer snapshot',async()=>{
 const shared={indexedDB:new IDBFactory()},a=harness(shared),b=harness(shared),job={context:a.scope.offlineSnapshotContext(),generation:'',cancelled:false};
 await b.scope.localRecords('snapshots','put',{key:'qa:A',user:'qa',data:snapshot(9),at:9});const result=await a.scope.publishOfflineSnapshot(job,snapshot(8),8);assert.equal(result.saved,false);assert.equal((await b.scope.localRecords('snapshots','get','qa:A')).data.cursor,9);await a.close();await b.close();
});

test('clearing a cache fences downloads that started in another page and retains pending drafts',async()=>{
 const shared={indexedDB:new IDBFactory()},a=harness(shared),b=harness(shared),job={context:a.scope.offlineSnapshotContext(),generation:'',cancelled:false};
 await b.scope.localRecords('pending','put',{key:'qa:draft',user:'qa',path:'/books/A/native/transactions',body:{kind:'income',amount:'12.34'},created:1});await b.scope.localRecords('reads','put',{key:'qa:offline-ids',user:'qa',data:{'local:id':'actual'}});await b.scope.localRecords('snapshots','put',{key:'qa:A',user:'qa',data:snapshot(1),at:1});
 await b.scope.clearReadCache();const result=await a.scope.publishOfflineSnapshot(job,snapshot(2),2);assert.equal(result.saved,false);assert.equal(result.reason,'cleared');assert.equal(await a.scope.localRecords('snapshots','get','qa:A'),undefined);assert.equal((await a.scope.pendingRecords()).length,1);assert.ok(await a.scope.localRecords('reads','get','qa:offline-ids'));await a.close();await b.close();
});

test('pulling changes retains its source book across an asynchronous local read',async()=>{
 const h=harness(),entered=deferred(),release=deferred(),read=h.scope.localRecords;h.scope.localRecords=async(...args)=>{if(args[0]==='snapshots'){entered.resolve();await release.promise;return {data:snapshot(1)}}return read(...args)};
 const pulling=h.scope.pullBookChanges();await entered.promise;h.state.book.id='B';h.state.bookEpoch++;release.resolve();await pulling;assert.equal(h.calls.length,0);await h.close();
});

test('invalidated server cursors recover a restored book without allowing unrelated stale downloads',async()=>{
 const h=harness();await h.scope.localRecords('snapshots','put',{key:'qa:A',user:'qa',data:snapshot(100),at:1});h.read(url=>{if(url.endsWith('/sync/snapshot'))return snapshot(2);if(url.endsWith('cursor=100'))return {status:400,body:{error:'同步游标已失效，请重新下载账本'}};if(url.includes('/sync/changes?'))return {head:2,changes:[]};if(url.endsWith('/contracts'))return [];return {}});
 await h.scope.pullBookChanges();assert.equal((await h.scope.localRecords('snapshots','get','qa:A')).data.cursor,2);await h.close();
});

test('newer confirmed reads take precedence over old downloaded operation and dashboard data',async()=>{
 const h=harness(),data=snapshot(1),opPath='/books/A/native/transactions/transaction',dashboardPath='/books/A/native/dashboard?start=2026-12-01&end=2026-12-31';data.dashboard={old:true};await h.scope.localRecords('snapshots','put',{key:'qa:A',user:'qa',data,at:1});await h.scope.localRecords('reads','put',{key:'qa:'+opPath,user:'qa',at:2,data:{kind:'income',amount:'99.99'}});await h.scope.localRecords('reads','put',{key:'qa:'+dashboardPath,user:'qa',at:2,data:{fresh:true}});
 assert.equal((await h.scope.readOfflineSnapshot(opPath)).amount,'99.99');assert.equal((await h.scope.readOfflineSnapshot(dashboardPath)).fresh,true);await h.close();
});
