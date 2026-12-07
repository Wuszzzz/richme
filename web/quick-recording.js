'use strict';

// Only navigation goes into history. Draft amounts, notes and attachments stay in the form.
let quickRecordingSession=null;
function quickRecordingMobile(){return matchMedia('(max-width:760px)').matches}
function quickRecordingItems(menu=pixiuRecordMenu,workflows=state.workflows||[]){
 const rows=[],seen=new Set();
 function add(node,parent){const id=node.kind?'kind:'+node.kind:node.action==='batch'?'batch:'+node.table:node.action==='import'?'import:'+node.source:'';if(!id||seen.has(id))return;seen.add(id);rows.push({...node,id,parent:parent||'日常记账',name:node.kind==='expense'?'支出':node.name})}
 function visit(nodes,parent=''){let group=parent;for(const node of nodes){if(!node)continue;if(node.header){group=node.header;continue}if(node.children)visit(node.children,node.name==='更多'?'':node.name);else add(node,group)}}
 add({name:'收入',kind:'income'},'日常记账');visit(menu);
 for(const workflow of workflows)if(workflow.kind)add({name:workflow.name,kind:workflow.kind},workflow.group||'其他业务');
 for(const kind of ['expense','income'])for(const category of quickRecordingCategories(kind))rows.push({id:'subject:'+category.SubjectID,kind,category_id:category.SubjectID,name:category.SubjectName,parent:(kind==='income'?'收入项目':'支出项目')+' · '+categoryPath(category,state.refs.Subject||[]),emoji:subjectIconText(category)});
 return rows;
}
function quickRecordingShortcuts(items=quickRecordingItems(),preferences=recordingPreferenceState()){
 const ids=Array.isArray(preferences.quickRecording)?preferences.quickRecording:[],byID=new Map(items.map(row=>[row.id,row]));
 return [...new Set(ids.filter(id=>typeof id==='string'))].map(id=>byID.get(id)).filter(row=>row&&(row.category_id||!['expense','income'].includes(row.kind))).slice(0,12);
}
function quickRecordingCategories(kind,rows=state.refs.Subject||[]){
 const type=kind==='income'?1:2,parents=new Set(rows.filter(row=>!row.isDeleted).map(row=>row.SubjectFID));
 return rows.filter(row=>!row.isDeleted&&!row.isHide&&Number(row.SubjectType)===type&&!parents.has(row.SubjectID)).sort(categoryCompare);
}
function quickRecordingScope(){return state.user?.id+':'+state.book?.id}
function enhanceQuickRecordEntry(existing,kind){
 if(!quickRecordingMobile())return;
 $('#modal').classList.add('quick-record-entry');
 if(existing||$('#quickRecordBack'))return;
 $('#modal .modal-head').insertAdjacentHTML('afterbegin',quickRecordingHeader(true));
 $('#quickRecordBack').onclick=()=>quickRecordingBack(['income','expense'].includes(kind)?'record-'+kind:'record-more');
}
function quickRecordingEnsure(options={}){if(!quickRecordingSession||quickRecordingSession.scope!==quickRecordingScope())quickRecordingSession={scope:quickRecordingScope(),options,entry:null};return quickRecordingSession}
function quickRecordingGo(panel,options={}){return openAppPanel(panel,options).catch(notice)}
function openQuickRecording(options={}){return quickRecordingGo('record-start',{params:{reset:true,options}})}
function quickRecordingBack(panel='record-start'){
 if(appRouter.active?.recordBack)history.back();else quickRecordingGo(panel,{replace:true});
}
function quickRecordingHeader(back){return back?'<button type="button" id="quickRecordBack" class="dialog-back-button" aria-label="返回上一步"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m11.5 5-5 5 5 5"/></svg></button>':''}
function quickRecordingIcon(row){return row.emoji||({income:'↙',expense:'↗',transfer:'⇄',balance:'≋',refund:'↩',exchange:'⇄'})[row.kind]||({'债权':'🤝','债务':'💳','债券':'📜','信用卡交易':'💳','开放式基金':'📈','基金':'📈','上市证券':'📊','保险':'🛡️','银行存取款':'🏦','网络账户交易':'📱','账单导入':'📥','批量记账模版':'🧾'})[row.parent]||'＋'}
function quickRecordingDirectionIcon(kind){return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 7h15a1 1 0 0 1 1 1v11H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h12v3"/><path d="M16 11h5v5h-5a2.5 2.5 0 0 1 0-5Z"/><path d="M7 12h5"/>'+(kind==='income'?'<path d="M9.5 9.5v5"/>':'')+'</svg>'}
function quickRecordingBusinessIcon(row){
 const paths=row.kind==='transfer'||row.kind==='exchange'?'<path d="M4 8h15m-4-4 4 4-4 4M20 16H5m4-4-4 4 4 4"/>':/debt|receivable|payable|prepay|advance|reimburse/.test(row.kind||'')?'<path d="M8 7h8M8 12h5M8 17h8"/><rect x="4" y="3" width="16" height="18" rx="3"/>':/fund|security|bond|wealth|money/.test(row.kind||'')?'<path d="M4 4v16h16M7 14l4-5 4 3 5-7"/>':'<rect x="4" y="3" width="16" height="18" rx="3"/><path d="M8 8h8M8 12h8M8 16h5"/>';
 return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round">'+paths+'</svg>';
}
function quickRecordingItemHTML(row,configure=false,selected=new Set()){
 const content='<span class="quick-record-icon" aria-hidden="true">'+esc(quickRecordingIcon(row))+'</span><span class="quick-record-item-name"><b>'+esc(row.name)+'</b><small class="quick-record-parent">'+esc(row.parent)+'</small></span>';
 return configure?'<label class="quick-record-option">'+content+'<input type="checkbox" data-quick-select="'+esc(row.id)+'" '+(selected.has(row.id)?'checked':'')+' aria-label="快捷记账：'+esc(row.name)+'"></label>':'<button type="button" data-quick-item="'+esc(row.id)+'" class="quick-record-item">'+content+'<span aria-hidden="true">›</span></button>';
}
async function quickRecordingActivate(item){
 const session=quickRecordingEnsure();
 if(['income','expense'].includes(item.kind)&&!item.category_id)return quickRecordingGo('record-'+item.kind);
 if(item.kind){session.entry={...item};return quickRecordingGo('record-entry')}
 if(item.action==='batch')return showBatchTemplatePicker(item.table,item.name);
 if(item.action==='import')return openStatementWizard(item.source,item.name,{account_id:session.options.account_id,to_account_id:item.source==='fund'?session.options.account_id:undefined});
}
async function showQuickRecordingPage(panel,{reset=false,options={}}={}){
 if(!writable()||!state.book)return;
 if(reset)quickRecordingSession={scope:quickRecordingScope(),options,entry:null};
 const session=quickRecordingEnsure(),context=bookReadContext(),items=quickRecordingItems(recordingMenuForContext(session.options));
 if(panel==='record-entry'&&session.entry){
  const item=session.entry;
  await openRecordForm(null,{...session.options,kind:item.kind,display_name:item.name,amortization:item.amortization,defaults:item.category_id?{category_id:item.category_id}:undefined});
  if(!context.current()||!$('#modal').open)return;
  return;
 }
 if(panel==='record-entry')panel='record-start';
 const configuring=panel==='record-shortcuts',category=['record-expense','record-income'].includes(panel),kind=panel==='record-income'?'income':'expense',title=configuring?'配置快捷记账':category?'选择'+(kind==='income'?'收入':'支出')+'项目':panel==='record-more'?'更多记账':'记一笔';
 dialog(title,'<div id="quickRecordContent"></div>',async()=>{});
 if(panel!=='record-start')$('#modal .modal-head').insertAdjacentHTML('afterbegin',quickRecordingHeader(true));
 $('#modal').classList.add('quick-record-dialog');
 const form=$('#modalForm'),content=$('#quickRecordContent'),footer=form.querySelector('.modal-buttons');
 const valid=()=>context.current()&&form.isConnected&&$('#modalForm')===form;
 const back=$('#quickRecordBack');if(back)back.onclick=()=>quickRecordingBack();
 if(panel==='record-start'){
  $('#modal').classList.add('quick-record-start');
  content.innerHTML='<div class="quick-record-directions"><button type="button" data-quick-direction="expense"><span aria-hidden="true">'+quickRecordingDirectionIcon('expense')+'</span><b>支出</b><i aria-hidden="true">›</i></button><button type="button" data-quick-direction="income"><span aria-hidden="true">'+quickRecordingDirectionIcon('income')+'</span><b>收入</b><i aria-hidden="true">›</i></button></div><div class="quick-record-shortcut-heading"><h3>快捷记账</h3><button type="button" id="quickRecordConfigure">配置快捷记账</button></div><div class="quick-record-shortcut-list">'+quickRecordingShortcuts(items).map(row=>'<button type="button" data-quick-item="'+esc(row.id)+'" class="quick-record-tile"><span class="quick-record-tile-icon" aria-hidden="true">'+(row.emoji?esc(row.emoji):quickRecordingBusinessIcon(row))+'</span><b>'+esc(row.name)+'</b>'+(row.parent!=='日常记账'?'<small>'+esc(row.parent)+'</small>':'')+'</button>').join('')+'<button type="button" id="quickRecordMore" class="quick-record-tile quick-record-tile-more"><span class="quick-record-tile-icon" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M5 6h4M5 12h4M5 18h4M15 6h4M15 12h4M15 18h4"/></svg></span><b>更多</b><small>其他收支项</small></button></div>';
  content.querySelectorAll('[data-quick-direction]').forEach(button=>button.onclick=()=>quickRecordingGo('record-'+button.dataset.quickDirection));
  $('#quickRecordConfigure').onclick=()=>quickRecordingGo('record-shortcuts');$('#quickRecordMore').onclick=()=>quickRecordingGo('record-more');
  content.querySelectorAll('[data-quick-item]').forEach(button=>button.onclick=()=>quickRecordingActivate(items.find(item=>item.id===button.dataset.quickItem)).catch(notice));
  footer.remove();return;
 }
 if(category){
  const rows=quickRecordingCategories(kind),all=state.refs.Subject||[];let page=0,query='';
  content.innerHTML='<p class="quick-record-hint">选择项目后填写金额和账户</p><input id="quickRecordSearch" type="search" placeholder="搜索项目或上级分类" aria-label="搜索收支项目"><div id="quickRecordResults" class="quick-record-categories"></div><div id="quickRecordPager" class="quick-record-pager"></div>';
  const draw=()=>{const filtered=rows.filter(row=>pickerMatches('Subject',row,query)||pickerMatches('Tag',{TagName:categoryPath(row,all)},query)),pages=Math.max(1,Math.ceil(filtered.length/24));page=Math.min(page,pages-1);
   $('#quickRecordResults').innerHTML=filtered.slice(page*24,(page+1)*24).map(row=>'<button type="button" data-quick-category="'+esc(row.SubjectID)+'"><span class="quick-record-category-icon">'+esc(subjectIconText(row))+'</span><b>'+esc(row.SubjectName)+'</b><small>'+esc(categoryPath(row,all))+'</small></button>').join('')||'<p class="empty">没有匹配的项目，可以新增一个。</p>';
   content.querySelectorAll('[data-quick-category]').forEach(button=>button.onclick=()=>{session.entry={kind,name:kind==='income'?'收入':'支出',category_id:button.dataset.quickCategory};quickRecordingGo('record-entry')});
   drawQuickRecordingPager(filtered.length,page,24,next=>{page=next;draw();content.scrollIntoView({block:'start'})});
  };$('#quickRecordSearch').oninput=e=>{query=e.target.value;page=0;draw()};draw();
  footer.innerHTML='<button type="button" id="quickRecordNewCategory">＋ 新增'+(kind==='income'?'收入':'支出')+'项目</button>';
  $('#quickRecordNewCategory').onclick=()=>{const origin=$('#quickRecordNewCategory');openSearchPicker({kind:'Subject',title:'选择'+(kind==='income'?'收入':'支出')+'项目',categoryType:kind==='income'?1:2,allowed:new Set(rows.map(row=>row.SubjectID)),origin,onPick:id=>{if(!valid())return;session.entry={kind:state.refs.Subject.find(row=>row.SubjectID===id)?.SubjectType===1?'income':'expense',category_id:id};quickRecordingGo('record-entry')},startCreate:true})};return;
 }
 const allowed=items.filter(item=>item.category_id||!['income','expense'].includes(item.kind)),selected=new Set(quickRecordingShortcuts(items).map(row=>row.id));let query='',group='',page=0;
 content.innerHTML='<p class="quick-record-hint">'+(configuring?'收入、支出固定保留。选择最多 12 个分类或业务，保存到当前设备与账本。':'直接选择具体业务，填写后保存。')+'</p><input id="quickRecordSearch" type="search" placeholder="搜索业务，例如还款、基金申购" aria-label="搜索记账业务"><div class="quick-record-groups" id="quickRecordGroups"></div><div class="quick-record-list" id="quickRecordResults"></div><div id="quickRecordPager" class="quick-record-pager"></div>';
 const groupFor=row=>row.category_id?(row.kind==='income'?'收入项目':'支出项目'):row.parent,groups=['',...new Set(allowed.map(groupFor))];$('#quickRecordGroups').innerHTML=groups.map((name,index)=>'<button type="button" data-quick-group="'+index+'">'+esc(name||'全部')+'</button>').join('');
 const initial=JSON.stringify([...selected]);
 const draw=()=>{if(!valid())return;const term=query.normalize('NFKC').toLocaleLowerCase().trim(),filtered=allowed.filter(row=>(!group||group===groupFor(row))&&(!term||(row.name+' '+row.parent).toLocaleLowerCase().includes(term)));page=Math.min(page,Math.max(0,Math.ceil(filtered.length/20)-1));
  $('#quickRecordResults').innerHTML=filtered.slice(page*20,(page+1)*20).map(row=>quickRecordingItemHTML(row,configuring,selected)).join('')||'<div class="empty">没有匹配的记账业务</div>';
  content.querySelectorAll('[data-quick-select]').forEach(input=>input.onchange=()=>{if(input.checked&&selected.size>=12){input.checked=false;$('#modalError').textContent='最多添加 12 个快捷项目';return}$('#modalError').textContent='';if(input.checked)selected.add(input.dataset.quickSelect);else selected.delete(input.dataset.quickSelect);$('#quickRecordSelected').textContent='已选 '+selected.size+' / 12'});
  content.querySelectorAll('[data-quick-item]').forEach(button=>button.onclick=()=>quickRecordingActivate(items.find(item=>item.id===button.dataset.quickItem)).catch(notice));
  content.querySelectorAll('[data-quick-group]').forEach(button=>button.setAttribute('aria-pressed',String(groups[Number(button.dataset.quickGroup)]===group)));
  drawQuickRecordingPager(filtered.length,page,20,next=>{page=next;draw()});
 };
 $('#quickRecordSearch').oninput=e=>{query=e.target.value;page=0;draw()};content.querySelectorAll('[data-quick-group]').forEach(button=>button.onclick=()=>{group=groups[Number(button.dataset.quickGroup)];page=0;draw()});
 if(configuring){
  footer.innerHTML='<span id="quickRecordSelected">已选 '+selected.size+' / 12</span><button type="button" id="quickRecordSave" class="primary">保存快捷记账</button>';
  state.recordCloseGuard=async()=>JSON.stringify([...selected])===initial||await confirmDiscardChanges('快捷记账配置尚未保存，确定放弃？');
  $('#quickRecordSave').onclick=async()=>{if(!valid())return;try{const value=recordingPreferenceState();value.quickRecording=[...selected];localStorage.setItem(recordingPreferenceKey(),JSON.stringify(value));state.recordCloseGuard=null;await quickRecordingGo('record-start',{replace:true})}catch{if(valid())$('#modalError').textContent='保存失败，请检查浏览器本地存储后重试。'}};
 }else{footer.innerHTML='<button type="button" id="quickRecordConfigure">配置快捷记账</button>';$('#quickRecordConfigure').onclick=()=>quickRecordingGo('record-shortcuts')}
 draw();
}
function drawQuickRecordingPager(total,page,size,onPage){
 const pager=$('#quickRecordPager');pager.innerHTML='<span>'+total+' 项</span>'+(total>size?'<button type="button" data-quick-prev '+(!page?'disabled':'')+'>上一页</button><span>'+(page+1)+' / '+Math.ceil(total/size)+'</span><button type="button" data-quick-next '+((page+1)*size>=total?'disabled':'')+'>下一页</button>':'');
 const prev=pager.querySelector('[data-quick-prev]'),next=pager.querySelector('[data-quick-next]');if(prev)prev.onclick=()=>onPage(page-1);if(next)next.onclick=()=>onPage(page+1);
}
