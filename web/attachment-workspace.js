'use strict';

function attachmentWorkspaceQuery(view,etag=''){
 return new URLSearchParams({search:view.search||'',start:view.start||'',end:view.end||'',availability:view.availability||'',media:view.media||'',sort:view.sort||'date_desc',offset:etag?0:view.offset||0,limit:20,...(etag?{etag}:{})});
}
function attachmentSize(bytes){return bytes<1024?bytes+' B':bytes<1048576?(bytes/1024).toFixed(1)+' KB':(bytes/1048576).toFixed(1)+' MB'}
function attachmentSourceLabel(row){return row.transaction_alive?[row.date,row.type,row.remark].filter(Boolean).join(' · '):row.source_type===0?'原账目已删除或未迁入':'其他资料附件'}

async function showAttachmentWorkspace(){
 const context=bookReadContext(),view=state.attachmentView?.book===state.book.id?state.attachmentView:(state.attachmentView={book:state.book.id,search:'',start:'',end:'',availability:'',media:'',sort:'date_desc',offset:0});
 dialog('附件中心','<p class="file-info">查看当前账本已保存的附件及关联账目。打包下载包含全部筛选结果和清单；原文件尚未迁入的项目会在清单中注明。</p><div class="attachment-search">'+input('attachment_search','搜索附件',view.search,'type="search" maxlength="200" placeholder="文件名、扩展名或账目备注"')+'</div><details class="attachment-filter-details"><summary>类型、日期与排序</summary><div class="form-grid">'+select('attachment_availability','文件状态',[['','全部'],['available','可以下载'],['missing','原文件尚未迁入']].map(([v,n])=>opt(v,n,v===view.availability)).join(''))+select('attachment_media','附件类型',[['','全部类型'],['image','图片'],['pdf','PDF'],['other','其他文件']].map(([v,n])=>opt(v,n,v===view.media)).join(''))+select('attachment_sort','排序方式',[['date_desc','交易日期从新到旧'],['date_asc','交易日期从旧到新'],['name','按文件名']].map(([v,n])=>opt(v,n,v===view.sort)).join(''))+input('attachment_start','交易开始日期',view.start,'type="date"')+input('attachment_end','交易结束日期',view.end,'type="date"')+'</div></details><div class="tag-link-toolbar"><button type="button" id="attachmentFilter">筛选</button><button type="button" id="attachmentReset">清除筛选</button><button type="button" id="attachmentRefresh">刷新附件</button><button type="button" id="attachmentExport" class="primary">下载全部筛选附件</button></div><p id="attachmentSummary" role="status"></p><div id="attachmentWorkspaceRows" class="attachment-workspace-list"></div><div id="attachmentWorkspacePager" class="pager"></div>',async()=>{});
 $('#modal').classList.add('life-dialog','fund-dialog');lifeCloseOnly();
 const form=$('#modalForm'),find=id=>form.querySelector('#'+id),valid=()=>context.current()&&form.isConnected&&$('#modal').open;
 let data=null,serial=0,loading=false,busy=false;
 state.recordCloseGuard=()=>!busy;
 function controls(){
  if(!valid())return;
  for(const el of form.querySelectorAll('input,select,button'))el.disabled=busy;
  find('attachmentExport').disabled=busy||loading||!data?.total;
  for(const el of form.querySelectorAll('[data-attachment-download],[data-attachment-transaction]'))el.disabled=busy||loading;
  for(const [id,disabled]of [['attachmentPrevious',view.offset===0],['attachmentNext',!data||view.offset+20>=data.total]]){const el=find(id);if(el)el.disabled=busy||loading||disabled}
  find('attachmentSummary').textContent=loading?'正在读取附件…':data?'筛选 '+data.total+' 项 · 可下载 '+data.available+' 项 · 原文件未迁入 '+data.missing+' 项 · '+attachmentSize(data.bytes):'未能读取附件，请刷新重试';
 }
 const report=error=>{if(valid())$('#modalError').textContent=error.status===409?'附件或关联账目已变化，请刷新后重新下载。':error.message};
 async function read(){
  if(!valid()||busy)return;const sequence=++serial;loading=true;data=null;controls();
  try{
   const result=await api(context.root+'/attachments?'+attachmentWorkspaceQuery(view));
   if(!valid()||sequence!==serial)return;
   if(view.offset&&view.offset>=result.total){view.offset=Math.max(0,Math.ceil(result.total/20)-1)*20;return await read()}
   data=result;draw();
  }catch(error){if(valid()&&sequence===serial){find('attachmentWorkspaceRows').textContent='';find('attachmentWorkspacePager').textContent='';report(error)}}
  finally{if(valid()&&sequence===serial){loading=false;controls()}}
 }
 async function download(path,name){
  if(busy||loading||!valid())return;busy=true;controls();$('#modalError').textContent='';
  try{
   const response=await fetch('/api'+context.root+path,{headers:{Authorization:'Bearer '+state.token},cache:'no-store'});
   if(!response.ok){let detail;try{detail=await response.json()}catch{}const error=Error(detail?.error||'附件下载失败，请确认已连接服务器');error.status=response.status;throw error}
   const blob=await response.blob();if(!valid())return;await downloadBlob(blob,name);
  }catch(error){report(error)}finally{busy=false;controls()}
 }
 function draw(){
  find('attachmentWorkspaceRows').innerHTML=data.rows.map(row=>'<article><div class="attachment-workspace-info"><b>'+esc(row.name||'附件')+'</b><small>'+esc(attachmentSourceLabel(row))+'</small><small>'+esc(row.available?attachmentSize(row.size)+' · '+(row.mime||row.extension||'文件'):'原文件尚未迁入')+'</small></div><div class="attachment-workspace-actions">'+(row.transaction_alive?'<button type="button" data-attachment-transaction="'+esc(row.id)+'">查看账目</button>':'')+(row.available?'<button type="button" data-attachment-download="'+esc(row.id)+'">下载</button>':'<span class="life-pill">缺少原文件</span>')+'</div></article>').join('')||'<div class="empty">没有匹配的附件</div>';
  find('attachmentWorkspacePager').innerHTML='<span>'+(data.total?view.offset+1:0)+'–'+Math.min(view.offset+20,data.total)+' / '+data.total+'</span><button type="button" id="attachmentPrevious">上一页</button><button type="button" id="attachmentNext">下一页</button>';
  find('attachmentPrevious').onclick=()=>{view.offset=Math.max(0,view.offset-20);read()};find('attachmentNext').onclick=()=>{view.offset+=20;read()};
  for(const button of form.querySelectorAll('[data-attachment-download]'))button.onclick=()=>{const row=data.rows.find(r=>r.id===button.dataset.attachmentDownload);download('/attachments/'+encodeURIComponent(row.id),row.name||'附件')};
  for(const button of form.querySelectorAll('[data-attachment-transaction]'))button.onclick=async()=>{
   if(busy||loading||!valid())return;const row=data.rows.find(r=>r.id===button.dataset.attachmentTransaction);busy=true;controls();
   try{await loadTransaction(row.source_id);if(context.current()&&$('#modal').open){const back=document.createElement('button');back.type='button';back.textContent='返回附件中心';back.onclick=()=>showAttachmentWorkspace().catch(notice);$('#modalForm .modal-buttons').prepend(back)}}catch(error){report(error)}finally{busy=false;controls()}
  };
 }
 function apply(){
  if(busy)return;const f=form.elements,start=f.attachment_start.value,end=f.attachment_end.value;
  if(start&&end&&start>end){$('#modalError').textContent='结束日期不能早于开始日期';return}
  Object.assign(view,{search:f.attachment_search.value.trim(),start,end,availability:f.attachment_availability.value,media:f.attachment_media.value,sort:f.attachment_sort.value,offset:0});$('#modalError').textContent='';read();
 }
 find('attachmentFilter').onclick=apply;
 find('attachmentRefresh').onclick=()=>{$('#modalError').textContent='';read()};
 find('attachmentReset').onclick=()=>{if(busy)return;Object.assign(view,{search:'',start:'',end:'',availability:'',media:'',sort:'date_desc',offset:0});showAttachmentWorkspace().catch(notice)};
 find('attachmentExport').onclick=()=>{if(data)download('/attachments/export?'+attachmentWorkspaceQuery(view,data.etag),'RICHME-附件.zip')};
 for(const name of ['attachment_availability','attachment_media','attachment_sort','attachment_start','attachment_end'])form.elements[name].onchange=apply;
 form.elements.attachment_search.onkeydown=event=>{if(event.key==='Enter'&&!event.isComposing){event.preventDefault();apply()}};
 await read();
}
