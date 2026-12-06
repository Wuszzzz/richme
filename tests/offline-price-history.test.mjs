import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {IDBFactory} from 'fake-indexeddb';
import {randomUUID} from 'node:crypto';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const table=(key,rows)=>({rows,total:rows.length,columns:[{name:key,pk:1}]});
function app(){
 const scope=vm.createContext({URL,URLSearchParams,Intl,crypto:{randomUUID},indexedDB:new IDBFactory(),structuredClone,Date,AbortController,setTimeout,clearTimeout,setInterval:()=>1,clearInterval(){},state:{token:'test-token',user:{id:'qa'},book:{id:'A'},bookEpoch:1,objects:[]},sessionStorage:{getItem:()=> 'qa'},navigator:{onLine:true},document:{querySelector:()=>null,body:{classList:{add(){},toggle(){}}}},fetch:async()=>{throw TypeError('offline')}});
 for(const name of ['data-loading.js','number-format.js','price-chart.js','offline-lock.js','offline-read-cache.js','offline-price-history.js','offline.js'])vm.runInContext(source(name),scope);
 return {scope,read:path=>scope.offlineAPI(path,'GET',undefined,{}),async put(name,row){await scope.localRecords(name,'put',row)},async close(){(await scope.richmeDB()).close()}};
}
function fundSnapshot(rows){return {key:'qa:A',user:'qa',at:10,data:{objects:{Fund:table('FundID',[{FundID:'F',FundCode:'000001',FundName:'基金'}]),FundPrice:table('FundPriceID',rows)}}}}

test('a downloaded complete fund history exposes every effective date and applies curve range filters offline',async()=>{
 const a=app(),rows=Array.from({length:1203},(_,i)=>({FundPriceID:'p'+i,FundID:'F',ChangeDate:new Date(Date.UTC(2020,0,i+1)).toISOString().slice(0,10),Price:i===0?0:i*.00000001}));await a.put('snapshots',fundSnapshot(rows));const full=await a.read('/books/A/native/funds/F/nav-history?start=&end=');assert.equal(full.rows.length,1203);assert.equal(full.rows[0].price,0);assert.equal(full.offline,true);const filtered=await a.read('/books/A/native/funds/F/nav-history?start='+rows.at(-1).ChangeDate+'&end=');assert.equal(filtered.rows.length,1);assert.equal(filtered.rows[0].date,rows.at(-1).ChangeDate);await a.close();
});
test('unknown legacy duplicates and pending prices require explicit online history review',async()=>{
 for(const pending of [false,true]){
  const a=app(),rows=[{FundPriceID:'p',FundID:'F',ChangeDate:'2026-01-01',Price:1}];if(!pending)rows.push({...rows[0],FundPriceID:'duplicate',Price:2});await a.put('snapshots',fundSnapshot(rows));if(pending)await a.put('pending',{key:'qa:edit',user:'qa',path:'/books/A/native/catalog/FundPrice/p',method:'PATCH',body:{fields:{Price:2}},created:1});await assert.rejects(a.read('/books/A/native/funds/F/nav-history'),/待同步价格或尚未核对的重复/);await a.close();
 }
});
test('pending prices cannot be hidden by a newer exact curve cache',async()=>{
 const a=app();await a.put('reads',{key:'qa:/books/A/native/funds/F/nav-history',user:'qa',at:20,data:{rows:[{date:'2026-01-01',price:1}]}});await a.put('pending',{key:'qa:edit',user:'qa',path:'/books/A/native/catalog/FundPrice/p',method:'PATCH',body:{fields:{Price:2}},created:1});await assert.rejects(a.read('/books/A/native/funds/F/nav-history'),/待同步修改/);await a.close();
});
test('newer confirmed workspaces resolve old duplicates and outrank older exact chart caches',async()=>{
 const a=app(),rows=[{FundPriceID:'new',FundID:'F',ChangeDate:'2026-01-01',Price:2},{FundPriceID:'old',FundID:'F',ChangeDate:'2026-01-01',Price:1}];await a.put('snapshots',fundSnapshot(rows));await a.put('reads',{key:'qa:/books/A/native/funds/F/nav-history',user:'qa',at:15,data:{rows:[{date:'2026-01-01',price:99}]}});await a.put('reads',{key:'qa:/books/A/native/funds/F/nav-workspace',user:'qa',at:20,data:{fund:{FundID:'F'},rows:rows.map((row,i)=>({...row,effective:Number(i===0),date_count:2}))}});
 const data=await a.read('/books/A/native/funds/F/nav-history');assert.equal(data.rows.length,1);assert.equal(data.rows[0].price,2);await a.close();
});
test('a newer confirmed exact chart is marked offline and can be read without an entire book download',async()=>{
 const a=app();await a.put('reads',{key:'qa:/books/A/native/funds/F/nav-history?start=&end=',user:'qa',at:20,data:{rows:[{date:'2026-01-01',price:1.23}]}});const data=await a.read('/books/A/native/funds/F/nav-history?start=&end=');assert.equal(data.offline,true);assert.equal(data.rows[0].price,1.23);await a.close();
});
test('downloaded crypto histories retain their own quote currency and zero values without converting',async()=>{
 const a=app();await a.put('snapshots',{key:'qa:A',user:'qa',at:10,data:{objects:{Crypto:table('CryptoID',[{CryptoID:'C',CryptoName:'合成'}]),CryptoPrice:table('CryptoPriceID',[{CryptoPriceID:'p1',CryptoID:'C',ChangeDate:'2026-01-01',Price:0,CurrencyCode:'CNY'},{CryptoPriceID:'p2',CryptoID:'C',ChangeDate:'2026-01-02',Price:.00000001,CurrencyCode:'USD'}])}}});const result=await a.read('/books/A/native/prices/crypto/C/history');assert.equal(result.rows.length,2);assert.equal(result.rows[0].quote_currency,'CNY');assert.equal(result.rows[0].price,0);assert.equal(result.rows[1].quote_currency,'USD');assert.equal(result.rows[1].price,.00000001);await a.close();
});
test('new complete snapshots do not revive removed product curves from an older exact cache',async()=>{
 const a=app(),snapshot=fundSnapshot([]);snapshot.data.objects.Fund=table('FundID',[]);await a.put('snapshots',snapshot);await a.put('reads',{key:'qa:/books/A/native/funds/F/nav-history',user:'qa',at:1,data:{rows:[{date:'2026-01-01',price:99}]}});await assert.rejects(a.read('/books/A/native/funds/F/nav-history'),error=>error.status===404);await a.close();
});
