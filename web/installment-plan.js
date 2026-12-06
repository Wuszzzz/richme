'use strict';
const installmentPreviewStates=new WeakMap();
const installmentFeeNames={none:'免手续费',first_period:'首期一次性收取',per_period:'每期收取',total:'总手续费分摊',upfront:'办理时收取',flat_rate:'按原本金费率',reducing_rate:'按剩余本金费率',annual_rate:'按剩余本金年费率'};
const installmentInterestNames={none:'免利息',first_period:'首期一次性收取',per_period:'每期收取',total:'总利息分摊'};
function installmentFieldsHTML(kind,values={}){
 if(!['installment_purchase','installment_bill'].includes(kind)||!state.workflowFeatures?.installment_plan)return '';
 const feeMode=values.fee_mode||(Number(values.fee)?'per_period':'none');
 const execution=state.workflowFeatures?.installment_execution&&!values.id?'<h3 class="installment-execution-title">入账方式</h3><div class="form-grid">'+select('installment_post_first','保存时生成首期',opt('true','生成首期记录',values.installment_execution?.post_first!==false)+opt('false','稍后入账',values.installment_execution?.post_first===false))+select('installment_automatic','后续各期',opt('false','到期后手动确认',!values.installment_execution?.automatic)+opt('true','到期自动记账',!!values.installment_execution?.automatic))+'</div><p class="file-info">生成首期会按首期日期记账，即使该日期尚未到来。后续自动记账需要服务持续运行；这里只记录账目，不会向银行扣款。</p>':'';
 return '<section class="installment-terms"><h3>分摊安排</h3><div class="form-grid">'+select('installment_remainder','本金零头计入',opt('first','首期',values.installment_remainder==='first')+opt('last','最后一期',values.installment_remainder!=='first'))+select('fee_mode','手续费收取',Object.entries(installmentFeeNames).map(([key,name])=>opt(key,name,key===feeMode)).join(''))+input('fee','手续费金额',values.fee||'0','type="number" min="0" step="0.01"')+input('fee_rate','费率（0.01 表示 1%）',values.fee_rate||'0','type="number" min="0" max="10" step="0.00000001"')+select('interest_mode','利息收取',Object.entries(installmentInterestNames).map(([key,name])=>opt(key,name,key===(values.interest_mode||'none'))).join(''))+input('interest','利息金额',values.interest||'0','type="number" min="0" step="0.01"')+'</div><p class="file-info">普通每期本金四舍五入到分，差额计入所选期数。手续费和利息分别核对；这只记录账目，不会向银行申请分期。</p>'+execution+'<div class="setup-actions"><button type="button" id="installmentPreviewButton">预览每期金额</button><button type="button" id="installmentPreviewExport" disabled>导出预览</button></div><p id="installmentPreviewStatus" role="status" class="file-info">先核对每期金额，再保存分期。</p><div id="installmentPreviewContent"></div></section>';
}
function collectInstallmentFields(op,form){
 if(!['installment_purchase','installment_bill'].includes(op.kind))return;
 for(const key of ['installment_remainder','fee_mode','fee_rate','interest_mode'])if(form.has(key))op[key]=form.get(key);
 if(op.fee_mode==='none')op.fee='0';
 if(op.interest_mode==='none')op.interest='0';
 if(state.workflowFeatures?.installment_execution&&form.has('installment_post_first')&&form.has('installment_automatic'))op.installment_execution={post_first:form.get('installment_post_first')==='true',automatic:form.get('installment_automatic')==='true'};
}
function installmentPreviewReader(read,current,signature){
 let serial=0,pending=false,data=null,stamp='';
 return {get data(){return data},get pending(){return pending},get current(){return !!data&&!pending&&signature()===stamp},invalidate(){serial++;pending=false},async load(body){
  const version=++serial,expected=signature();pending=true;stamp='';
  try{const result=await read(JSON.parse(JSON.stringify(body)));if(!current()||version!==serial||signature()!==expected)return null;
   if(!Array.isArray(result.rows)||!result.rows.length||result.rows.length>120||!result.currency||result.rows.some((r,i)=>r.period!==i+1||!/^\d{4}-\d{2}-\d{2}$/.test(r.date)))throw Error('分期预览不完整，请重新核对');
   for(const row of result.rows)for(const key of ['principal','fee','interest','total'])if(!/^\d+\.\d{2}$/.test(row[key]))throw Error('分期金额不完整，请重新核对');
   data=result;stamp=expected;return result;
  }finally{if(version===serial)pending=false}
 }};
}
function installmentPlanHTML(plan,offset=0){
 return '<div class="installment-summary">'+[['总本金',plan.principal],['手续费合计',plan.fee],['利息合计',plan.interest],['总计',plan.total]].map(([name,value])=>'<div><small>'+name+'</small><b>'+esc(money(value,plan.currency))+'</b></div>').join('')+'</div>'+(Number(plan.upfront_fee)?'<p class="file-info">办理时收取手续费 '+esc(money(plan.upfront_fee,plan.currency))+'；下表列示各期入账金额。</p>':'')+'<div class="installment-lines">'+plan.rows.slice(offset,offset+20).map(r=>'<article><header><b>第 '+r.period+' 期 · '+esc(r.date)+'</b><strong>'+esc(money(r.total,plan.currency))+'</strong></header><dl>'+[['本金',r.principal],['手续费',r.fee],['利息',r.interest]].map(([name,value])=>'<div><dt>'+name+'</dt><dd>'+esc(money(value,plan.currency))+'</dd></div>').join('')+'</dl></article>').join('')+'</div><div class="pager"><span>'+(offset+1)+'–'+Math.min(offset+20,plan.rows.length)+' / '+plan.rows.length+' 期</span><button type="button" data-installment-page="'+Math.max(0,offset-20)+'" '+(!offset?'disabled':'')+'>上一页</button><button type="button" data-installment-page="'+(offset+20)+'" '+(offset+20>=plan.rows.length?'disabled':'')+'>下一页</button></div>';
}
function exportInstallmentPlan(plan){return exportRowsCSV(plan.rows.map((r,i)=>({...r,currency:plan.currency,upfront_fee:i?'0.00':plan.upfront_fee})),[['period','期数'],['date','入账日期'],['principal','本金'],['fee','手续费'],['interest','利息'],['total','每期总额'],['currency','币种'],['upfront_fee','办理时手续费（仅首行列示）']].map(([key,label])=>({key,label})),'RICHME-分期金额.csv')}
function bindInstallmentPlan(form,existing){
 const button=form.querySelector('#installmentPreviewButton');if(!button)return;
 const context=bookReadContext(),valid=()=>context.current()&&form.isConnected&&$('#modal').open;
 const operation=()=>collectRecordOperation(new FormData(form),existing,''),signature=()=>JSON.stringify(operation());
 const reader=installmentPreviewReader(body=>api(context.root+'/installments/preview','POST',body),valid,signature);
 installmentPreviewStates.set(form,reader);
 const status=form.querySelector('#installmentPreviewStatus'),exportButton=form.querySelector('#installmentPreviewExport'),content=form.querySelector('#installmentPreviewContent');
 const controls=()=>{button.disabled=reader.pending;exportButton.disabled=!reader.current;if(reader.pending)status.textContent='正在核对每期金额…';else if(reader.data)status.textContent=reader.current?'共 '+reader.data.rows.length+' 期，已核对本金、手续费与利息。':'内容已变化，请重新预览。';content.querySelectorAll('[data-installment-page]').forEach(b=>b.disabled=!reader.current||b.dataset.end==='1')};
 const draw=(plan,offset=0)=>{content.innerHTML=(plan.execution?'<p class="note">'+(plan.execution.post_first?'保存时生成第1期，日期 '+esc(plan.rows[0].date)+'，金额 '+esc(money(plan.rows[0].total,plan.currency))+'。':'保存后保留安排，首期稍后入账。')+(plan.execution.automatic?'后续到期自动记账。':'后续到期后手动确认。')+'</p>':'')+installmentPlanHTML(plan,offset);content.querySelectorAll('[data-installment-page]').forEach(b=>{if(b.disabled)b.dataset.end='1';b.onclick=()=>{if(reader.current)draw(plan,Number(b.dataset.installmentPage))}});controls()};
 const updateFields=()=>{
  const f=form.elements,mode=f.fee_mode.value,rate=['flat_rate','reducing_rate','annual_rate'].includes(mode);
  for(const [el,hidden]of [[f.fee,mode==='none'||rate],[f.fee_rate,!rate],[f.interest,f.interest_mode.value==='none']]){el.disabled=hidden;el.closest('label').hidden=hidden}
  const caption=f.fee.closest('label').querySelector('.form-field-caption');if(caption)caption.textContent=mode==='per_period'?'每期手续费':mode==='total'?'总手续费':'手续费金额';
  const interestCaption=f.interest.closest('label').querySelector('.form-field-caption');if(interestCaption)interestCaption.textContent=f.interest_mode.value==='per_period'?'每期利息':f.interest_mode.value==='total'?'总利息':'利息金额';
 };
 form.elements.fee_mode.addEventListener('change',updateFields);form.elements.interest_mode.addEventListener('change',updateFields);updateFields();
 for(const event of ['input','change'])form.addEventListener(event,()=>{reader.invalidate();controls()});
 button.onclick=async()=>{if(reader.pending||!valid())return;try{if(!form.reportValidity())return;validateRecordChoices(form);$('#modalError').textContent='';const loading=reader.load({operation:operation(),transaction_id:existing?.id||''});controls();const result=await loading;if(result&&valid())draw(result)}catch(error){if(valid()){$('#modalError').textContent=error.message;status.textContent='预览未完成，请核对后重试。'}}finally{if(valid())controls()}};
 exportButton.onclick=()=>{if(valid()&&reader.current)return exportInstallmentPlan(reader.data)};
}
function validateInstallmentPlanBeforeSave(form){const reader=installmentPreviewStates.get(form);if(reader&&!reader.current)throw Error(reader.pending?'分期金额正在核对，请稍候':'请先预览并核对最新的每期金额')}
async function showSavedInstallmentPlan(account,id){
 if(state.workflowFeatures?.installment_execution)return showInstallmentExecution(account,id);
 const opening=scheduleOpeningContext(),result=await api(opening.root+'/accounts/'+encodeURIComponent(account.AccountID)+'/supplement');if(!opening.current())return;const context=bookReadContext();
 const row=result.installments?.find(r=>r.CreditCardInstallmentID===id);if(!row?.plan)throw Error('当前分期资料没有完整的逐期金额，请先核对原记录');
 const plan={...row.plan,currency:account.Currency};dialog('分期安排与金额','<p class="file-info">已入账 '+row.PeriodCompleted+' / '+row.Period+' 期 · 剩余本金 '+esc(money(row.remaining_principal,account.Currency))+'</p><div id="savedInstallmentPlan"></div>',async()=>{});$('#modal').classList.add('life-dialog');lifeCloseOnly();
 const form=$('#modalForm'),draw=offset=>{if(!context.current()||!form.isConnected)return;$('#savedInstallmentPlan').innerHTML=installmentPlanHTML(plan,offset);form.querySelectorAll('[data-installment-page]').forEach(b=>b.onclick=()=>draw(Number(b.dataset.installmentPage)))};draw(0);
 form.querySelector('.modal-buttons').insertAdjacentHTML('afterbegin','<button type="button" id="savedInstallmentExport">导出全部期数</button>');$('#savedInstallmentExport').onclick=()=>exportInstallmentPlan(plan);
}

