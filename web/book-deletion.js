'use strict';

// Passwords and deletion reviews deliberately bypass the offline request/cache path.
async function bookDeletionRequest(path,method,body,token){
 if(navigator.onLine===false)throw Error('删除账本需要联网，请连接服务器后重试。');
 const response=await fetch('/api'+path,{method,cache:'no-store',headers:{Authorization:'Bearer '+token,...(body?{'Content-Type':'application/json'}:{})},...(body?{body:JSON.stringify(body)}:{})});
 const result=await response.json();
 if(!response.ok)throw Object.assign(Error(result.error||'无法处理删除请求'),{status:response.status});
 return result;
}

async function clearDeletedBookCache(user,book){
 if(typeof cancelOfflineBookDownload==='function')cancelOfflineBookDownload();
 const db=await richmeDB(),prefix='/books/'+book,key=offlineCacheGenerationPrefix+user;
 const lease=typeof offlineRecordLease==='function'?offlineRecordLease('reads','put',{key,user}):null;
 await new Promise((resolve,reject)=>{
  const tx=db.transaction(['reads','snapshots','pending','files'],'readwrite'),reads=tx.objectStore('reads');let failure;
  const run=()=>{
   reads.put({key,user,generation:crypto.randomUUID(),sequence:0});
   for(const name of ['reads','snapshots','pending','files']){
    const request=tx.objectStore(name).openCursor();
    request.onsuccess=()=>{
     const cursor=request.result;if(!cursor)return;const row=cursor.value;
     if(row.user===user){
      const path=name==='reads'?String(row.key).slice((user+':').length):row.path;
      const belongs=path===prefix||path?.startsWith(prefix+'/')||path?.startsWith(prefix+'?')||name==='snapshots'&&row.key===user+':'+book||name==='files'&&row.book===book;
      if(belongs)cursor.delete();
      else if(name==='reads'&&row.key===user+':/books'&&Array.isArray(row.data))cursor.update({...row,data:row.data.filter(item=>item.id!==book)});
     }
     cursor.continue();
    };
   }
  };
  if(lease){const check=reads.get(lease.key);check.onsuccess=()=>{if(!validOfflineLease(lease,check.result)){failure=loseOfflineLease(lease);tx.abort()}else run()}}else run();
  tx.oncomplete=resolve;tx.onerror=()=>reject(failure||tx.error);tx.onabort=()=>reject(failure||tx.error||Error('无法清理本机缓存'));
 });
 if(typeof announceOfflineQueue==='function')announceOfflineQueue();
}

