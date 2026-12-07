import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const workspace=source('workspace.js'),moduleSource=workspace.slice(workspace.indexOf('const modules='),workspace.indexOf('function icon('));
const plain=value=>JSON.parse(JSON.stringify(value));
const flush=async()=>{for(let i=0;i<4;i++)await new Promise(setImmediate)};
function fixture(hash=''){
 const listeners=new Map(),nodes=new Map(),notices=[],loads=[],saved=[],state={user:{id:'U',admin:true},token:'session',book:{id:'B',engine:'pixiu'},books:[{id:'B'},{id:'C'}],module:'overview',object:'',refs:{Account:[{AccountID:'bank',AccountTypeID:2},{AccountID:'fund',AccountTypeID:10}]},objects:[{name:'FundPrice',available:true}],start:'2026-12-01',end:'2026-12-31'};
 const location={hash,pathname:'/',search:''},entries=[{hash,state:null}];let position=0,blocked=false,frame=0;
 const node=selector=>{if(!nodes.has(selector))nodes.set(selector,{textContent:'',open:false,handlers:{},addEventListener(type,fn){(this.handlers[type]||=[]).push(fn)},close(){this.open=false;queueMicrotask(()=>{for(const fn of this.handlers.close||[])fn()})}});return nodes.get(selector)};
 const emit=()=>queueMicrotask(()=>{for(const type of ['popstate','hashchange'])for(const fn of listeners.get(type)||[])fn()});
 const history={get state(){return entries[position].state},replaceState(value,title,url){location.hash=url?.startsWith('#')?url:'';entries[position]={hash:location.hash,state:structuredClone(value)}},pushState(value,title,url){entries.splice(position+1);entries.push({hash:url,state:structuredClone(value)});position++;location.hash=url},go(delta){const next=position+delta;if(next<0||next>=entries.length)return;position=next;location.hash=entries[position].hash;emit()},back(){this.go(-1)},forward(){this.go(1)}};
 const window={history,scrollX:0,scrollY:0,addEventListener(type,fn){if(!listeners.has(type))listeners.set(type,[]);listeners.get(type).push(fn)},scrollTo({left,top}){this.scrollX=left;this.scrollY=top}};
 const document={title:'RICHME',querySelector:node,querySelectorAll:()=>[]};
 const ledger={search:'',start:'',end:'',offset:0,status:'',sort:''};
 const ctx=vm.createContext({state,window,document,history,location,URLSearchParams,console,structuredClone,requestAnimationFrame:fn=>{queueMicrotask(fn);return ++frame},$:node,notice:error=>notices.push(error?.message||error),allowModalNavigation:async()=>!blocked,closeRecordMenu(){},closeBookSwitcher(){},bookReadContext:()=>{const token=state.token,book=state.book.id;return {current:()=>state.token===token&&state.book.id===book}},rememberOpenedLedger:id=>saved.push(id),captureAccountLedgerView:()=>ledger,accountLedgerView:()=>ledger,restoreAccountLedgerView(){},Event:class{constructor(type){this.type=type}}});
 vm.runInContext(moduleSource,ctx);vm.runInContext(source('modern.js'),ctx);vm.runInContext(source('app-router.js'),ctx);
 ctx.render=async()=>{if(state.module==='accounts'&&!state.object){state.module='accountDetail';state.accountID='bank'}node('#pageTitle').textContent=state.module;ctx.appRouteDidRender()};
 ctx.loadBooks=async(id,options)=>{loads.push({id,options});state.book=state.books.find(b=>b.id===id)||state.books[0]};
 ctx.showSystemSettings=()=>{node('#modal').open=true;node('#modalTitle').textContent='系统设置'};
 ctx.initializeAppRouter();
 return {ctx,state,node,location,history,window,entries,loads,notices,saved,ledger,run:code=>vm.runInContext(code,ctx),setBlocked:value=>blocked=value,get position(){return position},start:()=>ctx.startAppRouter()};
}

