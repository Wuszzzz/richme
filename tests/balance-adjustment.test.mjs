import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

const source=readFileSync(new URL('../web/balance-adjustment.js',import.meta.url),'utf8');
function harness(){const context=vm.createContext({groupNumberText:String});vm.runInContext(source,context);return context}
test('adjustment direction and reporting use exact cents including zero and negative balances',()=>{
 const h=harness();
 const cents=h.balanceAdjustmentCents;
 let result=h.balanceAdjustmentEffect(cents('14073.07'),cents('0'),false);
 assert.equal(result.delta,-1407307n);assert.equal(result.direction,'decrease');assert.equal(result.report,'不计入收入或支出，仅调整余额');
 result=h.balanceAdjustmentEffect(cents('-100'),cents('-20.01'),true);assert.equal(result.delta,7999n);assert.equal(result.subjectType,1);assert.equal(result.report,'计入收入');
 result=h.balanceAdjustmentEffect(cents('0.30'),cents('0.10'),true);assert.equal(result.delta,-20n);assert.equal(result.subjectType,2);assert.equal(result.report,'计入支出');
 result=h.balanceAdjustmentEffect(cents('0'),cents('0.00'),true);assert.equal(result.subjectType,0);assert.match(result.report,/无差额/);
 assert.equal(cents(''),null);assert.equal(cents('1e2'),null);assert.equal(cents('1.001'),null);assert.equal(h.balanceAdjustmentDecimal(cents('-0.01')),'-0.01');
});
test('book balance uses account, cutoff time and excludes the record being edited',()=>{
 const h=harness(),rows=[
  {AccountID:'a',TransID:'opening',TransDate:'2026-12-05',TransTime:'00:00:00',Balance:100},
  {AccountID:'a',TransID:'expense',TransDate:'2026-12-06',TransTime:'12:00:00',Balance:-20.01},
  {AccountID:'a',TransID:'adjustment',TransDate:'2026-12-06',TransTime:'13:00:00',Balance:10},
  {AccountID:'a',TransID:'later',TransDate:'2026-12-07',TransTime:'00:00:00',Balance:10},
  {AccountID:'other',TransID:'other',TransDate:'2026-12-06',TransTime:'00:00:00',Balance:999}
 ];
 assert.equal(h.balanceAdjustmentAmount(rows,'a','2026-12-06','12:00'),7999n);
 assert.equal(h.balanceAdjustmentAmount(rows,'a','2026-12-06','23:59:59','adjustment'),7999n);
 assert.equal(h.balanceAdjustmentAmount(rows,'a','2026-12-06','23:59:59'),8999n);
 assert.equal(h.balanceAdjustmentAmount(rows,'a','','23:59:59'),null);
 assert.throws(()=>h.balanceAdjustmentAmount([{...rows[0],Balance:null}],'a','2026-12-06','23:59:59'),/资料不完整/);
});
test('cash movements are summed before rounding so split rows and negative fractions stay consistent',()=>{
 const h=harness(),row={AccountID:'a',TransDate:'2026-12-06',TransTime:'00:00:00'};
 const total=values=>h.balanceAdjustmentAmount(values.map((Balance,i)=>({...row,TransID:String(i),Balance})),'a','2026-12-06','23:59:59');
 assert.equal(total([0.30,-0.10,-0.20]),0n);assert.equal(total([0.004,0.004]),1n);assert.equal(total([-0.004,-0.004]),-1n);
});
test('saved detail reports the actual adjustment and honors exclusion from reports',()=>{
 const h=harness(),account={AccountTypeID:20,Currency:'CNY'},raw={Balance:0,AmountIn:0,AmountOut:14073.07,InCome:1};
 let fields=Object.fromEntries(h.balanceAdjustmentDetailFields(raw,account,{isInOut:1}));
 assert.equal(fields['调整范围'],'账户内可用资金');assert.equal(fields['调整前可用资金'],'CNY 14073.07');assert.equal(fields['调整方向'],'调减');assert.equal(fields['差额收支处理'],'计入支出');
 fields=Object.fromEntries(h.balanceAdjustmentDetailFields(raw,account,{isInOut:0}));assert.match(fields['差额收支处理'],/不计入/);
 const hero=h.balanceAdjustmentHero({AmountIn:10,AmountOut:0,Balance:14080},account);assert.equal(hero.label,'可用资金调增');assert.equal(hero.value,'+CNY 10.00');
});

