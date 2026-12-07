import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {randomUUID} from 'node:crypto';
import {IDBFactory} from 'fake-indexeddb';

const source=readFileSync(new URL('../web/book-deletion.js',import.meta.url),'utf8');
const review={id:'A',name:'家庭日常',emoji:'🏠',members:2,transactions:10,attachments:1,confirmation:'永久删除 家庭日常',revision:'a'.repeat(64)};
function flow({remove=async()=>({deleted:true,id:'A'}),read=async()=>structuredClone(review)}={}){
 const node=()=>({value:'',disabled:false,hidden:false,textContent:'',innerHTML:'',focus(){},classList:{add(){},toggle(){}}});
 const nodes=Object.fromEntries(['bookDeletePassword','bookDeletePhrase','bookDeleteReview','bookDeleteVerify','bookDeleteSubmit','bookDeleteCancel','bookDeleteBack'].map(id=>['#'+id,node()]));nodes['.modal-buttons']=node();
 const form={isConnected:true,querySelector:s=>nodes[s]},error=node(),closeListeners=[];
 const modal={...node(),open:true,addEventListener(event,fn){if(event==='close')closeListeners.push(fn)},close(){this.open=false;for(const fn of closeListeners)fn()}};
 const state={user:{id:'alice'},token:'token',book:{id:'A',role:'owner'},books:[{id:'A'},{id:'B'}],workflowFeatures:{book_deletion:true}};
 const calls=[],cleanups=[];let loaded=0;
 const scope=vm.createContext({state,navigator:{onLine:true},crypto:{randomUUID},esc:String,dialog(){},$:s=>s==='#modalForm'?form:s==='#modal'?modal:error,requestModalClose(){if(state.recordCloseGuard())modal.close()},notice(){},withOfflineQueueLock:async(_user,fn)=>fn(),loadBooks:async()=>{loaded++;state.book={id:'B'}},fetch:async(path,options)=>{calls.push({path,...structuredClone(options)});return {ok:true,json:async()=>options.method==='GET'?read():remove(JSON.parse(options.body))}}});
 vm.runInContext(source,scope);scope.clearDeletedBookCache=async(user,book)=>cleanups.push({user,book});
 return {scope,state,nodes,form,modal,error,calls,cleanups,loaded:()=>loaded,open:()=>scope.showBookDeletion(),submit:()=>form.onsubmit({preventDefault(){}})};
}
function fill(f,password='correct horse battery',phrase=review.confirmation){f.nodes['#bookDeletePassword'].value=password;f.nodes['#bookDeletePhrase'].value=phrase;f.nodes['#bookDeletePhrase'].oninput()}

test('opening and first confirmation never delete; both password and exact text are required',async()=>{
 const f=flow();await f.open();assert.equal(f.calls.length,1);assert.equal(f.calls[0].method,'GET');await f.submit();
 assert.equal(f.nodes['#bookDeleteSubmit'].disabled,true);
 fill(f,'','永久删除 家庭日常');await f.submit();fill(f,'password','删除家庭日常');await f.submit();
 assert.equal(f.calls.length,1);assert.equal(f.cleanups.length,0);
 fill(f);await f.submit();assert.equal(f.calls.length,2);assert.equal(f.calls[1].method,'DELETE');assert.equal(f.calls[1].cache,'no-store');
 assert.equal(f.nodes['#bookDeletePassword'].value,'');assert.equal(f.modal.open,false);assert.deepEqual(f.cleanups,[{user:'alice',book:'A'}]);assert.equal(f.loaded(),1);
});
test('a lost deletion response retries the same request with a freshly entered password',async()=>{
 let count=0;const f=flow({remove:async()=>{if(++count===1)throw TypeError('disconnected');return {deleted:true,id:'A'}}});await f.open();await f.submit();fill(f);await f.submit();
 assert.equal(f.cleanups.length,0);assert.equal(f.modal.open,true);assert.equal(f.nodes['#bookDeletePassword'].value,'');assert.match(f.error.textContent,/结果尚未确认/);
 await f.submit();assert.equal(f.calls.length,2);fill(f);await f.submit();
 const requests=f.calls.filter(call=>call.method==='DELETE').map(call=>JSON.parse(call.body));assert.equal(requests.length,2);assert.equal(requests[0].request_id,requests[1].request_id);assert.equal(requests[0].revision,requests[1].revision);
});
test('double submission and close actions cannot interrupt a deletion in progress',async()=>{
 let finish;const f=flow({remove:()=>new Promise(resolve=>finish=resolve)});await f.open();await f.submit();fill(f);const deleting=f.submit();await new Promise(resolve=>setImmediate(resolve));
 await f.submit();assert.equal(f.calls.filter(call=>call.method==='DELETE').length,1);assert.equal(f.state.recordCloseGuard(),false);f.nodes['#bookDeleteCancel'].onclick();assert.equal(f.modal.open,true);
 finish({deleted:true,id:'A'});await deleting;assert.equal(f.modal.open,false);
});
test('offline, changed sessions and a switched book cannot send a deletion',async()=>{
 const f=flow();await f.open();await f.submit();fill(f);f.state.book={id:'B'};await f.submit();assert.equal(f.calls.length,1);
 f.state.book={id:'A'};f.state.token='other-session';await f.submit();assert.equal(f.calls.length,1);
 const offline=flow();offline.scope.navigator.onLine=false;await assert.rejects(offline.open(),/需要联网/);assert.equal(offline.calls.length,0);
 const viewer=flow();viewer.state.book.role='viewer';await assert.rejects(viewer.open(),/仅账本所有者/);assert.equal(viewer.calls.length,0);
});
test('a failed local cleanup retries cleanup without sending the password or delete again',async()=>{
 const f=flow();let count=0;f.scope.clearDeletedBookCache=async()=>{if(++count===1)throw Error('quota')};await f.open();await f.submit();fill(f);await f.submit();
 assert.equal(f.calls.length,2);assert.match(f.error.textContent,/服务器上的账本已删除/);assert.equal(f.nodes['#bookDeletePassword'].value,'');assert.equal(f.nodes['#bookDeleteCancel'].disabled,true);
 await f.submit();assert.equal(f.calls.length,2);assert.equal(f.modal.open,false);
});
test('a late deletion review cannot reopen after navigation or a book reload',async()=>{
 for(const key of ['renderRevision','bookEpoch']){
  let finish;const f=flow({read:()=>new Promise(resolve=>finish=resolve)}),opening=f.open();await new Promise(resolve=>setImmediate(resolve));
  f.state[key]=1;finish(structuredClone(review));await opening;assert.equal(f.form.onsubmit,undefined);assert.equal(f.calls.length,1);
 }
});

