import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/futures-trade.js',import.meta.url),'utf8');
const scope=extra=>{const ctx=vm.createContext(extra||{});vm.runInContext(source,ctx);return ctx};
const fixed={ProductFuturesID:'A',ProductFuturesQuantity:10,ProductFuturesMargin:.08,ProductFuturesFee:1.5,ProductFuturesFeeTypeID:0,_revision:1};
const index={ProductFuturesID:'B',ProductFuturesCode:'IF',ProductFuturesName:'合成期指',ProductFuturesQuantity:300,ProductFuturesMargin:.1,ProductFuturesFee:.23,ProductFuturesFeeTypeID:1,_revision:2};
test('futures trade estimates use the declared multiplier and fee units with one rounding to cents',()=>{
 const ctx=scope();const a=ctx.futuresTradeEstimate(fixed,'2','100','0.08');assert.equal(a.fee,'3.00');assert.equal(a.notional,'2000.00');assert.equal(a.margin,'160.00');const b=ctx.futuresTradeEstimate(index,'2','101','0.1');assert.equal(b.fee,'1.39');assert.equal(b.notional,'60600.00');assert.equal(b.margin,'6060.00');assert.equal(ctx.futuresTradeEstimate({...fixed,ProductFuturesFee:.005},'3','1').fee,'0.02');const boundary=ctx.futuresTradeEstimate({...fixed,ProductFuturesQuantity:1},'1','1.005','0.5');assert.equal(boundary.notional,'1.01');assert.equal(boundary.margin,'0.51');
 for(const [q,p,m]of [['1.1','100','.1'],['0','1','0'],['1','-1','0'],['1','100','1.01']])assert.throws(()=>ctx.futuresTradeEstimate(fixed,q,p,m));assert.throws(()=>ctx.futuresTradeEstimate({...fixed,ProductFuturesFeeTypeID:9},'1','1'),/手工核对/);
});
function formFixture(values={}){
 const events={},field=(key,value)=>({value,addEventListener:(event,fn)=>events[key+':'+event]=fn,setCustomValidity(value){this.validation=value}}),fields={kind:{value:'futures_open'},object_id:field('object_id','A'),quantity:field('quantity','2'),price:field('price','100'),fee:field('fee',values.fee||'7.00'),margin:field('margin',values.margin||''),product_revision:{value:''}},preview={textContent:''},calculate={},defaults={},form={elements:fields,querySelector:key=>({'#futuresTradePreview':preview,'#futuresFeeCalculate':calculate,'#futuresApplyMargin':defaults})[key]};
 if(values.percentage)fields.margin_percent=field('margin_percent',values.margin?String(Number(values.margin)*100):'');
 const ctx=scope({state:{refs:{ProductFutures:[fixed,index]}}});ctx.bindFuturesTrade(form,values);return {ctx,fields,events,preview,calculate,defaults};
}
test('new trades use product defaults while manual margins and saved historical fees survive',()=>{
 const f=formFixture();assert.equal(f.fields.margin.value,'0.08');assert.equal(f.fields.fee.value,'7.00');assert.equal(f.fields.product_revision.value,'1');f.calculate.onclick();assert.equal(f.fields.fee.value,'3.00');f.fields.price.value='110';f.events['price:input']();assert.match(f.fields.fee.validation,/重新计算/);f.fields.fee.value='2.99';f.events['fee:input']();assert.equal(f.fields.fee.validation,'');f.fields.margin.value='0.17';f.events['margin:input']();f.fields.object_id.value='B';f.events['object_id:change']();assert.equal(f.fields.margin.value,'0.17');assert.equal(f.fields.fee.value,'2.99');f.defaults.onclick();assert.equal(f.fields.margin.value,'0.1');assert.equal(f.fields.product_revision.value,'2');
 const old=formFixture({id:'old',margin:'0.2',fee:'3.45'});assert.equal(old.fields.margin.value,'0.2');assert.equal(old.fields.fee.value,'3.45');assert.equal(old.fields.quantity.step,'1');
});
test('offline product conflict review keeps actual fees and margin, then applies only the confirmed current version',async()=>{
 const row={key:'pending',user:'user',path:'/books/A/native/transactions',method:'POST',body:{kind:'futures_open',object_id:'B',quantity:'2',price:'100',fee:'7.00',margin:'0.2',product_revision:1,request_id:'original'}};let pending=structuredClone(row),save,html='';const ctx=scope({state:{},replaceOfflineIDs:value=>value,offlineConflictRead:async()=>({rows:[index]}),offlinePendingBook:()=> '合成账本',esc:String,dialog(_title,content,fn){html=content;save=fn},$:()=>({classList:{add(){}},textContent:''}),withOfflineQueueLock:async(_user,fn)=>fn(),localRecords:async(_table,action,value)=>action==='get'?structuredClone(pending):pending=structuredClone(value),crypto:{randomUUID:()=> 'confirmed'},navigator:{onLine:true},syncPendingLocked:async()=>{assert.equal(pending.body.product_revision,2);assert.equal(pending.body.fee,'7.00');assert.equal(pending.body.margin,'0.2');assert.equal(pending.body.request_id,'confirmed');pending=null}});
 assert.equal(await ctx.reviewFuturesProductConflict(row,row.path,'user','token',()=>true,{}),true);assert.match(html,/12000.00/);await save();assert.equal(pending,null);
 pending=structuredClone(row);await ctx.reviewFuturesProductConflict(row,row.path,'user','token',()=>true,{});pending.body.fee='9.00';await assert.rejects(save,/草稿已在其他页面变化/);assert.equal(pending.body.fee,'9.00');
});

