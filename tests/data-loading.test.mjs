import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
function deferred(){let resolve,reject;const promise=new Promise((a,b)=>{resolve=a;reject=b});return {promise,resolve,reject}}
function app(){
 const elements=new Map(),element=id=>{if(!elements.has(id))elements.set(id,{textContent:'',innerHTML:'',value:'',classList:{toggle(){},remove(){},add(){},contains(){return false}},setAttribute(){},removeAttribute(){},addEventListener(){}});return elements.get(id)};
 const store=entries=>{const values=new Map(entries);return {getItem:key=>values.get(key)||null,setItem:(key,value)=>values.set(key,value),removeItem:key=>values.delete(key)}};
 const context=vm.createContext({URL,URLSearchParams,TextEncoder,Date,console,sessionStorage:store([['ledger_token','synthetic']]),localStorage:store(),document:{querySelector:element,querySelectorAll(){return []}},initializeRecordingToolbar(){},initializeOffline(){},closeRecordMenu(){},initializeReminders(){},offlineAPI(){throw Error('unexpected request')}});
 for(const file of ['login-session.js','data-loading.js','recording-preferences.js','modern.js','workflows.js','book-setup.js','book-switcher.js','workspace.js'])vm.runInContext(file==='workspace.js'?source(file).replace('\ninit();',''):source(file),context);
 vm.runInContext("state={token:'synthetic',book:{id:'A',engine:'pixiu',role:'owner'},user:{username:'qa'},module:'overview',object:'',start:'2026-01-01',end:'2026-01-31',refs:{},objects:[],bookEpoch:1,renderRevision:1}",context);
 return {context,run:code=>vm.runInContext(code,context),element,request(fn){context.offlineAPI=fn}};
}
const rowResult=(rows,total=rows.length)=>({rows,total,columns:[{name:'id',pk:1}]});

for(const failure of [false,true])test('an earlier initialization cannot clear or replace a newer login: '+failure,async()=>{
 const a=app(),entered=deferred(),release=deferred(),remembered=[],loaded=[];
 Object.assign(a.context,{rememberOfflineUser:async user=>remembered.push(user.id),applyAppearance(){},updateSyncBadge:async()=>{},syncPending:async()=>{},loadAccountIconLibrary:async()=>{},pushLandingBook(){},resumePushLanding:async()=>{}});
 a.context.loadBooks=async()=>loaded.push(a.run('state.token'));
 a.request(async path=>{if(path==='/status')return {initialized:true};if(path==='/me'){const token=a.run('state.token');if(token==='synthetic'){entered.resolve();await release.promise;if(failure)throw Error('old-session-expired');return {id:'old-user',username:'old'}}return {id:'new-user',username:'new'}}throw Error(path)});
 const old=a.run('init()');await entered.promise;a.run("state.token='replacement';state.user=null");await a.run('init()');release.resolve();await old;
 assert.equal(a.run('state.token'),'replacement');assert.equal(a.run('state.user.id'),'new-user');assert.deepEqual(remembered,['new-user']);assert.deepEqual(loaded,['replacement']);assert.equal(a.run('state.initializing'),false);
});

test('an expired current login clears the former user before showing login',async()=>{
 const a=app(),removed=[],shown=[];a.context.sessionStorage.removeItem=key=>removed.push(key);a.context.applyAppearance=()=>{};a.context.updateSyncBadge=async()=>{};a.context.configureLogin=()=>shown.push('login');
 a.request(path=>{if(path==='/status')return {initialized:true};if(path==='/me')throw Object.assign(Error('session-expired'),{status:401});throw Error(path)});
 await a.run('init()');assert.equal(a.run('state.token'),'');assert.equal(a.run('state.user'),null);assert.deepEqual(removed,['ledger_token','ledger_uid']);assert.deepEqual(shown,['login']);assert.equal(a.run('state.initializing'),false);assert.equal(a.context.savedLoginSession(),null);
});

