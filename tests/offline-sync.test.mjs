import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {randomUUID} from 'node:crypto';
const source=readFileSync(new URL('../web/offline.js',import.meta.url),'utf8');
const localID=()=> 'local:'+randomUUID();

for(const offline of [false,true])test('attachment upload retains its initiating book while waiting for the device queue lock: '+offline,async()=>{
 const h=harness();h.ctx.native=()=>'/books/'+h.ctx.state.book.id+'/native';let enter,finish;h.ctx.withOfflineQueueLock=(_user,action)=>{enter=action;return new Promise(resolve=>finish=resolve)};
 const uploads=[];h.ctx.uploadRecordFileOnline=async(...args)=>{uploads.push(args);if(offline)throw Error('network unavailable');return {id:'attachment'}};h.ctx.navigator.onLine=!offline;
 const pending=h.ctx.uploadRecordFile('transaction-A',{name:'receipt.txt',size:7});h.ctx.state.book={id:'B'};finish(await enter());await pending;
 assert.equal(uploads[0][3],'/books/A/native');assert.equal(uploads[0][4],'synthetic-A');
 const files=[...h.records].filter(([key])=>key.startsWith('files:'));assert.equal(files.length,offline?1:0);if(offline){assert.equal(files[0][1].path,'/books/A/native');assert.equal(files[0][1].trans_id,'transaction-A')}
});

function harness(shared={}){
 const records=shared.records||new Map(),server=shared.server||new Map(),receipts=shared.receipts||new Map(),calls=shared.calls||[],notices=[],dialogs=[],button={},counter=shared.counter||{sequence:0};let user='user-A',failure,storageFailure;
 const respond=(status,body)=>({ok:status<400,status,json:async()=>structuredClone(body)});
 function request(path,method='GET',body){
  calls.push({path,method,body:structuredClone(body)});
  if(method==='GET'){
   const m=path.match(/^(\/books\/[^/]+\/native)\/rows\/([^?]+)\?(.+)$/);if(m){const id=new URLSearchParams(m[3]).get('filter.'+m[2]+'ID'),row=server.get(m[1]+'/catalog/'+m[2]+'/'+id);return respond(200,{rows:row&&!row.deleted?[{...row.fields,[m[2]+'ID']:id,_revision:row.revision}]:[]})}
   const row=server.get(path);return respond(row?200:404,row?{id:row.id,revision:row.revision,...row.fields}:{error:'missing'});
  }
  const receiptKey=method+':'+path+':'+body.request_id,hash=JSON.stringify(body),receipt=receipts.get(receiptKey);
  if(receipt){if(receipt.hash!==hash)return respond(409,{error:'request body changed'});return respond(200,receipt.result)}
  if(method==='POST'){const id='server-'+(++counter.sequence),target=path+'/'+id;server.set(target,{id,fields:structuredClone(body.fields||body),revision:1});const result={id};receipts.set(receiptKey,{hash,result});return respond(201,result)}
  const row=server.get(path);if(!row||row.deleted)return respond(404,{error:'missing'});if(body.revision!==row.revision)return respond(409,{error:'version conflict'});
  Object.assign(row.fields,body.fields||{});row.revision++;if(method==='DELETE')row.deleted=true;const result={id:row.id};receipts.set(receiptKey,{hash,result});return respond(200,result);
 }
 const ctx=vm.createContext({withOfflineQueueLease:async(user,action)=>action(),structuredClone,URL,URLSearchParams,navigator:{onLine:true,locks:shared.locks||lockManager()},state:{token:'synthetic-A',user:{id:user},book:{id:'A'},objects:[{name:'Crypto',columns:[{name:'CryptoID',pk:1}]}]},sessionStorage:{getItem:k=>k==='ledger_uid'?user:null},document:{querySelector:()=>null,body:{classList:{add(){},toggle(){}}}},crypto:{randomUUID},operationNames:{expense:'支出',income:'收入',crypto_buy:'数字货币买入'},$:()=>button,esc:String,notice:e=>notices.push(String(e)),dialog:(title,html,save)=>dialogs.push({title,html,save}),fetch:async(path,options={})=>{const method=options.method||'GET',body=options.body?JSON.parse(options.body):undefined,result=request(path.slice(4),method,body);return failure?failure({path:path.slice(4),method,body,result,signal:options.signal}):result}});
 vm.runInContext(source,ctx);
 ctx.localRecords=async(store,action,value)=>{if(storageFailure)storageFailure(store,action,value);const k=store+':'+(typeof value==='string'?value:value?.key);if(action==='get')return structuredClone(records.get(k));if(action==='put')records.set(k,structuredClone(value));if(action==='delete')records.delete(k);if(action==='all')return [...records].filter(([key])=>key.startsWith(store+':')).map(([,row])=>structuredClone(row))};
 ctx.api=async(path,method='GET',body)=>{const result=request(path,method,body);const data=await result.json();if(!result.ok)throw Object.assign(Error(data.error),{status:result.status});return data};
 function queue(key,path,method,body,extra={}){const row={key:'user-A:'+key,user:'user-A',path,method,body:{request_id:key,...body},created:records.size+1,...extra};records.set('pending:'+row.key,structuredClone(row));return row}
 return {ctx,records,server,calls,notices,dialogs,queue,run:code=>vm.runInContext(code,ctx),pending:()=>[...records].filter(([k])=>k.startsWith('pending:')).map(([,v])=>v),fail(fn){failure=fn},storageFail(fn){storageFailure=fn},switchUser(){user='user-B';ctx.state.token='synthetic-B'}};
}

