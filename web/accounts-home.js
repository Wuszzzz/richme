'use strict';
function accountHomeFiltered(accounts,catalog,view){
 const query=String(view.search||'').normalize('NFKC').toLowerCase().replace(/\s+/g,'');
 return accounts.map(a=>({...a,AccountNamePY:catalog.get(a.AccountID)?.AccountNamePY||'',isWriteoff:catalog.get(a.AccountID)?.isWriteoff||0})).filter(a=>(view.showHidden||!a.isHide)&&(view.filter==='all'||view.filter==='Finance'&&isFinancialAccount(a)||String(a.AccountTypeID)===view.filter)&&(a.AccountName+' '+(a.BankName||'')+' '+a.AccountNamePY+' '+a.AccountNamePY.replace(/[^A-Z0-9]/g,'')).normalize('NFKC').toLowerCase().replace(/\s+/g,'').includes(query));
}
function accountHomeSelectable(accounts,catalog){return accounts.map(a=>catalog.get(a.AccountID)).filter(a=>a&&!a.isDeleted&&!a.isSystem&&Number(a.AccountTypeID)>0)}
function accountHomeCard(account,catalog,selected,batchMode){
 const row=catalog.get(account.AccountID),selectable=accountHomeSelectable([account],catalog).length>0,type=(state.refs.AccountType||[]).find(t=>Number(t.AccountTypeID)===Number(account.AccountTypeID))?.AccountTypeName||'其他账户';
 const tags=String(row?.Tags||'').split(',').filter(Boolean),notes=[account.isHide?'已隐藏':'',account.isWriteoff?'已停用':'',account.isInvestment?'不计入总资产':''].filter(Boolean);
 return '<article class="card asset-account account-home-card '+(batchMode?'is-managing ':'')+(selected[account.AccountID]?'is-selected':'')+'">'+(batchMode&&selectable?'<label class="account-tag-select"><input type="checkbox" data-account-select="'+esc(account.AccountID)+'" aria-label="选择账户 '+esc(account.AccountName)+'" '+(selected[account.AccountID]?'checked':'')+'><span>选择</span></label>':'')+'<button type="button" class="account-home-open" data-account-home="'+esc(account.AccountID)+'"><span class="account-mark">'+accountLogo(account)+'</span><span class="account-home-info"><b>'+esc(account.AccountName)+'</b><small>'+esc(account.BankName||type)+' · '+esc(account.Currency)+(account.CardSuffix?' · '+esc(account.CardSuffix):'')+'</small></span><strong class="account-home-balance">'+(account.ValuationIncomplete?'待估值':money(account.Balance,account.Currency))+'</strong>'+(account.UnbilledInstallments?'<small class="account-home-caption">已出账 '+money(-Number(account.BilledBalance))+' · 未出账 '+money(account.UnbilledInstallments)+'</small>':'')+(tags.length?'<small class="account-home-caption">'+esc(tagLinkNames(tags))+'</small>':'')+(notes.length?'<small class="account-home-caption">'+esc(notes.join(' · '))+'</small>':'')+'</button>'+(writable()?'<button type="button" data-account-home-edit="'+esc(account.AccountID)+'" class="account-home-edit" aria-label="编辑'+esc(account.AccountName)+'" title="编辑账户">⋯</button>':'')+'</article>';
}
async function renderAccountsHome(){
 const book=state.book.id,d=await modernData();if(!d||book!==state.book?.id||state.module!=='accounts')return;
 const view=lifeView('accounts'),selected=view.selectedAccounts||=Object.create(null),catalog=new Map((state.refs.Account||[]).map(a=>[a.AccountID,a]));
 view.batchMode??=Object.keys(selected).length>0;
 $('#page').innerHTML=pageReturnHTML('accountsHomeBack','账户明细','当前账本：'+bookDisplayName(state.book))+lifeHeader('全部账户与资产','日常资金、基金理财与借贷，统一管理。',writable()?'<button class="primary" id="accountsHomeNew">＋ 添加账户</button>':'')+assetOverviewCards(d)+financialAccountsHomeHTML(d.accounts)+'<section class="account-list-panel"><div class="accounts-home-toolbar"><div class="accounts-home-filters"><input id="accountHomeSearch" type="search" aria-label="搜索账户名称或银行" placeholder="搜索账户名称或银行" value="'+esc(view.search||'')+'"><select id="accountHomeType" aria-label="按账户类型筛选">'+opt('all','全部类型',view.filter==='all')+opt('Finance','金融投资（全部）',view.filter==='Finance')+(state.refs.AccountType||[]).filter(t=>t.AccountTypeID>0).map(t=>opt(t.AccountTypeID,t.AccountTypeName,String(t.AccountTypeID)===view.filter)).join('')+'</select><label class="fund-check"><input id="accountHomeHidden" type="checkbox" '+(view.showHidden?'checked':'')+'>显示隐藏账户</label></div><div class="accounts-home-actions"><button type="button" id="accountHomeGroups">账户分组</button><button type="button" id="accountHomeCurrencies">币种与汇率</button><button type="button" id="accountHomeContracts">借贷合同</button>'+(writable()?'<button type="button" id="accountManageToggle" aria-pressed="'+!!view.batchMode+'" aria-controls="accountBatchToolbar">批量管理</button>':'')+'</div></div>'+(writable()?'<div id="accountBatchToolbar" class="account-batch-toolbar" hidden><span id="accountSelectedCount" role="status"></span><div class="account-batch-actions"><button type="button" id="accountSelectFiltered">全选筛选结果</button><button type="button" id="accountClearSelection">清除选择</button><button type="button" id="accountEditTags" class="primary">修改标签</button><button type="button" id="accountManageDone">完成</button></div></div>':'')+'<div id="accountsHomeGroups"></div></section>';
 let visible=[];
 const updateSelection=()=>{
  const bar=$('#accountBatchToolbar');if(!bar)return;const count=Object.keys(selected).length,visibleIDs=new Set(visible.map(a=>a.AccountID)),outside=Object.keys(selected).filter(id=>!visibleIDs.has(id)).length;
  bar.hidden=!view.batchMode;$('#accountManageToggle').setAttribute('aria-pressed',String(!!view.batchMode));$('#accountManageToggle').textContent=view.batchMode?'退出批量管理':'批量管理';
  $('#accountSelectedCount').textContent='已选 '+count+' 个账户'+(outside?' · '+outside+' 个不在当前筛选中':'');
  $('#accountEditTags').disabled=!count;$('#accountClearSelection').disabled=!count;$('#accountSelectFiltered').disabled=!accountHomeSelectable(visible,catalog).length;
 };
 const draw=()=>{
  visible=accountHomeFiltered(d.accounts,catalog,view);
  $('#accountsHomeGroups').innerHTML=accountDisplayGroups(visible).map(({name,accounts})=>'<section class="accounts-home-group"><div class="life-section-heading"><h3>'+esc(name)+' <small>'+accounts.length+' 个</small></h3><b>'+accountGroupAmount(accounts,true)+'</b></div><div class="asset-account-list">'+accounts.map(a=>accountHomeCard(a,catalog,selected,view.batchMode&&writable())).join('')+'</div></section>').join('')||lifeEmpty('还没有匹配的账户','添加账户或调整筛选条件，隐藏账户可以通过上方开关找回。');
  document.querySelectorAll('[data-account-select]').forEach(el=>el.onchange=()=>{
   const row=catalog.get(el.dataset.accountSelect);if(!row)return;
   if(el.checked){if(Object.keys(selected).length>=1000){el.checked=false;return notice('每次最多处理 1000 个账户')};selected[row.AccountID]=tagLinkSelection([row],'Account')[0]}else delete selected[el.dataset.accountSelect];
   el.closest('.account-home-card').classList.toggle('is-selected',el.checked);updateSelection();
  });
  document.querySelectorAll('[data-account-home]').forEach(b=>b.onclick=()=>openAccountLedger(b.dataset.accountHome).catch(notice));
  document.querySelectorAll('[data-account-home-edit]').forEach(b=>b.onclick=()=>catalogForm(state.objects.find(o=>o.name==='Account'),catalog.get(b.dataset.accountHomeEdit)).catch(notice));
  updateSelection();
 };
 const clear=()=>{for(const id of Object.keys(selected))delete selected[id]},finish=()=>{clear();view.batchMode=false;draw()};
 $('#accountHomeSearch').oninput=e=>{view.search=e.target.value;draw()};$('#accountHomeType').onchange=e=>{view.filter=e.target.value;draw()};$('#accountHomeHidden').onchange=e=>{view.showHidden=e.target.checked;draw()};
 lifeButton('accountManageToggle',()=>{if(view.batchMode)return finish();view.batchMode=true;draw()});lifeButton('accountManageDone',finish);
 lifeButton('accountSelectFiltered',()=>{const rows=accountHomeSelectable(visible,catalog);if(new Set([...Object.keys(selected),...rows.map(r=>r.AccountID)]).size>1000)throw Error('每次最多处理 1000 个账户，请缩小筛选范围');for(const item of tagLinkSelection(rows,'Account'))selected[item.id]||=item;draw()});
 lifeButton('accountClearSelection',()=>{clear();draw()});lifeButton('accountEditTags',()=>editTagLinks('Account',Object.values(selected),()=>{view.selectedAccounts=Object.create(null);view.batchMode=false}));
 bindFinancialAccountsHome();lifeButton('accountsHomeBack',()=>modernNavigate('accounts'));lifeButton('accountsHomeNew',showAccountTypePicker);lifeButton('accountHomeCurrencies',()=>modernNavigate('accounts','Currency'));lifeButton('accountHomeGroups',()=>modernNavigate('accounts','AccountGroup'));lifeButton('accountHomeContracts',()=>modernNavigate('contracts'));draw();
}
