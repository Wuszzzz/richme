import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';

const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const catalog=JSON.parse(readFileSync(new URL('../web/assets/pixiu/icons.json',import.meta.url),'utf8'));
const services=['花呗','白条','美团月付','抖音月付'];
async function fixture(){
 const state={book:{id:'B',currency:'CNY'},refs:{Account:[{AccountID:'existing',AccountName:'花呗',AccountTypeID:21}],AccountType:[{AccountTypeID:3,AccountTypeName:'信用卡'}],Person:[],Currency:[{EnAbbr:'CNY',CurrencyName:'人民币'}],AccountGroup:[]}};
 const ctx=vm.createContext({state,fetch:async()=>({ok:true,json:async()=>structuredClone(catalog)}),esc:String,modernIcon:()=>'',crypto:{randomUUID:()=> 'request'},writable:()=>true,bookReadContext:()=>({root:'/test',current:()=>true}),today:()=> '2026-12-07',input:(name,label)=>`<input name="${name}" aria-label="${label}">`,select:()=>'',opt:()=>'',FormData:class{constructor(form){this.form=form}*[Symbol.iterator](){for(const [key,field]of Object.entries(this.form.elements))yield [key,field.value]}}});
 vm.runInContext(source('bank-icons.js'),ctx);await ctx.loadAccountIconLibrary();vm.runInContext(source('account-setup.js'),ctx);
 return {ctx,state};
}
test('credit payment services are selectable as credit cards and excluded from network and debit accounts',async()=>{
 const {ctx,state}=await fixture(),credit=ctx.accountInstitutionChoices(3);
 for(const name of services){const icon=credit.find(row=>row.name===name);assert.ok(icon,name);assert.equal(ctx.accountInstitutionType(icon),3);assert.equal(ctx.accountInstitutionChoices(21).some(row=>row.id===icon.id),false);assert.equal(ctx.accountInstitutionChoices(2).some(row=>row.id===icon.id),false);assert.match(ctx.accountIconURL({AccountIcon:icon.id}),/^\/assets\/pixiu\/account-icons\//)}
 assert.equal(ctx.accountInstitutionChoices(21).some(icon=>icon.name==='支付宝'),true);
 assert.equal(ctx.accountInstitutionChoices(21).some(icon=>icon.name==='抖音支付'),true);
 assert.equal(ctx.accountInstitutionChoices(21).some(icon=>icon.name==='京东'),true);
 assert.equal(state.refs.Account[0].AccountTypeID,21,'loading icons must not silently rewrite saved accounts');
});
test('credit services keep their product names, search aliases and semantic icon category',async()=>{
 const {ctx}=await fixture();
 for(const name of services){const icon=ctx.accountInstitutionChoices(3).find(row=>row.name===name);assert.equal(ctx.accountInstitutionDefaultName(3,icon),name);assert.equal(ctx.accountIconMatchesGroup(icon,'credit'),true);assert.equal(ctx.accountIconMatchesGroup(icon,'2'),false)}
 assert.equal(ctx.accountInstitutionDefaultName(3,{name:'招商银行',group:1}),'招商银行信用卡');
 assert.equal(ctx.accountInstitutionDefaultName(3,{name:'招商银行信用卡',group:1}),'招商银行信用卡');
 assert.equal(ctx.accountInstitutionType({name:'京东白条',group:2}),3);
 assert.match(vm.runInContext('bankAliases["白条"]',ctx),/京东白条/);
});
test('all four credit account forms submit type 3 with debt direction, credit limits and repayment day',async()=>{
 for(const name of services){
  const {ctx}=await fixture(),nodes=new Map(),node=key=>{if(!nodes.has(key))nodes.set(key,{classList:{toggle(){}},setAttribute(){},focus(){}});return nodes.get(key)};
  const form={elements:Object.fromEntries(['AccountName','AccountNamePY','Currency','CardNo','AccountGroupID','Remark','credit_limit','repayment_day','opening_balance','opening_date'].map(key=>[key,{value:'',focus(){}}])),querySelector:node};
  let submit,html,payload;ctx.bindBasicAccountExtras=()=>{};ctx.api=async(_path,_method,body)=>{payload=body;return {id:'new'}};
  ctx.showInstitutionPicker=(_type,_selected,onPick)=>onPick(ctx.accountInstitutionChoices(3).find(row=>row.name===name));
  await ctx.showAccountSetup(null,3,{mount:(_title,content,save)=>{html=content;submit=save;return {form,modal:{classList:{add(){}}},setCloseGuard(){}}}});
  node('#chooseInstitution').onclick();assert.equal(form.elements.AccountName.value,name);
  assert.match(html,/当前待还金额/);assert.match(html,/信用额度/);assert.match(html,/每月还款日/);
  const values=new Map([['AccountName',name],['Currency','CNY'],['opening_balance','100.25'],['opening_date','2026-12-07'],['credit_limit','3000'],['repayment_day','10'],['basic_included','on']]);
  await submit(values);assert.equal(payload.fields.AccountTypeID,3);assert.equal(payload.bank_name,name);assert.equal(payload.opening_balance,'-100.25');assert.equal(payload.credit_limit,'3000');assert.equal(payload.repayment_day,10);
 }
});
