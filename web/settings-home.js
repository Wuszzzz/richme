'use strict';

async function renderSettingsHome() {
  const book = state.book?.id;
  const section = (title, text, rows) => '<section class="card settings-section"><div class="settings-section-heading"><h2>' + title + '</h2><p>' + text + '</p></div><div class="settings-option-list">' + rows.map(([id,name,description,symbol]) => `<button type="button" id="${id}" class="settings-option"><span class="settings-option-icon">${icon(symbol||'settings')}</span><span><b>${name}</b><small>${description}</small></span><span class="settings-option-arrow">›</span></button>`).join('') + '</div></section>';
  const dataRows = [['settingsBookProfile','账本信息','查看账本信息、设置账本 emoji','book'],['settingsCreateBook','新建账本','日常、家庭和投资，可以分别记录','book'],['settingsMembers','共同记账','管理当前账本的成员与权限','aa'],['settingsBatch','批量记账模版','把常用的收支保存为模版','record'],['settingsCatalogs','投资与物品资料','证券、基金、理财、期货与物品资料','accounts'],['settingsAttachments','附件中心','查找收据、查看关联账目和打包下载','record']];
  const personalRows = [['settingsSystem','系统设置','弹窗关闭确认与操作偏好','settings'],['settingsMCP','MCP 钱包连接','管理 API Key、读写权限与有效期','settings'],['settingsDailyReminder','每日记账提醒','每天在指定时间提醒一次，点击后记一笔','record'],['settingsPush','系统通知','本设备到期提醒，主动开启与关闭','plans'],['settingsInstall','安装与设备','添加到桌面，检查本机离线页面状态','settings'],['settingsPassword','修改密码','管理当前账号的登录密码','settings']];
  if (state.user.admin) personalRows.push(['settingsUsers','用户管理','创建账号、停用账号和重设密码','aa']);
  const owner = state.book.role === 'owner';
  $('#page').innerHTML = '<div class="settings-page"><div class="settings-intro"><span class="settings-brand">RICHME</span><h2>把账本设置得更顺手</h2><p>管理账本、共同记账和数据备份。</p></div><div class="settings-grid">' + section('账本与成员','当前账本：' + esc(bookDisplayName(state.book)),dataRows) + section('日常管理','分类、预算和固定收支都在这里。', [['settingsBirthdays','生日与提醒','农历换算、闰月规则和下一次生日','plans'],['settingsPeople','人员与机构','管理家人、往来人员和银行机构','aa'],['settingsAppearance','外观设置','浅色深色、字体、金额颜色与分类图标','settings'],['settingsViewPreferences','显示与启动','日历、流水星期与上次打开的账本','settings'],['settingsShortcuts','快捷键设置','自定义记账、复制和删除快捷键','settings'],['settingsRecordingPreferences','记账偏好','常用分类、关联账户和连续录入习惯','record'],['settingsMemos','交易备注','预设常用文字，记账时快速选择','record'],['settingsStatuses','对账状态','自定义名称、颜色和账目锁定规则','record'],['settingsCategories','分类与标签','整理收支项目，设置常用标签','categories'],['settingsBudgets','预算','为每一份花销安排额度','budgets'],['settingsPlans','周期计划','记录规律发生的收支','plans'],['settingsSubscriptions','订阅','管理会员和到期续费','subscriptions']]) + section('目标与往来','生活的小目标，也值得认真记录。', [['settingsSavings','存钱目标','看看离目标还差多少','savings'],['settingsWishes','心愿清单','记下想完成的愿望','wishes'],['settingsAA','AA 活动','核对垫付、分摊和结算','aa'],['settingsContracts','借贷还款合同','核对本金、利息与每期还款','plans']]) + section('账号设置',esc(state.user.username),personalRows) + '<section class="card settings-section"><div class="settings-section-heading"><h2>账本数据</h2><p>导出包含本账本的交易、附件和业务设置。</p></div><div class="settings-data-actions">' + (owner?'<button type="button" id="exportBook" class="primary">导出当前账本</button>':'') + (writable()?'<button type="button" id="importBook">导入 Pixiu 账本</button>':'') + '<button type="button" id="settingsTransactions">查看全部账单</button></div><p class="settings-help">整台服务器的账号、全部账本和成员权限，请由管理员使用服务器备份。</p></section></div>' + (state.user.admin?'<section class="card server-storage-card" id="serverStorage"><div class="settings-section-heading"><h2>服务器与备份</h2><p>正在读取服务器信息…</p></div></section>':'') + '<details class="settings-advanced card"><summary>高级数据查询</summary><p class="settings-help">按业务资料和账目明细查询当前账本。</p><select id="dataObject" aria-label="选择查询内容">' + state.objects.filter(o=>o.available).map(o=>opt(o.name,label(o.name),o.name===state.object)).join('') + '</select><div id="moduleContent"></div></details><div class="settings-footer"><span>RICHME · 收支有序，生活有数</span><button type="button" id="settingsLogout" class="danger">退出登录</button></div></div>';
  if(owner&&state.workflowFeatures?.book_deletion){
    const zone=document.createElement('section');zone.className='card settings-section settings-danger-zone';
    zone.innerHTML='<div class="settings-section-heading"><h2>删除账本</h2></div><div class="settings-data-actions"><p class="settings-help">仅所有者可操作。需要验证登录密码与指定文字，删除后无法在应用内恢复。</p><button type="button" id="settingsDeleteBook">删除当前账本</button></div>';
    $('#page').querySelector('.settings-grid').append(zone);
    $('#settingsDeleteBook').onclick=()=>showBookDeletion().catch(notice);
  }
  $('#settingsCreateBook').onclick = newBook;
  $('#settingsMembers').onclick = () => modernNavigate('members');
  $('#settingsCategories').onclick = () => modernNavigate('categories');
  $('#settingsBudgets').onclick = () => modernNavigate('budgets');
  $('#settingsContracts').onclick = () => modernNavigate('contracts');
  for(const [id,module] of [['settingsPlans','plans'],['settingsSubscriptions','subscriptions'],['settingsSavings','savings'],['settingsWishes','wishes'],['settingsAA','aa']]) $(id.startsWith('#')?id:'#'+id).onclick=()=>modernNavigate(module);
  for(const [id,panel] of [["settingsBookProfile","book-profile"],["settingsBatch","templates"],["settingsAttachments","attachments"],["settingsBirthdays","birthdays"],["settingsPeople","people"],["settingsViewPreferences","display"],["settingsAppearance","appearance"],["settingsRecordingPreferences","recording"],["settingsShortcuts","shortcuts"],["settingsMemos","memos"],["settingsStatuses","statuses"],["settingsCatalogs","catalogs"],["settingsPassword","password"],["settingsSystem","system"],["settingsMCP","mcp"],["settingsInstall","install"],["settingsDailyReminder","notifications"],["settingsPush","notifications"]])$('#'+id).onclick=()=>openAppPanel(panel).catch(notice);
  if ($('#settingsUsers')) $('#settingsUsers').onclick = () => modernNavigate('users');
  if ($('#exportBook')) $('#exportBook').onclick = downloadBackup;
  if ($('#importBook')) $('#importBook').onclick = importBook;
  $('#settingsTransactions').onclick = () => modernNavigate('transactions');
  $('#settingsLogout').onclick = () => $('#logout').click();
  $('#dataObject').onchange = e => modernNavigate('settings',e.target.value);
  if(state.object&&state.objects.some(o=>o.available&&o.name===state.object)){$('.settings-advanced').open=true;await tablePage()}
  if (state.user.admin) await renderServerStorage(book);
}

