'use strict';

function walletConnectionPresentation(s,now=Date.now()){
 const count=(s.pending||0)+(s.files||0),fresh=s.checkedAt&&now>=s.checkedAt&&now-s.checkedAt<120000;
 const result=(kind,label,detail)=>({kind,label,detail,count});
 if(s.authExpired)return result('warning','登录已过期','重新登录后可继续同步');
 if(s.health==='down')return result('offline','连接已断开',count?'本机有 '+count+' 项待同步':'正在使用本机已保存的数据');
 if(s.health==='error')return result('warning','服务状态异常','服务器检查未通过，点击查看');
 if(s.queueError)return result('warning','同步状态待核对','无法读取本机同步记录');
 if(s.conflicts)return result('warning','有 '+s.conflicts+' 项需处理','打开同步记录核对后继续');
 if(s.syncing||s.loading)return result('syncing','正在同步',count?'剩余 '+count+' 项':'正在读取最新账本');
 if(count)return result('pending','待同步 '+count+' 项',s.failed?'有内容需要重试，草稿已保留':'本机改动将在连接恢复后保存');
 if(s.fallback)return result('pending','账本待刷新','当前显示本机已保存的数据');
 if(!fresh||s.health==='checking'||!s.queueKnown)return result('checking','正在检查连接','核对服务器与同步状态');
 if(s.health==='ok'&&s.bookConfirmed)return result('synced','已同步','数据库连接正常');
 if(s.health==='ok')return result('connected','已连接','数据库连接正常');
 if(s.bookConfirmed)return result('connected','账本已连接','服务健康状态暂未确认');
 return result('checking','连接待确认','点击重新检查连接');
}

