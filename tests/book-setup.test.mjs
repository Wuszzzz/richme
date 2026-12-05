import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {randomUUID} from 'node:crypto';

const source=readFileSync(new URL('../web/book-setup.js',import.meta.url),'utf8');
function flow({create=async()=>({id:'new',name:'家庭日常',emoji:'🏠'}),load}={}){
 const node=()=>({value:'',textContent:'',innerHTML:'',disabled:false,checked:false,attributes:{},setAttribute(k,v){this.attributes[k]=v},focus(){},classList:{toggle(){},add(){}}});
 const ids=['newBookName','bookCreateConsent','bookCreateNext','bookCreateBack','bookCreateCancel','bookDetails','bookReview','bookDetailsStep','bookReviewStep','bookEmojiPreview','bookReviewName','bookReviewEmoji'];
 const nodes=Object.fromEntries(ids.map(id=>['#'+id,node()]));nodes['.modal-buttons']=node();
 const emojis=['📒','🏠','✈️'].map(emoji=>({...node(),dataset:{bookEmoji:emoji}}));
 const form={isConnected:true,querySelector:s=>nodes[s],querySelectorAll:s=>s==='[data-book-emoji]'?emojis:[]};
 const modal={...node(),open:true,close(){this.open=false}};const error=node();let writes=[],loads=0;
 const state={user:{id:'owner'},token:'token',books:[{name:'已有账本',id:'old'}],book:{id:'old'}};
 const ctx=vm.createContext({state,navigator:{onLine:true},crypto:{randomUUID},esc:String,$:s=>s==='#modalForm'?form:s==='#modal'?modal:error,dialog(){},requestModalClose(){modal.close()},confirmDiscardChanges:async()=>false,notice(){},api:async(path,method,body)=>{writes.push(structuredClone({path,method,body}));return create(body)},loadBooks:async id=>{loads++;if(load)return load(state,id,loads);state.book={id}}});
 vm.runInContext(source,ctx);ctx.openBookCreation();
 return {ctx,state,nodes,form,modal,error,writes,emojis,submit:()=>form.onsubmit({preventDefault(){}}),loads:()=>loads};
}
function draft(f){f.nodes['#newBookName'].value='  家庭日常  ';f.emojis[1].onclick()}

test('details only advance to review; explicit confirmation is required to create',async()=>{
 const f=flow();draft(f);await f.submit();assert.equal(f.writes.length,0);assert.equal(f.nodes['#bookReviewName'].textContent,'家庭日常');assert.equal(f.nodes['#bookReviewEmoji'].textContent,'🏠');
 await f.submit();assert.equal(f.writes.length,0);assert.match(f.error.textContent,/勾选确认/);
 f.nodes['#bookCreateBack'].onclick();assert.equal(f.nodes['#newBookName'].value,'家庭日常');assert.equal(f.nodes['#bookCreateConsent'].checked,false);
 await f.submit();f.nodes['#bookCreateConsent'].checked=true;await f.submit();
 assert.equal(f.writes.length,1);assert.deepEqual({...f.writes[0].body,request_id:''},{name:'家庭日常',emoji:'🏠',currency:'CNY',request_id:''});assert.equal(f.modal.open,false);
});
test('duplicate and empty names never advance to a creation request',async()=>{
 for(const name of ['  ','已有账本']){const f=flow();f.nodes['#newBookName'].value=name;await f.submit();assert.equal(f.writes.length,0);assert.notEqual(f.error.textContent,'')}
});
test('double submission creates once and failed network responses replay the same intent',async()=>{
 let finish;const f=flow({create:()=>new Promise(resolve=>finish=resolve)});draft(f);await f.submit();f.nodes['#bookCreateConsent'].checked=true;
 const saving=f.submit();await f.submit();assert.equal(f.writes.length,1);assert.equal(f.state.recordBusy,true);finish({id:'new',name:'家庭日常',emoji:'🏠'});await saving;assert.equal(f.state.recordBusy,false);
 let attempt=0;const retry=flow({create:async()=>{if(++attempt===1)throw Error('连接断开');return {id:'new',name:'家庭日常',emoji:'🏠'}}});draft(retry);await retry.submit();retry.nodes['#bookCreateConsent'].checked=true;await retry.submit();assert.equal(retry.nodes['#bookCreateBack'].disabled,true);await retry.submit();assert.deepEqual(retry.writes[0],retry.writes[1]);
});
test('a book created before a read failure is reopened without creating again',async()=>{
 const f=flow({load:(state,id,count)=>{state.book={id};state.bookLoadError=count===1?'读取失败':''}});draft(f);await f.submit();f.nodes['#bookCreateConsent'].checked=true;await f.submit();
 assert.equal(f.writes.length,1);assert.equal(f.modal.open,true);assert.match(f.error.textContent,/账本已创建/);await f.submit();assert.equal(f.writes.length,1);assert.equal(f.loads(),2);assert.equal(f.modal.open,false);
});
test('a changed session cannot submit a creation or finish another user modal',async()=>{
 const f=flow();draft(f);await f.submit();f.nodes['#bookCreateConsent'].checked=true;f.state.token='different-session';await f.submit();assert.equal(f.writes.length,0);
});
