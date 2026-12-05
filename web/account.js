'use strict';
function changeOwnPassword(){
 dialog('修改密码',input('current_password','当前密码','','type="password" autocomplete="current-password" required')+input('new_password','新密码（10–72 字节）','','type="password" autocomplete="new-password" required')+input('confirm_password','再次输入新密码','','type="password" autocomplete="new-password" required')+'<p class="note">更新后，其他设备的登录会失效。</p>',async form=>{if(form.get('new_password')!==form.get('confirm_password'))throw Error('两次输入的新密码不一致');const result=await api('/me/password','POST',{current_password:form.get('current_password'),new_password:form.get('new_password')});state.token=result.token;sessionStorage.setItem('ledger_token',state.token)});
}
function renderAccountSettings(){
 $('#page').innerHTML='<section class="card"><h2>账号设置</h2><p class="muted">'+esc(state.user.username)+'</p><div class="setup-actions"><button id="changeOwnPassword">修改密码</button>'+(state.user.admin?'<button id="manageUsers">用户管理</button>':'')+'<button id="accountCreateBook">新建账本</button></div></section>';
 $('#changeOwnPassword').onclick=changeOwnPassword;if($('#manageUsers'))$('#manageUsers').onclick=()=>modernNavigate('users');$('#accountCreateBook').onclick=newBook;
}
function addAccountSettingActions(){
 const actions=$('#page .setup-actions');if(!actions)return;
 const password=document.createElement('button');password.textContent='修改密码';password.onclick=changeOwnPassword;actions.append(password);
 if(state.user.admin){const users=document.createElement('button');users.textContent='用户管理';users.onclick=()=>modernNavigate('users');actions.append(users)}
}
async function renderUserManagement(){
 const request=viewReadContext('users'),users=await api('/users');if(!request.current())return;$('#page').innerHTML='<section class="card"><h2>用户管理</h2><div class="setup-actions"><button id="usersCreate" class="primary">创建用户</button></div><div class="table-wrap"><table><thead><tr><th>用户名</th><th>角色</th><th>状态</th><th>操作</th></tr></thead><tbody>'+users.map(u=>`<tr><td>${esc(u.username)}</td><td>${u.admin?'管理员':'用户'}</td><td>${u.disabled?'已停用':'正常'}</td><td>${!u.admin?`<button type="button" class="small" data-toggle-user="${esc(u.id)}">${u.disabled?'启用':'停用'}</button> <button type="button" class="small" data-reset-user="${esc(u.id)}">重设密码</button>`:''}</td></tr>`).join('')+'</tbody></table></div></section>';
 $('#usersCreate').onclick=createUser;
 document.querySelectorAll('[data-toggle-user]').forEach(button=>button.onclick=async()=>{const user=users.find(u=>u.id===button.dataset.toggleUser);if(!confirm((user.disabled?'启用':'停用')+'用户 '+user.username+'？'))return;try{await api('/users/'+user.id,'PATCH',{disabled:!user.disabled});await renderUserManagement()}catch(e){notice(e)}});
 document.querySelectorAll('[data-reset-user]').forEach(button=>button.onclick=()=>{const user=users.find(u=>u.id===button.dataset.resetUser);dialog('重设 '+user.username+' 的密码',input('current_password','你的管理员密码','','type="password" autocomplete="current-password" required')+input('new_password','用户新密码（10–72 字节）','','type="password" autocomplete="new-password" required')+'<p class="note">重设后，该用户的现有登录会失效。</p>',form=>api('/users/'+user.id+'/password','POST',{current_password:form.get('current_password'),new_password:form.get('new_password')}))});
}
