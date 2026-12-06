import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {randomUUID} from 'node:crypto';
const source=readFileSync(new URL('../web/fund-nav-refresh.js',import.meta.url),'utf8');
const funds=[{FundID:'F1',FundCode:'000001',FundName:'一'},{FundID:'F2',FundCode:'000002',FundName:'二'}];
const preview=(id,rows=[{date:'2025-01-01',price:1.23,action:'insert'}])=>({id:'preview-'+id,fund:funds.find(f=>f.FundID===id),source:'eastmoney_published_nav',kind:'published',records:rows.length,inserted:rows.filter(r=>r.action==='insert').length,updated:rows.filter(r=>r.action==='update').length,unchanged:rows.filter(r=>r.action==='unchanged').length,rows,fetched_at:'2026-12-06T00:00:00Z',expires_at:'2026-12-06T00:10:00Z'});
function harness({storage=new Map(),user='alice',book='A'}={}){
 let current=true,request=async(path,method,body)=>body.action==='preview'?preview(path.split('/').at(-2)):{records:1,inserted:1,updated:0,unchanged:0};const calls=[],context={root:'/books/'+book+'/native',current:()=>current},scope=vm.createContext({state:{user:{id:user}},crypto:{randomUUID},SupersededReadError:class extends Error{constructor(){super('superseded');this.name='SupersededReadError'}},offlineUser:()=>user,sessionStorage:{getItem:key=>storage.get(key)||null,setItem:(key,value)=>storage.set(key,value),removeItem:key=>storage.delete(key)},api:async(path,method,body)=>{calls.push({path,method,body:structuredClone(body)});return request(path,method,body)}});
 vm.runInContext(source+'\nglobalThis.ReviewSession=FundNAVReviewSession',scope);
 return {scope,context,calls,storage,session:new scope.ReviewSession(context,funds),request:fn=>request=fn,switchBook(){current=false}};
}

test('fetching a NAV preview performs no apply and keeps all history rows for review and export',async()=>{
 const h=harness(),rows=Array.from({length:1203},(_,i)=>({date:new Date(Date.UTC(2020,0,i+1)).toISOString().slice(0,10),price:i+1,action:i%2?'unchanged':'update',previous:i}));h.request(async()=>preview('F1',rows));await h.session.fetchOne('F1');assert.equal(h.calls.length,1);assert.equal(h.calls[0].body.action,'preview');assert.equal(h.session.ready(['F1']),true);assert.equal(h.session.ready(['F1','F2']),false);assert.equal(h.scope.fundNAVReviewRows(h.session.jobs.get('F1').preview,{}).length,1203);assert.equal(h.scope.fundNAVReviewRows(h.session.jobs.get('F1').preview,{changed:true}).length,602);assert.equal(h.scope.fundNAVReviewRows(h.session.jobs.get('F1').preview,{start:rows.at(-1).date}).length,1);
});

for(const status of [500,502,503,504])test('an uncertain NAV save survives refreshing the page and repeats the same confirmation: '+status,async()=>{
 const storage=new Map(),first=harness({storage});await first.session.fetchOne('F1');let committed=false,price=1.23;first.request(async()=>{committed=true;throw Object.assign(Error('response lost'),{status})});await assert.rejects(first.session.saveOne('F1'));assert.equal(committed,true);const original=first.calls.at(-1);assert.ok(first.session.jobs.get('F1').attempted);await assert.rejects(first.session.fetchOne('F1'),/先核对原请求/);price=9.99;
 const second=harness({storage});second.request(async()=>({records:1,inserted:1,updated:0,unchanged:0,replayed:true}));assert.equal(second.session.ready(['F1']),true);await second.session.saveOne('F1');assert.deepEqual(second.calls[0],original);assert.equal(price,9.99);assert.equal(storage.size,0);assert.equal(second.session.jobs.get('F1').committed,true);
});

