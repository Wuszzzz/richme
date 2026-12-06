import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=file=>readFileSync(new URL('../web/'+file,import.meta.url),'utf8');
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve}};
function core(){const scope=vm.createContext({URLSearchParams,Date,Intl,esc:String,today:()=> '2026-03-31'});vm.runInContext(source('number-format.js')+'\n'+source('price-chart.js'),scope);return scope}

test('month ranges clamp month-end and leap-day dates without drifting into the next month',()=>{
 const s=core();assert.equal(s.priceChartRange(1,'2026-03-31').start,'2026-02-28');assert.equal(s.priceChartRange(1,'2024-03-31').start,'2024-02-29');assert.equal(s.priceChartRange(12,'2024-02-29').start,'2023-02-28');assert.equal(s.priceChartRange(3,'2026-01-31').start,'2025-10-31');assert.equal(s.priceChartRange(0,'2026-03-31').start,'');for(const date of ['2025-02-29','2026-04-31','2026-3-31','invalid'])assert.equal(s.priceChartDate(date),false);
});
test('small and precise prices never become a rounded zero in curve readouts',()=>{
 const s=core();for(const [value,text]of [[0,'0'],[0.00000001,'0.00000001'],[0.00000000000123456789,'0.00000000000123456789'],[123456789.12345678,'123,456,789.12345678']])assert.equal(s.priceChartValue(value),text);assert.equal(s.priceChartValue(1e-25),'1e-25');assert.equal(s.priceChartValue(null),'—');
});
test('decimal differences avoid binary arithmetic tails and axis labels stay readable for tiny prices',()=>{
 const s=core();for(const [left,right,expected]of [[.3,.1,'0.2'],[1.9,1.23456789,'0.66543211'],[1e-8,2e-8,'-0.00000001'],[0,0,'0'],[1000000000.01,0,'1,000,000,000.01']])assert.equal(s.priceChartDifference(left,right),expected);assert.equal(s.priceChartAxisValue(.00000002),'2e-8');assert.equal(s.priceChartAxisValue(123456789),'1.2346e+8');
});
test('history validation retains zero, sorts dates and rejects corrupt or ambiguous data',()=>{
 const s=core(),rows=s.preparePriceChart([{date:'2026-01-02',price:0},{date:'2026-01-01',price:'1.23456789'}]);assert.deepEqual(Array.from(rows,r=>r.price),[1.23456789,0]);for(const rows of [[{date:'2026-02-30',price:1}],[{date:'2026-01-01',price:null}],[{date:'2026-01-01',price:-1}],[{date:'2026-01-01',price:Infinity}],[{date:'2026-01-01',price:1},{date:'2026-01-01',price:2}]])assert.throws(()=>s.preparePriceChart(rows));const currencies=s.preparePriceChart([{date:'2026-01-01',price:700,quote_currency:'CNY'},{date:'2026-01-01',price:100,quote_currency:'USD'}]);assert.equal(currencies.length,2);
});
test('single-day and constant-price curves have visible finite coordinates and zero-baseline returns stay unknown',()=>{
 const s=core();for(const values of [[0],[0,0],[1.23],[1.23,1.23],[1e-8,2e-8]]){const rows=values.map((price,i)=>({date:'2026-01-0'+(i+1),price})),plot=s.priceChartPlot(rows);assert.ok(plot.points.every(p=>Number.isFinite(p.x)&&Number.isFinite(p.y)));if(values.every(v=>v===values[0]))assert.ok(plot.points[0].y>plot.top&&plot.points[0].y<=plot.bottom)}const summary=s.priceChartSummary([{date:'2026-01-01',price:0},{date:'2026-01-02',price:2}]);assert.equal(summary.rate,null);assert.equal(summary.change,2);
});
test('long curves keep all dates selectable and sampled line preserves local extrema',()=>{
 const s=core(),rows=Array.from({length:20000},(_,i)=>({date:new Date(Date.UTC(1950,0,i+1)).toISOString().slice(0,10),price:i===12345?9000:i===9876?0:1})),plot=s.priceChartPlot(rows);assert.equal(plot.points.length,20000);assert.ok(plot.line.length<=1762);assert.ok(plot.line.includes(plot.points[12345]));assert.ok(plot.line.includes(plot.points[9876]));assert.equal(s.priceChartNearest(rows,rows[19999].date),19999);assert.equal(s.priceChartNearest(rows,'1949-01-01'),0);assert.equal(s.priceChartNearest(rows,'2099-01-01'),19999);
});

