import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

function context(overrides={}){
 const ctx=vm.createContext({state:{refs:{}},...overrides});
 vm.runInContext(readFileSync(new URL('../web/account-setup.js',import.meta.url),'utf8'),ctx);
 return ctx;
}
const plain=value=>JSON.parse(JSON.stringify(value));
test('creation choices match the original 26 entries and omit legacy or unknown dictionary rows',()=>{
 const ids=[1,2,3,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24,25,66,99];
 const ctx=context(),groups=ctx.accountTypeGroups([{AccountTypeID:0},...ids.map(AccountTypeID=>({AccountTypeID,AccountTypeName:'类型'+AccountTypeID}))]);
 const choices=plain(groups.flatMap(group=>group.items));
 assert.deepEqual([...new Set(choices.map(item=>item.id))].sort((a,b)=>a-b),ids.filter(id=>![12,22,23,25,99].includes(id)));
 assert.equal(choices.length,26);
 assert.deepEqual(Array.from(groups,g=>g.title),['常用','债权债务','保险','金融投资','固定资产']);
});
test('legacy types cannot fall through to an unverified generic creation form',async()=>{
 let creates=0;const ctx=context({configuredAccountForm:async()=>creates++});
 for(const id of [0,12,22,23,25,99])await assert.rejects(ctx.openAccountTypeChoice(id),/暂不支持新建/);
 assert.equal(creates,0);
});
test('nested choices respect allowed types without expanding insurance subtypes',()=>{
 const ctx=context(),groups=ctx.accountTypeGroups([6,13,17].map(AccountTypeID=>({AccountTypeID})),{insuranceModels:false});
 const choices=plain(groups.flatMap(group=>group.items));
 assert.deepEqual(choices.map(item=>item.name),['借入','借出','垫付款','保险']);
 assert.deepEqual([...new Set(choices.map(item=>item.id))].sort((a,b)=>a-b),[6,13,17]);
 assert.equal(ctx.accountTypeChoiceName(17,'advance'),'垫付款');
});
test('insurance choices open their matching model and reject missing reference data',async()=>{
 const models=['InsurePersonal','InsureProperty','InsureBonus','InsurePublic'],calls=[];
 const ctx=context({state:{refs:{Insuretype:models.map((ModelCode,i)=>({ModelCode,InsuretypeID:'type'+i}))}},insuranceModels:models.map(code=>[code]),policyAccountForm:async(_account,row,options)=>calls.push([row.InsuretypeID,options.model]),showSocialAccountBatch:async()=>calls.push('social')});
 for(const model of models)await ctx.openAccountTypeChoice(13,model);
 await ctx.openAccountTypeChoice(13,'InsureSocial');
 assert.deepEqual(calls,[...models.map((model,i)=>['type'+i,model]),'social']);
 ctx.state.refs.Insuretype=[];
 await assert.rejects(ctx.openAccountTypeChoice(13,'InsurePersonal'),/保险类别资料未能加载/);
});
