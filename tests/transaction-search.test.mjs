import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/transaction-search.js',import.meta.url),'utf8');
const tick=()=>new Promise(setImmediate);
const result=(remark='合成结果',total=21)=>({rows:[{TransID:'T',TransDetailID:'D',TransDate:'2025-01-01',TranstypeName:'餐饮',TransactionName:'支出',AmountInForLocalCurrency:0,AmountOutForLocalCurrency:1,Currency:'CNY',AccountName:'现金',Remark:remark}],total,transactions:total,income:0,expense:total,net:-total,missing_valuations:0,etag:remark});
function fixture({read=async()=>result(),statuses=async()=>[{id:0,name:'未对账'},{id:1,name:'已对账'}]}={}){
 const calls=[],exports=[],nodes={},fields=Object.fromEntries(['search','start','end','account','category','tag','currency','type','status','amount_mode','min','max','sort','direction'].map(key=>[key,{value:key==='sort'?'date':key==='direction'?'desc':'',disabled:false}]));
 const node=id=>nodes[id]??={textContent:'',innerHTML:'',disabled:false};
 const form={isConnected:true,elements:fields,querySelector:key=>node(key.slice(1)),querySelectorAll:key=>key==='input,select,button'?[...Object.values(fields),...Object.values(nodes)]:key==='[data-search-sort]'?[sortButton]:key==='[data-search-open]'?[openButton]:key==='[data-search-open],[data-search-sort]'?[sortButton,openButton]:[]},modal={open:true,classList:{add(){}}},sortButton={dataset:{searchSort:'out'}},openButton={dataset:{searchOpen:'0'}};
 let current=true,activeForm=form,html='';const state={book:{id:'A',currency:'CNY'},refs:{Account:[],Subject:[],Tag:[],Currency:[]}};
 const ctx=vm.createContext({URLSearchParams,state,viewReadContext:()=>({root:'/books/A/native',current:()=>current}),$:key=>key==='#modalForm'?activeForm:key==='#modal'?modal:node(key.slice(1)),dialog(_title,content){html=content},lifeCloseOnly(){},requestModalClose(){},input:()=>'',select:(_key,_name,options)=>options,opt:(_id,name)=>name,esc:value=>String(value??'').replaceAll('<','&lt;'),money:value=>Number(value).toFixed(2),transactionSubjectMark:()=>'',notice(){},api:async(path)=>{calls.push(path);return path.endsWith('/transaction-statuses')?statuses():read(path)},exportRowsCSV:async(rows,columns,filename)=>exports.push({rows,columns,filename})});vm.runInContext(source,ctx);
 return {ctx,state,calls,exports,fields,nodes,form,modal,sortButton,openButton,html:()=>html,setCurrent:value=>current=value,replaceForm:()=>activeForm={}};
}
test('search reads real status definitions and keeps full totals and content stamp across pages and export',async()=>{
 const f=fixture();await f.ctx.showTransactionSearch();assert.match(f.html(),/已对账/);assert.match(f.nodes.transactionSearchSummary.textContent,/流出 21.00/);f.nodes.transactionSearchNext.onclick();await tick();assert.match(f.calls.at(-1),/offset=20/);assert.match(f.calls.at(-1),/etag=/);assert.match(f.nodes.transactionSearchSummary.textContent,/21.00/);
 await f.nodes.transactionSearchExport.onclick();const query=new URLSearchParams(f.calls.at(-1).split('?')[1]);assert.equal(query.get('offset'),'0');assert.equal(query.get('etag'),'合成结果');assert.equal(f.exports.length,1);assert.equal(f.exports[0].filename,'RICHME-搜索明细.csv');assert.ok(f.exports[0].columns.some(c=>c.key==='TransDetailID'));
});
test('amount mode enables input without submitting an incomplete filter; zero and literal search survive sort',async()=>{
 const f=fixture();await f.ctx.showTransactionSearch();const before=f.calls.length;assert.equal(f.fields.min.disabled,true);f.fields.amount_mode.value='equal';f.fields.amount_mode.onchange();assert.equal(f.calls.length,before);assert.equal(f.fields.min.disabled,false);assert.equal(f.fields.max.disabled,true);
 Object.assign(f.fields.min,{value:'0'});f.fields.search.value='100%_餐饮';f.fields.status.value='0';f.nodes.transactionSearchApplyFilters.onclick();await tick();let params=new URLSearchParams(f.calls.at(-1).split('?')[1]);assert.equal(params.get('min'),'0');assert.equal(params.get('search'),'100%_餐饮');assert.equal(params.get('status'),'0');f.sortButton.onclick();await tick();params=new URLSearchParams(f.calls.at(-1).split('?')[1]);assert.equal(params.get('sort'),'out');assert.equal(params.get('etag'),'');assert.equal(params.get('offset'),'0');
 f.fields.start.value='2025-03-01';f.fields.end.value='2025-01-01';const count=f.calls.length;f.nodes.transactionSearchApply.onclick();assert.match(f.nodes.modalError.textContent,/日期/);assert.equal(f.calls.length,count);
});
test('a late result cannot replace newer filters, another book or a new modal',async()=>{
 let resolve;const f=fixture({read:()=>new Promise(r=>resolve=r)});const pending=f.ctx.showTransactionSearch();await tick();const first=resolve;f.fields.search.value='新条件';f.nodes.transactionSearchApply.onclick();const newer=resolve;newer(result('新结果'));await tick();first(result('旧结果'));await pending;assert.match(f.nodes.transactionSearchRows.innerHTML,/新结果/);assert.doesNotMatch(f.nodes.transactionSearchRows.innerHTML,/旧结果/);
 for(const change of [f=>f.setCurrent(false),f=>f.form.isConnected=false,f=>f.modal.open=false]){let done;const late=fixture({read:()=>new Promise(r=>done=r)});const loading=late.ctx.showTransactionSearch();await tick();change(late);done(result('私有资料'));await loading;assert.doesNotMatch(late.nodes.transactionSearchRows.innerHTML,/私有资料/)}
 for(const change of [f=>f.setCurrent(false),f=>f.replaceForm(),f=>f.modal.open=false]){let done;const late=fixture({statuses:()=>new Promise(r=>done=r)});const loading=late.ctx.showTransactionSearch();change(late);done([]);await loading;assert.equal(late.html(),'')}
});
test('stale export produces an explicit refresh action and unknown conversions stay unknown',async()=>{
 const f=fixture({read:async path=>{if(path.includes('/export'))throw Object.assign(Error('changed'),{status:409});return result()}});await f.ctx.showTransactionSearch();await f.nodes.transactionSearchExport.onclick();assert.equal(f.exports.length,0);assert.match(f.nodes.modalError.textContent,/刷新/);assert.equal(f.nodes.transactionSearchRefresh.disabled,false);assert.equal(f.ctx.transactionSearchAmount(null),'待换算');assert.match(f.ctx.transactionSearchSummary({...result(),missing_valuations:1},'CNY'),/已知部分/);
 f.nodes.transactionSearchRefresh.onclick();await tick();assert.equal(new URLSearchParams(f.calls.at(-1).split('?')[1]).get('etag'),'');assert.equal(f.nodes.modalError.textContent,'');
});
