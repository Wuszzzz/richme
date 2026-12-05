import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const src=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const load=(extra={})=>{const ctx=vm.createContext(extra);vm.runInContext(src('balance-sheet.js'),ctx);vm.runInContext(src('ranking-report.js'),ctx);return ctx};
const group=(key,income,expense=income)=>({key,name:key,count:1,income,expense});
test('ranking orders every group by the selected direction, keeps ties stable, and excludes negative refunds from chart percentages',()=>{
 const c=load(),data={series:[group('A',500,1),group('B',1,3),group('C',2,-1),group('D',3,0),group('E',4,3)]};
 const r=c.buildRankingReport(data,{subject_type:2});assert.deepEqual(Array.from(r.rows,x=>x.key),['B','E','A','D','C']);assert.equal(r.positive,'7.00');assert.equal(r.negative,1);assert.equal(r.rows.at(-1).percent,'—');assert.equal(r.parts.length,3);assert.equal(r.parts.at(-1).end,100);assert.deepEqual(Array.from(c.buildRankingReport(data,{subject_type:1}).rows,x=>x.key),['A','E','D','C','B']);
 assert.deepEqual(Array.from(c.buildRankingReport(data,{subject_type:2,sort:'amount_asc'}).rows,x=>x.key),['C','D','A','E','B']);assert.deepEqual(Array.from(c.buildRankingReport(data,{subject_type:2,sort:'name'}).rows,x=>x.key),['A','B','C','D','E']);assert.equal(data.series[0].key,'A');
});
test('ranking spans more than 500 groups and the donut bounds its size while preserving every cent',()=>{
 const c=load(),data={series:Array.from({length:521},(_,i)=>group(String(i).padStart(3,'0'),0,1000000000000.01))};const r=c.buildRankingReport(data,{subject_type:2});assert.equal(r.rows.length,521);assert.equal(r.positive,'521000000000005.21');assert.equal(r.parts.length,9);assert.equal(r.parts.at(-1).name,'其他 513 组');assert.equal(r.parts.at(-1).amount,'513000000000005.13');assert.equal(r.parts.at(-1).end,100);assert.equal(new Set(r.rows.map(x=>x.rank)).size,521);assert.equal(c.buildRankingReport({series:[group('negative',0,-1)]},{subject_type:2}).parts.length,0);
});
function flow(){
 const state={user:{id:'U'},book:{id:'B'},token:'token',start:'2025-01-01',end:'2025-01-31',refs:{}},nodes={},node=id=>nodes[id]??={innerHTML:'',textContent:'',disabled:false,dataset:{},insertAdjacentHTML(){}},elements={ranking_start:{value:state.start},ranking_end:{value:state.end},ranking_group:{value:'top_category'},ranking_sort:{value:'amount_desc'}};
 const form={isConnected:true,elements,querySelector:node,querySelectorAll:()=>[]},modal={open:true,classList:{add(){}}},requests=[];
 const ctx=load({state,lifeView:()=>({}),input:()=>'',select:()=>'',opt:()=>'',analysisSelectionHTML:()=>'',esc:String,groupNumberText:String,money:String,dialog(){},lifeCloseOnly(){},requestModalClose(){},today:()=>state.end,$:key=>key==='#modalForm'?form:key==='#modal'?modal:node(key),api:(path,method,body)=>new Promise(resolve=>requests.push({path,method,body,resolve}))});vm.runInContext(src('data-loading.js'),ctx);return {ctx,state,form,modal,nodes,requests};
}
test('ranking snapshots suppress transaction rows, retain direction, and ignore late reads from closed forms, sessions or other books',async()=>{
 for(const mutate of [f=>f.state.book={id:'other'},f=>f.state.token='changed',f=>f.form.isConnected=false,f=>f.modal.open=false]){const f=flow(),pending=f.ctx.showRankingReport({subject_type:1});assert.equal(f.requests[0].body.summary_only,true);assert.equal(f.requests[0].body.export,true);assert.equal(f.requests[0].body.subject_type,1);mutate(f);f.requests[0].resolve({series:[group('late',1)],count:1,currency:'CNY',income:1,expense:0,etag:'stamp'});await pending;assert.equal(f.nodes['#rankingContent']?.innerHTML||'','')}
 const f=flow(),pending=f.ctx.showRankingReport({subject_type:2});f.requests[0].resolve({series:[group('expense',0,3)],count:1,currency:'CNY',expense:3,income:0,etag:'stamp'});await pending;assert.match(f.nodes['#rankingContent'].innerHTML,/expense/);assert.equal(f.nodes['#rankingExport'].disabled,false);assert.equal(f.nodes['#rankingExportDetails'].disabled,true);
});
