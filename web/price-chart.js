'use strict';

function priceChartDate(value){
 if(!/^\d{4}-\d{2}-\d{2}$/.test(value))return false;
 const [year,month,day]=value.split('-').map(Number),date=new Date(value+'T00:00:00Z');
 return year>=1900&&year<=2099&&date.getUTCFullYear()===year&&date.getUTCMonth()===month-1&&date.getUTCDate()===day;
}
function priceChartRange(months,end=today()){
 if(!priceChartDate(end))throw Error('日期无效');
 if(!months)return {start:'',end};
 const [year,month,day]=end.split('-').map(Number),target=new Date(Date.UTC(year,month-1-months,1)),last=new Date(Date.UTC(target.getUTCFullYear(),target.getUTCMonth()+1,0)).getUTCDate();
 target.setUTCDate(Math.min(day,last));return {start:target.toISOString().slice(0,10),end};
}
function priceChartValue(value){
 const number=Number(value);if(value==null||value===''||!Number.isFinite(number))return '—';
 if(number!==0&&Math.abs(number)<1e-20)return String(number);
 return formatDisplayNumber(number,0,20);
}
function priceChartDifference(left,right){
 const parts=value=>{const [base,exponent='0']=String(value).toLowerCase().split('e'),[whole,fraction='']=base.split('.');return {digits:BigInt(whole+fraction),places:fraction.length-Number(exponent)}};
 const a=parts(left),b=parts(right),places=Math.max(a.places,b.places,0),difference=a.digits*10n**BigInt(places-a.places)-b.digits*10n**BigInt(places-b.places),absolute=difference<0n?-difference:difference,text=absolute.toString().padStart(places+1,'0'),whole=places?text.slice(0,-places):text,fraction=places?text.slice(-places).replace(/0+$/,''):'';
 return (difference<0n?'-':'')+groupNumberText(whole)+(fraction?'.'+fraction:'');
}
function priceChartAxisValue(value){const n=Number(value);return n!==0&&(Math.abs(n)<.000001||Math.abs(n)>=10000000)?n.toExponential(4).replace(/\.?(0+)(?=e)/,''):priceChartValue(Number(n.toPrecision(7)))}
function preparePriceChart(rows){
 if(!Array.isArray(rows)||rows.length>100000)throw Error('历史价格记录不完整，请缩小日期范围重试');
 const dates=new Set();
 return rows.map(row=>{
  if(!row||!priceChartDate(row.date)||row.price==null||row.price===''||!Number.isFinite(Number(row.price))||Number(row.price)<0||Number(row.price)>1e12)throw Error('历史价格包含无效日期或价格，请先核对历史记录');
  const currency=row.quote_currency==null?'':String(row.quote_currency),key=row.date+':'+currency;
  if(dates.has(key))throw Error('同一日期有多条生效价格，请联网核对历史记录');dates.add(key);
  return {...row,price:Number(row.price),quote_currency:currency};
 }).sort((a,b)=>a.date.localeCompare(b.date)||a.quote_currency.localeCompare(b.quote_currency));
}
function priceChartSummary(rows){
 if(!rows.length)return null;
 let min=rows[0],max=rows[0];for(const row of rows){if(row.price<min.price)min=row;if(row.price>max.price)max=row}
 const first=rows[0],last=rows.at(-1),change=last.price-first.price;
 return {first,last,min,max,change,rate:first.price>0?change/first.price*100:null,count:rows.length};
}
function priceChartPlot(rows){
 const summary=priceChartSummary(rows);if(!summary)return null;
 let low=summary.min.price,high=summary.max.price;
 if(low===high){const padding=low===0?1:Math.abs(low)*.02;low=Math.max(0,low-padding);high+=padding}
 const span=high-low,left=106,right=830,top=24,bottom=234,start=Date.parse(rows[0].date+'T00:00:00Z'),period=Date.parse(rows.at(-1).date+'T00:00:00Z')-start;
 const points=rows.map(row=>({x:period?left+(Date.parse(row.date+'T00:00:00Z')-start)/period*(right-left):(left+right)/2,y:bottom-(row.price-low)/span*(bottom-top)}));
 // Rendering samples only the line. Every original date remains selectable and exportable.
 let line=points;
 if(points.length>1800){line=[points[0]];const buckets=440,step=points.length/buckets;
  for(let bucket=0;bucket<buckets;bucket++){const from=Math.floor(bucket*step),to=Math.min(points.length,Math.floor((bucket+1)*step));let min=from,max=from;for(let i=from+1;i<to;i++){if(points[i].y<points[min].y)min=i;if(points[i].y>points[max].y)max=i}for(const index of [...new Set([from,min,max,to-1])].sort((a,b)=>a-b))line.push(points[index])}
  line.push(points.at(-1));
 }
 return {summary,low,high,left,right,top,bottom,points,line};
}
function priceChartNearest(rows,date){
 if(!rows.length)return 0;if(!date)return rows.length-1;
 const stamp=Date.parse(date+'T00:00:00Z');let low=0,high=rows.length;
 while(low<high){const mid=(low+high)>>1;if(Date.parse(rows[mid].date+'T00:00:00Z')<stamp)low=mid+1;else high=mid}
 if(!low)return 0;if(low===rows.length)return rows.length-1;
 return stamp-Date.parse(rows[low-1].date+'T00:00:00Z')<=Date.parse(rows[low].date+'T00:00:00Z')-stamp?low-1:low;
}
function drawFundNAV(source,kind='nav',options={}){
 const target=$('#fundNAVGraph'),rows=preparePriceChart(source),label=kind==='price'?'价格':'净值',plot=priceChartPlot(rows);
 if(!plot){target.innerHTML='<div class="empty"><b>这个范围还没有'+label+'</b><p>调整日期范围，或到历史记录中维护'+label+'。</p></div>';return {rows,select(){}}}
 const s=plot.summary,number=priceChartValue,sign=value=>value>0?'+':'',currency=options.currency?' '+esc(options.currency):'';
 target.innerHTML='<div class="price-chart-readout" aria-live="polite"><div><small>所选'+label+'</small><strong id="fundNAVValue"></strong><span id="fundNAVDate"></span></div><div><small>较区间首日</small><b id="priceChartSelectedChange"></b><span id="priceChartSelectedRate"></span></div></div><dl class="price-chart-summary"><div><dt>区间首日</dt><dd>'+number(s.first.price)+currency+'</dd><small>'+esc(s.first.date)+'</small></div><div><dt>区间末日</dt><dd>'+number(s.last.price)+currency+'</dd><small>'+esc(s.last.date)+'</small></div><div><dt>最低'+label+'</dt><dd>'+number(s.min.price)+currency+'</dd><small>'+esc(s.min.date)+'</small></div><div><dt>最高'+label+'</dt><dd>'+number(s.max.price)+currency+'</dd><small>'+esc(s.max.date)+'</small></div></dl><div class="price-chart-canvas"><svg id="priceChartSVG" viewBox="0 0 860 282" role="img" aria-label="'+(kind==='price'?'历史单位价格曲线':'基金历史单位净值曲线')+'">'+[0,1,2,3].map(n=>{const y=plot.bottom-(plot.bottom-plot.top)*n/3;return '<line class="price-chart-grid" x1="'+plot.left+'" y1="'+y+'" x2="'+plot.right+'" y2="'+y+'"/><text class="price-chart-axis" x="'+(plot.left-10)+'" y="'+(y+4)+'" text-anchor="end">'+priceChartAxisValue(plot.low+(plot.high-plot.low)*n/3)+'</text>'}).join('')+'<polyline class="price-chart-line" points="'+plot.line.map(point=>point.x.toFixed(2)+','+point.y.toFixed(2)).join(' ')+'"/><line id="priceChartCursor" class="price-chart-cursor" y1="'+plot.top+'" y2="'+plot.bottom+'"/><circle id="fundNAVDot" r="4" class="price-chart-dot"/><text class="price-chart-axis" x="'+plot.left+'" y="270">'+esc(rows[0].date)+'</text><text class="price-chart-axis" x="'+plot.right+'" y="270" text-anchor="end">'+esc(rows.at(-1).date)+'</text></svg></div><label class="price-chart-slider">选择'+label+'日期<input id="fundNAVSlider" aria-label="选择'+label+'日期" type="range" min="0" max="'+(rows.length-1)+'" value="'+(rows.length-1)+'" step="1"></label><div class="price-chart-date-actions"><button type="button" id="priceChartPrevious">上一个记录日</button><span id="priceChartPosition"></span><button type="button" id="priceChartNext">下一个记录日</button></div><p class="file-info">'+rows.length+' 个记录日 · '+(kind==='price'?'单位价格变化，不代表账户持仓收益率。':'正式单位净值变化，不代表账户持仓收益率。')+' 点击曲线或拖动日期滑块可逐日查看。'+(options.offline?'当前为已下载的离线记录。':'')+'</p>';
 const slider=$('#fundNAVSlider');let selected=rows.length-1;
 function select(index){
  selected=Math.max(0,Math.min(rows.length-1,Number(index)||0));const row=rows[selected],point=plot.points[selected],change=row.price-s.first.price,rate=s.first.price>0?change/s.first.price*100:null;
  $('#fundNAVValue').textContent=number(row.price)+(options.currency?' '+options.currency:'');$('#fundNAVDate').textContent=row.date+(row.date>today()?' · 未来记录，尚未计入当前市值':'');$('#priceChartSelectedChange').textContent=sign(change)+priceChartDifference(row.price,s.first.price);$('#priceChartSelectedRate').textContent=rate==null?'首日为 0，不计算变化率':sign(rate)+formatDisplayNumber(rate,0,4)+'%';
  $('#fundNAVDot').setAttribute('cx',point.x);$('#fundNAVDot').setAttribute('cy',point.y);$('#priceChartCursor').setAttribute('x1',point.x);$('#priceChartCursor').setAttribute('x2',point.x);slider.value=String(selected);slider.setAttribute('aria-valuetext',row.date+' '+label+' '+number(row.price)+(options.currency?' '+options.currency:''));$('#priceChartPosition').textContent=(selected+1)+' / '+rows.length;$('#priceChartPrevious').disabled=selected===0;$('#priceChartNext').disabled=selected===rows.length-1;options.onSelect?.(row);
 }
 slider.oninput=e=>select(e.target.value);$('#priceChartPrevious').onclick=()=>select(selected-1);$('#priceChartNext').onclick=()=>select(selected+1);
 const svg=$('#priceChartSVG');svg.onclick=e=>{const rect=svg.getBoundingClientRect(),x=(e.clientX-rect.left)/rect.width*860,ratio=Math.max(0,Math.min(1,(x-plot.left)/(plot.right-plot.left))),first=Date.parse(rows[0].date+'T00:00:00Z'),last=Date.parse(rows.at(-1).date+'T00:00:00Z'),day=new Date(first+(last-first)*ratio).toISOString().slice(0,10);select(priceChartNearest(rows,day))};
 select(priceChartNearest(rows,options.selectedDate));return {rows,select};
}

