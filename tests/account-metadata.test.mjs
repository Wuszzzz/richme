import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

function context(refs={}){
 const ctx=vm.createContext({state:{refs},opt:(value,label,selected=false)=>`<option value="${value}"${selected?' selected':''}>${label}</option>`});
 vm.runInContext(readFileSync(new URL('../web/account-setup.js',import.meta.url),'utf8'),ctx);
 return ctx;
}
test('unmodified imported owner, group, tags and flags retain their original values',()=>{
 const ctx=context({Person:[{PersonID:'PERSON000',PersonName:'无'},{PersonID:'deleted',isDeleted:1}],AccountGroup:[]});
 for(const owner of ['PERSON000','missing','deleted'])assert.match(ctx.basicAccountOwnerOptions({Owner:owner}),new RegExp(`value="${owner}" selected`));
 assert.match(ctx.basicAccountGroupOptions({AccountGroupID:'archived'}),/value="archived" selected/);
 assert.match(ctx.basicAccountGroupOptions({AccountGroupID:'ACCOUNTGROUP000'}),/不分组（原值）/);
 const account={Owner:'missing',Tags:'legacy,legacy',isHide:1,isInvestment:1,isWriteoff:1};
 const fields=ctx.basicAccountMetadata(new Map([['Owner','missing'],['Tags','legacy,legacy'],['basic_hidden','on'],['basic_closed','on']]),account);
 assert.deepEqual(JSON.parse(JSON.stringify(fields)),{});
});
test('existing hidden or legacy organization owners are retained but cannot be newly chosen',()=>{
 const ctx=context({Person:[{PersonID:'org',PersonName:'机构',PersonType:2},{PersonID:'hidden',PersonName:'隐藏人员',PersonType:1,isHide:1},{PersonID:'person',PersonName:'成员',PersonType:0}]});
 assert.doesNotMatch(ctx.basicAccountOwnerOptions(null),/value="org"|value="hidden"/);
 assert.match(ctx.basicAccountOwnerOptions({Owner:'org'}),/value="org" selected/);
 assert.match(ctx.basicAccountOwnerOptions({Owner:'hidden'}),/value="hidden" selected/);
});
test('explicit clearing and restoring only submits changed account metadata',()=>{
 const ctx=context(),account={Owner:'owner',Tags:'tag',isHide:1,isInvestment:1,isWriteoff:1};
 const fields=ctx.basicAccountMetadata(new Map([['Owner',''],['Tags',''],['basic_included','on']]),account);
 assert.deepEqual(JSON.parse(JSON.stringify(fields)),{Owner:'',Tags:'',isHide:0,isInvestment:0,isWriteoff:0});
});
test('unchanged financial settings are omitted while explicit changes retain their complete form',()=>{
 const ctx=context();
 assert.deepEqual(JSON.parse(JSON.stringify(ctx.accountConfigurationChanges({FundAccountID:'',RoundPlaces:4},{FundAccountID:'self',RoundPlaces:4},'self'))),{});
 assert.deepEqual(JSON.parse(JSON.stringify(ctx.accountConfigurationChanges({FundAccountID:'cash',SecurityTypeID:0},{FundAccountID:'cash',SecurityTypeID:0},'self'))),{});
 const changed={FundAccountID:'cash',RoundPlaces:4,RoundPlacesWithQuantity:3};assert.equal(ctx.accountConfigurationChanges(changed,{FundAccountID:'cash',RoundPlaces:4,RoundPlacesWithQuantity:2},'self'),changed);
});
test('default cash choices retain old references, omit closed new options and respect currency',()=>{
 const ctx=context({Account:[{AccountID:'cash',AccountName:'现金',AccountTypeID:1,Currency:'CNY'},{AccountID:'closed',AccountName:'停用',AccountTypeID:2,Currency:'CNY',isWriteoff:1},{AccountID:'usd',AccountName:'美元',AccountTypeID:1,Currency:'USD'}]});
 const account={AccountID:'self'};assert.doesNotMatch(ctx.configuredCashAccountOptions('CNY','cash',account),/value="closed"|value="usd"/);
 assert.match(ctx.configuredCashAccountOptions('CNY','archived',account),/value="archived" selected/);
 assert.doesNotMatch(ctx.configuredCashAccountOptions('USD','archived',account,false,false),/value="archived"/);
 assert.match(ctx.configuredCashAccountOptions('CNY','closed',account),/value="closed" selected/);
});
