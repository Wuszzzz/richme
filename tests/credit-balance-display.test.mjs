import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
function fixture(){const nodes=new Map(),ctx=vm.createContext({state:{refs:{AccountType:[{AccountTypeID:3,AccountTypeName:'信用卡'}]}},money:(value,currency='')=>currency+' '+Number(value).toFixed(2),esc:String,writable:()=>false,accountLogo:()=>'',tagLinkNames:()=>'',document:{querySelectorAll:()=>[]},$:id=>{if(!nodes.has(id))nodes.set(id,{});return nodes.get(id)}});for(const name of ['account-browser.js','accounts-home.js'])vm.runInContext(source(name),ctx);return {ctx,nodes}}
const card=balance=>({AccountID:'card',AccountName:'信用卡',AccountTypeID:3,Currency:'CNY',Balance:balance,BalanceLocal:balance});
test('credit debt displays positive, overpayment negative, and zero remains unsigned',()=>{
 const {ctx}=fixture();for(const [balance,expected]of [[-1000,1000],[76.92,-76.92],[0,0],[-0,0]]){const account=card(balance);assert.equal(ctx.accountBalanceDisplayValue(account),expected);assert.equal(ctx.accountBalanceDisplayText(account),'CNY '+expected.toFixed(2));assert.equal(account.Balance,balance)}
 assert.equal(ctx.accountDetailBalanceLabel(card(0)),'待还金额');assert.match(ctx.accountDetailBalanceHint(card(0)),/负数为溢缴款/);
});
test('ordinary accounts retain their original sign and missing credit values never become zero',()=>{
 const {ctx}=fixture();assert.equal(ctx.accountBalanceDisplayValue({AccountTypeID:2,Balance:-100}),-100);
 for(const value of [undefined,null,'',false,NaN,Infinity]){const account=card(value);assert.equal(ctx.accountBalanceDisplayValue(account),null);assert.equal(ctx.accountBalanceDisplayText(account),'待估值')}
 assert.equal(ctx.accountBalanceDisplayText({...card(-50),ValuationIncomplete:true}),'待估值');
});
test('credit group totals invert only after aggregation while mixed groups and net assets keep ledger signs',()=>{
 const {ctx}=fixture(),accounts=[card(-1000),{...card(76.92),AccountID:'overpaid'}],before=JSON.stringify(accounts);
 assert.equal(ctx.accountGroupAmount(accounts),'待还 CNY 923.08');assert.equal(ctx.accountGroupAmount([{...card(-2),Currency:'USD',BalanceLocal:-14.5}],true),'待还 CNY 14.50');
 assert.equal(ctx.accountGroupAmount([...accounts,{AccountTypeID:2,Currency:'CNY',Balance:2000,BalanceLocal:2000}]),'CNY 1076.92');
 const overview=ctx.assetOverviewValues({accounts,assets_summary:{valuation_complete:true}});assert.equal(overview.assets,76.92);assert.equal(overview.liabilities,1000);assert.equal(overview.net,-923.08);assert.equal(JSON.stringify(accounts),before);
});
test('account cards and sidebar use the same due sign and keep the overpayment explanation',()=>{
 const {ctx,nodes}=fixture(),account=card(76.92),catalog=new Map([['card',account]]);ctx.state.refs.Account=[account];ctx.accountBrowserView().search='';
 assert.match(ctx.accountHomeCard(account,catalog,{},false),/CNY -76\.92/);assert.match(ctx.accountHomeCard(account,catalog,{},false),/待还金额.*负数为溢缴款/);
 ctx.renderAccountBrowserGroups([account],'card');const html=nodes.get('#fundAccountGroups').innerHTML;assert.match(html,/-76\.92<small>待还 · CNY/);assert.doesNotMatch(html,/CNY -76\.92<small>/);
});
