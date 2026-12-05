import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
function context(){const ctx=vm.createContext({state:{},sessionStorage:{getItem:()=>null}});for(const file of ['pickers.js','category-workspace.js'])vm.runInContext(readFileSync(new URL('../web/'+file,import.meta.url),'utf8'),ctx);return ctx}
const row=(id,parent,extra={})=>({SubjectID:id,SubjectFID:parent,SubjectName:id,SubjectNamePY:id,SubjectType:2,SortID:1,...extra});
test('category tree ordering retains siblings, levels and hidden ancestor paths',()=>{
 const ctx=context(),rows=[row('root','',{SortID:1}),row('second','root',{SortID:2}),row('first','root',{SortID:1,isHide:1}),row('grandchild','first'),row('income','',{SubjectType:1}),row('system','',{isSystem:1,SortID:0})];
 const view={type:'2',hidden:'all',system:false,branch:'all',search:''};
 assert.deepEqual(Array.from(ctx.categoryOrderedRows(rows,view),r=>[r.row.SubjectID,r.depth]),[['root',0],['first',1],['grandchild',2],['second',1]]);
 assert.deepEqual(Array.from(ctx.categoryOrderedRows(rows,{...view,hidden:'visible'}),r=>r.row.SubjectID),['root','grandchild','second']);
 assert.equal(ctx.categoryPath(rows[3],rows),'root / first');
 assert.deepEqual(Array.from(ctx.categoryOrderedRows(rows,{...view,branch:'first'}),r=>r.row.SubjectID),['first','grandchild']);
 assert.equal(ctx.categoryOrderedRows(rows,{...view,system:true}).length,5);
});
test('category traversal is bounded for legacy cycles and retains 1203 matching leaves',()=>{
 const ctx=context(),rows=[row('parent','')];for(let i=0;i<1203;i++)rows.push(row('leaf'+i,'parent',{SubjectName:'合成项目'+i,SubjectNamePY:'HeChengXiangMu'+i,SortID:i}));
 const view={type:'2',hidden:'all',system:false,branch:'all',search:''};assert.equal(ctx.categoryOrderedRows(rows,view).length,1204);assert.equal(ctx.categoryDescendants(rows,'parent').size,1204);
 assert.equal(ctx.categoryOrderedRows(rows,{...view,search:'ｈｃｘｍ１２０２'})[0].row.SubjectID,'leaf1202');
 const cycle=[row('a','b'),row('b','a')];assert.equal(ctx.categoryOrderedRows(cycle,view).length,2);assert.equal(ctx.categoryDescendants(cycle,'a').size,2);assert.ok(ctx.categoryPath(cycle[0],cycle).length<20);
});
test('category symbol respects the saved enable flag and required parent candidates exclude descendants',()=>{
 const ctx=context();assert.equal(ctx.subjectIconText({SubjectIcon:'原图标',SubjectIconSymbol:'🍜',SubjectIconSymbolEnable:0}),'原图标');assert.equal(ctx.subjectIconText({SubjectIcon:'原图标',SubjectIconSymbol:'🍜',SubjectIconSymbolEnable:1}),'🍜');
 const rows=[row('a',''),row('b','a'),row('c','b'),row('outside','')],excluded=ctx.categoryDescendants(rows,'a');assert.deepEqual(rows.filter(r=>!excluded.has(r.SubjectID)).map(r=>r.SubjectID),['outside']);
});