async function showBookDeletion(){
 const book=state.book,user=state.user?.id,token=state.token;
 const previousForm=$('#modalForm'),navigation=state.renderRevision||0,epoch=state.bookEpoch||0;
 if(!book||book.role!=='owner')throw Error('仅账本所有者可以删除账本。');
 if(!state.workflowFeatures?.book_deletion)throw Error('当前服务尚未支持删除账本。');
 const sameSession=()=>state.user?.id===user&&state.token===token;
 const review=await bookDeletionRequest('/books/'+book.id+'/deletion-preview','GET',undefined,token);
 if(!sameSession()||state.book?.id!==book.id||navigation!==(state.renderRevision||0)||epoch!==(state.bookEpoch||0)||$('#modalForm')!==previousForm)return;
 let stage='review',busy=false,deleted=false,sent=false,cleanupDone=false;
 const requestID=crypto.randomUUID();
 dialog('删除账本',
  '<div class="book-delete-warning" role="note"><strong>永久删除，无法在应用内恢复</strong><p>这会删除整个账本，不是退出共同记账。所有成员都会失去访问权限。</p></div>'+
  '<div class="book-delete-summary"><span>'+esc(review.emoji)+'</span><div><h3>'+esc(review.name)+'</h3><p>'+review.members+' 位成员 · '+review.transactions+' 笔账目 · '+review.attachments+' 个附件</p></div></div>'+
  '<section id="bookDeleteReview"><p>账户、账目、投资持仓、净值、预算、计划和附件将全部删除，自动记账与该账本的提醒也会停止。</p><p>本设备上这本账本的离线缓存、待同步记录和待上传附件也会移除。</p><p class="book-delete-backup-note">已有的服务器备份和你下载的导出文件会保留；需要保留资料，请先取消并导出。</p></section>'+
  '<section id="bookDeleteVerify" hidden><p>请核对账本名称，完成以下两项验证后再提交。</p><label for="bookDeletePassword">当前登录密码</label><input id="bookDeletePassword" type="password" autocomplete="current-password" maxlength="72" disabled>'+
  '<label for="bookDeletePhrase">逐字输入下面的确认文字</label><p id="bookDeleteExpected" class="book-delete-phrase">'+esc(review.confirmation)+'</p><input id="bookDeletePhrase" type="text" autocomplete="off" spellcheck="false" aria-describedby="bookDeleteExpected" disabled></section>',()=>{});
 const modal=$('#modal'),form=$('#modalForm'),error=$('#modalError');modal.classList.add('book-deletion-dialog');
 const find=selector=>form.querySelector(selector),password=find('#bookDeletePassword'),phrase=find('#bookDeletePhrase');
 const valid=()=>sameSession()&&form.isConnected&&$('#modalForm')===form;
 form.querySelector('.modal-buttons').innerHTML='<button type="button" id="bookDeleteCancel">取消</button><button type="button" id="bookDeleteBack" hidden>返回核对</button><button type="submit" id="bookDeleteSubmit">继续：验证身份</button>';
 const submit=find('#bookDeleteSubmit'),back=find('#bookDeleteBack'),cancel=find('#bookDeleteCancel');
 const draw=()=>{
  const verify=stage==='verify';find('#bookDeleteReview').hidden=verify;find('#bookDeleteVerify').hidden=!verify||deleted;
  password.disabled=phrase.disabled=!verify||busy||deleted;
  back.hidden=!verify||sent||deleted;back.disabled=busy;cancel.disabled=busy||deleted;
  submit.classList.toggle('book-delete-submit',verify&&!deleted);
  submit.disabled=busy||verify&&!deleted&&(!password.value||phrase.value!==review.confirmation);
  submit.textContent=busy?'正在处理…':deleted?'完成清理并返回':verify?'永久删除账本':'继续：验证身份';
 };
 password.oninput=phrase.oninput=draw;
 back.onclick=()=>{if(busy||sent||deleted)return;stage='review';password.value='';phrase.value='';error.textContent='';draw();submit.focus()};
 cancel.onclick=()=>{if(!busy){password.value='';phrase.value='';requestModalClose()}};
 state.recordCloseGuard=()=>!busy&&!deleted;
 modal.addEventListener('close',()=>{password.value='';phrase.value='';},{once:true});
 form.onsubmit=async event=>{
  event.preventDefault();if(busy||!valid())return;error.textContent='';
  if(stage==='review'){stage='verify';draw();password.focus();return}
  if(!deleted&&(!password.value||phrase.value!==review.confirmation)){error.textContent='请填写登录密码，并逐字输入指定确认文字。';return}
  if(!deleted&&state.book?.id!==book.id){error.textContent='当前账本已切换，请重新打开删除页面。';return}
  busy=true;state.recordBusy=true;draw();
  try{
   await withOfflineQueueLock(user,async()=>{
    if(!valid())return;
    if(!deleted){
     sent=true;
     const result=await bookDeletionRequest('/books/'+book.id,'DELETE',{current_password:password.value,confirmation:phrase.value,revision:review.revision,request_id:requestID},token);
     if(result.deleted!==true||result.id!==book.id)throw Error('服务器未确认删除结果，请沿用本次请求重试。');
     deleted=true;
    }
    if(!cleanupDone){await clearDeletedBookCache(user,book.id);cleanupDone=true}
   });
   if(!valid()||!deleted)return;
   state.books=(state.books||[]).filter(item=>item.id!==book.id);state.book=null;state.refs={};state.rows=[];state.dashboard=null;state.workflowFeatures={};state.module='overview';
   await loadBooks();
   if(!valid())return;
   state.recordCloseGuard=null;modal.close();notice('账本已永久删除。');
  }catch(e){
   if(!valid())return;
   if(deleted){state.book=null;state.refs={};state.rows=[];state.dashboard=null;error.textContent='服务器上的账本已删除，本机清理或页面刷新未完成。请点击下方按钮重试，不会再次删除。'}
   else error.textContent=e.status===409?'账本或成员已变化，请取消后重新打开，核对最新内容。':!e.status||e.status>=500?'删除结果尚未确认。请重新输入密码，沿用本次请求核对。':e.message;
  }finally{
   password.value='';busy=false;state.recordBusy=false;if(valid())draw();
  }
 };
 draw();submit.focus();
}
