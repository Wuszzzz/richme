import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
function context(extra={}){
 const ctx=vm.createContext({state:{book:{currency:'CNY'},dashboard:{daily:[]},start:'2026-01-01',end:'2026-01-03'},esc:String,money:v=>v==null?'wrong zero':String(v),...extra});
 for(const file of ['number-format.js','modern.js','balance-sheet.js','ranking-report.js'])vm.runInContext(source(file),ctx);
 return ctx;
}
test('report totals and formatting preserve unknown amounts while keeping true zero',()=>{
 const c=context();
 assert.equal(c.modernTotals({flows:[{SubjectType:2,Amount:null}]}).expense,null);
 assert.equal(c.modernTotals({flows:[]}).expense,0);
 assert.equal(c.reportMoney(null),'待换算');assert.equal(c.reportMoney(0),'0.00');
 assert.equal(c.reportSum([1,null,2]),null);assert.equal(c.reportDifference(3,null),null);
 assert.equal(c.reportMoney(0.015),'0.015');assert.equal(c.reportSum([0.015,0.015]),0.03);assert.equal(c.reportDivide(null,2),null);
 for(const value of [false,'',Infinity,NaN])assert.equal(c.reportKnown(value),false);
 assert.match(c.reportConversionNote(2),/2 项明细待换算/);
});
test('daily and long-range buckets retain missing conversions rather than treating them as zero',()=>{
 const c=context({dailyValues:()=>({'2026-01-01':{income:0,expense:null},'2026-01-02':{income:1,expense:2}}),dateString:d=>d.toISOString().slice(0,10)});
 assert.equal(c.chartDays()[0].expense,null);
 c.state.end='2027-01-31';assert.equal(c.chartDays()[0].expense,null);assert.equal(c.chartDays()[0].income,1);
});
test('unknown category amounts invalidate parent totals and stay last',()=>{
 const c=context();c.state.categoryKind='expense';c.state.refs={Subject:[{SubjectID:'parent',SubjectType:2,SubjectName:'父分类'}]};c.subjectIconText=()=>'';
 c.state.dashboard.categories=[{SubjectType:2,SubjectID:'a',SubjectFID:'parent',Amount:3,Count:1},{SubjectType:2,SubjectID:'b',SubjectFID:'parent',Amount:null,Count:1},{SubjectType:2,SubjectID:'known',Amount:1,Count:1}];
 const rows=c.categoryData();assert.equal(rows[0].SubjectID,'known');assert.equal(rows[1].Amount,null);assert.equal(rows[1].Count,2);
});
test('ranking preserves unknown groups and suppresses definitive ranks and percentages',()=>{
 const c=context(),data={series:[{key:'unknown',expense:null},{key:'zero',expense:0},{key:'known',expense:5}]};
 for(const sort of ['amount_desc','amount_asc']){
  const r=c.buildRankingReport(data,{subject_type:2,sort});assert.equal(r.rows.at(-1).key,'unknown');assert.equal(r.rows.at(-1).amount,null);assert.equal(r.positive,null);assert.equal(r.parts.length,0);
  assert.ok(r.rows.every(x=>x.rank===null&&x.percent==='—'));assert.equal(r.rows.find(x=>x.key==='zero').amount,'0.00');
 }
 assert.match(c.rankingChartHTML(c.buildRankingReport(data,{subject_type:2}),'CNY'),/待换算/);
});

test('spending chart and budget summary never render incomplete values as confirmed zero',()=>{
 const nodes={},node=id=>nodes[id]??={innerHTML:'',textContent:'',querySelectorAll:()=>[]};
 const c=context({$:node,dailyValues:()=>({'2026-01-01':{income:0,expense:null}}),dateString:d=>d.toISOString().slice(0,10),appearanceTransactionColor:()=> '#000'});
 c.state.chartKind='expense';c.renderSpendingChart();
 assert.match(nodes['#spendingChart'].innerHTML,/待换算/);assert.doesNotMatch(nodes['#spendingChart'].innerHTML,/<svg|NaN/);assert.equal(nodes['#chartAverage'].textContent,'待换算');
 vm.runInContext(source('budget-workspace.js'),c);
 const html=c.budgetSummaryHTML({expense_budget:100,expense_actual:null,income_budget:50,income_actual:0,currency:'CNY'});
 assert.equal((html.match(/待换算/g)||[]).length,2);assert.doesNotMatch(html,/wrong zero|NaN/);assert.match(html,/目标差额/);
 assert.match(c.metric('剩余预算','budget',null,'','green','budgets','待换算'),/待换算/);
});

test('calendar removes duplicate currency joins without losing equal split details or original currency',()=>{
 const c=context({money:(v,c)=>c+' '+v});
 const row={TransID:'T',TransDetailID:'one',AccountName:'美元',Currency:'USD',AmountIn:0,AmountOut:2,TransTime:'10:00:00'};
 const rows=c.calendarLedgerRows([row,{...row,RMBPrice:1.5},{...row,TransDetailID:'two'}]);
 assert.equal(rows.length,2);assert.match(c.calendarLedgerAmount(rows[0]),/USD 2/);assert.doesNotMatch(c.calendarLedgerAmount(rows[0]),/¥|CNY/);
 assert.equal(c.calendarLedgerAmount({...row,AmountIn:1,AmountOut:2}),'<span class="expense-color">−USD 2</span><br><span class="income-color">+USD 1</span>');
 assert.equal(c.calendarLedgerAmount({...row,AmountIn:0,AmountOut:0}),'—');
});
