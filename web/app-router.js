'use strict';

// Only navigation belongs in the URL/history. Form values, passwords and keys do not.
const appRouter={ready:false,active:null,panel:'',panelTask:null,restoring:0,pending:null,processing:false,processingHash:'',rollback:null,suppressedCloses:0,scrollFrame:0,idleWaiters:[]};
function appPanelDefinitions(){return {
 ...Object.fromEntries(['start','more','more-group','shortcuts','expense','income','entry'].map(page=>['record-'+page,{module:'*',open:params=>showQuickRecordingPage('record-'+page,params)}])),
 'book-profile':{module:'settings',open:()=>showBookProfile()},
 'templates':{module:'settings',open:()=>showBatchTemplatePicker()},
 'attachments':{module:'settings',open:()=>showAttachmentWorkspace()},
 'birthdays':{module:'settings',open:()=>showBirthdayWorkspace()},
 'people':{module:'settings',open:()=>showPeopleManager()},
 'appearance':{module:'settings',open:()=>showAppearanceSettings()},
 'display':{module:'settings',open:()=>showViewPreferences()},
 'recording':{module:'settings',open:()=>showRecordingPreferences()},
 'shortcuts':{module:'settings',open:()=>showKeyboardShortcuts()},
 'memos':{module:'settings',open:()=>showMemoPresets()},
 'statuses':{module:'settings',open:()=>showStatusManager()},
 'catalogs':{module:'settings',open:()=>showCatalogCenter()},
 'password':{module:'settings',open:()=>changeOwnPassword()},
 'system':{module:'settings',open:()=>showSystemSettings()},
 'mcp':{module:'settings',open:()=>showMCPSettings()},
 'install':{module:'settings',open:()=>showAppInstall()},
 'notifications':{module:'settings',open:()=>showPushSettings()},
 'report-summary':{module:'reports',open:()=>showAnalysisReport({group:'top_category'})},
 'report-details':{module:'reports',open:()=>showReportDetails()},
 'report-expense':{module:'reports',open:()=>showRankingReport({subject_type:2})},
 'report-income':{module:'reports',open:()=>showRankingReport({subject_type:1})},
 'report-comparison':{module:'reports',open:()=>showAnalysisReport()},
 'report-discount':{module:'reports',open:()=>showReportDetails({metric:'discount'})},
 'report-tag_expense':{module:'reports',open:()=>showRankingReport({subject_type:2,group:'tag'})},
 'report-tag_income':{module:'reports',open:()=>showRankingReport({subject_type:1,group:'tag'})},
 'report-tag_comparison':{module:'reports',open:()=>showAnalysisReport({group:'tag'})},
 'report-assets':{module:'reports',open:options=>showBalanceSheet(options)},
 'report-cash':{module:'reports',open:options=>showBalanceSheet({...options,mode:'cash'})},
 'report-cashflow':{module:'reports',open:options=>showCashflowReport(options)},
 'report-items':{module:'reports',open:()=>showItemMovementReport()},
 ...Object.fromEntries(['security','fund','metal','crypto','bond','wealth','money'].map(family=>['report-'+family,{module:'reports',open:()=>showInvestmentReport({family})}]))
}}
function appRouteSegment(value){return typeof value==='string'&&value.length>0&&value.length<=128&&!/[\s/\\?#\u0000-\u001f\u007f]/.test(value)}
function parseAppRoute(hash,moduleList=modules){
 if(!hash||hash==='#'||hash==='#/')return null;
 try{
  if(!hash.startsWith('#/'))return null;
  const [path,query='',extra]=hash.slice(2).split('?');if(extra!==undefined)return null;
  const parts=path.split('/').map(decodeURIComponent);if(parts.some(p=>!appRouteSegment(p)))return null;
  let book='';if(parts[0]==='books'){if(parts.length<3)return null;parts.shift();book=parts.shift()}
  let module=parts.shift(),object='',account='';
  if(module==='accounts'&&parts.length===1){const child=parts.shift();if(child==='manage')object='management';else if(moduleList.find(m=>m[0]==='accounts')?.[3].includes(child))object=child;else{module='accountDetail';account=child}}
  else if(parts.length===1)object=parts.shift();else if(parts.length)return null;
  if(!moduleList.some(m=>m[0]===module)||module==='accountDetail'&&!account)return null;
  const params=new URLSearchParams(query);if([...params.keys()].some(k=>k!=='panel')||params.getAll('panel').length>1)return null;
  const panel=params.get('panel')||'',definition=panel&&appPanelDefinitions()[panel];if(panel&&(!definition||definition.module!=='*'&&definition.module!==module))return null;
  return {book,module,object,account,panel};
 }catch{return null}
}
function appRouteHash(route){
 const parts=route.book?['books',route.book]:[];
 if(route.module==='accountDetail')parts.push('accounts',route.account);
 else{parts.push(route.module);if(route.object)parts.push(route.module==='accounts'&&route.object==='management'?'manage':route.object)}
 return '#/'+parts.map(encodeURIComponent).join('/')+(route.panel?'?panel='+encodeURIComponent(route.panel):'');
}
function appRouteFromState(){return {book:state.book?.id||'',module:state.module,object:state.module==='accountDetail'?'':state.object||'',account:state.module==='accountDetail'?state.accountID||'':'',panel:appRouter.panel}}
function appRouteEntry(){const entry=history.state?.richmeRoute;return entry?.version===1&&entry.user===state.user?.id&&Number.isSafeInteger(entry.index)&&entry.route&&typeof entry.hash==='string'&&parseAppRoute(entry.hash)?entry:null}
function appRouteSnapshot(){
 const view={};for(const key of ['start','end','periodMode','selectedDay','offset','search'])if(['string','number'].includes(typeof state[key]))view[key]=state[key];
 if(state.module==='accountDetail'&&state.accountID&&typeof captureAccountLedgerView==='function'){
  const source=captureAccountLedgerView(state.accountID);view.ledger={};
  for(const key of ['search','start','end','status','type','category','tag','cash_flow','sort','scope','offset','object'])if(['string','number'].includes(typeof source[key]))view.ledger[key]=source[key];
 }
 return view;
}
function applyAppRouteView(view={}){
 if(!view||typeof view!=='object'||Array.isArray(view))return;
 for(const key of ['start','end','selectedDay'])if(typeof view[key]==='string'&&(!view[key]||/^\d{4}-\d{2}-\d{2}$/.test(view[key])))state[key]=view[key];
 if(['month','week','year','custom','all'].includes(view.periodMode))state.periodMode=view.periodMode;
 if(typeof view.search==='string'&&view.search.length<=200)state.search=view.search;
 if(Number.isSafeInteger(view.offset)&&view.offset>=0&&view.offset<=1000000)state.offset=view.offset;
 if(state.module==='accountDetail'&&view.ledger&&typeof accountLedgerView==='function'){
  const target=accountLedgerView(state.accountID);
  for(const key of ['search','start','end','status','type','category','tag','cash_flow','sort','scope','object'])if(typeof view.ledger[key]==='string'&&view.ledger[key].length<=200)target[key]=view.ledger[key];
  if(Number.isSafeInteger(view.ledger.offset)&&view.ledger.offset>=0&&view.ledger.offset<=1000000)target.offset=view.ledger.offset;
  target.etag='';target.queryKey='';restoreAccountLedgerView(state.accountID);
 }
}
function appRouteScrollPosition(){
 const locked=document.documentElement?.classList.contains('modal-scroll-locked');
 const coordinate=(axis,value)=>{const saved=locked?-parseFloat(document.body?.style.getPropertyValue('--modal-scroll-'+axis)):NaN;return Number.isFinite(saved)?Math.max(0,saved):value||0};
 return {x:coordinate('left',window.scrollX),y:coordinate('top',window.scrollY)};
}
function appRouteRemember(){
 if(!appRouter.ready||appRouter.restoring||!appRouter.active||location.hash!==appRouter.active.hash)return;
 const entry={...appRouter.active,scroll:appRouteScrollPosition()};
 const current=appRouteFromState();if(current.book===entry.route.book&&current.module===entry.route.module&&current.account===entry.route.account&&current.object===entry.route.object)entry.view=appRouteSnapshot();
 appRouter.active=entry;history.replaceState({...history.state,richmeRoute:entry},'',entry.hash);
}
function appRouteWrite(route,replace=false,source=null){
 if(!state.user)return;
 const hash=appRouteHash(route),previous=appRouter.active,same=previous?.hash===hash;
 const entry={version:1,user:state.user.id,index:source?.index??(replace||same?previous?.index||0:(previous?.index||0)+1),hash,route,view:appRouteSnapshot(),scroll:source?.scroll||appRouteScrollPosition(),recordBack:source?.recordBack??(!!route.panel?.startsWith('record-')&&!!previous?.route.panel?.startsWith('record-')&&appRouteHash({...route,panel:''})===appRouteHash({...previous.route,panel:''})),panelBack:!!route.panel&&(source?.panelBack??(!replace&&previous?.hash===appRouteHash({...route,panel:''})))};
 history[replace||same?'replaceState':'pushState']({...history.state,richmeRoute:entry},'',hash);appRouter.active=entry;
}
function appRouteScroll(position={x:0,y:0}){
 const hash=location.hash,x=Number.isFinite(position.x)?Math.max(0,position.x):0,y=Number.isFinite(position.y)?Math.max(0,position.y):0;
 requestAnimationFrame(()=>requestAnimationFrame(()=>{if(location.hash===hash&&!$('#modal')?.open){window.scrollTo({left:x,top:y,behavior:'instant'});appRouteRemember()}}));
}
function appRouteDidRender(){
 if(!appRouter.ready||appRouter.restoring||state.bookLoading||state.bookLoadError||!state.user)return;
 const route=appRouteFromState(),hash=appRouteHash(route),changed=hash!==appRouter.active?.hash;
 appRouteWrite(route,!appRouter.active);document.title=($('#pageTitle')?.textContent||'账本')+' · RICHME';
 if(changed)appRouteScroll();
}
function appRouteCloseModal(){const modal=$('#modal');if(modal?.open){appRouter.suppressedCloses++;modal.close()}appRouter.panel=''}
async function appRouteCanLeave(){
 const token=state.token,user=state.user?.id;
 if(appRouter.panelTask)await appRouter.panelTask.catch(()=>{});
 if(state.token!==token||state.user?.id!==user)return false;
 const nested=[...document.querySelectorAll('dialog[open]:not(#modal)')].at(-1);
 if(nested){if(!['formDiscardConfirmation','transactionDeleteConfirmation'].includes(nested.id)){if(nested.requestClose)nested.requestClose();else if(nested.dispatchEvent(new Event('cancel',{cancelable:true})))nested.close()}return false}
 if(typeof allowModalNavigation==='function'&&!await allowModalNavigation())return false;
 if(state.token!==token||state.user?.id!==user)return false;
 appRouteRemember();if(typeof closeRecordMenu==='function')closeRecordMenu(false);if(typeof closeBookSwitcher==='function')closeBookSwitcher();appRouteCloseModal();return true;
}
function appRouteResolve(route){
 if(!route)return null;
 if(route.book&&route.book!==state.book?.id)return null;
 if(route.module==='users'&&!state.user?.admin)return {...route,module:'settings',object:'',account:'',panel:''};
 if(route.module==='accountDetail'){
  if(!(state.refs.Account||[]).some(a=>a.AccountID===route.account&&!a.isDeleted&&Number(a.AccountTypeID)>0))return {...route,module:'accounts',account:'',object:'',panel:''};
 }else if(route.object){
  const allowed=route.module==='settings'?state.objects?.some(o=>o.name===route.object&&o.available):modules.find(m=>m[0]===route.module)?.[3].includes(route.object);
  if(!allowed&&!(route.module==='accounts'&&route.object==='management'))return {...route,object:''};
 }
 return route;
}
function applyAppRoute(route,view){
 Object.assign(state,{module:route.module,object:route.object,offset:0,search:''});
 if(route.module==='accountDetail'){state.accountID=route.account;restoreAccountLedgerView(route.account);rememberOpenedLedger(route.account)}
 applyAppRouteView(view);
}
function appRouteStartupBook(){return parseAppRoute(location.hash)?.book||undefined}
function applyAppStartupRoute(){
 const parsed=parseAppRoute(location.hash);if(!parsed)return false;
 const resolved=appRouteResolve(parsed);
 if(!resolved){Object.assign(state,{module:'overview',object:''});return true}
 const entry=appRouteEntry();applyAppRoute(resolved,entry?.hash===location.hash?entry.view:undefined);return true;
}
async function startAppRouter(){
 if(!state.user)return;
 const parsed=appRouteResolve(parseAppRoute(location.hash)),entry=appRouteEntry();
 appRouter.ready=true;appRouter.panel='';appRouter.active=entry;
 appRouteWrite(appRouteFromState(),true,entry);document.title=($('#pageTitle')?.textContent||'账本')+' · RICHME';
 if(parsed?.panel)await openAppPanel(parsed.panel,{replace:true});else if(entry?.scroll)appRouteScroll(entry.scroll);
}
function resetAppRouter(){appRouter.ready=false;appRouter.panel='';appRouter.active=null;appRouter.pending=null;appRouter.idleWaiters.splice(0).forEach(resolve=>resolve());history.replaceState(null,'',location.pathname+location.search);document.title='RICHME'}
async function appRouteWaitForIdle(){
 const token=state.token,user=state.user?.id;
 while(appRouter.ready&&(appRouter.processing||appRouter.restoring))await new Promise(resolve=>appRouter.idleWaiters.push(resolve));
 return appRouter.ready&&state.token===token&&state.user?.id===user;
}
function appRouteNotifyIdle(){if(!appRouter.processing&&!appRouter.restoring)appRouter.idleWaiters.splice(0).forEach(resolve=>resolve())}
async function navigateAppPanel(key,options={}){
 const definition=appPanelDefinitions()[key];if(!definition)return false;
 const changed=definition.module!=='*'&&definition.module!==state.module;
 if(changed&&!await modernNavigate(definition.module))return false;
 await openAppPanel(key,{...options,replace:changed||!!options.replace});return true;
}
async function openAppPanel(key,{replace=false,restoring=false,params}={}){
 if(!restoring&&appRouter.ready&&!await appRouteWaitForIdle())return;
 const definition=appPanelDefinitions()[key];if(!definition||definition.module!=='*'&&definition.module!==state.module)return;
 if(!restoring&&!await appRouteCanLeave())return;
 const originalHash=location.hash,context=bookReadContext();appRouter.panel=key;
 const task=Promise.resolve().then(()=>definition.open(params));appRouter.panelTask=task;
 try{await task;if(!context.current()||location.hash!==originalHash||!$('#modal').open)return;
  if(!restoring)appRouteWrite(appRouteFromState(),replace);document.title=$('#modalTitle').textContent+' · RICHME';
 }catch(error){appRouter.panel='';throw error}finally{if(appRouter.panelTask===task)appRouter.panelTask=null}
}
function appRouteRollback(target){
 const active=appRouter.active;if(!active)return;
 const difference=target.entry?active.index-target.entry.index:0;
 if(difference){appRouter.rollback=active.hash;history.go(difference)}else history.replaceState({...history.state,richmeRoute:active},'',active.hash);
}
async function restoreAppRoute(target){
 const token=state.token,user=state.user?.id,current=()=>appRouter.ready&&state.token===token&&state.user?.id===user;
 let route=parseAppRoute(target.hash);if(!route)route={book:state.book?.id||'',module:state.book?'overview':'settings',object:'',account:'',panel:''};
 appRouter.restoring++;appRouter.panel='';state.renderRevision=(state.renderRevision||0)+1;
 try{
  if(route.book!==state.book?.id&&route.book){await loadBooks(route.book,{route,renderPage:false});if(!current())return;if(state.book?.id!==route.book)route={book:state.book?.id||'',module:'overview',object:'',account:'',panel:''}}
  route=appRouteResolve(route)||{book:state.book?.id||'',module:state.book?'overview':'settings',object:'',account:'',panel:''};
  if(!current())return;applyAppRoute(route,target.entry?.view);await render();
  if(!current())return;
  if(appRouter.pending||location.hash!==target.hash)return;
  if(route.panel)await openAppPanel(route.panel,{restoring:true});
  if(appRouter.pending||location.hash!==target.hash)return;
  const entry=target.entry;appRouteWrite(appRouteFromState(),true,entry);
  document.title=($('#modal').open?$('#modalTitle').textContent:$('#pageTitle').textContent)+' · RICHME';
  if(!route.panel)appRouteScroll(entry?.scroll);
 }finally{appRouter.restoring--;appRouteNotifyIdle()}
}
async function appRouteChanged(){
 if(!appRouter.ready||!state.user)return;
 const token=state.token,user=state.user.id;
 if(appRouter.rollback===location.hash){appRouter.rollback=null;return}
 if(location.hash===appRouter.active?.hash&&!appRouter.processing)return;
 if(appRouter.processing&&!appRouter.pending&&appRouter.processingHash===location.hash)return;
 appRouter.pending={hash:location.hash,entry:appRouteEntry()};if(appRouter.processing)return;
 appRouter.processing=true;
 try{while(appRouter.pending){let target=appRouter.pending;appRouter.pending=null;appRouter.processingHash=target.hash;
   const allowed=await appRouteCanLeave();if(!appRouter.ready||state.token!==token||state.user?.id!==user){appRouter.pending=null;break}if(appRouter.pending){target=appRouter.pending;appRouter.pending=null}appRouter.processingHash=target.hash;
   if(!allowed){appRouteRollback(target);continue}
   await restoreAppRoute(target);
  }}catch(error){notice(error);if(appRouter.active)history.replaceState({...history.state,richmeRoute:appRouter.active},'',appRouter.active.hash)}finally{appRouter.processing=false;appRouter.processingHash='';appRouteNotifyIdle()}
}
function initializeAppRouter(){
 if(typeof window==='undefined'||!window.history)return;
 history.scrollRestoration='manual';
 window.addEventListener('popstate',appRouteChanged);window.addEventListener('hashchange',appRouteChanged);
 window.addEventListener('scroll',()=>{if(appRouter.scrollFrame)return;appRouter.scrollFrame=requestAnimationFrame(()=>{appRouter.scrollFrame=0;appRouteRemember()})},{passive:true});
 $('#modal').addEventListener('close',()=>{
  if(appRouter.suppressedCloses){appRouter.suppressedCloses--;return}
  if($('#modal').open||!appRouter.panel||appRouter.restoring||appRouter.processing)return;
  appRouter.panel='';const active=appRouter.active;
  if(active?.panelBack)history.back();else{appRouteWrite(appRouteFromState(),true);document.title=($('#pageTitle').textContent||'账本')+' · RICHME'}
 });
}