test('an uncertain save stops later funds and every retry keeps its original request body',async()=>{
 const h=harness();await h.session.fetchOne('F1');await h.session.fetchOne('F2');h.request(async()=>{throw TypeError('offline')});const result=await h.scope.runFundNAVReview(h.session,'save',['F1','F2'],()=>{});assert.equal(result.processed,1);assert.equal(result.uncertain,true);assert.ok(h.session.jobs.get('F1').attempted);assert.equal(h.session.jobs.get('F2').attempted,undefined);const original=h.calls.at(-1);await assert.rejects(h.session.saveOne('F1'));assert.deepEqual(h.calls.at(-1),original);
});

test('storage failure blocks a new save before sending it',async()=>{
 const h=harness();await h.session.fetchOne('F1');h.scope.sessionStorage.setItem=()=>{throw Error('quota full')};const count=h.calls.length;await assert.rejects(h.session.saveOne('F1'),/检查设备存储/);assert.equal(h.calls.length,count);assert.equal(h.session.jobs.get('F1').attempted,null);assert.equal(h.session.ready(['F1']),true);
});

test('a definitive conflict requires a new preview and a committed result is never applied again',async()=>{
 const h=harness();await h.session.fetchOne('F1');h.request(async()=>{throw Object.assign(Error('conflict'),{status:409})});await assert.rejects(h.session.saveOne('F1'));assert.equal(h.storage.size,0);assert.equal(h.session.ready(['F1']),false);await assert.rejects(h.session.saveOne('F1'),/先获取并核对/);
 h.request(async(path,method,body)=>body.action==='preview'?preview('F1'):{records:1,inserted:0,updated:1,unchanged:0});await h.session.fetchOne('F1');await h.session.saveOne('F1');const count=h.calls.length;await h.session.saveOne('F1');assert.equal(h.calls.length,count);
});

test('saved confirmations are isolated by account and book and malformed entries never become requests',async()=>{
 const storage=new Map(),a=harness({storage});await a.session.fetchOne('F1');a.request(async()=>{throw TypeError('offline')});await assert.rejects(a.session.saveOne('F1'));for(const options of [{user:'bob'},{book:'B'}]){const b=harness({storage,...options});assert.equal(b.session.ready(['F1']),false);await assert.rejects(b.session.saveOne('F1'),/先获取/);assert.equal(b.calls.length,0)}
 storage.set(a.session.storageKey,JSON.stringify([null,{fund_id:'F1',preview_id:{evil:true},request_id:'bad'}]));const b=harness({storage});assert.equal(b.session.ready(['F1']),false);assert.equal(b.calls.length,0);
});

test('stopping preview fetching preserves unfinished funds and switching books prevents later requests',async()=>{
 const h=harness();let stopped=false;const result=await h.scope.runFundNAVReview(h.session,'fetch',['F1','F2'],(_id,result)=>{if(result.processed)stopped=true},()=>stopped);assert.equal(result.processed,1);assert.ok(h.session.jobs.get('F1').preview);assert.equal(h.session.jobs.get('F2').preview,undefined);await h.scope.runFundNAVReview(h.session,'fetch',['F2'],()=>{});assert.ok(h.session.jobs.get('F2').preview);
 const other=harness();other.request(async()=>{other.switchBook();return preview('F1')});await other.scope.runFundNAVReview(other.session,'fetch',['F1','F2'],()=>{});assert.equal(other.calls.length,1);assert.equal(other.session.jobs.get('F1').preview,null);assert.ok(other.calls[0].path.startsWith('/books/A/'));
});

test('invalid preview identities, incomplete counts and invalid prices cannot enable save',async()=>{
 for(const mutate of [p=>p.fund=funds[1],p=>p.records=99,p=>p.rows[0].price=0,p=>p.source='html-error']){const h=harness();h.request(async()=>{const data=structuredClone(preview('F1'));mutate(data);return data});await assert.rejects(h.session.fetchOne('F1'),/核对结果不完整/);assert.equal(h.session.ready(['F1']),false);assert.equal(h.calls.length,1)}
});

test('review names and codes follow the confirmed server metadata when a fund changed before fetching',async()=>{
 const h=harness();h.request(async()=>({...preview('F1'),fund:{...funds[0],FundCode:'110022',FundName:'服务器更新名称'}}));await h.session.fetchOne('F1');assert.equal(h.session.jobs.get('F1').fund.FundCode,'110022');assert.equal(h.session.funds[0].FundName,'服务器更新名称');
});
