import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
function context(){const ctx=vm.createContext({state:{refs:{AccountType:[]}}});for(const name of ['account-browser.js','accounts-home.js'])vm.runInContext(readFileSync(new URL('../web/'+name,import.meta.url),'utf8'),ctx);return ctx}
test('the account section restores its last valid account without requiring the startup preference',async()=>{
 const storage=new Map(),opened=[],state={user:{id:'U'},book:{id:'book'},refs:{Account:[{AccountID:'bank',AccountTypeID:2,SortID:1},{AccountID:'fund',AccountTypeID:10,SortID:2}]}};
 const ctx=vm.createContext({state,localStorage:{getItem:key=>storage.get(key)||null,setItem:(key,value)=>storage.set(key,value)},openAccountLedger:async id=>opened.push(id)});
 for(const name of ['recording-preferences.js','account-browser.js'])vm.runInContext(readFileSync(new URL('../web/'+name,import.meta.url),'utf8'),ctx);
 assert.equal(ctx.viewPreferences().openLedger,false);ctx.rememberOpenedLedger('fund');await ctx.renderAccountStart();assert.equal(opened.at(-1),'fund');
 state.refs.Account[1].isHide=1;await ctx.renderAccountStart();assert.equal(opened.at(-1),'bank');state.refs.Account[1].isHide=0;state.refs.Account[1].isWriteoff=1;await ctx.renderAccountStart();assert.equal(opened.at(-1),'bank');
 state.book.id='other';await ctx.renderAccountStart();assert.equal(opened.at(-1),'bank');state.book.id='book';state.refs.Account[1].isWriteoff=0;await ctx.renderAccountStart();assert.equal(opened.at(-1),'fund');
 state.user.id='another-user';await ctx.renderAccountStart();assert.equal(opened.at(-1),'bank');
});
test('an empty account section keeps the account browser and can still open explicit management',async()=>{
 const nodes=new Map(),node=key=>{if(!nodes.has(key))nodes.set(key,{innerHTML:'',querySelectorAll:()=>[]});return nodes.get(key)};
 const calls=[],ctx=vm.createContext({state:{user:{id:'U'},book:{id:'B'},refs:{Account:[],AccountType:[]}},initialLedgerAccount:()=>null,viewPreferences:()=>({}),viewReadContext:()=>({current:()=>true}),modernData:async()=>({accounts:[]}),$:node,document:{querySelectorAll:()=>[]},writable:()=>false,esc:String,money:String,showAccountTypePicker(){},modernNavigate:async(...args)=>calls.push(args)});
 vm.runInContext(readFileSync(new URL('../web/account-browser.js',import.meta.url),'utf8'),ctx);await ctx.renderAccountStart();
 assert.match(node('#page').innerHTML,/选择一个账户，查看明细/);assert.match(node('#page').innerHTML,/fund-account-browser/);assert.match(node('#page').innerHTML,/全部账户与资产/);
 await node('#fundAllAccounts').onclick();assert.deepEqual(calls,[['accounts','management']]);
});
test('account filtering combines type, hidden visibility, bank names and normalized pinyin',()=>{
 const ctx=context(),rows=[{AccountID:'bank',AccountTypeID:2,AccountName:'工资卡',BankName:'合成银行'},{AccountID:'fund',AccountTypeID:10,AccountName:'基金'},{AccountID:'hidden',AccountTypeID:15,AccountName:'隐藏理财',isHide:1}],catalog=new Map(rows.map(row=>[row.AccountID,{...row,AccountNamePY:row.AccountID==='bank'?'Gong Zi Ka':''}]));
 const filter=extra=>Array.from(ctx.accountHomeFiltered(rows,catalog,{filter:'all',search:'',...extra}),r=>r.AccountID);
 assert.deepEqual(filter({search:'ＧＯＮＧ ＺＩ'}),['bank']);assert.deepEqual(filter({search:'合成银行'}),['bank']);assert.deepEqual(filter({filter:'Finance'}),['fund']);assert.deepEqual(filter({filter:'Finance',showHidden:true}),['fund','hidden']);
});
test('batch account selection excludes system, deleted and unavailable catalog rows',()=>{
 const ctx=context(),rows=[{AccountID:'normal',AccountTypeID:2},{AccountID:'system',AccountTypeID:2,isSystem:1},{AccountID:'deleted',AccountTypeID:2,isDeleted:1},{AccountID:'placeholder',AccountTypeID:0}],catalog=new Map(rows.map(row=>[row.AccountID,row]));
 assert.deepEqual(Array.from(ctx.accountHomeSelectable([...rows,{AccountID:'missing'}],catalog),r=>r.AccountID),['normal']);
});
