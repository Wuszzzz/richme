'use strict';
let modalNavigationPending=false;
async function allowModalNavigation(){
 if(modalNavigationPending||state.recordBusy||document.querySelector('dialog[open]:not(#modal)'))return false;
 const modal=$('#modal'),form=$('#modalForm'),guard=state.recordCloseGuard,user=state.user?.id,book=state.book?.id,token=state.token;
 if(!modal.open)return true;
 modalNavigationPending=true;
 try{
  const allowed=!guard||await guard();
  return !!allowed&&modal.open&&form.isConnected&&$('#modalForm')===form&&state.recordCloseGuard===guard&&!state.recordBusy&&state.user?.id===user&&state.book?.id===book&&state.token===token;
 }catch(error){notice(error);return false}finally{modalNavigationPending=false}
}
function confirmDiscardChanges(message='还有未保存的内容，确定放弃这次修改？'){
 if(document.querySelector('#formDiscardConfirmation'))return Promise.resolve(false);
 if(typeof systemPreferences==='function'&&!systemPreferences().confirmDiscard)return Promise.resolve(true);
 return new Promise(resolve=>{
  const previous=document.activeElement,dialog=document.createElement('dialog');dialog.id='formDiscardConfirmation';dialog.className='transaction-delete-confirm';
  dialog.setAttribute('aria-labelledby','formDiscardTitle');dialog.setAttribute('aria-describedby','formDiscardExplanation');
  dialog.innerHTML='<form><h2 id="formDiscardTitle">放弃未保存的修改？</h2><p id="formDiscardExplanation"></p><div class="transaction-delete-actions"><button type="button" data-keep-editing>继续编辑</button><button type="submit" class="danger">放弃修改</button></div></form>';
  dialog.querySelector('#formDiscardExplanation').textContent=message;
  let settled=false;const finish=value=>{if(settled)return;settled=true;dialog.close();dialog.remove();if(previous?.isConnected)previous.focus();resolve(value)};
  dialog.addEventListener('cancel',event=>{event.preventDefault();finish(false)});dialog.addEventListener('close',()=>finish(false));dialog.querySelector('[data-keep-editing]').onclick=()=>finish(false);dialog.querySelector('form').onsubmit=event=>{event.preventDefault();finish(true)};
  document.body.append(dialog);dialog.showModal();dialog.querySelector('[data-keep-editing]').focus();
 });
}
function confirmTransactionDeletion(){
 if(document.querySelector('#transactionDeleteConfirmation'))return Promise.resolve(false);
 return new Promise(resolve=>{
  const previous=document.activeElement,dialog=document.createElement('dialog');dialog.id='transactionDeleteConfirmation';dialog.className='transaction-delete-confirm';
  dialog.setAttribute('aria-labelledby','transactionDeleteTitle');dialog.setAttribute('aria-describedby','transactionDeleteExplanation');
  dialog.innerHTML='<form><h2 id="transactionDeleteTitle">删除这笔交易？</h2><p id="transactionDeleteExplanation">删除后会重新计算账户余额和相关统计。请确认已选中正确的账目。</p><div class="transaction-delete-actions"><button type="button" data-cancel-delete>取消</button><button type="submit" class="danger" data-confirm-delete>删除交易</button></div></form>';
  let settled=false;const finish=value=>{if(settled)return;settled=true;dialog.close();dialog.remove();if(previous?.isConnected)previous.focus();resolve(value)};
  dialog.addEventListener('cancel',event=>{event.preventDefault();finish(false)});dialog.addEventListener('close',()=>finish(false));dialog.querySelector('[data-cancel-delete]').onclick=()=>finish(false);dialog.querySelector('form').onsubmit=event=>{event.preventDefault();finish(true)};
  document.body.append(dialog);dialog.showModal();dialog.querySelector('[data-cancel-delete]').focus();
 });
}
