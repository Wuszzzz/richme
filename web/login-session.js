'use strict';

const loginSessionKey='richme-session-v1',loginSessionMaxAge=7*24*60*60*1000;
let activeLoginToken='';
function loginStorageRead(storage,key){try{return (storage==='local'?localStorage:sessionStorage).getItem(key)}catch{return null}}
function loginStorageRemove(storage,key){try{(storage==='local'?localStorage:sessionStorage).removeItem(key)}catch{}}
function savedLoginSession(){
 try{const value=JSON.parse(localStorage.getItem(loginSessionKey)||'null');return value&&typeof value.token==='string'&&value.token&&typeof value.user_id==='string'&&Number.isFinite(value.expires_at)?value:null}catch{return null}
}
function saveLoginSession(token,userID=''){
 if(typeof token!=='string'||!token)return;
 const previous=savedLoginSession(),value={token,user_id:String(userID||(previous?.token===token?previous.user_id:'')||''),expires_at:previous?.token===token?previous.expires_at:Date.now()+loginSessionMaxAge};
 activeLoginToken=token;
 try{sessionStorage.setItem('ledger_token',token);if(value.user_id)sessionStorage.setItem('ledger_uid',value.user_id);else sessionStorage.removeItem('ledger_uid')}catch{}
 try{localStorage.setItem(loginSessionKey,JSON.stringify(value));return true}catch{return false}
}
function clearLoginSession(expectedToken=activeLoginToken){
 const saved=savedLoginSession();if(!expectedToken||saved?.token===expectedToken)loginStorageRemove('local',loginSessionKey);
 const current=loginStorageRead('session','ledger_token');if(!expectedToken||!current||current===expectedToken){loginStorageRemove('session','ledger_token');loginStorageRemove('session','ledger_uid')}
 if(!expectedToken||activeLoginToken===expectedToken)activeLoginToken='';
}
function restoreLoginSession(){
 const saved=savedLoginSession();
 if(saved){
  if(saved.expires_at<=Date.now()){clearLoginSession(saved.token);return ''}
  activeLoginToken=saved.token;
  try{sessionStorage.setItem('ledger_token',saved.token);if(saved.user_id)sessionStorage.setItem('ledger_uid',saved.user_id);else sessionStorage.removeItem('ledger_uid')}catch{}
  return saved.token;
 }
 const legacy=loginStorageRead('session','ledger_token')||'';
 if(legacy)saveLoginSession(legacy,loginStorageRead('session','ledger_uid')||'');
 return legacy;
}
if(typeof window!=='undefined')window.addEventListener('storage',event=>{
 if(event.key!==loginSessionKey||event.newValue!==null)return;
 let previous;try{previous=JSON.parse(event.oldValue||'null')}catch{return}
 if(previous?.token&&previous.token===activeLoginToken){clearLoginSession(previous.token);location.reload()}
});
