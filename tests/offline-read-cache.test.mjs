import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {randomUUID} from 'node:crypto';
import {IDBFactory} from 'fake-indexeddb';

const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve}};
const catalog=rows=>({rows,total:rows.length,offset:0,columns:[{name:'TagID',pk:1}]});
function page(shared={indexedDB:new IDBFactory()}){
 let user='alice',request=async()=>({ok:true,status:200,json:async()=>({value:'online'})});
 const state={token:'alice-token',user:{id:'alice'},book:{id:'A'},bookEpoch:1,objects:[{name:'Tag',columns:[{name:'TagID',pk:1}]}]},scope=vm.createContext({indexedDB:shared.indexedDB,state,URL,URLSearchParams,structuredClone,AbortController,crypto:{randomUUID},setTimeout,clearTimeout,setInterval:()=>1,clearInterval(){},navigator:{onLine:true},sessionStorage:{getItem:()=>user,setItem(_key,value){user=value}},document:{querySelector:()=>null,body:{classList:{add(){},toggle(){}}}},fetch:(...args)=>request(...args),notice(){}});
 for(const name of ['data-loading.js','offline-lock.js','offline-read-cache.js','offline.js'])vm.runInContext(source(name),scope);
 scope.label=name=>name;scope.updateSyncBadge=async()=>{};scope.api=(path,method='GET')=>scope.offlineAPI(path,method,undefined,{Authorization:'Bearer '+state.token});
 return {scope,state,read:scope.api,request:fn=>request=fn,switchUser(){user='bob';state.token='bob-token';state.user={id:'bob'}},async close(){(await scope.richmeDB()).close()}};
}
const response=value=>({ok:true,status:200,json:async()=>value});

test('out-of-order responses from different pages keep the most recently initiated confirmed query',async()=>{
 const shared={indexedDB:new IDBFactory()},a=page(shared),b=page(shared),entered=deferred(),release=deferred(),path='/books/A/native/dashboard';
 a.request(async()=>{entered.resolve();await release.promise;return response({value:'old'})});b.request(async()=>response({value:'new'}));
 const old=a.read(path);await entered.promise;await b.read(path);release.resolve();await old;
 assert.equal((await a.scope.localRecords('reads','get','alice:'+path)).data.value,'new');await a.close();await b.close();
});

for(const phase of ['headers','json'])test('clearing another page cache fences a pending response during '+phase,async()=>{
 const shared={indexedDB:new IDBFactory()},a=page(shared),b=page(shared),entered=deferred(),release=deferred(),path='/books/A/native/dashboard';
 a.request(async()=>{if(phase==='headers'){entered.resolve();await release.promise}return {ok:true,status:200,json:async()=>{if(phase==='json'){entered.resolve();await release.promise}return {private:'old-account-data'}}}});
 const old=a.read(path),rejected=assert.rejects(old,{name:'OfflineCacheChangedError'});await entered.promise;await b.scope.clearReadCache();release.resolve();await rejected;
 assert.equal(await a.scope.localRecords('reads','get','alice:'+path),undefined);assert.equal((await a.scope.localRecords('reads','all')).filter(r=>!r.key.startsWith('\u0000')).length,0);
 b.request(async()=>response({value:'fresh-after-clear'}));await b.read(path);assert.equal((await a.scope.localRecords('reads','get','alice:'+path)).data.value,'fresh-after-clear');await a.close();await b.close();
});

for(const failure of [false,true])test('switching login cannot return a former session response or borrow the next account cache: '+failure,async()=>{
 const h=page(),entered=deferred(),release=deferred(),path='/books/A/native/dashboard';await h.scope.localRecords('reads','put',{key:'bob:'+path,user:'bob',data:{private:'bob-cache'}});
 h.request(async()=>{entered.resolve();await release.promise;if(failure)throw TypeError('offline');return response({private:'alice-response'})});
 const old=h.read(path),rejected=assert.rejects(old,{name:'SupersededReadError'});await entered.promise;h.switchUser();release.resolve();await rejected;
 assert.equal(await h.scope.localRecords('reads','get','alice:'+path),undefined);assert.equal((await h.scope.localRecords('reads','get','bob:'+path)).data.private,'bob-cache');await h.close();
});

