'use strict';

const shortcutActions=[
 {id:'daily',name:'日常收支',kind:'expense',default:'a'},
 {id:'split',name:'多项收支',kind:'split',default:'m'},
 {id:'transfer',name:'转账',kind:'transfer',default:'z'},
 {id:'advance',name:'垫付',kind:'advance',default:'d'},
 {id:'reimburse',name:'报销',kind:'reimburse',default:'b'},
 {id:'record',name:'记账菜单',default:'n'},
 {id:'copy',name:'复制当前交易',button:'copyTransaction',default:'mod+c'},
 {id:'copyToday',name:'复制当前交易到今天',button:'copyTransactionToday',default:'mod+shift+c'},
 {id:'delete',name:'删除当前交易',button:'deleteTransaction',default:'backspace'}
];
function shortcutDefaults(){return {enabled:true,bindings:Object.fromEntries(shortcutActions.map(action=>[action.id,action.default]))}}
function shortcutStorageKey(){return 'richme-shortcuts:'+state.user?.id}
function normalizeShortcut(value){
 if(value==='')return '';if(typeof value!=='string')throw Error('快捷键格式无效');
 const parts=value.toLowerCase().split('+'),key=parts.pop(),mods=['mod','alt','shift'].filter(mod=>parts.includes(mod));
 if(!/^(?:[a-z0-9]|backspace|delete)$/.test(key)||parts.some(part=>!['mod','alt','shift'].includes(part))||new Set(parts).size!==parts.length)throw Error('请使用字母、数字、退格或删除键，可配合 Ctrl／Command、Alt 和 Shift');
 if(mods.includes('mod')&&['a','b','d','e','f','h','i','j','k','l','n','o','p','q','r','s','t','u','w','x','v','y','z'].includes(key))throw Error('此组合由浏览器或系统使用，请选择其他快捷键');
 return [...mods,key].join('+');
}
function validateShortcuts(preferences){
 const seen=new Set(),out={enabled:preferences.enabled!==false,bindings:{}};
 for(const action of shortcutActions){const key=normalizeShortcut(preferences.bindings?.[action.id]??action.default);if(key&&seen.has(key))throw Error('两个动作不能使用同一个快捷键');if(key==='mod+c'&&!['copy','copyToday'].includes(action.id))throw Error('Ctrl／Command+C 用于复制当前交易');if(key)seen.add(key);out.bindings[action.id]=key}
 return out;
}
function shortcutPreferences(){try{const saved=JSON.parse(localStorage.getItem(shortcutStorageKey())||'null');return saved?validateShortcuts(saved):shortcutDefaults()}catch{return shortcutDefaults()}}
function shortcutLabel(value){return value?value.split('+').map(key=>({mod:'Ctrl / ⌘',alt:'Alt',shift:'Shift',backspace:'⌫',delete:'Delete'})[key]||key.toUpperCase()).join(' + '):'未设置'}
function shortcutEventValue(event){
 if(event.isComposing||event.keyCode===229||event.getModifierState?.('AltGraph')||event.metaKey&&event.ctrlKey)return null;
 const key=String(event.key||'').toLowerCase();if(!/^(?:[a-z0-9]|backspace|delete)$/.test(key))return null;
 return [...(event.metaKey||event.ctrlKey?['mod']:[]),...(event.altKey?['alt']:[]),...(event.shiftKey?['shift']:[]),key].join('+');
}
function shortcutForKind(kind){const preferences=shortcutPreferences(),action=shortcutActions.find(action=>action.kind===kind);return preferences.enabled&&action?shortcutLabel(preferences.bindings[action.id]).replace('未设置',''):''}
function shortcutEditingTarget(target){return !!target?.closest?.('input,textarea,select,[role="textbox"],[role="combobox"],[contenteditable]:not([contenteditable="false"])')}
function shortcutActionForEvent(event){
 if(event.defaultPrevented||event.repeat||event.isComposing||event.keyCode===229||shortcutEditingTarget(event.target)||!state.user||!state.book||state.bookLoading||state.bookLoadError||state.recordBusy)return null;
 const preferences=shortcutPreferences();if(!preferences.enabled)return null;
 const key=shortcutEventValue(event),action=key&&shortcutActions.find(action=>preferences.bindings[action.id]===key);if(!action)return null;
 const modal=document.querySelector('dialog[open]');if(document.querySelector('dialog[open]:not(#modal)'))return null;
 if(action.button){if(!modal||modal!==$('#modal')||!modal.classList.contains('transaction-dialog')||String(window.getSelection?.()||'').length)return null;const button=$('#'+action.button);return button&&!button.disabled?{action,button}:null}
 if(modal||!writable())return null;
 return {action};
}
function handleAppShortcut(event){
 const match=shortcutActionForEvent(event);if(!match)return;event.preventDefault();
 if(match.button){match.button.click();return}
 if(typeof recordingPopup!=='undefined'&&recordingPopup)closeRecordMenu(false);
 const options=state.module==='accountDetail'?{account_id:state.accountID}:{};
 if(match.action.kind)openRecordForm(null,{...options,kind:match.action.kind}).catch(notice);else operationForm(null,options).catch(notice);
}
function showKeyboardShortcuts(){
 const user=state.user?.id,token=state.token;let draft=shortcutPreferences();
 dialog('快捷键设置','<p class="file-info">此设备上当前账号的快捷键，对所有账本生效。适用于电脑或外接键盘；Ctrl 与 Command 使用同一设置。</p><label class="fund-check"><input name="shortcuts_enabled" type="checkbox" '+(draft.enabled?'checked':'')+'> 启用快捷键</label><div class="shortcut-settings-list">'+shortcutActions.map(action=>'<div class="shortcut-settings-row field-action-row"><label>'+esc(action.name)+'<input name="shortcut_'+action.id+'" data-shortcut-capture="'+action.id+'" aria-label="'+esc(action.name)+'快捷键" readonly value="'+esc(shortcutLabel(draft.bindings[action.id]))+'" placeholder="点击后按下快捷键"></label><button type="button" data-shortcut-clear="'+action.id+'" aria-label="清除'+esc(action.name)+'快捷键">清除</button></div>').join('')+'</div><button type="button" id="resetKeyboardShortcuts">恢复默认快捷键</button><p class="file-info">点击输入框后按键录入；Tab 可切换焦点。复制和删除仅在当前交易详情中生效，删除仍需确认。文字输入、中文选字及选中文字时保留正常操作。</p>',()=>{
  if(state.user?.id!==user||state.token!==token)throw Error('登录账号已变化，请重新打开设置');
  const value=validateShortcuts({...draft,enabled:$('#modalForm').elements.shortcuts_enabled.checked});
  try{localStorage.setItem(shortcutStorageKey(),JSON.stringify(value))}catch{throw Error('无法保存设备快捷键，请检查浏览器本地存储')}
 });
 const form=$('#modalForm'),signature=()=>JSON.stringify({...draft,enabled:form.elements.shortcuts_enabled.checked}),initial=signature();
 state.recordCloseGuard=async()=>signature()===initial||await confirmDiscardChanges('还有未保存的快捷键设置，确定放弃？');$('#cancelModal').onclick=requestModalClose;
 function draw(){for(const action of shortcutActions)form.elements['shortcut_'+action.id].value=shortcutLabel(draft.bindings[action.id])}
 form.querySelectorAll('[data-shortcut-capture]').forEach(input=>input.onkeydown=event=>{
  if(event.key==='Tab'||event.key==='Escape')return;event.preventDefault();event.stopPropagation();
  if(event.isComposing||event.keyCode===229)return;
  const value=shortcutEventValue(event);if(value===null)return;
  try{draft=validateShortcuts({...draft,bindings:{...draft.bindings,[input.dataset.shortcutCapture]:value}});$('#modalError').textContent='';draw()}catch(error){$('#modalError').textContent=error.message}
 });
 form.querySelectorAll('[data-shortcut-clear]').forEach(button=>button.onclick=()=>{draft.bindings[button.dataset.shortcutClear]='';$('#modalError').textContent='';draw()});
 $('#resetKeyboardShortcuts').onclick=()=>{draft=shortcutDefaults();form.elements.shortcuts_enabled.checked=true;$('#modalError').textContent='';draw()};
}
document.addEventListener('keydown',handleAppShortcut);
