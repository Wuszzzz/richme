'use strict';
function legacyPlanRows(rows,view){
 const search=String(view.search||'').trim().toLocaleLowerCase();
 return rows.filter(r=>!r.isDeleted&&(!search||[r.PlanName,r.StartDate,r.ExecutionDay].some(v=>String(v||'').toLocaleLowerCase().includes(search)))).sort((a,b)=>String(a.PlanName).localeCompare(String(b.PlanName),'zh-CN')||String(a.PlanID).localeCompare(String(b.PlanID)));
}
function legacyPlanPeriod(row){
 if(Number(row.FrequencyUnit)===0)return '一次性';
 const unit=({1:'天',2:'周',3:'月',4:'年'})[row.FrequencyUnit];
 return unit?'每 '+row.Frequency+' '+unit:'周期待核对';
}
function legacyPlanReviewReader(read,current){
 let serial=0,data=null,pending=false,stale=false;
 return {get data(){return data},get pending(){return pending},get stale(){return stale},invalidate(){serial++;stale=true},async load(){
  const version=++serial;pending=true;
  try{const result=await read();if(!current()||version!==serial)return null;
   if(!result||!Array.isArray(result.rows)||!result.rows.length||!result.etag||typeof result.can_convert!=='boolean'||result.rows.some(r=>!r.source_id||!r.plan?.template||!Array.isArray(r.dates))||new Set(result.rows.map(r=>r.source_id)).size!==result.rows.length)throw Error('原计划核对结果不完整，请重新读取');
   data=result;stale=false;return result;
  }finally{if(version===serial)pending=false}
 }};
}
function legacyPlanReviewExport(data){
 return data.rows.map(row=>{const p=row.plan,op=p.template,account=(state.refs.Account||[]).find(a=>a.AccountID===op.account_id);
  return {remainder_mode:row.remainder_mode??'',remainder_amount:row.remainder_amount||'',remainder_note:row.remainder_note||'',final_adjustment:p.final_adjustment||'',name:data.name,source:row.source_id,converted:row.converted_id||'',business:scheduleKindNames[op.kind]||operationNames[op.kind]||op.kind,account:account?.AccountName||'',currency:row.currency,amount:op.amount||'',fee:op.fee||'',quantity:op.quantity||'',start:p.start,end:p.end||'',next:row.dates[0]||'',unit:p.unit,interval:p.interval,limit:p.limit||'不限',completed:p.completed,remaining:row.remaining<0?'不限':row.remaining,transactions_per_run:scheduleTransactionsPerRun(p),weekdays:(p.weekdays||[]).join('、'),paused:p.paused?'暂停':'启用',execution:'转换后手动确认',warning:row.warning||'',template:JSON.stringify(op)};
 });
}
function legacyPlanConversionSubmission(save,refresh){
 return scheduleSaveSubmission(async payload=>{const result=await save(payload);if(!Array.isArray(result?.ids)||!result.ids.length||result.ids.some(id=>typeof id!=='string'||!id)||new Set(result.ids).size!==result.ids.length)throw Error('转换结果不完整，请沿用原请求核对');return {id:result.ids[0],ids:result.ids}},refresh);
}
async function renderLegacyPlanReview(){
 const request=viewReadContext('legacyPlanReview'),context=bookReadContext(),rows=await allCatalogRows('PlanRemind',{},request);if(!request.current()||state.module!=='legacyPlans')return;
 const view=lifeView('legacy-plan-review:'+(state.user?.id||''));view.offset||=0;
 $('#page').innerHTML=pageReturnHTML('legacyBackToSchedules','周期计划','当前账本：'+bookDisplayName(state.book))+lifeHeader('原计划核对','先核对金额、剩余次数和下次日期，再建立可以执行的周期计划。','<button type="button" id="legacySourceDetails">原计划明细</button>')+'<section class="legacy-plan-workspace"><p class="file-info">转换保留原资料和已记入的账目，不会再次记入过去的期次。新计划默认手动确认，自动执行由你在核对后设置。</p><input id="legacyPlanSearch" type="search" aria-label="搜索原计划" placeholder="搜索名称或日期" value="'+esc(view.search||'')+'"><p id="legacyPlanCount" class="file-info" role="status"></p><div id="legacyPlanRows" class="life-card-grid"></div><div id="legacyPlanPager" class="pager"></div></section>';
 const section=$('.legacy-plan-workspace'),valid=()=>request.current()&&context.current()&&section.isConnected;
 function draw(){
  if(!valid())return;const filtered=legacyPlanRows(rows,view);view.offset=Math.min(view.offset,Math.max(0,Math.ceil(filtered.length/20)-1)*20);
  $('#legacyPlanCount').textContent='共 '+filtered.length+' 个原计划';
  $('#legacyPlanRows').innerHTML=filtered.slice(view.offset,view.offset+20).map(row=>'<section class="card legacy-plan-card"><h3>'+esc(row.PlanName)+'</h3><p>'+esc(legacyPlanPeriod(row))+' · '+(Number(row.Status)?'已停用':'启用')+'</p><dl><div><dt>原定下次日期</dt><dd>'+esc(row.ExecutionDay||'待核对')+'</dd></div><div><dt>已完成次数</dt><dd>'+esc(row.PeriodCompleted)+' / '+(Number(row.FrequencyUnit)===0?'1':Number(row.NoEnd)===1?'不限':esc(row.Period))+'</dd></div></dl><button type="button" data-review-legacy-plan="'+esc(row.PlanID)+'">核对计划</button></section>').join('')||lifeEmpty('没有原计划','从已有账本恢复的原计划将在这里核对。新的规律收支可直接建立周期计划。');
  $('#legacyPlanPager').innerHTML='<span>'+(filtered.length?view.offset+1:0)+'–'+Math.min(view.offset+20,filtered.length)+' / '+filtered.length+'</span><button type="button" data-legacy-page="-20" '+(!view.offset?'disabled':'')+'>上一页</button><button type="button" data-legacy-page="20" '+(view.offset+20>=filtered.length?'disabled':'')+'>下一页</button>';
  section.querySelectorAll('[data-review-legacy-plan]').forEach(button=>button.onclick=()=>{if(valid())showLegacyPlanReview(button.dataset.reviewLegacyPlan).catch(notice)});
  section.querySelectorAll('[data-legacy-page]').forEach(button=>button.onclick=()=>{view.offset+=Number(button.dataset.legacyPage);draw()});
 }
 $('#legacyPlanSearch').oninput=e=>{view.search=e.target.value;view.offset=0;draw()};lifeButton('legacyBackToSchedules',()=>{if(valid())modernNavigate('plans')});lifeButton('legacySourceDetails',()=>{if(valid())modernNavigate('legacyPlanData','PlanRemind')});draw();
}
async function showLegacyPlanReview(id){
 const context=bookReadContext();
 dialog('核对原计划','<p class="file-info">核对各项业务、剩余次数和下次日期。转换只建立计划，保留原账目与原资料。</p><div class="legacy-review-actions"><button type="button" id="legacyReviewReload">重新读取</button><button type="button" id="legacyReviewExport" disabled>导出核对资料</button></div><p id="legacyReviewStatus" class="file-info" role="status">正在读取原计划…</p><div id="legacyReviewRows"></div><label class="legacy-review-ack" hidden><input type="checkbox" id="legacyReviewAck">我已核对金额和日期，转换后先手动确认每次记账</label>',async()=>{});
 const form=$('#modalForm'),modal=$('#modal'),save=form.querySelector('.modal-buttons .primary'),cancel=$('#cancelModal');modal.classList.add('life-dialog','legacy-review-dialog');
 let busy=false,converted=null;const valid=()=>context.current()&&form.isConnected&&modal.open;
 const reader=legacyPlanReviewReader(()=>api(context.root+'/plans/'+encodeURIComponent(id)+'/preview','POST',{}),valid),request=crypto.randomUUID();
 state.recordCloseGuard=async()=>!busy;cancel.textContent='关闭';cancel.onclick=()=>requestModalClose();
 const submission=legacyPlanConversionSubmission(payload=>api(context.root+'/plans/'+encodeURIComponent(id)+'/convert','POST',payload),async result=>{if(valid()){await preload();if(valid())await render()}converted=result;return result});
 function controls(){if(!valid())return;const data=reader.data,unconverted=data?.rows.some(r=>!r.converted_id);save.hidden=!!converted||!!data&&!unconverted;save.disabled=busy||reader.pending||!submission.pending&&(!data||reader.stale||!data.can_convert||!$('#legacyReviewAck').checked);save.textContent=submission.pending?(submission.committed?'刷新转换结果':'核对转换结果'):'确认转换';$('#legacyReviewReload').disabled=busy||reader.pending||!!submission.pending;$('#legacyReviewExport').disabled=busy||!data||reader.stale;$('#legacyReviewAck').disabled=busy||!!submission.pending;$('#legacyReviewAck').closest('label').hidden=!writable()||!data||!data.can_convert||!unconverted||!!converted;save.hidden||=!writable();cancel.disabled=busy;$('#modalClose').disabled=busy}
 function draw(data){if(!valid())return;$('#modalTitle').textContent=data.name+' · 原计划核对';$('#legacyReviewStatus').textContent=data.can_convert?'已读取 '+data.rows.length+' 项业务，以下日期最多列出后续8次。转换保留已完成次数，不重记历史账目。':'原资料或转换结果存在变化，请先核对下方提示。';$('#legacyReviewRows').innerHTML=(data.warnings||[]).map(text=>'<p class="note">'+esc(text)+'</p>').join('')+data.rows.map((row,i)=>{
  const p=row.plan,op=p.template,account=(state.refs.Account||[]).find(a=>a.AccountID===op.account_id),cash=(state.refs.Account||[]).find(a=>a.AccountID===op.to_account_id),category=(state.refs.Subject||[]).find(c=>c.SubjectID===op.category_id),fund=(state.refs.Fund||[]).find(f=>f.FundID===op.fund_id),target=converted?.ids[i]||row.converted_id;
  return '<section class="legacy-review-item"><h3>'+esc(scheduleKindNames[op.kind]||operationNames[op.kind]||op.kind)+(target?' · 已转换':'')+'</h3><dl>'+[['业务账户',account?.AccountName||'未找到账户'],['资金账户',cash?.AccountName],['分类',category?.SubjectName],['基金',fund?.FundName],['单笔金额',op.amount?money(op.amount,row.currency):'执行时按合约计算'],['末期单笔调整',Number(p.final_adjustment||0)!==0?money(p.final_adjustment,row.currency):''],['原尾差金额',Number(row.remainder_amount||0)!==0?money(row.remainder_amount,row.currency):''],['原尾差选项',Number(row.remainder_amount||0)!==0?String(row.remainder_mode):''],['单笔手续费',op.fee?money(op.fee,row.currency):''],['每次生成',scheduleTransactionsPerRun(p)+' 笔'],['已完成',p.completed+' 次'],['剩余执行',row.remaining<0?'持续循环':row.remaining+' 次'],['执行间隔',p.unit==='once'?'一次性':'每 '+p.interval+' '+({day:'天',week:'周',month:'月',year:'年'})[p.unit]],['截止日期',p.end],['原状态',p.paused?'暂停':'启用']].filter(([_key,value])=>value!==undefined&&value!=='').map(([key,value])=>'<div><dt>'+esc(key)+'</dt><dd>'+esc(value)+'</dd></div>').join('')+'</dl><p class="file-info">'+(row.dates.length?'后续日期：'+row.dates.map(esc).join('、'):'没有后续日期')+'</p>'+(op.remark?'<p class="file-info">备注：'+esc(op.remark)+'</p>':'')+(row.remainder_note?'<p class="file-info">'+esc(row.remainder_note)+'</p>':'')+(row.warning?'<p class="note">'+esc(row.warning)+'</p>':'')+(target?'<p class="file-info">本页展示原资料，当前执行进度与修改请查看周期计划。</p><button type="button" data-converted-plan="'+esc(target)+'">查看周期计划</button>':'')+'</section>';
 }).join('');form.querySelectorAll('[data-converted-plan]').forEach(button=>button.onclick=()=>{if(valid()&&!busy)showScheduleDetail(button.dataset.convertedPlan).catch(notice)});controls()}
 async function load(){if(!valid()||busy||reader.pending||submission.pending)return;$('#modalError').textContent='';$('#legacyReviewAck').checked=false;try{const loading=reader.load();controls();const data=await loading;if(data)draw(data)}catch(error){if(valid()){$('#legacyReviewStatus').textContent='暂时无法转换，请按提示核对原计划。';$('#modalError').textContent=error.message;reader.invalidate()}}finally{controls()}}
 $('#legacyReviewReload').onclick=load;$('#legacyReviewAck').onchange=controls;
 $('#legacyReviewExport').onclick=()=>{if(!valid()||!reader.data||reader.stale)return;return exportRowsCSV(legacyPlanReviewExport({...reader.data,rows:reader.data.rows.map((row,i)=>({...row,converted_id:converted?.ids[i]||row.converted_id}))}),[['name','计划名称'],['remainder_mode','原尾差选项'],['remainder_amount','原尾差金额'],['remainder_note','原尾差执行说明'],['business','业务'],['account','业务账户'],['currency','币种'],['amount','普通单笔金额'],['final_adjustment','末期单笔金额调整'],['fee','单笔手续费'],['quantity','单笔份额'],['transactions_per_run','每次生成笔数'],['start','首次日期'],['end','截止日期'],['next','下次日期'],['unit','周期单位'],['interval','间隔'],['limit','总次数'],['completed','已完成'],['remaining','后续次数'],['weekdays','允许星期（周一为1）'],['paused','原状态'],['execution','转换执行方式'],['warning','需核对内容'],['source','原明细标识'],['converted','周期计划标识'],['template','完整业务明细']].map(([key,label])=>({key,label})),'RICHME-原计划核对.csv')};
 form.onsubmit=async event=>{event.preventDefault();if(!valid()||busy||save.disabled||save.hidden)return;busy=true;state.recordBusy=true;$('#modalError').textContent='';controls();try{await submission.submit({etag:reader.data.etag,request_id:request});if(valid()){draw(reader.data);$('#legacyReviewStatus').textContent='转换完成。可查看每项周期计划，核对后再选择自动执行。'}}catch(error){if(valid()){$('#modalError').textContent=submission.committed?'计划已转换，刷新失败：'+error.message:error.status===409?'原资料或周期计划已变化，请重新读取后核对。':error.message;if(error.status===409)reader.invalidate();if(submission.pending)$('#legacyReviewStatus').textContent='结果待核对，再次点击将沿用同一请求，避免重复创建。'}}finally{busy=false;state.recordBusy=false;controls()}};
 controls();await load();
}