test('clearing a cache during multi-page catalog loading cannot recreate a complete or partial old catalog',async()=>{
 const shared={indexedDB:new IDBFactory()},a=page(shared),b=page(shared),entered=deferred(),release=deferred();let count=0;
 a.request(async()=>{if(++count===1)return response({...catalog([{TagID:'first'}]),total:2});entered.resolve();await release.promise;return response({...catalog([{TagID:'second'}]),total:2})});
 const loading=a.scope.allCatalogRows('Tag'),rejected=assert.rejects(loading,{name:'OfflineCacheChangedError'});await entered.promise;await b.scope.clearReadCache();release.resolve();await rejected;
 assert.equal((await a.scope.localRecords('reads','all')).filter(r=>r.key.includes('/rows/')).length,0);await a.close();await b.close();
});

test('cache invalidation during reference loading preserves the previous complete reference set',async()=>{
 const shared={indexedDB:new IDBFactory()},a=page(shared),b=page(shared),entered=deferred(),release=deferred();a.state.refs={previous:true};
 a.request(async()=>{entered.resolve();await release.promise;return response(catalog([]))});const loading=a.scope.preload(),rejected=assert.rejects(loading,/本机缓存已更新/);await entered.promise;await b.scope.clearReadCache();release.resolve();await rejected;
 assert.equal(a.state.refs.previous,true);await a.close();await b.close();
});

test('an older whole-catalog assembly cannot replace a newer assembly or return after clearing',async()=>{
 const h=page(),old=await h.scope.beginOfflineRead(),fresh=await h.scope.beginOfflineRead(),root='/books/A/native',key='alice:'+root+'/rows/Tag?complete=1';
 await h.scope.rememberCompleteCatalog(root,'Tag',catalog([{TagID:'new'}]),fresh);await h.scope.rememberCompleteCatalog(root,'Tag',catalog([{TagID:'old'}]),old);
 assert.equal((await h.scope.localRecords('reads','get',key)).data.rows[0].TagID,'new');await h.scope.clearReadCache();await h.scope.rememberCompleteCatalog(root,'Tag',catalog([{TagID:'late'}]),fresh);assert.equal(await h.scope.localRecords('reads','get',key),undefined);await h.close();
});

test('offline catalog results with pending edits are never promoted to newer confirmed catalogs',async()=>{
 const h=page(),snapshot={key:'alice:A',user:'alice',at:1,data:{objects:{Tag:catalog([{TagID:'one',TagName:'server-value'}])}}};
 await h.scope.localRecords('snapshots','put',snapshot);await h.scope.localRecords('pending','put',{key:'alice:edit',user:'alice',path:'/books/A/native/catalog/Tag/one',method:'PATCH',body:{fields:{TagName:'pending-value'}},created:1});h.request(async()=>{throw TypeError('offline')});
 const rows=await h.scope.allCatalogRows('Tag');assert.equal(rows[0].TagName,'pending-value');assert.equal((await h.scope.localRecords('reads','all')).filter(r=>r.key.includes('/rows/')).length,0);assert.equal((await h.scope.localRecords('snapshots','get','alice:A')).data.objects.Tag.rows[0].TagName,'server-value');await h.close();
});

test('query caching uses initiation time and never turns a delayed response into a newer snapshot substitute',async()=>{
 const h=page(),entered=deferred(),release=deferred(),path='/books/A/native/dashboard?start=2026-12-01&end=2026-12-31';
 h.request(async()=>{entered.resolve();await release.promise;return response({start:'2026-12-01',end:'2026-12-31',value:'older-read'})});const reading=h.read(path);await entered.promise;
 const marker=await h.scope.beginOfflineRead();await h.scope.localRecords('snapshots','put',{key:'alice:A',user:'alice',at:marker.at+1,data:{objects:{},dashboard:{start:'2026-12-01',end:'2026-12-31',value:'snapshot'}}});release.resolve();await reading;
 assert.equal((await h.scope.readOfflineSnapshot(path)).value,'snapshot');await h.close();
});

test('unavailable device storage still permits online reads without writing unguarded private data',async()=>{
 const h=page();h.scope.richmeDB=async()=>{throw Error('storage denied')};assert.equal((await h.read('/books/A/native/dashboard')).value,'online');
});

test('market references bypass persistent cache and cannot fall back to an old quote offline',async()=>{
 const h=page(),path='/books/A/native/funds/F/market-reference';let mode;
 h.request(async(_path,options)=>{mode=options.cache;return response({quote:{estimate:{price:1.2345}}})});
 assert.equal((await h.read(path)).quote.estimate.price,1.2345);assert.equal(mode,'no-store');assert.equal(await h.scope.localRecords('reads','get','alice:'+path),undefined);
 await h.scope.localRecords('reads','put',{key:'alice:'+path,user:'alice',at:1,data:{quote:{estimate:{price:9.9}}}});
 h.request(async()=>{throw TypeError('offline')});await assert.rejects(h.read(path),/该功能需要联网/);await h.close();
});

