import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

function context(){
 const ctx=vm.createContext({state:{book:{currency:'CNY'},refs:{AccountType:[]}},yen:value=>value==null?'—':'¥'+Number(value).toFixed(2)});
 for(const name of ['account-browser.js','modern.js'])vm.runInContext(readFileSync(new URL('../web/'+name,import.meta.url),'utf8'),ctx);
 // Use the actual formatter dependency as in the application.
 vm.runInContext(readFileSync(new URL('../web/number-format.js',import.meta.url),'utf8'),ctx);
 return ctx;
}
const row=(id,amount,extra={})=>({AccountID:id,AccountTypeID:1,Currency:'CNY',BalanceLocal:amount,...extra});
const plain=value=>JSON.parse(JSON.stringify(value));

test('incomplete totals separate confirmed accounts from unknown investments and excluded projects',()=>{
 const ctx=context(),data={assets_summary:{valuation_complete:false,assets:9999,liabilities:9999,net:9999},accounts:[
  row('cash',101.01),row('usd',14.5,{Currency:'USD',Balance:2}),row('credit',-25.01,{AccountTypeID:3}),
  row('fund',9999,{AccountTypeID:10,ValuationIncomplete:true}),row('hidden',1.02,{isHide:1}),
  row('excluded',100000,{AccountTypeID:10,isInvestment:1,ValuationIncomplete:true}),row('system',9,{AccountTypeID:0}),row('deleted',55,{isDeleted:1})
 ]};
 const before=JSON.stringify(data),out=plain(ctx.assetOverviewValues(data));
 assert.deepEqual(out,{complete:false,assets:null,liabilities:null,net:null,knownAssets:116.53,knownLiabilities:25.01,knownNet:91.52,missing:1});
 assert.equal(JSON.stringify(data),before);
});

test('confirmed zero and converted foreign balances are summed in local currency by cents',()=>{
 const ctx=context(),data={assets_summary:{valuation_complete:true},accounts:[row('cash',0.1),row('second',0.2),row('usd',14.5,{Currency:'USD',Balance:2}),row('debt',-0.3,{AccountTypeID:3}),row('zero',0,{AccountTypeID:10})]};
 assert.deepEqual(plain(ctx.assetOverviewValues(data)),{complete:true,assets:14.8,liabilities:0.3,net:14.5,knownAssets:14.8,knownLiabilities:0.3,knownNet:14.5,missing:0});
 data.accounts=[row('zero',0,{AccountTypeID:10})];assert.equal(ctx.assetOverviewValues(data).net,0);
});

test('account warnings and absent conversion amounts cannot silently become confirmed zero',()=>{
 const ctx=context();
 for(const value of [null,undefined,'',false,Infinity,NaN]){
  const out=ctx.assetOverviewValues({accounts:[row('unknown',value),row('cash',10)]});
  assert.equal(out.complete,false);assert.equal(out.net,null);assert.equal(out.missing,1);assert.equal(out.knownNet,10);
 }
 const out=ctx.assetOverviewValues({assets_summary:{valuation_complete:true},accounts:[row('fx',500),row('cash',10)],valuation_warnings:[{account_id:'fx',reason:'缺少汇率'}]});
 assert.equal(out.complete,false);assert.equal(out.knownNet,10);assert.equal(out.missing,1);
});

test('legacy unlocated valuation warnings do not expose an uncertain subtotal as confirmed',()=>{
 const ctx=context(),summary={valuation_complete:false,assets:9999,liabilities:0,net:9999};
 for(const data of [{assets_summary:summary},{assets_summary:summary,accounts:[row('unlocated',9999)]}]){
  const out=ctx.assetOverviewValues(data);assert.equal(out.net,null);assert.equal(out.knownNet,null);assert.equal(out.complete,false);
  const html=ctx.assetOverviewCards(data);assert.doesNotMatch(html,/9999|9,999|已确认/);assert.match(html,/部分账户待估值/);
 }
 assert.equal(ctx.assetOverviewValues({assets_summary:{assets:5,liabilities:1,net:4,valuation_complete:true}}).net,4);
});

test('account summary renders pending totals and private confirmed amounts as distinct values',()=>{
 const ctx=context(),data={assets_summary:{valuation_complete:false,net:9999},accounts:[row('cash',100),row('fund',9999,{ValuationIncomplete:true})]};
 const html=ctx.assetOverviewCards(data);
 assert.equal((html.match(/<strong class="private-amount">待估值<\/strong>/g)||[]).length,3);
 assert.match(html,/已确认 <b class="private-amount">¥100.00<\/b>/);assert.doesNotMatch(html,/9999|9,999/);
 assert.match(html,/1 个计入资产的账户待估值/);
 const complete=ctx.assetOverviewCards({accounts:[row('zero',0)],assets_summary:{valuation_complete:true}});
 assert.doesNotMatch(complete,/待估值|已确认/);assert.equal((complete.match(/¥0.00/g)||[]).length,3);
});

test('dashboard asset card uses an explicit unknown value while genuine zero remains monetary',()=>{
 const ctx=context();
 assert.match(ctx.metric('净资产','asset',null,'已确认净额 ¥100.00','yellow','accounts','待估值'),/kpi-value private-amount unconfigured">待估值/);
 assert.match(ctx.metric('净资产','asset',0,'','yellow','accounts','待估值'),/>¥0.00<\/div>/);
 const overflow=ctx.assetOverviewValues({accounts:[row('first',4e13),row('second',4e13),row('third',4e13)]});
 assert.equal(overflow.complete,false);assert.equal(overflow.net,null);assert.equal(overflow.knownNet,null);
});