test('a temporary login verification failure preserves the saved session for retry',async()=>{
 const a=app();a.run('state.user=null');a.context.updateSyncBadge=async()=>{};
 a.request(path=>{if(path==='/status')return {initialized:true};throw Object.assign(Error('temporary server error'),{status:503})});
 await a.run('init()');assert.equal(a.run('state.token'),'synthetic');assert.equal(a.context.savedLoginSession().token,'synthetic');assert.match(a.element('#loginError').textContent,/temporary server error/);assert.equal(a.run('state.authReady'),false);
});

function logoutFixture(){
 const a=app(),removed=[];a.context.sessionStorage.removeItem=key=>removed.push(key);a.context.offlineUser=()=> 'alice';a.context.pendingRecords=async()=>[];a.context.pendingFiles=async()=>[];a.context.disableDevicePushOnLogout=async()=>{};a.context.confirm=()=>true;a.context.document.body={classList:{remove(){}}};a.context.init=async()=>{};a.request(async()=>({}));return {...a,removed,logout:()=>a.element('#logout').onclick()};
}

test('failed cache cleanup reports an error and retains the current login',async()=>{
 const a=logoutFixture();a.context.clearReadCache=async()=>{throw Error('storage transaction aborted')};await a.logout();assert.equal(a.run('state.token'),'synthetic');assert.equal(a.run('state.user.username'),'qa');assert.deepEqual(a.removed,[]);assert.match(a.element('#notice').textContent,/退出未完成.*storage transaction aborted/);assert.equal(a.run('state.logoutBusy'),false);
});

test('logout ignores repeated clicks and an old cleanup cannot remove a replacement session',async()=>{
 const a=logoutFixture(),entered=deferred(),release=deferred();let count=0;a.context.clearReadCache=async()=>{count++;entered.resolve();await release.promise};const logout=a.logout();await entered.promise;await a.logout();assert.equal(count,1);a.run("state.token='replacement';state.user={username:'new'}");release.resolve();await logout;assert.equal(a.run('state.token'),'replacement');assert.equal(a.run('state.user.username'),'new');assert.deepEqual(a.removed,[]);assert.equal(a.run('state.logoutBusy'),false);
});

test('pending files require confirmation before logout and a successful cleanup clears the session',async()=>{
 const a=logoutFixture(),messages=[];let cleared=0;a.context.pendingFiles=async()=>[{key:'receipt'}];a.context.confirm=text=>{messages.push(text);return false};a.context.clearReadCache=async()=>cleared++;await a.logout();assert.equal(cleared,0);assert.match(messages[0],/1 个附件/);a.context.confirm=()=>true;await a.logout();assert.equal(cleared,1);assert.equal(a.run('state.token'),'');assert.equal(a.run('state.user'),null);assert.deepEqual(a.removed,['ledger_token','ledger_uid']);
});

test('sync shortcut remains disabled until both initialization and book loading finish',()=>{
 const a=app();a.run('state.initializing=true;setBookLoading(false)');assert.equal(a.element('#syncQueue').disabled,true);a.run('state.initializing=false;setBookLoading(true)');assert.equal(a.element('#syncQueue').disabled,true);a.run('setBookLoading(false)');assert.equal(a.element('#syncQueue').disabled,false);
});

