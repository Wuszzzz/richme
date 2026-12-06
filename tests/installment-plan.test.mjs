import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/installment-plan.js',import.meta.url),'utf8');
function harness(){const captures=[],state={workflowFeatures:{installment_plan:true}};const scope=vm.createContext({state,esc:String,money:(v,c)=>c+' '+v,input:(n,l,v)=>'INPUT:'+n+':'+v,select:(n,l,v)=>'SELECT:'+n+':'+v,opt:(v,l,s)=>v+':'+l+':'+!!s,exportRowsCSV:(...args)=>captures.push(args)});vm.runInContext(source,scope);return {scope,state,captures}}
const plan=(n=3)=>({currency:'CNY',principal:'100.00',fee:'2.00',interest:'3.00',total:'105.00',upfront_fee:'0.00',rows:Array.from({length:n},(_,i)=>({period:i+1,date:'2026-01-31',principal:'33.33',fee:'0.00',interest:'1.00',total:'34.33'}))});
test('installment options require backend capability and retain existing advanced fee settings',()=>{
 const {scope,state}=harness();let html=scope.installmentFieldsHTML('installment_bill',{fee_mode:'annual_rate',fee_rate:'0.12345678',installment_remainder:'first',interest_mode:'total',interest:'1.01'});assert.match(html,/annual_rate:按剩余本金年费率:true/);assert.match(html,/first:首期:true/);assert.match(html,/INPUT:fee_rate:0.12345678/);assert.match(html,/total:总利息分摊:true/);
 state.workflowFeatures={};assert.equal(scope.installmentFieldsHTML('installment_bill',{}),'');assert.equal(scope.installmentFieldsHTML('income',{}),'');
});
test('collecting installment fields preserves exact strings and zeroes disabled fee or interest modes',()=>{
 const {scope}=harness(),form=new Map([['fee_mode','first_period'],['fee_rate','0.01234567'],['interest_mode','per_period'],['installment_remainder','first']]);const op={kind:'installment_purchase',fee:'2.00',interest:'1.01'};scope.collectInstallmentFields(op,form);assert.equal(op.fee_rate,'0.01234567');assert.equal(op.installment_remainder,'first');assert.equal(op.interest,'1.01');form.set('fee_mode','none');form.set('interest_mode','none');scope.collectInstallmentFields(op,form);assert.equal(op.fee,'0');assert.equal(op.interest,'0');
 const other={kind:'expense',fee:'1'};scope.collectInstallmentFields(other,form);assert.deepEqual(other,{kind:'expense',fee:'1'});
});
test('preview rejects edits, closed contexts and older responses while preserving the frozen request',async()=>{
 const {scope}=harness();let signature='first',current=true;const calls=[],reader=scope.installmentPreviewReader(body=>new Promise(resolve=>calls.push({body,resolve})),()=>current,()=>signature),input={operation:{amount:'100.00'}};
 const first=reader.load(input);input.operation.amount='200';signature='changed';reader.invalidate();const second=reader.load(input);calls[1].resolve(plan());await second;assert.equal(reader.current,true);assert.equal(calls[0].body.operation.amount,'100.00');calls[0].resolve(plan());assert.equal(await first,null);assert.equal(reader.current,true);
 signature='edited';assert.equal(reader.current,false);const closing=reader.load(input);current=false;calls[2].resolve(plan());assert.equal(await closing,null);
});
test('failed or malformed preview revokes previous approval and does not permit saving stale results',async()=>{
 const {scope}=harness();let mode='good';const reader=scope.installmentPreviewReader(async()=>{if(mode==='error')throw Error('offline');if(mode==='bad')return {...plan(),rows:[{...plan().rows[0],principal:'NaN'}]};return plan()},()=>true,()=> 'same');await reader.load({});assert.equal(reader.current,true);mode='error';await assert.rejects(reader.load({}));assert.equal(reader.current,false);mode='bad';await assert.rejects(reader.load({}),/金额不完整/);assert.equal(reader.current,false);
});
test('preview pages twenty rows and exports every period with each upfront charge only once',()=>{
 const {scope,captures}=harness(),p=plan(120);p.upfront_fee='9.99';const html=scope.installmentPlanHTML(p,100);assert.match(html,/101–120 \/ 120 期/);assert.equal((html.match(/<article>/g)||[]).length,20);scope.exportInstallmentPlan(p);assert.equal(captures[0][0].length,120);assert.equal(captures[0][0][0].upfront_fee,'9.99');assert.equal(captures[0][0][1].upfront_fee,'0.00');assert.equal(captures[0][0][0].currency,'CNY');assert.equal(captures[0][0][0].principal,'33.33');
});
test('advanced recording keeps legacy fee controls only when the dedicated installment editor is unavailable',()=>{
 const {scope,state}=harness();let removed=false;const root={innerHTML:''},area={innerHTML:'',querySelector:()=>root,remove(){removed=true}};
 scope.document={createElement:()=>area};scope.$=()=>({append(){}});vm.runInContext(readFileSync(new URL('../web/product.js',import.meta.url),'utf8'),scope);
 scope.configureAdvancedRecording({elements:{}},'installment_bill',{});assert.equal(root.innerHTML,'');assert.equal(removed,true);
 state.workflowFeatures={};removed=false;scope.configureAdvancedRecording({elements:{}},'installment_bill',{});assert.match(root.innerHTML,/SELECT:fee_mode/);assert.match(root.innerHTML,/INPUT:fee_rate/);assert.equal(removed,false);
});
test('a saved installment read cannot replace a newer dialog or a different book',async()=>{
 for(const execution of [false,true]){const {scope,state}=harness();state.workflowFeatures.installment_execution=execution;let resolve,current=true,dialogs=0;scope.scheduleOpeningContext=()=>({root:'/books/test/native',current:()=>current});scope.api=()=>new Promise(r=>resolve=r);scope.dialog=()=>dialogs++;
 const reading=scope.showSavedInstallmentPlan({AccountID:'card'},'plan');current=false;resolve({installments:[]});await reading;assert.equal(dialogs,0)}
});

