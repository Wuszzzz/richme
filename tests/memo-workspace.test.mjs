import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/memo-workspace.js',import.meta.url),'utf8');
const ctx=vm.createContext({TextEncoder});vm.runInContext(source,ctx);
test('memo picker keeps all matching records with pinyin initials and normalized search',()=>{
 const rows=Array.from({length:1203},(_,i)=>({id:String(i),text:'午餐备注'+String(i).padStart(4,'0'),pinyin:'WuCanBeiZhu'+String(i).padStart(4,'0')}));assert.equal(rows.filter(r=>ctx.memoMatches(r,'')).length,1203);assert.equal(rows.filter(r=>ctx.memoMatches(r,'wcbz1202')).length,1);assert.equal(rows.filter(r=>ctx.memoMatches(r,'午餐备注１２０２')).length,1);
});
test('memo insertion preserves typed text until append or replace is chosen and enforces transaction length',()=>{
 assert.equal(ctx.memoInsertValue('已填写\n第二行','常用文字','append'),'已填写\n第二行\n常用文字');assert.equal(ctx.memoInsertValue('已填写\n','常用文字','append'),'已填写\n常用文字');assert.equal(ctx.memoInsertValue('已有内容','常用文字','replace'),'常用文字');assert.equal(ctx.memoInsertValue('','常用文字','append'),'常用文字');assert.throws(()=>ctx.memoInsertValue('字'.repeat(1333),'字','append'),/过长/);
});
test('binding a memo button leaves the existing form and draft intact',()=>{
 let inserted,opened;const text={value:'草稿',after(el){inserted=el}},form={elements:{remark:text},querySelector:()=>null},scope=vm.createContext({TextEncoder,document:{createElement:()=>({dataset:{}})},notice(){}});vm.runInContext(source,scope);scope.showMemoPresets=async options=>opened=options;scope.bindRecordMemos(form);assert.equal(text.value,'草稿');assert.equal(inserted.type,'button');inserted.onclick();assert.equal(opened.target,text);
});
