import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/attachment-workspace.js',import.meta.url),'utf8');
function fixture(){
 const requests=[],nodes={},fields=Object.fromEntries(['search','start','end','availability','media','sort'].map(k=>['attachment_'+k,{value:k==='sort'?'date_desc':''}]));
 const node=id=>nodes[id]??={textContent:'',innerHTML:'',disabled:false};
 const form={isConnected:true,elements:fields,querySelector:key=>node(key.slice(1)),querySelectorAll:()=>[]},modal={open:true,classList:{add(){}}};let current=true;
 const ctx=vm.createContext({state:{book:{id:'A'},token:'session'},URLSearchParams,bookReadContext:()=>({root:'/books/A/native',current:()=>current}),$:key=>key==='#modalForm'?form:key==='#modal'?modal:node(key.slice(1)),dialog(){},lifeCloseOnly(){},input:()=>'',select:()=>'',opt:()=>'',esc:String,api:path=>new Promise((resolve,reject)=>requests.push({path,resolve,reject}))});vm.runInContext(source,ctx);
 return {ctx,requests,nodes,fields,form,modal,setCurrent:value=>current=value};
}
const result=(name,total=1)=>({rows:[{id:name,name,source_id:'T',source_type:0,transaction_alive:true,date:'2025-01-01',type:'支出',remark:'',available:true,size:7,mime:'text/plain'}],total,available:total,missing:0,bytes:7*total,etag:name});
test('attachment response cannot populate a closed or different book modal',async()=>{
 for(const action of [a=>a.setCurrent(false),a=>a.form.isConnected=false,a=>a.modal.open=false]){const a=fixture(),pending=a.ctx.showAttachmentWorkspace();action(a);a.requests[0].resolve(result('private'));await pending;assert.equal(a.nodes.attachmentWorkspaceRows,undefined)}
 const a=fixture(),pending=a.ctx.showAttachmentWorkspace();a.form.isConnected=false;a.requests[0].reject(Error('offline'));await pending;assert.equal(a.nodes.modalError,undefined);
});
test('new attachment filters supersede old responses while preserving full download scope',async()=>{
 const a=fixture(),first=a.ctx.showAttachmentWorkspace();a.fields.attachment_search.value='收据%_';a.nodes.attachmentFilter.onclick();assert.equal(a.requests.length,2);assert.match(a.requests[1].path,/search=/);
 a.requests[1].resolve(result('new'));await new Promise(setImmediate);a.requests[0].resolve(result('old'));await first;assert.match(a.nodes.attachmentWorkspaceRows.innerHTML,/new/);assert.doesNotMatch(a.nodes.attachmentWorkspaceRows.innerHTML,/old/);
 a.ctx.state.attachmentView.offset=500;const query=new URLSearchParams(String(a.ctx.attachmentWorkspaceQuery(a.ctx.state.attachmentView,'new')));assert.equal(query.get('offset'),'0');assert.equal(query.get('search'),'收据%_');assert.equal(query.get('etag'),'new');
});
test('attachment center keeps missing files and removed source information visible',()=>{
 const a=fixture();assert.equal(a.ctx.attachmentSourceLabel({source_type:0,transaction_alive:false}),'原账目已删除或未迁入');assert.equal(a.ctx.attachmentSourceLabel({source_type:1,transaction_alive:false}),'其他资料附件');assert.equal(a.ctx.attachmentSourceLabel({transaction_alive:true,date:'2025-01-01',type:'支出',remark:'收据'}),'2025-01-01 · 支出 · 收据');
});