for(const kind of ['catalog/Crypto','transactions'])test('offline '+kind+' creation, edit and delete use successive server revisions',async()=>{
 const h=harness(),id=localID(),base='/books/A/native/'+kind;
 h.queue('create',base,'POST',{fields:{name:'before'}},{local_id:id});h.queue('edit',base+'/'+id,'PATCH',{fields:{name:'after'},revision:0});h.queue('delete',base+'/'+id,'DELETE',{revision:0});
 await h.run('syncPending()');assert.equal(h.pending().length,0);assert.deepEqual(h.calls.map(c=>[c.method,c.body.revision]),[['POST',undefined],['PATCH',1],['DELETE',2]]);assert.equal([...h.server.values()][0].revision,3);assert.equal([...h.server.values()][0].deleted,true);
});

test('same-time dependencies are retried in the same synchronization pass',async()=>{
 const h=harness(),id=localID(),base='/books/A/native/catalog/Crypto';
 h.queue('edit',base+'/'+id,'PATCH',{fields:{name:'after'},revision:0},{created:1});h.queue('create',base,'POST',{fields:{name:'before'}},{local_id:id,created:1});await h.run('syncPending()');assert.equal(h.pending().length,0);assert.deepEqual(h.calls.map(c=>c.method),['POST','PATCH']);
});

test('a lost successful response replays the exact resolved request without duplicate changes',async()=>{
 const h=harness(),id=localID(),base='/books/A/native/catalog/Crypto';h.queue('create',base,'POST',{fields:{name:'before'}},{local_id:id});await h.run('syncPending()');h.queue('edit',base+'/'+id,'PATCH',{fields:{name:'after'},revision:0});let lost=true;
 h.fail(({method,result})=>{if(method==='PATCH'&&lost){lost=false;throw TypeError('connection lost after commit')}return result});await h.run('syncPending()');assert.equal(h.pending().length,1);assert.equal(h.pending()[0].body.revision,1);assert.equal([...h.server.values()][0].revision,2);
 await h.run('syncPending()');assert.equal(h.pending().length,0);assert.equal([...h.server.values()][0].revision,2);const edits=h.calls.filter(c=>c.method==='PATCH');assert.deepEqual(edits[0].body,edits[1].body);
});

test('a crash between revision persistence and queue removal keeps the replay body stable',async()=>{
 const h=harness(),id=localID(),base='/books/A/native/catalog/Crypto';h.queue('create',base,'POST',{fields:{name:'before'}},{local_id:id});await h.run('syncPending()');h.queue('edit',base+'/'+id,'PATCH',{fields:{name:'after'},revision:0});let crash=true;
 h.storageFail((store,action)=>{if(crash&&store==='pending'&&action==='delete'){crash=false;throw Error('simulated interruption')}});await assert.rejects(h.run('syncPending()'),/simulated interruption/);assert.equal(h.pending()[0].body.revision,1);await h.run('syncPending()');assert.equal(h.pending().length,0);assert.equal([...h.server.values()][0].revision,2);const edits=h.calls.filter(c=>c.method==='PATCH');assert.deepEqual(edits[0].body,edits[1].body);
});

