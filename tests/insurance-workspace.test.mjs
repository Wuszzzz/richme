import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

function context(){
 const types=[...Array.from({length:6},(_,i)=>({InsuretypeID:i+10,InsuretypeName:'社保'+i,ModelCode:'InsureSocial'})),{InsuretypeID:997,InsuretypeName:'长期护理险',ModelCode:'InsureSocial'},{InsuretypeID:998,InsuretypeName:'企业年金',ModelCode:'InsureSocial'},{InsuretypeID:0,InsuretypeName:'寿险',ModelCode:'InsurePersonal'},{InsuretypeID:7,InsuretypeName:'车险',ModelCode:'InsureProperty'},{InsuretypeID:9,InsuretypeName:'分红险',ModelCode:'InsureBonus'},{InsuretypeID:999,InsuretypeName:'公益',ModelCode:'InsurePublic'}];
 const ctx=vm.createContext({state:{refs:{Insuretype:types,Person:[{PersonID:'owner',PersonName:'参保人'}],Account:[]}},money:v=>String(v),opt:(id,name,selected)=>`<option value="${id}"${selected?' selected':''}>${name}</option>`});
 for(const file of ['insurance-workspace.js','policy-workspace.js'])vm.runInContext(readFileSync(new URL('../web/'+file,import.meta.url),'utf8'),ctx);
 return ctx;
}
test('social selection includes eight existing insurance types in the original category order',()=>{
 const ctx=context();assert.deepEqual(Array.from(ctx.socialInsuranceTypes(),t=>t.InsuretypeID),[10,11,14,12,13,15,998,997]);
 assert.equal(ctx.insuranceModel({InsuretypeID:0}),'InsurePersonal');assert.equal(ctx.insuranceModel({InsuretypeID:997}),'InsureSocial');
 const name=ctx.socialAccountName('参保人','住房公积金');assert.equal(name,'参保人 · 住房公积金');assert.equal(Array.from(ctx.socialAccountName('长'.repeat(100),'长期护理险')).length,100);
});
test('simple policy details omit unrelated personal-contract fields without changing their values',()=>{
 const ctx=context(),account={Owner:'owner',Currency:'CNY'},legacy={InsuretypeID:10,Company:'old',InsureNo:'旧资料',PayYears:20,PayAmount:100,FrPerson:'old'};
 const rows=Array.from(ctx.policyInfoRows(account,legacy),r=>Array.from(r));
 assert.deepEqual(rows.map(r=>r[0]),['社保类型','参保人','估值方式']);assert.equal(legacy.InsureNo,'旧资料');assert.equal(legacy.PayAmount,100);
 for(const [id,expected]of [[7,['承保机构','保单号']],[9,['承保机构','保单号']],[999,['承保机构']],[0,['投保人','保障期间','缴费约定','默认缴费账户']]]){
  const labels=Array.from(ctx.policyInfoRows(account,{InsuretypeID:id}),r=>r[0]);for(const field of expected)assert.ok(labels.includes(field));if(id===999)assert.ok(!labels.includes('保单号'));
 }
});
test('legacy missing people and default cash references remain selected until explicitly cleared',()=>{
 const ctx=context();assert.match(ctx.policyPersonOptions('archived'),/value="archived" selected/);
 assert.match(ctx.policyCashAccountOptions('archived','CNY'),/value="archived" selected/);
 assert.doesNotMatch(ctx.policyCashAccountOptions('archived','USD',false),/value="archived"/);
});
