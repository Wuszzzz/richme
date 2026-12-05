import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
test('fund selections and filters stay isolated across users, accounts and imported books with identical IDs',()=>{
 const state={user:{id:'U'},book:{id:'B'}},ctx=vm.createContext({state,today:()=> '2026-12-05'});vm.runInContext(source('fund-workspace.js'),ctx);
 const first=ctx.fundViewState('same');first.selected='F';first.sort='price_date';first.desc=true;first.month='2025-01';
 assert.equal(ctx.fundViewState('other').selected,'');assert.equal(ctx.fundViewState('same'),first);
 state.book.id='copy';assert.equal(ctx.fundViewState('same').selected,'');state.book.id='B';assert.equal(ctx.fundViewState('same').month,'2025-01');state.user.id='V';assert.equal(ctx.fundViewState('same').sort,'fund_code');state.user.id='U';assert.equal(ctx.fundViewState('same').sort,'price_date');
});
test('NAV-date sorting keeps unknown dates last in both directions without mutating the source holdings',()=>{
 const ctx=vm.createContext({esc:String});vm.runInContext(source('fund-workspace.js'),ctx);const rows=[{fund_id:'old',price_date:'2025-01-01'},{fund_id:'none',price_date:null},{fund_id:'new',price_date:'2026-12-01'},{fund_id:'empty',price_date:''}];
 for(const desc of [false,true])assert.deepEqual(Array.from(ctx.sortFundHoldings(rows,{sort:'price_date',desc}),r=>r.fund_id),desc?['new','old','empty','none']:['old','new','empty','none']);assert.equal(rows[0].fund_id,'old');assert.equal(ctx.fundCell(rows[0],'price_date'),'2025-01-01');
});
function editorFlow(){
 const state={book:{id:'A'},module:'accountDetail',accountID:'account',token:'token'},form={isConnected:true},modal={open:false},nodes={'#modalForm':form,'#modal':modal};let resolve,opened;
 const ctx=vm.createContext({state,$:key=>nodes[key],writable:()=>true,today:()=> '2026-12-05',api:()=>new Promise(r=>resolve=r)});vm.runInContext(source('data-loading.js'),ctx);vm.runInContext(source('fund-nav-workspace.js'),ctx);ctx.editFundNAVRecord=(fund,row,options)=>opened={fund,row,options};
 return {ctx,state,form,modal,nodes,resolve:value=>resolve(value),opened:()=>opened};
}
test('holding NAV editing selects the latest effective published date and rejects changed dates',async()=>{
 const f=editorFlow(),row={FundPriceID:'current',ChangeDate:'2026-12-01',effective:1,Price:1.2345};let pending=f.ctx.editFundHoldingNAV({fund_id:'F',price_date:'2026-12-01'});f.resolve({fund:{FundID:'F'},rows:[{ChangeDate:'2027-01-01',effective:1},row,{...row,FundPriceID:'duplicate',effective:0}]});await pending;assert.equal(f.opened().row.FundPriceID,'current');assert.equal(typeof f.opened().options.returnTo,'function');
 const stale=editorFlow();pending=stale.ctx.editFundHoldingNAV({fund_id:'F',price_date:'2026-12-01'});stale.resolve({fund:{FundID:'F'},rows:[{ChangeDate:'2026-12-02',effective:1},row]});await assert.rejects(pending,/净值记录已变化/);assert.equal(stale.opened(),undefined);
 const fresh=editorFlow();pending=fresh.ctx.editFundHoldingNAV({fund_id:'F',price_date:null});fresh.resolve({fund:{FundID:'F'},rows:[]});await pending;assert.equal(fresh.opened().row,undefined);
});
test('a late holding NAV read cannot open after book, account, modal or session changes',async()=>{
 for(const mutate of [f=>f.state.book={id:'B'},f=>f.state.accountID='different',f=>f.nodes['#modalForm']={isConnected:true},f=>f.modal.open=true,f=>f.state.token='new']){const f=editorFlow(),pending=f.ctx.editFundHoldingNAV({fund_id:'F',price_date:null});mutate(f);f.resolve({fund:{FundID:'F'},rows:[]});await pending;assert.equal(f.opened(),undefined)}
});