function formHarness(read,{type=2,target}={}){
 const nodes=new Map(),field=(value='')=>({value,disabled:false,required:false,listeners:{},addEventListener(type,fn){(this.listeners[type]||=[]).push(fn)},dispatchEvent(event){for(const fn of this.listeners[event.type]||[])fn(event)},closest(){return {firstChild:{nodeType:3}}}});
 const elements={account_id:field('a'),amount:field('100.01'),date:field('2026-12-06'),time:field('23:59:59'),include_adjustment:field('false'),category_id:field('')};
 if(target!==undefined)elements.balance_target=field(target);
 const radios=[field('false'),field('true')],form={elements,isConnected:true,querySelectorAll:()=>radios};let current=true;
 const node=selector=>{if(!nodes.has(selector))nodes.set(selector,{textContent:'',dataset:{}});return nodes.get(selector)};
 const ctx=vm.createContext({state:{refs:{Account:[{AccountID:'a',Currency:'CNY',AccountTypeID:type},{AccountID:'b',Currency:'CNY',AccountTypeID:20}],Subject:[{SubjectID:'income',SubjectType:1,SubjectName:'收入分类'},{SubjectID:'expense',SubjectType:2,SubjectName:'支出分类'}]}},$:node,bookReadContext:()=>({current:()=>current}),allCatalogRows:read,groupNumberText:String,opt:(id,name)=>'<option value="'+id+'">'+name+'</option>',Event:class{constructor(type){this.type=type}}});vm.runInContext(source,ctx);
 const change=(field,value,type='input')=>{elements[field].value=value;elements[field].dispatchEvent({type})};
 return {ctx,form,elements,radios,node,change,setCurrent:value=>current=value};
}
test('report selection enables the category immediately and changing direction limits choices correctly',async()=>{
 const h=formHarness(async()=>[{AccountID:'a',TransID:'open',TransDate:'2026-12-06',TransTime:'00:00:00',Balance:100}]);
 let pickerDisabled;h.elements.category_id.addEventListener('change',()=>pickerDisabled=h.elements.category_id.disabled);
 await h.ctx.bindBalanceAdjustment(h.form,{},null);assert.equal(pickerDisabled,true);
 h.radios[1].checked=true;h.radios[1].dispatchEvent({type:'change'});
 assert.equal(h.elements.category_id.required,true);assert.equal(pickerDisabled,false);assert.match(h.elements.category_id.innerHTML,/收入分类/);assert.doesNotMatch(h.elements.category_id.innerHTML,/支出分类/);
 h.change('amount','0');assert.match(h.node('#balanceReportEffect').textContent,/计入支出 CNY 100.00/);assert.match(h.elements.category_id.innerHTML,/支出分类/);assert.doesNotMatch(h.elements.category_id.innerHTML,/收入分类/);
 h.radios[0].checked=true;h.radios[0].dispatchEvent({type:'change'});assert.equal(pickerDisabled,true);assert.equal(h.elements.category_id.required,false);assert.match(h.node('#balanceReportEffect').textContent,/不计入/);
});
test('an old account read cannot overwrite the new account and missing data blocks unreviewed submission',async()=>{
 let resolveA,resolveB;const h=formHarness((table,filters)=>new Promise(resolve=>{if(filters.AccountID==='a')resolveA=resolve;else resolveB=resolve}));
 const initial=h.ctx.bindBalanceAdjustment(h.form,{},null);assert.throws(()=>h.form.validateBalanceAdjustment(),/重新读取/);
 h.change('account_id','b','change');resolveB([{AccountID:'b',TransID:'open',TransDate:'2026-12-06',TransTime:'00:00:00',Balance:20}]);await new Promise(setImmediate);
 assert.equal(h.node('#balanceBeforeAmount').textContent,'CNY 20.00');assert.match(h.node('#balanceAdjustmentScope').textContent,/只调整账户内可用资金/);
 resolveA([{AccountID:'a',TransID:'open',TransDate:'2026-12-06',TransTime:'00:00:00',Balance:999}]);await initial;
 assert.equal(h.node('#balanceBeforeAmount').textContent,'CNY 20.00');h.form.validateBalanceAdjustment();
});

