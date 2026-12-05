'use strict';

function systemPreferenceKey(){return 'richme-system:'+state.user?.id}
function systemPreferences(){
  try{
    const value=JSON.parse(localStorage.getItem(systemPreferenceKey())||'{}');
    return {confirmDiscard:value?.confirmDiscard!==false};
  }catch{return {confirmDiscard:true}}
}

function showSystemSettings(){
  const user=state.user?.id,token=state.token,preferences=systemPreferences();
  dialog('系统设置',
    '<p class="system-settings-intro">此设备上当前账号的操作偏好，对所有账本生效。</p>'+
    '<section class="system-settings-section"><h3>弹窗与确认</h3>'+
    '<label class="system-setting-row" for="confirmDiscard"><span><strong>关闭未保存弹窗时二次确认</strong><small>取消、关闭或按 Esc 离开已填写的表单时，先询问是否放弃。</small></span><input id="confirmDiscard" name="confirmDiscard" class="system-setting-switch" type="checkbox" role="switch" '+(preferences.confirmDiscard?'checked':'')+' aria-describedby="discardPreferenceHelp"></label>'+
    '<p id="discardPreferenceHelp" class="system-settings-help" role="status"></p></section>',()=>{
      if(state.user?.id!==user||state.token!==token)throw Error('账号已变化，请重新打开系统设置');
      const confirmDiscard=form.elements.confirmDiscard.checked;
      try{localStorage.setItem(systemPreferenceKey(),JSON.stringify({confirmDiscard}))}
      catch{throw Error('无法保存系统设置，请检查浏览器本地存储后重试。')}
    });
  const form=$('#modalForm'),toggle=form.elements.confirmDiscard;
  const draw=()=>{form.querySelector('#discardPreferenceHelp').textContent=toggle.checked?'已开启：有未保存内容时会询问；空白表单直接关闭。':'已关闭：直接退出，未保存的填写内容会丢弃。删除账目等操作仍需确认。'};
  toggle.onchange=draw;draw();
  state.recordCloseGuard=()=>toggle.checked===preferences.confirmDiscard||confirmDiscardChanges('系统设置尚未保存，确定放弃这次修改？');
  $('#cancelModal').onclick=requestModalClose;
}
