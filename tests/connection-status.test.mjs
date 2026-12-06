import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/connection-status.js',import.meta.url),'utf8');
function harness(fetch=async()=>({ok:true,status:200,json:async()=>({status:'ok'})})){
 const state={token:'test-session',user:{id:'viewer'},book:{id:'first'},bookEpoch:1};
 const scope=vm.createContext({state,document:{querySelector:()=>null},fetch,AbortController,setTimeout,clearTimeout,Intl,Date});
 vm.runInContext(source,scope);return {scope,state};
}
const connected={health:'ok',checkedAt:1000,queueKnown:true,bookConfirmed:true};
test('synchronized status requires confirmed book reads, a current service check and readable pending records',()=>{
 const {scope}=harness(),present=s=>scope.walletConnectionPresentation(s,2000);
 assert.equal(present(connected).label,'已同步');
 assert.equal(present({...connected,bookConfirmed:false}).label,'已连接');
 assert.notEqual(present({...connected,fallback:true}).kind,'synced');
 assert.equal(present({...connected,queueError:true,queueKnown:false}).label,'同步状态待核对');
 assert.notEqual(scope.walletConnectionPresentation(connected,130000).kind,'synced');
 assert.notEqual(scope.walletConnectionPresentation(connected,999).kind,'synced');
 for(const health of ['unknown','error','down','checking'])assert.notEqual(present({...connected,health}).kind,'synced');
});
test('pending entries, attachments, conflicts and running synchronization never report completion',()=>{
 const {scope}=harness(),present=s=>scope.walletConnectionPresentation({...connected,...s},2000);
 assert.equal(present({pending:2,files:1}).label,'待同步 3 项');
 assert.equal(present({pending:2,conflicts:1}).label,'有 1 项需处理');
 assert.equal(present({pending:2,syncing:true}).label,'正在同步');
 assert.equal(present({loading:true}).label,'正在同步');
 assert.equal(present({authExpired:true}).label,'登录已过期');
 assert.equal(present({health:'down',pending:2}).detail,'本机有 2 项待同步');
});
test('stale health responses cannot change a different book or login session',async()=>{
 const calls=[],{scope,state}=harness((path,options)=>new Promise(resolve=>calls.push({path,options,resolve})));
 const first=scope.checkWalletConnection();state.book={id:'second'};state.bookEpoch++;
 const second=scope.checkWalletConnection();assert.equal(calls[1].path,'/readyz');assert.equal(calls[1].options.cache,'no-store');
 calls[1].resolve({ok:true,status:200,json:async()=>({status:'ok'})});await second;
 calls[0].resolve({ok:false,status:503,json:async()=>({status:'unavailable'})});await first;assert.equal(scope.walletConnectionSnapshot().health,'ok');
 const oldSession=scope.checkWalletConnection();state.token='next-session';scope.walletConnectionSnapshot();
 calls[2].resolve({ok:true,status:200,json:async()=>({status:'ok'})});await oldSession;assert.equal(scope.walletConnectionSnapshot().health,'unknown');
});
test('offline cache reads and obsolete request failures cannot become a database success',async()=>{
 const {scope,state}=harness();scope.isOfflineReadFallback=value=>!!value?.cached;
 scope.walletConnectionRequest('/books/first/native/objects','GET',state.token,'first',1,{cached:true});assert.equal(scope.walletConnectionSnapshot().fallback,true);
 scope.walletConnectionRequest('/books/first/native/objects','GET','old-session','first',1,null,Object.assign(Error('old'),{status:401}));assert.equal(scope.walletConnectionSnapshot().authExpired,undefined);
 scope.walletConnectionRequest('/books/first/native/objects','GET',state.token,'first',1,null,Object.assign(Error('expired'),{status:401}));assert.equal(scope.walletConnectionSnapshot().authExpired,true);
 scope.walletConnectionRequest('/books/first/native/objects','GET',state.token,'first',1,{});assert.equal(scope.walletConnectionSnapshot().authExpired,false);
});
test('unavailable or unsupported health checks retain an honest connection state',async()=>{
 for(const [fetch,expected]of [[async()=>{throw Error('offline')},'down'],[async()=>({ok:false,status:503,json:async()=>({status:'unavailable'})}),'error'],[async()=>({ok:false,status:404,json:async()=>null}),'unknown'],[async()=>({ok:true,status:200,json:async()=>{throw Error('bad response')}}),'unknown']]){
  const {scope}=harness(fetch);await scope.checkWalletConnection();assert.equal(scope.walletConnectionSnapshot().health,expected);assert.notEqual(scope.walletConnectionPresentation({...scope.walletConnectionSnapshot(),queueKnown:true,bookConfirmed:true}).kind,'synced');
 }
});