test('member edits cause a conflict instead of silently adopting a fresh server version',async()=>{
 const h=harness(),id=localID(),base='/books/A/native/catalog/Crypto';h.queue('create',base,'POST',{fields:{name:'before'}},{local_id:id});await h.run('syncPending()');const serverRow=[...h.server.values()][0];serverRow.fields.name='member change';serverRow.revision=2;h.queue('edit',base+'/'+id,'PATCH',{fields:{name:'offline change'},revision:0});await h.run('syncPending()');assert.equal(h.pending()[0].status,409);assert.equal(serverRow.fields.name,'member change');assert.equal(h.calls.at(-1).body.revision,1);
});

test('a successful creation missing its response ID stays queued until its receipt can be read',async()=>{
 const h=harness(),id=localID(),base='/books/A/native/catalog/Crypto';h.queue('create',base,'POST',{fields:{name:'before'}},{local_id:id});h.queue('edit',base+'/'+id,'PATCH',{fields:{name:'after'},revision:0});let missing=true;
 h.fail(({method,result})=>{if(method==='POST'&&missing){missing=false;return {ok:true,status:201,json:async()=>({})}}return result});await h.run('syncPending()');assert.equal(h.pending().length,2);assert.equal(h.server.size,1);await h.run('syncPending()');assert.equal(h.pending().length,0);assert.equal(h.server.size,1);assert.equal([...h.server.values()][0].revision,2);
});

test('conflict review resolves the temporary ID in its own book and waits for explicit confirmation',async()=>{
 const h=harness(),id=localID(),root='/books/B/native',path=root+'/catalog/Crypto/server-B';h.server.set(path,{id:'server-B',fields:{CryptoName:'server value'},revision:3});h.records.set('reads:user-A:offline-ids',{key:'user-A:offline-ids',user:'user-A',data:{[id]:'server-B'}});const row=h.queue('edit',root+'/catalog/Crypto/'+id,'PATCH',{fields:{CryptoName:'local value'},revision:0},{status:409});
 await h.ctx.resolvePendingConflict(row.key);assert.equal(h.dialogs.length,1);assert.equal(h.calls.length,1);assert.ok(h.calls[0].path.startsWith(root+'/rows/'));assert.equal(h.server.get(path).revision,3);
 await h.dialogs[0].save();assert.equal(h.pending().length,0);assert.equal(h.server.get(path).revision,4);assert.equal(h.server.get(path).fields.CryptoName,'local value');assert.equal(h.calls.at(-1).body.revision,3);
});

test('a login change after review prevents submitting another user queue',async()=>{
 const h=harness(),path='/books/A/native/catalog/Crypto/existing';h.server.set(path,{id:'existing',fields:{CryptoName:'server'},revision:2});const row=h.queue('edit',path,'PATCH',{fields:{CryptoName:'local'},revision:1});await h.ctx.resolvePendingConflict(row.key);h.switchUser();await assert.rejects(h.dialogs[0].save(),/登录用户已切换/);assert.equal(h.server.get(path).revision,2);
});

test('literal local: text in a memo does not create an imaginary dependency',async()=>{
 const h=harness();h.queue('memo','/books/A/native/transactions','POST',{remark:'local: a memo with a colon',kind:'expense'},{local_id:localID()});await h.run('syncPending()');assert.equal(h.pending().length,0);assert.equal(h.calls.length,1);
});

test('editing then deleting an existing record advances only this device queued revisions',async()=>{
 const h=harness(),path='/books/A/native/catalog/Crypto/existing';h.server.set(path,{id:'existing',fields:{name:'before'},revision:5});h.queue('edit',path,'PATCH',{fields:{name:'after'},revision:5});h.queue('delete',path,'DELETE',{revision:5});await h.run('syncPending()');assert.equal(h.pending().length,0);assert.equal(h.server.get(path).revision,7);assert.deepEqual(h.calls.map(c=>c.body.revision),[5,6]);
});

test('an already stale queued edit is not rebased onto another successful edit',async()=>{
 const h=harness(),path='/books/A/native/catalog/Crypto/existing';h.server.set(path,{id:'existing',fields:{name:'before'},revision:5});h.queue('edit',path,'PATCH',{fields:{name:'current draft'},revision:5});h.queue('older',path,'PATCH',{fields:{name:'stale draft'},revision:4});await h.run('syncPending()');assert.equal(h.pending().length,1);assert.equal(h.pending()[0].status,409);assert.equal(h.server.get(path).fields.name,'current draft');assert.equal(h.calls.at(-1).body.revision,4);
});