function flow({currencies=false}={}){
 const scope=core(),nodes=new Map(),exports=[],draws=[],calls=[],ranges=['1','3','12','0'].map(range=>({dataset:{priceRange:range},classList:{toggle(){}},setAttribute(){}}));let current=true,request=async()=>({rows:[{date:'2026-01-01',price:1},{date:'2026-03-31',price:2}],source:'账本资料'});
 const node=key=>{if(!nodes.has(key))nodes.set(key,{disabled:false,textContent:'',value:'',classList:{add(){},toggle(){}},setAttribute(){},get innerHTML(){return this.html||''},set innerHTML(value){this.html=value;if(key==='currency'){const selected=String(value).match(/value="([^"]*)" selected/);this.value=selected?.[1]||String(value).match(/value="([^"]*)"/)?.[1]||''}}});return nodes.get(key)};
 const form={isConnected:true,elements:{},querySelector:key=>node(key),querySelectorAll:selector=>selector==='[data-price-range]'?ranges:[]},modal={open:true,classList:{add(){}}};
 Object.assign(scope,{state:{user:{id:'alice'},book:{id:'A'}},$:key=>key==='#modalForm'?form:key==='#modal'?modal:node(key),bookReadContext:()=>({root:'/books/A/native',current:()=>current}),writable:()=>true,notice(){},requestModalClose(){modal.open=false},select:(name,label,options)=>'<select name="'+name+'">'+options+'</select>',opt:(value,label,selected)=>'<option value="'+value+'"'+(selected?' selected':'')+'>'+label+'</option>',input:(name,label,value)=>'<input name="'+name+'" value="'+value+'">',dialog(_title,html){for(const match of html.matchAll(/<input name="([^"]+)" value="([^"]*)">/g))form.elements[match[1]]={value:match[2]};form.elements.chart_product={value:'F1'};if(currencies)form.elements.chart_currency=node('currency')},api:async path=>{calls.push(path);return request(path)},drawFundNAV:(rows,kind,options)=>draws.push({rows:[...rows],kind,options}),exportRowsCSV:(...args)=>exports.push(args)});
 const options={family:currencies?'crypto':'fund',title:currencies?'数字货币价格':'基金净值',productLabel:'产品',kind:currencies?'price':'nav',products:[{id:'F1',code:'001',name:'一'},{id:'F2',code:'002',name:'二'}],currencies,preferredCurrency:'CNY',endpoint:id=>'/funds/'+id+'/nav-history',history(){},edit(){}};
 return {scope,form,modal,node,ranges,options,calls,draws,exports,request:fn=>request=fn,switchBook(){current=false}};
}

test('late curves cannot overwrite a changed period, product, login context, closed or replaced form',async()=>{
 for(const change of ['range','product','book','close','form']){
  const h=flow(),entered=deferred(),release=deferred();let count=0;h.request(async()=>{if(++count===1){entered.resolve();await release.promise;return {rows:[{date:'2026-01-01',price:99}]}}return {rows:[{date:'2026-03-31',price:2}]}});const loading=h.scope.showHistoricalPriceChart(h.options);await entered.promise;
  if(change==='range')await h.ranges[0].onclick();if(change==='product'){h.form.elements.chart_product.value='F2';await h.form.elements.chart_product.onchange()}if(change==='book')h.switchBook();if(change==='close')h.modal.open=false;if(change==='form')h.form.isConnected=false;release.resolve();await loading;
  assert.equal(h.draws.length,['range','product'].includes(change)?1:0);if(h.draws.length)assert.equal(h.draws[0].rows[0].price,2);
 }
});
test('invalid ranges clear stale curves, block export and allow retry without issuing invalid requests',async()=>{
 const h=flow();await h.scope.showHistoricalPriceChart(h.options);h.form.elements.start.value='2026-04-01';await h.form.elements.start.onchange();assert.equal(h.calls.length,1);assert.equal(h.node('#priceChartExport').disabled,true);assert.match(h.node('#modalError').textContent,/日期/);h.form.elements.start.value='2026-03-01';await h.node('#priceChartReload').onclick();assert.equal(h.calls.length,2);assert.equal(h.node('#priceChartExport').disabled,false);
});
test('currency switching separates curves and every filtered original row is exported',async()=>{
 const h=flow({currencies:true}),rows=Array.from({length:1203},(_,i)=>({date:new Date(Date.UTC(2020,0,i+1)).toISOString().slice(0,10),price:i+1,quote_currency:i%2?'USD':'CNY'}));h.request(async()=>({rows,offline:true}));await h.scope.showHistoricalPriceChart(h.options);assert.equal(h.draws.at(-1).rows.length,602);assert.equal(h.draws.at(-1).options.offline,true);assert.ok(h.draws.at(-1).rows.every(row=>row.quote_currency==='CNY'));h.form.elements.chart_currency.value='USD';h.form.elements.chart_currency.onchange({target:{value:'USD'}});assert.equal(h.draws.at(-1).rows.length,601);h.node('#priceChartExport').onclick();assert.equal(h.exports[0][0].length,601);assert.ok(h.exports[0][0].every(row=>row.currency==='USD'));assert.match(h.node('#priceChartSource').textContent,/未作汇率换算/);
});
test('period choices survive reopening per user book and product without leaking to another identity',async()=>{
 const h=flow();await h.scope.showHistoricalPriceChart(h.options);await h.ranges[0].onclick();assert.equal(h.form.elements.start.value,'2026-02-28');await h.scope.showHistoricalPriceChart(h.options);assert.equal(h.form.elements.start.value,'2026-02-28');h.scope.state.user.id='bob';await h.scope.showHistoricalPriceChart(h.options);assert.equal(h.form.elements.start.value,'2025-12-31');h.scope.state.user.id='alice';h.scope.state.book.id='B';await h.scope.showHistoricalPriceChart(h.options);assert.equal(h.form.elements.start.value,'2025-12-31');
});
test('switching the product in a curve persists it for reopening within the same user and book',async()=>{
 const h=flow();await h.scope.showHistoricalPriceChart(h.options);h.form.elements.chart_product.value='F2';await h.form.elements.chart_product.onchange();await h.scope.showHistoricalPriceChart(h.options);assert.ok(h.calls.at(-1).includes('/funds/F2/'));h.scope.state.user.id='bob';await h.scope.showHistoricalPriceChart(h.options);assert.ok(h.calls.at(-1).includes('/funds/F1/'));
});
