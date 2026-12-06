'use strict';

const offlineCacheGenerationPrefix='\u0000richme-offline-snapshot:';
const offlineFallbackValues=new WeakSet();
function markOfflineFallback(value){if(value&&typeof value==='object')offlineFallbackValues.add(value);return value}
function isOfflineReadFallback(value){return !!value&&typeof value==='object'&&offlineFallbackValues.has(value)}
function offlineDetailPath(path){return /^\/books\/[^/]+\/native\/(?:transactions\/[^/?]+|catalog\/[A-Za-z0-9_]+\/[^/?]+)$/.test(path)}
function offlineMissingRecord(){return Object.assign(Error('这条记录在最近的已确认资料中不存在，请联网刷新后重试。'),{status:404})}
function offlineCachedValue(path,record){if(record.error_status===404)throw offlineMissingRecord();return applyOfflineOperation(path,structuredClone(record.data))}
async function beginOfflineRead(){
 const user=offlineUser(),token=state.token,context={user,token,at:Date.now(),cache:false,current:()=>offlineUser()===user&&state.token===token};
 if(!user)return context;
 try{
  const db=await richmeDB();
  await new Promise((resolve,reject)=>{
   const tx=db.transaction('reads','readwrite'),store=tx.objectStore('reads'),key=offlineCacheGenerationPrefix+user,request=store.get(key);
   request.onsuccess=()=>{
    if(!context.current())return;
    const previous=request.result,sequence=Number(previous?.sequence||0)+1;
    if(!Number.isSafeInteger(sequence))return;
    Object.assign(context,{cache:true,generation:previous?.generation||'',sequence});
    store.put({key,user,generation:context.generation,sequence});
   };
   tx.oncomplete=resolve;tx.onerror=()=>reject(tx.error);tx.onabort=()=>reject(tx.error);
  });
 }catch{context.cache=false}
 return context;
}
async function offlineReadCurrent(context){
 if(!context?.current())return false;
 if(!context.cache)return true;
 try{const row=await localRecords('reads','get',offlineCacheGenerationPrefix+context.user);return context.current()&&(row?.generation||'')===context.generation}catch{return context.current()}
}
async function requireOfflineRead(context){
 if(!context.current())throw new SupersededReadError();
 if(!await offlineReadCurrent(context)){
  if(!context.current())throw new SupersededReadError();
  throw Object.assign(Error('本机缓存已更新，请重新读取账本。'),{name:'OfflineCacheChangedError'});
 }
}
async function saveOfflineRead(context,path,data,errorStatus=0){
 if(!context?.cache||!context.current())return false;
 const db=await richmeDB();
 return new Promise((resolve,reject)=>{
  const tx=db.transaction('reads','readwrite'),store=tx.objectStore('reads'),key=context.user+':'+path,fence=store.get(offlineCacheGenerationPrefix+context.user);let saved=false;
  fence.onsuccess=()=>{
   if(!context.current()||(fence.result?.generation||'')!==context.generation)return;
   const previous=store.get(key);
   previous.onsuccess=()=>{
    if(!context.current())return;
    const row=previous.result;
    if(row?.read_generation===context.generation&&row.read_sequence>context.sequence||!row?.read_sequence&&row?.at>context.at)return;
    store.put({key,user:context.user,data,at:context.at,cached_at:Date.now(),read_generation:context.generation,read_sequence:context.sequence,...(errorStatus?{error_status:errorStatus}:{})});saved=true;
   };
  };
  tx.oncomplete=()=>resolve(saved);tx.onerror=()=>reject(tx.error);tx.onabort=()=>reject(tx.error);
 });
}
async function invalidateOfflineReads(user){
 if(typeof cancelOfflineBookDownload==='function'&&state.offlineDownload?.context.user===user)cancelOfflineBookDownload();
 await localRecords('reads','put',{key:offlineCacheGenerationPrefix+user,user,generation:crypto.randomUUID(),sequence:0});
}
async function clearOfflineReadStore(user){
 if(typeof cancelOfflineBookDownload==='function'&&state.offlineDownload?.context.user===user)cancelOfflineBookDownload();
 const db=await richmeDB(),key=offlineCacheGenerationPrefix+user,lease=typeof offlineRecordLease==='function'?offlineRecordLease('reads','put',{key,user}):null;
 return new Promise((resolve,reject)=>{
  const tx=db.transaction(['reads','snapshots','pending','files'],'readwrite'),reads=tx.objectStore('reads');let failure;
  const run=()=>{
   let remaining=2,keepIdentity=false;
   const loaded=()=>{if(--remaining)return;
    reads.put({key,user,generation:crypto.randomUUID(),sequence:0});
    for(const name of ['reads','snapshots']){
     const request=tx.objectStore(name).openCursor();request.onsuccess=()=>{const cursor=request.result;if(!cursor)return;const row=cursor.value;
      if(row.user===user&&!String(row.key).startsWith('\u0000richme-offline-lease:')&&!String(row.key).startsWith(offlineCacheGenerationPrefix)&&!(keepIdentity&&name==='reads'&&[user+':offline-ids',user+':offline-revisions'].includes(row.key)))cursor.delete();
      cursor.continue();
     };
    }
   };
   for(const name of ['pending','files']){const request=tx.objectStore(name).openCursor();request.onsuccess=()=>{const cursor=request.result;if(!cursor){loaded();return}if(cursor.value.user===user){keepIdentity=true;loaded()}else cursor.continue()}}
  };
  if(lease){const check=reads.get(lease.key);check.onsuccess=()=>{if(!validOfflineLease(lease,check.result)){failure=loseOfflineLease(lease);tx.abort()}else run()}}else run();
  const failed=()=>reject(failure||Object.assign(Error('无法清理本机缓存，原资料仍保留，请重试。'),{cause:tx.error}));
  tx.oncomplete=resolve;tx.onerror=failed;tx.onabort=failed;
 });
}