test('editing an imported or explicitly excluded adjustment preserves its effective report choice',async()=>{
 const h=harness();h.allCatalogRows=async table=>table==='Trans'?[{TransID:'old',isInOut:0}]:[{TransID:'old',InCome:1,SubjectID:'income'}];
 let restored=await h.hydrateBalanceAdjustment({id:'old',kind:'balance',revision:7},{});assert.equal(restored.include_adjustment,false);assert.equal(restored.category_id,'income');assert.equal(restored.revision,7);
 h.allCatalogRows=async table=>table==='Trans'?[{TransID:'old',isInOut:1}]:[{TransID:'old',InCome:1,SubjectID:'income'}];
 restored=await h.hydrateBalanceAdjustment({id:'old',kind:'balance',include_in_reports:false},{});assert.equal(restored.include_adjustment,false);
 restored=await h.hydrateBalanceAdjustment({id:'old',kind:'balance'},{});assert.equal(restored.include_adjustment,true);
});
test('credit adjustment displays due values but submits ledger balance signs and keeps report direction',async()=>{
 const h=formHarness(async()=>[{AccountID:'a',TransID:'open',TransDate:'2026-12-06',TransTime:'00:00:00',Balance:-100}],{type:3,target:'110'});
 await h.ctx.bindBalanceAdjustment(h.form,{},null);assert.equal(h.node('#balanceBeforeLabel').textContent,'账面待还金额');assert.equal(h.node('#balanceBeforeAmount').textContent,'CNY 100.00');assert.equal(h.elements.amount.value,'-110.00');assert.equal(h.node('#balanceDeltaLabel').textContent,'待还增加');
 h.radios[1].checked=true;h.radios[1].dispatchEvent({type:'change'});assert.match(h.node('#balanceReportEffect').textContent,/计入支出 CNY 10.00/);assert.match(h.elements.category_id.innerHTML,/支出分类/);
 h.change('balance_target','-76.92');assert.equal(h.elements.amount.value,'76.92');assert.equal(h.node('#balanceDeltaLabel').textContent,'待还减少');assert.match(h.node('#balanceReportEffect').textContent,/计入收入 CNY 176.92/);h.form.validateBalanceAdjustment();
 h.change('balance_target','0');assert.equal(h.elements.amount.value,'0.00');h.change('balance_target','1.001');assert.throws(()=>h.form.validateBalanceAdjustment(),/实际待还金额/);
});
test('credit adjustment details reverse before and after values without changing stored movements',()=>{
 const h=harness(),account={AccountTypeID:3,Currency:'CNY'},raw={Balance:76.92,AmountIn:176.92,AmountOut:0,InCome:1},before=JSON.stringify(raw),fields=Object.fromEntries(h.balanceAdjustmentDetailFields(raw,account,{isInOut:1}));
 assert.equal(fields['调整前待还金额'],'CNY 100.00');assert.equal(fields['调整后待还金额'],'CNY -76.92');assert.equal(fields['调整方向'],'待还减少');assert.equal(fields['差额收支处理'],'计入收入');
 const hero=h.balanceAdjustmentHero(raw,account);assert.equal(hero.label,'待还金额调减');assert.equal(hero.value,'−CNY 176.92');assert.equal(JSON.stringify(raw),before);
});
