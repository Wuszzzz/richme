'use strict';

function syncEntryStatus(item){const row=item.entry;return row.status===409?'conflict':row.error||row.status?'error':row.attempted||row.sending?'checking':'queued'}
const syncStatusNames={queued:'待同步',checking:'待确认结果',conflict:'版本冲突',error:'需要处理'};
function syncEntryBook(item){return (item.entry.path||'').match(/^\/books\/([^/]+)\/native/)?.[1]||''}
function syncEntryTitle(item){return item.type==='file'?'待上传附件 · '+(item.entry.file?.name||'附件'):offlinePendingTitle(item.entry)}
function syncFilteredItems(items,view){
 const query=String(view.search||'').normalize('NFKC').toLowerCase().trim();
 return items.filter(item=>(!view.book||syncEntryBook(item)===view.book)&&(!view.status||syncEntryStatus(item)===view.status)&&(!query||[syncEntryTitle(item),offlinePendingBook(item.entry),item.entry.body?.remark,item.entry.body?.date,item.entry.body?.amount,item.entry.file?.name].join(' ').normalize('NFKC').toLowerCase().includes(query))).sort((a,b)=>(a.entry.created||0)-(b.entry.created||0)||a.entry.key.localeCompare(b.entry.key));
}
function syncPageItems(items,view){view.offset=Math.min(Math.max(0,view.offset||0),Math.max(0,Math.ceil(items.length/20)-1)*20);return items.slice(view.offset,view.offset+20)}
function syncOpeningContext(){
 const context=bookReadContext(),form=$('#modalForm'),open=$('#modal').open,serial=state.syncOpening=(state.syncOpening||0)+1;
 return {...context,current:()=>context.current()&&serial===state.syncOpening&&form===$('#modalForm')&&open===$('#modal').open};
}
async function syncPendingReferences(row){
 const user=offlineUser(),book=row.path.match(/^\/books\/([^/]+)\/native/)?.[1],root='/books/'+book+'/native';
 const snapshot=await localRecords('snapshots','get',user+':'+book),refs={},currentBook=state.book?.id===book;
 const catalog=row.path.match(/\/catalog\/([^/]+)/)?.[1],tables=new Set(['Account','Subject','Fund','Bond','MetalProduct','Crypto','DebentureProduct','BankProduct','ProductFutures','Sku','Person','AAEvent','CreditCardInstallment','Tag','Currency','AccountType','AccountGroup','TagGroup',...(catalog?[catalog]:[])]);
 for(const table of tables){
  const complete=await localRecords('reads','get',user+':'+root+'/rows/'+table+'?complete=1');
  const rows=currentBook&&state.refs?.[table]?state.refs[table]:complete&&(!snapshot||complete.at>=snapshot.at)?complete.data?.rows:snapshot?.data?.objects?.[table]?.rows;
  const key=syncCatalogKey(table),source={rows:structuredClone(rows||[]),total:(rows||[]).length,columns:[{name:key,pk:1}]};
  refs[table]=(await mergeOfflineCatalog(root+'/rows/'+table,source)).rows;
  for(const previous of source.rows)if(!refs[table].some(r=>r[key]===previous[key]))refs[table].push(previous);
 }
 if(!catalog&&row.method==='DELETE'){const cached=await localRecords('reads','get',user+':'+row.path),id=offlinePathID(row.path.split('/').pop());refs._operation=cached&&(!snapshot||cached.at>=snapshot.at)?cached.data:snapshot?.data?.operations?.[id]}
 return refs;
}
function syncCatalogKey(table){return state.objects?.find(o=>o.name===table)?.columns?.find(c=>c.pk===1)?.name||({Currency:'EnAbbr',OpenFund:'AccountID',BankFinanc:'AccountID',MoneyFund:'AccountID'})[table]||table+'ID'}
function syncPendingDetailHTML(row,refs={}){
 const table=row.path.match(/\/catalog\/([^/]+)/)?.[1],removing=row.method==='DELETE';let values=[];
 if(table){
  const keyField=syncCatalogKey(table),id=offlinePathID(row.path.split('/').pop()),fields=row.body.fields||(removing?(refs[table]||[]).find(r=>String(r[keyField])===id):{})||{};
  values=Object.entries(fields).filter(([key])=>!key.startsWith('_')&&!['CloudSign','ModifyDate','CreateDate','isDeleted',table+'ID'].includes(key)).map(([key,value])=>{
   const target=({Bank:'Person',Owner:'Person',Currency:'Currency',AccountTypeID:'AccountType',AccountGroupID:'AccountGroup',TagGroupID:'TagGroup'})[key]||([...Object.keys(refs)].find(name=>name+'ID'===key));
   let text=offlineConflictValue(key,value);if(target&&value){const pk=target==='Currency'?'EnAbbr':target+'ID',related=(refs[target]||[]).find(r=>String(r[pk])===String(value));if(related)text=related[target+'Name']||related.AccountName||text}
   return [offlineConflictFieldLabel(key),text];
  });
 }else{const op=removing?refs._operation||row.body:row.body;values=Object.entries(offlineTransactionLabels).filter(([key])=>Object.hasOwn(op,key)&&op[key]!=null&&op[key]!==''&&(!Array.isArray(op[key])||op[key].length)).map(([key,name])=>[name,offlineTransactionConflictValue(key,op[key],op,refs)])}
 const note=removing?'此项请求删除原记录；放弃本机请求会保留服务器当前内容。':row.attempted||row.sending?'这项操作已经发出，保存结果仍待确认。重试会沿用原始内容；服务器确认成功后才从本机队列移除。':'内容已保存在本机，尚待服务器确认。';
 return '<p class="note">'+note+'</p>'+(removing?'<p class="file-info">下列内容来自本机已下载的资料。实际删除时，服务器仍会核对版本。</p>':'')+'<dl class="sync-pending-fields">'+values.map(([name,value])=>'<div><dt>'+esc(name)+'</dt><dd>'+esc(value)+'</dd></div>').join('')+'</dl>';
}
async function showSyncPendingDetail(key){
 const opening=syncOpeningContext(),user=offlineUser(),row=await localRecords('pending','get',key);if(!opening.current())return;if(!row||row.user!==user)return notice('这项操作已在其他页面处理，请刷新同步记录。');
 const refs=await syncPendingReferences(row),latest=await localRecords('pending','get',key);if(!opening.current())return;
 if(!latest||latest.user!==user||offlineRequestFingerprint(latest.path,latest.method,latest.body)!==offlineRequestFingerprint(row.path,row.method,row.body))return notice('待同步内容已在其他页面变化，请刷新同步记录。');
 dialog('本机待同步内容','<p class="file-info">所属账本：'+esc(offlinePendingBook(row))+' · '+esc(offlinePendingTitle(row))+'</p>'+syncPendingDetailHTML(row,refs),async()=>{});$('#modal').classList.add('compact-dialog');lifeCloseOnly();
 const context=bookReadContext(),back=document.createElement('button');back.type='button';back.textContent='返回同步记录';back.onclick=()=>{if(context.current())showSyncQueue().catch(notice)};$('.modal-buttons').prepend(back);
}
function offlineBundleDependencies(row,ids){
 if(ids.has(offlineLocalTarget(row.path)))return true;
 const visit=(value,key='')=>{
  if(typeof value==='string')return ids.has(value)&&(/(?:_id|ID)$/.test(key)||['people','tags','Tags','Owner','Bank','Currency'].includes(key));
  if(Array.isArray(value))return value.some(v=>visit(v,key));
  return value&&typeof value==='object'&&Object.entries(value).some(([field,v])=>visit(v,field));
 };
 return visit(row.body);
}
function offlineDiscardBundle(key,rows,files){
 const chosen=new Set([key]),root=rows.find(row=>row.key===key),ids=new Set(root?.local_id?[root.local_id]:[]);let changed=true;
 while(changed){changed=false;for(const row of rows){if(chosen.has(row.key)){if(row.local_id)ids.add(row.local_id);continue}if(offlineBundleDependencies(row,ids)){chosen.add(row.key);if(row.local_id)ids.add(row.local_id);changed=true}}}
 const operations=rows.filter(row=>chosen.has(row.key)),attachments=files.filter(file=>ids.has(file.trans_id));
 return {operations,files:attachments,signature:JSON.stringify({operations,files:attachments.map(file=>({...file,file:{name:file.file?.name,size:file.file?.size,lastModified:file.file?.lastModified}}))})};
}
async function discardOfflineBundleLocked(bundle,user){
 const db=await richmeDB(),lease=offlineQueueLeases.get(user);if(!lease)throw Error('设备同步锁已失效，请重新核对。');
 return new Promise((resolve,reject)=>{
  const tx=db.transaction(['reads','pending','files'],'readwrite'),request=tx.objectStore('reads').get(lease.key);let failure;
  request.onsuccess=()=>{if(!validOfflineLease(lease,request.result)){failure=loseOfflineLease(lease);tx.abort();return}for(const row of bundle.operations)tx.objectStore('pending').delete(row.key);for(const file of bundle.files)tx.objectStore('files').delete(file.key)};
  tx.oncomplete=()=>resolve();tx.onerror=()=>reject(failure||tx.error||Error('无法移除本机内容，原内容已保留。'));tx.onabort=()=>reject(failure||tx.error||Error('无法移除本机内容，原内容已保留。'));
 });
}
async function discardSyncPending(key){
 const user=offlineUser(),token=state.token,[rows,files]=await Promise.all([pendingRecords(user),pendingFiles(user)]);if(!rows.some(row=>row.key===key)||offlineUser()!==user||state.token!==token)return;
 const bundle=offlineDiscardBundle(key,rows,files),dependents=bundle.operations.length-1;
 if(!confirm('放弃这项本机操作'+(dependents||bundle.files.length?'及关联的 '+dependents+' 项操作、'+bundle.files.length+' 个待上传附件':'')+'？服务器已经保存的内容会保留。'))return;
 await withOfflineQueueLock(user,async()=>{
  if(offlineUser()!==user||state.token!==token)throw Error('登录用户已切换，请重新核对');
  const current=offlineDiscardBundle(key,await pendingRecords(user),await pendingFiles(user));if(current.signature!==bundle.signature)throw Error('待同步内容已在其他页面变化，请刷新后重新核对。');
  await discardOfflineBundleLocked(current,user);
 });
 await updateSyncBadge();announceOfflineQueue();return true;
}
async function showSyncQueue(){
 if(state.initializing||state.bookLoading)return notice('账本正在加载，请稍后打开同步记录。');
 const opening=syncOpeningContext(),user=offlineUser(),[rows,files]=await Promise.all([pendingRecords(user),pendingFiles(user)]);if(!opening.current())return;
 if(state.syncQueueView?.user!==user)state.syncQueueView={user,search:'',book:'',status:'',offset:0};const view=state.syncQueueView,items=[...rows.map(entry=>({type:'operation',entry})),...files.map(entry=>({type:'file',entry}))],books=[...new Set([...items.map(syncEntryBook),view.book])].filter(Boolean);
 dialog('设备同步','<div class="sync-workspace-actions"><button type="button" id="downloadOfflineBook">下载完整离线账本</button><button type="button" id="refreshBookChanges">拉取最新改动</button></div><p class="note">这里保存本机等待确认的操作与附件。需要核对时可查看原始内容；版本冲突须确认后再提交。</p><button type="button" id="cancelOfflineDownload" hidden>取消下载</button><p id="syncDownloadProgress" class="file-info" role="status"></p><div class="sync-workspace-filters"><input type="search" id="syncSearch" aria-label="搜索待同步内容" placeholder="搜索业务、金额、备注或附件" value="'+esc(view.search)+'"><select id="syncBook" aria-label="筛选同步账本">'+opt('','全部账本',!view.book)+books.map(id=>opt(id,offlinePendingBook({path:'/books/'+id+'/native/'}),view.book===id)).join('')+'</select><select id="syncStatus" aria-label="筛选同步状态">'+opt('','全部状态',!view.status)+Object.entries(syncStatusNames).map(([key,name])=>opt(key,name,view.status===key)).join('')+'</select></div><p id="syncWorkspaceSummary" class="file-info" role="status"></p><div id="pendingList" class="sync-workspace-list"></div><div id="syncPager" class="pager"></div>',async()=>{});
 $('#modal').classList.add('sync-workspace-dialog');const context=bookReadContext(),form=$('#modalForm'),modal=$('#modal'),valid=()=>context.current()&&form.isConnected&&modal.open;let busy=false;
 if(state.offlineDownload?.context.user===user&&state.offlineDownload.context.book===state.book?.id)$('#syncDownloadProgress').textContent=state.offlineDownload.text;
 form.querySelector('.modal-buttons').innerHTML='<button type="button" id="syncClose">关闭</button><button type="button" id="syncNow" class="primary">立即同步</button>';form.onsubmit=e=>e.preventDefault();state.recordCloseGuard=async()=>!busy;$('#syncClose').onclick=()=>requestModalClose();
 for(const id of ['downloadOfflineBook','refreshBookChanges'])$('#'+id).dataset.unavailable=String(Number(!state.book));
 const controls=()=>{if(valid()){for(const el of form.querySelectorAll('input,select,button'))el.disabled=busy||el.dataset.unavailable==='1';$('#modalClose').disabled=busy}};
 async function action(fn){if(busy||!valid())return;busy=true;state.recordBusy=true;$('#modalError').textContent='';controls();try{await fn();if(valid()){busy=false;state.recordBusy=false;$('#modalClose').disabled=false;await showSyncQueue()}}catch(error){if(valid())$('#modalError').textContent=error.message}finally{busy=false;if(form.isConnected){state.recordBusy=false;controls()}}}
 function draw(){
  if(!valid())return;const filtered=syncFilteredItems(items,view),page=syncPageItems(filtered,view);
  $('#syncWorkspaceSummary').textContent=rows.length+' 项操作 · '+files.length+' 个附件 · 筛选 '+filtered.length+' 项';
  $('#pendingList').innerHTML=page.map(item=>{const row=item.entry,status=syncEntryStatus(item),op=row.body||{},summary=[offlinePendingBook(row),op.date,op.amount?'金额 '+op.amount:op.quantity?'份额 / 数量 '+op.quantity:'',op.remark].filter(Boolean).join(' · ');return '<article><div class="sync-entry-heading"><b>'+esc(syncEntryTitle(item))+'</b><span class="life-pill">'+syncStatusNames[status]+'</span></div><small>'+esc(summary)+'</small>'+(row.error?'<p>'+esc(row.error)+'</p>':'')+'<div class="sync-entry-actions">'+(item.type==='operation'?'<button type="button" data-pending-detail="'+esc(row.key)+'">查看内容</button>'+(row.status===409?'<button type="button" data-resolve-pending="'+esc(row.key)+'">核对冲突</button>':'')+'<button type="button" class="danger" data-discard-pending="'+esc(row.key)+'">放弃本机操作</button>':'<button type="button" class="danger" data-discard-file="'+esc(row.key)+'">移除待上传附件</button>')+'</div></article>'}).join('')||'<div class="empty">'+(items.length?'没有匹配的待同步内容':'全部改动已同步')+'</div>';
  $('#syncPager').innerHTML='<span>'+(filtered.length?view.offset+1:0)+'–'+Math.min(view.offset+20,filtered.length)+' / '+filtered.length+'</span><button type="button" data-sync-page="-20" data-unavailable="'+Number(!view.offset)+'">上一页</button><button type="button" data-sync-page="20" data-unavailable="'+Number(view.offset+20>=filtered.length)+'">下一页</button>';
  form.querySelectorAll('[data-sync-page]').forEach(button=>button.onclick=()=>{view.offset+=Number(button.dataset.syncPage);draw()});
  form.querySelectorAll('[data-pending-detail]').forEach(button=>button.onclick=()=>{if(valid()&&!busy)showSyncPendingDetail(button.dataset.pendingDetail).catch(notice)});
  form.querySelectorAll('[data-resolve-pending]').forEach(button=>button.onclick=()=>{if(valid()&&!busy)resolvePendingConflict(button.dataset.resolvePending).catch(notice)});
  form.querySelectorAll('[data-discard-pending]').forEach(button=>button.onclick=()=>action(()=>discardSyncPending(button.dataset.discardPending)));
  form.querySelectorAll('[data-discard-file]').forEach(button=>button.onclick=()=>action(async()=>{const key=button.dataset.discardFile,row=await localRecords('files','get',key);if(!row||row.user!==user)return;if(!confirm('移除这份待上传附件？服务器已保存的附件会保留。'))return;await withOfflineQueueLock(user,async()=>{if(offlineUser()!==user||!context.current())return;await localRecords('files','delete',key)});await updateSyncBadge();announceOfflineQueue()}));
  controls();
 }
 for(const [id,key,event]of [['syncSearch','search','oninput'],['syncBook','book','onchange'],['syncStatus','status','onchange']])$('#'+id)[event]=e=>{view[key]=e.target.value;view.offset=0;draw()};
 $('#syncNow').onclick=()=>action(async()=>{if(!navigator.onLine)throw Error('当前设备离线，内容已保留；恢复网络后可继续同步。');await syncPending();if(!valid()||!state.book)return;await preload();if(valid())await render()});
 $('#cancelOfflineDownload').onclick=()=>cancelOfflineBookDownload();$('#downloadOfflineBook').onclick=()=>action(downloadOfflineBook);$('#refreshBookChanges').onclick=()=>action(pullBookChanges);draw();
}
