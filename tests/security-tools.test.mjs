import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
function fixture(){let id=0;const ctx=vm.createContext({state:{refs:{Bond:[]}},crypto:{randomUUID:()=>`request-${++id}`},pickerMatches:(_kind,row,query)=>[row.BondCode,row.BondName,row.BondNamePY].join(' ').toLowerCase().includes(query.toLowerCase())});for(const file of ['security-picker.js','security-quotes.js'])vm.runInContext(readFileSync(new URL('../web/'+file,import.meta.url),'utf8'),ctx);return ctx}
test('security search finds local codes, names and pinyin without selecting deleted products',()=>{
 const f=fixture();f.state.refs.Bond=[{BondID:'a',BondCode:'sh518680',BondName:'金ETF富国',BondNamePY:'JETFFG'},{BondID:'b',BondCode:'sh518680',BondName:'旧同码资料'},{BondID:'d',BondCode:'sh518680',BondName:'已删除',isDeleted:1}];
 assert.equal(f.securityPickerRows('518680').length,2);assert.equal(f.securityPickerRows('JETFFG')[0].BondID,'a');assert.equal(f.securityPickerRows('不存在').length,0);f.securityPickerRemember({BondID:'a',BondCode:'sh518680',BondName:'更正名称'});assert.equal(f.state.refs.Bond.length,3);assert.equal(f.securityPickerRows('更正名称')[0].BondID,'a');
});
test('market add retries an uncertain write but a confirmed add with failed read only rereads',async()=>{
 const f=fixture();let writes=0,reads=0;const body={symbol:'sh518680',etag:'snapshot',request_id:'same'},sent=[];
 const op=f.securityPickerSubmission(async()=>{sent.push(structuredClone(body));if(++writes===1)throw Error('response lost');return {id:'new'}},async id=>{if(++reads===1)throw Error('read failed');return {BondID:id,BondCode:'sh518680'}});
 await assert.rejects(op.submit(),/response lost/);await assert.rejects(op.submit(),/read failed/);const result=await op.submit();assert.deepEqual(sent[0],sent[1]);assert.equal(writes,2);assert.equal(reads,2);assert.equal(result.BondID,'new');
});
test('one-click quotes include short positions and exact small quantities, skip closed and duplicate products',()=>{
 const f=fixture(),rows=f.securityQuoteBatchRows([{object_id:'a',quantity_exact:'100.0000'},{object_id:'a',quantity:100},{object_id:'closed',quantity_exact:'-0.0000'},{object_id:'short',quantity:-2},{object_id:'tiny',quantity_exact:'0.00000001'},{}]);assert.deepEqual(Array.from(rows,r=>r.id),['a','short','tiny']);
});
test('batch updates all holdings, reports individual failures and retries only unfinished products',async()=>{
 const f=fixture(),rows=f.securityQuoteBatchRows([{object_id:'a',quantity:1},{object_id:'b',quantity:1},{object_id:'c',quantity:1}]),calls=[];let fail=true;
 const send=async(path,_method,body)=>{calls.push({path,body:structuredClone(body)});if(path.endsWith('/b')&&body.action==='preview'&&fail)throw Error('source unavailable');return body.action==='preview'?{id:path,quote:{price:12,currency:'CNY'}}:{unchanged:path.endsWith('/c')}};
 await f.runSecurityQuoteBatch(rows,{root:'/books/A/native',accountID:'account',current:()=>true,send});assert.deepEqual(Array.from(rows,r=>r.status),['saved','failed','unchanged']);fail=false;await f.runSecurityQuoteBatch(rows,{root:'/books/A/native',accountID:'account',current:()=>true,send});assert.ok(rows.every(r=>['saved','unchanged'].includes(r.status)));assert.equal(calls.filter(c=>c.path.endsWith('/a')).length,2);assert.equal(calls.filter(c=>c.path.endsWith('/c')).length,2);assert.ok(calls.every(c=>c.path.startsWith('/books/A/native/accounts/account/security-quotes/')));
});
test('unknown quote-save result retains the original request and never fetches a second preview on retry',async()=>{
 const f=fixture(),rows=f.securityQuoteBatchRows([{object_id:'a',quantity:1}]),calls=[];let saves=0;
 const send=async(_path,_method,body)=>{calls.push(structuredClone(body));if(body.action==='preview')return {id:'preview',quote:{price:1}};if(++saves===1)throw Error('response lost');return {replayed:true}};
 await f.runSecurityQuoteBatch(rows,{root:'/A',accountID:'account',current:()=>true,send});assert.equal(rows[0].status,'failed');assert.equal(rows[0].attempt.request_id,'request-1');await f.runSecurityQuoteBatch(rows,{root:'/A',accountID:'account',current:()=>true,send});assert.equal(rows[0].status,'saved');assert.equal(calls.length,3);assert.deepEqual(calls[1],calls[2]);
});
test('quote conflicts require a fresh preview; switching books while fetching cannot apply or fetch subsequent rows',async()=>{
 const f=fixture(),rows=f.securityQuoteBatchRows([{object_id:'a',quantity:1},{object_id:'b',quantity:1}]);let previews=0,apply=0,current=true;
 const send=async(_path,_method,body)=>{if(body.action==='preview'){previews++;return {id:'p'+previews,quote:{price:2}}}apply++;throw Object.assign(Error('conflict'),{status:409})};
 await f.runSecurityQuoteBatch(rows,{root:'/A',accountID:'account',current:()=>current,send});assert.ok(rows.every(r=>!r.attempt));assert.equal(apply,2);await f.runSecurityQuoteBatch(rows,{root:'/A',accountID:'account',current:()=>current,send:async()=>{current=false;return {id:'stale',quote:{price:2}}}});assert.equal(apply,2);assert.equal(previews,2);
});
