'use strict';

function securityPickerRows(search=''){
 return (state.refs.Bond||[]).filter(row=>!row.isDeleted&&pickerMatches('Bond',row,search)).sort((a,b)=>String(a.BondCode).localeCompare(String(b.BondCode),undefined,{numeric:true})||a.BondID.localeCompare(b.BondID));
}
function securityPickerRemember(row){
 const rows=state.refs.Bond||=[],index=rows.findIndex(r=>r.BondID===row.BondID);if(index<0)rows.push(row);else rows[index]=row;
}
// Keep the same write on an uncertain response; after a confirmed write only
// retry reading its result. The parent transaction form is never reconstructed.
function securityPickerSubmission(write,read){
 let committed=null;return {get committed(){return committed},async submit(){if(!committed)committed=await write();if(!committed?.id)throw Error('添加结果缺少证券标识，请刷新核对');const row=await read(committed.id);if(!row||row.isDeleted)throw Error('证券已添加，未能读取资料，请重试读取');return row}};
}
function openSecurityProductPicker({account,selected='',search='',origin,onPick,title='选择证券',addLabel='添加并选择'}={}){
 const context=bookReadContext(),parent=origin?.closest('dialog')||($('#modal').open?$('#modal'):null),parentForm=parent?.querySelector('form'),menu=document.createElement('dialog'),heading='security-picker-'+crypto.randomUUID();
 menu.className='security-product-picker';menu.setAttribute('aria-labelledby',heading);document.body.append(menu);
 let serial=0,timer,busy=false,closed=false,offset=0,data=null,query=String(search),market=securityDirectoryDefaultMarket(account),submission=null,attemptName='',readError='',browse=!!query;
 const current=()=>!closed&&menu.isConnected&&context.current()&&(!origin||origin.isConnected)&&(!parent||parent.open&&(!parentForm||parentForm.isConnected));
 const close=()=>{if(busy)return;menu.close()};
 const finish=row=>{if(!current())return close();securityPickerRemember(row);rememberChoice('Bond',row.BondID);menu.close();Promise.resolve(onPick?.(row)).catch(notice)};
 menu.innerHTML='<div class="security-picker-heading"><div><h2 id="'+heading+'">'+esc(title)+'</h2><p>搜索账本与沪深北市场，添加后直接使用</p></div><button type="button" data-sp-close aria-label="关闭证券选择">✕</button></div><label class="security-picker-search"><span class="sr-only">搜索证券代码、名称或拼音</span><input type="search" data-sp-search aria-label="搜索证券代码、名称或拼音" placeholder="输入代码、名称或拼音" maxlength="200" autocomplete="off" value="'+esc(query)+'"></label><div class="security-picker-body"><section><h3>账本已有</h3><div data-sp-local></div></section><section data-sp-market-section><div class="security-picker-market-heading"><h3>全市场搜索</h3><select data-sp-market aria-label="证券搜索市场">'+opt('','全部市场',!market)+Object.entries(securityDirectoryMarkets).map(([key,value])=>opt(key,value,market===key)).join('')+'</select></div><p data-sp-status role="status"></p><div data-sp-market-rows></div><div class="security-picker-pager"><span data-sp-page></span><button type="button" data-sp-prev>上一页</button><button type="button" data-sp-next>下一页</button></div></section></div><p class="security-picker-error" data-sp-error role="alert"></p><div class="security-picker-footer"><button type="button" data-sp-browse>浏览全市场</button><button type="button" data-sp-retry hidden>重新搜索</button><span data-sp-source></span></div>';
 const find=selector=>menu.querySelector(selector),input=find('[data-sp-search]'),local=find('[data-sp-local]'),rows=find('[data-sp-market-rows]'),status=find('[data-sp-status]'),error=find('[data-sp-error]'),retry=find('[data-sp-retry]'),prev=find('[data-sp-prev]'),next=find('[data-sp-next]');
 function controls(){for(const el of menu.querySelectorAll('input,select,button'))el.disabled=busy||!!submission;find('[data-sp-close]').disabled=busy;retry.disabled=busy;prev.disabled=busy||!!submission||!data||offset===0;next.disabled=busy||!!submission||!data||offset+20>=data.total;retry.hidden=!readError&&!submission;menu.querySelectorAll('[data-sp-pick]').forEach(button=>{if(data?.rows[Number(button.dataset.spPick)]?.name_unavailable)button.disabled=true})}
 function drawLocal(){
  const matches=securityPickerRows(query);local.innerHTML=matches.slice(0,50).map(row=>'<button type="button" class="security-picker-option" data-sp-local="'+esc(row.BondID)+'"><span><b>'+esc(row.BondName)+'</b><small>'+esc(row.BondCode)+'</small></span><span class="security-picker-badge">'+(row.BondID===selected?'已选择':'选择')+'</span></button>').join('')||'<p class="security-picker-empty">'+(query?'账本中没有匹配证券，可直接从下方市场结果添加。':'尚未添加证券，搜索后可直接添加。')+'</p>';
  if(matches.length>50)local.insertAdjacentHTML('beforeend','<p class="security-picker-empty">共 '+matches.length+' 项，请输入关键词缩小范围。</p>');
  local.querySelectorAll('[data-sp-local]').forEach(button=>button.onclick=()=>{if(busy||!current())return;finish(matches.find(row=>row.BondID===button.dataset.spLocal))});
 }
 function drawMarket(){
  rows.innerHTML=data.rows.map((row,index)=>{const existing=securityDirectoryExisting(row);return '<button type="button" class="security-picker-option" data-sp-pick="'+index+'" '+(row.name_unavailable?'disabled':'')+'><span><b>'+esc(row.name)+'</b><small>'+esc(row.symbol)+' · '+esc(securityDirectoryCategories[row.category]||row.category)+' · '+esc(row.currency)+'</small></span><span class="security-picker-badge">'+(row.name_unavailable?'名称缺失':existing.length>1?'核对已有':existing.length===1?'账本已有':esc(addLabel))+'</span></button>'}).join('')||'<p class="security-picker-empty">没有匹配的市场证券，试试代码或切换市场。</p>';
  status.textContent='找到 '+data.total+' 项 · '+(data.source||'新浪财经公开证券目录');find('[data-sp-source]').textContent='目录更新 '+new Date(data.updated_at).toLocaleDateString('zh-CN');find('[data-sp-page]').textContent=(data.total?offset+1:0)+'–'+Math.min(offset+20,data.total)+' / '+data.total;
  rows.querySelectorAll('[data-sp-pick]').forEach(button=>button.onclick=()=>{
   if(busy||!current())return;const row=data.rows[Number(button.dataset.spPick)],existing=securityDirectoryExisting(row);if(row.name_unavailable)return;
   if(existing.length===1)return finish(existing[0]);if(existing.length>1){query=row.code;input.value=query;drawLocal();local.scrollIntoView({block:'nearest'});error.textContent='有多条同代码资料，请在“账本已有”中核对选择，原资料保留。';return}
   if(!writable())return;const body={symbol:row.symbol,etag:data.etag,request_id:crypto.randomUUID()};attemptName=row.name;
   submission=securityPickerSubmission(()=>api(context.root+'/security-directory/select','POST',body),async id=>{const found=await allCatalogRows('Bond',{BondID:id},context);return found[0]});save();
  });controls();
 }
 async function read(){
  if(!current()||busy||submission)return;clearTimeout(timer);const n=++serial;data=null;readError='';error.textContent='';drawLocal();
  if(!browse&&!query){status.textContent='输入关键词即可搜索市场，也可以浏览全市场。';rows.innerHTML='';find('[data-sp-page]').textContent='';controls();return}
  status.textContent='正在搜索市场…';rows.innerHTML='';controls();
  try{const result=await api(context.root+'/security-directory?'+new URLSearchParams({search:query,market,limit:20,offset}));if(!current()||n!==serial)return;data=result;drawMarket()}
  catch(e){if(current()&&n===serial){readError=e.message;error.textContent=e.message;status.textContent='市场搜索暂不可用，账本已有证券仍可选择。';controls()}}
 }
 async function save(){
  if(!current()||busy||!submission)return;busy=true;serial++;clearTimeout(timer);error.textContent='';controls();status.textContent=(submission.committed?'正在读取':'正在添加')+' '+attemptName+'…';
  try{const row=await submission.submit();if(!current())return;busy=false;finish(row)}
  catch(e){if(current()){error.textContent=(submission.committed?'证券已添加。':'')+(e.status===409?'目录或账本已更新，请重新搜索后选择。':e.message);if(!submission.committed&&[400,403,404,409].includes(e.status)){submission=null;readError=e.message;retry.textContent='重新搜索'}else retry.textContent=submission.committed?'重试读取已添加证券':'重试本次添加';status.textContent='本次操作未完成；已填写的交易内容保留。'}}
  finally{busy=false;if(current())controls()}
 }
 input.oninput=()=>{if(busy||submission)return;query=input.value;offset=0;browse=!!query;serial++;data=null;rows.innerHTML='';drawLocal();controls();clearTimeout(timer);timer=setTimeout(read,250)};
 input.onkeydown=e=>{if(e.key==='Enter'&&!e.isComposing){e.preventDefault();read()}};
 find('[data-sp-market]').onchange=e=>{market=e.target.value;offset=0;browse=true;read()};find('[data-sp-browse]').onclick=()=>{browse=true;offset=0;read()};prev.onclick=()=>{offset=Math.max(0,offset-20);read()};next.onclick=()=>{offset+=20;read()};retry.onclick=()=>submission?save():read();find('[data-sp-close]').onclick=close;
 menu.addEventListener('cancel',e=>{if(busy)e.preventDefault()});
 const parentClose=()=>{if(menu.open)menu.close()};parent?.addEventListener('close',parentClose,{once:true});
 menu.addEventListener('close',()=>{if(menu.open)return;closed=true;serial++;clearTimeout(timer);parent?.removeEventListener('close',parentClose);menu.remove();if(origin?.isConnected)origin.focus()},{once:true});
 menu.showModal();drawLocal();read();input.focus();return menu;
}
function enhanceSecurityProductSelects(root){
 for(const source of root.querySelectorAll('select[name="object_id"]')){
  const form=source.closest('form'),kind=form?.elements.kind?.value;if(!kind?.startsWith('security_')||source.dataset.pickerReady)continue;
  releaseDialogSelect(source);source.dataset.pickerReady='1';if(source.required){source.dataset.pickerRequired='1';source.required=false}source.classList.add('choice-source');
  const button=document.createElement('button');button.type='button';button.className='record-choice security-product-choice';button.setAttribute('aria-label','证券产品');button.setAttribute('aria-haspopup','dialog');source.after(button);
  const update=()=>{const row=(state.refs.Bond||[]).find(r=>r.BondID===source.value);button.innerHTML='<span><b>'+esc(row?.BondName||(source.value?source.selectedOptions[0]?.textContent:'搜索并选择证券'))+'</b><small>'+esc(row?.BondCode||'支持代码、名称和拼音，可直接添加市场证券')+'</small></span><span class="choice-chevron">⌄</span>';button.classList.toggle('unselected',!source.value);button.disabled=source.disabled};
  button.onclick=()=>openSecurityProductPicker({account:(state.refs.Account||[]).find(a=>a.AccountID===form.elements.account_id.value),origin:button,selected:source.value,onPick:row=>{if(!source.isConnected)return;if(![...source.options].some(o=>o.value===row.BondID))source.add(new Option(row.BondName,row.BondID));source.value=row.BondID;source.dispatchEvent(new Event('change',{bubbles:true}));update()}});
  source.addEventListener('change',update);new MutationObserver(update).observe(source,{attributes:true,childList:true,subtree:true,characterData:true});update();
 }
}