test('percentage entry and defaults retain the exact stored decimal ratio',()=>{
 const f=formFixture({percentage:true});assert.equal(f.fields.margin_percent.value,'8');assert.equal(f.fields.margin.value,'0.08');f.fields.margin_percent.value='12.5';f.events['margin_percent:input']();assert.equal(f.fields.margin.value,'0.125');f.fields.object_id.value='B';f.events['object_id:change']();assert.equal(f.fields.margin_percent.value,'12.5');f.defaults.onclick();assert.equal(f.fields.margin_percent.value,'10');assert.equal(f.fields.margin.value,'0.1');const old=formFixture({percentage:true,id:'historical',margin:'0.2'});assert.equal(old.fields.margin_percent.value,'20');assert.equal(old.fields.margin.value,'0.2');
});

test('product conflict also presents concurrent transaction changes before accepting its new revision',async()=>{
 const row={key:'edit',user:'user',path:'/books/A/native/transactions/trade',method:'PUT',body:{kind:'futures_open',object_id:'B',quantity:'2',price:'100',fee:'7.00',margin:'0.2',revision:1,product_revision:1}};
 let pending=structuredClone(row),save,html='',compared=false,refsRead=false;
 const current={...row.body,revision:3,remark:'另一成员的交易备注',fee:'9.00'};
 const ctx=scope({state:{},replaceOfflineIDs:value=>value,offlineConflictRead:async path=>path.includes('/rows/')?{rows:[index]}:current,offlineConflictReferences:async(local,server)=>{refsRead=true;assert.equal(local.body.revision,1);assert.equal(server.revision,3);return {Account:[]}},offlineConflictHTML:(local,server)=>{compared=true;assert.equal(local.body.fee,'7.00');assert.equal(server.fee,'9.00');return '<p>另一成员的交易备注</p>'},offlinePendingBook:()=> '合成账本',esc:String,dialog(_title,content,fn){html=content;save=fn},$:()=>({classList:{add(){}},textContent:''}),withOfflineQueueLock:async(_user,fn)=>fn(),localRecords:async(_table,action,value)=>action==='get'?structuredClone(pending):pending=structuredClone(value),crypto:{randomUUID:()=> 'confirmed'},navigator:{onLine:true},syncPendingLocked:async()=>{assert.equal(pending.body.product_revision,2);assert.equal(pending.body.revision,3);assert.equal(pending.body.fee,'7.00');assert.equal(pending.body.margin,'0.2');pending=null}});
 assert.equal(await ctx.reviewFuturesProductConflict(row,row.path,'user','token',()=>true,{}),true);assert.equal(refsRead,true);assert.equal(compared,true);assert.match(html,/这笔交易也已被修改/);assert.match(html,/另一成员的交易备注/);assert.equal(pending.body.revision,1);await save();assert.equal(pending,null);
});
