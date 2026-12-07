'use strict';
async function renderAccountStart(){
 const account=initialLedgerAccount(state.refs.Account||[],{...viewPreferences(),openLedger:true});
 if(account){await openAccountLedger(account.AccountID,{internal:true});return}
 const request=viewReadContext('accountStart'),data=await modernData();if(!data||!request.current())return;
 $('#page').innerHTML='<div class="fund-workspace">'+accountBrowserHTML()+'<div class="fund-main"><section class="card account-start-empty"><h2>选择一个账户，查看明细</h2><p>从左侧选择账户，查看余额、持仓和流水；隐藏或已停用的账户也可以在列表中查找。</p>'+(writable()?'<button type="button" id="accountStartAdd" class="primary">＋ 添加账户</button>':'')+'</section></div></div>';
 bindAccountBrowser(data.accounts||[],'');
 if($('#accountStartAdd'))$('#accountStartAdd').onclick=showAccountTypePicker;
}
const financialAccountTypeIDs=[8,9,10,14,15,20,24,66];
function isFinancialAccount(account){return financialAccountTypeIDs.includes(Number(account.AccountTypeID))}
function accountBrowserView(){
 state.accountBrowserViews||={};const key=JSON.stringify([state.user?.id||'',state.book?.id||'']);
 return state.accountBrowserViews[key]||={search:'',showHidden:false,collapsed:{}};
}
function accountDisplayGroups(accounts,types=state.refs.AccountType||[]){
 const refs=new Map(types.map(t=>[Number(t.AccountTypeID),t])),groups=new Map();
 for(const account of accounts){
  if(Number(account.AccountTypeID)<=0)continue;
  const type=refs.get(Number(account.AccountTypeID)),key=type?.AccountTypeParent||'type:'+account.AccountTypeID;
  if(!groups.has(key))groups.set(key,{key,name:type?.AccountTypeParentName||type?.AccountTypeName||'其他账户',order:Number(type?.SortID??1000),accounts:[]});
  const group=groups.get(key);group.order=Math.min(group.order,Number(type?.SortID??1000));group.accounts.push(account);
 }
 return [...groups.values()].sort((a,b)=>a.order-b.order);
}
function accountGroupAmount(accounts,local=false){
 if(accounts.some(a=>a.ValuationIncomplete))return '待估值';
 const currencies=new Set(accounts.map(a=>a.Currency)),field=local||currencies.size!==1?'BalanceLocal':'Balance',currency=field==='BalanceLocal'?'CNY':accounts[0]?.Currency||'CNY';
 if(accounts.some(a=>a[field]==null||!Number.isFinite(Number(a[field]))))return '待估值';
 return money(accounts.reduce((sum,a)=>sum+Math.round(Number(a[field])*100),0)/100,currency);
}
function assetOverviewValues(data){
 const summary=data?.assets_summary||{},warnings=new Set((data?.valuation_warnings||[]).map(row=>row.account_id));
 const amount=value=>!['number','string'].includes(typeof value)||String(value).trim()===''||!Number.isFinite(Number(value))?null:Number(value);
 const result={complete:false,assets:null,liabilities:null,net:null,knownAssets:null,knownLiabilities:null,knownNet:null,missing:0};
 if(!Array.isArray(data?.accounts)){
  const values=['assets','liabilities','net'].map(key=>amount(summary[key]));
  if(summary.valuation_complete!==false&&values.every(value=>value!=null)){result.complete=true;[result.assets,result.liabilities,result.net]=values}
  return result;
 }
 let assets=0,liabilities=0,safe=true;
 for(const account of data.accounts){
  if(Number(account.isDeleted||0)!==0||!(Number(account.AccountTypeID)>0)||Number(account.isInvestment||0)!==0)continue;
  const value=amount(account.BalanceLocal),cents=value==null?null:Math.round(value*100);
  if(account.ValuationIncomplete||warnings.has(account.AccountID)||cents==null||!Number.isSafeInteger(cents)){result.missing++;continue}
  if(cents>=0)assets+=cents;else liabilities-=cents;
  if(!Number.isSafeInteger(assets)||!Number.isSafeInteger(liabilities))safe=false;
 }
 // A legacy response may report incomplete valuation without identifying the
 // affected accounts. Its subtotal cannot be labelled as confirmed either.
 if(safe&&(summary.valuation_complete!==false||result.missing>0)){
  result.knownAssets=assets/100;result.knownLiabilities=liabilities/100;result.knownNet=(assets-liabilities)/100;
 }
 result.complete=safe&&result.missing===0&&summary.valuation_complete!==false;
 if(result.complete){result.assets=result.knownAssets;result.liabilities=result.knownLiabilities;result.net=result.knownNet}
 return result;
}
function assetOverviewCards(data){
 const values=assetOverviewValues(data);
 return '<div class="modern-assets-summary">'+[['净资产','net','knownNet'],['总资产','assets','knownAssets'],['总负债','liabilities','knownLiabilities']].map(([label,key,known])=>'<section class="card"><small>'+label+'</small><strong class="private-amount">'+(values.complete?yen(values[key]):'待估值')+'</strong>'+(!values.complete&&values[known]!=null?'<small class="asset-known">已确认 <b class="private-amount">'+yen(values[known])+'</b></small>':'')+'</section>').join('')+'</div>'+(!values.complete?'<p class="asset-valuation-note" role="status">'+(values.missing?values.missing+' 个计入资产的账户':'部分账户')+'待估值，总资产、总负债和净资产暂不汇总。可进入对应账户补充净值、行情或汇率。</p>':'');
}
function accountBrowserHTML(){
 const view=accountBrowserView();
 return '<section class="card fund-account-browser"><div class="fund-browser-head"><h2>账户</h2>'+(writable()?'<button type="button" id="fundAddAccount" aria-label="添加账户">＋</button>':'')+'</div><input type="search" id="fundAccountSearch" aria-label="搜索账户" placeholder="搜索账户" value="'+esc(view.search)+'"><label class="fund-check"><input type="checkbox" id="fundShowHidden" '+(view.showHidden?'checked':'')+'> 显示隐藏账户</label><div id="fundAccountGroups"></div><button type="button" id="fundAllAccounts" class="fund-all-accounts">全部账户与资产 ›</button></section>';
}
function renderAccountBrowserGroups(accounts,current){
 const view=accountBrowserView(),query=view.search.normalize('NFKC').toLowerCase().trim(),refs=new Map((state.refs.Account||[]).map(a=>[a.AccountID,a]));
 const rows=accounts.filter(a=>(view.showHidden||!a.isHide||a.AccountID===current)&&(!query||(a.AccountName+' '+(refs.get(a.AccountID)?.AccountNamePY||'')).normalize('NFKC').toLowerCase().includes(query)));
 $('#fundAccountGroups').innerHTML=accountDisplayGroups(rows).map(group=>'<details data-fund-group="'+esc(group.key)+'" '+(view.collapsed[group.key]&&!query?'':'open')+'><summary>'+esc(group.name)+'<small title="'+group.accounts.length+' 个账户">'+accountGroupAmount(group.accounts)+'</small></summary>'+group.accounts.map(a=>'<button type="button" data-fund-account="'+esc(a.AccountID)+'" class="'+(a.AccountID===current?'active':'')+'" '+(a.AccountID===current?'aria-current="page"':'')+'><span>'+esc(a.AccountName)+(a.isHide?'<small>已隐藏</small>':'')+'</span><span>'+(a.ValuationIncomplete?'待估值':money(a.Balance))+'<small>'+esc(a.Currency)+'</small></span></button>').join('')+'</details>').join('')||'<p class="muted">未找到匹配账户</p>';
 document.querySelectorAll('[data-fund-account]').forEach(b=>b.onclick=()=>openAccountLedger(b.dataset.fundAccount).catch(notice));
 document.querySelectorAll('[data-fund-group]').forEach(d=>d.ontoggle=()=>view.collapsed[d.dataset.fundGroup]=!d.open);
}
function bindAccountBrowser(accounts,current){
 const view=accountBrowserView();renderAccountBrowserGroups(accounts,current);
 if($('#fundAddAccount'))$('#fundAddAccount').onclick=showAccountTypePicker;
 $('#fundAllAccounts').onclick=()=>modernNavigate('accounts','management');
 $('#fundAccountSearch').oninput=e=>{view.search=e.target.value;renderAccountBrowserGroups(accounts,current)};
 $('#fundShowHidden').onchange=e=>{view.showHidden=e.target.checked;renderAccountBrowserGroups(accounts,current)};
}
function showFinancialAccountPicker(){return showAccountTypePicker({accountTypes:financialAccountTypeIDs,title:'选择金融投资账户类型'})}
function financialAccountsHomeHTML(accounts){
 const rows=accounts.filter(a=>isFinancialAccount(a)&&!a.isHide),funds=rows.filter(a=>Number(a.AccountTypeID)===10);
 return '<section class="card financial-accounts-home"><div><span class="financial-accounts-symbol" aria-hidden="true">'+modernIcon('stats')+'</span><div><h2>金融投资</h2><p>'+rows.length+' 个账户 · '+funds.length+' 个基金账户</p></div></div><div class="financial-accounts-value"><small>投资账户总额</small><strong>'+accountGroupAmount(rows,true)+'</strong></div><div class="financial-accounts-actions">'+(writable()?'<button type="button" id="newFundAccount">＋ 基金账户</button><button type="button" id="newWealthAccount">＋ 理财账户</button><button type="button" id="newFinancialAccount">其他投资账户</button>':'')+'<button type="button" id="filterFinancialAccounts">查看投资账户</button></div></section>';
}
function bindFinancialAccountsHome(){
 lifeButton('newFundAccount',()=>editFundAccount(null));lifeButton('newWealthAccount',()=>configuredAccountForm(null,15));lifeButton('newFinancialAccount',showFinancialAccountPicker);
 lifeButton('filterFinancialAccounts',()=>{lifeView('accounts').filter='Finance';return renderAccountsHome()});
}

function accountDetailIdentityHTML(account,type){
 const status=account.isWriteoff?'已停用':account.isHide?'已隐藏':account.isInvestment?'独立项目':'';
 return '<div class="account-detail-identity"><h2>'+esc(account.AccountName)+'</h2><div class="account-detail-meta"><span>'+esc(type)+'</span><span>'+esc(account.Currency)+'</span>'+(status?'<span class="account-detail-status">'+status+'</span>':'')+'</div></div>';
}
function accountDetailBalanceLabel(account){return isFinancialAccount(account)?'账户总金额':Number(account.AccountTypeID)===3?'账户余额（负数为欠款）':'账户余额'}
