'use strict';

const balanceAdjustmentTypes=[1,2,3,8,9,10,14,15,20,21,66];
function balanceAdjustmentIsCash(account){return [8,9,10,14,15,20,66].includes(Number(account?.AccountTypeID))}
function balanceAdjustmentCents(value){
 if(value==null||String(value).trim()==='')return null;
 const text=String(value).trim(),match=text.match(/^([+-]?)(\d+)(?:\.(\d{1,2}))?$/);if(!match)return null;
 return (match[1]==='-'?-1n:1n)*(BigInt(match[2])*100n+BigInt((match[3]||'').padEnd(2,'0')));
}
function balanceAdjustmentDecimal(value){const absolute=value<0n?-value:value;return (value<0n?'-':'')+absolute/100n+'.'+String(absolute%100n).padStart(2,'0')}
function balanceAdjustmentMoney(value,currency=''){return value==null?'—':(currency?currency+' ':'')+groupNumberText(balanceAdjustmentDecimal(value))}
function balanceAdjustmentDisplayAmount(account,value){return value==null?null:Number(account?.AccountTypeID)===3?-value:value}
function balanceAdjustmentTarget(account,value){return balanceAdjustmentDisplayAmount(account,balanceAdjustmentCents(value))}
function balanceAdjustmentAmount(rows,accountID,date,time,exclude=''){
 if(!/^\d{4}-\d{2}-\d{2}$/.test(date)||!/^\d{2}:\d{2}(?::\d{2})?$/.test(time))return null;
 const cutoff=date+' '+(time.length===5?time+':00':time);let total=0;
 for(const row of rows){
  if(row.AccountID!==accountID||row.TransID===exclude||row.TransDate+' '+(row.TransTime||'00:00:00')>cutoff)continue;
  if(row.Balance==null||!Number.isFinite(Number(row.Balance)))throw Error('账面余额资料不完整，请重新读取');
  total+=Number(row.Balance);
 }
 // Match the existing service: sum stored cash movements, then round to cents.
 if(!Number.isSafeInteger(Math.round(total*100)))throw Error('账面余额超出可核对范围');
 return BigInt(Math.sign(total)*Math.round(Math.abs(total)*100));
}
function balanceAdjustmentEffect(before,target,included){
 const delta=before==null||target==null?null:target-before;
 return {delta,direction:delta==null?'pending':delta>0n?'increase':delta<0n?'decrease':'unchanged',subjectType:delta==null||delta===0n?0:delta>0n?1:2,report:delta==null?'待核对':delta===0n?'无差额，不新增收入或支出':included?(delta>0n?'计入收入':'计入支出'):'不计入收入或支出，仅调整余额'};
}
function renderBalanceAdjustment(form,values){
 const accounts=(state.refs.Account||[]).filter(a=>!a.isDeleted&&balanceAdjustmentTypes.includes(Number(a.AccountTypeID))&&(!a.isWriteoff||a.AccountID===values.account_id));
 $('#operationFields').innerHTML='<section class="balance-adjustment-fields">'+select('account_id','调整账户',opt('','请选择账户')+accounts.map(a=>opt(a.AccountID,a.AccountName+' · '+a.Currency,a.AccountID===values.account_id)).join(''))+'<div id="balanceAdjustmentDate"></div><div class="balance-adjustment-comparison"><div><span id="balanceBeforeLabel">账面余额</span><strong id="balanceBeforeAmount" class="private-amount">正在读取…</strong></div>'+input('amount','实际余额（调整后）',values.amount??'','type="number" inputmode="decimal" step="0.01" required placeholder="填写核对后的余额" aria-describedby="balanceAdjustmentScope"')+'</div><p id="balanceAdjustmentScope" class="balance-adjustment-hint"></p><div class="balance-adjustment-result" aria-live="polite"><span id="balanceDeltaLabel">调整差额</span><strong id="balanceDeltaAmount" class="private-amount">—</strong><p id="balanceReportEffect">填写实际余额，核对调增或调减金额。</p></div><fieldset class="balance-report-choice"><legend>差额是否计入收支</legend><input type="hidden" name="include_adjustment" value="'+(values.include_adjustment?'true':'false')+'"><label><input type="radio" name="adjustment_report_choice" value="false" '+(!values.include_adjustment?'checked':'')+'><span><b>不计入收支</b><small>只校正余额，收支报表不增加记录</small></span></label><label><input type="radio" name="adjustment_report_choice" value="true" '+(values.include_adjustment?'checked':'')+'><span><b>计入收支</b><small>调增计为收入，调减计为支出</small></span></label></fieldset><div id="balanceAdjustmentCategory">'+select('category_id','差额分类',opt('','请先核对调整方向'))+'</div><p id="balanceAdjustmentReadStatus" class="balance-adjustment-hint" role="status"></p><button type="button" id="balanceAdjustmentRefresh" class="balance-adjustment-refresh">重新读取账面余额</button></section>';
 // Keep the submitted amount in ledger balance units; the visible target uses
 // positive debt / negative credit for credit cards only.
 const raw=form.elements.amount,account=accounts.find(a=>a.AccountID===values.account_id),value=balanceAdjustmentDisplayAmount(account,balanceAdjustmentCents(raw.value)),stored=document.createElement('input');stored.type='hidden';stored.name='amount';stored.value=raw.value;raw.name='balance_target';raw.value=value==null?'':balanceAdjustmentDecimal(value);raw.after(stored);
 form.elements.account_id.required=true;$('#modal').classList.add('balance-adjustment-dialog');
 const date=form.querySelector('.record-date');if(date)$('#balanceAdjustmentDate').append(date);
}
function bindBalanceAdjustment(form,values,existing){
 const context=bookReadContext(),fields=form.elements,valid=()=>context.current()&&form.isConnected;let rows=null,loadedAccount='',serial=0,error='',offline=false,categoryType=-1;
 const categoryChoices=new Map();if(values.category_id){const row=(state.refs.Subject||[]).find(s=>s.SubjectID===values.category_id);if(row)categoryChoices.set(Number(row.SubjectType),row.SubjectID)}
 const update=()=>{
  if(!valid())return;const account=(state.refs.Account||[]).find(a=>a.AccountID===fields.account_id.value),cash=balanceAdjustmentIsCash(account),credit=Number(account?.AccountTypeID)===3,currency=account?.Currency||'',before=rows&&loadedAccount===fields.account_id.value?balanceAdjustmentAmount(rows,loadedAccount,fields.date.value,fields.time.value,existing?.id):null,target=fields.balance_target?balanceAdjustmentTarget(account,fields.balance_target.value):balanceAdjustmentCents(fields.amount.value),included=fields.include_adjustment.value==='true',effect=balanceAdjustmentEffect(before,target,included);
  if(fields.balance_target)fields.amount.value=target==null?'':balanceAdjustmentDecimal(target);
  $('#balanceBeforeLabel').textContent=credit?'账面待还金额':cash?'账面可用资金':'账面余额';$('#balanceBeforeAmount').textContent=balanceAdjustmentMoney(balanceAdjustmentDisplayAmount(account,before),currency);
  const label=(fields.balance_target||fields.amount).closest('label'),caption=label?.querySelector?.('.form-field-caption')||label?.firstChild;if(caption)caption.textContent=credit?'实际待还金额（调整后）':cash?'实际可用资金（调整后）':'实际余额（调整后）';
  (fields.balance_target||fields.amount).placeholder=credit?'填写核对后的待还金额':cash?'填写核对后的可用资金':'填写核对后的余额';
  $('#modalTitle').textContent=(existing?'编辑 · ':'')+(credit?'调整待还金额':cash?'调整可用资金':'余额调整');$('#recordDirection').textContent=credit?'调整待还金额':cash?'调整可用资金':'余额调整';
  $('#balanceAdjustmentScope').textContent=credit?'正数为欠款，负数为溢缴款；填写截至所选时间的待还金额，不含尚未入账的分期本金。':cash?'本次只调整账户内可用资金；持仓金额、份额和成本请使用持仓调整。':'填写截至所选日期和时间核对后的余额，可填 0 或负数。';
  $('#balanceDeltaLabel').textContent=credit?({increase:'待还减少',decrease:'待还增加',unchanged:'无需调整',pending:'待还差额'})[effect.direction]:({increase:'本次调增',decrease:'本次调减',unchanged:'无需调整',pending:'调整差额'})[effect.direction];
  $('#balanceDeltaAmount').textContent=effect.delta==null?'—':balanceAdjustmentMoney(effect.delta<0n?-effect.delta:effect.delta,currency);
  $('#balanceDeltaAmount').dataset.direction=effect.direction;
  $('#balanceReportEffect').textContent=effect.delta==null?(credit?'填写实际待还金额，核对待还增加或减少的金额。':'填写实际余额，核对调增或调减金额。'):credit&&!included&&effect.delta!==0n?'不计入收入或支出，仅调整待还金额':effect.report+(included&&effect.delta!==0n?' '+balanceAdjustmentMoney(effect.delta<0n?-effect.delta:effect.delta,currency):'');
  const rule=form.querySelector?.('.balance-report-choice label:last-child small');if(rule)rule.textContent=credit?'待还增加计为支出，待还减少计为收入':'调增计为收入，调减计为支出';
  const category=fields.category_id,needed=included&&effect.subjectType!==0;
  $('#balanceAdjustmentCategory').hidden=!needed;category.disabled=!needed;category.required=needed;
  if(categoryType!==effect.subjectType){
   const previous=(state.refs.Subject||[]).find(s=>s.SubjectID===category.value);if(previous)categoryChoices.set(Number(previous.SubjectType),category.value);
   categoryType=effect.subjectType;category.innerHTML=opt('','请选择'+(categoryType===1?'收入':'支出')+'分类')+(state.refs.Subject||[]).filter(s=>!s.isDeleted&&Number(s.SubjectType)===categoryType).map(s=>opt(s.SubjectID,s.SubjectName,s.SubjectID===categoryChoices.get(categoryType))).join('');
  }
  category.dispatchEvent(new Event('change',{bubbles:true}));
  $('#balanceAdjustmentReadStatus').textContent=error||(!rows?'正在读取账面余额…':(offline?'当前使用离线缓存。':'已读取账面余额。')+'保存时按最新账目重新核算差额；补记过去的调整可能影响后续余额调整。');
 };
 const load=async()=>{
  const account=fields.account_id.value,id=++serial;rows=null;loadedAccount='';error='';update();if(!account){error='请选择需要调整的账户';update();return}
  $('#balanceAdjustmentRefresh').disabled=true;
  try{const next=await allCatalogRows('TransBalanceDetail',{AccountID:account},context);if(!valid()||serial!==id||fields.account_id.value!==account)return;rows=next;loadedAccount=account;offline=typeof isOfflineReadFallback==='function'&&isOfflineReadFallback(next);update()}catch(e){if(valid()&&serial===id){rows=null;error='未能读取账面余额：'+e.message+'。可重新读取后核对。';update()}}finally{if(valid()&&serial===id)$('#balanceAdjustmentRefresh').disabled=false}
 };
 (fields.balance_target||fields.amount).addEventListener('input',update);fields.date.addEventListener('change',update);fields.time.addEventListener('input',update);fields.account_id.addEventListener('change',()=>{if(fields.balance_target){const target=balanceAdjustmentDisplayAmount((state.refs.Account||[]).find(a=>a.AccountID===fields.account_id.value),balanceAdjustmentCents(fields.amount.value));fields.balance_target.value=target==null?'':balanceAdjustmentDecimal(target)}return load()});
 form.querySelectorAll('[name="adjustment_report_choice"]').forEach(radio=>radio.addEventListener('change',()=>{if(radio.checked){fields.include_adjustment.value=radio.value;update()}}));
 form.validateBalanceAdjustment=()=>{if(!rows||loadedAccount!==fields.account_id.value)throw Error('请先重新读取并核对账面余额');if(balanceAdjustmentCents(fields.amount.value)==null)throw Error('请填写最多两位小数的'+(Number((state.refs.Account||[]).find(a=>a.AccountID===fields.account_id.value)?.AccountTypeID)===3?'实际待还金额':'实际余额'));};
 $('#balanceAdjustmentRefresh').onclick=load;return load();
}