let walletConnectionState=null,walletConnectionKey='',walletConnectionSerial=0,walletSidebarInitialized=false;
function walletConnectionIdentity(){return [state.token||'',state.user?.id||'',state.book?.id||'',state.bookEpoch||0].join('|')}
function walletConnectionSnapshot(){
 const key=walletConnectionIdentity();
 if(key!==walletConnectionKey||!walletConnectionState){walletConnectionKey=key;walletConnectionState={health:'unknown',checkedAt:0,pending:0,files:0,queueKnown:false,bookConfirmed:false,fallback:false,lastSync:0};walletConnectionSerial++}
 return walletConnectionState;
}
function walletConnectionCurrent(key){return key===walletConnectionIdentity()}
function walletConnectionTime(value){return value?new Intl.DateTimeFormat('zh-CN',{hour:'2-digit',minute:'2-digit',hour12:false}).format(new Date(value)):'尚未完成'}
function renderWalletConnection(){
 const button=document.querySelector('#sidebarSync');if(!button)return;
 const data=walletConnectionSnapshot(),view=walletConnectionPresentation({...data,syncing:typeof syncInProgress!=='undefined'&&syncInProgress,loading:!!state.initializing||!!state.bookLoading});
 button.dataset.status=view.kind;
 for(const [id,value] of [['sidebarSyncLabel',view.label],['sidebarSyncDetail',view.detail]]){const el=document.getElementById(id);if(el&&el.textContent!==value)el.textContent=value}
 button.title=view.detail+(data.lastSync?' · 最近同步 '+walletConnectionTime(data.lastSync):'');
 button.setAttribute('aria-label',view.label+'，'+view.detail+'，查看连接与同步');
 const queue=document.querySelector('#syncQueue');if(queue&&state.user){queue.textContent=view.label;queue.title=view.detail;queue.setAttribute('aria-label',view.label+'，查看同步记录')}
}
function walletConnectionQueue(rows,files,error=false){
 const data=walletConnectionSnapshot();data.pending=rows.length;data.files=files.length;data.queueKnown=!error;data.queueError=error;
 data.conflicts=rows.filter(row=>row.status===409).length;
 data.failed=rows.some(row=>row.status||row.error)||files.some(row=>row.error);
 renderWalletConnection();
}
function walletConnectionRequest(path,method,token,book,epoch,data,error){
 if(token!==state.token||book!==state.book?.id||epoch!==(state.bookEpoch||0))return;
 const status=walletConnectionSnapshot(),bookRequest=book&&path.startsWith('/books/'+book+'/');
 if(error){
  if(error.status===401)status.authExpired=true;
  else if(!error.status||error.status>=500){status.health=error.status?'error':'down';status.checkedAt=Date.now()}
  if(bookRequest&&method==='GET')status.fallback=true;
 }else{
  if(path!=='/status'&&!(typeof isOfflineReadFallback==='function'&&isOfflineReadFallback(data)))status.authExpired=false;
  if(bookRequest&&typeof isOfflineReadFallback==='function'&&isOfflineReadFallback(data))status.fallback=true;
 }
 renderWalletConnection();
}
function walletConnectionBookRead(context,confirmed){
 if(!context.current())return;
 const data=walletConnectionSnapshot();data.bookConfirmed=confirmed;data.fallback=!confirmed;
 if(confirmed)data.lastSync=Date.now();
 renderWalletConnection();
 if(!data.checkedAt||data.health!=='ok'||Date.now()-data.checkedAt>=60000)checkWalletConnection().catch(()=>{});
}
async function checkWalletConnection(){
 if(!state.user)return;
 const data=walletConnectionSnapshot(),key=walletConnectionKey,serial=++walletConnectionSerial;
 data.health='checking';renderWalletConnection();
 const controller=new AbortController(),timeout=setTimeout(()=>controller.abort(),8000);
 try{
  const response=await fetch('/readyz',{cache:'no-store',signal:controller.signal}),body=await response.json().catch(()=>null);
  if(!walletConnectionCurrent(key)||serial!==walletConnectionSerial)return;
  data.health=response.ok&&body?.status==='ok'?'ok':response.status>=500?'error':'unknown';data.checkedAt=Date.now();
 }catch{
  if(walletConnectionCurrent(key)&&serial===walletConnectionSerial){data.health='down';data.checkedAt=Date.now()}
 }finally{clearTimeout(timeout);if(walletConnectionCurrent(key)&&serial===walletConnectionSerial)renderWalletConnection()}
}
function closeSidebarMore(restore=false){
 const trigger=document.querySelector('#sidebarMore'),menu=document.querySelector('#sidebarMoreMenu');if(!trigger||!menu)return;
 menu.hidden=true;trigger.setAttribute('aria-expanded','false');if(restore)trigger.focus();
}
async function showWalletConnection(){
 closeSidebarMore();const key=walletConnectionIdentity();
 dialog('连接与同步','<p class="file-info">查看服务器连接与本机改动的保存状态。</p><div id="walletConnectionDetails" class="wallet-connection-details" role="status"></div><div class="wallet-connection-actions"><button type="button" id="walletCheckConnection">检查连接</button><button type="button" id="walletOpenSync">查看同步记录</button></div>',async()=>{});
 const form=document.querySelector('#modalForm'),save=form.querySelector('.modal-buttons .primary');save.hidden=true;form.querySelector('#cancelModal').textContent='关闭';
 const valid=()=>form.isConnected&&document.querySelector('#modal').open&&walletConnectionCurrent(key);
 function draw(){if(!valid())return;const data=walletConnectionSnapshot(),fresh=data.checkedAt&&Date.now()-data.checkedAt<120000;const rows=[['服务器',data.health==='ok'&&fresh?'连接正常':data.health==='checking'?'检查中':data.health==='down'?'连接已断开':data.health==='error'?'检查未通过':'待确认'],['数据库',data.health==='ok'&&fresh?'连接正常':'暂未确认'],['本机待同步',data.queueError?'读取失败，需重试':data.queueKnown?(data.pending+data.files)+' 项':'检查中'],['最近读取账本',walletConnectionTime(data.lastSync)]];const box=form.querySelector('#walletConnectionDetails');box.replaceChildren();for(const [name,value]of rows){const row=document.createElement('div'),label=document.createElement('span'),text=document.createElement('strong');label.textContent=name;text.textContent=value;row.append(label,text);box.append(row)}}
 async function refresh(){const button=form.querySelector('#walletCheckConnection');button.disabled=true;try{await Promise.all([checkWalletConnection(),updateSyncBadge()]);draw()}finally{if(valid())button.disabled=false}}
 form.querySelector('#walletCheckConnection').onclick=refresh;
 form.querySelector('#walletOpenSync').onclick=()=>{if(valid())showSyncQueue().catch(notice)};
 draw();await refresh();
}
function initializeWalletSidebar(){
 walletConnectionSnapshot();renderWalletConnection();
 if(walletSidebarInitialized){checkWalletConnection().catch(()=>{});return}
 walletSidebarInitialized=true;
 document.querySelector('#sidebarSync').onclick=()=>showWalletConnection().catch(notice);
 const trigger=document.querySelector('#sidebarMore'),menu=document.querySelector('#sidebarMoreMenu');
 const open=()=>{menu.hidden=false;trigger.setAttribute('aria-expanded','true')};
 trigger.onclick=()=>{if(menu.hidden)open();else closeSidebarMore()};
 trigger.onkeydown=event=>{if(event.key==='ArrowDown'||event.key==='ArrowUp'){event.preventDefault();open();const items=menu.querySelectorAll('button');items[event.key==='ArrowUp'?items.length-1:0].focus()}};
 menu.onkeydown=event=>{if(event.key==='Escape'){event.preventDefault();closeSidebarMore(true)}else if(['ArrowDown','ArrowUp','Home','End'].includes(event.key)){event.preventDefault();const items=[...menu.querySelectorAll('button')],i=items.indexOf(document.activeElement);items[event.key==='Home'?0:event.key==='End'?items.length-1:(i+(event.key==='ArrowUp'?-1:1)+items.length)%items.length].focus()}};
 document.addEventListener('click',event=>{if(!trigger.contains(event.target)&&(!menu.contains(event.target)||event.target.closest('button')))closeSidebarMore()});
 document.addEventListener('keydown',event=>{if(event.key==='Escape'&&!menu.hidden)closeSidebarMore(true)});
 document.addEventListener('focusin',event=>{if(!menu.hidden&&!trigger.contains(event.target)&&!menu.contains(event.target))closeSidebarMore()});
 for(const name of ['online','offline','focus'])window.addEventListener(name,()=>{if(state.user)checkWalletConnection().catch(()=>{})});
 document.addEventListener('visibilitychange',()=>{if(document.visibilityState==='visible'&&state.user)checkWalletConnection().catch(()=>{})});
 setInterval(()=>{if(state.user&&document.visibilityState!=='hidden')checkWalletConnection().catch(()=>{})},60000);
 checkWalletConnection().catch(()=>{});
}
