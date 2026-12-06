import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const plain=value=>JSON.parse(JSON.stringify(value));
function harness(){
 const records=new Map(),modal={open:true},form={},dialogs=[],state={book:{id:'A',name:'当前账本'},books:[{id:'A',name:'甲账本'},{id:'B',name:'乙账本'}],refs:{},objects:[],token:'session'};
 const scope=vm.createContext({state,structuredClone,URL,URLSearchParams,sessionStorage:{getItem:()=> 'user'},$:selector=>selector==='#modal'?modal:form,esc:value=>String(value).replaceAll('<','&lt;').replaceAll('>','&gt;'),operationNames:{split:'多项收支',income:'收入',holding_adjust:'持仓调整',security_buy:'证券买入'},label:key=>({Account:'账户',Crypto:'数字货币',CryptoName:'产品名称',Currency:'币种',amount:'金额'})[key]||key,dialog:(...args)=>dialogs.push(args),notice(){},bookReadContext:()=>{const book=state.book.id,token=state.token;return {root:'/books/'+book+'/native',current:()=>book===state.book.id&&token===state.token}}});
 vm.runInContext(source('offline-read-cache.js')+'\n'+source('offline.js')+'\n'+source('sync-workspace.js'),scope);
 scope.localRecords=async(name,action,value)=>{const key=name+':'+(typeof value==='string'?value:value?.key);if(action==='get')return structuredClone(records.get(key));if(action==='all')return [...records].filter(([k])=>k.startsWith(name+':')).map(([,row])=>structuredClone(row));if(action==='put')records.set(key,structuredClone(value));if(action==='delete')records.delete(key)};
 return {scope,state,records,form,modal,dialogs};
}
const operation=(key,extra={})=>({key,user:'user',path:'/books/B/native/transactions',method:'POST',local_id:'local:'+key,body:{kind:'income',amount:'12.34',remark:''},created:1,...extra});

test('opening sync while the application is still loading does not capture incomplete book state',async()=>{
 for(const field of ['initializing','bookLoading']){const h=harness();h.state[field]=true;await h.scope.showSyncQueue();assert.equal(h.dialogs.length,0)}
});

test('queue workspace filters every saved operation and attachment and clamps pagination',()=>{
 const {scope}=harness(),items=Array.from({length:537},(_,i)=>({type:i%2?'operation':'file',entry:operation('p'+i,{created:i,path:'/books/'+(i%3?'A':'B')+'/native/transactions',file:{name:'发票 '+i},status:i===536?409:undefined})})),view={offset:520};
 assert.equal(scope.syncPageItems(scope.syncFilteredItems(items,view),view).length,17);assert.equal(scope.syncFilteredItems(items,{book:'B'}).length,179);assert.equal(scope.syncFilteredItems(items,{status:'conflict'}).length,1);assert.equal(scope.syncFilteredItems(items,{search:'发票 536'}).length,1);
 scope.syncPageItems(scope.syncFilteredItems(items,{status:'conflict'}),view);assert.equal(view.offset,0);
 assert.equal(scope.syncEntryStatus({entry:{attempted:true}}),'checking');assert.equal(scope.syncEntryStatus({entry:{error:'failure'}}),'error');assert.equal(scope.syncEntryStatus({entry:{}}),'queued');
});

test('pending transaction details retain exact money, nested splits, fees, statistics and escaped memos',()=>{
 const {scope}=harness(),row=operation('one',{attempted:true,body:{kind:'security_buy',account_id:'a',object_id:'bond',quantity:'1234567890.12345678',price:'0.00000001',amount:'90071992547409.93',fee:'0.05',security_fee_mode:'details',security_fees:{commission:'0.01',stamp:'0.02',transfer:'0.00',levy:'0.01',other:'0.01'},profit_treatment:'dilute_cost',include_in_reports:false,remark:'<草稿>',request_id:'private-request',product_revision:17,splits:[{kind:'income',category_id:'salary',amount:'12.34',tags:['tag']}],accounts:[{account_id:'cash',amount_in:'12.34',amount_out:'0.00'}]}});
 const html=scope.syncPendingDetailHTML(row,{Account:[{AccountID:'a',AccountName:'证券账户',Currency:'CNY'},{AccountID:'cash',AccountName:'钱包',Currency:'USD'}],Bond:[{BondID:'bond',BondName:'测试证券'}],Subject:[{SubjectID:'salary',SubjectName:'工资'}],Tag:[{TagID:'tag',TagName:'家庭'}]});
 for(const text of ['1234567890.12345678','90071992547409.93','0.00000001','佣金：0.01','印花税：0.02','盈亏处理','摊薄成本','计入收支统计','否','证券账户 · CNY','钱包 · USD','测试证券','工资','家庭','&lt;草稿&gt;'])assert.ok(html.includes(text),text);
 for(const text of ['[object Object]','private-request','product_revision','request_id','<草稿>'])assert.ok(!html.includes(text),text);
});

