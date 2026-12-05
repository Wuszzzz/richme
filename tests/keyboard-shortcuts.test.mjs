import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/keyboard-shortcuts.js',import.meta.url),'utf8');
function fixture(){
 const values=new Map(),opened=[],clicked=[],nodes={},body={closest:()=>null};let activeModal=null,selection='';
 const modal={classList:{contains:kind=>kind==='transaction-dialog'}},ctx=vm.createContext({state:{user:{id:'U'},token:'session',book:{id:'A'},module:'accountDetail',accountID:'account-A'},localStorage:{getItem:key=>values.get(key)||null,setItem:(key,value)=>values.set(key,value)},document:{addEventListener(){},querySelector:selector=>selector.includes(':not(#modal)')?null:activeModal},window:{getSelection:()=>selection},$:key=>key==='#modal'?modal:nodes[key],writable:()=>true,openRecordForm:async(_row,options)=>opened.push(options),operationForm:async(_row,options)=>opened.push({menu:true,...options}),notice(){},recordingPopup:null,closeRecordMenu(){ctx.recordingPopup=null}});vm.runInContext(source,ctx);
 function event(key,extra={}){let prevented=0;return {key,target:body,preventDefault(){prevented++;this.defaultPrevented=true},prevented:()=>prevented,...extra}}
 return {ctx,values,opened,clicked,nodes,modal,event,setModal:value=>activeModal=value,setSelection:value=>selection=value};
}
test('custom device shortcuts persist across books and isolate users, while invalid bindings fall back',()=>{
 const h=fixture(),p=h.ctx.shortcutDefaults();p.bindings.daily='shift+e';p.bindings.transfer='';h.values.set('richme-shortcuts:U',JSON.stringify(p));h.ctx.state.book.id='B';assert.equal(h.ctx.shortcutPreferences().bindings.daily,'shift+e');assert.equal(h.ctx.shortcutForKind('transfer'),'');h.ctx.state.user.id='other';assert.equal(h.ctx.shortcutPreferences().bindings.daily,'a');h.ctx.state.user.id='U';p.bindings.split='shift+e';h.values.set('richme-shortcuts:U',JSON.stringify(p));assert.equal(h.ctx.shortcutPreferences().bindings.daily,'a');
 for(const key of ['mod+r','mod+shift+w','mod+a','ctrl+k','escape','shift+shift+a'])assert.throws(()=>h.ctx.normalizeShortcut(key));
});
test('configured recording shortcuts retain account context and ignore typing, IME, repeats and loading',()=>{
 const h=fixture();h.ctx.handleAppShortcut(h.event('d'));assert.equal(h.opened[0].kind,'advance');assert.equal(h.opened[0].account_id,'account-A');h.ctx.handleAppShortcut(h.event('n'));assert.equal(h.opened[1].menu,true);
 for(const extra of [{target:{closest:()=>({})}},{isComposing:true},{keyCode:229},{repeat:true},{defaultPrevented:true},{ctrlKey:true},{getModifierState:()=>true}]){const e=h.event('a',extra);h.ctx.handleAppShortcut(e);assert.equal(e.prevented(),0)}
 for(const flag of ['bookLoading','bookLoadError','recordBusy']){h.ctx.state[flag]=true;const e=h.event('a');h.ctx.handleAppShortcut(e);assert.equal(e.prevented(),0);h.ctx.state[flag]=false}
 h.ctx.writable=()=>false;h.ctx.handleAppShortcut(h.event('a'));assert.equal(h.opened.length,2);
});
test('copy and delete shortcuts require the current transaction detail and preserve text selection',()=>{
 const h=fixture();for(const name of ['copyTransaction','copyTransactionToday','deleteTransaction'])h.nodes['#'+name]={click:()=>h.clicked.push(name)};
 h.ctx.handleAppShortcut(h.event('c',{ctrlKey:true}));assert.equal(h.clicked.length,0);h.setModal(h.modal);
 h.ctx.handleAppShortcut(h.event('c',{metaKey:true}));h.ctx.handleAppShortcut(h.event('c',{ctrlKey:true,shiftKey:true}));h.ctx.handleAppShortcut(h.event('Backspace'));assert.deepEqual(h.clicked,['copyTransaction','copyTransactionToday','deleteTransaction']);
 h.setSelection('selected text');const copy=h.event('c',{ctrlKey:true});h.ctx.handleAppShortcut(copy);assert.equal(copy.prevented(),0);h.setSelection('');h.nodes['#deleteTransaction'].disabled=true;const locked=h.event('Backspace');h.ctx.handleAppShortcut(locked);assert.equal(locked.prevented(),0);
 const p=h.ctx.shortcutDefaults();p.enabled=false;h.values.set('richme-shortcuts:U',JSON.stringify(p));h.ctx.handleAppShortcut(h.event('c',{ctrlKey:true}));assert.equal(h.clicked.length,3);
 h.values.clear();h.ctx.document.querySelector=selector=>selector.includes(':not(#modal)')?{}:h.modal;const nested=h.event('Backspace');h.ctx.handleAppShortcut(nested);assert.equal(nested.prevented(),0);assert.equal(h.clicked.length,3);
});
test('menu shortcuts follow reassignment and closed mappings never fall through to old defaults',()=>{
 const h=fixture(),p=h.ctx.shortcutDefaults();p.bindings.daily='shift+e';p.bindings.transfer='';h.values.set('richme-shortcuts:U',JSON.stringify(p));h.ctx.recordingPopup={};h.ctx.handleAppShortcut(h.event('a'));h.ctx.handleAppShortcut(h.event('z'));assert.equal(h.opened.length,0);assert.equal(h.ctx.shortcutForKind('expense'),'Shift + E');h.ctx.handleAppShortcut(h.event('E',{shiftKey:true}));assert.equal(h.opened[0].kind,'expense');assert.equal(h.ctx.recordingPopup,null);
});
