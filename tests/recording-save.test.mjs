import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

const source=readFileSync(new URL('../web/recording.js',import.meta.url),'utf8');
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve}};
function harness(){
 const nodes=new Map(),events=[],state={book:{id:'book'},token:'session',module:'accounts',refs:{Account:[{AccountID:'cash',AccountTypeID:1}],Tag:[]},workflows:[]};
 const node=selector=>{if(!nodes.has(selector))nodes.set(selector,{textContent:'',innerHTML:'',isConnected:true,classList:{add(){}},querySelectorAll(){return []},querySelector(){return null},focus(){}});return nodes.get(selector)};
 const buttons=[{disabled:false},{disabled:false}],modal=node('#modal');modal.open=true;modal.close=()=>{modal.open=false;events.push(['close',state.balance])};
 const form=node('#modalForm');form.elements=Object.fromEntries(Object.entries({kind:'balance',account_id:'cash',amount:'50',date:'2026-12-06',time:'00:00:00',remark:''}).map(([name,value])=>[name,{value,disabled:false,focus(){}}]));
 form.querySelectorAll=selector=>selector==='.modal-buttons button'?buttons:selector.startsWith('input,select')?Object.values(form.elements):[];
 class FormData {constructor(f){this.values=Object.fromEntries(Object.entries(f.elements).map(([k,v])=>[k,v.value]))}get(k){return this.values[k]??null}has(k){return k in this.values}getAll(k){return k in this.values?[this.values[k]]:[]}*[Symbol.iterator](){yield*Object.entries(this.values)}}
 const scope=vm.createContext({state,FormData,File:class{},console,events,
  document:{querySelector:selector=>selector==='.workflow-item'?null:node(selector),querySelectorAll:()=>[],addEventListener(){}},$:node,crypto:{randomUUID:()=> 'request-once'},
  bookReadContext:()=>{const id=state.book.id;return {current:()=>state.book.id===id}},
  writable:()=>true,interactionPrefs:()=>({}),recordingPreferences:()=>({showTime:false}),operationNames:{balance:'余额调整'},
  today:()=> '2026-12-06',recordingTimeValue:()=> '00:00:00',esc:String,input:()=>'',select:()=>'',opt:()=>'',accountOptions:()=>'',
  dialog:()=>{modal.open=true;events.push(['open',state.balance])},notice:message=>events.push(['notice',message]),
  bindRecordMemos(){},configureAdvancedRecording(){},configurePixiuForm(){},enhanceAccountSelects(){},enhanceRecordPickers(){},bindRecordingSubmitDefault(){},recordingSaveButtons:()=>'',
  validateRecordChoices(){},collectAdvancedOperation:op=>op,rememberChoice(){},rememberRecordedCategory(){},recordingNextDefaults:op=>({...op,amount:''}),
  api:async()=>{events.push(['write']);return {id:'saved'}},native:()=> '/books/book/native',
  preload:async()=>{state.balance=50;events.push(['preload'])},render:async()=>{events.push(['render',state.balance])}
 });
 vm.runInContext(source,scope);
 return {scope,state,events,node,form,modal,buttons,open:()=>scope.openRecordForm(null,{kind:'balance',defaults:{account_id:'cash',amount:'50'}}),submit:(value='close')=>form.onsubmit({preventDefault(){},submitter:{value}})};
}

test('saving keeps the form locked until current balances have finished refreshing',async()=>{
 const h=harness(),read=deferred(),started=deferred();h.scope.preload=async()=>{started.resolve();await read.promise;h.state.balance=50};await h.open();
 const saving=h.submit();await started.promise;
 assert.equal(h.modal.open,true);assert.equal(h.state.recordBusy,true);assert.ok(h.buttons.every(b=>b.disabled));assert.match(h.node('#recordSaveStatus').textContent,/正在刷新账本/);
 assert.equal(await h.state.recordCloseGuard(),false);await h.submit();assert.equal(h.events.filter(e=>e[0]==='write').length,1);
 read.resolve();await saving;assert.equal(h.modal.open,false);assert.deepEqual(h.events.find(e=>e[0]==='close'),['close',50]);assert.equal(h.state.recordBusy,false);
});

test('a failed refresh retains the committed record and retries reads without writing twice',async()=>{
 const h=harness();let attempt=0;h.scope.preload=async()=>{if(++attempt===1)throw Error('连接中断');h.state.balance=50};await h.open();await h.submit();
 assert.equal(h.modal.open,true);assert.match(h.node('#modalError').textContent,/账目已保存.*连接中断/);assert.match(h.node('#recordSaveStatus').textContent,/不会重复记账/);
 await h.submit();assert.equal(h.modal.open,false);assert.equal(h.events.filter(e=>e[0]==='write').length,1);assert.equal(attempt,2);
});

test('save and continue opens the next form with the refreshed reference state',async()=>{
 const h=harness();await h.open();await h.submit('continue');assert.equal(h.modal.open,true);assert.equal(h.events.filter(e=>e[0]==='open').length,2);assert.deepEqual(h.events.filter(e=>e[0]==='open').at(-1),['open',50]);assert.equal(h.events.filter(e=>e[0]==='write').length,1);
});

test('a form from an earlier book cannot submit into the newly selected book',async()=>{
 const h=harness();await h.open();h.state.book={id:'another'};await h.submit();assert.equal(h.events.filter(e=>e[0]==='write').length,0);
});

test('a saved response arriving after a book switch cannot refresh or close the new workspace',async()=>{
 const h=harness(),reply=deferred();h.scope.api=async()=>{h.events.push(['write']);return reply.promise};await h.open();const saving=h.submit();h.state.book={id:'another'};reply.resolve({id:'saved-in-original-book'});await saving;
 assert.equal(h.events.filter(e=>e[0]==='preload'||e[0]==='render'||e[0]==='close').length,0);assert.equal(h.events.filter(e=>e[0]==='write').length,1);
});