function balanceAdjustmentDetailFields(raw,account,transaction){
 if(!raw)return [];
 const target=balanceAdjustmentCents(String(raw.Balance)),incoming=balanceAdjustmentCents(String(raw.AmountIn||0)),outgoing=balanceAdjustmentCents(String(raw.AmountOut||0));if(target==null||incoming==null||outgoing==null)return [['调整信息','金额资料不完整，请重新读取']];const delta=incoming-outgoing,currency=account?.Currency||'',included=balanceAdjustmentIncluded(raw,transaction),effect=balanceAdjustmentEffect(target-delta,target,included);
 const credit=Number(account?.AccountTypeID)===3;
 return [['调整范围',credit?'信用卡待还金额':balanceAdjustmentIsCash(account)?'账户内可用资金':'账户余额'],[credit?'调整前待还金额':balanceAdjustmentIsCash(account)?'调整前可用资金':'调整前账面余额',balanceAdjustmentMoney(balanceAdjustmentDisplayAmount(account,target-delta),currency)],[credit?'调整后待还金额':balanceAdjustmentIsCash(account)?'调整后可用资金':'调整后实际余额',balanceAdjustmentMoney(balanceAdjustmentDisplayAmount(account,target),currency)],['调整方向',credit?(delta>0n?'待还减少':delta<0n?'待还增加':'无差额'):delta>0n?'调增':delta<0n?'调减':'无差额'],['调整差额',balanceAdjustmentMoney(delta<0n?-delta:delta,currency)],['差额收支处理',credit&&!included&&delta!==0n?'不计入收入或支出，仅调整待还金额':effect.report]];
}

