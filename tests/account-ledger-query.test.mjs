import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/account-ledger-query.js',import.meta.url),'utf8');
function fixture(){
 const state={user:{id:'U'},book:{id:'B'},accountID:'A',workflowFeatures:{account_ledger_query:true},refs:{Subject:[],Tag:[]}};
 const notices=[],ctx=vm.createContext({state,URLSearchParams,notice:e=>notices.push(e),esc:s=>String(s??'').replaceAll('<','&lt;'),opt:(v,t,selected)=>`<option value="${v}" ${selected?'selected':''}>${t}</option>`,select:(name,label,options)=>`<label>${label}<select name="${name}">${options}</select></label>`});vm.runInContext(source,ctx);
 return {ctx,state,notices};
}
test('account query filters and pages are isolated by user, book and account',()=>{
 const {ctx,state}=fixture(),a=ctx.accountLedgerView();Object.assign(a,{search:'餐饮',status:'0',offset:50,object:'product'});ctx.restoreAccountLedgerView('A');assert.equal(state.accountSearch,'餐饮');assert.equal(state.accountOffset,50);assert.equal(state.accountObjectFilter,'product');
 state.accountOffset=100;assert.equal(ctx.captureAccountLedgerView('A').offset,100);
 for(const [key,value]of [['accountID','C'],['book',{id:'C'}],['user',{id:'V'}]]){const old=state[key];state[key]=value;assert.equal(ctx.accountLedgerView().search,'');state[key]=old}assert.equal(ctx.accountLedgerView(),a);
});
test('old servers receive supported status filtering without silently ignored advanced parameters',()=>{
 const {ctx,state}=fixture(),v=ctx.accountLedgerView();Object.assign(v,{status:'0',type:'27',category:'C',tag:'T',cash_flow:'out',sort:'date:asc,out:desc',etag:'stamp'});
 let p=ctx.ledgerQueryExtraParams(new URLSearchParams(),v);assert.equal(p.get('status'),'0');assert.equal(p.get('sort'),'date:asc,out:desc');assert.equal(p.get('category'),'C');
 state.workflowFeatures={};p=ctx.ledgerQueryExtraParams(new URLSearchParams(),v);assert.deepEqual([...p],[['status','0']]);assert.doesNotMatch(ctx.ledgerQueryControls(v,[]),/多列排序|name="cash_flow"/);
});
test('query version binds pages and full exports to the applied criteria, not page size',()=>{
 const {ctx}=fixture(),v=ctx.accountLedgerView(),first=new URLSearchParams({limit:'50',offset:'0',search:'100%_餐饮',status:'0'});ctx.ledgerQueryVersion(first,v);assert.equal(first.has('etag'),false);assert.equal(ctx.ledgerQueryAccept(v,first,{etag:'version-1'}),true);
 const next=new URLSearchParams(first);next.set('offset','50');ctx.ledgerQueryVersion(next,v);assert.equal(next.get('etag'),'version-1');
 const exportQuery=new URLSearchParams(first);exportQuery.set('offset','0');exportQuery.set('limit','500');ctx.ledgerQueryVersion(exportQuery,v,true);assert.equal(exportQuery.get('etag'),'version-1');
 const changed=new URLSearchParams(first);changed.set('status','1');ctx.ledgerQueryVersion(changed,v);assert.equal(v.etag,'');assert.equal(ctx.ledgerQueryAccept(v,next,{etag:'late-old-version'}),false);assert.equal(v.etag,'');
 changed.set('etag','old-criteria');ctx.ledgerQueryVersion(changed,v);assert.equal(changed.has('etag'),false);
});
test('full export rejects cached partial pages, inconsistent totals and duplicated transaction groups',()=>{
 const {ctx}=fixture();assert.equal(ctx.ledgerQueryExportRows({rows:[],total:0}).length,0);assert.equal(ctx.ledgerQueryExportRows({rows:[{TransID:'T'}],total:1}).length,1);
 for(const value of [{rows:[{TransID:'T'}],total:60},{rows:[{TransID:'T'},{TransID:'T'}],total:2},{rows:[],total:-1},{rows:[],total:'0'}])assert.throws(()=>ctx.ledgerQueryExportRows(value),/完整交易/);
});
test('query filter drafts do not mutate applied criteria and preserve explicit zero status',()=>{
 const {ctx}=fixture(),v=ctx.accountLedgerView(),form=new Map([['status','0'],['type','27'],['category','C'],['tag','T'],['cash_flow','zero']]);
 const next=ctx.ledgerQueryFilterValues(form,v);assert.equal(v.status,'');assert.equal(next.status,'0');assert.equal(next.cash_flow,'zero');
 const html=ctx.ledgerQueryControls({...next,sort:'date:asc,out:desc'},[{id:0,name:'未对账'}]);assert.match(html,/收支分类（含子类）/);assert.match(html,/现金流出 ↓/);assert.match(html,/包含转账/);
});
test('query conflict provides explicit reload, and stale failures cannot replace another page',async()=>{
 const {ctx,notices,state}=fixture(),v=ctx.accountLedgerView(),button={},node={hidden:true,innerHTML:'',querySelector:()=>button};let reloads=0;ctx.$=()=>node;
 ctx.ledgerQueryFailed({status:409},v,()=>reloads++,()=>false);assert.equal(node.hidden,true);ctx.ledgerQueryFailed({status:409},v,()=>reloads++);assert.equal(node.hidden,false);assert.match(node.innerHTML,/刷新查询/);Object.assign(v,{offset:100,etag:'old'});button.onclick();assert.equal(v.offset,0);assert.equal(state.accountOffset,0);assert.equal(v.etag,'');assert.equal(reloads,1);
 ctx.ledgerQueryFailed(Error('offline'),v,()=>{});assert.equal(notices.length,1);
});
test('transaction detail returns to its source query and ignores an obsolete account page',async()=>{
 const {ctx}=fixture();let navigation,closed=0,refreshed=0;ctx.loadTransaction=async(id,nav)=>{assert.equal(id,'T');navigation=nav};ctx.$=()=>({close:()=>closed++});
 await ctx.ledgerDetailFromList('T',()=>refreshed++,()=>true);await navigation.returnTo();assert.equal(closed,1);assert.equal(refreshed,1);
 navigation=null;await ctx.ledgerDetailFromList('T',()=>refreshed++,()=>false);assert.equal(navigation,null);
});