test('complete filtered reads retain every row past 500 and 1000',async()=>{
 const a=app(),calls=[],rows=Array.from({length:1203},(_,id)=>({id}));
 a.request(path=>{const u=new URL('http://qa'+path);calls.push(u);const offset=Number(u.searchParams.get('offset'));return rowResult(rows.slice(offset,offset+500),rows.length)});
 const all=await a.run("getRows('Fund',{FundTypeID:1})");
 assert.equal(all.length,1203);assert.equal(new Set(all.map(r=>r.id)).size,1203);
 assert.deepEqual(calls.map(u=>u.searchParams.get('offset')),['0','500','1000']);assert.ok(calls.every(u=>u.searchParams.get('filter.FundTypeID')==='1'));
});
test('a book switch during pagination never reads the next page from another book',async()=>{
 const a=app(),pending=deferred(),calls=[];a.request(path=>{calls.push(path);return pending.promise});
 const read=a.run("allCatalogRows('Fund')");a.run("state.book={id:'B'};state.bookEpoch++");pending.resolve(rowResult([{id:1}],501));
 await assert.rejects(read,{name:'SupersededReadError'});assert.equal(calls.length,1);assert.ok(calls[0].startsWith('/books/A/'));
});
test('a changed count, missing page or repeated primary key fails explicitly',async()=>{
 for(const mode of ['count','empty','duplicate']){
  const a=app();let page=0;a.request(()=>++page===1?rowResult([{id:1}],2):rowResult(mode==='empty'?[]:[{id:mode==='duplicate'?1:2}],mode==='count'?3:2));
  await assert.rejects(a.run("allCatalogRows('Fund')"),/资料在读取时发生变化/);
 }
});
test('preload bounds concurrent reads and publishes one complete reference set',async()=>{
 const a=app();let active=0,max=0;a.run("state.refs={old:true}");a.request(async path=>{active++;max=Math.max(max,active);assert.equal(a.run('state.refs.old'),true);await new Promise(r=>setTimeout(r,1));active--;return rowResult([{id:path.split('/').pop().split('?')[0]}])});
 assert.equal(await a.run('preload()'),true);assert.ok(max<=4);assert.equal(a.run('Object.keys(state.refs).length'),32);assert.equal(a.run('state.refs.old'),undefined);
 assert.equal(a.run('state.refs.BankFinanc[0].id'),'BankFinanc');assert.equal(a.run('state.refs.MoneyFund[0].id'),'MoneyFund');
});
test('one failed reference table preserves the prior references and reports its name',async()=>{
 const a=app();a.run("state.refs={old:true}");a.request(path=>{if(path.includes('/rows/Fund?'))throw Error('读取失败');return rowResult([])});
 await assert.rejects(a.run('preload()'),/基金档案.*读取失败/);assert.equal(a.run('state.refs.old'),true);
});
test('a newer preload wins even when the older response arrives last',async()=>{
 const a=app(),pending=deferred();let old=true;a.request(path=>path.includes('/rows/Account?')&&old?pending.promise:rowResult([{id:'new'}]));
 const before=a.run('preload()');old=false;assert.equal(await a.run('preload()'),true);pending.resolve(rowResult([{id:'old'}]));
 assert.equal(await before,false);assert.equal(a.run('state.refs.Account[0].id'),'new');
});
test('dashboard requests cannot overwrite a later month, page, book or login',async()=>{
 for(const change of ["state.start='2026-02-01';state.end='2026-02-28'","state.module='accounts'","state.book={id:'B'};state.bookEpoch++","state.token='another-user'","state.renderRevision++"]){
  const a=app(),pending=deferred();a.request(()=>pending.promise);const before=a.run('modernData()');a.run(change);pending.resolve({marker:'old'});
  assert.equal(await before,null);assert.equal(a.run('state.dashboard'),undefined);
 }
 const a=app(),pending=deferred();let old=true;a.request(()=>old?pending.promise:{marker:'new'});const before=a.run('modernData()');old=false;await a.run('modernData()');pending.resolve({marker:'old'});assert.equal(await before,null);assert.equal(a.run('state.dashboard.marker'),'new');
});
test('switching A to B to A discards the first A response',async()=>{
 const a=app(),pending=deferred();a.request(()=>pending.promise);const before=a.run('loadWorkflowLibrary()');a.run("state.bookEpoch+=2");pending.resolve({workflows:[{kind:'stale',name:'old'}],transaction_types:[]});await before;assert.equal(a.run('state.workflows'),undefined);
});
test('the latest book selection and navigation win overlapping initializations',async()=>{
 const a=app(),pending=deferred();let count=0;a.run("render=async function(){state.rendered=state.book.id+':'+state.module}");a.request(path=>{
  if(path==='/books')return ++count===1?pending.promise:[{id:'A',engine:'pixiu',name:'A',role:'owner'},{id:'B',engine:'pixiu',name:'B',role:'owner'}];
  if(path.endsWith('/objects'))return {objects:[]};if(path.endsWith('/workflows'))return {workflows:[],transaction_types:[]};return rowResult([{id:'B'}]);
 });
 const before=a.run("loadBooks('A')"),after=a.run("loadBooks('B')");a.run("state.module='accounts'");await after;pending.resolve([{id:'A',engine:'pixiu',name:'A',role:'owner'}]);await before;
 assert.equal(a.run('state.book.id'),'B');assert.equal(a.run('state.rendered'),'B:accounts');assert.equal(a.run('state.refs.Account[0].id'),'B');assert.equal(a.run('state.bookLoading'),false);
});
test('failed initialization blocks editing and offers retry instead of an empty book',async()=>{
 const a=app();a.request(path=>{if(path==='/books')return [{id:'A',engine:'pixiu',name:'A',role:'owner'}];if(path.endsWith('/objects'))return {objects:[]};if(path.endsWith('/workflows'))return {workflows:[],transaction_types:[]};throw Error('连接中断')});
 await a.run("loadBooks('A')");assert.equal(a.run('writable()'),false);assert.match(a.element('#page').innerHTML,/重新加载账本/);assert.match(a.run('state.bookLoadError'),/连接中断/);
});
test('login startup restores the user cached book instead of another session current book',async()=>{
 const a=app(),storage=new Map([['richme-startup:current',JSON.stringify({lastBook:'B',openLastBook:false})]]);
 a.context.localStorage={getItem:key=>storage.get(key)||null,setItem:(key,value)=>storage.set(key,value)};
 a.run("state.user.id='current';state.book={id:'A',engine:'pixiu'};render=async function(){}");
 a.request(path=>{if(path==='/books')return [{id:'A',engine:'pixiu',name:'A',role:'owner'},{id:'B',engine:'pixiu',name:'B',role:'owner'}];if(path.endsWith('/objects'))return {objects:[]};if(path.endsWith('/workflows'))return {workflows:[],transaction_types:[]};return rowResult([])});
 await a.run('loadBooks(undefined,{startup:true})');assert.equal(a.run('state.book.id'),'B');assert.equal(JSON.parse(storage.get('richme-startup:current')).lastBook,'B');
 await a.run("loadBooks('A')");assert.equal(a.run('state.book.id'),'A');assert.equal(JSON.parse(storage.get('richme-startup:current')).lastBook,'A');
 a.run("state.book={id:'B',engine:'pixiu'}");await a.run('loadBooks(undefined,{startup:true})');assert.equal(a.run('state.book.id'),'A');
 storage.set('richme-startup:current',JSON.stringify({lastBook:'removed'}));await a.run('loadBooks(undefined,{startup:true})');assert.equal(a.run('state.book.id'),'A');
});
test('account navigation opens the workspace while explicit management remains a separate destination',async()=>{
 const a=app(),calls=[];a.context.document.body=a.element('body');a.context.activeNavigation=()=> 'accounts';
 a.context.renderAccountStart=async()=>calls.push('workspace');a.context.renderAccountsHome=async()=>calls.push('management');
 await a.context.modernNavigate('accounts');assert.deepEqual(calls,['workspace']);
 await a.context.modernNavigate('accounts','management');assert.deepEqual(calls,['workspace','management']);
 await a.element('#nav').onclick({target:{closest:()=>({dataset:{module:'accounts'}})}});assert.deepEqual(calls,['workspace','management','workspace']);
});

