'use strict';

function securityQuoteSourceText(data){const q=data?.quote,names={tencent_security_quote:'腾讯证券报价',coingecko_crypto_quote:'CoinGecko 数字货币报价'};if(!q||!names[q.source])return '';return names[q.source]+(q.source==='coingecko_crypto_quote'?' · '+q.symbol:'')+' · '+q.date+' '+q.time+'（'+(q.zone==='America/New_York'?'纽约时间':q.zone==='UTC'?'UTC':'北京时间')+'） · '+q.currency}
function securityQuoteComparison(preview){const quote=preview.quote,old=preview.existing;return {date:quote.date,previous:old?String(old.Price)+(old.CurrencyCode?' '+old.CurrencyCode:''):'尚无记录',next:String(quote.price),unchanged:!!old&&Number(old.Price)===Number(quote.price)&&(!old.CurrencyCode||old.CurrencyCode===quote.currency)}}

function securityQuoteBatchRows(holdings){
 const seen=new Set();return holdings.filter(row=>{const quantity=String(row.quantity_exact??row.quantity??'0');if(!row.object_id||/^[+-]?0*(?:\.0*)?$/.test(quantity)||seen.has(row.object_id))return false;seen.add(row.object_id);return true}).map(row=>({id:row.object_id,name:row.name,code:row.code,status:'pending',quote:null,error:'',attempt:null}));
}
async function runSecurityQuoteBatch(rows,{root,accountID,current,send,changed=()=>{}}){
 for(const row of rows){
  if(!current())return;if(row.status==='saved'||row.status==='unchanged')continue;row.status='loading';row.error='';changed();
  try{
   const path=root+'/accounts/'+accountID+'/security-quotes/'+row.id;
   if(!row.attempt){const preview=await send(path,'POST',{action:'preview'});if(!current())return;row.quote=preview.quote;row.attempt={action:'apply',preview_id:preview.id,request_id:crypto.randomUUID()}}
   if(!current())return;const result=await send(path,'POST',row.attempt);if(!current())return;row.quote=result.quote||row.quote;row.status=result.unchanged?'unchanged':'saved';row.attempt=null;
  }catch(error){if(!current())return;row.status='failed';row.error=error.status===409?'资料已变化，请重新获取核对':error.message;if([400,403,404,409].includes(error.status))row.attempt=null}
  changed();
 }
}
async function updateAccountSecurityQuotes(account,data){
 if(!writable())return notice('当前账本权限为只读');const rows=securityQuoteBatchRows(data.holdings);if(!rows.length)return notice('当前账户没有需要更新报价的证券持仓');const context=bookReadContext();
 dialog('更新证券报价','<p class="security-quote-intro">更新当前账户全部 '+rows.length+' 项未清仓证券，获取成功后直接保存价格并重算市值。报价可能有延迟，结果中保留来源时间；不会新增买卖交易。</p><p id="securityQuoteBatchProgress" class="security-quote-progress" role="status" aria-live="polite"></p><div id="securityQuoteBatchRows" class="security-quote-list"></div>',async()=>{});
 const modal=$('#modal'),form=$('#modalForm'),valid=()=>context.current()&&form.isConnected&&modal.open;modal.classList.add('security-quote-batch');let busy=false,readFailed=false;
 form.querySelector('.modal-buttons').innerHTML='<button type="button" id="securityQuoteBatchRetry" hidden>重试未完成</button><button type="button" id="securityQuoteBatchClose">完成</button>';
 const retry=form.querySelector('#securityQuoteBatchRetry'),close=form.querySelector('#securityQuoteBatchClose');state.recordCloseGuard=()=>!busy;close.onclick=requestModalClose;
 function draw(){
  if(!valid())return;const complete=rows.filter(r=>['saved','unchanged'].includes(r.status)).length,failed=rows.filter(r=>r.status==='failed').length;
  $('#securityQuoteBatchProgress').textContent=busy?'正在更新 '+(complete+failed)+' / '+rows.length+' 项…':'更新完成 · '+complete+' 项成功'+(failed?' · '+failed+' 项未完成':'');
  const labels={pending:'等待更新',loading:'正在获取并保存…',saved:'已更新',unchanged:'价格未变',failed:'更新未完成'};
  $('#securityQuoteBatchRows').innerHTML=rows.map(row=>'<article class="security-quote-row" data-status="'+row.status+'"><span><b>'+esc(row.name)+'</b><small>'+esc(row.code)+'</small></span><span>'+esc(labels[row.status])+(row.quote&&['saved','unchanged'].includes(row.status)?'<b>'+esc(row.quote.price)+' '+esc(row.quote.currency)+'</b><small>'+esc(row.quote.date+' '+row.quote.time)+'</small><small>'+esc(row.quote.source==='tencent_security_quote'?'腾讯证券报价':'')+'</small>':'')+(row.error?'<small>'+esc(row.error)+(row.attempt?' · 保存结果待确认，重试会核对同一次操作':'')+'</small>':'')+'</span></article>').join('');
  retry.hidden=busy||!failed&&!readFailed;retry.textContent=readFailed&&!failed?'重试读取账户':'重试未完成';close.disabled=busy;close.textContent=busy?'正在更新…':'完成';
 }
 async function run(){
  if(busy||!valid())return;busy=true;state.recordBusy=true;readFailed=false;$('#modalError').textContent='';draw();
  try{await runSecurityQuoteBatch(rows,{root:context.root,accountID:account.AccountID,current:valid,send:api,changed:draw});if(!valid())return;await preload();if(!valid())return;await render()}
  catch(error){if(valid()){readFailed=true;$('#modalError').textContent='报价处理结果已保留，刷新账户未完成：'+error.message}}
  finally{busy=false;state.recordBusy=false;draw()}
 }
 retry.onclick=run;form.onsubmit=e=>e.preventDefault();await run();
}

