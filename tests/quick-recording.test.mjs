import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
function fixture(){const data=new Map(),state={user:{id:'U'},book:{id:'B'},refs:{},workflows:[]},ctx=vm.createContext({state,esc:String,categoryCompare:(a,b)=>a.SortID-b.SortID,localStorage:{getItem:key=>data.get(key)||null,setItem:(key,value)=>data.set(key,value)}});for(const file of ['record-menu.js','recording-preferences.js','pickers.js','category-workspace.js','quick-recording.js','subject-emoji.js'])vm.runInContext(source(file),ctx);return {ctx,state,data}}
test('business chooser flattens every leaf and retains actual parent labels without duplicate shortcuts',()=>{
 const {ctx}=fixture(),items=ctx.quickRecordingItems(undefined,[{kind:'fund_convert',name:'基金转换',group:'投资'},{kind:'debt_lend',name:'重复',group:'其他'}]);
 assert.equal(items.find(row=>row.kind==='debt_lend').parent,'债权');assert.equal(items.find(row=>row.kind==='debt_repay').parent,'债务');assert.equal(items.find(row=>row.kind==='bond_buy').parent,'债券');assert.equal(items.find(row=>row.kind==='fund_convert').name,'基金转换');
 assert.equal(items.filter(row=>row.kind==='debt_lend').length,1);assert.equal(items.filter(row=>row.children).length,0);assert.ok(items.some(row=>row.action==='import'));assert.ok(items.some(row=>row.kind==='income'));
});
test('shortcut storage only accepts current catalog entries and stays isolated by user and book',()=>{
 const {ctx,state,data}=fixture();data.set('richme-recording:U:B',JSON.stringify({quickRecording:['kind:debt_lend','invalid','kind:expense','kind:debt_lend','kind:bond_buy']}));
 assert.deepEqual(Array.from(ctx.quickRecordingShortcuts(),row=>row.kind),['debt_lend','bond_buy']);state.book.id='C';assert.equal(ctx.quickRecordingShortcuts().length,0);state.book.id='B';state.user.id='other';assert.equal(ctx.quickRecordingShortcuts().length,0);
});
test('default category choices are visible leaves of one direction, including deep children and orphan leaves',()=>{
 const {ctx}=fixture(),row=(id,parent,extra={})=>({SubjectID:id,SubjectFID:parent,SubjectName:id,SubjectType:2,SortID:1,...extra});
 const rows=[row('root',''),row('child','root'),row('leaf','child'),row('hidden','root',{isHide:1}),row('removed','',{isDeleted:1}),row('income','',{SubjectType:1}),row('system','',{isSystem:1}),row('orphan','missing')];
 assert.deepEqual(Array.from(ctx.quickRecordingCategories('expense',rows),row=>row.SubjectID),['leaf','orphan','system']);assert.deepEqual(Array.from(ctx.quickRecordingCategories('income',rows),row=>row.SubjectID),['income']);
});
test('mobile income and expense leaves follow saved usage across reopening and remain scoped to the account and book',()=>{
 const {ctx,state,data}=fixture(),row=(id,type,order,extra={})=>({SubjectID:id,SubjectName:id,SubjectType:type,SortID:order,...extra});
 state.refs.Subject=[row('parent',2,0),row('food',2,1,{SubjectFID:'parent'}),row('travel',2,2),row('shop',2,3),row('hidden',2,0,{isHide:1}),row('removed',2,0,{isDeleted:1}),row('salary',1,1),row('bonus',1,2)];
 data.set('richme-recording:U:B',JSON.stringify({common:false,usage:{food:1,travel:5,shop:5,bonus:4,hidden:100,removed:100,parent:100}}));
 assert.deepEqual(Array.from(ctx.quickRecordingCategories('expense'),r=>r.SubjectID),['travel','shop','food']);assert.deepEqual(Array.from(ctx.quickRecordingCategories('income'),r=>r.SubjectID),['bonus','salary']);
 ctx.rememberRecordedCategory({kind:'expense',category_id:'food',account_id:'cash'});assert.equal(ctx.recordingPreferenceState().usage.food,2);assert.deepEqual(Array.from(ctx.quickRecordingCategories('expense'),r=>r.SubjectID),['travel','shop','food']);
 state.book.id='other';assert.deepEqual(Array.from(ctx.quickRecordingCategories('expense'),r=>r.SubjectID),['food','travel','shop']);state.book.id='B';state.user.id='another';assert.deepEqual(Array.from(ctx.quickRecordingCategories('income'),r=>r.SubjectID),['salary','bonus']);
});
test('emoji choices update the stored field and enable flag, including disabling and custom input',()=>{
 const {ctx}=fixture(),input={value:'💸',addEventListener(type,fn){this.listener=fn},dispatchEvent(){this.listener()}},enabled={checked:true,addEventListener(type,fn){this.listener=fn}},button={dataset:{subjectEmoji:'🍜'},setAttribute(key,value){this[key]=value}};
 const form={elements:{symbol:input,use_symbol:enabled},querySelectorAll:()=>[button]};ctx.Event=class{};ctx.bindSubjectEmojiPicker(form);button.onclick();assert.equal(input.value,'🍜');assert.equal(enabled.checked,true);assert.equal(button['aria-pressed'],'true');input.value='';input.listener();assert.equal(enabled.checked,false);assert.equal(button['aria-pressed'],'false');
});
test('daily category shortcuts pin the concrete leaf and preserve its parent and emoji',()=>{
 const {ctx,state,data}=fixture();state.refs.Subject=[{SubjectID:'parent',SubjectName:'餐饮',SubjectType:2,SortID:1},{SubjectID:'lunch',SubjectFID:'parent',SubjectName:'午餐',SubjectType:2,SortID:1,SubjectIconSymbol:'🍜',SubjectIconSymbolEnable:1}];
 const rows=ctx.quickRecordingItems();assert.equal(rows.find(row=>row.id==='subject:parent'),undefined);assert.equal(rows.find(row=>row.id==='subject:lunch').parent,'支出项目 · 餐饮');
 data.set('richme-recording:U:B',JSON.stringify({quickRecording:['subject:lunch']}));const shortcut=ctx.quickRecordingShortcuts()[0];assert.equal(shortcut.kind,'expense');assert.equal(shortcut.category_id,'lunch');assert.equal(ctx.quickRecordingIcon(shortcut),'🍜');
});
test('more groups every business leaf once and keeps daily category shortcuts out of the business hierarchy',()=>{
 const {ctx}=fixture(),items=ctx.quickRecordingItems(undefined,[{kind:'fund_convert',name:'基金转换',group:'投资'},{kind:'futures_open',name:'期货开仓',group:'期货'}]);items.push({id:'subject:test',kind:'expense',category_id:'test',parent:'支出项目',name:'测试'});
 const groups=ctx.quickRecordingGroupTree(items),leaves=groups.flatMap(group=>Array.from(group.items));assert.equal(leaves.length,items.length-1);assert.equal(new Set(leaves.map(row=>row.id)).size,leaves.length);
 assert.ok(groups.find(group=>group.name==='债权').items.some(row=>row.kind==='debt_lend'));assert.ok(groups.find(group=>group.name==='债务').items.some(row=>row.kind==='debt_repay'));assert.ok(groups.find(group=>group.name==='基金').items.some(row=>row.kind==='fund_convert'));assert.ok(groups.find(group=>group.name==='债券').items.some(row=>row.kind==='bond_buy'));assert.ok(groups.find(group=>group.name==='期货').items.some(row=>row.kind==='futures_open'));
});
