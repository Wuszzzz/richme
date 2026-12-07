import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const adjustmentSource=readFileSync(new URL('../web/balance-adjustment.js',import.meta.url),'utf8');
const modernSource=readFileSync(new URL('../web/modern.js',import.meta.url),'utf8');
const source=readFileSync(new URL('../web/interactions.js',import.meta.url),'utf8');
function fixture({readRows=async table=>table==='Trans'?[{TransID:'T',TransDate:'2025-01-01',Status:0}]:[],readOperation=async()=>({id:'T',kind:'expense',amount:'1',revision:1}),writable=false}={}){
 let current=true,dialogs=0,form={elements:{},isConnected:true},returns=[],content='';
 const modal={open:true,classList:{add(){}}},close={},nodes={'.modal-buttons':{prepend:button=>returns.push(button)}};
 const ctx=vm.createContext({state:{book:{id:'A'},refs:{},transactionDetailOpening:0},bookReadContext:()=>({root:'/books/A/native',current:()=>current}),getRows:readRows,api:async(path,method)=>path.endsWith('/transaction-statuses')?[{id:0,name:'未对账',editable:1}]:method==='PUT'?{}:readOperation(),native:()=>'/books/A/native',operationNames:{expense:'支出'},dialog(title,html){content=html;dialogs++;form.isConnected=false;form={isConnected:true,elements:{transaction_status:{value:'0'}}};returns=[]},$:selector=>selector==='#modalForm'?form:selector==='#modal'?modal:selector==='#closeTransaction'?close:nodes[selector]||null,document:{createElement:()=>({})},writable:()=>writable,esc:String,select:()=>'',opt:()=>'',money:String,attachTransactionFiles:async()=>{},render:async()=>{},crypto:{randomUUID:()=> 'request'},notice(){}});vm.runInContext(adjustmentSource,ctx);vm.runInContext(source,ctx);
 return {ctx,modal,close,nodes,get content(){return content},get form(){return form},get dialogs(){return dialogs},get returns(){return returns},setCurrent:value=>current=value,replaceForm:()=>form={elements:{}}};
}
test('late transaction details cannot reopen after closing, switching books or opening a different form',async()=>{
 for(const change of [f=>f.setCurrent(false),f=>f.replaceForm(),f=>f.modal.open=false]){
  let resolve;const f=fixture({readRows:table=>table==='Trans'?new Promise(r=>resolve=r):Promise.resolve([])});const pending=f.ctx.loadTransaction('T');change(f);resolve([{TransID:'T'}]);await pending;assert.equal(f.dialogs,0);
 }
 let resolve;const f=fixture({readOperation:()=>new Promise(r=>resolve=r)});const pending=f.ctx.loadTransaction('T');await new Promise(setImmediate);f.replaceForm();resolve({kind:'expense'});await pending;assert.equal(f.dialogs,0);
});

for(const failure of [{status:401},{status:403},{status:404},{name:'OfflineCacheChangedError'},{code:'offline_pending_delete'}])test('definitive detail failures do not open an old summary: '+JSON.stringify(failure),async()=>{
 const error=Object.assign(Error('detail unavailable'),failure),f=fixture({readOperation:async()=>{throw error},writable:true});await assert.rejects(f.ctx.loadTransaction('T'),e=>e===error);assert.equal(f.dialogs,0);
});

test('an unavailable complete operation leaves a clearly marked summary with all record mutations disabled',async()=>{
 const f=fixture({readOperation:async()=>{throw TypeError('offline')},writable:true});await f.ctx.loadTransaction('T');assert.match(f.content,/当前仅能查看账目摘要/);assert.equal(f.form.elements.transaction_status.disabled,true);assert.doesNotMatch(f.ctx.$('.modal-buttons').innerHTML,/deleteTransaction|editTransaction|copyTransaction|refundTransaction/);
});

