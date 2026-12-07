'use strict';

function accountPickerConstraints(source){
 const form=source.closest('form'),kind=form?.elements.kind?.value,workflow=(state.workflows||[]).find(w=>w.kind===kind);
 let types=source.dataset.accountTypes?.split(',').map(Number).filter(n=>Number.isInteger(n)&&n>0);
 if(!types?.length&&source.name==='account_id')types=workflow?.account_types?.length?[...workflow.account_types]:kind?.startsWith('fund_')?[10]:undefined;
 if(!types?.length&&source.name==='to_account_id'&&['card_repay','exchange_repay'].includes(kind))types=[3];
 return {types,currency:source.dataset.accountCurrency||''};
}

function accountCreationSubmission(save,read){
 let committed=null;
 return {get committed(){return committed},async submit(fields){if(!committed)committed=await save(fields);if(!committed?.id)throw Error('账户保存结果缺少标识，请刷新核对');return read(committed.id)}};
}

// Account forms share one implementation in both the account page and pickers.
// Each creator owns its DOM, so nested cash-account creation preserves its parent.
function openAccountFromPicker(picker,onCreated,{context=bookReadContext(),onCancel,accountTypes,currency=''}={}){
 const creator=document.createElement('dialog'),headingID='account-create-'+crypto.randomUUID();creator.className='account-create-dialog';creator.setAttribute('aria-labelledby',headingID);
 document.body.append(creator);picker.close();
 let busy=false,closed=false,cancelPending=false,guard=()=>true,currentForm;
 const current=()=>!closed&&creator.isConnected&&context.current();
 const finish=()=>{if(closed)return;closed=true;creator.close();creator.remove()};
 const cancel=async()=>{if(busy||cancelPending||!current())return;cancelPending=true;const originalForm=currentForm,originalGuard=guard;try{if(!await guard()||busy||!current()||currentForm!==originalForm||guard!==originalGuard)return;finish();if(context.current()){onCancel?.();picker.showModal()}}finally{cancelPending=false}};
 creator.addEventListener('cancel',e=>{e.preventDefault();cancel()});
 function heading(title){creator.innerHTML='<div class="picker-heading"><button type="button" class="dialog-back-button" data-account-create-close aria-label="返回账户选择"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m11.5 5-5 5 5 5"/></svg></button><h2 id="'+headingID+'">'+esc(title)+'</h2></div>';creator.querySelector('[data-account-create-close]').onclick=cancel}
 const mount=(title,html,save)=>{
  if(!current())throw Error('账本已切换，请重新打开账户选择');
  creator.classList?.remove('account-type-picker-dialog');heading(title);creator.insertAdjacentHTML('beforeend','<p class="file-info">创建后回到原表单，已填内容会保留。</p><div class="account-create-error" role="alert"></div><form class="account-create-form">'+html+'<div class="modal-buttons"><button type="button" data-account-create-cancel>返回账户选择</button><button type="submit" class="primary">创建并选择</button></div></form>');
  const form=creator.querySelector('form'),error=creator.querySelector('.account-create-error');currentForm=form;
  creator.querySelector('[data-account-create-cancel]').onclick=cancel;
  const submission=accountCreationSubmission(async fields=>{validateRecordChoices(form);return save(fields)},async id=>{
   form.querySelectorAll('input,select,textarea,button:not(.modal-buttons button)').forEach(el=>el.disabled=true);await preload();if(!current())return null;
   const row=(state.refs.Account||[]).find(a=>a.AccountID===id);if(!row)throw Error('未读取到新账户，请重试读取');
   if(accountTypes?.length&&!accountTypes.includes(Number(row.AccountTypeID))||currency&&row.Currency!==currency)throw Error('新账户不符合此字段的类型或币种，请返回选择');return row;
  });
  const signature=()=>JSON.stringify({fields:[...new FormData(form)],tags:[...form.querySelectorAll('[data-policy-tag]')].map(b=>b.dataset.policyTag)}),initial=signature();guard=async()=>submission.committed||signature()===initial||await confirmDiscardChanges('还有未保存的账户资料，确定返回？');
  form.onsubmit=async e=>{
   e.preventDefault();if(busy)return;busy=true;const button=e.submitter||form.querySelector('.primary');button.disabled=true;error.textContent='';
   try{
    if(!current())throw Error('账本已切换，请重新打开账户选择');
    const row=await submission.submit(new FormData(form));if(!current())return finish();
    finish();onCreated(row);
   }catch(err){if(form.isConnected){error.textContent=(submission.committed?'账户已创建，':'')+err.message;if(submission.committed)button.textContent='重试读取新账户'}}finally{busy=false;if(form.isConnected)button.disabled=false}
  };
  enhanceAccountSelects(form);enhanceRecordPickers(form);enhanceDialogSelects(form);creator.scrollTop=0;
  return {form,modal:creator,setCloseGuard(fn){guard=()=>submission.committed||fn()}};
 };
 const types=(state.refs.AccountType||[]).filter(t=>t.AccountTypeID>0&&(!accountTypes?.length||accountTypes.includes(Number(t.AccountTypeID))));
 creator.classList?.add('account-type-picker-dialog');heading('选择账户类型');creator.insertAdjacentHTML('beforeend','<p class="account-form-intro">'+(currency?'本次需要 '+esc(currency)+' 账户。':'选择要新增的账户类型。')+'原表单中的金额、备注与附件会保留。</p>'+renderAccountTypeGroups(types,{insuranceModels:false,prefix:headingID,attribute:'data-account-create-type'})+'<div class="account-create-error" role="alert"></div><div class="modal-buttons"><button type="button" data-account-create-cancel>返回账户选择</button></div>');
 creator.querySelector('[data-account-create-cancel]').onclick=cancel;
 creator.querySelectorAll('[data-account-create-type]').forEach(b=>b.onclick=async()=>{if(busy||!current())return;busy=true;try{const type=Number(b.dataset.accountCreateType);if(!accountTypeCanCreate(type))throw Error('该类型暂不支持新建，可继续查看已有账户');const options={mount,currency,typeName:accountTypeChoiceName(type,b.dataset.accountTypeVariant)};if(simpleAccountTypes.has(type))await showAccountSetup(null,type,options);else if(type===10)await editFundAccount(null,null,options);else await configuredAccountForm(null,type,options)}catch(e){const error=creator.querySelector('.account-create-error');if(error)error.textContent=e.message}finally{busy=false}});
 creator.showModal();return {cancel,currentForm:()=>currentForm};
}
