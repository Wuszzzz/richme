import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const context=()=>{const ctx=vm.createContext({state:{},sessionStorage:{getItem:()=>null},document:{addEventListener(){}}});for(const file of ['pickers.js','tag-workspace.js'])vm.runInContext(readFileSync(new URL('../web/'+file,import.meta.url),'utf8'),ctx);return ctx};
test('tag paste parsing preserves names and detects limits before import',()=>{
 const ctx=context();
 assert.deepEqual(Array.from(ctx.tagImportNames(' 周末\r\n酒店\n\n周末 ','lines')),['周末','酒店','周末']);
 assert.deepEqual(Array.from(ctx.tagImportNames('a，b,c','comma')),['a','b','c']);
 assert.deepEqual(Array.from(ctx.tagImportNames('a； b;c','semicolon')),['a','b','c']);
 assert.deepEqual(Array.from(ctx.tagImportNames('a \n b\tc','space')),['a','b','c']);
 for(const [text,separator]of [['','lines'],['a','bad'],['长'.repeat(101),'lines'],[Array.from({length:501},(_,i)=>i).join('\n'),'lines']])assert.throws(()=>ctx.tagImportNames(text,separator));
});
test('tag filters and exports retain every matching row past 500 with pinyin and groups',()=>{
 const ctx=context(),rows=Array.from({length:1203},(_,i)=>({TagID:String(i),TagName:'标签'+i,TagNamePY:'BiaoQian'+i,TagGroupID:i%2?'group':'',isHide:i===1202?1:0}));
 assert.equal(ctx.tagWorkspaceFiltered(rows,{hidden:'all',group:'all',search:''}).length,1203);
 assert.equal(ctx.tagWorkspaceFiltered(rows,{hidden:'visible',group:'all',search:''}).length,1202);
 assert.equal(ctx.tagWorkspaceFiltered(rows,{hidden:'hidden',group:'all',search:'ＢＱ１２０２'})[0].TagID,'1202');
 assert.equal(ctx.tagWorkspaceFiltered(rows,{hidden:'all',group:'group',search:''}).length,601);
 assert.equal(ctx.tagWorkspaceFiltered(rows,{hidden:'all',group:'TAGGROUP000000000000000000000000',search:''}).length,602);
});
