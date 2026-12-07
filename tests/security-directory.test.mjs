import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/security-directory.js',import.meta.url),'utf8');
const row={symbol:'sh560780',code:'560780',name:'半导体设备ETF',exchange:'sh',currency:'CNY',type_id:2,category:'etf'};
function fixture({write=async()=>({created:true}),preload=async()=>{}}={}){
 const fields={sd_market:{value:'1'},sd_exchange:{value:''},sd_category:{value:''}},nodes={},calls=[],views={};const node=id=>nodes[id]??={disabled:false,hidden:false,textContent:'',innerHTML:'',value:'',dataset:{},parentElement:{hidden:false}};
 const form={isConnected:true,elements:fields,querySelector:sel=>sel==='.modal-buttons'?node('buttons'):node(sel.slice(1)),querySelectorAll:()=>[]},modal={open:true,classList:{add(){},remove(){}},addEventListener(){}};let current=true;
 const scope=vm.createContext({state:{book:{name:'合成账本'},refs:{Bond:[],Security:[]}},URLSearchParams,crypto:{randomUUID:()=> 'fixed-request'},setTimeout,clearTimeout,writable:()=>true,bookReadContext:()=>({root:'/books/A/native',current:()=>current}),lifeView:key=>views[key]??={},dialog(){},$:selector=>selector==='#modal'?modal:selector==='#modalForm'?form:node(selector.slice(1)),select:()=>'',opt:()=>'',esc:String,enhanceDialogSelects(){},notice(){},preload,render:async()=>{},showProductCatalog:async()=>{},editCatalogProduct(){},api:async(path,method,body)=>{calls.push({path,method,body:body&&structuredClone(body)});if(method==='POST')return write(path,body);return {rows:[row],total:521,directory_total:21000,updated_at:'2026-12-07T00:00:00Z',etag:'stamp'}}});vm.runInContext(source,scope);return {scope,fields,nodes,calls,form,modal,views,node,setCurrent:value=>current=value};
}
test('opening the security picker reads the market directory immediately and preserves filters across pages',async()=>{
 const f=fixture();await f.scope.showSecurityDirectory();assert.equal(f.calls.length,1);assert.match(f.calls[0].path,/security-directory\?/);assert.match(f.nodes.sdRows.innerHTML,/ETF/);assert.match(f.nodes.sdRows.innerHTML,/560780/);f.nodes.sdNext.onclick();await new Promise(setImmediate);const q=new URLSearchParams(f.calls.at(-1).path.split('?')[1]);assert.equal(q.get('offset'),'20');assert.equal(q.get('etag'),'stamp');assert.equal(q.get('market'),'1');
});
test('existing raw or prefixed codes are reused while deleted products are ignored',()=>{
 const f=fixture();f.scope.state.refs.Bond=[{BondID:'a',BondCode:'560780'},{BondID:'b',BondCode:'SH560780'},{BondID:'d',BondCode:'560780',isDeleted:1}];assert.equal(f.scope.securityDirectoryExisting(row).length,2);f.scope.state.refs.Security=[{AccountID:'US',SecurityTypeID:5},{AccountID:'SZB',SecurityTypeID:3}];assert.equal(f.scope.securityDirectoryDefaultMarket({AccountID:'SZB'}),'3');assert.equal(f.scope.securityDirectoryDefaultMarket({AccountID:'US'}),'');
});
test('an uncertain selection retries the same listing stamp and request ID',async()=>{
 let count=0;const f=fixture({write:async()=>{if(++count===1)throw Error('response lost');return {created:true}}});f.scope.showSecurityDirectorySelection(row,'fixed-stamp');await f.form.onsubmit({preventDefault(){}});await f.form.onsubmit({preventDefault(){}});assert.equal(f.calls.length,2);assert.deepEqual(f.calls[0].body,f.calls[1].body);assert.equal(f.calls[1].body.symbol,'sh560780');assert.equal(f.calls[1].body.etag,'fixed-stamp');
});
test('after saving one security a reload failure only retries reading',async()=>{
 let reads=0;const f=fixture({preload:async()=>{if(++reads===1)throw Error('reload failed')}});f.scope.showSecurityDirectorySelection(row,'stamp');await f.form.onsubmit({preventDefault(){}});assert.equal(f.nodes.sdSelectionSave.textContent,'重试读取');await f.form.onsubmit({preventDefault(){}});assert.equal(f.calls.length,1);assert.equal(reads,2);
});

test('all-market filtering sends an empty market without implying an invalid number',async()=>{
 const f=fixture();await f.scope.showSecurityDirectory();f.fields.sd_market.value='';await f.fields.sd_market.onchange();const q=new URLSearchParams(f.calls.at(-1).path.split('?')[1]);assert.equal(q.get('market'),'');
});
test('obsolete search debounce cannot reopen or mutate another dialog',async()=>{
 const f=fixture();await f.scope.showSecurityDirectory();const oldSearch=f.views['security-directory'].search;f.nodes.sdSearch.value='old search';f.nodes.sdSearch.oninput();f.form.isConnected=false;await new Promise(resolve=>setTimeout(resolve,300));assert.equal(f.calls.length,1);assert.equal(f.views['security-directory'].search,oldSearch);
});
test('legacy cross-exchange ambiguities and HK classifications do not appear as safe matches',()=>{
 const f=fixture();f.scope.state.refs.Bond=[{BondCode:'560780',BondTypeID:1}];assert.equal(f.scope.securityDirectoryExisting({...row,legacy_code_unique:false}).length,0);f.scope.state.refs.Bond=[{BondCode:'560780',BondTypeID:9}];assert.equal(f.scope.securityDirectoryExisting(row).length,0);
});

test('a failed refresh still displays cached securities and preserves the failure message',async()=>{
 const f=fixture({write:async()=>{throw Error('source unavailable')}});await f.scope.showSecurityDirectory();await f.nodes.sdUpdate.onclick();assert.match(f.nodes.modalError.textContent,/source unavailable/);assert.match(f.nodes.modalError.textContent,/目录仍保留/);assert.match(f.nodes.sdRows.innerHTML,/560780/);assert.equal(f.calls.filter(c=>c.method==='POST').length,1);assert.match(f.calls.find(c=>c.method==='POST').path,/refresh$/);
});