test('a complete newer snapshot prevents deleted transaction details from reappearing through old caches',async()=>{
 const h=page(),path='/books/A/native/transactions/gone';await h.scope.localRecords('reads','put',{key:'alice:'+path,user:'alice',at:1,data:{id:'gone',amount:'99'}});await h.scope.localRecords('snapshots','put',{key:'alice:A',user:'alice',at:10,data:{objects:{Trans:{rows:[],total:0}},operations:{}}});h.request(async()=>{throw TypeError('offline')});
 await assert.rejects(h.read(path),error=>error.status===404);await h.close();
});

test('existing transactions with incomplete offline operation data require a live read instead of older editable details',async()=>{
 const h=page(),path='/books/A/native/transactions/existing';await h.scope.localRecords('reads','put',{key:'alice:'+path,user:'alice',at:1,data:{id:'existing',amount:'old'}});await h.scope.localRecords('snapshots','put',{key:'alice:A',user:'alice',at:10,data:{objects:{Trans:{rows:[{TransID:'existing'}],total:1}},operations:{}}});h.request(async()=>{throw TypeError('offline')});
 await assert.rejects(h.read(path),/离线详情不完整/);await h.close();
});

test('catalog record details use the complete snapshot, merge pending changes and reject removed old rows',async()=>{
 const h=page(),root='/books/A/native/catalog/Tag/';await h.scope.localRecords('snapshots','put',{key:'alice:A',user:'alice',at:10,data:{objects:{Tag:catalog([{TagID:'one',TagName:'current'}])}}});await h.scope.localRecords('reads','put',{key:'alice:'+root+'gone',user:'alice',at:1,data:{TagID:'gone',TagName:'old'}});await h.scope.localRecords('pending','put',{key:'alice:edit',user:'alice',path:root+'one',method:'PATCH',body:{fields:{TagName:'pending'}},created:1});h.request(async()=>{throw TypeError('offline')});
 assert.equal((await h.read(root+'one')).TagName,'pending');await assert.rejects(h.read(root+'gone'),error=>error.status===404);await h.close();
});

for(const family of ['transactions/gone','catalog/Tag/gone'])test('a confirmed 404 survives going offline until a newer confirmed record exists: '+family,async()=>{
 const h=page(),path='/books/A/native/'+family;
 await h.scope.localRecords('snapshots','put',{key:'alice:A',user:'alice',at:1,data:{objects:{Tag:catalog([{TagID:'gone',TagName:'old'}]),Trans:{rows:[{TransID:'gone'}],total:1}},operations:{gone:{id:'gone',amount:'old'}}}});
 h.request(async()=>({ok:false,status:404,json:async()=>({error:'record missing'})}));await assert.rejects(h.read(path),error=>error.status===404);h.request(async()=>{throw TypeError('offline')});await assert.rejects(h.read(path),error=>error.status===404);
 h.request(async()=>response({id:'gone',value:'restored'}));await h.read(path);h.request(async()=>{throw TypeError('offline')});assert.equal((await h.read(path)).value,'restored');await h.close();
});

test('a more recent complete snapshot can supersede an older cached not-found result',async()=>{
 const h=page(),path='/books/A/native/transactions/restored',context=await h.scope.beginOfflineRead();await h.scope.saveOfflineRead(context,path,null,404);await h.scope.localRecords('snapshots','put',{key:'alice:A',user:'alice',at:context.at+1,data:{objects:{Trans:{rows:[{TransID:'restored'}],total:1}},operations:{restored:{id:'restored',amount:'1.23'}}}});h.request(async()=>{throw TypeError('offline')});assert.equal((await h.read(path)).amount,'1.23');await h.close();
});

test('pending local operations remain readable with encoded IDs and pending deletion requires queue review',async()=>{
 const h=page(),id='local:'+randomUUID(),path='/books/A/native/transactions/'+encodeURIComponent(id);await h.scope.localRecords('pending','put',{key:'alice:create',user:'alice',local_id:id,path:'/books/A/native/transactions',method:'POST',body:{kind:'expense',amount:'12.34'},created:1});h.request(async()=>{throw TypeError('offline')});assert.equal((await h.read(path)).id,id);assert.equal((await h.read(path)).pending,true);
 await h.scope.localRecords('pending','put',{key:'alice:delete',user:'alice',path,method:'DELETE',body:{revision:1},created:2});await assert.rejects(h.read(path),error=>error.code==='offline_pending_delete');await h.close();
});

