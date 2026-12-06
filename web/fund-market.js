'use strict';

function fundMarketEstimateState(result,receivedAt,now=Date.now()){
 if(!result?.quote?.estimate)return {name:'暂无盘中估值',key:'unavailable',note:'行情源当前没有提供盘中估值。正式净值仍按其发布日展示。'};
 if(now-receivedAt>5*60*1000)return {name:'请刷新行情',key:'expired',note:'本次获取已超过5分钟，请重新获取后核对。'};
 return ({available:{name:'盘中参考估值',key:'available',note:'估算值可能有偏差，以基金公司最终发布的净值为准。'},delayed:{name:'当日较早估值',key:'delayed',note:'此估值距核对时间超过15分钟，请留意来源时间。'},outdated:{name:'历史估值',key:'outdated',note:'此估值不是今天的数据，不能作为今日盘中估值。'},superseded:{name:'已发布正式净值',key:'superseded',note:'该估值日期已有正式净值，不作为新的盘中估值。'}})[result.estimate_status]||{name:'估值状态待核对',key:'unknown',note:'请重新获取行情，核对来源时间。'};
}
function fundMarketTime(value){
 if(!value)return '—';const date=new Date(value);if(!Number.isFinite(date.getTime()))return '—';
 return new Intl.DateTimeFormat('zh-CN',{timeZone:'Asia/Shanghai',year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit',hour12:false}).format(date);
}
function fundMarketNumber(value,percent=false){return value==null||!Number.isFinite(Number(value))?'—':formatDisplayNumber(value,percent?2:0,percent?2:8)+(percent?'%':'')}
function fundMarketReferenceHTML(result,receivedAt,now=Date.now()){
 const q=result.quote,estimate=q.estimate,status=fundMarketEstimateState(result,receivedAt,now);
 const metric=(label,value)=>'<div><dt>'+esc(label)+'</dt><dd>'+value+'</dd></div>';
 return '<div class="fund-market-heading"><div><small>'+esc(q.code)+'</small><h3>'+esc(q.name)+'</h3></div><span class="fund-market-status" data-state="'+esc(status.key)+'">'+esc(status.name)+'</span></div>'+
 '<div class="fund-market-cards"><section><h4>来源正式净值</h4><strong class="fund-market-price">'+fundMarketNumber(q.published.price)+'</strong><dl>'+metric('净值日期',esc(q.published.date))+metric('当日涨跌',fundMarketNumber(q.published_change_percent,true))+'</dl></section>'+
 '<section><h4>盘中参考估值</h4><strong class="fund-market-price">'+fundMarketNumber(estimate?.price)+'</strong><dl>'+metric('估算涨跌',fundMarketNumber(estimate?.change_percent,true))+metric('估算时间',esc(fundMarketTime(estimate?.at)))+'</dl></section></div>'+
 '<p class="fund-market-note" role="status">'+esc(status.note)+'</p><dl class="fund-market-source">'+metric('行情来源','天天基金公开行情')+metric('获取时间',esc(fundMarketTime(q.fetched_at)))+metric('核对时间',esc(fundMarketTime(result.checked_at)))+'</dl>'+
 '<p class="file-info">时间均为北京时间。这里只查看行情，不更新账本净值或持仓。来源未提供报价币种，不据此计算账户金额；需要更新正式净值时，可获取后核对保存。</p>';
}
function fundMarketExportRow(result,receivedAt,now=Date.now()){
 const q=result.quote;return {code:q.code,name:q.name,published_date:q.published.date,published_price:q.published.price,published_change_percent:q.published_change_percent,estimate_price:q.estimate?.price??'',estimate_change_percent:q.estimate?.change_percent??'',estimate_at:q.estimate?.at??'',estimate_status:fundMarketEstimateState(result,receivedAt,now).name,source:'天天基金公开行情',fetched_at:q.fetched_at,checked_at:result.checked_at};
}

async function showFundMarketReference(selected){
 if(!state.workflowFeatures?.fund_market_reference)return;
 const context=bookReadContext(),funds=(state.refs.Fund||[]).filter(f=>Number(f.FundTypeID)>0&&/^\d{6}$/.test(String(f.FundCode)));
 if(!funds.length)return notice('没有可获取行情的六位数字基金代码，可在基金管理中核对资料。');
 let id=funds.some(f=>f.FundID===selected)?selected:funds[0].FundID,result=null,receivedAt=0,serial=0,loading=false;
 dialog('基金行情',select('market_fund','基金',funds.map(f=>opt(f.FundID,f.FundCode+' · '+f.FundName,f.FundID===id)).join(''))+'<div class="fund-market-toolbar"><button type="button" data-fund-market-reload>刷新行情</button><button type="button" data-fund-market-export disabled>导出本次行情</button></div><div data-fund-market-result aria-live="polite"></div>',async()=>{});
 $('#modal').classList.add('fund-dialog','fund-market-dialog');const form=$('#modalForm'),valid=()=>context.current()&&form.isConnected&&$('#modal').open;
 form.querySelector('.modal-buttons').innerHTML='<button type="button" data-fund-market-close>关闭</button>';
 form.querySelector('[data-fund-market-close]').onclick=requestModalClose;
 const content=form.querySelector('[data-fund-market-result]'),retry=form.querySelector('[data-fund-market-reload]'),exportButton=form.querySelector('[data-fund-market-export]');
 let shownStatus='';
 const draw=()=>{shownStatus=fundMarketEstimateState(result,receivedAt).key;content.innerHTML=fundMarketReferenceHTML(result,receivedAt)};
 const tick=()=>{if(!valid())return;if(result&&!loading&&fundMarketEstimateState(result,receivedAt).key!==shownStatus)draw();setTimeout(tick,30000)};
 setTimeout(tick,30000);
 const load=async()=>{
  if(!valid())return;const current=++serial,requestedID=form.elements.market_fund.value;id=requestedID;result=null;loading=true;retry.disabled=true;exportButton.disabled=true;content.innerHTML='<div class="empty">正在获取基金行情…</div>';$('#modalError').textContent='';
  const active=()=>valid()&&serial===current&&id===requestedID;
  try{const data=await api(context.root+'/funds/'+encodeURIComponent(requestedID)+'/market-reference');if(!active())return;result=data;receivedAt=Date.now();draw();exportButton.disabled=false}
  catch(error){if(active()){$('#modalError').textContent=error.status===409?'获取期间基金资料已修改，请重新获取。':error.message;content.innerHTML='<div class="empty">本次没有取得行情，可以刷新重试。账本中的净值保持不变。</div>'}}
  finally{if(active()){loading=false;retry.disabled=false}}
 };
 retry.onclick=()=>{if(!loading)return load()};form.elements.market_fund.onchange=load;
 exportButton.onclick=async()=>{if(!valid()||loading||!result)return;const snapshot=result,current=serial;exportButton.disabled=true;draw();try{
  await exportRowsCSV([fundMarketExportRow(snapshot,receivedAt)],[['code','基金代码'],['name','来源基金名称'],['published_date','正式净值日期'],['published_price','正式净值'],['published_change_percent','正式净值涨跌幅（%）'],['estimate_price','参考估值'],['estimate_change_percent','估算涨跌幅（%）'],['estimate_at','估算时间'],['estimate_status','估值状态'],['source','来源'],['fetched_at','获取时间'],['checked_at','核对时间']].map(([key,label])=>({key,label})),'RICHME-'+snapshot.quote.code+'-行情.csv');
 }catch(error){if(valid()&&serial===current)$('#modalError').textContent=error.message}finally{if(valid()&&serial===current)exportButton.disabled=false}};
 form.onsubmit=e=>e.preventDefault();await load();
}
