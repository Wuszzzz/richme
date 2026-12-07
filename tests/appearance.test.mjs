import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/appearance.js',import.meta.url),'utf8');
function fixture(){
 const storage=new Map(),styles={},listeners={},root={dataset:{},style:{setProperty:(name,value)=>styles[name]=value}},media={matches:false,addEventListener:(name,fn)=>listeners.media=fn},meta={},fields={appearance_mode:{value:'light'},appearance_colors:{value:'income-green'},appearance_text:{value:'pingfang'},appearance_numbers:{value:'system'},appearance_icons:{checked:false}},form={elements:fields,querySelectorAll:()=>Object.values(fields)},modal={addEventListener:(name,fn)=>listeners.close=fn,removeEventListener(){},close(){listeners.close?.()}},nodes={'#modal':modal,'#modalForm':form,'#cancelModal':{}},state={user:{id:'U'},token:'session',book:{id:'A'},refs:{Subject:[{SubjectID:'food',SubjectIconSymbolEnable:1,SubjectIconSymbol:'<食>'}]}};
 let save;
 const ctx=vm.createContext({state,sessionStorage:{getItem:()=>null},localStorage:{getItem:key=>storage.get(key)||null,setItem:(key,value)=>storage.set(key,value)},document:{documentElement:root,querySelector:()=>meta},window:{matchMedia:()=>media,addEventListener:(name,fn)=>listeners[name]=fn},$:key=>nodes[key],dialog:(_title,_html,fn)=>save=fn,select:()=>'',input:()=>'',opt:()=>'',subjectIconText:row=>row.SubjectIconSymbol,esc:value=>String(value).replaceAll('<','&lt;').replaceAll('>','&gt;')});vm.runInContext(source,ctx);
 return {ctx,storage,styles,listeners,root,media,fields,modal,state,save:()=>save()};
}
test('appearance is isolated by account, uses system changes only in automatic mode and keeps values bounded',()=>{
 const h=fixture();assert.equal(h.root.dataset.theme,'light');h.storage.set('richme-appearance:U',JSON.stringify({mode:'system',colors:'income-red',textFont:'unsafe;body{}',numberFont:'tabular',icons:true}));h.media.matches=true;h.ctx.applyAppearance();assert.equal(h.root.dataset.theme,'dark');assert.equal(h.root.dataset.amountColors,'income-red');assert.equal(h.root.dataset.transactionIcons,'1');assert.ok(!h.styles['--font-text'].includes('unsafe'));h.media.matches=false;h.listeners.media();assert.equal(h.root.dataset.theme,'light');h.state.book.id='B';assert.equal(h.ctx.appearancePreferences().mode,'system');h.state.user.id='other';h.ctx.applyAppearance();assert.equal(h.root.dataset.theme,'light');assert.equal(h.root.dataset.amountColors,'income-red');
});
test('appearance preview cancels without persisting and save survives opening another book',()=>{
 const h=fixture();h.ctx.showAppearanceSettings();h.fields.appearance_mode.value='dark';h.fields.appearance_mode.onchange();assert.equal(h.root.dataset.theme,'dark');h.modal.close();assert.equal(h.root.dataset.theme,'light');assert.equal(h.storage.size,0);
 h.ctx.showAppearanceSettings();h.fields.appearance_mode.value='dark';h.fields.appearance_numbers.value='tabular';h.save();h.modal.close();assert.equal(h.root.dataset.theme,'dark');h.state.book.id='another';h.ctx.applyAppearance();assert.equal(h.root.dataset.theme,'dark');assert.match(h.styles['--font-numeric'],/monospace/);
});
test('failed local persistence keeps preferences and a login switch cannot save to a different account',()=>{
 const h=fixture();h.ctx.showAppearanceSettings();h.fields.appearance_mode.value='dark';h.fields.appearance_mode.onchange();h.ctx.localStorage.setItem=()=>{throw Error('quota')};assert.throws(h.save,/无法保存/);h.modal.close();assert.equal(h.root.dataset.theme,'light');h.ctx.showAppearanceSettings();h.state.user.id='other';assert.throws(h.save,/登录账号已变化/);
});
test('transaction icons follow explicit category IDs and escape symbols',()=>{
 const h=fixture();assert.equal(h.ctx.transactionSubjectMark({}), '');assert.equal(h.ctx.transactionSubjectMark({SubjectID:'missing'}),'');assert.match(h.ctx.transactionSubjectMark({SubjectID:'food'}),/&lt;食&gt;/);assert.doesNotMatch(h.ctx.transactionSubjectMark({SubjectID:'food'}),/<食>/);
});
test('default income is red and expense green in both themes; an explicit alternative remains available',()=>{
 const h=fixture();assert.equal(h.ctx.appearancePreferences().colors,'income-red');assert.equal(h.ctx.appearanceTransactionColor('income'),'#df7469');assert.equal(h.ctx.appearanceTransactionColor('expense'),'#61bd7c');
 h.storage.set('richme-appearance:U',JSON.stringify({mode:'dark'}));assert.equal(h.ctx.appearanceTransactionColor('income'),'#f29389');assert.equal(h.ctx.appearanceTransactionColor('expense'),'#7bcca2');
 h.storage.set('richme-appearance:U',JSON.stringify({colors:'income-green'}));assert.equal(h.ctx.appearanceTransactionColor('income'),'#61bd7c');assert.equal(h.ctx.appearanceTransactionColor('expense'),'#df7469');
});
