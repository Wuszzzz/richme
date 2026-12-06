import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/amortization.js',import.meta.url),'utf8');
function harness(){const captures=[],state={book:{currency:'CNY'},workflowFeatures:{amortization_plan:true},refs:{Account:[{AccountID:'existing',AccountTypeID:19,Currency:'USD',AccountName:'旧待摊'}],Currency:[],Person:[]}};const scope=vm.createContext({state,today:()=> '2026-12-06',esc:String,money:(v,c)=>c+' '+v,input:(n,l,v)=>'INPUT:'+n+':'+v,select:(n,l,v)=>'SELECT:'+n+':'+v,opt:(v,l,s)=>v+':'+l+':'+!!s,workflowOptions:()=>'',categoryOptions:()=>'',exportRowsCSV:(...args)=>captures.push(args)});vm.runInContext(source,scope);return {scope,state,captures}}
const plan=()=>({principal:'100',currency:'CNY',name:'物业费',rows:[{period:1,date:'2026-01-31',amount:'33.34'},{period:2,date:'2026-02-28',amount:'33.33'},{period:3,date:'2026-03-31',amount:'33.33'}]});
test('amortization creation is gated separately and old manual openings remain editable without implicitly creating plans',()=>{
 const {scope,state}=harness();assert.equal(scope.amortizationEnabled('amortize_income'),true);assert.equal(scope.amortizationEnabled('expense'),false);assert.equal(scope.amortizationEnabled('amortize_expense',{id:'old'}),false);assert.equal(scope.amortizationEnabled('amortize_expense',{id:'new',amortization:{}}),true);
 const html=scope.renderAmortizationFields('amortize_expense',{});assert.match(html,/按用途新建虚拟账户/);assert.match(html,/到期自动记账:true/);assert.match(html,/待摊总额|INPUT:amount/);assert.match(html,/amortization_periods:12/);state.workflowFeatures={};assert.equal(scope.amortizationEnabled('amortize_income'),false);
});
test('draft direction switching preserves all amortization rules and explicit false automatic setting',()=>{
 const {scope}=harness();const draft=scope.amortizationDraftOptions({amortization:{name:'原用途',periods:3,automatic:true},amortization_name:'已修改用途',amortization_periods:'7',amortization_interval:'2',amortization_unit:'day',amortization_first_date:'2027-01-31',amortization_remainder:'first',amortization_automatic:'false'});
 assert.equal(draft.name,'已修改用途');assert.equal(draft.periods,'7');assert.equal(draft.interval,'2');assert.equal(draft.unit,'day');assert.equal(draft.automatic,false);assert.equal(draft.first_date,'2027-01-31');
});

test('the native currency catalog maps its EnAbbr code into the amortization field',()=>{
 const {scope,state}=harness();state.refs.Currency=[{CurrencyID:'native-id',EnAbbr:'CNY',CurrencyName:'人民币'}];const html=scope.renderAmortizationFields('amortize_expense',{});assert.match(html,/SELECT:amortization_currency:CNY:人民币 · CNY:true/);assert.doesNotMatch(html,/undefined/);
});
test('collecting new or existing amortizations preserves decimal strings and uses the selected account currency',()=>{
 const {scope,state}=harness(),form=new Map([['amortization_name','  物业费  '],['amortization_account_mode','new'],['amortization_currency','CNY'],['amortization_first_date','2027-01-31'],['amortization_periods','3'],['amortization_interval','2'],['amortization_unit','month'],['amortization_remainder','last'],['amortization_automatic','false']]),op={kind:'amortize_expense',account_id:'existing',amount:'100.01'};
 scope.collectAmortizationFields(op,form);assert.equal(op.account_id,'');assert.equal(op.amount,'100.01');assert.deepEqual(JSON.parse(JSON.stringify(op.amortization)),{name:'物业费',currency:'CNY',first_date:'2027-01-31',periods:3,interval:2,unit:'month',remainder:'last',rounding:'truncate',automatic:false});
 form.delete('amortization_currency');form.delete('amortization_account_mode');op.account_id='existing';scope.collectAmortizationFields(op,form);assert.equal(op.account_id,'existing');assert.equal(op.amortization.currency,'USD');state.workflowFeatures={};const old={kind:'amortize_expense'};scope.collectAmortizationFields(old,form);assert.equal(old.amortization,undefined);
});

