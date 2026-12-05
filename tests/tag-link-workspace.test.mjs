import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

test('a tag editor read finishing after a book switch cannot open the old book form',async()=>{
 let current=true,resolve,opened=0;
 const context=vm.createContext({writable:()=>true,bookReadContext:()=>({root:'/books/a/native',current:()=>current}),api:()=>new Promise(r=>resolve=r),dialog:()=>opened++});
 vm.runInContext(readFileSync(new URL('../web/tag-link-workspace.js',import.meta.url),'utf8'),context);
 const pending=context.editTagLinks('Account',[{id:'a',revision:1}],()=>{});
 current=false;resolve({rows:[]});await pending;assert.equal(opened,0);
});

function modalContext(){
 const nodes={};function node(){return {dataset:{},classList:{remove(){}},cloneNode:()=>node(),replaceWith(n){nodes['#modalForm']=n},close(){this.open=false},showModal(){this.open=true}}}
 for(const key of ['#modal','#modalForm','#modalTitle','#modalError','#cancelModal'])nodes[key]=node();
 const context=vm.createContext({state:{},$:key=>nodes[key],FormData:class{},enhanceAccountSelects(){},enhanceRecordPickers(){},async init(){}});
 const source=readFileSync(new URL('../web/workspace.js',import.meta.url),'utf8');
 vm.runInContext(source.slice(source.indexOf('function dialog('),source.indexOf("\n$('#modalClose')")),context);
 return {context,nodes};
}

test('a rejected tag preview keeps confirmation blocked until another preview succeeds',async()=>{
 const {context,nodes}=modalContext(),button={disabled:false,dataset:{}};
 context.dialog('标签','',async()=>{button.dataset.blocked='1';throw Error('请重新预览')});
 await nodes['#modalForm'].onsubmit({preventDefault(){},submitter:button,target:{}});
 assert.equal(button.disabled,true);assert.equal(nodes['#modalError'].textContent,'请重新预览');assert.equal(nodes['#modal'].open,true);
 delete button.dataset.blocked;context.dialog('标签','',async()=>{});
 await nodes['#modalForm'].onsubmit({preventDefault(){},submitter:button,target:{}});
 assert.equal(button.disabled,false);assert.equal(nodes['#modal'].open,false);
});

test('ordinary validation errors keep the form editable for correction',async()=>{
 const {context,nodes}=modalContext(),button={disabled:false,dataset:{}};
 context.dialog('普通资料','',async()=>{throw Error('名称必填')});
 await nodes['#modalForm'].onsubmit({preventDefault(){},submitter:button,target:{}});
 assert.equal(button.disabled,false);assert.equal(nodes['#modal'].open,true);assert.equal(nodes['#modalError'].textContent,'名称必填');
});