function offlineApp(){
 const a=app(),records=new Map();a.context.document.body=a.element('body');
 Object.assign(a.context,{structuredClone,navigator:{onLine:false},fetch:async()=>{throw new TypeError('offline')}});
 a.context.sessionStorage.getItem=key=>key==='ledger_uid'?'qa-user':null;
 vm.runInContext(source('offline-read-cache.js')+'\n'+source('offline.js'),a.context);
 // These catalog behavior tests use the in-memory record adapter; transaction races use fake-indexeddb separately.
 a.context.saveOfflineRead=async(context,path,data)=>{await a.context.localRecords('reads','put',{key:context.user+':'+path,user:context.user,data,at:context.at})};
 a.context.localRecords=async(store,action,value)=>{
  const key=store+':'+(typeof value==='string'?value:value?.key);
  if(action==='put')records.set(key,value);if(action==='get')return records.get(key);if(action==='all')return [...records].filter(([key])=>key.startsWith(store+':')).map(([,row])=>row);if(action==='delete')records.delete(key);
 };
 return {...a,records};
}
test('complete cached catalogs remain complete while offline and include local edits',async()=>{
 const a=offlineApp();
 a.context.rows=Array.from({length:1203},(_,id)=>({id,TagName:'标签 '+id}));
 await a.run("rememberCompleteCatalog('/books/A/native','Tag',{rows,total:rows.length,offset:0,columns:[{name:'id',pk:1}]})");
 a.records.set('pending:qa-user:change',{key:'qa-user:change',user:'qa-user',path:'/books/A/native/catalog/Tag/1202',method:'PATCH',body:{fields:{TagName:'末页修改'}},created:1});
 const all=await a.run("allCatalogRows('Tag')");assert.equal(all.length,1203);assert.equal(all.at(-1).TagName,'末页修改');
});
test('older partial page caches preserve their totals and load all cached pages offline',async()=>{
 const a=offlineApp();
 for(let offset=0;offset<1203;offset+=500){const rows=Array.from({length:Math.min(500,1203-offset)},(_,id)=>({id:id+offset})),key='qa-user:/books/A/native/rows/Tag?limit=500&offset='+offset;a.records.set('reads:'+key,{key,user:'qa-user',data:rowResult(rows,1203)})}
 const all=await a.run("allCatalogRows('Tag')");assert.equal(all.length,1203);assert.equal(all.at(-1).id,1202);
});
test('an incomplete offline cache reports missing data instead of truncating to 500',async()=>{
 const a=offlineApp(),key='qa-user:/books/A/native/rows/Tag?limit=500&offset=0';a.records.set('reads:'+key,{key,user:'qa-user',data:rowResult(Array.from({length:500},(_,id)=>({id})),1203)});
 await assert.rejects(a.run("allCatalogRows('Tag')"),/暂时无法连接服务器/);
});
test('downloaded offline books expose the full debt contract detail',async()=>{
 const a=offlineApp();a.records.set('snapshots:qa-user:A',{key:'qa-user:A',user:'qa-user',data:{objects:{},extras:{'/contracts':[{id:'custom-loan',name:'合同',lines:[{period:1,principal:'100.00'}]}]}}});
 const detail=await a.run("readOfflineSnapshot('/books/A/native/contracts/custom-loan')");assert.equal(detail.lines[0].principal,'100.00');assert.equal(detail.name,'合同');
});


