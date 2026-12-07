import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/login-session.js',import.meta.url),'utf8');
const key='richme-session-v1',week=7*24*60*60*1000;
function page({shared=new Map(),session=new Map(),now=1000,blocked=false}={}){
 const storage=data=>({getItem:k=>data.get(k)??null,setItem:(k,v)=>data.set(k,String(v)),removeItem:k=>data.delete(k)});
 const events=new Map();let reloads=0;
 const local=blocked?{getItem(){throw Error('blocked')},setItem(){throw Error('blocked')},removeItem(){throw Error('blocked')}}:storage(shared);
 const ctx=vm.createContext({localStorage:local,sessionStorage:storage(session),Date:{now:()=>now},window:{addEventListener:(name,listener)=>events.set(name,listener)},location:{reload:()=>reloads++}});vm.runInContext(source,ctx);
 return {ctx,shared,session,events,get reloads(){return reloads},setTime:value=>now=value};
}
test('a new browser page restores the account and token after tab session storage is gone',()=>{
 const first=page();assert.equal(first.ctx.saveLoginSession('synthetic-token','alice'),true);
 const second=page({shared:first.shared});assert.equal(second.ctx.restoreLoginSession(),'synthetic-token');assert.equal(second.session.get('ledger_uid'),'alice');assert.equal(second.session.get('ledger_token'),'synthetic-token');
 assert.deepEqual(Object.keys(JSON.parse(first.shared.get(key))).sort(),['expires_at','token','user_id']);
});
test('restoring or verifying a session never extends its seven day lifetime',()=>{
 const p=page();p.ctx.saveLoginSession('token','alice');const expiry=JSON.parse(p.shared.get(key)).expires_at;assert.equal(expiry,1000+week);
 p.setTime(1000+week-1);p.ctx.restoreLoginSession();p.ctx.saveLoginSession('token','alice');assert.equal(JSON.parse(p.shared.get(key)).expires_at,expiry);
 p.setTime(expiry);assert.equal(p.ctx.restoreLoginSession(),'');assert.equal(p.shared.has(key),false);assert.equal(p.session.has('ledger_token'),false);assert.equal(p.session.has('ledger_uid'),false);
});
test('legacy tab sessions migrate once and credential rotation replaces the saved token and lifetime',()=>{
 const p=page({session:new Map([['ledger_token','old'],['ledger_uid','alice']])});assert.equal(p.ctx.restoreLoginSession(),'old');p.setTime(2000);p.ctx.saveLoginSession('replacement','alice');assert.equal(JSON.parse(p.shared.get(key)).expires_at,2000+week);
 const reopened=page({shared:p.shared});assert.equal(reopened.ctx.restoreLoginSession(),'replacement');
});
test('signing out clears both durable and tab credentials and an old response cannot remove a newer login',()=>{
 const p=page();p.ctx.saveLoginSession('old','alice');p.ctx.saveLoginSession('new','bob');p.ctx.clearLoginSession('old');assert.equal(p.ctx.restoreLoginSession(),'new');assert.equal(p.session.get('ledger_uid'),'bob');
 p.ctx.clearLoginSession('new');assert.equal(p.ctx.restoreLoginSession(),'');assert.equal(p.shared.has(key),false);assert.equal(p.session.size,0);
});
test('a sign-out in another tab clears the mirrored credentials before reloading',()=>{
 const p=page();p.ctx.saveLoginSession('token','alice');const previous=p.shared.get(key);p.shared.delete(key);p.events.get('storage')({key,newValue:null,oldValue:previous});assert.equal(p.reloads,1);assert.equal(p.session.size,0);
});
test('unrelated storage changes and a different account sign-out cannot interrupt this page',()=>{
 const p=page();p.ctx.saveLoginSession('token','alice');for(const event of [{key:'other',newValue:null,oldValue:'{}'},{key,newValue:'new',oldValue:'{}'},{key,newValue:null,oldValue:JSON.stringify({token:'another'})}])p.events.get('storage')(event);assert.equal(p.reloads,0);assert.equal(p.session.get('ledger_token'),'token');
});
test('unavailable persistent storage falls back to the current tab and malformed records do not crash startup',()=>{
 const blocked=page({blocked:true});assert.equal(blocked.ctx.saveLoginSession('token','alice'),false);assert.equal(blocked.ctx.restoreLoginSession(),'token');blocked.ctx.clearLoginSession('token');assert.equal(blocked.ctx.restoreLoginSession(),'');
 for(const raw of ['broken','null','[]',JSON.stringify({token:3,user_id:'bad',expires_at:9000})]){const p=page({shared:new Map([[key,raw]])});assert.equal(p.ctx.restoreLoginSession(),'')}
});
