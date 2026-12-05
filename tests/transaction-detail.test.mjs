import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/interactions.js',import.meta.url),'utf8');
function fixture({readRows=async table=>table==='Trans'?[{TransID:'T',TransDate:'2025-01-01',Status:0}]:[],readOperation=async()=>({id:'T',kind:'expense',amount:'1',revision:1})}={}){
 let current=true,dialogs=0,form={elements:{}},returns=[];
 const modal={open:true,classList:{add(){}}},close={},nodes={'.modal-buttons':{prepend:button=>returns.push(button)}};
 const ctx=vm.createContext({state:{book:{id:'A'},refs:{},transactionDetailOpening:0},bookReadContext:()=>({root:'/books/A/native',current:()=>current}),getRows:readRows,api:async(path,method)=>path.endsWith('/transaction-statuses')?[{id:0,name:'未对账',editable:1}]:method==='PUT'?{}:readOperation(),native:()=>'/books/A/native',operationNames:{expense:'支出'},dialog(){dialogs++;form={elements:{transaction_status:{value:'0'}}};returns=[]},$:selector=>selector==='#modalForm'?form:selector==='#modal'?modal:selector==='#closeTransaction'?close:nodes[selector]||null,document:{createElement:()=>({})},writable:()=>false,esc:String,select:()=>'',opt:()=>'',money:String,attachTransactionFiles:async()=>{},render:async()=>{},crypto:{randomUUID:()=> 'request'},notice(){}});vm.runInContext(source,ctx);
 return {ctx,modal,close,get form(){return form},get dialogs(){return dialogs},get returns(){return returns},setCurrent:value=>current=value,replaceForm:()=>form={elements:{}}};
}
test('late transaction details cannot reopen after closing, switching books or opening a different form',async()=>{
 for(const change of [f=>f.setCurrent(false),f=>f.replaceForm(),f=>f.modal.open=false]){
  let resolve;const f=fixture({readRows:table=>table==='Trans'?new Promise(r=>resolve=r):Promise.resolve([])});const pending=f.ctx.loadTransaction('T');change(f);resolve([{TransID:'T'}]);await pending;assert.equal(f.dialogs,0);
 }
 let resolve;const f=fixture({readOperation:()=>new Promise(r=>resolve=r)});const pending=f.ctx.loadTransaction('T');await new Promise(setImmediate);f.replaceForm();resolve({kind:'expense'});await pending;assert.equal(f.dialogs,0);
});
test('return navigation remains available after changing a transaction status',async()=>{
 const f=fixture();let count=0;await f.ctx.loadTransaction('T',{returnLabel:'返回搜索结果',returnTo:async()=>count++});assert.equal(f.returns[0].textContent,'返回搜索结果');await f.form.elements.transaction_status.onchange();assert.equal(f.dialogs,2);assert.equal(f.returns[0].textContent,'返回搜索结果');await f.returns[0].onclick();assert.equal(count,1);
});
