import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const code=readFileSync(new URL('../web/navigation-controls.js',import.meta.url),'utf8');
function fixture(){const ctx=vm.createContext({});vm.runInContext(code,ctx);return ctx}
test('a heading cancel control never gets an additional return arrow or return label',()=>{
 const ctx=fixture(),button={tagName:'BUTTON',textContent:'✕',querySelector:()=>null,closest:()=>({}),classList:{add(){throw Error('must not decorate header as return')}}};ctx.enhanceReturnButtons({querySelectorAll:()=>[button]});
});
test('dismiss decoration preserves the close handler and accessible name and is idempotent',()=>{
 const ctx=fixture(),classes=new Set(),attributes={'aria-label':'关闭选择'};let calls=0;const onclick=()=>calls++,button={dataset:{},classList:{contains:name=>classes.has(name),add:(...names)=>names.forEach(name=>classes.add(name))},getAttribute:name=>attributes[name],setAttribute:(name,value)=>attributes[name]=value,onclick};
 const root={querySelectorAll:()=>[button]};ctx.enhanceDialogDismissButtons(root);const first=button.innerHTML;ctx.enhanceDialogDismissButtons(root);assert.equal(button.innerHTML,first);assert.match(first,/<svg/);assert.equal(attributes['aria-label'],'关闭选择');assert.equal(button.onclick,onclick);button.onclick();assert.equal(calls,1);assert.equal(classes.has('return-button'),false);
});
test('a heading back button retains its distinct action and is not turned into a close cross',()=>{
 const ctx=fixture(),button={dataset:{},classList:{contains:name=>name==='dialog-back-button'},innerHTML:'back'};ctx.enhanceDialogDismissButtons({querySelectorAll:()=>[button]});assert.equal(button.innerHTML,'back');
});
