import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {randomUUID,webcrypto} from 'node:crypto';
import {IDBFactory} from 'fake-indexeddb';
const source=readFileSync(new URL('../web/browser-compat.js',import.meta.url),'utf8')+'\n'+readFileSync(new URL('../web/offline-lock.js',import.meta.url),'utf8')+'\n'+readFileSync(new URL('../web/offline.js',import.meta.url),'utf8');
function device(){return {indexedDB:new IDBFactory(),clock:{offset:0},server:new Map(),receipts:new Map(),calls:[]}}
function page(shared,{user='alice',token='alice-token',locks,insecure=false}={}){
 const intervals=new Map();let seq=0,failure;
 class Clock extends Date{static now(){return Date.now()+shared.clock.offset}}
 const respond=(status,body)=>({ok:status<400,status,json:async()=>structuredClone(body)});
 const ctx=vm.createContext({indexedDB:shared.indexedDB,Date:Clock,URLSearchParams,URL,structuredClone,crypto:insecure?{getRandomValues:webcrypto.getRandomValues.bind(webcrypto)}:{randomUUID},setTimeout,clearTimeout,setInterval:fn=>{const key=++seq;intervals.set(key,fn);return key},clearInterval:key=>intervals.delete(key),AbortController,FormData,Blob,navigator:{onLine:true,...(locks?{locks}:{})},state:{token,user:{id:user},book:{id:'book'}},sessionStorage:{getItem:()=>user},document:{querySelector:()=>null,body:{classList:{add(){},toggle(){}}}},notice(){},native:()=>'/books/book/native',fetch:async(url,options={})=>{
  const method=options.method||'GET';let body=options.body instanceof FormData?{request_id:options.body.get('request_id')}:JSON.parse(options.body||'{}');const key=method+':'+url+':'+body.request_id;
  shared.calls.push({url,method,body});let response;
  if(shared.receipts.has(key))response=respond(200,shared.receipts.get(key));else if(method==='POST'){const id='server-'+shared.server.size;shared.server.set(url+'/'+id,{id,revision:1,...body.fields});shared.receipts.set(key,{id});response=respond(201,{id})}else{const row=shared.server.get(url);if(!row)response=respond(404,{error:'missing'});else if(row.revision!==body.revision)response=respond(409,{error:'version conflict'});else{Object.assign(row,body.fields);row.revision++;shared.receipts.set(key,{id:row.id});response=respond(200,{id:row.id})}}
  return failure?failure({response,options,body}):response;
 }});vm.runInContext(source,ctx);
 const queue=async(key,path,method,body,extra={})=>ctx.localRecords('pending','put',{key:user+':'+key,user,path,method,body:{...body,request_id:key},created:Date.now(),...extra});
 return {ctx,queue,intervals,fail:fn=>failure=fn,pending:()=>ctx.pendingRecords(),advance:ms=>shared.clock.offset+=ms,async close(){const db=await ctx.richmeDB();db.close()}};
}
function deferred(){let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve}}
const path='/books/book/native/catalog/Crypto/existing',seed=shared=>shared.server.set('/api'+path,{id:'existing',revision:1,name:'original'});
test('IndexedDB fallback serializes real queue consumption across two pages without Web Locks',async()=>{
 const shared=device(),a=page(shared),b=page(shared);seed(shared);await a.queue('one',path,'PATCH',{fields:{name:'first'},revision:1});await a.queue('two',path,'PATCH',{fields:{name:'second'},revision:1});const started=deferred(),resume=deferred();a.fail(async({response})=>{started.resolve();await resume.promise;return response});
 const sync=a.ctx.syncPending();await started.promise;await b.ctx.syncPending();assert.equal(shared.calls.length,1);assert.equal((await b.pending()).length,2);a.fail(null);resume.resolve();await sync;assert.equal((await b.pending()).length,0);assert.equal(shared.server.get('/api'+path).revision,3);assert.equal(shared.server.get('/api'+path).name,'second');assert.equal(a.intervals.size,0);await a.close();await b.close();
});
test('queued user actions wait for another page and preserve an already attempted request',async()=>{
 const shared=device(),a=page(shared),b=page(shared);seed(shared);await a.queue('one',path,'PATCH',{fields:{name:'first'},revision:1});const started=deferred(),resume=deferred();a.fail(async({response})=>{started.resolve();await resume.promise;throw TypeError('lost response')});const sync=a.ctx.syncPending();await started.promise;
 const next=b.ctx.queueOfflineMutation(path,'PATCH',{fields:{name:'next'},revision:1,request_id:'two'});assert.equal((await a.pending()).length,1);resume.resolve();await sync;await next;assert.equal((await a.pending()).length,2);await b.ctx.syncPending();assert.equal((await a.pending()).length,0);assert.equal(shared.server.get('/api'+path).name,'next');assert.equal(shared.server.get('/api'+path).revision,3);assert.deepEqual(shared.calls[0].body,shared.calls[1].body);await a.close();await b.close();
});
test('an expired page cannot resurrect a queue or overwrite mappings after another page takes over',async()=>{
 const shared=device(),a=page(shared),b=page(shared),started=deferred(),resume=deferred();await a.queue('new','/books/book/native/catalog/Crypto','POST',{fields:{name:'new'}},{local_id:'local:new'});a.fail(async({response})=>{started.resolve();await resume.promise;return response});const pending=a.ctx.syncPending();await started.promise;a.advance(16000);await b.ctx.syncPending();assert.equal((await b.pending()).length,0);assert.equal(shared.server.size,1);resume.resolve();await assert.rejects(pending,/交由其他页面/);assert.equal((await b.pending()).length,0);assert.equal(shared.server.size,1);const ids=await b.ctx.localRecords('reads','get','alice:offline-ids');assert.equal(ids.data['local:new'],'server-0');assert.equal(a.intervals.size,0);await a.close();await b.close();
});
test('direct writes persist a replayable intent before the request and stale responses cannot resurrect it',async()=>{
 const shared=device(),a=page(shared),b=page(shared);seed(shared);const started=deferred(),resume=deferred();let snapshot;a.fail(async({response})=>{snapshot=await b.pending();started.resolve();await resume.promise;return response});
 const direct=a.ctx.offlineAPI(path,'PATCH',{fields:{name:'direct'},revision:1,request_id:'direct'},{Authorization:'Bearer alice-token'});await started.promise;assert.equal(snapshot.length,1);assert.equal(snapshot[0].attempted,true);a.advance(16000);await b.ctx.syncPending();assert.equal((await b.pending()).length,0);resume.resolve();await assert.rejects(direct,/交由其他页面/);assert.equal((await b.pending()).length,0);assert.equal(shared.server.get('/api'+path).revision,2);assert.deepEqual(shared.calls[0].body,shared.calls[1].body);await a.close();await b.close();
});
test('renewal keeps an active page exclusive; an expired owner aborts requests and cannot renew',async()=>{
 const shared=device(),a=page(shared),b=page(shared),entered=deferred(),release=deferred();const job=a.ctx.withOfflineQueueLock('alice',async()=>{entered.resolve();await release.promise});await entered.promise;const heartbeat=[...a.intervals.values()][0];a.advance(10000);await heartbeat();a.advance(6000);let other=false;await b.ctx.withOfflineQueueLock('alice',()=>{other=true},true);assert.equal(other,false);a.advance(16000);await b.ctx.withOfflineQueueLock('alice',()=>{other=true},true);assert.equal(other,true);await heartbeat();const stale=a.ctx.offlineRecordLease('pending','put',{user:'alice',key:'alice:x'});assert.equal(stale.lost,true);await assert.rejects(a.ctx.localRecords('pending','put',{key:'alice:x',user:'alice'}),/交由其他页面/);release.resolve();await job;await a.close();await b.close();
});
test('different accounts have independent leases and logout cache cleanup cannot remove the active lease',async()=>{
 const shared=device(),a=page(shared),b=page(shared,{user:'bob',token:'bob-token'}),entered=deferred(),release=deferred();const run=a.ctx.withOfflineQueueLock('alice',async()=>{entered.resolve();await release.promise});await entered.promise;let ran=false;await b.ctx.withOfflineQueueLock('bob',()=>{ran=true},true);assert.equal(ran,true);await a.ctx.clearReadCacheLocked('alice');const rows=await a.ctx.localRecords('reads','all');assert.equal(rows.some(r=>r.key.startsWith('\u0000richme-offline-lease:')),true);release.resolve();await run;assert.equal((await a.ctx.localRecords('reads','all')).length,0);await a.close();await b.close();
});

 test('Web Locks pages and fallback pages share the same IndexedDB fence',async()=>{
 const shared=device(),native={request:async(name,options,action)=>action({name})},a=page(shared,{locks:native}),b=page(shared),entered=deferred(),release=deferred();const task=a.ctx.withOfflineQueueLock('alice',async()=>{entered.resolve();await release.promise});await entered.promise;let ran=false;await b.ctx.withOfflineQueueLock('alice',()=>{ran=true},true);assert.equal(ran,false);release.resolve();await task;await b.ctx.withOfflineQueueLock('alice',()=>{ran=true},true);assert.equal(ran,true);await a.close();await b.close();
});
 test('intent persistence failure prevents a direct request and does not discard an earlier draft',async()=>{
 const shared=device(),a=page(shared);seed(shared);await a.queue('earlier',path,'PATCH',{fields:{name:'keep'},revision:1});const original=a.ctx.localRecords;a.ctx.localRecords=async(store,action,value)=>{if(store==='pending'&&action==='put')throw Error('device full');return original(store,action,value)};await assert.rejects(a.ctx.offlineAPI(path,'PATCH',{fields:{name:'new'},revision:1,request_id:'new'},{}),/device full/);assert.equal(shared.calls.length,0);assert.equal((await a.pending()).length,1);assert.equal(a.intervals.size,0);await a.close();
});
 test('an expired in-flight upload remains queued for the same request ID and cannot resurrect a completed file',async()=>{
 const shared=device(),a=page(shared),b=page(shared),started=deferred(),resume=deferred();const file=new Blob(['synthetic-file']);file.name='qa.txt';await a.ctx.localRecords('files','put',{key:'alice:file-one',user:'alice',trans_id:'existing',request_id:'file-one',file,path:'/books/book/native',created:Date.now()});a.fail(async({response})=>{started.resolve();await resume.promise;return response});const sync=a.ctx.syncPending();await started.promise;a.advance(16000);await b.ctx.syncPending();assert.equal((await b.ctx.pendingFiles()).length,0);resume.resolve();await assert.rejects(sync,/交由其他页面/);assert.equal((await b.ctx.pendingFiles()).length,0);assert.equal(shared.server.size,1);assert.equal(shared.calls[0].body.request_id,shared.calls[1].body.request_id);await a.close();await b.close();
});

test('public HTTP can acquire offline leases and send a replayable write without native randomUUID',async()=>{
 const shared=device(),a=page(shared,{insecure:true}),b=page(shared,{insecure:true});
 const result=await a.ctx.offlineAPI('/books/book/native/catalog/Crypto','POST',{fields:{name:'HTTP regression'}},{Authorization:'Bearer alice-token'});
 assert.equal(result.id,'server-0');assert.equal((await b.pending()).length,0);
 assert.match(shared.calls[0].body.request_id,/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
 assert.equal(shared.server.size,1);
 let entered=false;await b.ctx.withOfflineQueueLock('alice',()=>{entered=true});assert.equal(entered,true);
 assert.equal(a.intervals.size,0);assert.equal(b.intervals.size,0);await a.close();await b.close();
});