test('summary retry preserves return navigation and ignores duplicate clicks while reading',async()=>{
 let fail=true,resolve;const f=fixture({readOperation:async()=>{if(fail)throw TypeError('offline');return new Promise(r=>resolve=r)}}),retry={};f.nodes['#retryTransactionDetail']=retry;
 await f.ctx.loadTransaction('T',{returnLabel:'返回结果',returnTo:async()=>{}});fail=false;const before=f.dialogs,pending=retry.onclick();await new Promise(setImmediate);await retry.onclick();assert.equal(retry.disabled,true);assert.equal(f.dialogs,before);resolve({id:'T',kind:'expense',amount:'1',revision:1});await pending;assert.equal(f.dialogs,before+1);assert.equal(f.returns[0].textContent,'返回结果');
});
test('return navigation remains available after changing a transaction status',async()=>{
 const f=fixture();let count=0;await f.ctx.loadTransaction('T',{returnLabel:'返回搜索结果',returnTo:async()=>count++});assert.equal(f.returns[0].textContent,'返回搜索结果');await f.form.elements.transaction_status.onchange();assert.equal(f.dialogs,2);assert.equal(f.returns[0].textContent,'返回搜索结果');await f.returns[0].onclick();assert.equal(count,1);
});

test('wealth detail resolves the correct product, dividend destination and hero amount',async()=>{
 const f=fixture({readOperation:async()=>({kind:'wealth_dividend',account_id:'A',to_account_id:'A',object_id:'bank-product',fund_id:'bank-product',interest:'2.34',reinvest:true})});
 f.ctx.state.refs={Account:[{AccountID:'A',AccountName:'理财账户',AccountTypeID:15,Currency:'CNY'}],BankProduct:[{BankProductID:'bank-product',BankProductName:'稳健产品'}],Fund:[]};await f.ctx.loadTransaction('T');
 assert.match(f.content,/<dt>理财产品<\/dt><dd>稳健产品<\/dd>/);assert.match(f.content,/<dt>红利去向<\/dt><dd>红利再投<\/dd>/);assert.match(f.content,/<strong class="income-color">2.34<\/strong>/);assert.doesNotMatch(f.content,/bank-product|<dt>基金<\/dt>|转入 \/ 资金账户/);
});

test('zero holding targets remain visible and each investment family uses its own catalog',async()=>{
 const f=fixture({readOperation:async()=>({kind:'wealth_adjust',account_id:'A',object_id:'bank-product',cost:'0'})});f.ctx.state.refs={Account:[{AccountID:'A',AccountTypeID:15}],BankProduct:[{BankProductID:'bank-product',BankProductName:'产品'}]};await f.ctx.loadTransaction('T');assert.match(f.content,/<dt>调整后的持有金额<\/dt><dd>0<\/dd>/);assert.match(f.content,/<strong>0<\/strong>/);
 for(const [kind,type,table,key,name,label]of [['security_buy',8,'Bond','BondID','BondName','证券'],['holding_adjust',9,'DebentureProduct','DebentureProductID','DebentureProductName','债券产品'],['money_dividend',20,'Fund','FundID','FundName','货币基金'],['metal_buy',14,'MetalProduct','MetalProductID','MetalProductName','贵金属'],['crypto_buy',66,'Crypto','CryptoID','CryptoName','数字货币'],['futures_open',24,'ProductFutures','ProductFuturesID','ProductFuturesName','期货品种']]){
  f.ctx.state.refs[table]=[{[key]:'product',[name]:'合成产品'}];const fields=f.ctx.transactionProductFields({kind,object_id:'product',fund_id:'product'},{AccountTypeID:type});assert.deepEqual(Array.from(fields,row=>Array.from(row)),[[label,'合成产品']]);
 }
});

