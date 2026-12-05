import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
function fixture(){
 let child=null,closes=0,focus='';const events={},controls={'#formDiscardExplanation':{},'[data-keep-editing]':{focus(){focus='keep'}},form:{}};
 const form={isConnected:true,values:{amount:'12.34',remark:'未保存的草稿'}},modal={open:true,close(){closes++;this.open=false}};
 const state={user:{id:'alice'},book:{id:'A'},token:'session',recordBusy:false};
 const document={activeElement:{isConnected:true,focus(){focus='original'}},addEventListener(){},querySelector:selector=>selector==='dialog[open]:not(#modal)'?child:selector==='#formDiscardConfirmation'?child:null,createElement:()=>({setAttribute(){},querySelector:key=>controls[key],addEventListener:(key,fn)=>events[key]=fn,close(){events.close?.()},remove(){child=null},showModal(){}}),body:{append:value=>child=value}};
 const nodes={'#modal':modal,'#modalForm':form},notices=[];const ctx=vm.createContext({state,document,$:key=>nodes[key],recordingPopup:null,notice:error=>notices.push(error)});
 vm.runInContext(source('transaction-confirm.js'),ctx);vm.runInContext(source('recording.js'),ctx);state.recordCloseGuard=()=>ctx.confirmDiscardChanges('还有未保存的草稿。');
 return {ctx,state,form,modal,nodes,events,controls,notices,closes:()=>closes,child:()=>child,focus:()=>focus};
}
test('discard confirmation retains a draft by default, Escape, and the continue-editing button',async()=>{
 for(const action of ['escape','keep']){
  const f=fixture(),pending=f.ctx.requestModalClose();assert.equal(f.focus(),'keep');assert.equal(f.closes(),0);assert.match(f.controls['#formDiscardExplanation'].textContent,/未保存/);
  if(action==='escape'){let prevented=false;f.events.cancel({preventDefault(){prevented=true}});assert.equal(prevented,true)}else f.controls['[data-keep-editing]'].onclick();
  await pending;assert.equal(f.modal.open,true);assert.equal(f.child(),null);assert.equal(f.focus(),'original');assert.equal(f.form.values.amount,'12.34');assert.equal(f.form.values.remark,'未保存的草稿');
 }
});
test('discard requires one explicit confirmation and repeated close requests cannot consume it twice',async()=>{
 const f=fixture(),pending=f.ctx.requestModalClose(),child=f.child();await f.ctx.requestModalClose();assert.equal(f.child(),child);assert.equal(f.closes(),0);f.controls.form.onsubmit({preventDefault(){}});await pending;assert.equal(f.closes(),1);assert.equal(f.state.recordCloseGuard,null);
});
test('a late discard response cannot close a new form, another book or session, or a saving form',async()=>{
 for(const mutation of [f=>f.state.book={id:'B'},f=>f.state.user={id:'bob'},f=>f.state.token='new',f=>f.nodes['#modalForm']={isConnected:true},f=>f.form.isConnected=false,f=>f.state.recordBusy=true,f=>f.state.recordCloseGuard=()=>true]){
  const f=fixture(),pending=f.ctx.requestModalClose();mutation(f);f.controls.form.onsubmit({preventDefault(){}});await pending;assert.equal(f.closes(),0);assert.equal(f.modal.open,true);
 }
});
test('busy forms and other nested dialogs block close; synchronous and asynchronous clean guards remain supported',async()=>{
 const f=fixture();f.state.recordBusy=true;await f.ctx.requestModalClose();assert.equal(f.child(),null);f.state.recordBusy=false;
 let allow;f.state.recordCloseGuard=()=>new Promise(resolve=>allow=resolve);const pending=f.ctx.allowModalNavigation();assert.equal(await f.ctx.allowModalNavigation(),false);allow(false);assert.equal(await pending,false);
 f.state.recordCloseGuard=()=>true;assert.equal(await f.ctx.allowModalNavigation(),true);f.state.recordCloseGuard=async()=>true;assert.equal(await f.ctx.allowModalNavigation(),true);
 f.state.recordCloseGuard=()=>{throw Error('guard failed')};assert.equal(await f.ctx.allowModalNavigation(),false);assert.equal(f.notices.length,1);
});