test('logout cache cleanup preserves pending ID mappings and removes other private reads',async()=>{
 const h=harness(),id=localID();h.queue('edit','/books/A/native/catalog/Crypto/'+id,'PATCH',{fields:{name:'pending'},revision:0});for(const suffix of ['offline-ids','offline-revisions','/me','/books/A/native/rows/Crypto'])h.records.set('reads:user-A:'+suffix,{key:'user-A:'+suffix,user:'user-A',data:{[id]:suffix==='offline-ids'?'server-1':1}});h.records.set('snapshots:user-A:A',{key:'user-A:A',user:'user-A',data:{private:true}});h.records.set('reads:user-B:/me',{key:'user-B:/me',user:'user-B',data:{}});
 await h.run('clearReadCache()');assert.equal(h.records.has('reads:user-A:offline-ids'),true);assert.equal(h.records.has('reads:user-A:offline-revisions'),true);assert.equal(h.records.has('reads:user-A:/me'),false);assert.equal(h.records.has('snapshots:user-A:A'),false);assert.equal(h.records.has('reads:user-B:/me'),true);
 h.records.delete('pending:user-A:edit');await h.run('clearReadCache()');assert.equal(h.records.has('reads:user-A:offline-ids'),false);assert.equal(h.records.has('reads:user-A:offline-revisions'),false);
});

test('catalog conflict review shows editable Chinese fields without server metadata',()=>{
 const h=harness();h.ctx.esc=value=>String(value).replaceAll('<','&lt;').replaceAll('>','&gt;');const html=h.ctx.offlineConflictHTML({body:{fields:{CryptoCode:'000001',CryptoName:'<本机>',CryptoNamePY:'',CryptoMinUnit:6}}},{CryptoCode:'000001',CryptoName:'服务器',CryptoNamePY:'FuWuQi',CryptoMinUnit:8,CloudSign:1,ModifyDate:123,_revision:2});
 assert.match(html,/数字货币名称/);assert.match(html,/&lt;本机&gt;/);assert.match(html,/保存时自动生成/);assert.match(html,/6 位小数/);for(const key of ['CloudSign','ModifyDate','_revision','CryptoName'])assert.equal(html.includes(key),false);
});

test('review identifies its source book and keeps a draft when the record changes again',async()=>{
 const h=harness(),path='/books/B/native/catalog/Crypto/existing';h.ctx.state.books=[{id:'A',name:'当前账本'},{id:'B',name:'来源账本'}];h.server.set(path,{id:'existing',fields:{CryptoName:'reviewed value'},revision:3});const row=h.queue('edit',path,'PATCH',{fields:{CryptoName:'local value'},revision:1});await h.ctx.resolvePendingConflict(row.key);assert.match(h.dialogs[0].html,/所属账本：来源账本/);h.server.get(path).revision=4;h.server.get(path).fields.CryptoName='changed again';await assert.rejects(h.dialogs[0].save(),/资料再次变化/);assert.equal(h.pending().length,1);assert.equal(h.server.get(path).fields.CryptoName,'changed again');
});

function lockManager(){const active=new Set(),waiting=new Map();return {async request(name,options,callback){if(active.has(name)){if(options.ifAvailable)return callback(null);await new Promise(resolve=>{if(!waiting.has(name))waiting.set(name,[]);waiting.get(name).push(resolve)})}else active.add(name);try{return await callback({name})}finally{const next=waiting.get(name)?.shift();if(next)next();else active.delete(name)}}}}
function sharedDevice(){return {records:new Map(),server:new Map(),receipts:new Map(),calls:[],counter:{sequence:0},locks:lockManager()}}

test('two tabs cannot consume the same queue while the first request is in flight',async()=>{
 const shared=sharedDevice(),first=harness(shared),second=harness(shared),path='/books/A/native/catalog/Crypto/existing';first.server.set(path,{id:'existing',fields:{name:'before'},revision:5});first.queue('one',path,'PATCH',{fields:{name:'after'},revision:5});first.queue('two',path,'DELETE',{revision:5});let resume,started;const onStart=new Promise(r=>started=r);
 first.fail(async({result})=>{started();await new Promise(r=>resume=r);return result});const run=first.ctx.syncPending();await onStart;await second.ctx.syncPending();assert.equal(shared.calls.length,1);assert.equal(first.pending().length,2);first.fail(null);resume();await run;assert.equal(first.pending().length,0);assert.equal(first.server.get(path).revision,7);assert.equal(shared.calls.length,2);
});

