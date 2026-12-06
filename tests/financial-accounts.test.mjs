import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
function context(){
 const state={workflows:[{kind:'wealth_adjust'},{kind:'money_adjust'}],user:{id:'U'},book:{id:'B'},refs:{Account:[],AccountType:[],Fund:[],BankProduct:[]}};
 const ctx=vm.createContext({state,money:(value,currency='')=>currency+' '+Number(value).toFixed(2)});
 vm.runInContext(source('account-browser.js'),ctx);vm.runInContext(source('wealth-workspace.js'),ctx);
 return ctx;
}
test('account groups follow the original parent metadata and keep all finance types together',()=>{
 const ctx=context(),schema=JSON.parse(readFileSync(new URL('../server-go/internal/pixiucore/schema.json',import.meta.url),'utf8'));
 const types=schema.seeds.AccountType,accounts=types.filter(t=>t.AccountTypeID>0).map(t=>({AccountID:String(t.AccountTypeID),AccountTypeID:t.AccountTypeID}));
 const groups=ctx.accountDisplayGroups(accounts,types),finance=groups.find(g=>g.key==='Finance');
 assert.equal(finance.name,'金融投资');assert.deepEqual(Array.from(finance.accounts,a=>a.AccountTypeID),[8,9,10,14,15,20,24,66]);
 assert.equal(groups.flatMap(g=>g.accounts).length,accounts.length);
});
test('account browser preferences are isolated by book and user',()=>{
 const ctx=context(),first=ctx.accountBrowserView();first.search='基金';first.collapsed.Finance=true;
 ctx.state.book.id='copy';assert.equal(ctx.accountBrowserView().search,'');ctx.state.book.id='B';assert.equal(ctx.accountBrowserView(),first);
 ctx.state.user.id='other';assert.equal(ctx.accountBrowserView().collapsed.Finance,undefined);
});
test('mixed currencies sum converted balances and missing valuations never become zero',()=>{
 const ctx=context(),rows=[{Currency:'CNY',Balance:10.10,BalanceLocal:10.10},{Currency:'USD',Balance:2,BalanceLocal:14.25}];
 assert.equal(ctx.accountGroupAmount(rows),'CNY 24.35');assert.equal(ctx.accountGroupAmount([{Currency:'USD',Balance:2,BalanceLocal:14.25}]),'USD 2.00');
 assert.equal(ctx.accountGroupAmount([{Currency:'USD',Balance:2}],true),'待估值');assert.equal(ctx.accountGroupAmount([{...rows[0],ValuationIncomplete:true}]),'待估值');
});
test('wealth totals separate available cash from holdings without counting income twice',()=>{
 const ctx=context(),rows=[{principal:100.10,income:10.01},{principal:20.20,income:-2.02}];
 const summary=JSON.parse(JSON.stringify(ctx.wealthSummary(rows,{Balance:200.30})));
 assert.deepEqual(summary,{principal:120.30,income:7.99,total:200.30,cash:80});
 assert.equal(ctx.wealthSummary(rows,{ValuationIncomplete:true,Balance:200.30}).cash,null);
});
test('closed and unused products remain available for repurchase and holding filters do not change totals',()=>{
 const ctx=context();ctx.state.refs.BankProduct=[{BankProductID:'new',BankProductCode:'001',BankProductName:'新产品'},{BankProductID:'BANKPRODUCT000',BankProductName:'无产品'},{BankProductID:'hidden',isHide:1}];
 const rows=ctx.wealthHoldings({AccountTypeID:15},{holdings:[{object_id:'held',code:'003',principal:100,income:2},{object_id:'closed',code:'002',principal:0,income:5}]});
 assert.deepEqual(Array.from(ctx.wealthVisibleHoldings(rows,{held:false,sort:'code'}),r=>r.object_id),['new','closed','held']);
 assert.deepEqual(Array.from(ctx.wealthVisibleHoldings(rows,{held:true}),r=>r.object_id),['held']);assert.equal(ctx.wealthSummary(rows,{Balance:100}).income,7);
 assert.equal(rows[0].object_id,'held');
});
test('wealth cash choices allow own funds but exclude other wealth accounts and currency mismatches',()=>{
 const ctx=context();ctx.state.refs.Account=[{AccountID:'own',AccountTypeID:15,Currency:'CNY'},{AccountID:'other',AccountTypeID:15,Currency:'CNY'},{AccountID:'cash',AccountTypeID:2,Currency:'CNY'},{AccountID:'usd',AccountTypeID:2,Currency:'USD'},{AccountID:'closed',AccountTypeID:2,Currency:'CNY',isWriteoff:1}];
 assert.deepEqual(Array.from(ctx.wealthTradeCashAccounts('own'),row=>row.AccountID),['own','cash']);
 assert.deepEqual(Array.from(ctx.wealthTradeCashAccounts('own','closed'),row=>row.AccountID),['own','cash','closed']);
});

