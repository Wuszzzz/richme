import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const ctx=vm.createContext({num:v=>v==null?'—':Number(v).toLocaleString('zh-CN',{maximumFractionDigits:8})});vm.runInContext(readFileSync(new URL('../web/number-format.js',import.meta.url),'utf8'),ctx);vm.runInContext(readFileSync(new URL('../web/workflows.js',import.meta.url),'utf8'),ctx);
test('twenty-place quantities stay decimal in holdings, details and export selection',()=>{
 for(const value of ['0.00000000000000000001','1.00000000000000000001','-0.00000000000002'])assert.equal(ctx.exactNumber(value),value);
 assert.equal(ctx.exactNumber('123456789012.12345678901234567890'),'123,456,789,012.1234567890123456789');
 assert.equal(ctx.investmentQuantity({quantity:1,quantity_exact:'1.00000000000000000001'}),'1.00000000000000000001');
 assert.equal(ctx.exactNumber(null),'—');assert.equal(ctx.exactNumber('<script>'),'NaN');
});
test('product precision enforces the final unit without Number rounding',()=>{
 assert.equal(ctx.cryptoQuantityError('1.00000000000000000001',20,false),'');
 assert.match(ctx.cryptoQuantityError('1.00000000000000000001',19,false),/19/);
 assert.equal(ctx.cryptoQuantityError('1.00000000000000000000',1,false),'');
 assert.equal(ctx.cryptoQuantityError('0',20,true),'');assert.match(ctx.cryptoQuantityError('0',20,false),/大于零/);
 for(const v of ['-1','1e-20','0.000000000000000000001','1000000000000','1.','a'])assert.notEqual(ctx.cryptoQuantityError(v,20,false),'');
 assert.equal(ctx.cryptoQuantityError('1',0,false),'');assert.notEqual(ctx.cryptoQuantityError('0.1',0,false),'');
});
test('changing a holding account restores numeric inputs and changing products revalidates drafts',()=>{
 const listeners={},attrs={},q={value:'0.00000000000000000001',addEventListener:(k,fn)=>listeners[k]=fn,removeAttribute:k=>delete attrs[k],setCustomValidity(v){this.error=v},after(){}},object={value:'P',addEventListener:(k,fn)=>listeners.object=fn},account={value:'C',addEventListener:(k,fn)=>listeners.account=fn},hint={};
 const scope=vm.createContext({state:{refs:{Account:[{AccountID:'C',AccountTypeID:66},{AccountID:'F',AccountTypeID:10}],Crypto:[{CryptoID:'P',CryptoMinUnit:20},{CryptoID:'P1',CryptoMinUnit:1}]}},document:{createElement:()=>({dataset:{}})}});vm.runInContext(readFileSync(new URL('../web/workflows.js',import.meta.url),'utf8'),scope);
 scope.bindCryptoQuantity({elements:{kind:{value:'holding_adjust'},quantity:q,object_id:object,account_id:account},querySelector:()=>hint});assert.equal(q.type,'text');assert.equal(q.error,'');assert.match(hint.textContent,/20/);
 object.value='P1';listeners.object();assert.match(q.error,/1位/);assert.equal(q.value,'0.00000000000000000001');
 account.value='F';listeners.account();assert.equal(q.type,'number');assert.equal(q.min,'0');assert.equal(q.error,'');assert.equal(hint.textContent,'');
});

test('holding adjustment defaults retain exact quantity, signed cost and cents input',()=>{
 vm.runInContext(readFileSync(new URL('../web/investment-workspace.js',import.meta.url),'utf8'),ctx);
 const tiny=ctx.investmentAdjustmentDefaults({quantity:1e-20,quantity_exact:'0.00000000000000000001',cost:1e-20});assert.equal(tiny.quantity,'0.00000000000000000001');assert.equal(tiny.cost,'0.00');
 assert.equal(ctx.investmentAdjustmentDefaults({quantity:10,cost:-30}).cost,'-30.00');
});