async function renderServerStorage(book) {
  const root = $('#serverStorage');
  if (!root) return;
  try {
    const data = await api('/server');
    if (state.book?.id !== book || !root.isConnected) return;
    const archives = data.backup.archives;
    root.innerHTML = '<div class="server-storage-heading"><div><span class="settings-status-pill">SQLite · 自部署</span><h2>数据保存在你的服务器</h2><p>通过同一个服务端，手机、电脑和家庭成员可以共同记账。</p></div><span class="server-version">' + esc(data.version || '') + '<br>' + esc(data.platform) + '</span></div><div class="storage-path-grid"><div><span>数据目录</span><code>' + esc(data.storage.data_dir) + '</code></div><div><span>服务器备份目录</span><code>' + esc(data.backup.directory) + '</code></div></div><div class="settings-data-actions"><button type="button" class="primary" id="createServerBackup">创建服务器备份</button><button type="button" id="storageExplanation">存储与 iCloud 说明</button></div><p class="settings-help">服务器备份包括账号、成员权限、所有账本和附件。备份期间会短暂等待正在进行的操作完成。</p><div class="server-backup-list">' + (archives.length?archives.slice(0,10).map(file=>'<div class="server-backup-row"><span><b>' + esc(file.name) + '</b><small>' + new Date(file.created_at).toLocaleString('zh-CN') + ' · ' + (file.size/1024/1024).toFixed(2) + ' MB</small></span><button type="button" data-download-server-backup="' + esc(file.name) + '">下载</button></div>').join(''):'<p class="settings-help">还没有服务器备份。创建后可以下载，并恢复到新的空数据目录。</p>') + '</div>';
    $('#createServerBackup').onclick = async e => {
      const button = e.currentTarget; button.disabled=true; button.textContent='正在创建备份…';
      try {await api('/server/backups','POST',{}); await renderServerStorage(book); notice('服务器备份已创建，可以下载。')}
      catch (error) {notice(error); if(button.isConnected){button.disabled=false;button.textContent='创建服务器备份'}}
    };
    $('#storageExplanation').onclick = () => {
      dialog('存储与备份','<div class="storage-explanation"><h3>多设备共同记账</h3><p>所有设备连接你部署的 RICHME 服务端，SQLite 保存服务器上的主账本。账本成员可以同时填写，由服务端检查权限和交易版本。</p><h3>iCloud Drive 目录备份</h3><p>在 Mac 上，可以在初始化配置中把备份目录设为本机已同步的 iCloud Drive 文件夹。RICHME 生成完整备份包，文件夹再交由系统同步。</p><h3>iCloud 双向同步</h3><p>当前未接入 CloudKit。目录备份不会把多台机器上正在运行的数据库合并，也不提供离线冲突合并。不要把正在写入的数据库目录设为云盘目录。</p><h3>迁移与恢复</h3><p>服务器备份可用命令行恢复到空数据目录；恢复后保留账号、账本、成员权限和附件。单账本导出只用于迁移当前账本。</p></div>',async()=>{});
      $('.modal-buttons').innerHTML='<button type="button" id="closeStorageExplanation">知道了</button>';
      $('#closeStorageExplanation').onclick=()=>$('#modal').close();
    };
    const health=document.createElement('div');health.className='server-health-summary';health.setAttribute('role','status');health.textContent='正在核对备份和可用空间…';root.querySelector('.server-storage-heading').after(health);
    try{
      const response=await fetch('/api/server/health',{headers:{Authorization:'Bearer '+state.token},cache:'no-store'});if(!response.ok)throw Error('运行状态暂不可用');const status=await response.json();
      if(health.isConnected&&state.book?.id===book){
        health.classList.toggle('server-health-warning',status.status!=='ok');
        const problems=Object.entries(status.checks).filter(([,value])=>!['ok','disabled','starting'].includes(value)).map(([key])=>({database:'数据库连接',books:'账本文件',disk:'磁盘空间',backup:'数据备份'})[key]||key);
        health.textContent=(problems.length?'需要处理：'+problems.join('、'):'运行正常')+' · 可用空间 '+(status.free_bytes/1024/1024/1024).toFixed(1)+' GB · '+(status.backup_interval_hours?'每 '+status.backup_interval_hours+' 小时自动备份':'自动备份未开启')+' · '+(status.last_backup_at?'最近备份 '+new Date(status.last_backup_at).toLocaleString('zh-CN'):'正在准备首次备份');
      }
    }catch(error){if(health.isConnected)health.textContent='暂时无法确认运行状态，请检查服务器连接。'}
    root.querySelectorAll('[data-download-server-backup]').forEach(button=>button.onclick=()=>downloadServerArchive(button.dataset.downloadServerBackup).catch(notice));
  } catch (error) {
    if(root.isConnected) root.innerHTML='<h2>服务器与备份</h2><p class="settings-help">' + esc(error.message) + '</p>';
  }
}

async function downloadServerArchive(name) {
  const response = await fetch('/api/server/backups/' + encodeURIComponent(name),{headers:{Authorization:'Bearer ' + state.token}});
  if(!response.ok){const error=await response.json().catch(()=>({}));throw Error(error.error || '下载失败')}
  await downloadBlob(await response.blob(),name);
}
