import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/investment-price-workspace.js',import.meta.url),'utf8');

test('currency-specific curves never connect prices quoted in different currencies',()=>{
 const ctx=vm.createContext({});vm.runInContext(source,ctx);
 const rows=[{date:'2026-01-01',price:700,quote_currency:'CNY'},{date:'2026-01-02',price:101,quote_currency:'USD'},{date:'2026-01-03',price:710,quote_currency:'CNY'}];
 assert.deepEqual(Array.from(ctx.investmentChartSeries(rows,'CNY'),r=>r.price),[700,710]);assert.deepEqual(Array.from(ctx.investmentChartSeries(rows,'USD'),r=>r.price),[101]);
 const history=Array.from({length:1203},(_,i)=>({ChangeDate:'2026-01-01',CurrencyCode:i%2?'USD':'CNY',effective:1}));history.push({ChangeDate:'2026-01-01',CurrencyCode:'USD',effective:0});
 assert.equal(ctx.investmentPricesFiltered(history,{}).length,1204);assert.equal(ctx.investmentPricesFiltered(history,{currency:'USD',effective:true}).length,601);
});

test('late price history and new-price reads cannot replace another book or form',async()=>{
 for(const method of ['showInvestmentPriceHistory','investmentPriceForm'])for(const mode of ['book','form','close']){
  let current=true,resolve,opened=0;const form={isConnected:true},modal={open:true};
  const ctx=vm.createContext({state:{},$:key=>key==='#modalForm'?form:modal,investmentDefinition:()=>({family:'crypto'}),bookReadContext:()=>({root:'/books/A/native',current:()=>current}),api:()=>new Promise(r=>resolve=r),dialog:()=>opened++});vm.runInContext(source,ctx);ctx.editInvestmentPrice=()=>opened++;
  const read=ctx[method]({},'product');if(mode==='book')current=false;else if(mode==='form')form.isConnected=false;else modal.open=false;resolve({product:{},rows:[]});await read;assert.equal(opened,0);
 }
});

test('late investment chart data cannot draw into another book or replacement modal',async()=>{
 for(const mode of ['book','form']){
  let current=true,resolve,draws=0;const form={isConnected:true,elements:{start:{value:''},end:{value:'2026-12-05'}},querySelector:()=>({})},nodes={'#modalForm':form,'#modal':{classList:{add(){}}},'#investmentChartClose':{},'#investmentChartHistory':{},'#fundNAVGraph':{innerHTML:'new graph'},'#modalError':{}};
  const ctx=vm.createContext({state:{},URLSearchParams,$:k=>nodes[k],investmentDefinition:()=>({family:'security',title:'证券'}),bookReadContext:()=>({root:'/books/A/native',current:()=>current}),api:()=>new Promise(r=>resolve=r),dialog(){},input:()=>'',today:()=> '2026-12-05',requestModalClose(){},drawFundNAV(){draws++}});vm.runInContext(source,ctx);
  const read=ctx.investmentPriceChart({},'product');if(mode==='book')current=false;else form.isConnected=false;resolve({rows:[{date:'2026-01-01',price:3}]});await read;assert.equal(draws,0);assert.equal(nodes['#fundNAVGraph'].innerHTML,'new graph');
 }
});
