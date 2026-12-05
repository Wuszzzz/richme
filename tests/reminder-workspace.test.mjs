import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/reminder-workspace.js',import.meta.url),'utf8');
function flow({read=async()=>{},save=async()=>{}}={}){
 let current=true,seq=0;const calls=[],names=['reminderRows','reminderPager','reminderSummary','reminderFilter','reminderRefresh','reminderSelectPage','reminderClear','reminderRead','reminderUnread','reminderExport','reminderPrev','reminderNext'],nodes=Object.fromEntries(names.map(k=>[k,{innerHTML:'',textContent:'',disabled:false}]));
 const fields=Object.fromEntries(['days','state','kind','search','start','end'].map(k=>['reminder_'+k,{value:k==='days'?'7':k==='state'?'unread':''}]));const form={isConnected:true,elements:fields,querySelector:k=>nodes[k.slice(1)],querySelectorAll:()=>[]},modal={open:true,classList:{add(){}},close(){this.open=false}},error={textContent:''};
 const data={rows:[{id:'one',title:'合成提醒',kind:'schedule',object_id:'plan',due_date:'2026-12-06',seen:0}],total:1,active:1,unread:1,etag:'initial'};
 const ctx=vm.createContext({URLSearchParams,crypto:{randomUUID:()=>`req-${++seq}`},state:{book:{id:'A'}},today:()=> '2026-12-05',bookReadContext:()=>({root:'/books/A/native',current:()=>current}),dialog(){},lifeCloseOnly(){},select:()=>'',input:()=>'',opt:()=>'',esc:String,$:key=>key==='#modalForm'?form:key==='#modal'?modal:error,async api(path,method,body){calls.push({path,method,body});if(method==='POST')return save(body);return await read()||structuredClone(data)},notice(){},exportRowsCSV(){}});vm.runInContext(source,ctx);
 return {ctx,calls,nodes,form,modal,error,setCurrent:value=>current=value};
}
test('reminder state is saved once when the response succeeds but reloading fails',async()=>{
 let reads=0;const f=flow({read:async()=>{if(++reads===2)throw Object.assign(Error('read failed'),{status:400})}});await f.ctx.showReminderWorkspace();f.nodes.reminderSelectPage.onclick();await f.nodes.reminderRead.onclick();assert.match(f.nodes.reminderRead.textContent,/重试读取/);assert.equal(f.nodes.reminderRead.disabled,false);await f.nodes.reminderRead.onclick();assert.equal(f.calls.filter(c=>c.method==='POST').length,1);assert.equal(f.nodes.reminderRead.textContent,'标记已读');
});
test('uncertain reminder response retries the same IDs, content stamp and request ID',async()=>{
 let saves=0;const f=flow({save:async()=>{if(++saves===1)throw Error('lost response')}});await f.ctx.showReminderWorkspace();f.nodes.reminderSelectPage.onclick();await f.nodes.reminderRead.onclick();assert.equal(f.nodes.reminderUnread.disabled,true);assert.equal(f.nodes.reminderRead.disabled,false);await f.nodes.reminderRead.onclick();const writes=f.calls.filter(c=>c.method==='POST');assert.equal(writes.length,2);assert.deepEqual(writes[0].body,writes[1].body);
});
test('changed reminder data requires refresh and a late read cannot replace another book or modal',async()=>{
 const f=flow({save:async()=>{throw Object.assign(Error('conflict'),{status:409})}});await f.ctx.showReminderWorkspace();f.nodes.reminderSelectPage.onclick();await f.nodes.reminderRead.onclick();assert.match(f.error.textContent,/刷新/);assert.equal(f.nodes.reminderRead.disabled,true);assert.equal(f.nodes.reminderRefresh.disabled,false);
 for(const mode of ['book','form']){let resolve;const late=flow({read:()=>new Promise(r=>resolve=r)});const task=late.ctx.showReminderWorkspace();if(mode==='book')late.setCurrent(false);else late.form.isConnected=false;resolve({rows:[],total:0});await task;assert.equal(late.nodes.reminderRows.innerHTML,'')}
});
