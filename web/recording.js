'use strict';
const recordMenuGroups=[
 ['日常记账',['expense','split','transfer','amortize_expense','amortize_income']],
 ['信用卡交易',['installment_purchase','card_withdraw','card_repay','exchange_repay','installment_bill','installment_open','installment_charge']],
 ['网络账户交易',['recharge','cashdraw']],['银行存取款',['deposit','withdraw']],
 ['债权',['debt_lend','prepay','advance','debt_collect','reimburse','receivable_writeoff','receivable_accrue','receivable_clear','debt_collect_early']],
 ['债务',['debt_borrow','prereceive','debt_repay','debt_writeoff','payable_accrue','payable_clear','debt_repay_early']],
 ['其他收支',['interest_income','balance','exchange','refund','investment_fee']],
 ['保险',['insurance_pay','insurance_dividend','insurance_return','insurance_surrender']],
 ['基金',['fund_buy','fund_sell','fund_dividend','fund_reinvest','fund_convert','fund_split','fund_adjust','money_buy','money_sell','money_dividend']]
];
function recordingGroups(){const used=new Set(['income']),groups=recordMenuGroups.map(([name,kinds])=>[name,kinds.filter(k=>operationNames[k]&&(used.add(k),true))]);for(const w of state.workflows||[]){if(used.has(w.kind))continue;let name=w.group==='投资'?'证券与其他投资':w.group,group=groups.find(g=>g[0]===name);if(!group){group=[name,[]];groups.push(group)}group[1].push(w.kind);used.add(w.kind)}return groups.filter(g=>g[1].length)}
async function operationForm(existing=null,options={}){if(state.module==='accountDetail'&&!options.account_id)options={...options,account_id:state.accountID};if(existing?.id)return openRecordForm(existing,options);if(options.kind)return openRecordForm(null,options);return openRecordMenu(options)}
function selectedRecordAccounts(values,kind,options){
 const recent=interactionPrefs().Account||[],accounts=state.refs.Account||[],workflow=state.workflows?.find(w=>w.kind===kind),context=accounts.find(a=>a.AccountID===options.account_id);
 if(!values.account_id){const eligible=a=>!(['card_repay','exchange_repay'].includes(kind)&&context?.AccountTypeID===3&&a.AccountID===context.AccountID)&&!a.isDeleted&&!a.isWriteoff&&!a.isHide&&a.AccountTypeID!==0&&(workflow?.account_types?.length?workflow.account_types.includes(a.AccountTypeID):kind.startsWith('fund_')?a.AccountTypeID===10:true);values.account_id=[context,...recent.map(id=>accounts.find(a=>a.AccountID===id))].find(a=>a&&eligible(a))?.AccountID||''}
 if(kind.startsWith('fund_')&&!values.to_account_id){const settings=(state.refs.OpenFund||[]).find(s=>s.AccountID===values.account_id),cash=settings?.FundAccountID;values.to_account_id=cash&&cash!=='ACCOUNT0000000000000000000000000'?cash:values.account_id}
 if(/^(wealth|money)_/.test(kind)&&!values.to_account_id){const table=kind.startsWith('wealth_')?'BankFinanc':'MoneyFund',cash=(state.refs[table]||[]).find(s=>s.AccountID===values.account_id)?.FundAccountID;values.to_account_id=cash&&!/^ACCOUNT0+$/.test(cash)&&cash!==values.account_id?cash:typeof wealthAmountAdjustmentsAvailable==='function'&&wealthAmountAdjustmentsAvailable(kind.startsWith('wealth_')?15:20)?values.account_id:''}
 if(context&&['card_repay','exchange_repay'].includes(kind)&&context.AccountTypeID===3)values.to_account_id=context.AccountID;
 return values;
}
function rejectStoppedRecordAccount(account){const message='账户“'+account.AccountName+'”已停用，请先在账户资料中恢复后再记账';if($('#modal')?.open)$('#modalError').textContent=message;else notice(message)}
async function openRecordForm(existing=null,options={}){
 if(!writable())return notice('当前账本权限为只读');
 const context=bookReadContext();
 if(existing?.kind==='balance'){existing=await hydrateBalanceAdjustment(existing,context);if(!context.current())return}
 let kind=existing?.kind||options.kind||'expense',values=selectedRecordAccounts({...options.defaults,...existing},kind,options),requestID=crypto.randomUUID(),committed=null,busy=false;
 if(!existing){const closed=(state.refs.Account||[]).find(a=>a.isWriteoff&&[options.account_id,values.account_id,values.to_account_id,values.fee_account_id].includes(a.AccountID));if(closed)return rejectStoppedRecordAccount(closed)}
 const daily=['income','expense'].includes(kind),fund=kind.startsWith('fund_'),workflow=state.workflows?.find(w=>w.kind===kind),prefs=interactionPrefs(),recordPrefs=recordingPreferences();
 if(daily&&!values.category_id){values.category_id=(prefs.Subject||[]).find(id=>(state.refs.Subject||[]).some(c=>c.SubjectID===id&&c.SubjectType===(kind==='income'?1:2)))||''}
 const balanceTime=kind==='balance'&&!existing&&!values.time&&!recordPrefs.showTime?'23:59:59':recordingTimeValue(values.time,recordPrefs);
 const common='<div class="form-grid record-date">'+input('date',kind==='balance'?'截至日期':'交易日期',values.date||state.recordDate||today(),'type="date" required')+(recordPrefs.showTime||kind==='balance'?input('time',kind==='balance'?'截至时间':'时间',balanceTime,'type="time" step="1" required'):'<input type="hidden" name="time" value="'+esc(recordingTimeValue(values.time,recordPrefs))+'">')+'</div><details class="record-extras"><summary>标签、备注与附件'+(values.tags?.length||values.remark?' <small>已填写</small>':'')+'</summary><div><div id="recordTags"></div><label>备注<textarea name="remark" aria-label="备注" placeholder="记点什么…" rows="2">'+esc(values.remark||'')+'</textarea></label>';
 dialog((existing?'编辑 · ':'')+(daily?'日常收支':options.display_name||operationNames[kind]||'记一笔'),`<input type="hidden" name="kind" value="${esc(kind)}"><div class="record-form-heading"><span id="recordDirection" class="record-direction ${kind==='income'?'income':'expense'}">${daily?(kind==='income'?'收入':'支出'):esc(operationNames[kind])}</span>${!existing?'<button type="button" id="changeRecordKind">切换业务 ›</button>':''}</div><div id="operationFields"></div>${common}${!existing?'<label class="new-record-attachment">附件<input type="file" name="new_attachment" multiple><small>可选择多张收据，每个文件最多 10 MB。</small></label>':''}</div></details><div id="recordSaveStatus" role="status"></div>`,async()=>{});
 $('#modal').classList.add('record-dialog');
 const form=$('#modalForm');bindRecordMemos(form);
 if(workflow){$('#operationFields').innerHTML=renderWorkflowFields(kind,values);bindWorkflowFields(values)}
 else if(daily){$('#operationFields').innerHTML=select('category_id','收支项目',opt('','选择收支项目')+(typeof quickRecordingMobile==='function'&&quickRecordingMobile()?quickRecordingCategories(kind).concat((state.refs.Subject||[]).filter(c=>c.SubjectID===values.category_id&&!quickRecordingCategories(kind).some(r=>r.SubjectID===c.SubjectID))):(state.refs.Subject||[]).filter(c=>!c.isDeleted)).map(c=>opt(c.SubjectID,c.SubjectName,c.SubjectID===values.category_id)).join(''))+input('amount','收支金额',values.amount||'','type="number" inputmode="decimal" min="0.01" step="0.01" required placeholder="0.00"')+select('account_id','收支账户',opt('','选择账户')+accountOptions(values.account_id))+'<details class="record-advanced"><summary>优惠金额</summary>'+input('discount','优惠金额',values.discount||'0','type="number" min="0" step="0.01" inputmode="decimal"')+'</details>';form.elements.category_id.required=true;form.elements.account_id.required=true}
 else {
 let content='<div class="form-grid">'+select('account_id',fund?'基金账户':kind==='refund'?'退款账户':kind==='balance'?'账户':'转出账户',opt('','请选择账户')+accountOptions(values.account_id,fund));
 if(['transfer','exchange','fund_buy','fund_sell','fund_dividend'].includes(kind))content+=select('to_account_id',fund?'资金账户':'转入账户',opt('','请选择账户')+accountOptions(values.to_account_id));
 if(fund)content+=select('fund_id','基金',workflowOptions((state.refs.Fund||[]).filter(f=>f.FundID!=='FUND0000000000000000000000000000'),'FundID','FundName',values.fund_id));
 if(kind==='refund')content+='<div><label>原始收支</label><input type="hidden" name="original_id" value="'+esc(values.original_id||'')+'"><button type="button" id="refundSourceChoose" class="refund-source-choice">选择原始收支</button><p id="refundSourceInfo" class="file-info">可按备注、分类、账户和日期查找全部原交易。</p></div>';
 if(['transfer','exchange','refund','balance','fund_dividend'].includes(kind))content+=input('amount',kind==='balance'?([10,15,20].includes(Number(state.refs.Account.find(a=>a.AccountID===values.account_id)?.AccountTypeID))?'调整后的可用资金':'调整后的账户余额'):'金额',values.amount||'',`type="number" inputmode="decimal" step="0.01" ${kind==='balance'?'':'min="0.01"'} required`);
 if(kind==='exchange')content+=input('to_amount','转入金额',values.to_amount||'','type="number" min="0.01" step="0.01" required');
 if(kind==='transfer')content+=input('discount','优惠金额',values.discount||'0','type="number" min="0" step="0.01"');
 if(['transfer','exchange','fund_buy','fund_sell','fund_reinvest'].includes(kind))content+=input('fee','手续费',values.fee||'0','type="number" min="0" step="0.01"');
 if(['transfer','exchange'].includes(kind))content+=select('fee_account_id','手续费账户',opt('','使用转出账户')+accountOptions(values.fee_account_id));
 if(['fund_buy','fund_sell','fund_reinvest'].includes(kind))content+=input('price','成交单位净值',values.price||'','type="number" min="0.00000001" step="0.00000001" required')+input('quantity','成交份额',values.quantity||'','type="number" min="0.00000001" step="0.00000001" required');
 if(['fund_adjust','fund_split'].includes(kind))content+=input('quantity','调整后的总份额',values.quantity||'','type="number" min="0" step="0.00000001" required');
 if(kind==='fund_adjust')content+=input('cost','调整后的总成本（可负）',values.cost||'','type="number" step="0.01" required');
 content+='</div>';if(kind==='split')content+='<div id="splitRows"></div><button type="button" id="addSplit">＋ 添加明细</button>';
 $('#operationFields').innerHTML=content;$('#operationFields').querySelectorAll('select:not([name="fee_account_id"])').forEach(s=>s.required=true);
 if(kind==='split'){(values.splits||[{kind:'expense'},{kind:'expense'}]).forEach(addRecordSplit);$('#addSplit').onclick=()=>{addRecordSplit({kind:'expense'});enhanceRecordPickers(form)}}
 if(kind==='refund')bindRefundSource(form,values);
 }
 if(['card_repay','exchange_repay'].includes(kind)&&form.elements.to_account_id){const target=form.elements.to_account_id;target.innerHTML=workflowOptions((state.refs.Account||[]).filter(a=>!a.isDeleted&&a.AccountTypeID===3&&(!a.isWriteoff||a.AccountID===values.to_account_id)),'AccountID','AccountName',values.to_account_id)}
 let tags=[...(values.tags||[])];function drawTags(){$('#recordTags').innerHTML='<label>标签</label><div class="record-tags">'+tags.map(id=>`<button type="button" data-remove-tag="${esc(id)}">${esc(state.refs.Tag?.find(t=>t.TagID===id)?.TagName||id)} ×</button><input type="hidden" name="tags" value="${esc(id)}">`).join('')+'<button type="button" id="addRecordTag">＋ 标签</button></div>';document.querySelectorAll('[data-remove-tag]').forEach(b=>b.onclick=()=>{tags=tags.filter(id=>id!==b.dataset.removeTag);drawTags()});$('#addRecordTag').onclick=()=>openSearchPicker({kind:'Tag',title:'标签',origin:$('#addRecordTag'),onPick:id=>{if(!tags.includes(id))tags.push(id);drawTags()}})}drawTags();
 if(kind==='split')configurePixiuForm(form,kind,values,options);else{configureAdvancedRecording(form,kind,values);configurePixiuForm(form,kind,values,options)}enhanceAccountSelects(form);enhanceRecordPickers(form);
 if(kind==='balance'&&typeof bindBalanceAdjustment==='function'){form.onsubmit=e=>e.preventDefault();const button=form.querySelector('.modal-buttons .primary');if(button)button.disabled=true;await bindBalanceAdjustment(form,values,existing);if(!context.current()||!form.isConnected)return}
 if(typeof bindSecurityTradeFees==='function')bindSecurityTradeFees(form,kind,values,!!existing);
 if(kind.startsWith('fund_'))bindFundDefaultCash(form,!!existing);
 if(typeof bindAmortizationFields==='function')bindAmortizationFields(form,existing);
 if(daily)form.elements.category_id.addEventListener('change',()=>{applyRecordingCategoryAccount(form);const category=state.refs.Subject.find(c=>c.SubjectID===form.elements.category_id.value);if(category){kind=category.SubjectType===1?'income':'expense';form.elements.kind.value=kind;$('#recordDirection').textContent=kind==='income'?'收入':'支出';$('#recordDirection').className='record-direction '+kind}});
 $('.modal-buttons').innerHTML='<button type="button" id="cancelRecord">取消</button><span class="spacer"></span>'+recordingSaveButtons(existing,kind,recordPrefs);bindRecordingSubmitDefault(form);
 const signature=()=>JSON.stringify({fields:[...new FormData(form)].filter(([key])=>key!=='save_mode').map(([key,value])=>[key,value instanceof File?value.name+':'+value.size:value]),lines:[...form.querySelectorAll('.pixiu-split-row,.pixiu-payment-row')].map(row=>[...row.querySelectorAll('input,select')].map(el=>el.value))});let initial=signature();
 state.recordCloseGuard=async()=>!busy&&(!options.forceDirty&&signature()===initial||await confirmDiscardChanges('还有未保存的内容，确定放弃这次录入？'));$('#cancelRecord').onclick=()=>requestModalClose();
 if($('#changeRecordKind'))$('#changeRecordKind').onclick=()=>openRecordMenu(options);
 form.onsubmit=async e=>{e.preventDefault();if(busy)return;busy=true;state.recordBusy=true;$('#modalError').textContent='';form.querySelectorAll('.modal-buttons button').forEach(b=>b.disabled=true);
 try{
  if(!context.current())throw Error('账本已切换，请重新打开记账表单');
  if(!committed){validateRecordChoices(form);if(kind==='balance'&&form.validateBalanceAdjustment)form.validateBalanceAdjustment();const data=new FormData(form),files=data.getAll('new_attachment').filter(f=>f instanceof File&&f.name);if(files.some(f=>f.size>10*1024*1024))throw Error('附件超过 10 MB，请重新选择');const op=collectRecordOperation(data,existing,requestID);if(typeof validateInstallmentPlanBeforeSave==='function')validateInstallmentPlanBeforeSave(form);if(typeof validateAmortizationBeforeSave==='function')validateAmortizationBeforeSave(form);const result=await submitRecordOperation(op,existing,files.length>0);committed={result,op,files,uploaded:0};if(!context.current()||!form.isConnected)return;rememberChoice('Account',op.account_id);rememberChoice('Subject',op.category_id);rememberRecordedCategory(op);}
  while(committed.uploaded<committed.files.length){if(!context.current()||!form.isConnected)return;await uploadRecordFile(committed.result.id,committed.files[committed.uploaded]);committed.uploaded++}
  if(!context.current()||!form.isConnected)return;
  $('#recordSaveStatus').textContent=committed.result.queued?'已加入待同步队列，正在刷新账本…':'账目已保存，正在刷新账本…';
  await preload();if(!context.current()||!form.isConnected)return;await render();if(!context.current()||!form.isConnected)return;
  const keep=e.submitter?.value==='continue',saved=committed;state.recordCloseGuard=null;
  if(keep){const defaults=recordingNextDefaults(saved.op,daily,recordPrefs);await openRecordForm(null,{...options,kind:saved.op.kind,defaults});$('#recordSaveStatus').textContent=saved.result.queued?'已保存到待同步队列，请继续录入':'已保存，请继续录入';($('#modalForm').elements.balance_target||$('#modalForm').elements.amount)?.focus()}
  else{$('#modal').close();notice(saved.result.queued?'账目已保存，联网后自动同步':'已保存')}
 }catch(err){if(!form.isConnected||!context.current())return;$('#modalError').textContent=(committed?'账目已保存。':'')+(kind.startsWith('futures_')&&err.status===409?'期货品种或这笔账目已变化，请重新打开核对乘数、保证金与费用。':err.message);if(committed){form.querySelectorAll('input,select,textarea,button:not(.modal-buttons button)').forEach(el=>el.disabled=true);$('#cancelRecord').textContent='关闭';state.recordCloseGuard=()=>true;$('#recordSaveStatus').textContent='再次保存只重试未完成的附件或刷新账本，不会重复记账。'}}
 finally{busy=false;state.recordBusy=false;if(form.isConnected)form.querySelectorAll('.modal-buttons button').forEach(b=>b.disabled=false)}
 };
 if(typeof enhanceQuickRecordEntry==='function')enhanceQuickRecordEntry(existing,kind);
 form.querySelector(daily?(form.elements.category_id.value?'[name="amount"]':'[name="category_id"] + .record-choice'):'#operationFields input:not([type="hidden"]),#operationFields button.record-choice')?.focus();
}
function collectRecordOperation(form,existing,requestID){
 const op={kind:form.get('kind'),date:form.get('date'),time:form.get('time'),remark:form.get('remark'),tags:form.getAll('tags'),request_id:requestID,revision:existing?.revision||0};
 if(typeof collectFuturesTradeFields==='function')collectFuturesTradeFields(op,form);
 if(form.has('contract_id'))op.contract_id=form.get('contract_id');
 for(const key of ['account_id','to_account_id','category_id','amount','to_amount','fee','fee_account_id','discount','original_id','fund_id','quantity','price','cost','installment_id','first_date','expiry_date','margin','event_id','person_id','object_id','to_fund_id','to_quantity','to_price','interest'])if(form.has(key))op[key]=form.get(key);
 for(const key of ['direction','periods'])if(form.has(key))op[key]=Number(form.get(key));if(form.has('people'))op.people=form.getAll('people');if(document.querySelector('.workflow-item'))op.items=collectWorkflowItems();if(form.has('reinvest'))op.reinvest=form.get('reinvest')==='true';
 if(op.kind==='refund'&&!op.original_id)throw Error('请选择原始收支');
 if(op.kind==='split'){op.splits=[...document.querySelectorAll('.split-row')].map(el=>({kind:el.querySelector('[data-split-kind]').value,category_id:el.querySelector('[data-split-category]').value,amount:el.querySelector('[data-split-amount]').value,remark:el.querySelector('[data-split-remark]').value}));if(!op.splits.length)throw Error('请至少添加一项收支')}
 if(typeof collectSecurityTradeFees==='function')collectSecurityTradeFees(op,form);
 if(typeof collectInstallmentFields==='function')collectInstallmentFields(op,form);
 if(typeof collectAmortizationFields==='function')collectAmortizationFields(op,form);
 return collectAdvancedOperation(op,form);
}
function addRecordSplit(v){const div=document.createElement('div');div.className='form-array split-row';div.innerHTML='<div class="form-grid">'+select('','类型',opt('expense','支出',v.kind!=='income')+opt('income','收入',v.kind==='income')).replace('<select ','<select data-split-kind ')+select('','分类',opt('','请选择')+categoryOptions(v.category_id,v.kind)).replace('<select ','<select data-split-category required ')+input('','金额',v.amount||'','type="number" min="0.01" step="0.01" required data-split-amount')+'</div>'+input('','备注',v.remark||'','data-split-remark')+'<button type="button" class="small danger" data-remove-split>移除</button>';$('#splitRows').append(div);div.querySelector('[data-split-kind]').onchange=e=>{const source=div.querySelector('[data-split-category]');source.innerHTML=opt('','请选择')+categoryOptions('',e.target.value);source.dispatchEvent(new Event('change'))};div.querySelector('[data-remove-split]').onclick=()=>div.remove()}
async function requestModalClose(){if(recordingPopup){closeRecordMenu();return;}if(!await allowModalNavigation())return;state.recordCloseGuard=null;$('#modal').close()}
document.addEventListener('keydown',e=>{if(e.defaultPrevented||e.repeat||e.isComposing||e.keyCode===229||e.altKey)return;if((e.metaKey||e.ctrlKey)&&e.key==='Enter'&&$('#modal')?.open&&$('#modal').classList.contains('record-dialog')&&!document.querySelector('dialog[open]:not(#modal)')){const button=$('#modalForm .primary');if(!button||button.disabled||state.recordBusy)return;e.preventDefault();$('#modalForm').requestSubmit(button)}});

async function submitRecordOperation(op,existing,withFiles){return api(native()+'/transactions'+(existing?'/'+existing.id:''),existing?'PUT':'POST',op)}

function bindFundDefaultCash(form,editing){
 const account=form.elements.account_id,cash=form.elements.to_account_id;if(!account||!cash)return;let manual=editing,applying=false;
 cash.addEventListener('change',()=>{if(!applying)manual=true});
 account.addEventListener('change',()=>{if(manual)return;const setting=(state.refs.OpenFund||[]).find(r=>r.AccountID===account.value),preferred=setting?.FundAccountID;const value=preferred&&preferred!=='ACCOUNT0000000000000000000000000'?preferred:account.value;
 const row=(state.refs.Account||[]).find(a=>a.AccountID===value);if(row&&![...cash.options].some(o=>o.value===value))cash.add(new Option(row.AccountName+' · '+row.Currency,value));
 applying=true;try{cash.value=value;cash.dispatchEvent(new Event('change',{bubbles:true}))}finally{applying=false}
 });
}