test('offline debt adjustment history is distinct from its contract detail',async()=>{
 const a=offlineApp();a.records.set('snapshots:qa-user:A',{key:'qa-user:A',user:'qa-user',data:{objects:{},extras:{'/contracts':[{id:'loan',name:'合同'}],'/contracts/loan/replans':{replans:[{revision:3,early_total:205}]}}}});
 const history=await a.run("readOfflineSnapshot('/books/A/native/contracts/loan/replans')");assert.equal(history.replans[0].early_total,205);
 const detail=await a.run("readOfflineSnapshot('/books/A/native/contracts/loan')");assert.equal(detail.name,'合同');
});

test('offline tags use complete downloaded rows and merge pending edits',async()=>{
 const a=offlineApp(),rows=Array.from({length:1203},(_,i)=>({TagID:String(i),TagName:'标签'+i,TagGroupID:''}));
 a.records.set('snapshots:qa-user:A',{key:'qa-user:A',user:'qa-user',data:{objects:{Tag:{rows,total:1203,columns:[{name:'TagID',pk:1}]},TagGroup:{rows:[],total:0,columns:[{name:'TagGroupID',pk:1}]}}}});
 a.records.set('pending:qa-user:tag-edit',{key:'qa-user:tag-edit',user:'qa-user',path:'/books/A/native/catalog/Tag/1202',method:'PATCH',body:{fields:{TagName:'末页离线修改'}},created:1});
 const read=await a.run("readOfflineSnapshot('/books/A/native/tags')");assert.equal(read.rows.length,1203);assert.equal(read.rows.at(-1).TagName,'末页离线修改');assert.equal(read.rows.at(-1).pending,true);assert.equal(read.groups[0].TagGroupName,'未分组');assert.equal(read.etag,'');assert.equal(read.offline,true);
});

