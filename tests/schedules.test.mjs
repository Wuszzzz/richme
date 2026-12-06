import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
function harness(){
 const form={},modal={open:false},state={book:{id:'book'},user:{id:'user'},token:'session',refs:{Account:[{AccountID:'cash',AccountName:'现金',Currency:'CNY'},{AccountID:'usd',AccountName:'美元账户',Currency:'USD'}],Subject:[{SubjectID:'category',SubjectName:'工资'}],Tag:[{TagID:'tag',TagName:'长期安排'}]},lifeViews:{}};
 const scope=vm.createContext({state,operationNames:{},today:()=> '2026-12-06',num:String,money:(value,currency)=>currency+' '+value,lifeView:key=>state.lifeViews[state.book.id+':'+key]||=( {} ),$:selector=>selector==='#modal'?modal:form,bookReadContext:()=>{const {id}=state.book,token=state.token;return {root:'/books/'+id+'/native',current:()=>state.book.id===id&&state.token===token}},writable:()=>true});
 vm.runInContext(source('schedule-workspace.js')+'\n'+source('schedules.js'),scope);
 return {scope,state,form,modal};
}
const plain=value=>JSON.parse(JSON.stringify(value));
const plan=(i,extra={})=>({id:'plan-'+i,name:'工资 '+i,next:'2027-01-05',start:'2026-12-05',unit:'month',interval:1,completed:0,limit:0,template:{kind:'income',account_id:'cash',category_id:'category',amount:'10.00',tags:['tag']},...extra});
const values={name:'新计划',start:'2026-12-06',end:'',unit:'month',interval:'1',limit:'0',automatic:'false',paused:'false',weekdays:[1,2,3,4,5,6,7]};

test('plan filters and full CSV cover all 537 plans with original decimal strings and separate currencies',()=>{
 const {scope}=harness(),rows=Array.from({length:537},(_,i)=>plan(i,{template:{kind:'income',account_id:i%2?'usd':'cash',category_id:'category',amount:'90071992547409.93',tags:['tag']}})),view={offset:520};
 const filtered=scope.scheduleFilteredRows(rows,view),page=scope.schedulePageRows(filtered,view),exported=scope.scheduleExportRows(rows,view);
 assert.equal(page.length,17);assert.equal(exported.length,537);assert.equal(exported[0].amount,'90071992547409.93');assert.equal(exported[0].category,'工资');assert.equal(exported[0].tags,'长期安排');assert.deepEqual([...new Set(exported.map(r=>r.currency))].sort(),['CNY','USD']);
 assert.equal(scope.scheduleFilteredRows(rows,{search:'美元账户'}).length,268);
 const narrowed=scope.scheduleFilteredRows(rows,{search:'工资 536'});assert.equal(narrowed.length,1);scope.schedulePageRows(narrowed,view);assert.equal(view.offset,0);
});

test('status filters distinguish blocked, paused, due, future and completed plans',()=>{
 const {scope}=harness(),rows=[plan(1,{next:'2026-12-06'}),plan(2,{blocked:'净值缺失',next:''}),plan(3,{paused:true,next:''}),plan(4,{next:''}),plan(5)];
 assert.deepEqual(rows.map(r=>scope.scheduleStatus(r)),['due','blocked','paused','completed','active']);
 for(const status of ['due','blocked','paused','completed','active'])assert.equal(scope.scheduleFilteredRows(rows,{status}).length,1);
 assert.equal(scope.scheduleFilteredRows(rows,{kind:'expense'}).length,0);
});

test('plan view preferences are isolated by user and book',()=>{
 const {scope,state}=harness();scope.scheduleView().search='私有';state.user.id='other';assert.equal(scope.scheduleView().search,undefined);state.user.id='user';state.book.id='other';assert.equal(scope.scheduleView().search,undefined);state.book.id='book';assert.equal(scope.scheduleView().search,'私有');
});

test('copying a plan clears execution identity and pauses it without mutating its source',()=>{
 const {scope}=harness(),original=plan(1,{revision:15,completed:12,request_id:'old',index:13,blocked:'failed',automatic:true,name:'长'.repeat(80)}),before=JSON.stringify(original),copy=scope.scheduleClone(original);
 for(const key of ['id','revision','request_id','index','blocked','next'])assert.equal(key in copy,false);assert.equal(copy.completed,0);assert.equal(copy.paused,true);assert.equal(copy.automatic,true);assert.equal(Array.from(copy.name).length,80);copy.template.tags.push('new');assert.equal(JSON.stringify(original),before);
});