test('an attempted request is retained when the next offline edit is queued',async()=>{
 const h=harness({locks:lockManager()}),path='/books/A/native/catalog/Crypto/existing';h.server.set(path,{id:'existing',fields:{name:'before'},revision:5});h.queue('one',path,'PATCH',{fields:{name:'after'},revision:5});let lost=true;h.fail(({method,result})=>{if(method==='PATCH'&&lost){lost=false;throw TypeError('lost after commit')}return result});await h.ctx.syncPending();assert.equal(h.pending()[0].attempted,true);
 await h.ctx.queueOfflineMutation(path,'PATCH',{fields:{name:'last draft'},revision:5,request_id:'two'});assert.equal(h.pending().length,2);await h.ctx.syncPending();assert.equal(h.pending().length,0);assert.equal(h.server.get(path).revision,7);assert.equal(h.server.get(path).fields.name,'last draft');assert.deepEqual(h.calls[0].body,h.calls[1].body);assert.equal(h.calls[2].body.revision,6);
});

test('an online edit of a queued local record joins the queue rather than sending an invalid ID',async()=>{
 const h=harness({locks:lockManager()}),id=localID(),base='/books/A/native/catalog/Crypto';h.queue('create',base,'POST',{fields:{CryptoName:'new'}},{local_id:id});
 const result=await h.ctx.offlineAPI(base+'/'+id,'PATCH',{fields:{CryptoName:'edited'},revision:0,request_id:'edit'},{Authorization:'Bearer synthetic-A'});assert.equal(result.queued,true);assert.equal(h.calls.length,0);await h.ctx.syncPending();assert.equal(h.pending().length,0);assert.equal(h.server.size,1);assert.equal([...h.server.values()][0].fields.CryptoName,'edited');
});

test('losing a direct successful response cannot let a later edit replace its receipt',async()=>{
 const h=harness({locks:lockManager()}),path='/books/A/native/catalog/Crypto/existing';h.server.set(path,{id:'existing',fields:{name:'before'},revision:5});let lost=true;h.fail(({method,result})=>{if(method==='PATCH'&&lost){lost=false;throw TypeError('direct response lost')}return result});
 await h.ctx.offlineAPI(path,'PATCH',{fields:{name:'one'},revision:5,request_id:'one'},{});assert.equal(h.pending()[0].attempted,true);await h.ctx.offlineAPI(path,'PATCH',{fields:{name:'two'},revision:5,request_id:'two'},{});assert.equal(h.pending().length,2);assert.equal(h.calls.length,1);await h.ctx.syncPending();assert.equal(h.pending().length,0);assert.equal(h.server.get(path).revision,7);assert.equal(h.server.get(path).fields.name,'two');
});

for(const change of ['remove','modify'])test('conflict confirmation cannot resurrect or overwrite a draft '+change+'d in another tab',async()=>{
 const h=harness({locks:lockManager()}),path='/books/A/native/catalog/Crypto/existing';h.server.set(path,{id:'existing',fields:{CryptoName:'server'},revision:3});const row=h.queue('edit',path,'PATCH',{fields:{CryptoName:'reviewed'},revision:1});await h.ctx.resolvePendingConflict(row.key);if(change==='remove')h.records.delete('pending:'+row.key);else{const latest=h.records.get('pending:'+row.key);latest.body.fields.CryptoName='new local draft'}
 await assert.rejects(h.dialogs[0].save(),/其他页面/);assert.equal(h.server.get(path).revision,3);assert.equal(h.pending().length,change==='remove'?0:1);
});