test('cross-book pending references use that book snapshot and its newer catalog cache',async()=>{
 const h=harness(),row=operation('one',{body:{kind:'holding_adjust',account_id:'a',object_id:'crypto',tags:['local:tag'],quantity:'0.00000000000000000001'}});
 h.state.refs.Account=[{AccountID:'a',AccountName:'错误的甲账户',Currency:'USD',AccountTypeID:8}];
 h.records.set('snapshots:user:B',{key:'user:B',user:'user',at:1,data:{objects:{Account:{rows:[{AccountID:'a',AccountName:'乙账户',Currency:'CNY',AccountTypeID:66}]},Crypto:{rows:[{CryptoID:'crypto',CryptoName:'旧币名'}]}}}});
 h.records.set('reads:user:/books/B/native/rows/Crypto?complete=1',{key:'user:/books/B/native/rows/Crypto?complete=1',user:'user',at:2,data:{rows:[{CryptoID:'crypto',CryptoName:'乙币名'}]}});
 h.records.set('pending:user:newtag',operation('user:newtag',{path:'/books/B/native/catalog/Tag',local_id:'local:tag',body:{fields:{TagName:'本机乙标签'}}}));
 const refs=await h.scope.syncPendingReferences(row),html=h.scope.syncPendingDetailHTML(row,refs);assert.match(html,/乙账户/);assert.match(html,/乙币名/);assert.match(html,/本机乙标签/);assert.doesNotMatch(html,/错误的甲账户|旧币名/);
});

test('pending deletion details identify downloaded records without showing private metadata',async()=>{
 const h=harness(),catalog=operation('one',{path:'/books/B/native/catalog/Crypto/crypto',method:'DELETE',body:{revision:1,request_id:'private'}}),transaction=operation('two',{path:'/books/B/native/transactions/trans',method:'DELETE',body:{revision:1}});
 h.records.set('snapshots:user:B',{key:'user:B',user:'user',at:1,data:{objects:{Crypto:{rows:[{CryptoID:'crypto',CryptoName:'要删除的产品',CloudSign:9,ModifyDate:123,_revision:1}]}},operations:{trans:{kind:'income',amount:'123.45',remark:'要删除的账目'}}}});
 h.records.set('pending:one',catalog);
 const catalogHTML=h.scope.syncPendingDetailHTML(catalog,await h.scope.syncPendingReferences(catalog));assert.match(catalogHTML,/要删除的产品/);assert.match(catalogHTML,/来自本机已下载/);for(const text of ['CloudSign','ModifyDate','private','_revision'])assert.ok(!catalogHTML.includes(text));
 const transactionHTML=h.scope.syncPendingDetailHTML(transaction,await h.scope.syncPendingReferences(transaction));assert.match(transactionHTML,/要删除的账目/);assert.match(transactionHTML,/123.45/);
});

test('discard preview follows reversed creation dependencies, edits and files without treating memos as references',()=>{
 const {scope}=harness(),rows=[operation('edit',{path:'/books/B/native/transactions/'+encodeURIComponent('local:trans'),method:'PUT',body:{kind:'income',amount:'2'}}),operation('trans',{local_id:'local:trans',body:{account_id:'local:account',kind:'income',amount:'1'}}),operation('unrelated',{body:{kind:'income',remark:'local:account',amount:'99'}}),operation('account',{path:'/books/B/native/catalog/Account',local_id:'local:account',body:{fields:{AccountName:'新钱包'}}})],files=[{key:'receipt',trans_id:'local:trans',file:{name:'收据.txt',size:12}},{key:'other',trans_id:'other',file:{name:'保留.txt',size:1}}];
 const bundle=scope.offlineDiscardBundle('account',rows,files);assert.deepEqual(plain(bundle.operations.map(r=>r.key)),['edit','trans','account']);assert.deepEqual(plain(bundle.files.map(r=>r.key)),['receipt']);assert.equal(rows.length,4);assert.equal(files.length,2);
});

for(const change of ['book','close','form'])test('pending detail ignores an old read after '+change,async()=>{
 const h=harness();let resolve;h.scope.localRecords=()=>new Promise(r=>resolve=r);const loading=h.scope.showSyncPendingDetail('key');if(change==='book')h.state.book.id='other';if(change==='close')h.modal.open=false;if(change==='form')h.scope.$=selector=>selector==='#modal'?h.modal:{};resolve(operation('key'));await loading;assert.equal(h.dialogs.length,0);
});