test('all registered menu modules and data tabs have safe round-trip routes',()=>{
 const f=fixture(),modules=f.run('modules');
 for(const [module,,,objects]of modules){
  if(module==='accountDetail')continue;
  for(const object of ['',...objects]){const route={book:'B',module,object,account:'',panel:''},hash=f.ctx.appRouteHash(route);assert.deepEqual(plain(f.ctx.parseAppRoute(hash)),route,hash)}
 }
 const route={book:'B',module:'accountDetail',object:'',account:'bank',panel:''};assert.deepEqual(plain(f.ctx.parseAppRoute(f.ctx.appRouteHash(route))),route);
 for(const panel of Object.keys(f.ctx.appPanelDefinitions())){const route={book:'B',module:panel.startsWith('report-')?'reports':'settings',object:'',account:'',panel};assert.deepEqual(plain(f.ctx.parseAppRoute(f.ctx.appRouteHash(route))),route)}
});
test('unknown routes, malformed encodings and unrecognized panel actions never dispatch functions',()=>{
 const f=fixture();for(const hash of ['#/books/B/constructor','#/books/B/settings?panel=constructor','#/books/B/overview?panel=system','#/books/B/settings?token=secret','#/books/B/settings?panel=system&panel=mcp','#/books/B/accounts/%2Fbad','#/books/B/accounts/%E0%A4%A','#/books/B/overview/one/two'])assert.equal(f.ctx.parseAppRoute(hash),null,hash);
});
test('menu clicks push meaningful entries once; browser back and forward restore the right page',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('reports');await f.ctx.modernNavigate('settings');await f.ctx.modernNavigate('settings');
 assert.equal(f.entries.length,3);assert.equal(f.location.hash,'#/books/B/settings');f.history.back();await flush();assert.equal(f.state.module,'reports');assert.equal(f.location.hash,'#/books/B/reports');f.history.forward();await flush();assert.equal(f.state.module,'settings');assert.equal(f.entries.length,3);
});
test('account startup canonicalizes to its detail and management and object tabs stay distinct',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('accounts');assert.equal(f.location.hash,'#/books/B/accounts/bank');assert.equal(f.entries.length,2);
 await f.ctx.modernNavigate('accounts','management');assert.equal(f.location.hash,'#/books/B/accounts/manage');await f.ctx.modernNavigate('funds','FundPrice');assert.equal(f.location.hash,'#/books/B/funds/FundPrice');f.history.back();await flush();assert.equal(f.state.object,'management');f.history.back();await flush();assert.equal(f.state.accountID,'bank');
});
test('back preserves date range and scroll and does not serialize any form values',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('reports');f.state.start='2026-11-01';f.state.end='2026-11-30';f.state.recordDraft={password:'do-not-save',amount:'987.65'};f.window.scrollY=440;f.ctx.appRouteRemember();await f.ctx.modernNavigate('settings');f.history.back();await flush();
 assert.equal(f.state.start,'2026-11-01');assert.equal(f.state.end,'2026-11-30');assert.equal(f.window.scrollY,440);assert.doesNotMatch(JSON.stringify(f.entries),/do-not-save|987.65|recordDraft/);
});
test('canceling unsaved navigation restores history without changing page or account selection',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('reports');await f.ctx.modernNavigate('settings');f.node('#modal').open=true;f.setBlocked(true);f.history.back();await flush();
 assert.equal(f.location.hash,'#/books/B/settings');assert.equal(f.state.module,'settings');assert.equal(f.position,2);assert.equal(f.node('#modal').open,true);
 assert.equal(await f.ctx.modernNavigate('accountDetail','',{accountID:'fund'}),false);assert.equal(f.state.accountID,undefined);assert.equal(f.saved.length,0);
});
test('settings panels have routes; back closes them, forward reopens them and the close button returns to settings',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('settings');await f.ctx.openAppPanel('system');assert.equal(f.location.hash,'#/books/B/settings?panel=system');assert.equal(f.node('#modal').open,true);
 f.history.back();await flush();assert.equal(f.node('#modal').open,false);assert.equal(f.location.hash,'#/books/B/settings');
 f.history.forward();await flush();assert.equal(f.node('#modal').open,true);f.node('#modal').close();await flush();assert.equal(f.location.hash,'#/books/B/settings');assert.equal(f.entries.length,3);
});
test('refresh restores an explicit account route and links to unavailable accounts or books fall back safely',async()=>{
 const f=fixture('#/books/B/accounts/fund');assert.equal(f.ctx.appRouteStartupBook(),'B');assert.equal(f.ctx.applyAppStartupRoute(),true);assert.equal(f.state.accountID,'fund');await f.start();assert.equal(f.location.hash,'#/books/B/accounts/fund');
 const missing=fixture('#/books/B/accounts/deleted');missing.ctx.applyAppStartupRoute();assert.equal(missing.state.module,'accounts');assert.equal(missing.state.accountID,undefined);
 const inaccessible=fixture('#/books/private/accounts/fund');inaccessible.ctx.applyAppStartupRoute();assert.equal(inaccessible.state.module,'overview');await inaccessible.start();assert.equal(inaccessible.location.hash,'#/books/B/overview');assert.equal(inaccessible.loads.length,0);
});
test('a directly opened settings panel closes to its own page rather than leaving the application',async()=>{
 const f=fixture('#/books/B/settings?panel=system');f.ctx.applyAppStartupRoute();await f.start();assert.equal(f.node('#modal').open,true);assert.equal(f.entries.length,1);f.node('#modal').close();await flush();assert.equal(f.location.hash,'#/books/B/settings');assert.equal(f.position,0);
});
test('restoring another book loads its references before applying its account route',async()=>{
 const f=fixture();await f.start();f.state.book={id:'C'};f.state.module='accountDetail';f.state.accountID='fund';f.ctx.appRouteDidRender();f.history.back();await flush();assert.equal(f.state.book.id,'B');assert.equal(f.state.module,'overview');assert.deepEqual(f.loads.map(x=>x.id),['B']);assert.equal(f.loads[0].options.renderPage,false);
});
test('another login cannot reuse the previous users history snapshot or administrator page',async()=>{
 const f=fixture();await f.start();f.state.start='2025-01-01';f.ctx.appRouteRemember();f.state.user={id:'other',admin:false};assert.equal(f.ctx.appRouteEntry(),null);assert.equal(f.ctx.appRouteResolve({book:'B',module:'users',object:'',account:'',panel:''}).module,'settings');
 f.ctx.resetAppRouter();assert.equal(f.location.hash,'');assert.equal(f.history.state,null);
});
test('repeated back actions while a discard decision is pending restore the latest requested page',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('reports');await f.ctx.modernNavigate('settings');await f.ctx.modernNavigate('budgets');
 let resolve;f.ctx.allowModalNavigation=()=>new Promise(r=>resolve=r);f.node('#modal').open=true;f.history.back();await flush();f.history.back();await flush();resolve(true);await flush();
 assert.equal(f.state.module,'reports');assert.equal(f.location.hash,'#/books/B/reports');assert.equal(f.position,1);assert.equal(f.entries.length,4);
});
test('back during a slow panel opening waits for it and cannot leave a late modal on the previous page',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('settings');let resolve;
 f.ctx.showSystemSettings=async()=>{await new Promise(r=>resolve=r);f.node('#modal').open=true};
 const opening=f.ctx.openAppPanel('system');await flush();f.history.back();await flush();resolve();await opening;await flush();
 assert.equal(f.state.module,'overview');assert.equal(f.node('#modal').open,false);assert.equal(f.location.hash,'#/books/B/overview');assert.equal(f.entries.length,2);
});
test('a previous sessions pending navigation cannot change the replacement login',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('reports');await f.ctx.modernNavigate('settings');let resolve;
 f.ctx.allowModalNavigation=()=>new Promise(r=>resolve=r);f.history.back();await flush();
 f.state.user={id:'replacement',admin:false};f.state.token='new-session';f.state.module='accounts';f.ctx.resetAppRouter();resolve(true);await flush();
 assert.equal(f.state.module,'accounts');assert.equal(f.location.hash,'');assert.equal(f.history.state,null);
});
test('modal scroll locking preserves the underlying page position in navigation snapshots',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('settings');f.window.scrollY=850;f.ctx.appRouteRemember();
 f.ctx.document.documentElement={classList:{contains:()=>true}};f.ctx.document.body={style:{getPropertyValue:key=>key==='--modal-scroll-top'?'-850px':'0px'}};f.window.scrollY=0;
 await f.ctx.openAppPanel('system');f.ctx.appRouteRemember();assert.equal(f.history.state.richmeRoute.scroll.y,850);
 f.node('#modal').close();f.ctx.document.documentElement.classList.contains=()=>false;await flush();assert.equal(f.window.scrollY,850);
});
test('returning to an asset report keeps its filters and creates one route without serializing report arguments',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('accountDetail','',{accountID:'bank'});let received;
 f.ctx.showBalanceSheet=options=>{received=options;f.node('#modal').open=true};const count=f.entries.length;
 await f.ctx.navigateAppPanel('report-cash',{params:{date:'2026-11-30',search:'filter-query',show_zero:true}});
 assert.equal(f.state.module,'reports');assert.equal(f.location.hash,'#/books/B/reports?panel=report-cash');assert.equal(f.entries.length,count+1);assert.deepEqual(plain(received),{date:'2026-11-30',search:'filter-query',show_zero:true,mode:'cash'});assert.doesNotMatch(JSON.stringify(f.entries),/filter-query|show_zero/);
 f.history.back();await flush();assert.equal(f.state.module,'accountDetail');assert.equal(f.state.accountID,'bank');
});
test('clicking a menu or panel immediately after Back waits for page restoration instead of losing the click',async()=>{
 for(const panel of [false,true]){
  const f=fixture();await f.start();await f.ctx.modernNavigate('settings');await f.ctx.modernNavigate('settings','FundPrice');
  const render=f.ctx.render;let release;f.ctx.render=async()=>{await new Promise(resolve=>release=resolve);f.ctx.render=render;await render()};
  f.history.back();await flush();const navigation=panel?f.ctx.openAppPanel('system'):f.ctx.modernNavigate('budgets');await flush();
  assert.equal(f.state.module,'settings');assert.equal(f.node('#modal').open,false);release();await navigation;await flush();
  assert.equal(f.location.hash,panel?'#/books/B/settings?panel=system':'#/books/B/budgets');assert.equal(f.node('#modal').open,panel);
 }
});
test('internal account fallback during history restoration does not wait on its own rendering',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('accounts','management');await f.ctx.modernNavigate('settings');
 f.ctx.render=async()=>{if(f.state.module==='accounts')return f.ctx.modernNavigate('accountDetail','',{accountID:'bank',internal:true});f.ctx.appRouteDidRender()};
 f.history.back();await flush();assert.equal(f.location.hash,'#/books/B/accounts/bank');assert.equal(f.state.accountID,'bank');assert.equal(f.run('appRouter.processing'),false);
});

test('reselecting Accounts or the selected ledger keeps the same route, view and page scroll',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('accountDetail','',{accountID:'fund'});const hash=f.location.hash,entries=f.entries.length;f.window.scrollY=370;f.ledger.search='保留筛选';let renders=0;f.ctx.render=async()=>{renders++};
 assert.equal(await f.ctx.modernNavigate('accounts'),true);assert.equal(await f.ctx.modernNavigate('accountDetail','',{accountID:'fund'}),true);assert.equal(renders,0);assert.equal(f.state.accountID,'fund');assert.equal(f.location.hash,hash);assert.equal(f.entries.length,entries);assert.equal(f.window.scrollY,370);assert.equal(f.ledger.search,'保留筛选');
 await f.ctx.modernNavigate('accounts','management');assert.equal(renders,1);assert.equal(f.state.object,'management');
});
test('reselecting Accounts still honors unsaved-modal navigation protection',async()=>{
 const f=fixture();await f.start();await f.ctx.modernNavigate('accountDetail','',{accountID:'fund'});f.node('#modal').open=true;f.setBlocked(true);assert.equal(await f.ctx.modernNavigate('accounts'),false);assert.equal(f.node('#modal').open,true);assert.equal(f.state.accountID,'fund');
});
