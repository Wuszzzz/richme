'use strict';

function scheduleForm(existing,options={}){
 if(existing?.amortization&&typeof amortizationScheduleForm==='function')return amortizationScheduleForm(existing).catch(notice);
 if(!writable())return;
 const context=bookReadContext(),plan=JSON.parse(JSON.stringify(existing||{name:'',start:today(),end:'',unit:'month',interval:1,limit:0,completed:0,automatic:false,paused:false,template:{kind:'expense'}}));
 const drafts=scheduleDrafts(plan.template),request=crypto.randomUUID(),locked=plan.completed>0;
 let kind=plan.template.kind,busy=false;
 const section=(title,html)=>'<section class="schedule-editor-section"><h3>'+title+'</h3>'+html+'</section>';
 const rulesSupported=!!state.workflowFeatures?.schedule_rules;
 const batchesSupported=!!state.workflowFeatures?.schedule_batches;
 const remainderSupported=!!state.workflowFeatures?.schedule_remainder;
 const kinds=[...new Set([...Object.keys(scheduleKindNames),kind])];
 const weekdays=plan.weekdays?.length?plan.weekdays:[1,2,3,4,5,6,7];
 const rules='<p class="file-info">只在选中的星期执行；每月指定日遇到小月时取月末。跳过日期不占已执行次数。</p><span class="schedule-rule-label">允许执行的星期</span><div class="schedule-weekdays">'+['一','二','三','四','五','六','日'].map((day,i)=>'<label class="fund-check"><input type="checkbox" name="weekday" value="'+(i+1)+'" '+(weekdays.includes(i+1)?'checked':'')+' '+(locked?'disabled':'')+'>周'+day+'</label>').join('')+'</div><div class="form-grid">'+input('month_days','每月执行日（逗号分隔，可留空）',(plan.month_days||[]).join('、'),'placeholder="例如 5、20"')+'<label>跳过日期<textarea name="exclude_dates" rows="3" placeholder="YYYY-MM-DD，多天用逗号或换行分隔">'+esc((plan.exclude_dates||[]).join('\n'))+'</textarea></label></div>';
 const html=section('计划信息','<div class="form-grid">'+input('name','计划名称',plan.name,'required maxlength="80" placeholder="例如 每月工资、房租、基金定投"')+select('kind','记账业务',kinds.map(k=>opt(k,scheduleKindNames[k]||operationNames[k]||k,k===kind)).join(''))+'</div>'+(options.copy?'<p class="schedule-editor-note">副本默认暂停。核对日期、金额和账户后，再选择启用。</p>':''))+
 section('每次记什么','<div id="scheduleFields"></div><p id="scheduleExecutionNote" class="schedule-editor-note"></p>')+
 section('何时执行','<div class="form-grid">'+input('start','首次日期',plan.start,'type="date" required')+input('end','截止日期（可留空）',plan.end,'type="date"')+input('interval','执行间隔',plan.interval,'type="number" min="1" max="366" step="1" required')+select('unit','周期单位',Object.entries({...rulesSupported?{once:'一次性'}:{},day:'天',week:'周',month:'月',year:'年'}).map(([key,name])=>opt(key,name,key===plan.unit)).join(''))+input('limit','总次数（0 为不限）',plan.limit,'type="number" min="0" max="10000" step="1" required')+(batchesSupported?select('transactions_per_run','每次生成笔数',Array.from({length:9},(_,i)=>opt(i+1,(i+1)+' 笔',i+1===scheduleTransactionsPerRun(plan))).join('')):'')+select('automatic','执行方式',opt('false','到期后手动确认',!plan.automatic)+opt('true','按规则自动记账',plan.automatic))+(rulesSupported?select('remind_days','计划提醒',Array.from({length:8},(_,days)=>opt(days,days?'提前 '+days+' 天':'执行当天',days===(plan.remind_days??0))).join('')):'')+select('paused','计划状态',opt('false','启用',!plan.paused)+opt('true','暂停',plan.paused))+'</div>'+(rulesSupported?'<p class="schedule-readonly-note">计划提醒显示在到期提醒中；如需系统通知，请先在设置中启用此设备。</p>':'')+(locked?'<p class="schedule-readonly-note">已有 '+plan.completed+' 次执行记录，首次日期、执行周期和每次笔数已固定。更换周期可复制为新计划。'+(Number(plan.final_adjustment||0)!==0?'末期调整和总次数也已固定。':'')+'</p>':'')+(batchesSupported?'<p class="schedule-readonly-note">每次在同一计划日期生成所选笔数的独立账目，模板金额、份额和手续费均为单笔；全部记入成功才算执行一次。</p>':'')+(remainderSupported?'<div id="scheduleFinalAdjustment">'+formDetails('末期金额调整',input('final_adjustment','末期单笔金额调整',plan.final_adjustment||'0','type="number" inputmode="decimal" step="0.01"')+'<p class="file-info">填 0 表示每期相同；正数增加末期金额，负数减少。只适用于有总次数的日常收支，每次多笔时逐笔调整。先预览核对。</p>','可选')+'</div>':'')+'<div id="scheduleRepeatRules">'+formDetails('执行日期与跳过规则',rules,'可选')+'</div>'+(state.workflowFeatures?.planned_assets?'<div id="scheduleAssetsOption"><label class="schedule-include-check"><input type="checkbox" name="include_in_assets" '+(plan.include_in_assets?'checked':'')+'>在资产报表中列示剩余计划收支</label><p class="schedule-readonly-note">适用于有总次数或截止日期的日常收入、支出，独立显示预计金额。</p></div>':''))+
 (rulesSupported?'<section id="schedulePreviewPanel" class="schedule-preview-panel" hidden><div class="schedule-preview-head"><h3>执行预览</h3><button type="button" id="schedulePreviewExport">导出预览</button></div><p id="schedulePreviewStatus" role="status"></p><div id="schedulePreviewRows"></div><div id="schedulePreviewPager" class="pager"></div></section>':'')+'<div id="scheduleSaveStatus" class="schedule-save-status" role="status"></div>';
 dialog(plan.id?'编辑周期计划':options.copy?'复制周期计划':'新建周期计划',html,async()=>{});
 const form=$('#modalForm'),modal=$('#modal'),saveButton=form.querySelector('.modal-buttons .primary'),cancel=$('#cancelModal'),close=$('#modalClose'),fields=$('#scheduleFields');
 modal.classList.add('life-dialog','schedule-editor-dialog');saveButton.textContent=plan.id?'保存修改':'创建计划';
 const valid=()=>context.current()&&form.isConnected&&modal.open;
 function capture(){
  const draft=drafts.get(kind);
  for(const el of fields.querySelectorAll('input[name],select[name],textarea[name]')){
   if(el.name==='include_in_reports')draft.include_in_reports=el.checked;
   else if(el.name==='fund_mode')draft._fund_mode=el.value;
   else draft[el.name]=el.value;
  }
 }
 function drawTags(){
  const draft=drafts.get(kind),box=$('#scheduleTags');if(!box)return;
  box.innerHTML='<span>账目标签</span><div class="record-tags">'+(draft.tags||[]).map(id=>'<button type="button" data-schedule-tag="'+esc(id)+'">'+esc((state.refs.Tag||[]).find(t=>t.TagID===id)?.TagName||'未找到标签')+' ×</button>').join('')+'</div><button type="button" id="scheduleChooseTags">选择标签</button>';
  box.querySelectorAll('[data-schedule-tag]').forEach(button=>button.onclick=()=>{if(!valid()||busy)return;draft.tags=draft.tags.filter(id=>id!==button.dataset.scheduleTag);drawTags();if(typeof preview!=='undefined'&&preview){preview.invalidate();previewControls()}});
  $('#scheduleChooseTags').onclick=()=>{if(!valid()||busy)return;const openedKind=kind;openSearchPicker({kind:'Tag',title:'计划账目标签',multiple:true,selected:[...(draft.tags||[])],origin:$('#scheduleChooseTags'),onPick:ids=>{if(valid()&&kind===openedKind&&!busy){draft.tags=[...ids];drawTags();if(preview){preview.invalidate();previewControls()}}}})};
 }
 function redraw(){
  const draft=drafts.get(kind),fund=kind==='fund_buy'||kind==='fund_sell',known=Object.hasOwn(scheduleKindNames,kind);
  let content='';
  if(fund){
   content='<div class="form-grid">'+select('account_id','基金账户',opt('','请选择基金账户')+(state.refs.Account||[]).filter(a=>!a.isDeleted&&a.AccountTypeID===10&&(!a.isWriteoff||a.AccountID===draft.account_id)).map(a=>opt(a.AccountID,a.AccountName,a.AccountID===draft.account_id)).join(''))+select('to_account_id','收付资金账户',opt('','请选择资金账户')+accountOptions(draft.to_account_id))+select('fund_id','基金',opt('','请选择基金')+(state.refs.Fund||[]).filter(f=>!f.isDeleted&&f.FundTypeID!==0).map(f=>opt(f.FundID,f.FundCode+' '+f.FundName,f.FundID===draft.fund_id)).join(''))+select('fund_mode','按金额或份额',opt('amount',kind==='fund_buy'?'固定总预算（含手续费）':'固定到账金额（扣费后）',draft._fund_mode!=='quantity')+opt('quantity','固定份额',draft._fund_mode==='quantity'))+input('amount','每次金额 / 预算',draft.amount||'','type="number" inputmode="decimal" min="0.01" step="0.01"')+input('quantity','每次份额',draft.quantity||'','type="number" inputmode="decimal" min="0.00000001" step="0.00000001"')+input('fee','每次手续费',draft.fee||'0','type="number" inputmode="decimal" min="0" step="0.01" required')+'</div>';
  }else if(kind.startsWith('insurance_')&&state.workflows?.some(w=>w.kind===kind))content=renderWorkflowFields(kind,draft);
  else if(['income','expense','transfer'].includes(kind)){
   content='<div class="form-grid">'+select('account_id',kind==='transfer'?'转出账户':'收支账户',opt('','请选择账户')+accountOptions(draft.account_id));
   content+=kind==='transfer'?select('to_account_id','转入账户',opt('','请选择账户')+accountOptions(draft.to_account_id))+input('fee','手续费',draft.fee||'0','type="number" min="0" step="0.01"'):select('category_id',kind==='income'?'收入分类':'支出分类',opt('','请选择分类')+categoryOptions(draft.category_id,kind));
   content+=input('amount','每次金额',draft.amount||'','type="number" inputmode="decimal" min="0.01" step="0.01" required')+'</div>';
  }else content='<p class="note">保留此计划的原始业务明细，可调整执行规则。执行时请核对具体记账结果。</p>';
  if(known){
   let advanced='';
   if(['income','expense','transfer'].includes(kind))advanced+=input('discount','优惠金额',draft.discount||'0','type="number" min="0" step="0.01"');
   if(kind==='transfer')advanced+=select('fee_account_id','手续费账户',opt('','使用转出账户',!draft.fee_account_id)+accountOptions(draft.fee_account_id));
   advanced=(advanced?'<div class="form-grid">'+advanced+'</div>':'')+'<label class="schedule-include-check"><input type="checkbox" name="include_in_reports" '+(draft.include_in_reports!==false?'checked':'')+'>计入收支统计</label><div id="scheduleTags" class="schedule-template-tags"></div>';
   content+=input('remark','每笔账目的备注',draft.remark||'')+formDetails('标签与记账选项',advanced,'可选');
  }
  fields.innerHTML=content;
  fields.querySelectorAll('select:not([name="fund_mode"],[name="fee_account_id"])').forEach(el=>el.required=true);
  drawTags();enhanceAccountSelects(form);enhanceRecordPickers(form);
  if(fund){
   const mode=form.elements.fund_mode,update=()=>{for(const key of ['amount','quantity']){const el=form.elements[key],active=key===mode.value;el.required=active;el.disabled=!active;el.closest('label').hidden=!active}draft._fund_mode=mode.value};
   mode.onchange=update;update();bindFundDefaultCash(form,!!draft.to_account_id);
  }
  if(form.elements.final_adjustment){const adjustment=form.elements.final_adjustment;adjustment.disabled=locked;$('#scheduleFinalAdjustment').hidden=!['income','expense'].includes(kind)}
  const assets=form.elements.include_in_assets;if(assets){assets.disabled=!['income','expense'].includes(kind);$('#scheduleAssetsOption').hidden=assets.disabled}
  $('#scheduleExecutionNote').textContent=fund?'手动执行时填写确认净值、份额和手续费。自动执行使用当日或此前最近的已记录净值，份额按账户精度向下取整，实际金额可能小于预算。此处仅作记账。':'自动执行使用当前模板的金额和账户，运行服务时会处理到期计划。请核对执行方式和首次日期。';
 }
 form.elements.kind.onchange=()=>{capture();kind=form.elements.kind.value;redraw()};
 const updateRuleFields=()=>{const once=form.elements.unit.value==='once',el=form.elements.month_days;const batch=form.elements.transactions_per_run;if(batch){batch.disabled=locked}el.disabled=locked||form.elements.unit.value!=='month';el.closest('label').hidden=form.elements.unit.value!=='month';$('#scheduleRepeatRules').hidden=once;for(const key of ['interval','limit','end']){form.elements[key].closest('label').hidden=once;form.elements[key].disabled=once||locked&&(key==='interval'||key==='limit'&&Number(plan.final_adjustment||0)!==0)}};
 form.elements.unit.addEventListener('change',updateRuleFields);updateRuleFields();
 if(locked)for(const key of ['start','unit','interval']){form.elements[key].disabled=true;form.elements[key].dispatchEvent(new Event('change'))}
 redraw();
 function values(){return {remainder_supported:remainderSupported,final_adjustment:form.elements.final_adjustment?.value??plan.final_adjustment,batches_supported:batchesSupported,transactions_per_run:form.elements.transactions_per_run?.value??plan.transactions_per_run,rules_supported:rulesSupported,remind_days:form.elements.remind_days?.value??plan.remind_days,assets_supported:!!state.workflowFeatures?.planned_assets,name:form.elements.name.value,start:form.elements.start.value,end:form.elements.end.value,interval:form.elements.interval.value,unit:form.elements.unit.value,limit:form.elements.limit.value,automatic:form.elements.automatic.value,paused:form.elements.paused.value,weekdays:[...form.querySelectorAll('[name="weekday"]:checked')].map(el=>el.value),month_days:form.elements.month_days.value,exclude_dates:form.elements.exclude_dates.value,include_in_assets:form.elements.include_in_assets?.checked??!!plan.include_in_assets}}
 const signature=()=>{capture();return JSON.stringify({values:values(),kind,drafts:Object.fromEntries(kinds.map(k=>[k,drafts.get(k)]))})};
 const preview=rulesSupported?schedulePreviewReader(body=>api(context.root+'/schedules/preview','POST',body),()=>valid()&&!busy,signature):null;
 const previewPayload=()=>{validateRecordChoices(form);capture();const payload=scheduleSavePayload(values(),drafts.get(kind),plan,request);if(plan.id)payload.id=plan.id;return payload};
 const previewError=error=>{if(valid()){$('#modalError').textContent=error.status===409?'计划或行情已变化，请重新预览。':error.message;previewControls()}};
 function previewControls(){if(!preview||!valid())return;const result=preview.data,stale=preview.stale;$('#schedulePreviewExport').disabled=busy||preview.pending||stale||!result;for(const button of $('#schedulePreviewPager').querySelectorAll('button'))button.disabled=busy||preview.pending||stale||button.dataset.end==='1';$('#schedulePreviewButton').disabled=busy||preview.pending;if(result)$('#schedulePreviewStatus').textContent=(stale?'计划内容已变化，请重新预览。':(result.paused?'计划处于暂停状态，启用后按以下安排执行。':'')+'预览 '+result.total+' 次执行'+(result.warning?' · '+result.warning:''))}
 function drawPreview(result){if(!valid()||!result)return;$('#schedulePreviewPanel').hidden=false;$('#schedulePreviewRows').innerHTML=result.rows.map(row=>'<article class="schedule-preview-row"><div><b>第 '+row.occurrence+' 次 · '+esc(row.date)+'</b><small>'+(row.remind_date?'提醒 '+esc(row.remind_date):'')+'</small></div><div><strong class="private-amount">'+(row.amount?money(row.amount,row.currency):'待确认')+'</strong>'+((row.transactions_per_run||1)>1?'<small>本次 '+row.transactions_per_run+' 笔 · 每笔如上'+(row.total_amount?' · 合计 '+money(row.total_amount,row.currency):'')+'</small>':'')+(Number(row.adjustment||0)!==0?'<small>含末期调整 '+esc(money(row.adjustment,row.currency))+'</small>':'')+(row.quantity?'<small>'+esc(row.quantity)+' 份 · 净值 '+esc(row.price)+'</small>':'')+(row.warning?'<small class="note">'+esc(row.warning)+'</small>':'')+'</div></article>').join('')||'<p class="empty">没有后续执行日期。</p>';$('#schedulePreviewPager').innerHTML='<span>'+(result.total?result.offset+1:0)+'–'+Math.min(result.offset+result.rows.length,result.total)+' / '+result.total+'</span><button type="button" data-preview-page="'+Math.max(0,result.offset-30)+'" '+(!result.offset?'data-end="1" disabled':'')+'>上一页</button><button type="button" data-preview-page="'+(result.offset+30)+'" '+(result.offset+30>=result.total?'data-end="1" disabled':'')+'>下一页</button>';$('#schedulePreviewPager').querySelectorAll('[data-preview-page]').forEach(button=>button.onclick=()=>readPreview({offset:Number(button.dataset.previewPage)}));previewControls()}
 async function readPreview(options={}){if(!preview||!valid()||busy||preview.pending)return;try{if(!options.offset&&!form.reportValidity())return;$('#modalError').textContent='';const loading=preview.load(previewPayload(),options);previewControls();const result=await loading;if(result)drawPreview(result)}catch(error){previewError(error)}finally{previewControls()}}
 if(preview){form.querySelector('.modal-buttons').insertAdjacentHTML('afterbegin','<button type="button" id="schedulePreviewButton">预览执行安排</button>');$('#schedulePreviewButton').onclick=()=>readPreview();const changed=()=>{preview.invalidate();previewControls()};form.addEventListener('input',changed);form.addEventListener('change',changed);$('#schedulePreviewExport').onclick=async()=>{if(busy||preview.pending||preview.stale||!valid())return;try{const loading=preview.load(null,{export:true});previewControls();const result=await loading;if(!result||!valid())return;await exportRowsCSV(result.rows,[['occurrence','执行次数'],['date','执行日期'],['remind_date','提醒日期'],['amount','预计单笔金额'],['adjustment','其中末期调整'],['transactions_per_run','本次生成笔数'],['total_amount','本次合计金额'],['currency','币种'],['quantity','预计份额'],['price','参考净值'],['fee','手续费'],['warning','需核对内容']].map(([key,label])=>({key,label})),'RICHME-'+form.elements.name.value+'-执行预览.csv')}catch(error){previewError(error)}finally{previewControls()}};previewControls()}
 const initial=signature();state.recordCloseGuard=async()=>!busy&&(signature()===initial||await confirmDiscardChanges('还有未保存的计划内容，确定放弃修改？'));cancel.onclick=()=>requestModalClose();
 const submission=scheduleSaveSubmission(payload=>api(context.root+'/schedules'+(plan.id?'/'+encodeURIComponent(plan.id):''),plan.id?'PUT':'POST',payload),async result=>{
  if(!valid())return result;$('#scheduleSaveStatus').textContent='计划已保存，正在刷新账本…';
  await preload();if(!valid())return result;await render();return result;
 });
 form.onsubmit=async event=>{
  event.preventDefault();if(busy||!valid())return;
  let payload;try{if(!submission.pending){validateRecordChoices(form);capture();payload=scheduleSavePayload(values(),drafts.get(kind),plan,request);preview?.assertCurrent(Number(payload.final_adjustment||0)!==0)}}catch(error){$('#modalError').textContent=error.message;return}
  busy=true;state.recordBusy=true;$('#modalError').textContent='';
  const controls=new Map([...form.querySelectorAll('input,select,textarea,button')].map(el=>[el,el.disabled]));for(const el of controls.keys())el.disabled=true;close.disabled=true;
  try{await submission.submit(payload);if(valid()){state.recordCloseGuard=null;modal.close();notice('计划已保存')}}
  catch(error){if(valid()){
   $('#modalError').textContent=submission.committed?'计划已保存，刷新失败：'+error.message:error.status===409?'计划已被修改或执行，请关闭后重新打开核对。当前草稿已保留。':error.message;
   if(submission.pending){$('#scheduleSaveStatus').textContent=submission.committed?'点击“刷新账本”继续，不会重复创建计划。':'保存结果尚未确认。点击“核对保存结果”使用同一请求重试。';saveButton.textContent=submission.committed?'刷新账本':'核对保存结果';cancel.textContent='关闭';state.recordCloseGuard=async()=>!busy}
  }}finally{busy=false;state.recordBusy=false;if(form.isConnected){for(const [el,disabled]of controls)el.disabled=submission.pending&&!el.closest('.modal-buttons')?true:disabled;close.disabled=false;cancel.disabled=false;saveButton.disabled=false}}
 };
}