test('switching plan kinds retains independent drafts and advanced transaction parameters',()=>{
 const {scope}=harness(),original={kind:'transfer',account_id:'cash',amount:'98.76',fee_account_id:'fees',include_in_reports:false,tags:['tag'],remark:'原备注',discount:'0.34',custom:{nested:'kept'}},drafts=scope.scheduleDrafts(original);
 drafts.set('transfer',{amount:'99.01',remark:'修改后'});drafts.set('expense',{amount:'12.34',category_id:'expense'});drafts.set('fund_buy',{amount:'100.00'});
 const payload=scope.scheduleSavePayload(values,drafts.get('transfer'),{},'request');assert.deepEqual(plain(payload.template),{...original,amount:'99.01',remark:'修改后'});assert.equal(drafts.get('expense').amount,'12.34');assert.equal(original.amount,'98.76');
});

test('fund quantity mode retains precise text and strips amount and per-operation metadata',()=>{
 const {scope}=harness(),drafts=scope.scheduleDrafts({kind:'fund_buy',quantity:'1234567890.12345678',amount:'9.99',price:'1.01',request_id:'old',id:'old',revision:3,managed_schedule:{id:'old'},to_account_id:'cash',tags:['tag']});
 const quantity=scope.scheduleSavePayload(values,drafts.get('fund_buy'),{},'request').template;
 assert.equal(quantity.quantity,'1234567890.12345678');for(const key of ['amount','price','request_id','id','revision','managed_schedule','_fund_mode'])assert.equal(key in quantity,false);
 drafts.set('fund_buy',{_fund_mode:'amount',amount:'100.01'});const amount=scope.scheduleSavePayload(values,drafts.get('fund_buy'),{},'request').template;assert.equal(amount.amount,'100.01');assert.equal('quantity'in amount,false);assert.deepEqual(plain(quantity.tags),['tag']);
});

test('plan rules reject empty/duplicate weekdays, duplicate month days, invalid dates and unbounded assets',()=>{
 const {scope}=harness(),draft={kind:'income'};
 for(const invalid of [{weekdays:[]},{weekdays:[1,1,1,1,1,1,1]},{month_days:'1,1'},{month_days:'0,32'},{exclude_dates:'tomorrow'},{end:'2026-01-01'},{include_in_assets:true},{limit:'1.5'},{name:' '}])assert.throws(()=>scope.scheduleSavePayload({...values,...invalid},draft,{},'request'));
 const included=scope.scheduleSavePayload({...values,include_in_assets:true,limit:'3',month_days:'5、20'},draft,{},'request');assert.equal(included.include_in_assets,true);assert.deepEqual(plain(included.weekdays),[]);assert.deepEqual(plain(included.month_days),[5,20]);
 assert.equal(scope.scheduleSavePayload({...values,include_in_assets:true}, {kind:'transfer'},{},'request').include_in_assets,false);
});

test('editing executed plans preserves locked rule order and refuses total below completed count',()=>{
 const {scope}=harness(),old=plan(1,{completed:3,limit:5,weekdays:[7,1],month_days:[20,5],revision:8});
 const saved=scope.scheduleSavePayload({...values,limit:'4'},old.template,old,'request');assert.deepEqual(plain(saved.weekdays),[7,1]);assert.deepEqual(plain(saved.month_days),[20,5]);assert.equal(saved.start,old.start);assert.equal(saved.revision,8);
 assert.throws(()=>scope.scheduleSavePayload({...values,limit:'2'},old.template,old,'request'),/已执行次数/);
});

test('uncertain save retries an immutable request body and request ID',async()=>{
 const {scope}=harness(),writes=[];let attempt=0;const submission=scope.scheduleSaveSubmission(async payload=>{writes.push(plain(payload));if(++attempt===1)throw Error('连接中断');return {id:'created'}},async result=>result);
 const payload={name:'original',request_id:'same',template:{amount:'12.34'}};await assert.rejects(submission.submit(payload),/连接中断/);payload.template.amount='99.99';await submission.submit({name:'changed',request_id:'new'});
 assert.deepEqual(writes[0],writes[1]);assert.equal(writes[1].template.amount,'12.34');assert.equal(submission.committed.id,'created');
});

