'use strict';
function fundDirectoryView(){const view=lifeView('fund-directory');view.offset??=0;view.type??='';view.etag??='';return view}
function fundDirectoryParams(view){return new URLSearchParams({search:view.search||'',type:view.type||'',limit:20,offset:view.offset||0,etag:view.etag||''})}
function directoryExistingFunds(code){return (state.refs.Fund||[]).filter(row=>!row.isDeleted&&Number(row.FundTypeID)!==0&&String(row.FundCode)===code)}
function openDirectoryLocalFund(code){const view=lifeView('product-catalog:Fund');view.search=code;view.page=0;return showProductCatalog('Fund',{center:true})}
async function showFundDirectory(){
 const context=bookReadContext(),view=fundDirectoryView();
 dialog('公开基金目录','<p class="file-info">搜索基金代码、名称或拼音，从公开目录选用后加入当前账本。已有基金资料由账本成员维护，更新目录会保留这些资料。</p><div class="transaction-search-main">'+input('directory_search','搜索公开基金',view.search||'','type="search" maxlength="200" placeholder="6位代码、基金名称或拼音"')+'<button type="button" id="fundDirectoryApply" class="primary">查询</button></div>'+select('directory_type','公开分类',opt('','全部分类'))+'<div class="tag-link-toolbar">'+(writable()?'<button type="button" id="fundDirectoryUpdate">从互联网更新目录</button>':'')+'<button type="button" id="fundDirectoryRefresh">刷新结果</button><button type="button" id="fundDirectoryLocal">本账本基金</button></div><p id="fundDirectorySummary" role="status"></p><div id="fundDirectoryRows"></div><div id="fundDirectoryPager" class="pager"></div>',async()=>{});
 $('#modal').classList.add('fund-dialog');lifeCloseOnly();const form=$('#modalForm'),find=id=>form.querySelector('#'+id),valid=()=>context.current()&&form.isConnected&&$('#modal').open;let data=null,busy=false,loading=false,serial=0;
 state.recordCloseGuard=()=>!busy;find('lifeCloseModal').onclick=requestModalClose;
 function controls(){if(!valid())return;for(const el of form.querySelectorAll('input,select,button'))el.disabled=busy;for(const el of form.querySelectorAll('[data-directory-select]'))el.disabled=busy||loading;for(const [id,disabled]of [['fundDirectoryPrevious',!view.offset],['fundDirectoryNext',!data||view.offset+20>=data.total]]){const el=find(id);if(el)el.disabled=busy||loading||disabled}find('fundDirectorySummary').textContent=busy?'正在更新公开目录…':loading?'正在查询…':data?.available?'筛选 '+data.total+' 只 / 目录 '+data.directory_total+' 只 · '+data.source+' · 更新于 '+new Date(data.updated_at).toLocaleString('zh-CN',{hour12:false}):'尚未下载公开基金目录，请先从互联网更新。'}
 function errorText(error){if(valid())$('#modalError').textContent=error.status===409?'公开目录已更新，请点“刷新结果”重新查询。':error.message}
 async function read(){
  if(!valid()||busy)return;const n=++serial;loading=true;data=null;find('fundDirectoryRows').textContent='';find('fundDirectoryPager').textContent='';controls();
  try{const result=await api(context.root+'/fund-directory?'+fundDirectoryParams(view));if(!valid()||n!==serial)return;if(view.offset&&view.offset>=result.total){view.offset=Math.max(0,Math.ceil(result.total/20)-1)*20;return await read()}data=result;view.etag=result.etag;draw()}
  catch(error){if(valid()&&n===serial)errorText(error)}finally{if(valid()&&n===serial){loading=false;controls()}}
 }
 function draw(){
  form.elements.directory_type.innerHTML=opt('','全部分类',!view.type)+data.types.map(row=>opt(row.name||'__unclassified',(row.name||'未分类')+' · '+row.count,(row.name||'__unclassified')===view.type)).join('');
  find('fundDirectoryRows').innerHTML='<div class="product-catalog-list">'+data.rows.map((row,index)=>{const existing=directoryExistingFunds(row.code);return '<article><div><b>'+esc(row.name)+'</b><small>'+esc(row.code+' · '+(row.type||'未分类'))+'</small><small>'+esc(row.initials)+(existing.length?' · 账本已有 '+existing.length+' 条':'')+'</small></div><div class="product-catalog-actions">'+(existing.length?'<button type="button" data-directory-select="'+index+'">查看账本基金</button>':writable()?'<button type="button" data-directory-select="'+index+'">选用基金</button>':'')+'</div></article>'}).join('')+'</div>'+(data.rows.length?'':'<div class="empty">'+(data.available?'没有匹配的公开基金':'更新目录后可按代码或名称查找')+'</div>');
  find('fundDirectoryPager').innerHTML='<span>'+(data.total?view.offset+1:0)+'–'+Math.min(view.offset+20,data.total)+' / '+data.total+'</span><button type="button" id="fundDirectoryPrevious">上一页</button><button type="button" id="fundDirectoryNext">下一页</button>';
  find('fundDirectoryPrevious').onclick=()=>{view.offset=Math.max(0,view.offset-20);read()};find('fundDirectoryNext').onclick=()=>{view.offset+=20;read()};
  form.querySelectorAll('[data-directory-select]').forEach(button=>button.onclick=()=>{if(busy||loading||!valid())return;const row=data.rows[Number(button.dataset.directorySelect)];if(directoryExistingFunds(row.code).length)openDirectoryLocalFund(row.code).catch(notice);else showDirectoryFundSelection(row,data.etag)});
 }
 function apply(){if(busy)return;view.search=form.elements.directory_search.value;view.type=form.elements.directory_type.value;view.offset=0;view.etag='';$('#modalError').textContent='';read()}
 find('fundDirectoryApply').onclick=apply;form.elements.directory_type.onchange=apply;form.elements.directory_search.onkeydown=event=>{if(event.key==='Enter'&&!event.isComposing){event.preventDefault();apply()}};
 find('fundDirectoryRefresh').onclick=()=>{if(busy)return;view.etag='';$('#modalError').textContent='';read()};find('fundDirectoryLocal').onclick=()=>showProductCatalog('Fund',{center:true}).catch(notice);
 if(find('fundDirectoryUpdate'))find('fundDirectoryUpdate').onclick=async()=>{if(busy)return;busy=true;serial++;loading=false;controls();try{await api(context.root+'/fund-directory/refresh','POST',{});if(valid()){view.etag='';view.offset=0;$('#modalError').textContent='';busy=false;await read()}}catch(error){errorText(error)}finally{busy=false;controls()}};
 await read();
}
function showDirectoryFundSelection(row,etag){
 if(!writable())return;const context=bookReadContext(),request=crypto.randomUUID();let busy=false,committed=null,attempted=null;
 dialog('选用公开基金','<dl class="transaction-detail-fields"><div><dt>基金代码</dt><dd>'+esc(row.code)+'</dd></div><div><dt>基金名称</dt><dd>'+esc(row.name)+'</dd></div><div><dt>公开分类</dt><dd>'+esc(row.type||'未分类')+'</dd></div><div><dt>资料来源</dt><dd>东方财富公开基金目录</dd></div></dl>'+select('directory_local_type','本账本基金类型',opt('1','货币基金',row.type_id===1)+opt('2','开放式基金',row.type_id===2))+'<p class="file-info">请核对记账类型，加入后可在记账时选择。相同代码已存在时会使用已有资料；多条同代码资料需要回账本列表核对。</p>',async()=>{});
 $('#modal').classList.add('fund-dialog');const form=$('#modalForm'),valid=()=>context.current()&&form.isConnected,button=form.querySelector('.primary');button.textContent='加入当前账本';$('#cancelModal').textContent='返回目录';$('#cancelModal').onclick=()=>{if(!busy)showFundDirectory().catch(notice)};state.recordCloseGuard=()=>!busy;
 form.onsubmit=async event=>{event.preventDefault();if(busy)return;busy=true;state.recordBusy=true;button.disabled=true;form.elements.directory_local_type.disabled=true;
  try{if(!context.current())throw Error('账本已切换，请重新选择');if(!committed){attempted||={code:row.code,etag,type_id:Number(form.elements.directory_local_type.value),request_id:request};committed=await api(context.root+'/fund-directory/select','POST',attempted);}if(!valid())return;await preload();await render();if(valid()){await openDirectoryLocalFund(row.code);notice(committed.created?'已加入本账本基金资料':'账本已有该基金，已保留现有资料')}}
  catch(error){if(!committed&&[400,401,403,404,422].includes(error.status))attempted=null;if(valid()){$('#modalError').textContent=(committed?'资料已加入，':'')+(error.status===409?'公开目录或所选资料已变化，请返回目录刷新后重选。':error.message);if(committed)button.textContent='重试读取'}}finally{busy=false;state.recordBusy=false;if(form.isConnected){button.disabled=false;form.elements.directory_local_type.disabled=!!committed||!!attempted}}
 };
}
