'use strict';
const scheduleKindNames={expense:'日常支出',income:'日常收入',transfer:'转账',insurance_pay:'缴纳保费',insurance_return:'保费返还',insurance_dividend:'保险分红',fund_buy:'基金定投申购',fund_sell:'基金定期赎回'};
function scheduleRemainderNote(p){return Number(p.final_adjustment||0)!==0?'末期每笔调整 '+p.final_adjustment+'，第 '+p.limit+' 次的单笔金额按普通期额加此调整。':''}
function scheduleSummary(p){const op=p.template,a=state.refs.Account?.find(a=>a.AccountID===op.account_id),fund=state.refs.Fund?.find(f=>f.FundID===op.fund_id);return [a?.AccountName,fund?.FundName,op.quantity?num(op.quantity)+' 份':op.amount?(p.amortization?'下期 ':Number(p.final_adjustment||0)!==0?'普通期额 ':'')+money(op.amount,a?.Currency):'',Number(p.final_adjustment||0)!==0?'末期每笔调整 '+p.final_adjustment:'',scheduleTransactionsPerRun(p)>1?'每次 '+scheduleTransactionsPerRun(p)+' 笔（单笔如上）':''].filter(Boolean).join(' · ')}
async function renderSchedules(){
 const request=viewReadContext('renderSchedules'),context=bookReadContext(),plans=await api(context.root+'/schedules');if(!request.current()||state.module!=='plans')return;
 const view=scheduleView();view.status||='all';view.kind||='';view.sort||='next';view.offset||=0;
 const kinds=[...new Set(plans.map(p=>p.template.kind))];
 $('#page').innerHTML='<div class="life-page-heading"><div><h2>周期记账</h2><p>管理规律的收支和定投，核对每一次执行。</p></div><div class="life-heading-actions">'+(writable()?'<button id="newSchedule" class="primary">＋ 新建计划</button>':'')+'<button id="scheduleExport">导出筛选计划</button><button id="legacyPlans">原计划资料</button></div></div><section class="schedule-workspace"><div class="schedule-filters"><input id="scheduleSearch" type="search" aria-label="搜索周期计划" placeholder="搜索名称、账户、产品或备注" value="'+esc(view.search||'')+'"><select id="scheduleStatus" aria-label="计划状态">'+opt('all','全部状态',view.status==='all')+Object.entries(scheduleStatusNames).map(([key,name])=>opt(key,name,view.status===key)).join('')+'</select><select id="scheduleKind" aria-label="计划业务类型">'+opt('','全部业务',!view.kind)+kinds.map(kind=>opt(kind,scheduleKindNames[kind]||operationNames[kind]||kind,view.kind===kind)).join('')+'</select><select id="scheduleSort" aria-label="计划排序">'+opt('next','按下次执行日期',view.sort==='next')+opt('name','按计划名称',view.sort==='name')+'</select></div><p id="scheduleCount" class="file-info" role="status"></p><div id="scheduleRows" class="life-card-grid"></div><div id="schedulePager" class="pager"></div></section>';
 const section=$('.schedule-workspace'),valid=()=>request.current()&&context.current()&&section.isConnected;
 function draw(){
  if(!valid())return;const all=scheduleFilteredRows(plans,view),rows=schedulePageRows(all,view);
  $('#scheduleCount').textContent='筛选 '+all.length+' 项 / 全部 '+plans.length+' 项 · 待执行 '+plans.filter(p=>scheduleStatus(p)==='due').length+' 项';
  $('#scheduleRows').innerHTML=rows.map(p=>'<section class="card schedule-card"><div class="life-card-head"><span class="life-letter-mark">'+icon('plans')+'</span><div><h3>'+esc(p.name)+'</h3><small>'+esc(scheduleKindNames[p.template.kind]||operationNames[p.template.kind]||p.template.kind)+' · '+(p.automatic?'自动记账':'手动确认')+'</small></div><span class="life-pill schedule-status-'+scheduleStatus(p)+'">'+scheduleStatusNames[scheduleStatus(p)]+'</span></div><p class="life-card-note">'+esc(scheduleSummary(p))+'</p><div class="life-detail-line"><span>'+(p.unit==='once'?'仅执行一次':'每 '+p.interval+' '+({day:'天',week:'周',month:'月',year:'年'})[p.unit])+'</span><b>'+esc(p.next||p.blocked||(p.paused?'已暂停':'已完成'))+'</b></div><div class="life-detail-line"><span>已执行</span><b>'+p.completed+' / '+(p.unit==='once'?1:p.limit||'不限')+' 次</b></div><div class="life-card-actions"><button type="button" data-view-schedule="'+esc(p.id)+'">计划与执行记录</button>'+(writable()?'<button type="button" data-edit-schedule="'+esc(p.id)+'">编辑</button>'+(p.amortization?'':'<button type="button" data-copy-schedule="'+esc(p.id)+'">复制</button>')+'<button type="button" data-toggle-schedule="'+esc(p.id)+'">'+(p.paused?'恢复':'暂停')+'</button>'+(scheduleStatus(p)==='due'?'<button type="button" class="primary" data-run-schedule="'+esc(p.id)+'">确认本次执行</button>':''):'')+'</div></section>').join('')||(plans.length?lifeEmpty('没有匹配的周期计划','调整名称、状态或业务筛选后再查看。'):lifeEmpty('把规律的账目安排好','支持日常收支、转账、保费与基金定投。'));
  $('#schedulePager').innerHTML='<span>'+(all.length?view.offset+1:0)+'–'+Math.min(view.offset+20,all.length)+' / '+all.length+'</span><button type="button" data-schedule-page="-20" '+(!view.offset?'disabled':'')+'>上一页</button><button type="button" data-schedule-page="20" '+(view.offset+20>=all.length?'disabled':'')+'>下一页</button>';
  const find=id=>plans.find(p=>p.id===id);
  section.querySelectorAll('[data-view-schedule]').forEach(b=>b.onclick=()=>{if(valid())showScheduleDetail(b.dataset.viewSchedule).catch(notice)});
  section.querySelectorAll('[data-edit-schedule]').forEach(b=>b.onclick=()=>{if(valid())scheduleForm(find(b.dataset.editSchedule))});
  section.querySelectorAll('[data-copy-schedule]').forEach(b=>b.onclick=()=>{if(valid())scheduleForm(scheduleClone(find(b.dataset.copySchedule)),{copy:true})});
  section.querySelectorAll('[data-run-schedule]').forEach(b=>b.onclick=()=>{if(valid())confirmSchedule(b.dataset.runSchedule).catch(notice)});
  section.querySelectorAll('[data-schedule-page]').forEach(b=>b.onclick=()=>{view.offset+=Number(b.dataset.schedulePage);draw()});
  section.querySelectorAll('[data-toggle-schedule]').forEach(b=>b.onclick=async()=>{if(!valid()||b.disabled)return;const p=find(b.dataset.toggleSchedule);b.disabled=true;try{await api(context.root+'/schedules/'+p.id,'PUT',{...p,paused:!p.paused,request_id:crypto.randomUUID()});if(valid())await render()}catch(error){if(valid())notice(error)}finally{if(b.isConnected)b.disabled=false}});
 }
 for(const [id,key,event]of [['scheduleSearch','search','oninput'],['scheduleStatus','status','onchange'],['scheduleKind','kind','onchange'],['scheduleSort','sort','onchange']])$('#'+id)[event]=e=>{view[key]=e.target.value;view.offset=0;draw()};
 lifeButton('newSchedule',()=>{if(valid())return scheduleForm()});lifeButton('legacyPlans',()=>modernNavigate('legacyPlans','PlanRemind'));
 lifeButton('scheduleExport',async()=>{if(!valid())return;const button=$('#scheduleExport');button.disabled=true;try{await exportRowsCSV(scheduleExportRows(plans,view),[['final_adjustment','末期单笔金额调整'],['amortization_rounding','待摊分摊规则'],['amortization_total','待摊总额'],['amortization_remainder','摊销尾差'],['name','计划名称'],['status','状态'],['kind','业务'],['account','业务账户'],['currency','币种'],['cash','资金账户'],['category','分类'],['amount','单笔／下期金额'],['transactions_per_run','每次生成笔数'],['quantity','每次份额'],['fund','基金'],['fee','手续费'],['fee_account','手续费账户'],['discount','优惠'],['included','计入收支'],['start','首次日期'],['end','截止日期'],['next','下次日期'],['interval','间隔'],['unit','周期'],['limit','总次数'],['completed','已执行次数'],['automatic','执行方式'],['remind_days','提前提醒天数（0为当天）'],['weekdays','允许星期'],['month_days','每月执行日'],['exclude_dates','跳过日期'],['tags','标签'],['remark','备注']].map(([key,label])=>({key,label})),'RICHME-周期计划.csv')}finally{if(button.isConnected)button.disabled=false}});
 draw();
}
async function confirmSchedule(id){
 if(!writable())return;
 const opening=scheduleOpeningContext();let data;
 try{data=await api(opening.root+'/schedules/'+encodeURIComponent(id))}catch(error){if(opening.current())throw error;return}if(!opening.current())return;
 const context=bookReadContext(),p=data.plan,op=data.operation,fund=op.kind==='fund_buy'||op.kind==='fund_sell',request=crypto.randomUUID(),currency=(state.refs.Account||[]).find(a=>a.AccountID===op.account_id)?.Currency;
 const count=scheduleTransactionsPerRun(p);
 const batchTotal=!fund?scheduleBatchTotal(data.amount,count):'';
 const fields=fund?'<p class="file-info">'+esc(scheduleSummary(p))+'。'+(data.price_date?'参考净值日期 '+esc(data.price_date)+'。':'')+'请核对机构确认的成交结果。'+(count>1?'本次生成 '+count+' 笔，以下成交数据用于每一笔。':'')+'</p><div class="form-grid">'+input('price','确认单位净值',op.price||'','type="number" min="0.00000001" step="0.00000001" required')+input('quantity','确认份额',op.quantity||'','type="number" min="0.00000001" step="0.00000001" required')+input('fee','确认手续费',op.fee||'0','type="number" min="0" step="0.01" required')+'</div><p class="note" id="scheduleConfirmedAmount"></p>':'<p class="file-info">'+esc(scheduleSummary({...p,template:op,final_adjustment:''}))+'。确认后记入 '+count+' 笔账目'+(count>1?'，每笔模板金额相同':'')+'。</p>';
 dialog('确认执行 · '+p.name,'<p class="file-info">计划日期 '+esc(p.next||'尚无待执行日期')+'</p>'+(data.warning?'<p class="note">'+esc(data.warning)+'；可手工填写已确认的成交结果。</p>':'')+fields+(count>1&&batchTotal?'<p class="note">本次 '+count+' 笔合计 '+money(batchTotal,currency)+'</p>':'')+'<div id="scheduleSaveStatus" class="schedule-save-status" role="status"></div>',async()=>{});
 const modal=$('#modal'),form=$('#modalForm'),save=form.querySelector('.modal-buttons .primary'),cancel=$('#cancelModal'),close=$('#modalClose'),valid=()=>context.current()&&form.isConnected&&modal.open;
 modal.classList.add('life-dialog');save.textContent=count>1?'确认记入 '+count+' 笔':'确认记入账本';let busy=false;
 const signature=()=>JSON.stringify([...new FormData(form)]),initial=signature();
 state.recordCloseGuard=async()=>!busy&&(submission.pending||signature()===initial||await confirmDiscardChanges('还有未保存的成交确认内容，确定放弃修改？'));cancel.onclick=()=>requestModalClose();
 const submission=scheduleSaveSubmission(payload=>api(context.root+'/schedules/'+encodeURIComponent(id)+'/execute','POST',payload),async()=>{
  if(!valid())return;$('#scheduleSaveStatus').textContent='账目已记入，正在刷新余额…';await preload();if(valid())await render();
 });
 form.onsubmit=async event=>{
  event.preventDefault();if(busy||!valid())return;
  const payload={revision:p.revision,request_id:request};if(fund)for(const key of ['price','quantity','fee'])payload[key]=form.elements[key].value;
  busy=true;state.recordBusy=true;$('#modalError').textContent='';const controls=new Map([...form.querySelectorAll('input,select,button')].map(el=>[el,el.disabled]));for(const el of controls.keys())el.disabled=true;close.disabled=true;
  try{await submission.submit(payload);if(valid()){state.recordCloseGuard=null;modal.close();notice('已按计划记入账本')}}
  catch(error){if(valid()){
   $('#modalError').textContent=submission.committed?'账目已记入，刷新失败：'+error.message:error.status===409?'计划已变化，请重新打开核对本次执行。':error.message;
   if(submission.pending){save.textContent=submission.committed?'刷新余额':'核对执行结果';cancel.textContent='关闭';$('#scheduleSaveStatus').textContent=submission.committed?'再次点击只刷新账本，不会重复执行。':'执行结果尚未确认。再次点击使用相同请求核对，不会另记一笔。'}
  }}finally{busy=false;state.recordBusy=false;if(form.isConnected){for(const [el,disabled]of controls)el.disabled=submission.pending&&!el.closest('.modal-buttons')?true:disabled;close.disabled=false;cancel.disabled=false;save.disabled=false}}
 };
 if(fund){const update=()=>{try{const amount=scheduleFundAmount(form.elements.price.value,form.elements.quantity.value,form.elements.fee.value,op.kind);$('#scheduleConfirmedAmount').textContent=(op.kind==='fund_buy'?'预计每笔扣款 ':'预计每笔到账 ')+money(amount,currency)+(count>1?' · '+count+' 笔合计 '+money(scheduleBatchTotal(amount,count),currency):'')}catch(error){$('#scheduleConfirmedAmount').textContent=error.message}};for(const key of ['price','quantity','fee'])form.elements[key].oninput=update;update()}
}
async function showScheduleDetail(id){
 const opening=scheduleOpeningContext();let data;
 try{data=await api(opening.root+'/schedules/'+encodeURIComponent(id))}catch(error){if(opening.current())throw error;return}if(!opening.current())return;
 const context=bookReadContext(),p=data.plan,currency=(state.refs.Account||[]).find(a=>a.AccountID===p.template.account_id)?.Currency;
 const runRows=scheduleHistoryRows(data.runs,currency);
 dialog(p.name+' · 计划与执行记录','<p class="file-info">'+esc(scheduleSummary(p))+'</p><div class="report-detail-summary">'+[['已执行',p.completed+' / '+(p.unit==='once'?1:p.limit||'不限')],['下一次',p.next||p.blocked||(p.paused?'已暂停':'已完成')],['执行方式',p.automatic?'自动记账':'手动确认']].map(([n,v])=>'<div><small>'+n+'</small><b>'+esc(v)+'</b></div>').join('')+'</div><p class="file-info">'+(p.remind_days!=null?(p.remind_days?'提前 '+p.remind_days+' 天提醒':'执行当天提醒')+'。':'')+'后续计划日期：'+data.dates.map(esc).join('、')+(data.dates.length===24?' …':'')+'</p>'+(data.warning?'<p class="note">'+esc(data.warning)+'</p>':'')+'<div id="scheduleRunRows" class="report-detail-cards schedule-run-cards"></div><div id="scheduleRunsPager" class="pager"></div><p class="file-info">每一期的全部账目一起撤销；任意一笔已锁定或存在后续交易依赖时，整期保留。撤销后暂停计划，核对后可恢复。</p><div id="scheduleDetailStatus" class="schedule-save-status" role="status"></div>',async()=>{});
 $('#modal').classList.add('life-dialog');lifeCloseOnly();
 const form=$('#modalForm'),modal=$('#modal'),valid=()=>context.current()&&form.isConnected&&modal.open,buttons=form.querySelector('.modal-buttons');
 buttons.insertAdjacentHTML('afterbegin','<button type="button" id="scheduleRunsExport">导出执行记录</button>'+(writable()?'<button type="button" id="scheduleEdit">编辑计划</button><button type="button" id="scheduleCopy">复制计划</button>'+(runRows.length?'<button type="button" id="scheduleUndo" class="danger">撤销最后一次</button>':'')+(scheduleStatus(p)==='due'?'<button type="button" id="scheduleConfirm" class="primary">确认本次执行</button>':'')+'<button type="button" id="scheduleDelete" class="danger">删除计划</button>':''));
 let busy=false;state.recordCloseGuard=async()=>!busy;$('#lifeCloseModal').onclick=()=>requestModalClose();
 if(Number(p.final_adjustment||0)!==0){const note=document.createElement('p');note.className='note';note.textContent=scheduleRemainderNote(p);form.querySelector('#scheduleRunRows').before(note)}
 if(typeof bindAmortizationScheduleDetail==='function')bindAmortizationScheduleDetail(data,form,valid,()=>context.current());
 const runView=scheduleView();runView.runOffsets||={};const runPage={offset:runView.runOffsets[id]||0};
 function drawRuns(){
  if(!valid())return;const page=scheduleHistoryPage(runRows,runPage);runView.runOffsets[id]=runPage.offset;
  $('#scheduleRunRows').innerHTML=page.map(r=>'<button type="button" data-schedule-trans="'+esc(r.trans_id)+'"><span class="report-card-heading"><b>第 '+(r.occurrence+1)+' 次 · '+esc(r.date)+((r.transaction_count||1)>1?' · 第 '+(Number(r.item_index||0)+1)+' / '+r.transaction_count+' 笔':'')+'</b><strong>'+esc(r.quantity?num(r.quantity)+' 份':r.amount?money(r.amount,currency):'查看账目')+'</strong></span>'+(r.price?'<small>净值 '+esc(r.price)+' · 手续费 '+money(r.fee,currency)+'</small>':'')+(['fund_buy','fund_sell'].includes(r.kind)&&r.amount?'<small>'+(r.kind==='fund_buy'?'扣款 ':'到账 ')+esc(money(r.amount,currency))+'</small>':'')+(r.isDeleted?'<small>原账目已删除</small>':'')+'</button>').join('')+(runRows.length?'':'<div class="empty">尚无执行记录</div>');
  $('#scheduleRunsPager').innerHTML='<span>'+(runRows.length?runPage.offset+1:0)+'–'+Math.min(runPage.offset+30,runRows.length)+' / '+runRows.length+' 笔</span><button type="button" data-schedule-run-page="-30" '+(!runPage.offset?'disabled':'')+'>上一页</button><button type="button" data-schedule-run-page="30" '+(runPage.offset+30>=runRows.length?'disabled':'')+'>下一页</button>';
  form.querySelectorAll('[data-schedule-trans]').forEach(b=>b.onclick=async()=>{if(!valid()||busy)return;try{await loadTransaction(b.dataset.scheduleTrans,{returnLabel:'返回计划记录',returnTo:()=>{if(context.current())return showScheduleDetail(id)}})}catch(error){if(valid())$('#modalError').textContent=error.message}});
  form.querySelectorAll('[data-schedule-run-page]').forEach(button=>button.onclick=()=>{if(!busy){runPage.offset+=Number(button.dataset.scheduleRunPage);drawRuns()}});
 }
 drawRuns();
 lifeButton('scheduleEdit',()=>{if(valid()&&!busy)scheduleForm(p)});lifeButton('scheduleCopy',()=>{if(valid()&&!busy)scheduleForm(scheduleClone(p),{copy:true})});lifeButton('scheduleConfirm',()=>{if(valid()&&!busy)return confirmSchedule(id)});
 lifeButton('scheduleRunsExport',()=>{if(valid()&&!busy)return exportRowsCSV(runRows,[['date','执行日期'],['occurrence','次数索引（从0起）'],['item_index','本次笔序（从0起）'],['transaction_count','本次生成笔数'],['trans_id','账目标识'],['amount','金额'],['currency','币种'],['price','确认净值'],['quantity','确认份额'],['fee','手续费']].map(([key,label])=>({key,label})),p.name+'-执行记录.csv')});
 const undoRequest=crypto.randomUUID(),undo=scheduleSaveSubmission(async payload=>{await api(context.root+'/schedules/'+encodeURIComponent(id)+'/undo','POST',payload);return {id}},async()=>{if(!valid())return;await preload();if(valid())await render()});
 lifeButton('scheduleUndo',async()=>{
  if(!valid()||busy||!undo.pending&&!confirm('撤销最后一次执行的全部账目并暂停计划？'))return;
  busy=true;state.recordBusy=true;const button=$('#scheduleUndo'),controls=new Map([...form.querySelectorAll('button')].map(el=>[el,el.disabled]));for(const el of controls.keys())el.disabled=true;$('#modalClose').disabled=true;$('#modalError').textContent='';
  try{await undo.submit({revision:p.revision,request_id:undoRequest});if(valid()){busy=false;state.recordBusy=false;$('#modalClose').disabled=false;await showScheduleDetail(id)}}
  catch(error){if(valid()){$('#modalError').textContent=undo.committed?'撤销已完成，刷新失败：'+error.message:error.message;if(undo.pending){$('#scheduleDetailStatus').textContent=undo.committed?'再次点击只刷新执行记录，不会再撤销一期。':'撤销结果尚未确认，再次点击使用相同请求核对。';button.textContent=undo.committed?'刷新执行记录':'核对撤销结果'}}}
  finally{busy=false;state.recordBusy=false;if(form.isConnected){for(const [el,disabled]of controls)el.disabled=undo.pending&&['scheduleEdit','scheduleCopy','scheduleConfirm','scheduleDelete'].includes(el.id)?true:disabled;$('#modalClose').disabled=false}}
 });
 let deleted=false;
 lifeButton('scheduleDelete',async()=>{
  if(!valid()||busy||!deleted&&!confirm('删除计划？已记入的账目会保留。'))return;
  busy=true;state.recordBusy=true;const button=$('#scheduleDelete');button.disabled=true;$('#modalClose').disabled=true;
  try{if(!deleted){await api(context.root+'/schedules/'+encodeURIComponent(id),'DELETE',{revision:p.revision});deleted=true}if(!valid())return;await render();if(valid())modal.close()}
  catch(error){if(valid()){$('#modalError').textContent=(deleted?'计划已删除，刷新失败：':'')+error.message;if(deleted){button.textContent='刷新列表';for(const b of form.querySelectorAll('button:not(#scheduleDelete,#lifeCloseModal)'))b.disabled=true}}}
  finally{busy=false;state.recordBusy=false;if(form.isConnected){button.disabled=false;$('#modalClose').disabled=false}}
 });
}
