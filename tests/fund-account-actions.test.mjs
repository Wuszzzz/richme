import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/fund-workspace.js',import.meta.url),'utf8');
function fixture(writable=true){const events={},menu={open:true,addEventListener:(name,fn)=>events[name]=fn,querySelector:()=>({focus(){menu.focused=true}})};const ctx=vm.createContext({state:{workflowFeatures:{fund_market_reference:true}},writable:()=>writable,$:()=>menu});vm.runInContext(source,ctx);return {ctx,menu,events}}
test('read-only fund actions expose viewing and exports while excluding financial and configuration writes',()=>{
 const {ctx}=fixture(false),html=ctx.fundAccountActionsHTML({isHide:1,isInvestment:0});
 for(const id of ['fundManage','fundMarketReference','fundNAVChart','fundInvestmentReport','fundExportHoldings','fundExportTransactions'])assert.match(html,new RegExp('id="'+id+'"'));
 for(const id of ['fundXiaoBeiImport','fundImport','fundEditAccount','fundDeleteAccount','fundCashAdjust','fundHoldAdjust','fundRefreshNAV','fundCostMethod'])assert.doesNotMatch(html,new RegExp('id="'+id+'"'));
 assert.doesNotMatch(html,/data-fund-trade/);assert.equal(ctx.fundAccountQuickActionsHTML(),'');assert.match(html,/id="fundHideAccount" checked disabled/);assert.match(html,/id="fundIncludeAssets" checked disabled/);
});
test('the collapsed account menu retains each operation once and uses the requested sync name',()=>{
 const {ctx}=fixture(),html=ctx.fundAccountActionsHTML({}),ids=[...html.matchAll(/id="([^"]+)"/g)].map(m=>m[1]);assert.equal(new Set(ids).size,ids.length);assert.match(html,/小贝基金持仓同步/);assert.doesNotMatch(html,/<details[^>]*\bopen\b/);assert.doesNotMatch(html,/data-fund-trade/);const quick=ctx.fundAccountQuickActionsHTML();assert.equal((quick.match(/data-fund-trade=/g)||[]).length,6);assert.match(quick,/fundMoreOperations/);
});
test('choosing an action closes the menu and Escape restores focus without changing account settings',()=>{
 const {ctx,menu,events}=fixture();ctx.bindFundAccountActions();events.click({target:{closest:()=>null}});assert.equal(menu.open,true);events.click({target:{closest:()=>({})}});assert.equal(menu.open,false);menu.open=true;let prevented=0;events.keydown({key:'Escape',preventDefault(){prevented++},stopPropagation(){}});assert.equal(menu.open,false);assert.equal(menu.focused,true);assert.equal(prevented,1);
});
