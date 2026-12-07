import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
function harness(data=new Map()){const scope=vm.createContext({state:{user:{id:'U'},book:{id:'B'},refs:{}},localStorage:{getItem:key=>data.get(key)||null,setItem:(key,value)=>data.set(key,value)}});vm.runInContext(readFileSync(new URL('../web/recording-preferences.js',import.meta.url),'utf8'),scope);return {scope,data}}
test('startup honors explicit book choice, permitted remembered book and safe fallbacks',()=>{
 const {scope:s,data}=harness(),books=[{id:'legacy',engine:'basic'},{id:'A',engine:'pixiu'},{id:'B',engine:'pixiu'}];assert.equal(s.initialBookChoice(books).id,'A');data.set('richme-startup:U',JSON.stringify({openLastBook:true,lastBook:'B'}));assert.equal(s.initialBookChoice(books).id,'B');assert.equal(s.initialBookChoice(books,'A').id,'A');assert.equal(s.initialBookChoice(books.filter(b=>b.id!=='B')).id,'A');assert.equal(s.initialBookChoice([]),null);s.state.user.id='other';assert.equal(s.initialBookChoice(books).id,'A');
});
test('the last selected book survives a new page and no longer depends on the old opt-in switch',()=>{
 const {scope:s,data}=harness(),books=[{id:'A',engine:'pixiu'},{id:'B',engine:'pixiu'}];
 for(const openLastBook of [undefined,false,true]){
  data.set('richme-startup:U',JSON.stringify({lastBook:'B',openLastBook}));
  assert.equal(harness(data).scope.initialBookChoice(books).id,'B');
 }
 s.rememberOpenedBook('A');assert.equal(harness(data).scope.initialBookChoice(books).id,'A');
 s.rememberOpenedBook('B');const next=harness(data).scope;assert.equal(next.initialBookChoice([...books].reverse()).id,'B');assert.equal(next.initialBookChoice(books,'A').id,'A');
 assert.equal(next.initialBookChoice([{id:'A',engine:'pixiu'}]).id,'A');
});
test('last-book memory is isolated by login and tolerates unavailable or malformed local storage',()=>{
 const {scope:s,data}=harness(),books=[{id:'A',engine:'pixiu'},{id:'B',engine:'pixiu'}];s.rememberOpenedBook('B');
 s.state.user.id='other';assert.equal(s.initialBookChoice(books).id,'A');s.rememberOpenedBook('A');s.state.user.id='U';assert.equal(s.initialBookChoice(books).id,'B');
 for(const bad of ['{invalid','[]','null','{"lastBook":1}']){data.set('richme-startup:U',bad);assert.equal(s.initialBookChoice(books).id,'A')}
 s.localStorage.getItem=()=>{throw Error('denied')};s.localStorage.setItem=()=>{throw Error('denied')};assert.doesNotThrow(()=>s.rememberOpenedBook('B'));assert.equal(s.initialBookChoice(books).id,'A');
});
test('last ledger skips hidden, deleted, closed, system and cross-book accounts',()=>{
 const {scope:s}=harness(),rows=[{AccountID:'system',AccountTypeID:0},{AccountID:'deleted',AccountTypeID:1,isDeleted:1},{AccountID:'hidden',AccountTypeID:1,isHide:1},{AccountID:'closed',AccountTypeID:1,isWriteoff:1},{AccountID:'later',AccountName:'乙',AccountTypeID:1,SortID:2},{AccountID:'first',AccountName:'甲',AccountTypeID:1,SortID:1}];assert.equal(s.initialLedgerAccount(rows,{openLedger:true,lastLedger:'later'}).AccountID,'later');assert.equal(s.initialLedgerAccount(rows,{openLedger:true,lastLedger:'hidden'}).AccountID,'first');assert.equal(s.initialLedgerAccount(rows,{openLedger:true,lastLedger:'other-book'}).AccountID,'first');assert.equal(s.initialLedgerAccount(rows,{openLedger:false}),null);assert.equal(s.initialLedgerAccount(rows.slice(0,4),{openLedger:true}),null);
});
test('calendar headings and dates align at month boundaries for both start days',()=>{
 const {scope:s}=harness();assert.equal(s.calendarWeekdays(0)[0],'周日');assert.equal(s.calendarWeekdays(1)[0],'周一');assert.equal(s.calendarWeekdays(1)[6],'周日');for(const [year,month]of [[2026,11],[2028,1],[2026,1],[2027,0]])for(const start of [0,1]){const first=new Date(year,month,1-s.calendarFirstOffset(year,month,start));assert.equal(first.getDay(),start);const cells=Array.from({length:42},(_,i)=>new Date(year,month,1-s.calendarFirstOffset(year,month,start)+i));const inside=cells.filter(d=>d.getMonth()===month);assert.equal(inside.length,new Date(year,month+1,0).getDate());assert.equal(inside[0].getDate(),1)}assert.equal(s.calendarFirstOffset(2026,11,0),2);assert.equal(s.calendarFirstOffset(2026,11,1),1);
});
test('weekday presentation never changes raw transaction dates or user/book settings',()=>{
 const {scope:s,data}=harness();assert.equal(s.ledgerDisplayDate('2026-12-05',{weekdays:true}),'2026-12-05 周六');assert.equal(s.ledgerDisplayDate('2026-12-05',{weekdays:false}),'2026-12-05');assert.equal(s.ledgerDisplayDate('bad',{weekdays:true}),'bad');s.rememberOpenedLedger('A1');s.rememberOpenedBook('B');assert.equal(s.viewPreferences().lastLedger,'A1');s.state.book.id='C';assert.equal(s.viewPreferences().lastLedger,'');assert.equal(s.deviceViewPreferences().lastBook,'B');data.set('richme-view:U:C',JSON.stringify({lunar:false,weekStart:1,weekdays:true}));assert.equal(s.viewPreferences().lunar,false);assert.equal(s.viewPreferences().weekStart,1);
});
