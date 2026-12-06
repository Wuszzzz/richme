import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const load=extra=>{const ctx=vm.createContext(extra||{});vm.runInContext(source('balance-sheet.js'),ctx);return ctx};
const row=(id,type,amount,extra={})=>({account_id:id,name:id,type_id:type,currency:'CNY',balance:amount,balance_local:amount,...extra});
test('balance sheet account-nature and balance-direction classifications reconcile net worth including contra balances',()=>{
 const ctx=load(),data={rows:[row('cash',1,100),row('overdraft',1,-5),row('card',3,-20),row('advance',16,-30),row('overpaid',6,10)]};
 const nature=ctx.buildBalanceSheet(data),direction=ctx.buildBalanceSheet(data,{classification:'balance'});assert.equal(nature.assets,'95.00');assert.equal(nature.liabilities,'40.00');assert.equal(nature.net,'55.00');assert.equal(nature.rows.find(r=>r.account_id==='overpaid').report_amount,'-10.00');assert.equal(direction.assets,'110.00');assert.equal(direction.liabilities,'55.00');assert.equal(direction.net,nature.net);assert.equal(data.rows[1].balance_local,-5);
});
test('unknown valuations stay unknown while filtered complete groups retain exact subtotals and known parts',()=>{
 const ctx=load(),data={rows:[row('cash',1,100),row('fund',10,null,{note:'缺少净值'}),row('card',3,-20)]};
 const all=ctx.buildBalanceSheet(data);assert.equal(all.assets,null);assert.equal(all.liabilities,'20.00');assert.equal(all.net,null);assert.equal(all.knownNet,'80.00');assert.equal(all.missing,1);assert.equal(all.groups.find(g=>g.type_id===10).total,null);
 const debt=ctx.buildBalanceSheet(data,{side:'liabilities'});assert.equal(debt.assets,'0.00');assert.equal(debt.net,'-20.00');assert.equal(debt.missing,0);
 const direction=ctx.buildBalanceSheet(data,{classification:'balance'});assert.equal(direction.rows.find(r=>r.account_id==='fund').side,'unknown');assert.equal(direction.assets,null);assert.equal(direction.liabilities,null);
});
test('totals sum cents exactly past 500 accounts and beyond safe Number integer cents',()=>{
 const ctx=load(),rows=Array.from({length:521},(_,i)=>row(String(i),1,1000000000000.01)),result=ctx.buildBalanceSheet({rows});assert.equal(result.rows.length,521);assert.equal(result.assets,'521000000000005.21');assert.equal(result.net,result.assets);assert.equal(result.groups[0].known,result.assets);assert.equal(ctx.balanceSheetDecimal(-1n),'-0.01');assert.equal(ctx.balanceSheetCents(Infinity),null);
});
test('literal and full-width search, zero rows, type filters and both sorting directions keep complete results',()=>{
 const ctx=load(),data={rows:[row('one',1,2,{name:'100%_钱包',currency:'USD'}),row('two',3,-1),row('zero',1,0),row('unknown',10,null)]};
 assert.equal(ctx.buildBalanceSheet(data).rows.length,3);assert.equal(ctx.buildBalanceSheet(data,{zero:true}).rows.length,4);assert.equal(ctx.buildBalanceSheet(data,{search:'100%_'}).rows[0].account_id,'one');assert.equal(ctx.buildBalanceSheet(data,{search:'ＵＳＤ'}).rows[0].account_id,'one');assert.equal(ctx.buildBalanceSheet(data,{type:'3'}).rows.length,1);
 for(const desc of [false,true]){const result=ctx.buildBalanceSheet(data,{sort:'report_amount',desc});assert.deepEqual(Array.from(result.rows,r=>r.account_id),desc?['one','two','unknown']:['two','one','unknown'])}
});