// Keep an uncertain write immutable. Once acknowledged, retries only refresh.
function installmentActionSubmission(write,refresh){
 let pending=null,committed=false;
 return {get pending(){return pending},get committed(){return committed},async submit(action){
  if(!committed){pending||=JSON.parse(JSON.stringify(action));try{await write(pending);committed=true}catch(error){if(error.status&&error.status<500)pending=null;throw error}}
  await refresh();pending=null;committed=false;
 }};
}
function installmentExecutionStatus(v){return !v.revision?'尚未启用执行管理':v.completed>=v.periods?'全部已入账':v.automatic?(v.paused?'自动入账已暂停':'到期自动入账'):'到期手动确认'}
function installmentExecutionHistoryHTML(data,offset=0){
 const rows=data.runs||[],currency=data.plan.currency;
 return (data.settlement_id?'<button type="button" class="installment-settlement" data-installment-trans="'+esc(data.settlement_id)+'">已提前结清 · 查看结清记录 ›</button>':'')+(rows.length?'<div class="installment-history">'+rows.slice(offset,offset+20).map(r=>'<button type="button" data-installment-trans="'+esc(r.trans_id)+'"><b>第 '+Number(r.period)+' 期 · '+esc(r.date)+'</b><span>本金 '+esc(money(r.principal,currency))+' · 手续费 '+esc(money(r.fee,currency))+' · 利息 '+esc(money(r.interest,currency))+'</span><small>'+esc(r.remark||'查看原账目')+' ›</small></button>').join('')+'</div><div class="pager"><span>'+(offset+1)+'–'+Math.min(offset+20,rows.length)+' / '+rows.length+' 笔</span><button type="button" data-installment-history-page="'+Math.max(0,offset-20)+'" '+(!offset?'disabled':'')+'>上一页</button><button type="button" data-installment-history-page="'+(offset+20)+'" '+(offset+20>=rows.length?'disabled':'')+'>下一页</button></div>':'<div class="empty">尚无已入账记录</div>');
}
async function showInstallmentExecution(account,id){
 const opening=scheduleOpeningContext(),path=opening.root+'/installments/'+encodeURIComponent(id);let data;
 try{data=await api(path+'/execution')}catch(error){if(opening.current())throw error;return}if(!opening.current())return;
 const context=bookReadContext();dialog('分期安排','<div id="installmentExecutionSummary"></div><div id="installmentExecutionActions" class="installment-execution-actions"></div><p id="installmentExecutionStatus" class="file-info" role="status"></p><div id="installmentExecutionRetry"></div><div class="installment-tabs" role="tablist" aria-label="分期内容"><button type="button" role="tab" data-installment-tab="plan">逐期安排</button><button type="button" role="tab" data-installment-tab="history">已入账记录</button></div><div id="installmentExecutionContent"></div>',async()=>{});$('#modal').classList.add('life-dialog');lifeCloseOnly();
 const form=$('#modalForm'),valid=()=>context.current()&&form.isConnected&&$('#modal').open,view=lifeView('installment:'+(state.user?.id||'')+':'+id);let busy=false,stale=false,tab=view.tab==='history'?'history':'plan',planOffset=Number(view.planOffset)||0,historyOffset=Number(view.historyOffset)||0;
 const submission=installmentActionSubmission(async action=>{if(!valid())throw Error('当前账本或页面已变化，请重新读取');const result=await api(path+action.suffix,action.method,action.body);if(action.suffix==='/execute'?!result?.id:result?.ok!==true)throw Error('操作结果不完整，请用相同请求重新核对');return result},async()=>{if(!valid())return;await preload();if(!valid())return;await render();if(!valid())return;const updated=await api(path+'/execution');if(valid())data=updated});
 state.recordCloseGuard=async()=>!busy;$('#lifeCloseModal').onclick=()=>requestModalClose();
 const controls=()=>{if(!valid())return;form.querySelectorAll('button').forEach(b=>{if(b.dataset.installmentEdge==='1')return;b.disabled=busy||!!submission.pending&&!['lifeCloseModal','installmentExecutionRetryButton'].includes(b.id)||stale&&['installmentAutomatic','installmentManual','installmentPause','installmentExecute','installmentUndo'].includes(b.id)});$('#modalClose').disabled=busy};
 async function perform(action,confirmation){
  if(busy||!valid()||!submission.pending&&confirmation&&!confirm(confirmation))return;busy=true;state.recordBusy=true;controls();$('#modalError').textContent='';
  try{await submission.submit(action);if(valid())draw()}
  catch(error){if(valid()){if(error.status&&error.status<500)stale=true;$('#modalError').textContent=(submission.committed?'操作已完成，刷新失败：':'')+error.message;$('#installmentExecutionStatus').textContent=submission.pending?(submission.committed?'再次核对只刷新记录，不会重复操作。':'结果尚未确认，将用相同请求核对。'):'请重新读取最新安排后再操作。';$('#installmentExecutionRetry').innerHTML='<button type="button" id="installmentExecutionRetryButton">'+(submission.pending?'核对本次结果':'重新读取安排')+'</button>';$('#installmentExecutionRetryButton').onclick=()=>submission.pending?perform(null):reload()}}
  finally{busy=false;state.recordBusy=false;controls()}
 }
 async function reload(){if(busy||!valid())return;busy=true;controls();try{const result=await api(path+'/execution');if(valid()){data=result;stale=false;$('#modalError').textContent='';draw()}}catch(error){if(valid())$('#modalError').textContent=error.message}finally{busy=false;controls()}}
 function act(suffix,method,body,confirmation){return perform({suffix,method,body:{...body,revision:data.execution.revision,request_id:crypto.randomUUID()}},confirmation)}
 function drawContent(){
  if(!valid())return;const rows=data.runs||[];historyOffset=Math.min(historyOffset,Math.max(0,Math.ceil(rows.length/20)-1)*20);planOffset=Math.min(planOffset,Math.max(0,Math.ceil(data.plan.rows.length/20)-1)*20);Object.assign(view,{tab,planOffset,historyOffset});
  $('#installmentExecutionContent').innerHTML=tab==='plan'?installmentPlanHTML(data.plan,planOffset):installmentExecutionHistoryHTML(data,historyOffset);
  form.querySelectorAll('[data-installment-tab]').forEach(b=>{b.setAttribute('aria-selected',String(b.dataset.installmentTab===tab));b.onclick=()=>{if(!busy&&!submission.pending){tab=b.dataset.installmentTab;drawContent()}}});
  for(const [selector,key]of [['[data-installment-page]','installmentPage'],['[data-installment-history-page]','installmentHistoryPage']])form.querySelectorAll(selector).forEach(b=>{if(b.disabled)b.dataset.installmentEdge='1';b.onclick=()=>{if(busy||submission.pending)return;if(key==='installmentPage')planOffset=Number(b.dataset[key]);else historyOffset=Number(b.dataset[key]);drawContent()}});
  form.querySelectorAll('[data-installment-trans]').forEach(b=>b.onclick=()=>{if(!busy&&!submission.pending)loadTransaction(b.dataset.installmentTrans,{returnLabel:'返回分期安排',returnTo:()=>{if(context.current())return showInstallmentExecution(account,id)}}).catch(notice)});controls();
 }
 function draw(){
  if(!valid())return;const v=data.execution,p=data.plan,remaining=p.rows.slice(v.completed).reduce((sum,r)=>sum+BigInt(r.principal.replace('.','')),0n),remainingText=(remaining/100n)+'.'+String(remaining%100n).padStart(2,'0');
  $('#installmentExecutionSummary').innerHTML='<p class="file-info">'+esc(account.AccountName||'信用卡')+' · '+esc(installmentExecutionStatus(v))+'</p><div class="installment-summary">'+[['已入账',v.completed+' / '+v.periods+' 期'],['下期日期',v.next||'已完成'],['剩余本金',money(remainingText,p.currency)],['总本金',money(p.principal,p.currency)]].map(([name,value])=>'<div><small>'+esc(name)+'</small><b>'+esc(value)+'</b></div>').join('')+'</div>';
  $('#installmentExecutionStatus').textContent='手动确认每次只记下一期。撤销最后一次入账会暂停自动执行；已锁定或有关联依赖的账目须先核对。';$('#installmentExecutionRetry').innerHTML='';
  $('#installmentExecutionActions').innerHTML='<button type="button" id="installmentPlanExport">导出全部安排</button><button type="button" id="installmentHistoryExport" '+(!(data.runs||[]).length?'disabled data-installment-edge="1"':'')+'>导出入账记录</button><button type="button" id="installmentExecutionReload">刷新</button>'+(writable()?(v.next?'<button type="button" id="installmentAutomatic">'+(v.automatic?'改为手动确认':'开启自动入账')+'</button>':'')+(!v.revision&&v.next?'<button type="button" id="installmentManual">启用手动确认</button>':'')+(v.automatic&&v.next?'<button type="button" id="installmentPause">'+(v.paused?'恢复自动入账':'暂停自动入账')+'</button>':'')+(v.revision&&v.next&&v.next<=today()?'<button type="button" id="installmentExecute" class="primary">确认下一期</button>':'')+((data.runs||[]).length||data.settlement_id?'<button type="button" id="installmentUndo" class="danger">撤销最后一次</button>':''):'');
  const bind=(id,fn)=>{const b=form.querySelector('#'+id);if(b)b.onclick=fn};
  bind('installmentPlanExport',()=>exportInstallmentPlan(p));bind('installmentHistoryExport',()=>exportRowsCSV(data.runs.map(r=>({...r,currency:p.currency})),[['period','期数'],['date','实际入账日期'],['principal','本金'],['fee','手续费'],['interest','利息'],['currency','币种'],['trans_id','账目标识'],['remark','备注']].map(([key,label])=>({key,label})),'RICHME-分期入账记录.csv'));
  bind('installmentExecutionReload',reload);bind('installmentAutomatic',()=>act('/execution','PUT',{automatic:!v.automatic,paused:false},v.automatic?'后续各期改为手动确认？':'开启到期自动入账？已到期的期数会依次补记。'));bind('installmentManual',()=>act('/execution','PUT',{automatic:false,paused:false}));bind('installmentPause',()=>act('/execution','PUT',{automatic:true,paused:!v.paused},v.paused?'恢复到期自动入账？':'暂停后续自动入账？已记账目会保留。'));
  bind('installmentExecute',()=>act('/execute','POST',{},'确认第 '+(v.completed+1)+' 期入账，金额 '+money(p.rows[v.completed].total,p.currency)+'？'));bind('installmentUndo',()=>act('/undo','POST',{},'撤销最后一次'+(data.settlement_id?'提前结清':'分期入账')+'并暂停自动执行？'));drawContent();
 }
 draw();
}
