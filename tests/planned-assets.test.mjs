import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const ctx=vm.createContext({esc:value=>String(value).replaceAll('<','&lt;'),groupNumberText:String});
vm.runInContext(source('balance-sheet.js')+'\n'+source('planned-assets.js'),ctx);
const plan=(id,amount,extra={})=>({id,plan_id:id,name:id,account_id:'cash',account_name:'钱包',type_id:1,currency:'CNY',direction:'income',amount,amount_local:amount,remaining:3,next:'2026-12-05',included:true,source:'schedule',...extra});

test('planned totals preserve exact large decimal amounts and leave actual snapshot balances intact',()=>{
 const data={currency:'CNY',rows:[{account_id:'cash',type_id:1,name:'钱包',currency:'CNY',balance:100,balance_local:100}],planned:[plan('income','90071992547409.93'),plan('expense','0.01',{direction:'expense'}),plan('installment','33.34',{direction:'expense',in_actual_debt:true}),plan('paused','1000.00',{included:false,note:'暂停'})]};
 const before=JSON.stringify(data),actual=ctx.buildBalanceSheet(data),result=ctx.buildPlannedAssets(data);
 assert.equal(result.income,'90071992547409.93');assert.equal(result.expense,'0.01');assert.equal(result.net,'90071992547409.92');assert.equal(result.installments,'33.34');assert.equal(result.excluded.length,1);
 assert.equal(actual.net,'100.00');assert.equal(JSON.stringify(data),before);
 assert.equal(ctx.balanceSheetCents('90071992547409.93'),9007199254740993n);
});

test('missing plan exchange rates stay unknown and filters only total the current scope',()=>{
 const data={planned:[plan('salary','10.00'),plan('usd',null,{currency:'USD',account_name:'外币账户',direction:'expense'}),plan('card','20.00',{type_id:3,direction:'expense',in_actual_debt:true})]};
 const all=ctx.buildPlannedAssets(data);assert.equal(all.income,null);assert.equal(all.expense,null);assert.equal(all.net,null);assert.equal(all.missing,1);
 const filtered=ctx.buildPlannedAssets(data,{search:'外币'});assert.equal(filtered.rows.length,1);assert.equal(filtered.net,null);
 assert.equal(ctx.buildPlannedAssets(data,{side:'assets'}).net,'10.00');
 assert.equal(ctx.buildPlannedAssets(data,{type:'3'}).installments,'20.00');
});

test('planned pagination displays twenty rows but exports every filtered commitment and exclusion',()=>{
 const data={date:'2025-01-01',currency:'CNY',planned:Array.from({length:62},(_,i)=>plan('p'+i,'1.00',{included:i<61}))};
 const view={plans:true,planOffset:60};
 const html=ctx.renderPlannedAssets(data,view);
 assert.equal((html.match(/data-planned-detail=/g)||[]).length,1);assert.match(html,/61–61 \/ 61/);
 const exported=ctx.plannedAssetExportRows(data,view);assert.equal(exported.length,62);assert.equal(exported.filter(row=>row.included==='未计入').length,1);
 assert.equal(exported[0].basis,'本次读取时的剩余计划');assert.match(html,/历史日期不还原/);assert.match(html,/未改动上方实际资产/);
 assert.match(ctx.renderPlannedAssets({},view),/尚未返回计划快照/);
});

test('planned amount sorting keeps unknown values last in both directions and escapes names',()=>{
 const data={currency:'CNY',planned:[plan('<img src=x>','2.00'),plan('small','1.00'),plan('unknown',null)]};
 for(const desc of [false,true])assert.deepEqual(Array.from(ctx.buildPlannedAssets(data,{sort:'report_amount',desc}).rows,r=>r.id),desc?['<img src=x>','small','unknown']:['small','<img src=x>','unknown']);
 const html=ctx.renderPlannedAssets(data,{});assert.match(html,/&lt;img src=x>/);assert.doesNotMatch(html,/<img src=x>/);
});

test('excluded unbounded plans show no accumulated value instead of a missing market valuation',()=>{
 const html=ctx.renderPlannedAssets({currency:'CNY',planned:[plan('unbounded',null,{included:false,note:'未限定期数',remaining:0})]},{planExcluded:true});assert.match(html,/不累计/);assert.doesNotMatch(html,/待估值/);
});