test('cash distribution groups raw currencies separately and charts known positive balances without overdrafts',()=>{
 const ctx=load(),data={rows:[row('cny',1,100),row('usd',1,50,{currency:'USD'}),row('unknown',8,null,{currency:'USD'}),row('debt',1,-20),row('name-usd',1,0,{name:'USD标签钱包'})]},result=ctx.buildBalanceSheet(data,{classification:'balance',group:'currency'});
 assert.deepEqual(Array.from(ctx.buildBalanceSheet(data,{classification:'balance',currency:'USD',zero:true}).rows,r=>r.account_id),['unknown','usd']);const parts=ctx.cashDistributionSegments(result);assert.equal(parts.length,2);assert.equal(parts[0].name,'CNY');assert.equal(parts[0].percent,'66.67');assert.equal(parts[1].name,'USD');assert.equal(parts[1].percent,'33.33');assert.equal(parts[0].start,0);assert.equal(parts.at(-1).end,100);assert.equal(result.knownAssets,'150.00');assert.equal(result.knownLiabilities,'20.00');assert.equal(result.net,null);assert.equal(ctx.cashDistributionSegments(ctx.buildBalanceSheet({rows:[row('negative',1,-2)]},{classification:'balance'})).length,0);
});
function flow(){
 const state={workflowFeatures:{planned_assets:true},user:{id:'U'},book:{id:'B'},token:'session',end:'2025-01-01',refs:{AccountType:[]}},elements=Object.fromEntries(Object.entries({balance_date:'2025-01-01',balance_classification:'type',balance_side:'all',balance_type:'',balance_sort:'name',balance_direction:'asc',balance_search:'',balance_zero:''}).map(([key,value])=>[key,{value,checked:false}])),nodes={},node=key=>nodes[key]??={textContent:'',innerHTML:'',disabled:false,insertAdjacentHTML(){}},form={isConnected:true,elements,querySelector:node,querySelectorAll:()=>[]},modal={open:true,classList:{add(){}}},requests=[];
 elements.balance_group={value:'currency'};elements.balance_currency={value:''};elements.balance_plans={checked:false};const ctx=load({state,lifeView:()=>({search:''}),today:()=> '2026-12-05',input:()=>'',select:()=>'',opt:()=>'',esc:String,groupNumberText:String,money:String,URLSearchParams,dialog(){},lifeCloseOnly(){},requestModalClose(){},$:key=>key==='#modalForm'?form:key==='#modal'?modal:node(key),api:path=>new Promise(resolve=>requests.push({path,resolve}))});vm.runInContext(source('data-loading.js'),ctx);vm.runInContext(source('planned-assets.js'),ctx);return {ctx,state,form,modal,nodes,requests};
}
test('late balance sheet reads cannot replace another book, session or closed form, and newer date queries win',async()=>{
 for(const mutate of [f=>f.state.book={id:'other'},f=>f.state.token='changed',f=>f.form.isConnected=false,f=>f.modal.open=false]){const f=flow(),pending=f.ctx.showBalanceSheet();mutate(f);f.requests[0].resolve({date:'2025-01-01',currency:'CNY',rows:[row('late',1,1)]});await pending;assert.equal(f.nodes['#balanceSheetContent']?.innerHTML||'','')}
 const f=flow(),first=f.ctx.showBalanceSheet();f.form.elements.balance_date.value='2025-02-01';const second=f.form.elements.balance_date.onchange();f.requests[1].resolve({date:'2025-02-01',currency:'CNY',rows:[row('new',1,5)]});await second;f.requests[0].resolve({date:'2025-01-01',currency:'CNY',rows:[row('old',1,1)]});await first;assert.match(f.nodes['#balanceSheetContent'].innerHTML,/new/);assert.doesNotMatch(f.nodes['#balanceSheetContent'].innerHTML,/>old</);assert.equal(f.nodes['#balanceSheetExport'].disabled,false);
});

test('available cash uses its cash-only snapshot source and a separate report view',async()=>{
 const f=flow(),keys=[];f.ctx.lifeView=key=>{keys.push(key);return {}};const pending=f.ctx.showBalanceSheet({mode:'cash'});assert.match(f.requests[0].path,/\/reports\/cash-balances\?date=2025-01-01/);f.requests[0].resolve({date:'2025-01-01',currency:'CNY',rows:[row('cash',1,100)]});await pending;assert.match(keys[0],/:cash$/);assert.match(f.nodes['#balanceSheetContent'].innerHTML,/正余额资金/);assert.match(f.nodes['#balanceSheetContent'].innerHTML,/已知正余额资金分布/);assert.match(f.nodes['#balanceSheetContent'].innerHTML,/100.00%/);
});

test('plan visibility changes reload the snapshot and a late plan response cannot replace the latest actual-only view',async()=>{
 const f=flow(),initial=f.ctx.showBalanceSheet();f.requests[0].resolve({date:'2025-01-01',currency:'CNY',rows:[row('cash',1,100)]});await initial;
 f.form.elements.balance_plans.checked=true;const withPlans=f.form.elements.balance_plans.onchange();assert.match(f.requests[1].path,/include_plans=1/);assert.equal(f.nodes['#balanceSheetExport'].disabled,true);
 f.form.elements.balance_plans.checked=false;const withoutPlans=f.form.elements.balance_plans.onchange();assert.doesNotMatch(f.requests[2].path,/include_plans/);
 f.requests[2].resolve({date:'2025-01-01',currency:'CNY',rows:[row('cash',1,200)]});await withoutPlans;
 f.requests[1].resolve({date:'2025-01-01',currency:'CNY',rows:[row('old',1,100)],planned:[]});await withPlans;
 assert.equal(f.nodes['#balanceSheetPlans'].innerHTML,'');assert.match(f.nodes['#balanceSheetContent'].innerHTML,/200.00/);assert.equal(f.nodes['#balanceSheetExport'].disabled,false);
});
