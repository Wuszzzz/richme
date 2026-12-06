'use strict';

class SupersededReadError extends Error {
 constructor(){super('读取请求已失效');this.name='SupersededReadError'}
}
function bookReadContext(){
 const book=state.book?.id,epoch=state.bookEpoch||0,token=state.token;
 return {root:'/books/'+book+'/native',current:()=>state.book?.id===book&&(state.bookEpoch||0)===epoch&&state.token===token};
}
function viewReadContext(key){
 const book=bookReadContext(),values=[state.module,state.object,state.start,state.end,state.accountID,state.renderRevision||0];
 state.readSerials||={};const serial=state.readSerials[key]=(state.readSerials[key]||0)+1;
 return {...book,current:()=>book.current()&&state.readSerials[key]===serial&&values.every((v,i)=>v===[state.module,state.object,state.start,state.end,state.accountID,state.renderRevision||0][i])};
}
async function allCatalogRows(table,filters={},context=bookReadContext()){
 const rows=[],ids=new Set(),cacheContext=!Object.keys(filters).length&&typeof beginOfflineRead==='function'?await beginOfflineRead():undefined;let expected,primary,metadata,confirmed=true;
 do {
  if(!context.current())throw new SupersededReadError();
  if(rows.length>1000000)throw Error('资料超过分页读取范围，请使用筛选查询');
  const q=new URLSearchParams({limit:500,offset:rows.length});
  for(const[k,v]of Object.entries(filters))q.set('filter.'+k,v);
  let data;try{data=await api(context.root+'/rows/'+encodeURIComponent(table)+'?'+q)}catch(error){if(!context.current())throw new SupersededReadError();throw error}
  if(!context.current())throw new SupersededReadError();
  if(typeof isOfflineReadFallback==='function'&&isOfflineReadFallback(data))confirmed=false;
  if(!Array.isArray(data.rows)||!Number.isInteger(data.total)||data.total<0)throw Error('资料返回格式无效，请刷新重试');
  if(expected===undefined){expected=data.total;primary=data.columns?.find(c=>c.pk===1)?.name;metadata=data}
  if(data.total!==expected||!data.rows.length&&rows.length<expected)throw Error('资料在读取时发生变化，请刷新重试');
  for(const row of data.rows){if(primary){const id=row[primary];if(ids.has(id))throw Error('资料在读取时发生变化，请刷新重试');ids.add(id)}rows.push(row)}
  if(rows.length>expected)throw Error('资料在读取时发生变化，请刷新重试');
 }while(rows.length<expected);
 if(confirmed&&!Object.keys(filters).length&&typeof rememberCompleteCatalog==='function'&&context.current())await rememberCompleteCatalog(context.root,table,{...metadata,rows,total:rows.length,offset:0},cacheContext).catch(()=>{});
 if(!context.current())throw new SupersededReadError();
 if(!confirmed&&typeof markOfflineFallback==='function')return markOfflineFallback(rows);
 return rows;
}
const referenceTables=['Account','OpenFund','BankFinanc','MoneyFund','AccountType','Subject','SubjectLike','SubjectAccount','Fund','Currency','Person','Tag','PlanRemind','Budget','Wish','AAEvent','Sku','Skutype','TagGroup','AccountGroup','Transtype','Insuretype','SubscribeProduct','Batch','CreditCardInstallment','ProductFutures','Bond','MetalProduct','Crypto','DebentureProduct','BankProduct','TransDebt'];
async function preload(){
 const context=bookReadContext(),serial=state.preloadSerial=(state.preloadSerial||0)+1,refs={},errors=[];let next=0,completed=0;
 const current=()=>context.current()&&state.preloadSerial===serial;
 const request={...context,current};
 async function worker(){while(current()&&next<referenceTables.length){const table=referenceTables[next++];try{refs[table]=await allCatalogRows(table,{},request)}catch(error){if(!(error instanceof SupersededReadError))errors.push({table,error})}completed++;if(current()&&state.bookLoading&&$('#bookLoadingProgress'))$('#bookLoadingProgress').textContent=completed+' / '+referenceTables.length}}
 await Promise.all(Array.from({length:4},worker));
 if(!current())return false;
 if(errors.length)throw Error('未能完整加载'+errors.map(({table})=>label(table)).join('、')+'：'+errors[0].error.message);
 state.refs=refs;if(typeof walletConnectionBookRead==='function')walletConnectionBookRead(context,!Object.values(refs).some(rows=>typeof isOfflineReadFallback==='function'&&isOfflineReadFallback(rows)));return true;
}
function renderBookLoading(){
 $('#page').innerHTML='<section class="card empty" aria-live="polite" aria-busy="true"><h2>正在加载账本</h2><p>正在读取账户、分类和投资资料…</p><small id="bookLoadingProgress"></small></section>';
}
function setBookLoading(loading){
 state.bookLoading=loading;
 $('#page').setAttribute('aria-busy',String(loading));
 for(const id of ['recordToolbar','record','productReminders','searchTransactions','periodPicker','syncQueue']){const button=$('#'+id);if(button)button.disabled=loading||id==='syncQueue'&&!!state.initializing}
}
function renderBookLoadError(){
 $('#page').innerHTML='<section class="card empty" role="alert"><h2>账本尚未加载完成</h2><p>'+esc(state.bookLoadError)+'</p><button type="button" id="retryBookLoad" class="primary">重新加载账本</button></section>';
 $('#retryBookLoad').onclick=()=>loadBooks(state.book?.id).catch(notice);
}
