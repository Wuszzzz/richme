import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {setImmediate as tick} from 'node:timers/promises';
const source=file=>readFileSync(new URL('../web/'+file,import.meta.url),'utf8');

test('NAV filters keep every matching history record and distinguish old duplicate rows',()=>{
 const ctx=vm.createContext({});vm.runInContext(source('fund-nav-workspace.js'),ctx);
 const rows=Array.from({length:1203},(_,i)=>({FundPriceID:String(i),ChangeDate:new Date(Date.UTC(2020,0,i+1)).toISOString().slice(0,10),effective:1}));rows.push({...rows[0],FundPriceID:'old',effective:0});
 assert.equal(ctx.fundNAVFiltered(rows,{}).length,1204);assert.equal(ctx.fundNAVFiltered(rows,{effective:true}).length,1203);assert.equal(ctx.fundNAVFiltered(rows,{start:rows[1202].ChangeDate}).length,1);
});

test('a delayed history read cannot reopen a form after switching books or replacing the modal',async()=>{
 for(const mode of ['book','form']){
  let current=true,resolve,opened=0;const form={isConnected:true},modal={open:true};
  const ctx=vm.createContext({state:{},$:key=>key==='#modalForm'?form:modal,bookReadContext:()=>({root:'/books/A/native',current:()=>current}),api:()=>new Promise(r=>resolve=r),dialog:()=>opened++});vm.runInContext(source('fund-nav-workspace.js'),ctx);
  const read=ctx.showFundNAVHistory('F');if(mode==='book')current=false;else form.isConnected=false;resolve({fund:{FundID:'F'},rows:[]});await read;assert.equal(opened,0);
 }
});

test('a late NAV chart response cannot overwrite another book or a replacement modal',async()=>{
 for(const mode of ['book','form']){
  let current=true,resolve,draws=0;const form={isConnected:true,elements:{fund:{value:'F'},start:{value:''},end:{value:''}}},graph={innerHTML:''},nodes={'#modal':{classList:{add(){}}},'#modalForm':form,'#modalForm .modal-buttons':{},'#fundNAVClose':{},'#fundNAVHistory':{},'#fundNAVGraph':graph,'#modalError':{}};
  const ctx=vm.createContext({URLSearchParams,state:{refs:{Fund:[{FundID:'F',FundTypeID:1,FundCode:'000001',FundName:'合成'}]}},$:key=>nodes[key],document:{querySelectorAll:()=>[]},bookReadContext:()=>({root:'/books/A/native',current:()=>current}),api:()=>new Promise(r=>resolve=r),dialog(){},select:()=>'',input:()=>'',opt:()=>'',writable:()=>false,today:()=> '2026-12-05',dateString:d=>d.toISOString().slice(0,10),esc:String});
  vm.runInContext(source('fund-workspace.js'),ctx);ctx.drawFundNAV=()=>draws++;await ctx.showFundNAVChart('F');if(mode==='book')current=false;else form.isConnected=false;graph.innerHTML='another chart';resolve({rows:[{date:'2025-01-01',price:1}]});await tick();assert.equal(draws,0);assert.equal(graph.innerHTML,'another chart');
 }
});

function refreshContext(){
 let current=true;const calls=[],resolves=[],boxes=[{value:'F1',checked:true,disabled:false},{value:'F2',checked:true,disabled:false}],classList={add(){},remove(){}},nodes={},node=id=>nodes[id]||=( {disabled:false,value:'',textContent:'',classList} );
 const form={isConnected:true,boxes,querySelector(selector){if(selector==='.modal-buttons .primary')return node('submit');const match=selector.match(/(?:data-refresh-result|value)="([^"]+)"/);if(selector.startsWith('[name=funds]'))return boxes.find(b=>b.value===match[1]);return node('result:'+match[1])},querySelectorAll(selector){return selector==='[name=funds]'?boxes:[...boxes,node('submit'),node('#cancelModal'),node('#fundRefreshStop'),node('#fundRefreshSearch')]}};
 const context=vm.createContext({state:{refs:{Fund:[{FundID:'F1',FundTypeID:1,FundCode:'000001',FundName:'一'},{FundID:'F2',FundTypeID:1,FundCode:'000002',FundName:'二'}]}},$:id=>id==='#modalForm'?form:node(id),dialog(){},esc:String,CSS:{escape:String},bookReadContext:()=>({root:'/books/A/native',current:()=>current}),requestModalClose(){},FormData:class{getAll(){return boxes.filter(b=>b.checked&&!b.disabled).map(b=>b.value)}},api:path=>{calls.push(path);return new Promise(resolve=>resolves.push(resolve))},async preload(){},async render(){},pickerMatches:()=>true});
 node('#fundRefreshSummary');vm.runInContext(source('fund-workspace.js'),context);context.showFundNAVRefresh([{fund_id:'F1',quantity:1},{fund_id:'F2',quantity:1}]);return {context,form,boxes,nodes,calls,resolves,switchBook(){current=false}};
}

test('stopping NAV refresh preserves the unprocessed selection and can resume it',async()=>{
 const a=refreshContext(),event={preventDefault(){}};const first=a.form.onsubmit(event);assert.equal(a.calls.length,1);a.nodes['#fundRefreshStop'].onclick();a.resolves[0]({records:3,unchanged:3});await first;assert.equal(a.calls.length,1);assert.equal(a.boxes[0].checked,false);assert.equal(a.boxes[1].checked,true);assert.match(a.nodes['#fundRefreshSummary'].textContent,/已停止：已处理 1 \/ 2/);assert.equal(a.context.state.recordBusy,false);
 const second=a.form.onsubmit(event);assert.equal(a.calls.length,2);assert.ok(a.calls[1].includes('/funds/F2/'));a.resolves[1]({records:4,unchanged:4});await second;assert.equal(a.boxes[1].checked,false);assert.equal(a.nodes['#modalClose'].disabled,false);
});

test('switching books during a NAV refresh stops later requests and ignores old UI updates',async()=>{
 const a=refreshContext(),pending=a.form.onsubmit({preventDefault(){}});a.switchBook();a.nodes['#fundRefreshSummary'].textContent='new book';a.resolves[0]({records:3});await pending;assert.equal(a.calls.length,1);assert.ok(a.calls[0].startsWith('/books/A/'));assert.equal(a.nodes['#fundRefreshSummary'].textContent,'new book');
});
