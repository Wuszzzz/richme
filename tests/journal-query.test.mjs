import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const tick=()=>new Promise(setImmediate);
const result=(name='合成',total=60)=>({rows:[{TransID:'T',TransDate:'2026-12-01',TransTime:'08:00:00',TranstypeName:'日常支出',AmountIn:0,AmountOut:2,Remark:name,Status:0,_revision:1,DetailCount:1}],total,etag:name});
function fixture({read=async()=>result(),features={journal_query:true,transaction_report_scope:true}}={}){
 const state={user:{id:'U'},book:{id:'B',currency:'CNY'},start:'',end:'',module:'transactions',workflowFeatures:features,refs:{Subject:[],Tag:[]},transactionTypes:[],accountOffset:75};
 const nodes={},calls=[],exports=[],notices=[],scopes=['','inout','income','expense'].map(value=>({dataset:{ledgerScope:value}})),row={dataset:{journalOpen:'T'}},status={dataset:{journalStatus:'T',revision:'1'},value:'1'};
 const node=id=>nodes[id]||=( {innerHTML:'',textContent:'',disabled:false,isConnected:true,hidden:true,addEventListener(type,fn){this['on'+type]=fn},querySelector:()=>node('refresh')} );
 let enabled=true;const context=()=>{const book=state.book.id,user=state.user.id;return {root:'/books/'+book+'/native',current:()=>enabled&&book===state.book.id&&user===state.user.id}};
 const ctx=vm.createContext({state,URLSearchParams,console,crypto:{randomUUID:()=> 'request'},FormData:class{constructor(form){this.values=form.fields||{}}get(k){return this.values[k]??null}},$:key=>node(key),bookReadContext:context,viewReadContext:context,notice:e=>notices.push(e),esc:v=>String(v??'').replaceAll('<','&lt;'),money:v=>Number(v).toFixed(2),opt:(_v,name)=>name,select:(_key,name,options)=>name+options,accountOptions:()=>'',transactionSubjectMark:()=>'',statusColorValue:()=>'',writable:()=>true,lifeHeader:(a,b,c)=>a+b+c,lifeButton:(id,fn)=>node('#'+id).onclick=fn,tagLinkSelection:rows=>rows.map(r=>({id:r.TransID,revision:r._revision})),enhanceRecordPickers(){},api:async(path,method,body)=>{calls.push({path,method,body});if(path.endsWith('/transaction-statuses'))return [{id:0,name:'未对账'},{id:1,name:'已对账'}];if(method==='PUT')return {};return read(path)},exportRowsCSV:async(rows,columns,file)=>exports.push({rows,columns,file}),document:{querySelectorAll:selector=>selector==='[data-ledger-scope]'?scopes:selector==='[data-journal-open]'?[row]:selector==='[data-journal-status]'?[status]:[]}});
 vm.runInContext(source('account-ledger-query.js'),ctx);vm.runInContext(source('journal.js'),ctx);
 return {ctx,state,nodes,calls,exports,notices,scopes,row,status,node,setCurrent:v=>enabled=v};
}
test('journal query and bulk selections are isolated by account and book',()=>{
 const f=fixture(),v=f.ctx.journalView();Object.assign(v,{search:'餐饮',offset:50});v.selectedTransactions.T={id:'T',revision:1};
 f.state.user.id='V';assert.equal(f.ctx.journalView().search,'');assert.equal(Object.keys(f.ctx.journalView().selectedTransactions).length,0);f.state.user.id='U';assert.equal(f.ctx.journalView(),v);f.state.book.id='C';assert.equal(f.ctx.journalView().offset,0);
});
test('journal preserves sort and zero status through pages and uses complete export with a bound version',async()=>{
 const f=fixture({read:async path=>path.includes('/export')?{...result(),rows:Array.from({length:60},(_,i)=>({...result().rows[0],TransID:String(i)}))}:result()});
 const v=f.ctx.journalView();Object.assign(v,{sort:'date:asc,out:desc',status:'0',scope:'expense'});await f.ctx.renderJournal();await f.node('#journalNext').onclick();
 let q=new URLSearchParams(f.calls.at(-2).path.split('?')[1]);assert.equal(q.get('offset'),'50');assert.equal(q.get('etag'),'合成');assert.equal(q.get('sort'),'date:asc,out:desc');assert.equal(q.get('status'),'0');assert.equal(q.get('scope'),'expense');
 await f.node('#journalExport').onclick();q=new URLSearchParams(f.calls.at(-1).path.split('?')[1]);assert.equal(q.get('offset'),'0');assert.equal(q.get('etag'),'合成');assert.equal(f.exports[0].rows.length,60);assert.ok(f.exports[0].columns.some(c=>c.key==='ConversionStatus'));assert.equal(f.exports[0].file,'RICHME-账单.csv');
});
test('old journal servers retain filters while new sorting and report scope are absent',async()=>{
 const f=fixture({features:{}}),v=f.ctx.journalView();Object.assign(v,{sort:'out:desc',scope:'income',status:'0'});await f.ctx.renderJournal();const q=new URLSearchParams(f.calls[0].path.split('?')[1]);assert.equal(q.get('status'),'0');assert.equal(q.has('sort'),false);assert.equal(q.has('scope'),false);assert.doesNotMatch(f.node('#page').innerHTML,/data-ledger-sort|data-ledger-scope|仅收支按报表/);
});
test('invalid date drafts cannot replace applied filters or selected records',async()=>{
 const f=fixture();await f.ctx.renderJournal();const v=f.ctx.journalView();v.selectedTransactions.T={id:'T'};const count=f.calls.length;
 f.node('#journalFilters').onsubmit({preventDefault(){},target:{fields:{start:'2026-12-31',end:'2026-12-01',search:'不应应用'}}});assert.equal(f.calls.length,count);assert.equal(v.search,'');assert.equal(v.start,'');assert.ok(v.selectedTransactions.T);assert.match(f.notices.at(-1),/结束日期/);
});
test('new scopes reset stale versions, pagination and bulk selections without changing account ledger state',async()=>{
 const f=fixture();await f.ctx.renderJournal();const v=f.ctx.journalView();Object.assign(v,{offset:50,etag:'old'});v.selectedTransactions.T={id:'T'};
 f.scopes[2].onclick();await tick();assert.equal(v.scope,'income');assert.equal(v.offset,0);assert.deepEqual(Object.keys(v.selectedTransactions),[]);assert.equal(f.state.accountOffset,75);assert.equal(new URLSearchParams(f.calls.at(-2).path.split('?')[1]).get('scope'),'income');
});
test('late journal reads and exports cannot replace newer criteria or another login',async()=>{
 const pending=[],f=fixture({read:()=>new Promise(resolve=>pending.push(resolve))});const old=f.ctx.renderJournal();const v=f.ctx.journalView();v.search='new';const newer=f.ctx.renderJournal();pending[1](result('new'));await newer;pending[0](result('old'));await old;assert.match(f.node('#page').innerHTML,/new/);assert.doesNotMatch(f.node('#page').innerHTML,/journal-remark">old/);
 const exporting=f.node('#journalExport').onclick();f.state.user.id='replacement';pending[2]({...result('old-export',1)});await exporting;assert.equal(f.exports.length,0);
});
test('expired exports show journal refresh and clear only journal selection state',async()=>{
 const f=fixture({read:async path=>{if(path.includes('/export'))throw Object.assign(Error('changed'),{status:409});return result()}});await f.ctx.renderJournal();const v=f.ctx.journalView();v.selectedTransactions.T={id:'T'};v.offset=50;
 await f.node('#journalExport').onclick();assert.equal(f.exports.length,0);assert.equal(f.node('#journalQueryNotice').hidden,false);await f.node('refresh').onclick();await tick();assert.equal(v.offset,0);assert.equal(Object.keys(v.selectedTransactions).length,0);assert.equal(f.state.accountOffset,75);
});
test('bulk selection rejects partial cached exports and preserves unknown converted amounts',async()=>{
 const f=fixture({read:async path=>path.includes('/export')?{...result(),rows:result().rows}:result()});await f.ctx.renderJournal();await f.node('#journalSelectFiltered').onclick();assert.equal(Object.keys(f.ctx.journalView().selectedTransactions).length,0);assert.match(f.notices.at(-1).message,/完整交易/);assert.equal(f.ctx.journalAmount(null),'待换算');assert.equal(f.ctx.journalAmount(0),'—');
});

test('journal account filtering includes hidden and closed history while retaining missing selections',()=>{
 const f=fixture();f.state.refs.Account=[{AccountID:'active',AccountName:'现金',AccountTypeID:1,Currency:'CNY'},{AccountID:'closed',AccountName:'旧卡',AccountTypeID:2,Currency:'CNY',isWriteoff:1},{AccountID:'hidden',AccountName:'备用',AccountTypeID:1,Currency:'CNY',isHide:1},{AccountID:'system',AccountName:'系统',AccountTypeID:0,Currency:'CNY'}];
 const options=f.ctx.journalAccountOptions('missing');assert.match(options,/旧卡.*已停用/);assert.match(options,/备用.*隐藏/);assert.match(options,/资料已不可用/);assert.doesNotMatch(options,/系统/);
});

test('journal bulk controls require explicit management mode and leaving clears temporary selections',async()=>{
 const f=fixture();await f.ctx.renderJournal();assert.doesNotMatch(f.node('#page').innerHTML,/data-journal-select=|id="journalSelectFiltered"/);assert.match(f.node('#page').innerHTML,/批量管理/);
 await f.node('#journalManage').onclick();assert.match(f.node('#page').innerHTML,/data-journal-select=/);assert.match(f.node('#page').innerHTML,/id="journalSelectFiltered"/);f.ctx.journalView().selectedTransactions.T={id:'T'};
 await f.node('#journalManage').onclick();assert.equal(Object.keys(f.ctx.journalView().selectedTransactions).length,0);assert.doesNotMatch(f.node('#page').innerHTML,/data-journal-select=/);
});