async function showSecurityQuoteReview(account,productID,options={}){
 if(!writable())return notice('当前账本权限为只读');const context=bookReadContext(),family=Number(account.AccountTypeID)===66?'crypto':'security',title=family==='crypto'?'数字货币':'证券',endpoint='/'+family+'-quotes/',codeKey=family==='crypto'?'CryptoCode':'BondCode',nameKey=family==='crypto'?'CryptoName':'BondName';let request=crypto.randomUUID(),preview=null,saving=false,attempted=null,committed=false;
 dialog('获取'+title+'报价','<div data-security-quote-content><p class="file-info">正在获取公开报价…</p></div>',async()=>{});$('#modal').classList.add('fund-dialog');const form=$('#modalForm'),valid=()=>context.current()&&form.isConnected&&$('#modal').open;
 form.querySelector('.modal-buttons').innerHTML='<button type="button" data-quote-close>关闭</button><button type="button" data-quote-retry>重新获取</button><button type="submit" class="primary" disabled>核对后保存</button>';
 const button=form.querySelector('.primary'),retry=form.querySelector('[data-quote-retry]');form.querySelector('[data-quote-close]').onclick=requestModalClose;state.recordCloseGuard=()=>!saving;
 const load=async()=>{if(!valid()||attempted||committed)return;request=crypto.randomUUID();preview=null;button.disabled=true;retry.disabled=true;$('#modalError').textContent='';form.querySelector('[data-security-quote-content]').innerHTML='<p class="file-info">正在获取公开报价…</p>';try{
  const result=await api(context.root+'/accounts/'+account.AccountID+endpoint+productID,'POST',{action:'preview'});if(!valid())return;preview=result;
  const q=preview.quote,c=securityQuoteComparison(preview);form.querySelector('[data-security-quote-content]').innerHTML='<div class="fund-nav-history-heading"><b>'+esc(preview.product[codeKey]+' · '+preview.product[nameKey])+'</b></div><p class="file-info">'+esc(securityQuoteSourceText(preview))+'</p><p class="file-info">获取于 '+esc(new Date(preview.fetched_at).toLocaleString('zh-CN',{hour12:false}))+'。报价可能有延迟，请以所示来源时间为准。</p><div class="table-wrap"><table><thead><tr><th>价格日期</th><th>账本原价</th><th>本次报价</th></tr></thead><tbody><tr><td>'+esc(c.date)+'</td><td>'+esc(c.previous)+'</td><td>'+esc(c.next)+' '+esc(q.currency)+'</td></tr></tbody></table></div><p class="file-info">'+(c.unchanged?'此日期价格相同，确认后仅更新获取来源。':preview.existing?'确认后更新此日期生效的价格。原有其他日期和旧重复记录保留。':'确认后新增此日期价格。')+' 价格由使用此产品的账户共同使用，保存后会重新计算对应市值。'+(family==='crypto'?'报价币种随此日期价格保存，其他币种账户使用账本汇率换算。':'')+'不会新增买卖交易。</p>';
  button.textContent=c.unchanged?'确认此报价':'确认保存报价';button.disabled=false;
 }catch(error){if(valid()){$('#modalError').textContent=error.status===409?'获取期间账户或价格被修改，请重新获取后核对。':error.message;form.querySelector('[data-security-quote-content]').innerHTML='<p class="file-info">此次没有改动账本价格，可重试或手动维护。</p>'}}finally{if(valid())retry.disabled=false}};
 retry.onclick=load;
 form.onsubmit=async e=>{e.preventDefault();if(!valid()||saving||(!preview&&!committed))return;saving=true;button.disabled=true;retry.disabled=true;$('#modalError').textContent='';try{
  if(!committed){attempted||={preview_id:preview.id,request_id:request};await api(context.root+'/accounts/'+account.AccountID+endpoint+productID,'POST',{action:'apply',...attempted});committed=true;attempted=null}if(!valid())return;await preload();if(!valid())return;state.recordCloseGuard=null;$('#modal').close();await render();if(options.history&&context.current())await showInvestmentPriceHistory(account,productID);else notice(title+'价格已保存，持仓市值已更新');
 }catch(error){if(valid()){$('#modalError').textContent=error.status===409?'核对期间账户或价格被修改。已保留服务器资料，请重新获取报价。':error.message;if(!committed&&(error.status===409||error.status===400)){preview=null;attempted=null}if(attempted)button.textContent='重试保存核对结果';if(committed){$('#modalError').textContent='报价已保存，读取更新结果失败，请重试读取。';button.textContent='重试读取'}}}finally{saving=false;if(valid()){button.disabled=!preview&&!committed;retry.disabled=!!attempted||committed}}};
 await load();
}