test('logout cache cleanup preserves pending ID mappings and removes other private reads',async()=>{
 const h=page(),id='local:'+randomUUID();await h.scope.localRecords('pending','put',{key:'alice:edit',user:'alice',path:'/books/A/native/catalog/Tag/'+id,method:'PATCH',body:{fields:{TagName:'pending'},revision:0}});
 for(const suffix of ['offline-ids','offline-revisions','/me','/books/A/native/rows/Tag'])await h.scope.localRecords('reads','put',{key:'alice:'+suffix,user:'alice',data:{[id]:suffix==='offline-ids'?'server-1':1}});
 await h.scope.localRecords('snapshots','put',{key:'alice:A',user:'alice',data:{private:true}});await h.scope.localRecords('reads','put',{key:'bob:/me',user:'bob',data:{}});await h.scope.clearReadCache();
 assert.ok(await h.scope.localRecords('reads','get','alice:offline-ids'));assert.ok(await h.scope.localRecords('reads','get','alice:offline-revisions'));assert.equal(await h.scope.localRecords('reads','get','alice:/me'),undefined);assert.equal(await h.scope.localRecords('snapshots','get','alice:A'),undefined);assert.ok(await h.scope.localRecords('reads','get','bob:/me'));
 await h.scope.localRecords('pending','delete','alice:edit');await h.scope.clearReadCache();assert.equal(await h.scope.localRecords('reads','get','alice:offline-ids'),undefined);assert.equal(await h.scope.localRecords('reads','get','alice:offline-revisions'),undefined);await h.close();
});

test('pending attachments alone keep mappings and files through atomic cache cleanup',async()=>{
 const h=page();await h.scope.localRecords('reads','put',{key:'alice:offline-ids',user:'alice',data:{'local:tx':'server-tx'}});await h.scope.localRecords('files','put',{key:'alice:file',user:'alice',trans_id:'local:tx',request_id:'file'});await h.scope.clearReadCache();assert.ok(await h.scope.localRecords('reads','get','alice:offline-ids'));assert.ok(await h.scope.localRecords('files','get','alice:file'));await h.close();
});

test('a transaction aborted after deleting a snapshot rolls back every cache and generation change',async()=>{
 const h=page();await h.scope.localRecords('reads','put',{key:'alice:/me',user:'alice',data:{name:'private'}});await h.scope.localRecords('snapshots','put',{key:'alice:A',user:'alice',data:{private:true}});const before=await h.scope.localRecords('reads','all'),db=await h.scope.richmeDB(),transaction=db.transaction.bind(db);let aborted=false;
 db.transaction=(names,...args)=>{
  const tx=transaction(names,...args);if(!Array.isArray(names)||!names.includes('pending'))return tx;
  const objectStore=tx.objectStore.bind(tx);tx.objectStore=name=>{const store=objectStore(name);if(name==='snapshots'){const openCursor=store.openCursor.bind(store);store.openCursor=(...params)=>{const request=openCursor(...params);request.addEventListener('success',()=>{const cursor=request.result;if(!cursor)return;const remove=cursor.delete.bind(cursor);cursor.delete=()=>{const deleted=remove();deleted.addEventListener('success',()=>{aborted=true;tx.abort()});return deleted}});return request}}return store};return tx;
 };
 await assert.rejects(h.scope.clearReadCache());db.transaction=transaction;assert.equal(aborted,true);assert.deepEqual(await h.scope.localRecords('reads','all'),before);assert.ok(await h.scope.localRecords('snapshots','get','alice:A'));await h.close();
});

test('a page that lost its device lease cannot clear another page cache',async()=>{
 const shared={indexedDB:new IDBFactory()},a=page(shared),b=page(shared);await b.scope.localRecords('reads','put',{key:'alice:/me',user:'alice',data:{name:'keep'}});
 await a.scope.withOfflineQueueLock('alice',async()=>{await b.scope.localRecords('reads','put',{key:'\u0000richme-offline-lease:alice',user:'alice',owner:'new-owner',expires:Date.now()+15000});await assert.rejects(a.scope.clearReadCacheLocked('alice'),/交由其他页面/);assert.ok(await b.scope.localRecords('reads','get','alice:/me'))});await a.close();await b.close();
});
