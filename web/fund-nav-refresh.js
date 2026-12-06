'use strict';

class FundNAVReviewSession {
 constructor(context,funds){
  this.context=context;this.funds=[...funds];this.jobs=new Map(funds.map(f=>[f.FundID,{fund:f}]));
  this.storageKey='richme-nav-confirm:'+JSON.stringify([state.user?.id||offlineUser(),context.root]);
  let saved=[];try{saved=JSON.parse(sessionStorage.getItem(this.storageKey)||'[]')}catch{}
  if(!Array.isArray(saved)||saved.length>200)saved=[];
  for(const row of saved){
   if(!row||!['fund_id','preview_id','request_id'].every(key=>typeof row[key]==='string'&&row[key].length>0&&row[key].length<=100))continue;
   let job=this.jobs.get(row.fund_id);
   if(!job){const fund={FundID:row.fund_id,FundCode:String(row.code||''),FundName:String(row.name||'待核对基金')};this.funds.push(fund);this.jobs.set(row.fund_id,job={fund})}
   job.attempted=Object.freeze({action:'apply',preview_id:row.preview_id,request_id:row.request_id});
  }
 }
 persist(){
  const rows=[...this.jobs].filter(([,job])=>job.attempted&&!job.committed).map(([id,job])=>({fund_id:id,code:job.fund.FundCode,name:job.fund.FundName,preview_id:job.attempted.preview_id,request_id:job.attempted.request_id}));
  try{if(rows.length)sessionStorage.setItem(this.storageKey,JSON.stringify(rows));else sessionStorage.removeItem(this.storageKey)}catch{throw Error('无法保留本次净值确认请求，请检查设备存储后重试。')}
 }
 async fetchOne(id){
  const job=this.jobs.get(id);if(!job)throw Error('基金不在本次核对范围');if(job.attempted)throw Error('上次保存结果尚未确认，请先核对原请求');if(!this.context.current())throw new SupersededReadError();
  job.preview=null;job.committed=false;job.result=null;job.error='';job.warning='';
  const data=await api(this.context.root+'/funds/'+encodeURIComponent(id)+'/nav-refresh-review','POST',{action:'preview'});
  if(!this.context.current())throw new SupersededReadError();
  if(!data||typeof data.id!=='string'||!data.id||data.fund?.FundID!==id||data.source!=='eastmoney_published_nav'||data.kind!=='published'||!Array.isArray(data.rows)||data.rows.length!==data.records||data.inserted+data.updated+data.unchanged!==data.records||data.rows.some(row=>!/^\d{4}-\d{2}-\d{2}$/.test(row.date)||!['insert','update','unchanged'].includes(row.action)||!Number.isFinite(row.price)||row.price<=0))throw Error('净值核对结果不完整，请重新获取');
  job.preview=data;job.fund=data.fund;this.funds=this.funds.map(fund=>fund.FundID===id?data.fund:fund);return data;
 }
 async saveOne(id){
  const job=this.jobs.get(id);if(!job)throw Error('基金不在本次核对范围');if(job.committed)return job.result;if(!this.context.current())throw new SupersededReadError();
  if(!job.attempted){if(!job.preview)throw Error('请先获取并核对净值');job.attempted=Object.freeze({action:'apply',preview_id:job.preview.id,request_id:crypto.randomUUID()});try{this.persist()}catch(error){job.attempted=null;throw error}}
  job.error='';job.warning='';
  try{
   const result=await api(this.context.root+'/funds/'+encodeURIComponent(id)+'/nav-refresh-review','POST',job.attempted);
   job.committed=true;job.result=result;job.attempted=null;
   try{this.persist()}catch{job.warning='已保存，设备确认标记未清理；重新打开后可沿用原请求核对。'}
   return result;
  }catch(error){
   if([400,409,422].includes(error.status)){job.preview=null;job.attempted=null;try{this.persist()}catch{}}
   throw error;
  }
 }
 ready(ids){return ids.length>0&&ids.every(id=>{const job=this.jobs.get(id);return job&&!job.committed&&!!(job.preview||job.attempted)})}
}