test('transaction conflicts show Chinese amounts, nested lines and exact quantities without internal keys',()=>{
 const h=harness();h.ctx.esc=value=>String(value).replaceAll('<','&lt;').replaceAll('>','&gt;');const body={kind:'crypto_buy',account_id:'A1',object_id:'C1',quantity:'1.00000000000000000001',price:'1',remark:'<草稿>',tags:['T1'],request_id:'secret-request',revision:1,splits:[{kind:'expense',category_id:'S1',amount:'2.00',remark:'明细'}]},refs={Account:[{AccountID:'A1',AccountName:'来源资金'}],Crypto:[{CryptoID:'C1',CryptoName:'原产品'}],Tag:[{TagID:'T1',TagName:'原标签'}],Subject:[{SubjectID:'S1',SubjectName:'原分类'}]};
 const html=h.ctx.offlineConflictHTML({path:'/books/B/native/transactions/t',method:'PUT',body},{...body,quantity:'1',revision:7,request_id:'server-internal'},refs);for(const text of ['业务账户','来源资金','原产品','原标签','原分类','1.00000000000000000001','&lt;草稿&gt;','第 1 项'])assert.ok(html.includes(text),text);for(const hidden of ['request_id','secret-request','server-internal','revision','account_id','category_id'])assert.ok(!html.includes(hidden),hidden);
 const removed=h.ctx.offlineConflictHTML({path:'/books/B/native/transactions/t',method:'DELETE',body:{revision:1}},{kind:'expense',amount:'10'});assert.match(removed,/删除整笔交易/);assert.match(removed,/10/);
 const catalogRemoved=h.ctx.offlineConflictHTML({path:'/books/B/native/catalog/Crypto/c',method:'DELETE',body:{revision:1}},{CryptoID:'c',CryptoName:'服务器产品',CloudSign:1,ModifyDate:123});assert.match(catalogRemoved,/删除整项资料/);assert.match(catalogRemoved,/服务器产品/);assert.ok(!catalogRemoved.includes('CloudSign'));assert.ok(!catalogRemoved.includes('删除整笔交易'));
});

test('cross-book transaction references are fetched from the queue book, including holding adjustment products',async()=>{
 const h=harness(),root='/books/B/native';h.server.set(root+'/transactions/t',{id:'t',fields:{kind:'holding_adjust',account_id:'account-B',object_id:'crypto-B',quantity:'1',cost:'1'},revision:3});h.server.set(root+'/catalog/Account/account-B',{id:'account-B',fields:{AccountName:'B账户',AccountTypeID:66},revision:1});h.server.set(root+'/catalog/Crypto/crypto-B',{id:'crypto-B',fields:{CryptoName:'B产品'},revision:1});const row=h.queue('adjust',root+'/transactions/t','PUT',{kind:'holding_adjust',account_id:'account-B',object_id:'crypto-B',quantity:'2',cost:'2',revision:1});
 await h.ctx.resolvePendingConflict(row.key);assert.equal(h.dialogs.length,1);assert.match(h.dialogs[0].html,/B账户/);assert.match(h.dialogs[0].html,/B产品/);assert.ok(h.calls.every(c=>c.path.startsWith(root)));
});

test('a login change during a failed direct write keeps the draft under its original user',async()=>{
 const h=harness({locks:lockManager()}),path='/books/A/native/catalog/Crypto/existing';h.server.set(path,{id:'existing',fields:{name:'before'},revision:1});h.fail(()=>{h.switchUser();throw TypeError('lost after switching login')});const result=await h.ctx.offlineAPI(path,'PATCH',{fields:{name:'original user draft'},revision:1,request_id:'old-user'},{});assert.equal(result.queued,true);assert.equal(h.pending()[0].user,'user-A');assert.equal(h.pending()[0].key,'user-A:old-user');assert.equal((await h.ctx.pendingRecords()).length,0);
});

test('a failed replacement write never deletes the previous unsent draft',async()=>{
 const h=harness({locks:lockManager()}),path='/books/A/native/catalog/Crypto/existing';h.queue('previous',path,'PATCH',{fields:{name:'keep me'},revision:1});h.storageFail((store,action)=>{if(store==='pending'&&action==='put')throw Error('device storage full')});await assert.rejects(h.ctx.queueOfflineMutation(path,'PATCH',{fields:{name:'new draft'},revision:1,request_id:'new'}),/storage full/);assert.equal(h.pending().length,1);assert.equal(h.pending()[0].body.fields.name,'keep me');
});

