import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const src=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const load=(extra={})=>{const ctx=vm.createContext(extra);vm.runInContext(src('balance-sheet.js'),ctx);vm.runInContext(src('item-movement-report.js'),ctx);return ctx};
const row=(id,extra={})=>({line_id:id,TransID:id,TransDate:'2025-02-01',TransTime:'00:00:00',SortID:1,account_id:'A',account_name:'物品账户',SkuID:'S',name:'相机100%_',category_id:'C',category_name:'设备',currency:'CNY',quantity_in:0,quantity_out:1,AmountOut:0,AmountIn:20,remaining_quantity:6,remaining_cost:60,Price:20,Tags:'T1,T2',...extra});
test('stock filtering preserves pre-period running balances, does not mix account quantities or currencies, and treats search literally',()=>{
 const c=load(),data={rows:[row('before',{TransDate:'2025-01-01',quantity_in:10,quantity_out:0,AmountOut:100,AmountIn:0,remaining_quantity:10,remaining_cost:100}),row('sale'),row('usd',{account_id:'B',currency:'USD',AmountIn:8,remaining_quantity:1,remaining_cost:50}),row('other',{name:'USD标签物品',Tags:'["T3"]',category_id:''})]};
 const r=c.filterItemMovements(data,{start:'2025-02-01',end:'2025-02-28',account:'A',item:'S',direction:'out',tag:'T1',search:'１００％＿'});assert.equal(r.rows.length,1);assert.equal(r.rows[0].remaining_quantity,6);assert.equal(r.rows[0].remaining_cost,60);assert.equal(r.groups[0].in,'20.00');assert.equal(r.groups[0].out,'0.00');assert.equal(c.filterItemMovements(data,{tag:'T3'}).rows.length,1);assert.equal(c.filterItemMovements(data,{category:'unclassified'}).rows.length,1);
 const all=c.filterItemMovements(data,{});assert.equal(all.groups.length,2);assert.equal(all.groups.find(g=>g.currency==='USD').in,'8.00');assert.equal(all.groups.find(g=>g.currency==='CNY').out,'100.00');assert.equal(data.rows.length,4);
});
test('complete stock result and exact currency totals exceed 500 rows with deterministic date and monetary sorting',()=>{
 const c=load(),data={rows:Array.from({length:521},(_,i)=>row(String(i),{AmountIn:1.01,Price:i,TransTime:i===0?'12:00:00':'01:00:00'}))};const r=c.filterItemMovements(data,{sort:'price',desc:true});assert.equal(r.rows.length,521);assert.equal(r.groups[0].in,'526.21');assert.equal(r.rows[0].Price,520);assert.equal(r.rows.at(-1).Price,0);assert.equal(c.filterItemMovements(data,{sort:'date',desc:false}).rows.at(-1).line_id,'0');
});
function flow(){
 const state={book:{id:'B'},user:{id:'U'},token:'token',start:'2025-01-01',end:'2025-12-31',refs:{}},nodes={},node=id=>nodes[id]??={innerHTML:'',textContent:'',disabled:false,insertAdjacentHTML(){}},elements={stock_item:{},stock_category:{}},form={isConnected:true,elements,querySelector:node,querySelectorAll:()=>[]},modal={open:true,classList:{add(){}}},requests=[];
 const ctx=load({state,lifeView:()=>({}),dialog(){},input:()=>'',select:()=>'',opt:()=>'',esc:String,groupNumberText:String,money:String,num:String,lifeCloseOnly(){},requestModalClose(){},today:()=>state.end,URLSearchParams,$:key=>key==='#modalForm'?form:key==='#modal'?modal:node(key),api:path=>new Promise(resolve=>requests.push({path,resolve}))});vm.runInContext(src('data-loading.js'),ctx);return {ctx,state,form,modal,nodes,requests};
}
test('stock snapshot reads are scoped and late responses cannot alter another user session, account book, or closed form',async()=>{
 for(const mutate of [f=>f.state.book={id:'other'},f=>f.state.token='changed',f=>f.form.isConnected=false,f=>f.modal.open=false]){const f=flow(),pending=f.ctx.showItemMovementReport({account:'A'});assert.match(f.requests[0].path,/item-movements\?account=A/);mutate(f);f.requests[0].resolve({rows:[row('late')],account:'A'});await pending;assert.equal(f.nodes['#stockContent']?.innerHTML||'','')}
 const f=flow(),pending=f.ctx.showItemMovementReport();f.requests[0].resolve({rows:[row('ok')],account:''});await pending;assert.match(f.nodes['#stockContent'].innerHTML,/相机100%_/);assert.equal(f.nodes['#stockExport'].disabled,false);
});
