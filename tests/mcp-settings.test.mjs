import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/mcp-settings.js',import.meta.url),'utf8');

function fixture(post=async()=>({api_key:'richme_synthetic_one_time',name:'助手',scope:'read_write',expires_at:'2026-12-31'})){
 const requests=[],dialogs=[],events={},nodes={};let form;
 const node=()=>({textContent:'',innerHTML:'',disabled:false,remove(){this.removed=true},select(){this.selected=true}});
 const modal={open:true,close(){this.open=false;events.close?.()},addEventListener(name,fn){events[name]=fn}};
 const context=vm.createContext({state:{user:{id:'user'},token:'session-only'},location:{origin:'http://127.0.0.1:18773'},Date,
  fetch:async(path,options)=>{requests.push({path,...options});const value=options.method==='POST'?await post():{keys:[]};return {ok:true,json:async()=>value}},
  FormData:class{get(key){return {name:'助手',scope:'read_write',days:'30'}[key]}},
  navigator:{clipboard:{async writeText(value){nodes.clipboard=value}}},notice(){},esc:String,input(){return ''},select(){return ''},opt(){return ''},
  dialog(title,html){if(form)form.isConnected=false;form={isConnected:true,querySelector:()=>nodes.primary,querySelectorAll:()=>[]};nodes.primary=node();for(const key of ['#modalForm .modal-buttons','#mcpKeyDone','#copyMCPKey','#mcpCopyState','#mcpOneTimeKey','#modalError'])nodes[key]=node();modal.open=true;dialogs.push({title,html})},
  $:key=>key==='#modal'?modal:key==='#modalForm'?form:nodes[key],
  localStorage:{setItem(){throw Error('MCP API key must not be persisted in localStorage')}},sessionStorage:{setItem(){throw Error('MCP API key must not be persisted in sessionStorage')}}
 });vm.runInContext(source,context);
 return {context,requests,dialogs,modal,nodes,get form(){return form},get events(){return events}};
}
test('MCP connection uses online no-store requests and keeps create submit idempotent while pending',async()=>{
 let resolve;const f=fixture(()=>new Promise(r=>resolve=r));await f.context.showMCPSettings();const form=f.form,button=f.nodes.primary,event={preventDefault(){},submitter:button};
 const saving=form.onsubmit(event);await form.onsubmit(event);assert.equal(f.requests.filter(r=>r.method==='POST').length,1);
 resolve({api_key:'richme_synthetic_one_time',name:'助手',scope:'read_write',expires_at:'2026-12-31'});await saving;
 assert.equal(f.dialogs.length,2);assert.equal(f.dialogs[1].title,'保存 API Key');assert.match(f.dialogs[1].html,/richme_synthetic_one_time/);
 for(const request of f.requests){assert.equal(request.cache,'no-store');assert.equal(request.headers.Authorization,'Bearer session-only')}
 assert.equal(f.requests.length,2);assert.equal(JSON.parse(f.requests[1].body).days,30);
});
test('a closed dialog or changed account cannot show a late credential response',async()=>{
 for(const mode of ['closed','account','replaced']){
  let resolve;const f=fixture(()=>new Promise(r=>resolve=r));await f.context.showMCPSettings();const task=f.form.onsubmit({preventDefault(){},submitter:f.nodes.primary});
  if(mode==='closed')f.modal.open=false;else if(mode==='account')f.context.state.user.id='different';else f.form.isConnected=false;
  resolve({api_key:'richme_late',name:'late',scope:'read',expires_at:'2026-12-31'});await task;assert.equal(f.dialogs.length,1,mode);
 }
});
test('one-time MCP API key is cleared from the visible field and closure on close',async()=>{
 const f=fixture(),result={api_key:'richme_disposable',name:'助手',scope:'read',expires_at:'2026-12-31'};
 f.context.showMCPOneTimeKey(result,'http://127.0.0.1:18773/mcp');await f.nodes['#copyMCPKey'].onclick();assert.equal(f.nodes.clipboard,'richme_disposable');
 f.nodes['#mcpKeyDone'].onclick();assert.equal(result.api_key,'');assert.equal(f.nodes['#mcpOneTimeKey'].removed,true);
});