test('committed save with failed refresh retries reads only, while rejected validation permits corrections',async()=>{
 const {scope}=harness();let writes=0,reads=0;const submission=scope.scheduleSaveSubmission(async()=>{writes++;return {id:'saved'}},async()=>{if(++reads===1)throw Error('读取失败')});
 await assert.rejects(submission.submit({request_id:'same'}));await submission.submit();assert.equal(writes,1);assert.equal(reads,2);
 let attempt=0;const corrected=scope.scheduleSaveSubmission(async body=>{if(++attempt===1)throw Object.assign(Error('bad amount'),{status:400});return {id:body.name}},async result=>result);
 await assert.rejects(corrected.submit({name:'bad'}));assert.equal(corrected.pending,null);assert.equal((await corrected.submit({name:'corrected'})).id,'corrected');
});

for(const fn of ['confirmSchedule','showScheduleDetail'])for(const change of ['book','close','form','newer'])test(fn+' ignores late detail after '+change,async()=>{
 const h=harness();h.modal.open=true;let resolve,dialogs=0;h.scope.api=()=>new Promise(r=>resolve=r);h.scope.dialog=()=>dialogs++;
 const loading=h.scope[fn]('plan');if(change==='book')h.state.book.id='other';else if(change==='close')h.modal.open=false;else if(change==='form')h.scope.$=selector=>selector==='#modal'?h.modal:{};else h.scope.scheduleOpeningContext();
 resolve({});await loading;assert.equal(dialogs,0);
});


test('older servers receive no unsupported planned-assets field',()=>{
 const {scope}=harness();const payload=scope.scheduleSavePayload({...values,assets_supported:false,include_in_assets:true},{kind:'income'},{},'request');assert.equal('include_in_assets'in payload,false);
});

test('one-time plans normalize repeated rules and retain explicit reminder selection',()=>{
 const {scope}=harness();const once=scope.scheduleSavePayload({...values,unit:'once',limit:'0',weekdays:[],month_days:'5,20',exclude_dates:'2026-01-01',include_in_assets:true,remind_days:'3'}, {kind:'income'},{},'once');
 assert.equal(once.unit,'once');assert.equal(once.limit,1);assert.equal(once.interval,1);assert.equal(once.remind_days,3);assert.equal(once.include_in_assets,true);assert.deepEqual(plain(once.weekdays),[]);assert.deepEqual(plain(once.month_days),[]);assert.deepEqual(plain(once.exclude_dates),[]);
	const hidden=scope.scheduleSavePayload({...values,unit:'once',interval:'',limit:'',end:'2020-01-01',exclude_dates:'invalid'}, {kind:'income'},{},'once');assert.equal(hidden.end,'');assert.equal(hidden.limit,1);
 for(const days of [-1,8,1.5])assert.throws(()=>scope.scheduleSavePayload({...values,remind_days:days},{kind:'income'},{},'bad'));
 const legacy=scope.scheduleSavePayload({...values,rules_supported:false},{kind:'income'},{},'old');assert.equal('remind_days' in legacy,false);
 assert.throws(()=>scope.scheduleSavePayload({...values,unit:'once',rules_supported:false},{kind:'income'},{},'old'));
});

test('preview ignores responses after edits, newer requests or closed context and pages a frozen draft',async()=>{
 const {scope}=harness();let active=true,signature='first';const reads=[];
 const reader=scope.schedulePreviewReader(body=>new Promise(resolve=>reads.push({body,resolve})),()=>active,()=>signature);
 const draft={template:{amount:'12.34'}};const first=reader.load(draft);draft.template.amount='99';signature='changed';reads[0].resolve({rows:[],total:0,etag:'old'});assert.equal(await first,null);assert.equal(reader.data,null);
 const next=reader.load(draft);reads[1].resolve({rows:[{date:'2026-01-01'}],total:31,etag:'stamp',offset:0});await next;
 draft.template.amount='100';const page=reader.load(null,{offset:30});assert.equal(reads[2].body.plan.template.amount,'99');assert.equal(reads[2].body.etag,'stamp');reads[2].resolve({rows:[{date:'2026-01-31'}],total:31,etag:'stamp',offset:30});await page;
 reader.invalidate();assert.equal(reader.stale,true);await assert.rejects(reader.load(null,{export:true}),/重新预览/);
 const closing=reader.load(draft);active=false;reads[3].resolve({rows:[],total:0,etag:'new'});assert.equal(await closing,null);
});

