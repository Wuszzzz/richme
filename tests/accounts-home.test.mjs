import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
function context(){const ctx=vm.createContext({state:{refs:{AccountType:[]}}});for(const name of ['account-browser.js','accounts-home.js'])vm.runInContext(readFileSync(new URL('../web/'+name,import.meta.url),'utf8'),ctx);return ctx}
test('account filtering combines type, hidden visibility, bank names and normalized pinyin',()=>{
 const ctx=context(),rows=[{AccountID:'bank',AccountTypeID:2,AccountName:'工资卡',BankName:'合成银行'},{AccountID:'fund',AccountTypeID:10,AccountName:'基金'},{AccountID:'hidden',AccountTypeID:15,AccountName:'隐藏理财',isHide:1}],catalog=new Map(rows.map(row=>[row.AccountID,{...row,AccountNamePY:row.AccountID==='bank'?'Gong Zi Ka':''}]));
 const filter=extra=>Array.from(ctx.accountHomeFiltered(rows,catalog,{filter:'all',search:'',...extra}),r=>r.AccountID);
 assert.deepEqual(filter({search:'ＧＯＮＧ ＺＩ'}),['bank']);assert.deepEqual(filter({search:'合成银行'}),['bank']);assert.deepEqual(filter({filter:'Finance'}),['fund']);assert.deepEqual(filter({filter:'Finance',showHidden:true}),['fund','hidden']);
});
test('batch account selection excludes system, deleted and unavailable catalog rows',()=>{
 const ctx=context(),rows=[{AccountID:'normal',AccountTypeID:2},{AccountID:'system',AccountTypeID:2,isSystem:1},{AccountID:'deleted',AccountTypeID:2,isDeleted:1},{AccountID:'placeholder',AccountTypeID:0}],catalog=new Map(rows.map(row=>[row.AccountID,row]));
 assert.deepEqual(Array.from(ctx.accountHomeSelectable([...rows,{AccountID:'missing'}],catalog),r=>r.AccountID),['normal']);
});
