'use strict';
// Leases live in the existing reads store, so upgrading an open offline database is unnecessary.
const offlineLeasePrefix='\u0000richme-offline-lease:',offlineLeaseDuration=15000,offlineLeaseRenewal=5000;
const offlineQueueLeases=new Map(),offlineLeaseTasks=new Map();
class OfflineLeaseLostError extends Error{constructor(){super('此页面的同步已交由其他页面处理，草稿已保留，请刷新同步记录后重试。');this.name='OfflineLeaseLostError'}}
function loseOfflineLease(lease){lease.lost=true;for(const controller of lease.controllers)controller.abort();return new OfflineLeaseLostError()}
function validOfflineLease(lease,row){return !lease.lost&&row?.owner===lease.owner&&Number(row.expires)>Date.now()}
async function offlineLeaseChange(lease,mode){const db=await richmeDB();return new Promise((resolve,reject)=>{const tx=db.transaction('reads','readwrite'),store=tx.objectStore('reads'),request=store.get(lease.key);let result=false;request.onsuccess=()=>{const row=request.result,at=Date.now();if(mode==='acquire'){if(row&&Number(row.expires)>at)return;store.put({key:lease.key,user:lease.user,owner:lease.owner,expires:at+offlineLeaseDuration});result=true}else if(mode==='release'){if(row?.owner===lease.owner)store.delete(lease.key);result=true}else if(validOfflineLease(lease,row)){result=true;if(mode==='renew')store.put({...row,expires:at+offlineLeaseDuration})}};tx.oncomplete=()=>resolve(result);tx.onerror=()=>reject(tx.error);tx.onabort=()=>reject(tx.error||Error('无法保存设备同步状态'))})}
async function verifyOfflineLease(lease){if(lease.lost||!await offlineLeaseChange(lease,'check'))throw loseOfflineLease(lease)}
function offlineRecordLease(store,action,value){if(!['put','delete'].includes(action))return;const key=typeof value==='string'?value:value?.key,user=typeof value==='object'?value?.user:String(key||'').split(':')[0];if(!user||String(key).startsWith(offlineLeasePrefix))return;if(!['pending','files'].includes(store)&&!(store==='reads'&&[user+':offline-ids',user+':offline-revisions','\u0000richme-offline-snapshot:'+user].includes(key)))return;return offlineQueueLeases.get(user)}
function offlineRequestLease(options){if(!options?.method||options.method==='GET')return;const token=options.headers?.Authorization;return [...offlineQueueLeases.values()].find(lease=>token==='Bearer '+lease.token)}
async function withOfflineQueueLease(user,action,available=false){
 if(!user)throw Error('请先登录再同步本机改动');
 const previous=offlineLeaseTasks.get(user);if(previous&&available)return;
 let finish;const task=new Promise(resolve=>finish=resolve);offlineLeaseTasks.set(user,task);
 if(previous)await previous;
 const lease={user,key:offlineLeasePrefix+user,owner:crypto.randomUUID(),token:state.token,lost:false,controllers:new Set()};let acquired=false,timer;
 try{
  const deadline=Date.now()+60000;
  do{acquired=await offlineLeaseChange(lease,'acquire');if(acquired)break;if(available)return;if(Date.now()>=deadline)throw Error('其他页面正在同步，请稍后重试；当前草稿仍保留。');await new Promise(resolve=>setTimeout(resolve,200))}while(true);
  offlineQueueLeases.set(user,lease);
  timer=setInterval(()=>offlineLeaseChange(lease,'renew').then(ok=>{if(!ok)loseOfflineLease(lease)}).catch(()=>loseOfflineLease(lease)),offlineLeaseRenewal);
  return await action();
 }finally{
  if(timer)clearInterval(timer);
  if(acquired){offlineQueueLeases.delete(user);await offlineLeaseChange(lease,'release').catch(()=>{})}
  if(offlineLeaseTasks.get(user)===task)offlineLeaseTasks.delete(user);finish();
 }
}