function balanceAdjustmentHero(raw,account){
 if(!raw)return null;
 const incoming=balanceAdjustmentCents(raw.AmountIn??0),outgoing=balanceAdjustmentCents(raw.AmountOut??0);if(incoming==null||outgoing==null)return null;
 const delta=balanceAdjustmentDisplayAmount(account,incoming-outgoing),credit=Number(account?.AccountTypeID)===3;return {label:(credit?'待还金额':balanceAdjustmentIsCash(account)?'可用资金':'余额')+(delta>0n?'调增':delta<0n?'调减':'无差额'),value:(delta>0n?'+':delta<0n?'−':'')+balanceAdjustmentMoney(delta<0n?-delta:delta,account?.Currency||'')};
}

function balanceAdjustmentIncluded(raw,transaction,operation={}){return Number(raw?.InCome)===1&&Number(transaction?.isInOut)!==0&&operation.include_in_reports!==false}
async function hydrateBalanceAdjustment(existing,context){
 const [details,transactions]=await Promise.all([allCatalogRows('TransReviseBalance',{TransID:existing.id},context),allCatalogRows('Trans',{TransID:existing.id},context)]),raw=details[0],transaction=transactions[0];
 if(!raw||!transaction)throw Error('余额调整明细不完整，请重新读取后编辑');
 return {...existing,include_adjustment:balanceAdjustmentIncluded(raw,transaction,existing),category_id:raw.SubjectID};
}
