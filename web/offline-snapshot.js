'use strict';

const offlineSnapshotExtras=[['/memo-presets','常用备注'],['/holdings','基金持仓'],['/portfolio','投资组合'],['/templates','记账模板'],['/template-runs','模板执行记录'],['/contracts','借贷合同'],['/schedules','周期计划'],['/product/settings','账本设置'],['/notifications','到期提醒'],['/deposits','定期存款'],['/status-definitions','交易状态资料'],['/transaction-statuses','对账状态'],['/budget-preference','预算偏好']];
function offlineSnapshotContext(){
 const book=bookReadContext(),user=offlineUser(),token=state.token;
 return {...book,user,token,book:state.book?.id,start:state.start,end:state.end,current:()=>book.current()&&offlineUser()===user};
}
function offlineSnapshotProgress(job,phase,text){
 job.phase=phase;job.text=text;
 if(state.offlineDownload!==job||!job.context.current())return;
 const status=$('#syncDownloadProgress'),cancel=$('#cancelOfflineDownload');if(status)status.textContent=text;
 if(cancel){cancel.hidden=!state.downloadingOffline;cancel.disabled=false}
}
function cancelOfflineBookDownload(){const job=state.offlineDownload;if(job&&state.downloadingOffline){job.cancelled=true;job.controller.abort()}}
async function invalidateSnapshotDownloads(user){return invalidateOfflineReads(user)}
async function offlineSnapshotRequest(context,path,controller=new AbortController()){
 if(!context.current())throw new SupersededReadError();
 let timedOut=false;const timer=setTimeout(()=>{timedOut=true;controller.abort()},30000);
 try{
  const response=await fetch('/api'+context.root+path,{headers:{Authorization:'Bearer '+context.token},signal:controller.signal}),data=await response.json();
  if(!context.current())throw new SupersededReadError();if(!response.ok)throw Object.assign(Error(data.error||'下载账本失败'),{status:response.status});return data;
 }catch(error){if(timedOut)throw Error('下载超时，上一份离线账本仍保留，请恢复网络后重试。');if(error.name==='TypeError'&&!controller.signal.aborted)throw Error('网络连接中断，上一份离线账本仍保留，请恢复网络后重试。');throw error}finally{clearTimeout(timer)}
}
function validateOfflineSnapshot(data){
 if(!data||!Number.isSafeInteger(data.cursor)||data.cursor<0||!data.objects||typeof data.objects!=='object'||Array.isArray(data.objects)||!data.operations||typeof data.operations!=='object'||Array.isArray(data.operations)||!Number.isSafeInteger(data.total_rows)||data.total_rows<0)throw Error('离线账本返回不完整，上一份数据仍保留。');
 let total=0;for(const table of Object.values(data.objects)){if(!table||!Array.isArray(table.rows)||!Array.isArray(table.columns)||table.total!==table.rows.length)throw Error('离线账本有不完整的数据表，上一份数据仍保留。');total+=table.rows.length}
 if(total!==data.total_rows||['Account','Trans','Subject','Currency'].some(name=>!data.objects[name]))throw Error('离线账本缺少必要资料，上一份数据仍保留。');
}
async function publishOfflineSnapshot(job,data,at,resetCursor){
 const db=await richmeDB(),context=job.context,key=context.user+':'+context.book;
 return new Promise((resolve,reject)=>{
  const tx=db.transaction(['reads','snapshots'],'readwrite'),fence=tx.objectStore('reads').get(offlineCacheGenerationPrefix+context.user);let result={saved:false,reason:'superseded'},failure;
  fence.onsuccess=()=>{
   if(!context.current()||job.cancelled){result.reason='context';return}
   if((fence.result?.generation||'')!==job.generation){result.reason='cleared';return}
   const snapshots=tx.objectStore('snapshots'),previous=snapshots.get(key);
   previous.onsuccess=()=>{
    if(!context.current()||job.cancelled){result.reason='context';return}
    if(previous.result?.data?.cursor>data.cursor&&previous.result.data.cursor!==resetCursor)return;
    snapshots.put({key,user:context.user,data,at,cached_at:Date.now()});result={saved:true};
   };
  };
  tx.oncomplete=()=>resolve(result);tx.onerror=()=>reject(failure||tx.error||Error('无法保存离线账本，上一份数据仍保留。'));tx.onabort=()=>reject(failure||tx.error||Error('无法保存离线账本，上一份数据仍保留。'));
 });
}
async function downloadOfflineBook(){
 if(state.downloadingOffline||!state.book||!state.token)return;
 const context=offlineSnapshotContext(),job={context,controller:new AbortController(),cancelled:false,phase:'starting',text:''};state.downloadingOffline=true;state.offlineDownload=job;
 const read=path=>offlineSnapshotRequest(context,path,job.controller);
 try{
  offlineSnapshotProgress(job,'starting','正在核对待同步内容…');
  job.generation=(await localRecords('reads','get',offlineCacheGenerationPrefix+context.user))?.generation||'';
  await syncPending();if(!context.current())return;
  const previous=await localRecords('snapshots','get',context.user+':'+context.book);let resetCursor;
  for(let attempt=1;attempt<=3;attempt++){
   const at=Date.now();offlineSnapshotProgress(job,'reading','正在下载账本资料（'+attempt+'/3）…');
   const data=await read('/sync/snapshot');validateOfflineSnapshot(data);
   if(previous?.data?.cursor>data.cursor){
    try{await read('/sync/changes?cursor='+previous.data.cursor);throw Error('服务器版本暂时落后于本机快照，请稍后重试。')}
    catch(error){if(error.status===400&&/游标.*失效/.test(error.message))resetCursor=previous.data.cursor;else throw error}
   }
   data.extras={};data.download_warnings=[];
   offlineSnapshotProgress(job,'reports','正在下载概览报表…');data.dashboard=await read('/dashboard?start='+context.start+'&end='+context.end);
   const extras=[...offlineSnapshotExtras,['/category-budgets?at='+context.start+'&hidden=1','分类预算'],['/budget-rules?at='+context.start,'预算规则']];
   for(let index=0;index<extras.length;index++){
    const [path,name]=extras[index];offlineSnapshotProgress(job,'extras','正在下载'+name+'（'+(index+1)+'/'+extras.length+'）…');
    try{data.extras[path]=await read(path)}catch(error){if(!context.current()||job.controller.signal.aborted||error.status===401||error.status===403)throw error;data.download_warnings.push(name)}
   }
   for(const contract of data.extras['/contracts']||[])data.extras['/contracts/'+contract.id+'/replans']=await read('/contracts/'+encodeURIComponent(contract.id)+'/replans');
   for(const template of data.extras['/templates']?.templates||[]){data.extras['/templates/'+template.id]=template;data.extras['/templates/'+template.id+'/runs']=await read('/templates/'+encodeURIComponent(template.id)+'/runs')}
   offlineSnapshotProgress(job,'checking','正在核对下载期间的账本版本…');const head=await read('/sync/changes?cursor='+data.cursor);
   if(!Number.isSafeInteger(head.head)||head.head<data.cursor||!Array.isArray(head.changes))throw Error('账本版本核对失败，上一份离线数据仍保留。');
   if(head.head!==data.cursor||head.changes.length){if(attempt<3){offlineSnapshotProgress(job,'retrying','下载期间账本发生变化，正在重新读取…');continue}throw Error('账本持续有新改动，本次下载未替换旧数据，请稍后重试。')}
   const published=await publishOfflineSnapshot(job,data,at,resetCursor);if(!context.current())return;if(job.cancelled)throw Error('已取消下载');
   if(!published.saved){const message=published.reason==='cleared'?'本机缓存已清理，本次下载没有重新写入。':'已有更新的离线账本，本次较早的下载结果未覆盖它。';offlineSnapshotProgress(job,'superseded',message);notice(message);return}
   const missing=Object.keys(data.failures||{}).length,warnings=data.download_warnings.length;
   const message='账本已下载：'+data.total_rows+' 行'+(missing||warnings?'；'+[missing?missing+' 个查询视图':null,warnings?warnings+' 项附加查询':null].filter(Boolean).join('、')+'仍需联网查看。':'，可离线查询和记账。');
   offlineSnapshotProgress(job,'complete',message);notice(message);await updateSyncBadge();return data;
  }
 }catch(error){
  if(!context.current())return;
  if(job.cancelled){const message='已取消下载，上一份离线账本仍保留。';offlineSnapshotProgress(job,'cancelled',message);notice(message);return}
  offlineSnapshotProgress(job,'failed',error.message);throw error;
 }finally{if(state.offlineDownload===job){state.downloadingOffline=false;const cancel=$('#cancelOfflineDownload');if(cancel)cancel.hidden=true}}
}
async function pullBookChanges(){
 if(!state.book||!state.token||!navigator.onLine)return;
 const context=offlineSnapshotContext(),snapshot=await localRecords('snapshots','get',context.user+':'+context.book);if(!snapshot||!context.current())return;
 let result;try{result=await offlineSnapshotRequest(context,'/sync/changes?cursor='+snapshot.data.cursor)}catch(error){if(!context.current())return;if(error.status===400&&/游标.*失效/.test(error.message))return downloadOfflineBook();throw error}
 if(!context.current())return;if(!Number.isSafeInteger(result.head)||!Array.isArray(result.changes))throw Error('同步版本信息无效，请稍后重试。');if(result.changes.length||result.head>snapshot.data.cursor)return downloadOfflineBook();
}
