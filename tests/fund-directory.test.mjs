import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/fund-directory.js',import.meta.url),'utf8');
const tick=()=>new Promise(setImmediate);
const fund={code:'000001',name:'公开合成基金',type:'混合型',type_id:2,initials:'HCJJ',pinyin:'HECHENGJIJIN'};
const listing=(name='公开合成基金')=>({rows:[{...fund,name}],total:521,directory_total:521,types:[{name:'混合型',count:521}],etag:name,available:true,updated_at:'2026-12-05T00:00:00Z',source:'公开源'});
function fixture({read=async()=>listing(),write=async()=>({id:'new',created:true}),preload=async()=>{}}={}){
 const nodes={},calls=[],views={},fields={directory_search:{value:''},directory_type:{value:''},directory_local_type:{value:'2',disabled:false}},button={disabled:false,textContent:''};let current=true;
 const node=id=>nodes[id]??={textContent:'',innerHTML:'',disabled:false};
 const form={isConnected:true,elements:fields,querySelector:key=>key==='.primary'?button:node(key.slice(1)),querySelectorAll:()=>[]},modal={open:true,classList:{add(){}}};
 const ctx=vm.createContext({state:{book:{id:'A'},refs:{Fund:[]}},URLSearchParams,crypto:{randomUUID:()=> 'selection-request'},bookReadContext:()=>({root:'/books/A/native',current:()=>current}),lifeView:key=>views[key]??={search:''},dialog(){},lifeCloseOnly(){},requestModalClose(){},writable:()=>true,$:key=>key==='#modalForm'?form:key==='#modal'?modal:node(key.slice(1)),input:()=>'',select:()=>'',opt:()=>'',esc:String,api:async(path,method,body)=>{calls.push({path,method,body:body&&structuredClone(body)});return method==='POST'?write(path,body):read(path)},preload,render:async()=>{},showProductCatalog:async()=>{},notice(){}});vm.runInContext(source,ctx);
 return {ctx,nodes,calls,views,form,fields,button,modal,setCurrent:value=>current=value};
}
test('directory pagination retains filters and content stamp; existing local codes are presented for review',async()=>{
 const f=fixture();f.ctx.state.refs.Fund=[{FundID:'old',FundCode:'000001',FundTypeID:7}];await f.ctx.showFundDirectory();assert.match(f.nodes.fundDirectoryRows.innerHTML,/查看账本基金/);assert.doesNotMatch(f.nodes.fundDirectoryRows.innerHTML,/选用基金/);f.nodes.fundDirectoryNext.onclick();await tick();const q=new URLSearchParams(f.calls.at(-1).path.split('?')[1]);assert.equal(q.get('offset'),'20');assert.equal(q.get('etag'),'公开合成基金');
 f.fields.directory_search.value='000001';f.nodes.fundDirectoryApply.onclick();await tick();assert.equal(new URLSearchParams(f.calls.at(-1).path.split('?')[1]).get('etag'),'');
});
test('directory response from an old filter, book or modal cannot replace the current list',async()=>{
 let resolve;const f=fixture({read:()=>new Promise(r=>resolve=r)});const pending=f.ctx.showFundDirectory();const original=resolve;f.fields.directory_search.value='新';f.nodes.fundDirectoryApply.onclick();resolve(listing('新结果'));await tick();original(listing('旧结果'));await pending;assert.match(f.nodes.fundDirectoryRows.innerHTML,/新结果/);assert.doesNotMatch(f.nodes.fundDirectoryRows.innerHTML,/旧结果/);
 for(const change of [f=>f.setCurrent(false),f=>f.form.isConnected=false,f=>f.modal.open=false]){let done;const late=fixture({read:()=>new Promise(r=>done=r)});const pending=late.ctx.showFundDirectory();change(late);done(listing('过期结果'));await pending;assert.doesNotMatch(late.nodes.fundDirectoryRows.innerHTML,/过期结果/)}
});
test('an uncertain selection retries the same type, source stamp and request ID',async()=>{
 let saves=0;const f=fixture({write:async()=>{if(++saves===1)throw Error('response lost');return {id:'new',created:false,replayed:true}}});f.ctx.showDirectoryFundSelection(fund,'catalog-stamp');await f.form.onsubmit({preventDefault(){}});assert.equal(f.fields.directory_local_type.disabled,true);f.fields.directory_local_type.value='1';await f.form.onsubmit({preventDefault(){}});assert.equal(f.calls.length,2);assert.deepEqual(f.calls[0].body,f.calls[1].body);assert.equal(f.calls[1].body.type_id,2);
});
test('after a committed directory selection, retry only reloads catalog data',async()=>{
 let reads=0;const f=fixture({preload:async()=>{if(++reads===1)throw Error('refresh failed')}});f.ctx.showDirectoryFundSelection(fund,'stamp');await f.form.onsubmit({preventDefault(){}});assert.equal(f.button.textContent,'重试读取');await f.form.onsubmit({preventDefault(){}});assert.equal(f.calls.length,1);assert.equal(reads,2);
});
