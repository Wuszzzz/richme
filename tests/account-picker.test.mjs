import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

function accountContext(state={}){
 const ctx=vm.createContext({state,document:{addEventListener(){}},Option:class{constructor(text,value){this.text=text;this.value=value}},Event:class{constructor(type){this.type=type}}});
 vm.runInContext(readFileSync(new URL('../web/account-picker.js',import.meta.url),'utf8'),ctx);
 return ctx;
}

test('account creation retries reading a committed account without creating it again',async()=>{
 const ctx=accountContext();let writes=0,reads=0;
 const submission=ctx.accountCreationSubmission(async fields=>{writes++;assert.equal(fields.name,'新账户');return {id:'created'}},async id=>{assert.equal(id,'created');if(++reads===1)throw Error('暂时断网');return {AccountID:id}});
 await assert.rejects(submission.submit({name:'新账户'}),/暂时断网/);assert.equal(submission.committed.id,'created');
 assert.equal((await submission.submit({name:'不得重复新建'})).AccountID,'created');assert.equal(writes,1);assert.equal(reads,2);
});

test('a rejected account save remains editable and can be retried',async()=>{
 const ctx=accountContext();let writes=0;
 const submission=ctx.accountCreationSubmission(async fields=>{writes++;if(!fields.bank)throw Error('需要银行');return {id:'created'}},async id=>({AccountID:id}));
 await assert.rejects(submission.submit({}),/需要银行/);assert.equal(submission.committed,null);
 assert.equal((await submission.submit({bank:'合成银行'})).AccountID,'created');assert.equal(writes,2);
});

test('account type and currency constraints follow the business and explicit source',()=>{
 const ctx=accountContext({workflows:[{kind:'security_buy',account_types:[8]}]});
 const source=(name,kind,dataset={})=>({name,dataset,closest:()=>({elements:{kind:{value:kind}}})});
 assert.deepEqual(Array.from(ctx.accountPickerConstraints(source('account_id','security_buy')).types),[8]);
 assert.deepEqual(Array.from(ctx.accountPickerConstraints(source('account_id','fund_buy')).types),[10]);
 assert.deepEqual(Array.from(ctx.accountPickerConstraints(source('to_account_id','card_repay')).types),[3]);
 const cash=ctx.accountPickerConstraints(source('cash','',{accountTypes:'1,2,3,21',accountCurrency:'USD'}));assert.deepEqual(Array.from(cash.types),[1,2,3,21]);assert.equal(cash.currency,'USD');
 assert.equal(ctx.accountPickerConstraints(source('account_id','expense')).types,undefined);
});

function sourceSelect(value='',options=[]){
 const events=new Map();return {options:options.map(value=>({value})),_value:value,get value(){return this._value},set value(value){this._value=this.options.some(o=>o.value===value)?value:''},add(option){this.options.push(option)},addEventListener(type,fn){if(!events.has(type))events.set(type,[]);events.get(type).push(fn)},dispatchEvent(e){for(const fn of events.get(e.type)||[])fn()}};
}
test('new fund account adopts its newly created default cash account',()=>{
 const ctx=accountContext({refs:{Account:[{AccountID:'cash-new',AccountName:'新资金',Currency:'CNY'}],OpenFund:[{AccountID:'fund-new',FundAccountID:'cash-new'}]}});
 vm.runInContext(readFileSync(new URL('../web/recording.js',import.meta.url),'utf8'),ctx);
 const account=sourceSelect('fund-new',['fund-new']),cash=sourceSelect('',[]),form={elements:{account_id:account,to_account_id:cash}};
 ctx.bindFundDefaultCash(form,false);account.dispatchEvent({type:'change'});assert.equal(cash.value,'cash-new');assert.equal(cash.options.length,1);
 account.dispatchEvent({type:'change'});assert.equal(cash.options.length,1);
});
test('explicitly chosen cash account is preserved when switching fund accounts',()=>{
 const ctx=accountContext({refs:{Account:[],OpenFund:[{AccountID:'fund-new',FundAccountID:'cash-new'}]}});
 vm.runInContext(readFileSync(new URL('../web/recording.js',import.meta.url),'utf8'),ctx);
 const account=sourceSelect('fund-new',['fund-new']),cash=sourceSelect('manual',['manual']),form={elements:{account_id:account,to_account_id:cash}};
 ctx.bindFundDefaultCash(form,false);cash.dispatchEvent({type:'change'});account.dispatchEvent({type:'change'});assert.equal(cash.value,'manual');
});

function nestedCreator(){
 let current=true,closed=0,reopened=0,canceled=0,resolveGuard;const controls={'[data-account-create-close]':{},'[data-account-create-cancel]':{},'.account-create-error':{},form:{isConnected:true,querySelectorAll:()=>[]}},type={dataset:{accountCreateType:'1'}};
 const creator={isConnected:true,setAttribute(){},addEventListener(){},insertAdjacentHTML(){},querySelector:key=>controls[key],querySelectorAll:()=>[type],showModal(){},close(){closed++},remove(){this.isConnected=false}};
 const ctx=vm.createContext({state:{refs:{AccountType:[{AccountTypeID:1,AccountTypeName:'现金'}]}},crypto:{randomUUID:()=> 'nested'},document:{createElement:()=>creator,body:{append(){}}},esc:String,accountLogo:()=>'',simpleAccountTypes:new Set([1]),FormData:class{[Symbol.iterator](){return [][Symbol.iterator]()}},enhanceAccountSelects(){},enhanceRecordPickers(){},enhanceDialogSelects(){},async showAccountSetup(_row,_type,options){const host=options.mount('现金','',async()=>({id:'new'}));host.setCloseGuard(()=>new Promise(resolve=>resolveGuard=resolve))}});
 const setup=ctx.showAccountSetup;vm.runInContext(readFileSync(new URL('../web/account-setup.js',import.meta.url),'utf8'),ctx);ctx.showAccountSetup=setup;
 vm.runInContext(readFileSync(new URL('../web/account-picker.js',import.meta.url),'utf8'),ctx);
 const parent={amount:'22.34',remark:'父表单草稿'},flow=ctx.openAccountFromPicker({close(){},showModal(){reopened++}},()=>{}, {context:{current:()=>current},onCancel:()=>canceled++});
 return {flow,type,parent,resolve:value=>resolveGuard(value),setCurrent:value=>current=value,closed:()=>closed,reopened:()=>reopened,canceled:()=>canceled};
}
test('nested account cancellation awaits its async guard and preserves the parent draft',async()=>{
 const f=nestedCreator();await f.type.onclick();const first=f.flow.cancel();assert.equal(f.closed(),0);await f.flow.cancel();assert.equal(f.closed(),0);f.resolve(false);await first;assert.equal(f.reopened(),0);
 const second=f.flow.cancel();f.resolve(true);await second;assert.equal(f.closed(),1);assert.equal(f.reopened(),1);assert.equal(f.canceled(),1);assert.deepEqual(f.parent,{amount:'22.34',remark:'父表单草稿'});
});
test('a nested discard response after changing books cannot reopen an old account picker',async()=>{
 const f=nestedCreator();await f.type.onclick();const pending=f.flow.cancel();f.setCurrent(false);f.resolve(true);await pending;assert.equal(f.closed(),0);assert.equal(f.reopened(),0);assert.equal(f.canceled(),0);
});
