import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
test('AA form opens and saves newly selected people while retaining its activity draft',async()=>{
 const elements=new Map(),element=id=>{if(!elements.has(id))elements.set(id,{innerHTML:'',isConnected:true,classList:{add(){}},querySelectorAll(){return []},setAttribute(){},dispatchEvent(){}});return elements.get(id)};
 const organizer={value:'',innerHTML:'',setAttribute(){},dispatchEvent(){}},form=element('#modalForm');form.elements={organizer};let save,picker,last;
 const state={book:{id:'qa',currency:'CNY'},refs:{Person:[{PersonID:'one',PersonName:'甲',PersonType:0},{PersonID:'two',PersonName:'乙',PersonType:1}]}};
 const ctx=vm.createContext({state,crypto:{randomUUID:()=> 'synthetic-request'},Event:class{},$:element,writable:()=>true,bookReadContext:()=>({root:'/books/qa/native',current:()=>true}),esc:String,input:()=>'',select:()=>'',opt:()=>'',formDetails:(_title,html)=>html,enhanceRecordPickers(){},dialog(title,html,fn){assert.equal(title,'新建 AA 活动');save=fn},openSearchPicker(config){picker=config},api:async(path,method,body)=>{last={path,method,body}}});
 vm.runInContext(readFileSync(new URL('../web/life-workspace.js',import.meta.url),'utf8'),ctx);vm.runInContext('lifeAAForm()',ctx);
 await assert.rejects(save({get:()=>''}),/请至少选择/);assert.equal(last,undefined);
 element('#aaChoosePeople').onclick();assert.equal(picker.multiple,true);assert.ok(Array.isArray(picker.selected));assert.equal(picker.maxSelected,100);picker.onPick(['one','two']);
 await save({get:key=>({name:'保留活动草稿',organizer:'two',remark:'保留备注'})[key]});assert.equal(last.path,'/books/qa/native/life/aa-events');assert.equal(last.body.fields.AAEventName,'保留活动草稿');assert.equal(last.body.fields.AAEventPersonIDs,'one,two');assert.equal(last.body.fields.AAEventPayPersonID,'two');assert.equal(last.body.fields.AAEventRemark,'保留备注');
});