async function runFundNAVReview(session,mode,ids,progress,stopped=()=>false){
 const result={processed:0,success:0,uncertain:false};
 for(const id of ids){
  if(stopped()||!session.context.current())break;
  const job=session.jobs.get(id);if(!job)continue;job.working=mode;progress(id,result);
  try{await (mode==='save'?session.saveOne(id):session.fetchOne(id));result.success++}
  catch(error){job.error=error.status===409?'账本资料或净值已变化，请重新获取后核对。':error.message;if(mode==='save'&&job.attempted)result.uncertain=true}
  finally{job.working='';result.processed++;progress(id,result)}
  if(result.uncertain)break;
 }
 return result;
}
function fundNAVReviewRows(preview,view={}){return (preview?.rows||[]).filter(row=>(!view.changed||row.action!=='unchanged')&&(!view.start||row.date>=view.start)&&(!view.end||row.date<=view.end))}
function fundNAVReviewPrice(value){return value==null?'—':formatDisplayNumber(value,0,8)}

function showFundNAVReview(holdings=[],options={}){
 if(!writable())return notice('当前账本权限为只读');
 const context=bookReadContext(),allowed=options.fundIds?new Set(options.fundIds):null,funds=(state.refs.Fund||[]).filter(f=>f.FundTypeID!==0&&/^\d{6}$/.test(String(f.FundCode))&&(!allowed||allowed.has(f.FundID))),session=new FundNAVReviewSession(context,funds),held=new Set(holdings.filter(row=>Number(row.quantity)!==0).map(row=>row.fund_id)),view={changed:true,start:'',end:'',page:0};
 const recovering=[...session.jobs.values()].some(job=>job.attempted);let busy=false,stopped=false,active='',needsRefresh=false;
 dialog('核对基金净值','<p class="file-info">从东方财富获取已发布的历史单位净值，核对新增与覆盖后再保存。同一基金的历史净值由各账户共同使用。</p><div class="tag-link-toolbar nav-review-toolbar"><input type="search" id="navReviewSearch" aria-label="搜索待核对基金" placeholder="基金代码或名称"><button type="button" id="navReviewSelect">选择筛选结果</button><button type="button" id="navReviewClear">清空选择</button><button type="button" id="navReviewStop" hidden>当前结束后停止</button></div><p id="navReviewSelection" class="file-info" role="status"></p><div id="navReviewFunds" class="nav-review-funds">'+session.funds.map(f=>'<article data-nav-review-fund="'+esc(f.FundID)+'"><label class="fund-check"><input type="checkbox" name="review_funds" value="'+esc(f.FundID)+'" '+((recovering?session.jobs.get(f.FundID).attempted:held.has(f.FundID))?'checked':'')+'><span data-nav-review-name="'+esc(f.FundID)+'">'+esc(f.FundCode||'待核对')+' · '+esc(f.FundName)+'</span></label><div data-nav-review-status="'+esc(f.FundID)+'"></div><button type="button" data-nav-review-detail="'+esc(f.FundID)+'" hidden>查看更新明细</button></article>').join('')+'</div><div id="navReviewSummary" class="file-info" role="status"></div><div id="navReviewDetails" hidden></div><p class="file-info">结果未确认的保存请求会在此页面保留，刷新本页后可继续核对。重新获取不会修改账本。</p>',async()=>{});
 $('#modal').classList.add('fund-dialog');const form=$('#modalForm'),valid=()=>context.current()&&form.isConnected&&$('#modal').open;
 form.querySelector('.modal-buttons').innerHTML='<button type="button" id="navReviewClose">关闭</button><button type="button" id="navReviewFetch">获取并核对</button><button type="button" id="navReviewReload" hidden>重试刷新账户</button><button type="submit" id="navReviewSave" class="primary" disabled>确认保存</button>';
 form.querySelector('.modal-buttons').classList.add('nav-review-buttons');
 const selected=()=>[...form.querySelectorAll('[name=review_funds]:checked')].map(el=>el.value),shown=()=>session.funds.filter(f=>pickerMatches('Fund',f,$('#navReviewSearch').value));
 const buttons=()=>{if(!valid())return;const ids=selected(),visible=new Set(shown().map(fund=>fund.FundID)),outside=ids.filter(id=>!visible.has(id)).length;$('#navReviewSelection').textContent='已选择 '+ids.length+' / '+session.funds.length+' 只'+(outside?'；筛选外 '+outside+' 只仍在本次处理范围。':'。');const attempts=ids.filter(id=>session.jobs.get(id).attempted).length;$('#navReviewFetch').disabled=busy||!ids.some(id=>!session.jobs.get(id).attempted);$('#navReviewFetch').textContent=attempts?'获取其他所选净值':'获取并核对';$('#navReviewSave').disabled=busy||!session.ready(ids);$('#navReviewSave').textContent=!ids.length?([...session.jobs.values()].some(job=>job.committed)?'保存结果已确认':'请选择基金'):attempts?'核对上次保存（'+ids.length+' 只）':'确认保存（'+ids.length+' 只）';$('#navReviewReload').hidden=!needsRefresh;$('#navReviewReload').disabled=busy};
 const drawDetails=()=>{
  const job=session.jobs.get(active),target=$('#navReviewDetails'),preview=job?.preview;if(!preview){target.hidden=true;return}target.hidden=false;
  const invalidRange=view.start&&view.end&&view.start>view.end,all=invalidRange?[]:fundNAVReviewRows(preview,view),max=Math.max(0,Math.ceil(all.length/20)-1);view.page=Math.min(view.page,max);const rows=all.slice(view.page*20,(view.page+1)*20),action={insert:'新增',update:'覆盖',unchanged:'保持'};
  target.innerHTML='<div class="fund-nav-history-heading"><b>'+esc(job.fund.FundCode+' · '+job.fund.FundName)+'</b><button type="button" id="navReviewExport">导出核对明细</button></div><p class="file-info">东方财富正式单位净值 · 获取于 '+esc(new Date(preview.fetched_at).toLocaleString('zh-CN',{hour12:false}))+' · 核对有效至 '+esc(new Date(preview.expires_at).toLocaleString('zh-CN',{hour12:false}))+'</p><p class="file-info">日期筛选仅用于查看；确认后保存本次获取的全部净值。</p><div class="form-grid">'+input('review_start','开始日期',view.start,'type="date"')+input('review_end','结束日期',view.end,'type="date"')+'</div><label class="fund-check"><input type="checkbox" name="review_changed" '+(view.changed?'checked':'')+'> 只看新增或覆盖</label><div class="table-wrap"><table><thead><tr><th>净值日期</th><th>账本原值</th><th>本次净值</th><th>处理</th></tr></thead><tbody>'+rows.map(row=>'<tr><td>'+esc(row.date)+(row.date>today()?'<small>未来日期</small>':'')+'</td><td>'+fundNAVReviewPrice(row.previous)+'</td><td>'+fundNAVReviewPrice(row.price)+'</td><td>'+action[row.action]+'</td></tr>').join('')+'</tbody></table></div>'+(!rows.length?'<div class="empty">'+(invalidRange?'开始日期不能晚于结束日期':'这个范围没有待显示的净值')+'</div>':'')+'<div class="pager"><span>'+(all.length?view.page*20+1:0)+'–'+Math.min((view.page+1)*20,all.length)+' / '+all.length+'</span><button type="button" id="navReviewPrev" '+(!view.page?'disabled':'')+'>上一页</button><button type="button" id="navReviewNext" '+(view.page>=max?'disabled':'')+'>下一页</button></div>';
  for(const [name,key]of [['review_start','start'],['review_end','end']])form.elements[name].onchange=e=>{view[key]=e.target.value;view.page=0;drawDetails()};form.elements.review_changed.onchange=e=>{view.changed=e.target.checked;view.page=0;drawDetails()};
  $('#navReviewExport').disabled=!!invalidRange;$('#navReviewPrev').onclick=()=>{view.page--;drawDetails()};$('#navReviewNext').onclick=()=>{view.page++;drawDetails()};$('#navReviewExport').onclick=()=>exportRowsCSV(all.map(row=>({...row,code:job.fund.FundCode,name:job.fund.FundName,action:action[row.action]})),[['code','基金代码'],['name','基金名称'],['date','净值日期'],['previous','账本原值'],['price','本次净值'],['action','处理']].map(([key,label])=>({key,label})),'RICHME-基金净值核对.csv');
  if(busy)target.querySelectorAll('input,button').forEach(el=>el.disabled=true);
 };
 const draw=()=>{
  if(!valid())return;
  for(const [id,job]of session.jobs){const name=form.querySelector('[data-nav-review-name="'+CSS.escape(id)+'"]');if(name)name.textContent=(job.fund.FundCode||'待核对')+' · '+job.fund.FundName;const status=form.querySelector('[data-nav-review-status="'+CSS.escape(id)+'"]'),detail=form.querySelector('[data-nav-review-detail="'+CSS.escape(id)+'"]');
   status.textContent=job.working?(job.working==='save'?'正在确认保存…':'正在获取正式净值…'):job.committed?'已保存 · '+job.result.records+' 条，新增 '+job.result.inserted+'、覆盖 '+job.result.updated+'、保持 '+job.result.unchanged:job.attempted?'上次保存结果尚未确认，请沿用原请求核对':job.preview?'待确认 · '+job.preview.records+' 条，新增 '+job.preview.inserted+'、覆盖 '+job.preview.updated+'、保持 '+job.preview.unchanged:'尚未获取';
   if(job.error)status.textContent+=' · '+job.error;if(job.warning)status.textContent+=' · '+job.warning;
   detail.hidden=!job.preview;detail.disabled=busy;detail.onclick=()=>{active=id;view.page=0;drawDetails()};
  }
  drawDetails();buttons();
 };
 const setBusy=next=>{busy=next;if(next){state.navReviewBusy=session;state.recordBusy=true}else if(state.navReviewBusy===session){if(form===$('#modalForm'))state.recordBusy=false;state.navReviewBusy=null}if(!valid())return;form.querySelectorAll('input,select,button').forEach(el=>el.disabled=next);$('#modalClose').disabled=next;$('#navReviewStop').hidden=!next;$('#navReviewStop').disabled=false;buttons()};
 const refresh=async()=>{await preload();if(!valid())return;await render();if(valid()){needsRefresh=false;buttons()}};
 const run=async mode=>{
  if(busy||!valid())return;const ids=selected().filter(id=>mode!=='fetch'||!session.jobs.get(id).attempted);if(!ids.length)return;stopped=false;setBusy(true);$('#modalError').textContent='';
  try{
   const result=await runFundNAVReview(session,mode,ids,(_id,result)=>{if(valid()){$('#navReviewSummary').textContent='已处理 '+result.processed+' / '+ids.length+' 只；成功 '+result.success+' 只';draw()}},()=>stopped||!valid());
   if(!valid())return;
   if(mode==='save'){for(const id of ids)if(session.jobs.get(id).committed){const box=form.querySelector('[name=review_funds][value="'+CSS.escape(id)+'"]');if(box)box.checked=false;needsRefresh=true}if(needsRefresh)try{await refresh()}catch{if(valid())$('#modalError').textContent='净值已保存，账户数据尚未刷新，请重试刷新账户。'}}
   if(valid()){$('#navReviewSummary').textContent=(result.uncertain?'保存结果待核对，已停止后续基金。':stopped?'已停止后续处理。':'本次处理结束。')+' 已处理 '+result.processed+' / '+ids.length+' 只，成功 '+result.success+' 只。';if(mode==='fetch'&&!active)active=ids.find(id=>session.jobs.get(id).preview)||''}
  }catch(error){if(valid())$('#modalError').textContent=error.message}
  finally{setBusy(false);if(valid())draw()}
 };
 $('#navReviewSearch').oninput=()=>{const ids=new Set(shown().map(f=>f.FundID));form.querySelectorAll('[data-nav-review-fund]').forEach(row=>row.hidden=!ids.has(row.dataset.navReviewFund));buttons()};$('#navReviewSelect').onclick=()=>{const ids=new Set(shown().map(f=>f.FundID));form.querySelectorAll('[name=review_funds]').forEach(box=>{if(ids.has(box.value))box.checked=true});buttons()};$('#navReviewClear').onclick=()=>{form.querySelectorAll('[name=review_funds]').forEach(box=>box.checked=false);buttons()};form.querySelectorAll('[name=review_funds]').forEach(box=>box.onchange=buttons);
 $('#navReviewStop').onclick=()=>{stopped=true;$('#navReviewStop').disabled=true};$('#navReviewFetch').onclick=()=>run('fetch');$('#navReviewSave').type='button';$('#navReviewSave').onclick=()=>{if(session.ready(selected()))return run('save')};form.onsubmit=e=>e.preventDefault();$('#navReviewReload').onclick=async()=>{if(busy)return;setBusy(true);try{await refresh();if(valid())$('#modalError').textContent=''}catch(error){if(valid())$('#modalError').textContent=error.message}finally{setBusy(false)}};
 $('#navReviewClose').onclick=async()=>{if(busy)return;$('#modal').close();if(context.current()&&options.returnTo)await Promise.resolve().then(options.returnTo).catch(notice)};state.recordCloseGuard=()=>!busy;draw();return session;
}
