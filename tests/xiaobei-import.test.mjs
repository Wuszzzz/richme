import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/xiaobei-import.js',import.meta.url),'utf8');
const snapshot={accounts:[{id:'0',name:'默认账户'},{id:'A',name:'支付宝'},{id:'B',name:'另一个账户'}],holdings:[{account_id:'A',code:'000001',name:'基金一',amount:'123.45',earnings:'23.44',quantity:'10.12345678',estimated:true,nav:'1.23456789',nav_date:'2026-01-04'},{account_id:'B',code:'000002',name:'基金二',amount:'45.67',quantity:'20'}],fetched_at:'2026-01-05T00:00:00Z'};
function fixture({storage=new Map(),user='U',book='B',account='F',persistent=false}={}){
 const state={user:{id:user},token:'richme-session',workflowFeatures:{xiaobei_connections:persistent}},calls=[];let current=true,respond=async action=>action==='login'?{token:'xiaobei-secret',union_id:'source-user'}:action==='snapshot'?structuredClone(snapshot):action==='preview'?{etag:'a'.repeat(64),valid:true,imported:1,skipped:0,rows:[{code:'000001'}]}:{applied:true,imported:1,skipped:0,rows:[]};
 const scope=vm.createContext({state,today:()=> '2026-01-05',crypto:{randomUUID:()=> 'unique-id'},sessionStorage:{getItem:key=>storage.get(key)||null,setItem:(key,value)=>storage.set(key,value),removeItem:key=>storage.delete(key)},fetch:async(url,options)=>{const action=url.split('/').at(-1),body=JSON.parse(options.body);calls.push({url,body});const result=await respond(action,body);if(result instanceof Error)throw result;return {ok:!result.error,status:result.status||200,json:async()=>result}}});
 vm.runInContext(source+'\nglobalThis.Session=XiaoBeiImportSession',scope);const context={root:'/books/'+book+'/native',current:()=>current};const session=new scope.Session(context,{AccountID:account,AccountTypeID:10,Currency:'CNY'});
 return {scope,session,storage,calls,state,setRespond:fn=>respond=fn,switchBook:()=>current=false};
}
test('snapshot import stays inside an existing target account and keeps provider credentials out of confirmation storage',async()=>{
 const f=fixture();await f.session.login('13800138000','123456');assert.equal(f.session.source,'A');assert.equal(f.session.rows.length,1);assert.equal(f.session.rows[0].cost,'100.01');assert.equal(f.session.credentials.token,'xiaobei-secret');assert.equal(f.storage.size,0);
 f.session.acknowledged=true;await f.session.review();assert.ok(f.calls.every(c=>c.url.includes('/accounts/F/xiaobei/')));const body=f.calls.at(-1).body;assert.equal(body.rows[0].quantity,'10.12345678');assert.equal(body.source_account_id,'A');assert.equal(body.rows[0].cost,'100.01');assert.equal(body.existing_mode,'skip');assert.equal(body.token,undefined);
 await f.session.save();assert.equal(f.session.committed,true);assert.equal(f.storage.size,0);assert.equal(f.calls.some(c=>c.url.endsWith('/configured-accounts')),false);
});
test('cost conversion uses decimal integers and missing source profit requires explicit cost input',()=>{
 const f=fixture();assert.equal(f.scope.xiaobeiDefaultCost({amount:'0.30',earnings:'0.10'}),'0.20');assert.equal(f.scope.xiaobeiDefaultCost({amount:'123456789012.12',earnings:'-0.01'}),'123456789012.13');assert.equal(f.scope.xiaobeiDefaultCost({amount:'1',earnings:'1.005'}),'-0.01');assert.equal(f.scope.xiaobeiDefaultCost({amount:'12.34'}),'');assert.equal(f.scope.xiaobeiDefaultCost({amount:'12.34'},'amount'),'12.34');
});
test('the source total cost takes priority and is kept distinct from user edits and amount-only mode',()=>{
 const f=fixture();const row={amount:'123.46',earnings:'23.45',source_cost:'100.00',cost:'999.99'};
 assert.equal(f.scope.xiaobeiDefaultCost(row),'100.00');assert.equal(f.scope.xiaobeiDefaultCost(row,'amount'),'123.46');assert.equal(f.scope.xiaobeiDefaultCost({...row,source_cost:'0.00'}),'0.00');assert.equal(f.scope.xiaobeiDefaultCost({...row,source_cost:'bad'}),'100.01');
});
test('changing selection or quantities invalidates review before any import request',async()=>{
 const f=fixture();await f.session.login('13800138000','123456');await f.session.review();f.session.rows[0].quantity='99';await assert.rejects(f.session.save(),/重新|先核对/);assert.equal(f.calls.filter(c=>c.url.endsWith('/import')).length,0);
 f.session.choose('B');assert.equal(f.session.approved,'');assert.equal(f.session.rows[0].code,'000002');assert.equal(f.session.acknowledged,false);
});
test('an uncertain import is retried with the exact approved request after reopening without storing credentials',async()=>{
 const f=fixture();await f.session.login('13800138000','123456');await f.session.review();f.setRespond(async()=>{throw TypeError('response lost')});await assert.rejects(f.session.save());const original=f.calls.at(-1),saved=[...f.storage.values()][0];assert.doesNotMatch(saved,/xiaobei-secret|source-user|"phone"|"code":"123456"/);
 const next=fixture({storage:f.storage});assert.ok(next.session.attempt);assert.equal(next.session.credentials,null);await next.session.save();assert.deepEqual(next.calls[0],original);assert.equal(next.storage.size,0);
 for(const options of [{user:'other'},{book:'other'},{account:'other'}])assert.equal(fixture({storage:new Map([[f.session.storageKey,saved]]),...options}).session.attempt,null);
});
test('expired review requires fresh preview and changing login prevents a late source response',async()=>{
 const f=fixture();await f.session.login('13800138000','123456');await f.session.review();f.setRespond(async()=>({error:'conflict',status:409}));await assert.rejects(f.session.save());assert.equal(f.storage.size,0);assert.equal(f.session.preview,null);
 const g=fixture();let release;g.setRespond(()=>new Promise(resolve=>release=resolve));const login=g.session.login('13800138000','123456');g.switchBook();release({token:'do-not-retain',union_id:'user'});await assert.rejects(login,/已切换/);assert.equal(g.session.credentials,null);
});
test('destroying an import clears source credentials and holding data',async()=>{
 const f=fixture();await f.session.login('13800138000','123456');f.session.destroy();assert.equal(f.session.credentials,null);assert.equal(f.session.snapshot,null);assert.equal(f.session.rows.length,0);await assert.rejects(f.session.load(),/登录/);
});
test('a source parsing failure keeps the successful login available for a snapshot-only retry',async()=>{
 const f=fixture();f.setRespond(async action=>action==='login'?{token:'xiaobei-secret',union_id:'source-user'}:{error:'持仓读取暂不可用',status:422});
 await assert.rejects(f.session.login('13800138000','123456'),/持仓读取/);assert.equal(f.session.credentials.token,'xiaobei-secret');assert.equal(f.session.snapshot,null);assert.equal(f.storage.size,0);
 f.setRespond(async()=>structuredClone(snapshot));await f.session.load();assert.equal(f.session.rows.length,1);assert.equal(f.calls.filter(c=>c.url.endsWith('/login')).length,1);assert.equal(f.calls.filter(c=>c.url.endsWith('/snapshot')).length,2);
});
test('a provider session expiry clears only the temporary provider login and allows a fresh login',async()=>{
 const f=fixture();await f.session.login('13800138000','123456');f.setRespond(async()=>({error:'小贝登录已失效，请重新登录',status:422}));await assert.rejects(f.session.load(),/登录已失效/);assert.equal(f.session.credentials,null);assert.equal(f.session.snapshot,null);assert.equal(f.session.rows.length,0);assert.equal(f.session.selected.size,0);assert.equal(f.session.approved,'');assert.equal(f.state.token,'richme-session');
});
test('reopening a saved connection restores its exact source account without browser provider credentials',async()=>{
 const f=fixture({persistent:true}),connection={id:'saved-link',connected:true,revision:2,source_account_id:'B',source_account_name:'另一个账户',phone_hint:'138****8000'};
 f.setRespond(async action=>action==='connection'?{connection}:action==='snapshot'?{...structuredClone(snapshot),connection}:{applied:true});await f.session.initialize();
 assert.equal(f.session.source,'B');assert.equal(f.session.mode,'adjust');assert.equal(f.session.rows[0].code,'000002');assert.equal(f.session.credentials,null);assert.deepEqual(f.calls.at(-1).body,{connection_id:'saved-link',connection_revision:2});assert.equal(f.storage.size,0);
 f.session.destroy();assert.equal(f.session.connection,null);assert.equal(f.calls.some(c=>c.url.endsWith('/disconnect')),false);
});
test('remembered login persists authorization on the server and binds its selected source before review',async()=>{
 const f=fixture({persistent:true});let connection={id:'new-link',connected:true,revision:1,source_account_id:'',source_account_name:''};
 f.setRespond(async(action,body)=>{if(action==='login')return {connection};if(action==='snapshot')return {...structuredClone(snapshot),connection};if(action==='bind'){connection={...connection,source_account_id:body.source_account_id,source_account_name:body.source_account_name,revision:2};return {connection}}if(action==='preview')return {etag:'a'.repeat(64),valid:true,imported:0,skipped:1,rows:[{code:'000001'}]};return {applied:true,imported:0,skipped:1}});
 await f.session.login('13800138000','123456');assert.equal(f.calls[0].body.remember,true);assert.equal(f.session.credentials,null);assert.equal(f.session.source,'A');await f.session.review();assert.equal(f.calls.at(-2).url.endsWith('/bind'),true);assert.equal(f.calls.at(-1).body.connection_id,'new-link');await f.session.save();assert.equal(f.session.committed,true);assert.equal(f.storage.size,0);
 assert.ok(f.calls.every(c=>!('token'in c.body)&&!('union_id'in c.body)));
});
test('expiry of a saved login returns to provider login while preserving the wallet session',async()=>{
 const f=fixture({persistent:true}),connection={id:'saved',connected:true,revision:1,source_account_id:'A',source_account_name:'支付宝'};
 f.setRespond(async action=>action==='connection'?{connection}:{error:'小倍登录已失效，请重新登录',error_code:'xiaobei_login_expired',connection:{...connection,connected:false,state:'expired'},status:400});await assert.rejects(f.session.initialize(),/登录已失效/);assert.equal(f.session.connection.state,'expired');assert.equal(f.session.snapshot,null);assert.equal(f.state.token,'richme-session');
});
test('a connection changed in another page invalidates old source data and reloads its status',async()=>{
 const f=fixture({persistent:true});f.session.connection={id:'old',revision:1,connected:true};f.session.snapshot=structuredClone(snapshot);f.session.choose('A');
 f.setRespond(async action=>action==='connection'?{connection:{id:'renewed',revision:2,connected:true,source_account_id:'B'}}:{error:'stale',status:409});await assert.rejects(f.session.load(),/其他页面变更/);assert.equal(f.session.snapshot,null);assert.equal(f.session.source,'B');assert.equal(f.session.connection.id,'renewed');assert.equal(f.session.selected.size,0);
});
test('selection totals use only selected funds and preserve decimal money precision',()=>{
 const f=fixture(),rows=[{index:0,code:'000001',name:'基金一',quantity:'1',cost:'0.10',amount:'0.20'},{index:1,code:'000002',name:'基金二',quantity:'2',cost:'-0.20',amount:'0.10',estimated:true},{index:2,code:'000003',name:'未选',quantity:'',cost:'',amount:''}];
 const summary=f.scope.xiaobeiSelectionSummary(rows,new Set([0,1]));assert.equal(summary.count,2);assert.equal(summary.cost,'-0.10');assert.equal(summary.value,'0.30');assert.equal(summary.estimated,1);assert.equal(summary.issues,1);
});
test('incomplete or overprecise costs remain unresolved in the summary instead of being treated as zero',()=>{
 const f=fixture(),rows=[{index:0,quantity:'1',cost:'10.00',amount:'12'},{index:1,quantity:'2',cost:'',amount:''}];
 let summary=f.scope.xiaobeiSelectionSummary(rows,new Set([0,1]));assert.equal(summary.cost,null);assert.equal(summary.value,null);assert.equal(summary.issues,1);
 rows[1].cost='1.001';rows[1].amount='3';summary=f.scope.xiaobeiSelectionSummary(rows,new Set([0,1]));assert.equal(summary.cost,null);assert.equal(summary.value,'15.00');assert.equal(summary.issues,1);
 rows[1].cost='1.00';assert.equal(f.scope.xiaobeiSelectionSummary(rows,new Set([0,1])).cost,'11.00');
});
test('search and review filters retain original row indexes and do not change selection',()=>{
 const f=fixture(),rows=[{index:7,code:'000001',name:'ABC 基金',quantity:'1',cost:'1.00'},{index:12,code:'000002',name:'稳健基金',quantity:'2',cost:'2.00',warning:'需核对来源'},{index:30,code:'000003',name:'另一只基金',quantity:'3',cost:'3.00'}],selected=new Set([7,30]);
 assert.equal(f.scope.xiaobeiFilteredRows(rows,'ＡＢＣ',false)[0].index,7);assert.equal(f.scope.xiaobeiFilteredRows(rows,'000002',true)[0].index,12);assert.equal(f.scope.xiaobeiFilteredRows(rows,'',true,new Map([['000003',{error:'账本变更'}]])).length,2);assert.deepEqual([...selected],[7,30]);
});
test('correcting an estimated quantity removes its estimate acknowledgment without hiding source warnings',()=>{
 const f=fixture(),row={index:0,quantity:'10.12345678',cost:'12.00',amount:'15',estimated:true};
 assert.equal(f.scope.xiaobeiSelectionSummary([row],new Set([0])).estimated,1);row.manualQuantity=true;assert.equal(f.scope.xiaobeiSelectionSummary([row],new Set([0])).estimated,0);assert.equal(f.scope.xiaobeiRowNeedsReview(row),false);row.warning='源成本不一致';assert.equal(f.scope.xiaobeiRowNeedsReview(row),true);
});
test('a missing saved source never silently falls back to importing a different account',async()=>{
 const f=fixture({persistent:true}),connection={id:'saved',connected:true,revision:1,source_account_id:'removed',source_account_name:'旧来源'};
 f.setRespond(async action=>action==='connection'?{connection}:{accounts:[{id:'new-source',name:'其他来源'}],holdings:[],fetched_at:'2026-01-05T00:00:00Z',connection});await f.session.initialize();assert.equal(f.session.missingSource,true);assert.equal(f.session.source,'');assert.equal(f.session.rows.length,0);assert.equal(f.session.selected.size,0);
});

test('a temporary connection can finish an unchanged review without requiring remembered authorization',async()=>{
 const f=fixture();f.setRespond(async action=>action==='login'?{token:'temporary',union_id:'source-user'}:action==='snapshot'?structuredClone(snapshot):action==='preview'?{etag:'a'.repeat(64),valid:true,imported:0,skipped:1,rows:[{code:'000001',action:'unchanged'}]}:{applied:true,imported:0,skipped:1});await f.session.login('13800138000','123456');await f.session.review();const result=await f.session.save();assert.equal(result.imported,0);assert.equal(f.session.committed,true);assert.equal(f.session.connection,null);assert.equal(f.storage.size,0);
});