test('each amortization funding row asks for one amount and keeps its opposite cash direction zero',()=>{
 const {scope}=harness();const expense=scope.amortizationCashAllocationHTML({amount_out:'60.01'},'amortize_expense'),income=scope.amortizationCashAllocationHTML({amount_in:'40.02'},'amortize_income');assert.equal((expense.match(/INPUT:/g)||[]).length,1);assert.match(expense,/60.01/);assert.match(expense,/type="hidden" data-cash-in value="0"/);assert.match(income,/40.02/);assert.match(income,/type="hidden" data-cash-out value="0"/);
});
test('amortization preview rejects stale or late reads and never mutates the outgoing request',async()=>{
 const {scope}=harness();let signature='first',current=true;const calls=[],reader=scope.amortizationPreviewReader(body=>new Promise(resolve=>calls.push({body,resolve})),()=>current,()=>signature),input={operation:{amount:'100',amortization:{periods:3}}};const first=reader.load(input);input.operation.amortization.periods=4;signature='changed';reader.invalidate();const second=reader.load(input);calls[1].resolve(plan());await second;assert.equal(reader.current,true);assert.equal(calls[0].body.operation.amortization.periods,3);calls[0].resolve(plan());assert.equal(await first,null);signature='edited';assert.equal(reader.current,false);const closing=reader.load(input);current=false;calls[2].resolve(plan());assert.equal(await closing,null);
});
test('amortization preview verifies the total in integer cents, including large schedules',async()=>{
 const {scope}=harness();let data=plan();const reader=scope.amortizationPreviewReader(async()=>data,()=>true,()=> 'same');await reader.load({});assert.equal(reader.current,true);data={...plan(),principal:'99.99'};await assert.rejects(reader.load({}),/合计/);assert.equal(reader.current,false);data={...plan(),principal:'10000',rows:Array.from({length:10000},(_,i)=>({period:i+1,date:'2026-01-31',amount:'1.00'}))};await reader.load({});assert.equal(reader.current,true);data.rows.push({period:10001,date:'2026-01-31',amount:'1.00'});await assert.rejects(reader.load({}),/不完整/);
});
test('saved schedules page twenty rows and export all rows with explicit currency and purpose',()=>{
 const {scope,captures}=harness(),data={...plan(),principal:'25',rows:Array.from({length:25},(_,i)=>({period:i+1,date:'2026-01-31',amount:'1.00'}))};const html=scope.amortizationPlanHTML(data,20);assert.match(html,/21–25 \/ 25 期/);assert.equal((html.match(/<article>/g)||[]).length,5);scope.exportAmortizationPlan(data);assert.equal(captures[0][0].length,25);assert.equal(captures[0][0][0].currency,'CNY');assert.equal(captures[0][0][0].name,'物业费');
});
test('a closed or superseded amortization read cannot replace another dialog',async()=>{
 const {scope}=harness();let current=true,resolve,dialogs=0;scope.scheduleOpeningContext=()=>({root:'/book/native',current:()=>current});scope.api=()=>new Promise(r=>resolve=r);scope.dialog=()=>dialogs++;const reading=scope.showAmortizationPlan('original');current=false;resolve(plan());await reading;assert.equal(dialogs,0);
});

test('new amortizations use native truncation while editing and direction switching retain saved rounding',()=>{
 const {scope,captures}=harness();assert.equal(scope.amortizationDraftOptions({}).rounding,'truncate');
 assert.equal(scope.amortizationDraftOptions({id:'old',amortization:{name:'旧'}}).rounding,'nearest');
 assert.equal(scope.amortizationDraftOptions({amortization:{rounding:'truncate'},amortization_rounding:'nearest'}).rounding,'nearest');
 const html=scope.renderAmortizationFields('amortize_expense',{id:'old',amortization:{}});assert.match(html,/name="amortization_rounding" value="nearest"/);
 const fields=new Map([['amortization_name','旧用途'],['amortization_rounding','nearest']]),op={kind:'amortize_expense'};scope.collectAmortizationFields(op,fields);assert.equal(op.amortization.rounding,'nearest');
 assert.match(scope.amortizationRoundingNote({amortization:{rounding:'truncate',remainder:'first'}}),/截取到分，尾差计入首期/);
 assert.match(scope.amortizationRoundingNote({amortization:{remainder:'last'}}),/沿用原计划.*末期/);
 scope.exportAmortizationPlan({...plan(),plan:{amortization:{rounding:'truncate',remainder:'first'}}});assert.match(captures[0][0][0].rounding,/截取到分，尾差计入首期/);assert.equal(captures[0][1].at(-1).key,'rounding');
});