test('older servers do not advertise unsupported self cash or amount adjustment actions',()=>{
 const ctx=context();ctx.state.refs.Account=[{AccountID:'own',AccountTypeID:20,Currency:'CNY'},{AccountID:'bank',AccountTypeID:2,Currency:'CNY'}];
 assert.equal(ctx.wealthAmountAdjustmentsAvailable(20),true);ctx.state.workflows=[];
 assert.equal(ctx.wealthAmountAdjustmentsAvailable(20),false);assert.deepEqual(Array.from(ctx.wealthTradeCashAccounts('own'),row=>row.AccountID),['bank']);
});

test('dividend destination toggles preserve payout choices and apply the switched account default',()=>{
 const ctx=context(),field=value=>({value,dataset:{},handlers:[],addEventListener(type,fn){this.handlers.push(fn)},dispatchEvent(event){for(const fn of this.handlers)fn(event)}}),account=field('own'),cash=field(''),dividend=field('false'),label={hidden:false,classList:{toggle(name,on){label.hidden=on}}};
 cash.closest=()=>label;Object.defineProperty(cash,'innerHTML',{set(options){cash.value=options.rows.some(row=>row.AccountID===options.selected)?options.selected:''}});
 ctx.workflowOptions=(rows,key,title,selected)=>({rows,selected});ctx.Event=class{constructor(type){this.type=type}};
 ctx.state.refs.Account=[{AccountID:'own',AccountTypeID:15,Currency:'CNY'},{AccountID:'second',AccountTypeID:15,Currency:'CNY'},{AccountID:'bank',AccountTypeID:2,Currency:'CNY'},{AccountID:'manual',AccountTypeID:1,Currency:'CNY'}];ctx.state.refs.BankFinanc=[{AccountID:'own',FundAccountID:'bank'},{AccountID:'second',FundAccountID:'second'}];
 ctx.bindWealthTradeCash({elements:{account_id:account,to_account_id:cash,reinvest:dividend}});assert.equal(cash.value,'bank');
 cash.value='manual';cash.dispatchEvent({type:'change'});dividend.value='true';dividend.dispatchEvent({type:'change'});assert.equal(cash.value,'own');assert.equal(cash.disabled,true);assert.equal(label.hidden,true);
 dividend.value='false';dividend.dispatchEvent({type:'change'});assert.equal(cash.value,'manual');assert.equal(cash.disabled,false);assert.equal(label.hidden,false);
 dividend.value='true';dividend.dispatchEvent({type:'change'});account.value='second';account.dispatchEvent({type:'change'});assert.equal(cash.value,'second');dividend.value='false';dividend.dispatchEvent({type:'change'});assert.equal(cash.value,'second');
});

test('statement review names and templates make reinvestment explicit for both amount-based families',()=>{
 const ctx=context();ctx.operationNames={wealth_dividend:'理财分红',money_dividend:'货币基金收益'};vm.runInContext(source('statement-wizard.js'),ctx);
 for(const [family,kind]of [['wealth','wealth_dividend'],['money','money_dividend']]){assert.match(ctx.statementOperationName({kind,reinvest:true}),/红利再投/);assert.doesNotMatch(ctx.statementOperationName({kind}),/红利再投/);assert.ok(ctx.statementTemplateHeaders(family).includes('红利再投'))}
});

test('investment reports use money units for amount holdings and hide unsupported report entries',()=>{
 const ctx=context();ctx.investmentQuantity=row=>String(row.quantity_exact??row.quantity);ctx.esc=String;ctx.state.workflowFeatures={amount_investment_reports:true};
 vm.runInContext(source('investment-report.js'),ctx);vm.runInContext(source('report-center.js'),ctx);
 assert.equal(ctx.investmentReportChange({amount_change:-50,currency:'CNY'}),'CNY -50.00');assert.equal(ctx.investmentReportChange({quantity_exact:'0.00000000000000000001'}),'0.00000000000000000001');
 assert.ok(ctx.investmentReportFamilyChoices().some(([key])=>key==='money'));assert.match(ctx.reportCenterHTML(),/理财收益与本金/);ctx.state.workflowFeatures={};assert.ok(!ctx.investmentReportFamilyChoices().some(([key])=>key==='wealth'));assert.doesNotMatch(ctx.reportCenterHTML(),/理财收益与本金/);
});