test('new installment execution controls are separately gated and editing preserves the existing job',()=>{
 const {scope,state}=harness();let html=scope.installmentFieldsHTML('installment_bill',{});assert.doesNotMatch(html,/installment_post_first/);
 state.workflowFeatures.installment_execution=true;html=scope.installmentFieldsHTML('installment_bill',{});assert.match(html,/SELECT:installment_post_first:true:生成首期记录:true/);assert.match(html,/即使该日期尚未到来/);assert.match(html,/false:到期后手动确认:true/);
 assert.doesNotMatch(scope.installmentFieldsHTML('installment_bill',{id:'existing'}),/installment_post_first/);
 const op={kind:'installment_bill'},form=new Map([['installment_post_first','true'],['installment_automatic','false']]);scope.collectInstallmentFields(op,form);assert.deepEqual(JSON.parse(JSON.stringify(op.installment_execution)),{post_first:true,automatic:false});
 state.workflowFeatures.installment_execution=false;const legacy={kind:'installment_bill'};scope.collectInstallmentFields(legacy,form);assert.equal(legacy.installment_execution,undefined);
});
test('uncertain installment actions retry the immutable request and acknowledged writes only refresh',async()=>{
 const {scope}=harness(),calls=[];let failWrite=true,failRead=true,reads=0;
 const submission=scope.installmentActionSubmission(async action=>{calls.push(JSON.parse(JSON.stringify(action)));if(failWrite)throw Object.assign(Error('lost response'),{status:503})},async()=>{reads++;if(failRead)throw Error('read unavailable')});
 const first={suffix:'/execute',method:'POST',body:{revision:2,request_id:'same'}};
 await assert.rejects(submission.submit(first));first.body.revision=99;assert.equal(submission.pending.body.revision,2);
 failWrite=false;await assert.rejects(submission.submit({suffix:'/undo',body:{revision:99}}));assert.deepEqual(calls[1],calls[0]);assert.equal(submission.committed,true);
 failRead=false;await submission.submit(null);assert.equal(calls.length,2);assert.equal(reads,2);assert.equal(submission.pending,null);
});
test('definitive installment conflicts release the pending request for a newly read revision',async()=>{
 const {scope}=harness();const submission=scope.installmentActionSubmission(async()=>{throw Object.assign(Error('stale'),{status:409})},async()=>assert.fail());await assert.rejects(submission.submit({body:{revision:2}}));assert.equal(submission.pending,null);assert.equal(submission.committed,false);
});
test('installment history pages all actual records and displays settlement separately',()=>{
 const {scope}=harness(),data={plan:plan(),settlement_id:'settlement',runs:Array.from({length:25},(_,i)=>({period:25-i,date:'2026-01-31',trans_id:'row'+i,principal:'3.33',fee:'0',interest:'1',remark:'第'+i+'期'}))};
 let html=scope.installmentExecutionHistoryHTML(data);assert.equal((html.match(/data-installment-trans=/g)||[]).length,21);assert.match(html,/提前结清/);html=scope.installmentExecutionHistoryHTML(data,20);assert.match(html,/21–25 \/ 25 笔/);assert.equal((html.match(/data-installment-trans=/g)||[]).length,6);
 assert.equal(scope.installmentExecutionStatus({revision:0}),'尚未启用执行管理');assert.equal(scope.installmentExecutionStatus({revision:2,completed:3,periods:3}),'全部已入账');assert.equal(scope.installmentExecutionStatus({revision:2,completed:1,periods:3,automatic:true,paused:true}),'自动入账已暂停');
});
