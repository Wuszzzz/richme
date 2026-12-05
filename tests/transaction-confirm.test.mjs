import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/transaction-confirm.js',import.meta.url),'utf8');
function fixture(){
 let current=null,focused='',returned=0;const handlers={},controls={'[data-cancel-delete]':{focus:()=>focused='cancel'},form:{}};
 const dialog={setAttribute(){},querySelector:key=>controls[key],addEventListener:(name,fn)=>handlers[name]=fn,showModal(){},close(){handlers.close?.()},remove(){current=null}},ctx=vm.createContext({document:{activeElement:{isConnected:true,focus:()=>returned++},querySelector:()=>current,createElement:()=>dialog,body:{append:value=>current=value}}});vm.runInContext(source,ctx);return {ctx,controls,handlers,focus:()=>focused,returned:()=>returned};
}
test('transaction delete confirmation defaults to cancel and duplicate opens never confirm deletion',async()=>{
 const h=fixture(),pending=h.ctx.confirmTransactionDeletion();assert.equal(h.focus(),'cancel');assert.equal(await h.ctx.confirmTransactionDeletion(),false);let prevented=false;h.handlers.cancel({preventDefault(){prevented=true}});assert.equal(await pending,false);assert.equal(prevented,true);assert.equal(h.returned(),1);
});
test('transaction delete confirmation resolves true only from its explicit submit action',async()=>{
 const h=fixture(),pending=h.ctx.confirmTransactionDeletion();h.controls.form.onsubmit({preventDefault(){}});assert.equal(await pending,true);assert.equal(h.returned(),1);h.handlers.close();assert.equal(h.returned(),1);
 const again=h.ctx.confirmTransactionDeletion();h.controls['[data-cancel-delete]'].onclick();assert.equal(await again,false);
});