test('offline category workspace retains complete data and pending parent changes',async()=>{
 const a=offlineApp(),rows=Array.from({length:515},(_,i)=>({SubjectID:String(i),SubjectName:'分类'+i,SubjectFID:'old'}));
 a.records.set('snapshots:qa-user:A',{key:'qa-user:A',user:'qa-user',data:{objects:{Subject:{rows,total:515,columns:[{name:'SubjectID',pk:1}]}}}});
 a.records.set('pending:qa-user:category',{key:'qa-user:category',user:'qa-user',path:'/books/A/native/catalog/Subject/514',method:'PATCH',body:{fields:{SubjectFID:'new-parent'}},created:1});
 const read=await a.run("readOfflineSnapshot('/books/A/native/categories')");assert.equal(read.rows.length,515);assert.equal(read.rows.at(-1).SubjectFID,'new-parent');assert.equal(read.etag,'');assert.equal(read.offline,true);
});

test('offline fund NAV history retains full data and marks unresolved duplicates and pending edits',async()=>{
 const a=offlineApp(),fund={FundID:'F',FundCode:'000001',FundName:'合成'},rows=Array.from({length:515},(_,i)=>({FundPriceID:'price'+i,FundID:'F',ChangeDate:new Date(Date.UTC(2024,0,i+1)).toISOString().slice(0,10),Price:i+1}));rows.push({FundPriceID:'legacy',FundID:'F',ChangeDate:rows[0].ChangeDate,Price:9});
 a.records.set('snapshots:qa-user:A',{key:'qa-user:A',at:10,data:{objects:{Fund:{rows:[fund]},FundPrice:{rows}}}});
 a.records.set('pending:p',{key:'p',user:'qa-user',path:'/books/A/native/catalog/FundPrice/price514',method:'PATCH',body:{fields:{Price:7}},created:1});
 const view=await a.run("offlineAPI('/books/A/native/funds/F/nav-workspace','GET',undefined,{})");assert.equal(view.rows.length,516);const edited=view.rows.find(r=>r.FundPriceID==='price514');assert.equal(edited.Price,7);assert.equal(edited.pending,true);assert.equal(edited.effective,null);assert.equal(view.rows.find(r=>r.FundPriceID==='legacy').effective,null);assert.equal(view.etag,'');
 const cached={fund,rows:rows.map(r=>({...r,effective:r.FundPriceID==='legacy'?1:r.FundPriceID==='price0'?0:1,date_count:r.ChangeDate===rows[0].ChangeDate?2:1}))};cached.rows.sort((x,y)=>y.ChangeDate.localeCompare(x.ChangeDate)||(x.FundPriceID==='legacy'?-1:1));a.records.set('reads:qa-user:/books/A/native/funds/F/nav-workspace',{key:'qa-user:/books/A/native/funds/F/nav-workspace',at:20,data:cached});
 const newer=await a.run("offlineAPI('/books/A/native/funds/F/nav-workspace','GET',undefined,{})");assert.equal(newer.rows.find(r=>r.FundPriceID==='legacy').effective,1);assert.equal(newer.rows.find(r=>r.FundPriceID==='price0').effective,0);
});