function historicalPriceView(key){
 state.priceChartViews||={};const scope=JSON.stringify([state.user?.id||'',state.book?.id||'',key]);
 return state.priceChartViews[scope]||={...priceChartRange(3),range:'3',currency:'',selectedDate:''};
}
async function showHistoricalPriceChart(options){
 const context=bookReadContext(),products=options.products;state.priceChartProducts||={};const selectionKey=JSON.stringify([state.user?.id||'',state.book?.id||'',options.family]);let id=options.selected||(products.some(product=>product.id===state.priceChartProducts[selectionKey])?state.priceChartProducts[selectionKey]:products[0]?.id);if(id)state.priceChartProducts[selectionKey]=id;
 if(!id)return notice('还没有可查看的产品资料');
 let view=historicalPriceView(options.family+':'+id),sequence=0,rows=[],data=null;
 dialog(options.title+'曲线','<div class="form-grid">'+select('chart_product',options.productLabel,products.map(product=>opt(product.id,product.code+' · '+product.name,product.id===id)).join(''))+(options.currencies?select('chart_currency','报价币种',opt('','读取中')):'')+'</div><div class="price-chart-ranges">'+[['1','近 1 月'],['3','近 3 月'],['12','近 1 年'],['0','全部']].map(([range,label])=>'<button type="button" data-price-range="'+range+'">'+label+'</button>').join('')+'</div><div class="form-grid">'+input('start','开始日期',view.start,'type="date"')+input('end','结束日期',view.end,'type="date"')+'</div><p id="priceChartSource" class="file-info"></p><div id="fundNAVGraph" aria-live="polite"></div>',async()=>{});
 $('#modal').classList.add('fund-dialog','price-chart-dialog');const form=$('#modalForm'),valid=()=>context.current()&&form.isConnected&&$('#modal').open;
 form.querySelector('.modal-buttons').classList.add('price-chart-buttons');form.querySelector('.modal-buttons').innerHTML=(options.edit&&writable()?'<button type="button" id="priceChartEdit">录入'+options.title+'</button>':'')+'<button type="button" id="priceChartHistory">历史记录</button><button type="button" id="priceChartExport" disabled>导出曲线数据</button><button type="button" id="priceChartReload">刷新</button><button type="button" id="priceChartClose">关闭</button>';
 form.onsubmit=e=>e.preventDefault();$('#priceChartClose').onclick=requestModalClose;$('#priceChartHistory').onclick=()=>Promise.resolve(options.history(id)).catch(notice);if($('#priceChartEdit'))$('#priceChartEdit').onclick=()=>Promise.resolve(options.edit(id)).catch(notice);
 const updateRange=()=>form.querySelectorAll('[data-price-range]').forEach(button=>{const active=button.dataset.priceRange===view.range;button.classList.toggle('active',active);button.setAttribute('aria-pressed',String(active))});
 const filtered=()=>options.currencies?rows.filter(row=>row.quote_currency===view.currency):rows;
 function draw(){
  if(!valid())return;const series=filtered();drawFundNAV(series,options.kind,{currency:options.currencies?view.currency:options.currency,offline:!!data?.offline,selectedDate:view.selectedDate,onSelect:row=>view.selectedDate=row.date});$('#priceChartExport').disabled=!series.length;
  const product=products.find(product=>product.id===id),last=series.at(-1);$('#priceChartSource').textContent=(product?product.code+' · '+product.name+'。':'')+(data?.source||'账本中已记录的历史价格')+(data?.offline?' · 离线资料':'')+(options.currencies?' · '+(view.currency||'未记录报价币种')+'；不同币种分别绘制，未作汇率换算。':'。')+(last?' 最近记录日 '+last.date+'。':'')+' 这是所选记录日期，不代表实时行情。';
 }
 async function load(){
  if(!valid())return;const n=++sequence;rows=[];data=null;if(form.elements.chart_currency)form.elements.chart_currency.disabled=true;$('#modalError').textContent='';$('#priceChartExport').disabled=true;$('#fundNAVGraph').innerHTML='<p class="file-info" role="status">正在读取历史'+options.title+'…</p>';$('#fundNAVGraph').setAttribute('aria-busy','true');$('#priceChartSource').textContent='';
  const start=form.elements.start.value,end=form.elements.end.value;Object.assign(view,{start,end});
  try{
   if(start&&!priceChartDate(start)||end&&!priceChartDate(end)||start&&end&&start>end)throw Error('请填写有效日期，结束日期不能早于开始日期');
   const result=await api(context.root+options.endpoint(id)+'?'+new URLSearchParams({start,end}));if(n!==sequence||!valid())return;
   data={...result,offline:!!result.offline||typeof isOfflineReadFallback==='function'&&isOfflineReadFallback(result)};rows=preparePriceChart(result.rows);const currency=form.elements.chart_currency;
   if(currency){const codes=[...new Set(rows.map(row=>row.quote_currency))].sort(),preferred=view.currency||options.preferredCurrency;view.currency=codes.includes(preferred)?preferred:codes.includes(options.preferredCurrency)?options.preferredCurrency:codes[0]||'';currency.innerHTML=codes.map(code=>opt(code,code||'未记录币种',code===view.currency)).join('')||opt('','没有报价');currency.disabled=!codes.length}
   draw();
  }catch(error){if(n===sequence&&valid()){$('#modalError').textContent=error.message;$('#fundNAVGraph').innerHTML='<div class="empty">读取未完成，可修正日期或点击刷新重试。</div>';rows=[];data=null}}
  finally{if(n===sequence&&valid())$('#fundNAVGraph').setAttribute('aria-busy','false')}
 }
 $('#priceChartReload').onclick=load;for(const name of ['start','end'])form.elements[name].onchange=()=>{view.range='';updateRange();return load()};
 form.querySelectorAll('[data-price-range]').forEach(button=>button.onclick=()=>{view.range=button.dataset.priceRange;Object.assign(view,priceChartRange(Number(view.range)));form.elements.start.value=view.start;form.elements.end.value=view.end;updateRange();return load()});
 if(form.elements.chart_currency)form.elements.chart_currency.onchange=e=>{view.currency=e.target.value;draw()};
 form.elements.chart_product.onchange=()=>{id=form.elements.chart_product.value;state.priceChartProducts[selectionKey]=id;view=historicalPriceView(options.family+':'+id);form.elements.start.value=view.start;form.elements.end.value=view.end;updateRange();return load()};
 $('#priceChartExport').onclick=()=>{if(!data)return;const product=products.find(product=>product.id===id);exportRowsCSV(filtered().map(row=>({...row,code:product?.code,name:product?.name,currency:options.currencies?row.quote_currency:options.currency||'',source:data.source||'账本历史记录',offline:data.offline?'离线':'在线读取'})),[['code','产品代码'],['name','产品名称'],['date','记录日期'],['price',options.title],['currency','报价币种'],['source','来源'],['offline','读取方式']].map(([key,label])=>({key,label})),'RICHME-'+options.title+'曲线.csv')};
 updateRange();await load();
}
