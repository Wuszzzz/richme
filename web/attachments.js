'use strict';
async function attachTransactionFiles(id){
 const context=bookReadContext(),form=$('#modalForm'),section=document.createElement('section');section.className='transaction-attachments';
 section.innerHTML='<h3>附件与收据</h3><div class="attachment-list">正在读取附件…</div><div class="attachment-pagination pager"></div><p class="attachment-error" role="status"></p>'+(writable()?'<label class="attachment-upload">添加附件<input type="file" aria-label="添加附件" accept="*/*"></label><small>单个文件最多 10 MB，随账本备份一起保存。</small>':'');
 form.insertBefore(section,form.querySelector('.modal-buttons'));
 const list=section.querySelector('.attachment-list'),pager=section.querySelector('.attachment-pagination'),error=section.querySelector('.attachment-error'),valid=()=>context.current()&&form.isConnected&&section.isConnected&&$('#modal').open;
 let files=[],page=0,busy=false,serial=0;
 const controls=()=>{for(const el of section.querySelectorAll('button,input'))el.disabled=busy||el.dataset.unavailable==='1'};
 function draw(){
  if(!valid())return;page=Math.min(page,Math.max(0,Math.ceil(files.length/20)-1));
  list.innerHTML=files.slice(page*20,(page+1)*20).map(f=>`<div class="attachment-row"><span><b>${esc(f.name||'附件')}</b><small>${f.available?Math.ceil(f.size/1024)+' KB':'原文件尚未迁入'}</small></span>${f.available?`<button type="button" data-download-file="${esc(f.id)}">下载</button>`:''}${writable()?`<button type="button" class="danger" data-remove-file="${esc(f.id)}" data-revision="${f.revision}">删除</button>`:''}</div>`).join('')||'<p class="muted">还没有附件</p>';
  pager.innerHTML=files.length>20?'<span>'+((page*20)+1)+'–'+Math.min((page+1)*20,files.length)+' / '+files.length+'</span><button type="button" data-attachment-page="-1" data-unavailable="'+Number(!page)+'">上一页</button><button type="button" data-attachment-page="1" data-unavailable="'+Number((page+1)*20>=files.length)+'">下一页</button>':'';
  pager.querySelectorAll('[data-attachment-page]').forEach(button=>button.onclick=()=>{if(busy||!valid())return;page+=Number(button.dataset.attachmentPage);draw()});
  list.querySelectorAll('[data-download-file]').forEach(button=>button.onclick=async()=>{if(busy||!valid())return;busy=true;controls();error.textContent='';try{const r=await fetch('/api'+context.root+'/attachments/'+encodeURIComponent(button.dataset.downloadFile),{headers:{Authorization:'Bearer '+state.token}});if(!r.ok)throw Error('附件下载失败');const file=files.find(f=>f.id===button.dataset.downloadFile),blob=await r.blob();if(valid())await downloadBlob(blob,file.name||'附件')}catch(e){if(valid())error.textContent=e.message}finally{busy=false;if(valid())controls()}});
  list.querySelectorAll('[data-remove-file]').forEach(button=>button.onclick=async()=>{if(busy||!valid()||!confirm('确定删除这个附件？'))return;busy=true;controls();error.textContent='';try{await api(context.root+'/attachments/'+encodeURIComponent(button.dataset.removeFile),'DELETE',{revision:Number(button.dataset.revision)});await refresh()}catch(e){if(valid())error.textContent=e.message}finally{busy=false;if(valid())controls()}});
  controls();
 }
 async function refresh(){const request=++serial,result=await api(context.root+'/transactions/'+encodeURIComponent(id)+'/attachments');if(!valid()||request!==serial)return;files=result;draw()}
 const input=section.querySelector('input');if(input)input.onchange=async()=>{
  if(busy||!valid())return;const file=input.files[0];if(!file)return;error.textContent='';if(file.size>10*1024*1024){error.textContent='附件超过 10 MB';input.value='';return}
  busy=true;controls();try{const result=await uploadRecordFile(id,file);await refresh();if(valid()&&result?.queued)error.textContent='附件已保存到本机待同步，联网完成后可下载。'}catch(e){if(valid())error.textContent=e.message}finally{busy=false;if(valid()){input.value='';controls()}}
 };
 try{await refresh()}catch(e){if(valid()){error.textContent=e.message;list.textContent=''}}
}
async function downloadBlob(blob,name){
 if(window.RichmeDownloads){const native=window.RichmeDownloads,ticket=native.begin(name,blob.type||'application/octet-stream',blob.size);if(!ticket)throw Error('无法创建导出文件，请稍后重试');try{for(let offset=0;offset<blob.size;offset+=65536){const chunk=blob.slice(offset,offset+65536),base64=await new Promise((resolve,reject)=>{const reader=new FileReader();reader.onload=()=>resolve(String(reader.result).split(',')[1]);reader.onerror=()=>reject(reader.error);reader.readAsDataURL(chunk)});if(!native.write(ticket,base64))throw Error('文件写入失败')}if(!native.finish(ticket))throw Error('文件保存失败');return}catch(e){native.cancel(ticket);throw e}}
const url=URL.createObjectURL(blob),a=document.createElement('a');a.href=url;a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(url),1000)}