async function storage(){
 const factory=new IDBFactory();
 const db=await new Promise((resolve,reject)=>{const r=factory.open('test',1);r.onupgradeneeded=()=>{for(const name of ['reads','snapshots','pending','files'])r.result.createObjectStore(name,{keyPath:'key'})};r.onsuccess=()=>resolve(r.result);r.onerror=()=>reject(r.error)});
 const localRecords=(name,action,value)=>new Promise((resolve,reject)=>{const tx=db.transaction(name,action==='get'||action==='all'?'readonly':'readwrite'),s=tx.objectStore(name);let request=action==='put'?s.put(value):action==='get'?s.get(value):s.getAll();let result;request.onsuccess=()=>result=request.result;tx.oncomplete=()=>resolve(result);tx.onerror=()=>reject(tx.error)});
 const scope=vm.createContext({state:{token:'token'},crypto:{randomUUID},richmeDB:async()=>db,localRecords,offlineUser:()=> 'alice'});
 vm.runInContext(readFileSync(new URL('../web/offline-read-cache.js',import.meta.url),'utf8'),scope);vm.runInContext(source,scope);
 return {db,scope,put:(name,value)=>localRecords(name,'put',value),all:name=>localRecords(name,'all')};
}
test('deletion clears only the selected book and user, including snapshots and pending attachments',async()=>{
 const h=await storage();
 for(const [name,rows] of Object.entries({reads:[{key:'alice:/books',user:'alice',data:[{id:'A'},{id:'AB'}]},{key:'alice:/books/A/native/dashboard',user:'alice'},{key:'alice:/books/AB/native/dashboard',user:'alice'},{key:'bob:/books/A/native/dashboard',user:'bob'}],snapshots:[{key:'alice:A',user:'alice'},{key:'alice:AB',user:'alice'}],pending:[{key:'alice:delete',user:'alice',path:'/books/A/native/transactions/one'},{key:'alice:keep',user:'alice',path:'/books/AB/native/transactions/one'}],files:[{key:'alice:file',user:'alice',path:'/books/A/native'},{key:'bob:file',user:'bob',path:'/books/A/native'}]}))for(const row of rows)await h.put(name,row);
 const context=await h.scope.beginOfflineRead();await h.scope.clearDeletedBookCache('alice','A');
 assert.equal((await h.all('reads')).some(row=>row.key==='alice:/books/A/native/dashboard'),false);
 assert.deepEqual((await h.all('reads')).find(row=>row.key==='alice:/books').data,[{id:'AB'}]);
 assert.equal((await h.all('reads')).some(row=>row.key==='alice:/books/AB/native/dashboard'),true);assert.equal((await h.all('reads')).some(row=>row.user==='bob'),true);
 assert.deepEqual((await h.all('snapshots')).map(row=>row.key),['alice:AB']);assert.deepEqual((await h.all('pending')).map(row=>row.key),['alice:keep']);assert.deepEqual((await h.all('files')).map(row=>row.key),['bob:file']);
 assert.equal(await h.scope.saveOfflineRead(context,'/books/A/native/dashboard',{old:true}),false);h.db.close();
});
