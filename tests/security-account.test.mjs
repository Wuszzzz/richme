import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

function context(){const ctx=vm.createContext({Intl,state:{refs:{}},esc:v=>String(v),policyPersonOptions:()=>'',select:(name,label,options)=>`<select name="${name}">${options}</select>`,opt:(v,label,selected)=>`<option value="${v}"${selected?' selected':''}>${label}</option>`});vm.runInContext(readFileSync(new URL('../web/number-format.js',import.meta.url),'utf8'),ctx);vm.runInContext(readFileSync(new URL('../web/security-account.js',import.meta.url),'utf8'),ctx);return ctx}
test('market IDs match original stored selection plus one and preserve unknown old types',()=>{
 const ctx=context();assert.deepEqual([1,2,3,4,5,6].map(id=>ctx.securityMarket(id).name),['A股','沪市B股','深市B股','港股','美股','其他市场']);assert.deepEqual([1,2,3,4,5,6].map(id=>ctx.securityMarket(id).currency),['CNY','USD','HKD','HKD','USD','']);assert.equal(ctx.securityMarket(0),undefined);
 assert.match(ctx.securityAccountFields({AccountID:'old'},{SecurityTypeID:0}),/原市场编码 0/);assert.doesNotMatch(ctx.securityAccountFields({AccountID:'old'},{SecurityTypeID:1}),/name="market"/);
});
test('display precision rounds presentation without modifying original quantities and prices',()=>{
 const ctx=context();const value=1.23456789;assert.equal(ctx.securityDisplay(value,0),'1');assert.equal(ctx.securityDisplay(value,6),'1.234568');assert.equal(ctx.securityDisplay(-1234.5,3),'-1,234.500');assert.equal(value,1.23456789);assert.equal(ctx.securityDecimals(99),4);assert.equal(ctx.securityDecimals(0),0);
});
test('editing a security account preserves market and submits explicit broker and precision',()=>{
 const ctx=context(),form=new Map([['Company','broker'],['security_price_decimals','6'],['security_quantity_decimals','3']]);const value=ctx.securityAccountValues(form,{SecurityTypeID:1},{AccountID:'old'});assert.deepEqual(JSON.parse(JSON.stringify(value)),{Company:'broker',RoundPlacesWithPrice:6,RoundPlacesWithQuantity:3,SecurityTypeID:1});form.set('market','5');assert.equal(ctx.securityAccountValues(form,{},null).SecurityTypeID,5);
});
