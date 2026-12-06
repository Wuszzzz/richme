import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

const source=readFileSync(new URL('../web/fund-market.js',import.meta.url),'utf8');
const quote=(estimate=null,status='unavailable')=>({fund:{FundID:'F1'},quote:{code:'161725',name:'来源<基金>',published:{date:'2026-01-05',price:1.2},published_change_percent:0,estimate,fetched_at:'2026-01-06T02:05:00Z'},estimate_status:status,checked_at:'2026-01-06T02:05:01Z'});
function harness(){
 let current=true;const calls=[],pending=[],exports=[],timers=[],errors={textContent:''},nodes=new Map(),node=key=>{if(!nodes.has(key))nodes.set(key,{innerHTML:'',disabled:false,onclick:null});return nodes.get(key)};
 const form={isConnected:true,elements:{market_fund:{value:'F1'}},querySelector:node},modal={open:true,classList:{add(){}}};
 const scope=vm.createContext({Date,Intl,Number,setTimeout:fn=>timers.push(fn),state:{workflowFeatures:{fund_market_reference:true},refs:{Fund:[{FundID:'F1',FundCode:'161725',FundName:'一',FundTypeID:1},{FundID:'F2',FundCode:'005827',FundName:'二',FundTypeID:1}]}},$:key=>key==='#modalForm'?form:key==='#modal'?modal:errors,esc:value=>String(value).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;'),formatDisplayNumber:(value,min,max)=>Number(value).toLocaleString('en-US',{minimumFractionDigits:min,maximumFractionDigits:max}),select:()=>'',opt:()=>'',dialog(){},bookReadContext:()=>({root:'/books/A/native',current:()=>current}),requestModalClose(){modal.open=false},notice(){},api:path=>{calls.push(path);return new Promise((resolve,reject)=>pending.push({resolve,reject}))},exportRowsCSV:async(...args)=>exports.push(args)});
 vm.runInContext(source,scope);return {scope,form,modal,nodes,errors,calls,pending,exports,timers,switchBook(){current=false}};
}

test('absent estimates stay blank, retain true zero growth and escape provider names',()=>{
 const {scope}=harness(),result=quote(),html=scope.fundMarketReferenceHTML(result,100,100);
 assert.match(html,/暂无盘中估值/);assert.match(html,/来源&lt;基金&gt;/);assert.match(html,/0\.00%/);assert.match(html,/不据此计算账户金额/);
 const row=scope.fundMarketExportRow(result,100,100);assert.equal(row.estimate_price,'');assert.equal(row.estimate_change_percent,'');assert.equal(row.estimate_at,'');assert.equal(row.published_price,1.2);assert.equal(row.published_change_percent,0);
});
test('fresh, delayed, historical, superseded and expired estimates keep their explicit status',()=>{
 const {scope}=harness(),estimate={price:1.224,change_percent:2,at:'2026-01-06T10:00:00+08:00'};
 for(const [key,label]of [['available','盘中参考估值'],['delayed','当日较早估值'],['outdated','历史估值'],['superseded','已发布正式净值']]){
  const result=quote(estimate,key);assert.equal(scope.fundMarketEstimateState(result,100,100).name,label);assert.equal(scope.fundMarketExportRow(result,100,100).estimate_status,label);
 }
 assert.equal(scope.fundMarketEstimateState(quote(estimate,'available'),100,300101).key,'expired');assert.equal(scope.fundMarketTime(estimate.at),'2026/01/06 10:00:00');
});
test('late responses cannot replace another fund or a closed/replaced/book-switched dialog',async()=>{
 const a=harness(),first=a.scope.showFundMarketReference('F1');assert.equal(a.calls.length,1);
 a.form.elements.market_fund.value='F2';const second=a.form.elements.market_fund.onchange();const next=quote();next.quote.name='第二只基金';next.quote.code='005827';a.pending[1].resolve(next);await second;
 a.pending[0].resolve(quote());await first;assert.match(a.nodes.get('[data-fund-market-result]').innerHTML,/第二只基金/);assert.doesNotMatch(a.nodes.get('[data-fund-market-result]').innerHTML,/来源&lt;基金/);
 for(const stop of [h=>h.switchBook(),h=>h.form.isConnected=false,h=>h.modal.open=false]){
  const h=harness(),reading=h.scope.showFundMarketReference('F1');stop(h);const before=h.nodes.get('[data-fund-market-result]').innerHTML;h.pending[0].resolve(quote());await reading;assert.equal(h.nodes.get('[data-fund-market-result]').innerHTML,before);
 }
});
test('read-only reference prevents duplicate refresh and Enter writes, supports failure retry and snapshot export',async()=>{
 const a=harness(),opening=a.scope.showFundMarketReference('F1');a.nodes.get('[data-fund-market-reload]').onclick();assert.equal(a.calls.length,1);
 let prevented=false;a.form.onsubmit({preventDefault(){prevented=true}});assert.equal(prevented,true);assert.equal(a.calls.length,1);
 a.pending[0].reject(Object.assign(Error('changed'),{status:409}));await opening;assert.match(a.errors.textContent,/资料已修改/);assert.equal(a.nodes.get('[data-fund-market-export]').disabled,true);
 const retry=a.nodes.get('[data-fund-market-reload]').onclick();a.pending[1].resolve(quote());await retry;assert.equal(a.nodes.get('[data-fund-market-export]').disabled,false);await a.nodes.get('[data-fund-market-export]').onclick();
 assert.equal(a.exports.length,1);assert.equal(a.exports[0][0][0].estimate_price,'');assert.equal(a.exports[0][0][0].published_price,1.2);assert.equal(a.exports[0][0][0].estimate_status,'暂无盘中估值');assert.ok(a.calls.every(path=>path.startsWith('/books/A/native/funds/')&&path.endsWith('/market-reference')));
});
test('old backends and books without supported fund codes cannot open a market request',async()=>{
 const a=harness();a.scope.state.workflowFeatures={};await a.scope.showFundMarketReference('F1');assert.equal(a.calls.length,0);a.scope.state.workflowFeatures.fund_market_reference=true;a.scope.state.refs.Fund=[{FundID:'old',FundCode:'NONUMERIC',FundTypeID:1}];await a.scope.showFundMarketReference();assert.equal(a.calls.length,0);
});

test('the freshness timer stops after closing the dialog',async()=>{
 const a=harness(),opening=a.scope.showFundMarketReference('F1');a.pending[0].resolve(quote({price:1.224,change_percent:2,at:'2026-01-06T10:00:00+08:00'},'available'));await opening;assert.equal(a.timers.length,1);a.scope.Date=class extends Date{static now(){return Date.now()+300001}};a.timers[0]();assert.match(a.nodes.get('[data-fund-market-result]').innerHTML,/请刷新行情/);assert.equal(a.timers.length,2);a.modal.open=false;a.timers[1]();assert.equal(a.timers.length,2);
});
