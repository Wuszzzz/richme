import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
function fixture(){
 const storage=new Map(),state={user:{id:'U'},book:{id:'B'},refs:{}};
 const ctx=vm.createContext({state,localStorage:{getItem:key=>storage.get(key)||null,setItem:(key,value)=>storage.set(key,value)}});
 for(const name of ['recording-preferences.js','number-format.js','security-account.js','workflows.js'])vm.runInContext(source(name),ctx);
 ctx.num=value=>ctx.formatDisplayNumber(value);
 return {ctx,state,storage,setGrouping:value=>storage.set('richme-view:U:B',JSON.stringify({numberGrouping:value}))};
}
test('number grouping matches the original three and four digit examples and rounding boundaries',()=>{
 const f=fixture(),samples=[[6666.66,'6,666.66','6666.66'],[88888.88,'88,888.88','8,8888.88'],[19491001,'19,491,001.00','1949,1001.00'],[-100000,'-100,000.00','-10,0000.00'],[0,'0.00','0.00']];
 for(const size of [3,4]){f.setGrouping(size);for(const [number,three,four] of samples)assert.equal(f.ctx.formatDisplayNumber(number,2,2),size===3?three:four)}
 assert.equal(f.ctx.formatDisplayNumber(9999.995,2,2),'1,0000.00');assert.equal(f.ctx.formatDisplayNumber(null),'—');assert.equal(f.ctx.formatDisplayNumber(Infinity),'—');
});
test('grouping preferences stay isolated by device account and book and survive last-ledger persistence',()=>{
 const f=fixture();assert.equal(f.ctx.numberGroupSize(),3);f.setGrouping(4);assert.equal(f.ctx.numberGroupSize(),4);f.ctx.rememberOpenedLedger('A');assert.equal(f.ctx.numberGroupSize(),4);f.state.book.id='C';assert.equal(f.ctx.numberGroupSize(),3);f.state.book.id='B';f.state.user.id='other';assert.equal(f.ctx.numberGroupSize(),3);f.state.user.id='U';assert.equal(f.ctx.numberGroupSize(),4);for(const invalid of ['4',0,99,null]){f.setGrouping(invalid);assert.equal(f.ctx.numberGroupSize(),3)}
});
test('exact twenty digit quantities keep every decimal while grouping changes and security precision stays fixed',()=>{
 const f=fixture(),raw='123456789012.12345678901234567890';f.setGrouping(4);assert.equal(f.ctx.exactNumber(raw),'1234,5678,9012.1234567890123456789');assert.equal(f.ctx.exactNumber('0.00000000000000000001'),'0.00000000000000000001');assert.equal(f.ctx.groupNumberText('-123456789.00000000000000000001'),'-1,2345,6789.00000000000000000001');assert.equal(f.ctx.securityDisplay(123456.123456,6),'12,3456.123456');assert.equal(raw,'123456789012.12345678901234567890');
 f.setGrouping(3);assert.equal(f.ctx.securityDisplay(123456.123456,6),'123,456.123456');assert.equal(f.ctx.formatDisplayNumber(123456.123456,4,4),'123,456.1235');
});