test('offline investment histories preserve currencies, complete rows and pending edits',async()=>{
 for(const [family,table,key,priceTable]of [['security','Bond','BondID','BondPrice'],['metal','MetalProduct','MetalProductID','MetalProductPrice'],['crypto','Crypto','CryptoID','CryptoPrice']]){
  const a=offlineApp(),pk=priceTable+'ID',product={[key]:'P'},rows=Array.from({length:515},(_,i)=>({[pk]:'price'+i,[key]:'P',ChangeDate:new Date(Date.UTC(2024,0,i+1)).toISOString().slice(0,10),Price:i+1,...(family==='crypto'?{CurrencyCode:i%2?'USD':'CNY'}:{})}));rows.push({...rows[0],[pk]:'legacy'});
  a.records.set('snapshots:qa-user:A',{key:'qa-user:A',at:10,data:{objects:{[table]:{rows:[product]},[priceTable]:{rows}}}});
  a.records.set('pending:p',{key:'p',user:'qa-user',path:'/books/A/native/catalog/'+priceTable+'/price514',method:'PATCH',body:{fields:{Price:7}},created:1});
  const path='/books/A/native/prices/'+family+'/P/workspace',view=await a.run(`offlineAPI('${path}','GET',undefined,{})`);assert.equal(view.rows.length,516);assert.equal(view.rows.find(r=>r[pk]==='price514').Price,7);assert.equal(view.rows.find(r=>r[pk]==='price514').pending,true);assert.equal(view.rows.find(r=>r[pk]==='legacy').effective,null);if(family==='crypto')assert.equal(view.rows.find(r=>r[pk]==='price1').CurrencyCode,'USD');
  const cached={product,rows:rows.map(r=>({...r,effective:r[pk]==='legacy'?1:r[pk]==='price0'?0:1,date_count:r.ChangeDate===rows[0].ChangeDate?2:1}))};cached.rows.sort((x,y)=>y.ChangeDate.localeCompare(x.ChangeDate)||(x[pk]==='legacy'?-1:1));a.records.set('reads:qa-user:'+path,{key:'qa-user:'+path,at:20,data:cached});
  const newer=await a.run(`offlineAPI('${path}','GET',undefined,{})`);assert.equal(newer.rows.find(r=>r[pk]==='legacy').effective,1);assert.equal(newer.rows.find(r=>r[pk]==='price0').effective,0);assert.equal(newer.rows.find(r=>r[pk]==='price514').effective,null);
 }
});

test('startup ledger preference applies after complete reads and respects newer navigation',async()=>{
 for(const navigate of [false,true]){const a=app(),pending=deferred(),storage=new Map([['richme-view:undefined:A',JSON.stringify({openLedger:true,lastLedger:'wallet'})]]);a.context.localStorage={getItem:key=>storage.get(key)||null,setItem:(key,value)=>storage.set(key,value)};a.run("render=async function(){state.rendered=state.module+':'+state.accountID}");a.request(path=>{if(path==='/books')return [{id:'A',engine:'pixiu',name:'A',role:'owner'}];if(path.endsWith('/objects'))return pending.promise;if(path.endsWith('/workflows'))return {workflows:[],transaction_types:[]};if(path.includes('/rows/Account?'))return rowResult([{AccountID:'wallet',AccountTypeID:1,AccountName:'wallet',SortID:1}]);return rowResult([])});const loading=a.run("loadBooks('A')");await Promise.resolve();if(navigate)a.run("state.module='settings';state.renderRevision++");pending.resolve({objects:[]});await loading;assert.equal(a.run('state.module'),navigate?'settings':'accountDetail');assert.equal(a.run('state.accountID'),navigate?'':'wallet')}
});

test('workflow feature flags are scoped to the current server response and older servers clear them',async()=>{
 const a=app();a.request(()=>({workflows:[],transaction_types:[],features:{planned_assets:true}}));await a.run('loadWorkflowLibrary()');assert.equal(a.run('state.workflowFeatures.planned_assets'),true);
 a.request(()=>({workflows:[],transaction_types:[]}));await a.run('loadWorkflowLibrary()');assert.equal(a.run('state.workflowFeatures.planned_assets'),undefined);
});
