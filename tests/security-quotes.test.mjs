import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
function context(){const ctx=vm.createContext({});vm.runInContext(readFileSync(new URL('../web/security-quotes.js',import.meta.url),'utf8'),ctx);return ctx}
test('quote comparison retains full source precision and differentiates no price from zero',()=>{const ctx=context();const quote={date:'2026-12-04',price:12.345678};const empty=ctx.securityQuoteComparison({quote});assert.equal(empty.previous,'尚无记录');const zero=ctx.securityQuoteComparison({quote,existing:{Price:0}});assert.equal(zero.previous,'0');assert.equal(zero.next,'12.345678');assert.equal(zero.unchanged,false);assert.equal(ctx.securityQuoteComparison({quote,existing:{Price:12.345678}}).unchanged,true)});
test('quote attribution distinguishes exchange timestamp from fetch time',()=>{const ctx=context(),data={quote:{source:'tencent_security_quote',date:'2026-12-04',time:'16:00:01',zone:'America/New_York',currency:'USD'}};assert.equal(ctx.securityQuoteSourceText(data),'腾讯证券报价 · 2026-12-04 16:00:01（纽约时间） · USD');assert.equal(ctx.securityQuoteSourceText({quote:{source:'unknown'}}),'')});

function flow({apply=async()=>({}),preload=async()=>{}}={}){
 let current=true,serial=0,reads=0,renders=0;const calls=[];
 const nodes=Object.fromEntries(['.modal-buttons','.primary','[data-quote-close]','[data-quote-retry]','[data-security-quote-content]'].map(key=>[key,{}]));
 const form={isConnected:true,querySelector:key=>nodes[key]},modal={open:true,classList:{add(){}},close(){this.open=false}},error={textContent:''};
 const preview={id:'preview-1',product:{BondCode:'600519',BondName:'合成证券'},quote:{date:'2025-01-02',time:'15:00:00',price:12,currency:'CNY',zone:'Asia/Shanghai',source:'tencent_security_quote'},fetched_at:'2025-01-02T07:00:01Z'};
 const ctx=vm.createContext({crypto:{randomUUID:()=>`request-${++serial}`},state:{},writable:()=>true,bookReadContext:()=>({root:'/books/A/native',current:()=>current}),dialog(){},$:key=>key==='#modalForm'?form:key==='#modal'?modal:error,requestModalClose(){modal.close()},esc:String,notice(){},async api(path,method,body){calls.push({path,method,body});if(body.action==='preview')return preview;return apply(body)},async preload(){reads++;return preload()},async render(){renders++}});
 vm.runInContext(readFileSync(new URL('../web/security-quotes.js',import.meta.url),'utf8'),ctx);
 return {ctx,calls,nodes,form,modal,error,preview,submit:()=>form.onsubmit({preventDefault(){}}),setCurrent:value=>current=value,get reads(){return reads},get renders(){return renders}};
}
test('lost quote-save response retries the identical confirmation and request before reading results',async()=>{
 let attempts=0;const f=flow({apply:async()=>{if(++attempts===1)throw Error('response lost')}});await f.ctx.showSecurityQuoteReview({AccountID:'account'},'product');await f.submit();assert.equal(f.modal.open,true);assert.equal(f.nodes['[data-quote-retry]'].disabled,true);assert.match(f.nodes['.primary'].textContent,/重试保存/);await f.submit();const saves=f.calls.filter(c=>c.body.action==='apply');assert.equal(saves.length,2);assert.deepEqual(saves[0].body,saves[1].body);assert.equal(f.modal.open,false);assert.equal(f.reads,1);
});
test('confirmed quote with failed reload retries only the read even when it returns status 400',async()=>{
 let reads=0;const f=flow({preload:async()=>{if(++reads===1)throw Object.assign(Error('read failed'),{status:400})}});await f.ctx.showSecurityQuoteReview({AccountID:'account'},'product');await f.submit();assert.equal(f.modal.open,true);assert.match(f.nodes['.primary'].textContent,/重试读取/);assert.equal(f.nodes['.primary'].disabled,false);await f.submit();assert.equal(f.calls.filter(c=>c.body.action==='apply').length,1);assert.equal(f.reads,2);assert.equal(f.modal.open,false);
});
test('concurrent quote changes require a new preview and stale forms cannot submit across books',async()=>{
 const f=flow({apply:async()=>{throw Object.assign(Error('conflict'),{status:409})}});await f.ctx.showSecurityQuoteReview({AccountID:'account'},'product');await f.submit();assert.match(f.error.textContent,/重新获取/);assert.equal(f.nodes['.primary'].disabled,true);assert.equal(f.nodes['[data-quote-retry]'].disabled,false);await f.nodes['[data-quote-retry]'].onclick();f.setCurrent(false);await f.submit();assert.equal(f.calls.filter(c=>c.body.action==='apply').length,1);assert.equal(f.reads,0);
});

test('crypto quote review uses its own product, source and endpoint and compares currency before deciding unchanged',async()=>{
 const f=flow();f.preview.product.CryptoCode='BTC';f.preview.product.CryptoName='合成比特币';Object.assign(f.preview.quote,{source:'coingecko_crypto_quote',symbol:'bitcoin'});await f.ctx.showSecurityQuoteReview({AccountID:'account',AccountTypeID:66},'product');assert.match(f.nodes['[data-security-quote-content]'].innerHTML,/BTC · 合成比特币/);assert.match(f.nodes['[data-security-quote-content]'].innerHTML,/CoinGecko/);await f.submit();assert.ok(f.calls.every(c=>c.path==='/books/A/native/accounts/account/crypto-quotes/product'));
 const compare=f.ctx.securityQuoteComparison({quote:{date:'2026-12-05',currency:'CNY',price:12},existing:{Price:12,CurrencyCode:'USD'}});assert.equal(compare.previous,'12 USD');assert.equal(compare.unchanged,false);
});
