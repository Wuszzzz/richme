'use strict';

async function mcpAccessAPI(method='GET',body,key='') {
 const response=await fetch('/api/me/mcp-keys'+(key?'/'+encodeURIComponent(key):''),{method,cache:'no-store',headers:{Authorization:'Bearer '+state.token,...(body===undefined?{}:{'Content-Type':'application/json'})},...(body===undefined?{}:{body:JSON.stringify(body)})});
 const result=await response.json();if(!response.ok)throw Error(result.error||'MCP 连接操作失败');return result;
}
async function showMCPSettings(){
 const user=state.user?.id,data=await mcpAccessAPI();if(user!==state.user?.id)return;
 const endpoint=location.origin+'/mcp',active=t=>!t.revoked_at&&new Date(t.expires_at)>new Date();
 dialog('MCP API Key','<p class="file-info">让支持 MCP 的助手读取账本、分析收支和按你的要求记账。使用独立 API Key 授权，权限跟随当前账号的账本成员角色。</p><label>MCP 地址<input readonly value="'+esc(endpoint)+'" aria-label="MCP 地址"></label><div class="mcp-token-list">'+data.keys.map(t=>'<div class="mcp-token-row"><span><b>'+esc(t.name)+'</b><small>'+esc(t.scope==='read_write'?'读取与写入':'仅读取')+' · '+(active(t)?'到期 '+esc(t.expires_at.slice(0,10)):t.revoked_at?'已撤销':'已过期')+'</small></span>'+(active(t)?'<button type="button" class="danger" data-revoke-mcp="'+esc(t.id)+'">撤销</button>':'')+'</div>').join('')+'</div><h3>创建 API Key</h3>'+input('name','Key 名称','我的助手','required maxlength=60 autocomplete=off')+select('scope','允许的操作',opt('read','仅读取',true)+opt('read_write','读取与写入'))+select('days','有效期',opt('30','30 天',true)+opt('90','90 天')+opt('365','365 天'))+'<p class="file-info">API Key 仅显示一次。每个客户端可使用独立的 Key，可随时撤销；修改、删除账目会检查账本权限和记录版本。</p>',async()=>{});
 const form=$('#modalForm');form.querySelector('.modal-buttons .primary').textContent='创建 API Key';
 form.onsubmit=async event=>{
  event.preventDefault();const button=event.submitter;if(button.disabled)return;button.disabled=true;
  try{
   if(user!==state.user?.id)throw Error('账号已切换，请重新打开连接设置');
   const f=new FormData(form),result=await mcpAccessAPI('POST',{name:f.get('name'),scope:f.get('scope'),days:Number(f.get('days'))});
   if(user!==state.user?.id||!form.isConnected||!$('#modal').open)return;
   showMCPOneTimeKey(result,endpoint);
  }catch(error){if(form.isConnected)$('#modalError').textContent=error.message}
  finally{button.disabled=false}
 };
 $('#modalForm').querySelectorAll('[data-revoke-mcp]').forEach(button=>button.onclick=async()=>{
  button.disabled=true;try{if(user!==state.user?.id)throw Error('账号已切换');await mcpAccessAPI('DELETE',undefined,button.dataset.revokeMcp);await showMCPSettings()}catch(error){notice(error);button.disabled=false}
 });
}

function showMCPOneTimeKey(result,endpoint){
 dialog('保存 API Key','<p class="file-info">API Key 只显示这一次。将它填入 MCP 客户端的 API Key 或 Bearer Token 设置。</p><label>MCP 地址<input readonly value="'+esc(endpoint)+'"></label><label>API Key<textarea id="mcpOneTimeKey" readonly rows="3" autocomplete="off" spellcheck="false">'+esc(result.api_key)+'</textarea></label><button type="button" id="copyMCPKey">复制 API Key</button><p id="mcpCopyState" role="status"></p><p class="file-info">'+esc(result.name)+' · '+(result.scope==='read_write'?'读取与写入':'仅读取')+' · 到期 '+esc(result.expires_at.slice(0,10))+'</p>',async()=>{});
 $('#modalForm .modal-buttons').innerHTML='<button type="button" id="mcpKeyDone" class="primary">已保存，关闭</button>';
 $('#modalForm').onsubmit=event=>event.preventDefault();$('#mcpKeyDone').onclick=()=>$('#modal').close();
 $('#copyMCPKey').onclick=async()=>{try{await navigator.clipboard.writeText(result.api_key);$('#mcpCopyState').textContent='已复制'}catch{$('#mcpOneTimeKey').select();$('#mcpCopyState').textContent='请复制选中的 API Key'}};
 $('#modal').addEventListener('close',()=>{$('#mcpOneTimeKey')?.remove();result.api_key='';},{once:true});
}