test('timed-out writes remain replayable and release the cross-tab lock',async()=>{
 const h=harness({locks:lockManager()}),path='/books/A/native/catalog/Crypto/existing';h.server.set(path,{id:'existing',fields:{name:'before'},revision:1});h.ctx.AbortController=AbortController;h.ctx.setTimeout=callback=>{queueMicrotask(callback);return 1};h.ctx.clearTimeout=()=>{};h.fail(({signal})=>new Promise((resolve,reject)=>{if(signal.aborted)reject(Error('timeout'));else signal.addEventListener('abort',()=>reject(Error('timeout')))}));
 await h.ctx.offlineAPI(path,'PATCH',{fields:{name:'after'},revision:1,request_id:'timeout'},{});assert.equal(h.pending().length,1);assert.equal(h.pending()[0].attempted,true);h.ctx.AbortController=undefined;h.fail(null);await h.ctx.syncPending();assert.equal(h.pending().length,0);assert.equal(h.server.get(path).revision,2);assert.deepEqual(h.calls[0].body,h.calls[1].body);
});

test('conflict review requires a live server record and never confirms cached versions',async()=>{
 const h=harness(),path='/books/A/native/catalog/Crypto/existing';h.server.set(path,{id:'existing',fields:{CryptoName:'server'},revision:3});const row=h.queue('edit',path,'PATCH',{fields:{CryptoName:'draft'},revision:1});h.ctx.navigator.onLine=false;await h.ctx.resolvePendingConflict(row.key);assert.equal(h.dialogs.length,0);assert.match(h.notices.at(-1),/需要联网/);assert.equal(h.pending().length,1);
 h.ctx.navigator.onLine=true;h.fail(()=>{throw TypeError('server unavailable')});await h.ctx.resolvePendingConflict(row.key);assert.equal(h.dialogs.length,0);assert.equal(h.pending().length,1);
});

test('a completed request clears stale offline presentation after the server recovers',async()=>{
 const h=harness();let offline=true;h.ctx.AbortController=AbortController;h.ctx.setTimeout=setTimeout;h.ctx.clearTimeout=clearTimeout;h.ctx.document.body.classList.toggle=(name,value)=>{if(name==='offline-mode')offline=value};await h.ctx.offlineMutationFetch('/api/books/A/native/transactions/missing',{});assert.equal(offline,false);
});

test('newer complete memo reads take precedence over an older offline book snapshot',async()=>{
 const h=harness(),path='/books/A/native/memo-presets';h.records.set('snapshots:user-A:A',{key:'user-A:A',user:'user-A',at:1,data:{objects:{},extras:{'/memo-presets':{rows:[{id:'old',text:'old'}]}}}});h.records.set('reads:user-A:'+path,{key:'user-A:'+path,user:'user-A',at:2,data:{rows:[{id:'new',text:'fresh'}]}});assert.equal((await h.ctx.readOfflineSnapshot(path)).rows[0].text,'fresh');
});

for(const method of ['PATCH','DELETE'])test('encoded temporary catalog IDs preserve offline edits and resolve after creation: '+method,async()=>{
 const h=harness(),id=localID(),base='/books/A/native/catalog/Currency',encoded=encodeURIComponent(id);h.ctx.state.objects=[{name:'Currency',columns:[{name:'CurrencyID',pk:1}]}];h.queue('new',base,'POST',{fields:{CurrencyName:'before',EnAbbr:'USD'}},{local_id:id});await h.ctx.offlineAPI(base+'/'+encoded,method,{fields:{CurrencyName:'after'},revision:0,request_id:'next'},{});assert.equal(h.calls.length,0);
 const rows=await h.ctx.mergeOfflineCatalog('/books/A/native/rows/Currency',{rows:[],total:0,columns:[{name:'CurrencyID',pk:1}]});assert.equal(rows.rows.length,method==='DELETE'?0:1);if(method==='PATCH')assert.equal(rows.rows[0].CurrencyName,'after');await h.ctx.syncPending();assert.equal(h.pending().length,0);assert.equal(h.calls[1].path,base+'/server-1');assert.equal(h.calls[1].body.revision,1);
});
test('legacy failed encoded-ID operations recover their creation revision without losing their draft',async()=>{
 const h=harness(),id=localID(),base='/books/A/native/catalog/Currency';h.queue('new',base,'POST',{fields:{CurrencyName:'before'}},{local_id:id});h.queue('old',base+'/'+encodeURIComponent(id),'PATCH',{fields:{CurrencyName:'after'},revision:0},{status:400,error:'record not found',resolved_revision:true,attempted:true});await h.ctx.syncPending();assert.equal(h.pending().length,0);assert.equal([...h.server.values()][0].fields.CurrencyName,'after');assert.equal([...h.server.values()][0].revision,2);
});