test('preview refuses stale or truncated exports without clearing the form draft',async()=>{
 const {scope}=harness();let mode='ok';const reader=scope.schedulePreviewReader(async()=>{if(mode==='conflict')throw Object.assign(Error('conflict'),{status:409});return {rows:[{date:'2026-01-01'}],total:2,etag:'stamp'}},()=>true,()=> 'stable');
 await reader.load({template:{amount:'10'}});await assert.rejects(reader.load(null,{export:true}),/条数不完整/);
 mode='conflict';await assert.rejects(reader.load(null,{offset:1}));assert.equal(reader.stale,true);assert.equal(reader.data.rows.length,1);
});

test('save requires a current preview for adjusted plans and waits for in-flight previews without blocking receipt recovery',async()=>{
 const {scope}=harness();let signature='original',resolve;const reader=scope.schedulePreviewReader(()=>new Promise(done=>resolve=done),()=>true,()=>signature);
 assert.doesNotThrow(()=>reader.assertCurrent());assert.throws(()=>reader.assertCurrent(true),/先预览/);
 const loading=reader.load({template:{amount:'10.00'},final_adjustment:'0.01'});assert.throws(()=>reader.assertCurrent(),/正在读取/);
 resolve({rows:[{amount:'10.01'}],total:1,etag:'first'});await loading;assert.doesNotThrow(()=>reader.assertCurrent(true));
 signature='changed';assert.throws(()=>reader.assertCurrent(),/重新预览/);reader.invalidate();assert.throws(()=>reader.assertCurrent(true),/重新预览/);
 const refreshed=reader.load({template:{amount:'10.00'},final_adjustment:'0.02'});resolve({rows:[{amount:'10.02'}],total:1,etag:'second'});await refreshed;assert.doesNotThrow(()=>reader.assertCurrent(true));
 let writes=0;const submission=scope.scheduleSaveSubmission(async body=>{writes++;assert.equal(body.final_adjustment,'0.02');if(writes===1)throw Object.assign(Error('unknown result'),{status:503});return {id:'saved'}},async result=>result);
 reader.assertCurrent(true);await assert.rejects(submission.submit({final_adjustment:'0.02'}));reader.invalidate();assert.equal((await submission.submit()).id,'saved');assert.equal(writes,2);
});