test('managed installment children expose their plan instead of individual edits or deletion',async()=>{
 const f=fixture({readOperation:async()=>({id:'T',kind:'installment_charge',managed_installment:{id:'plan',account_id:'card'}}),writable:true});await f.ctx.loadTransaction('T');assert.match(f.content,/属于分期安排/);assert.match(f.nodes['.modal-buttons'].innerHTML,/查看分期安排/);assert.doesNotMatch(f.nodes['.modal-buttons'].innerHTML,/deleteTransaction|editTransaction|copyTransaction/);
});
test('copying an installment creates a separate contract with manual execution defaults',()=>{
 const f=fixture(),op={id:'old',revision:5,request_id:'old-request',kind:'installment_bill',date:'2026-01-01',first_date:'2026-01-31',installment_id:'old-plan',installment_execution:{post_first:true,automatic:true},tags:['one']};f.ctx.today=()=> '2026-12-06';const copy=f.ctx.transactionCopyDefaults(op,true);for(const key of ['id','revision','request_id','installment_id','installment_execution'])assert.equal(copy[key],undefined);assert.equal(copy.date,'2026-12-06');assert.equal(copy.first_date,copy.date);assert.equal(op.installment_id,'old-plan');copy.tags.push('two');assert.deepEqual(op.tags,['one']);
});

test('copying a managed amortization creates a new purpose and preserves the source rules',()=>{
 const f=fixture();f.ctx.today=()=> '2026-12-06';const original={id:'opening',kind:'amortize_expense',account_id:'old-purpose',date:'2026-01-01',amortization_plan:{id:'schedule',completed:3},amortization:{name:'物业费',currency:'CNY',first_date:'2026-01-31',periods:12,interval:1,unit:'month',remainder:'first',automatic:true}};
 const copy=f.ctx.transactionCopyDefaults(original,true);assert.equal(copy.account_id,'');assert.equal(copy.amortization_plan,undefined);assert.equal(copy.amortization_account_mode,'new');assert.equal(copy.amortization.name,'物业费（副本）');assert.equal(copy.amortization.first_date,'2026-12-06');assert.equal(copy.amortization.automatic,false);assert.equal(original.amortization.automatic,true);assert.equal(original.account_id,'old-purpose');
 const fields=f.ctx.transactionProductFields(original);assert.equal(fields[0][1],'物业费');assert.equal(fields[1][1],'12 期 · 每 1 月 · 首次 2026-01-31');
});

test('an unavailable adjustment row preserves the target as a marked summary without inventing a difference',async()=>{
 const f=fixture({readRows:async table=>{if(table==='Trans')return [{TransID:'T',TransDate:'2026-12-07',Status:0}];if(table==='TransReviseBalance')throw TypeError('offline');return []},readOperation:async()=>({id:'T',kind:'balance',amount:'14080',revision:1})});
 await f.ctx.loadTransaction('T');assert.match(f.content,/调整明细暂不可用/);assert.match(f.content,/调整后余额/);assert.doesNotMatch(f.content,/可用资金调增/);
});

test('detail colors follow income and expense while transfers and holding targets remain neutral',async()=>{
 for(const [kind,amount,color]of [['income','100','income-color'],['expense','28','expense-color'],['income','0',''],['transfer','100',''],['fund_buy','100',''],['fund_adjust','100','']]){
  const f=fixture({readOperation:async()=>({kind,amount})});await f.ctx.loadTransaction('T');assert.ok(f.content.includes('<strong'+(color?' class="'+color+'"':'')+'>'+amount+'</strong>'));
 }
 const f=fixture({readRows:async table=>table==='Trans'?[{TransID:'T',TransDate:'2026-12-07',Status:0}]:[{TranstypeName:'混合明细',Currency:'CNY',AmountIn:100,AmountOut:28},{TranstypeName:'无现金变动',AmountIn:0,AmountOut:0},{TranstypeName:'待核对',AmountIn:null,AmountOut:null}]});
 vm.runInContext(modernSource,f.ctx);await f.ctx.loadTransaction('T');assert.match(f.content,/<b><span class="expense-color">−28<\/span><br><span class="income-color">\+100<\/span><\/b>/);assert.match(f.content,/<b>—<\/b>/);assert.match(f.content,/<b>待核对<\/b>/);
});