test('batch sizes are explicit, survive copies, stay locked after execution and are omitted for old servers',()=>{
 const {scope}=harness();
 const saved=scope.scheduleSavePayload({...values,batches_supported:true,transactions_per_run:'3'},{kind:'income'},{},'batch');assert.equal(saved.transactions_per_run,3);
 for(const count of ['0','10','1.5','invalid'])assert.throws(()=>scope.scheduleSavePayload({...values,batches_supported:true,transactions_per_run:count},{kind:'income'},{},'bad'));
 const once=scope.scheduleSavePayload({...values,unit:'once',batches_supported:true,transactions_per_run:'9'},{kind:'income'},{},'once');assert.equal(once.limit,1);assert.equal(once.transactions_per_run,9);
 const old=plan(1,{transactions_per_run:3,completed:1,limit:5});assert.equal(scope.scheduleClone(old).transactions_per_run,3);
 const edited=scope.scheduleSavePayload({...values,limit:'5',batches_supported:true,transactions_per_run:'9'},old.template,old,'locked');assert.equal(edited.transactions_per_run,3);
 assert.throws(()=>scope.scheduleSavePayload({...values,limit:'5',batches_supported:false},old.template,old,'old'),/更新服务端/);
 assert.equal('transactions_per_run' in scope.scheduleSavePayload({...values,batches_supported:false},{kind:'income'},{},'old'),false);
 assert.equal(scope.scheduleExportRows([old],{})[0].transactions_per_run,3);
});
test('per-record fund rounding is applied before multiplying a batch total',()=>{
 const {scope}=harness();
 for(const [price,quantity,fee,kind,expected]of [['1.23456789','80.12345678','0.50','fund_buy','99.42'],['2.675','1','0','fund_buy','2.68'],['3.675','1','1','fund_sell','2.68']]){
  const amount=scope.scheduleFundAmount(price,quantity,fee,kind);assert.equal(amount,expected);assert.equal(scope.scheduleBatchTotal(amount,3),expected==='99.42'?'298.26':'8.04');
 }
 assert.equal(scope.scheduleBatchTotal('0.01',9),'0.09');assert.equal(scope.scheduleBatchTotal('-0.01',9),'-0.09');assert.equal(scope.scheduleBatchTotal('0.015',3),'');
 for(const args of [['NaN','1','0','fund_buy'],['1','0','0','fund_buy'],['1','1','2','fund_sell'],['1','1','0.001','fund_buy']])assert.throws(()=>scope.scheduleFundAmount(...args));
});
test('history paginates individual batch records and clamps a shortened history',()=>{
 const {scope}=harness(),rows=Array.from({length:39},(_,i)=>({occurrence:Math.floor(i/3),item_index:i%3,trans_id:String(i)})),view={offset:30};
 const page=scope.scheduleHistoryPage(rows,view);assert.equal(page.length,9);assert.equal(page[0].trans_id,'30');assert.equal(view.offset,30);
 assert.equal(scope.scheduleHistoryPage(rows.slice(0,28),view).length,28);assert.equal(view.offset,0);
});
test('history and CSV use saved fund execution values with per-record rounding and explicit currency',()=>{
 const {scope}=harness(),inputs=[{kind:'fund_buy',price:'1.23456789',quantity:'80.12345678',fee:'0.50',amount:''},{kind:'fund_sell',price:'3.675',quantity:'1',fee:'1',amount:'999'},{kind:'income',amount:'12.34'},{kind:'fund_buy',quantity:'1',fee:'0'}];
 const rows=scope.scheduleHistoryRows(inputs.map((op,i)=>({trans_id:String(i),operation:JSON.stringify(op)})),'CNY');
 assert.deepEqual(rows.map(r=>r.amount),['99.42','2.68','12.34','']);assert.equal(rows[0].quantity,'80.12345678');assert.equal(rows[0].price,'1.23456789');assert.equal(rows[0].currency,'CNY');assert.equal(rows[0].fee,'0.50');assert.equal(rows[0].transaction_count,1);
 assert.equal(scope.scheduleHistoryRows([{operation:'null'},{operation:'broken'}],'')[0].amount,'');
});

test('signed terminal adjustments survive save, copy and exports while old services cannot drop a saved rule',()=>{
 const {scope}=harness(),original=plan(1,{limit:3,final_adjustment:'-0.01'});
 const saved=scope.scheduleSavePayload({...values,limit:'3',remainder_supported:true,final_adjustment:'-0.01'},original.template,original,'same');assert.equal(saved.final_adjustment,'-0.01');assert.equal(saved.template.amount,'10.00');
 assert.equal(scope.scheduleClone(original).final_adjustment,'-0.01');assert.equal(scope.scheduleExportRows([original],{},'2026-12-06')[0].final_adjustment,'-0.01');assert.match(scope.scheduleSummary(original),/普通期额.*末期每笔调整 -0.01/);assert.match(scope.scheduleRemainderNote(original),/第 3 次/);
 assert.throws(()=>scope.scheduleSavePayload({...values,remainder_supported:false},original.template,original,'same'),/不支持末期/);
 for(const fields of [{final_adjustment:'0.001',limit:'3'},{final_adjustment:'1',limit:'0'},{final_adjustment:'NaN',limit:'3'}])assert.throws(()=>scope.scheduleSavePayload({...values,remainder_supported:true,...fields},original.template,{},'x'));
 assert.throws(()=>scope.scheduleSavePayload({...values,remainder_supported:true,final_adjustment:'1',limit:'3'},{kind:'transfer'},{},'x'));
});
