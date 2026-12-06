'use strict';
function wealthAmountAdjustmentsAvailable(type){return !!state.workflows?.some(w=>w.kind===(Number(type)===20?'money_adjust':'wealth_adjust'))}
function wealthHoldings(account,data){
 const rows=(data.holdings||[]).map(row=>({...row})),ids=new Set(rows.map(row=>row.object_id)),moneyFund=Number(account.AccountTypeID)===20;
 for(const product of state.refs[moneyFund?'Fund':'BankProduct']||[]){
  const id=product[moneyFund?'FundID':'BankProductID'];
  if(ids.has(id)||product.isDeleted||product.isHide||moneyFund&&Number(product.FundTypeID)===0||!moneyFund&&/^BANKPRODUCT0+$/.test(id))continue;
  rows.push({object_id:id,code:product[moneyFund?'FundCode':'BankProductCode'],name:product[moneyFund?'FundName':'BankProductName'],principal:0,income:0});
 }
 return rows;
}
function wealthVisibleHoldings(rows,view){
 const key=view.sort||'code',direction=view.desc?-1:1;
 return rows.filter(row=>!view.held||Math.abs(Number(row.principal))>.0000001).sort((a,b)=>{
  const n=['principal','income'].includes(key)?Number(a[key]||0)-Number(b[key]||0):String(a[key]||'').localeCompare(String(b[key]||''),'zh-CN');
  return n*direction||String(a.object_id).localeCompare(String(b.object_id));
 });
}
function wealthSummary(rows,valuation){
 const sum=key=>rows.reduce((n,row)=>n+Math.round(Number(row[key]||0)*100),0)/100,principal=sum('principal'),total=valuation&&!valuation.ValuationIncomplete&&valuation.Balance!=null?Number(valuation.Balance):null;
 return {principal,income:sum('income'),total,cash:total==null?null:Math.round((total-principal)*100)/100};
}
function wealthPanelHTML(account,data,valuation){
 const type=Number(account.AccountTypeID),moneyFund=type===20,title=moneyFund?'货币基金':'理财产品',view=lifeView('investment:'+account.AccountID),all=wealthHoldings(account,data),rows=wealthVisibleHoldings(all,view),s=wealthSummary(all,valuation),selected=all.find(row=>row.object_id===view.selected);
 const stat=(label,key)=>'<div><small>'+label+'</small><strong class="'+(key==='income'?fundProfitClass(s[key]):'')+'">'+money(s[key],account.Currency)+'</strong></div>';
 return '<section class="card account-supplement wealth-account-panel"><div class="fund-summary wealth-summary">'+stat('账户总金额','total')+stat('持有本金','principal')+stat('可用资金','cash')+stat('累计收益','income')+'</div><div class="fund-toolbar"><button type="button" id="supplementProducts">'+title+'管理</button>'+ (writable()&&wealthAmountAdjustmentsAvailable(type)?'<button type="button" id="wealthHoldAdjust">持有金额调整</button><button type="button" id="wealthCashAdjust">资金调整</button>':'')+(state.workflowFeatures?.amount_investment_reports?'<button type="button" id="wealthIncomeReport">收益与本金报表</button>':'')+'<button type="button" id="wealthExport">导出持有明细</button></div><div class="fund-section-head"><div><h2>'+title+'持有明细</h2><small>'+(selected?'已选：'+esc(selected.name):'选择产品，联动查看交易明细')+'</small></div><div class="investment-table-controls"><label class="fund-check"><input type="checkbox" id="wealthHeld" '+(view.held?'checked':'')+'> 仅显示持有产品</label><label class="fund-check"><input type="checkbox" id="wealthLinked" '+(state.accountObjectFilter?'checked':'')+'> 仅看选中产品的交易</label></div></div><div class="fund-table-scroll"><table><thead><tr>'+[['code','产品代码'],['name','产品名称'],['principal','持有本金'],['income','累计收益']].map(([key,label])=>'<th scope="col" aria-sort="'+((view.sort||'code')===key?(view.desc?'descending':'ascending'):'none')+'"><button type="button" data-wealth-sort="'+key+'">'+label+((view.sort||'code')===key?(view.desc?' ↓':' ↑'):'')+'</button></th>').join('')+'<th>操作</th></tr></thead><tbody>'+rows.map(row=>'<tr class="'+(view.selected===row.object_id?'selected':'')+'"><td><button type="button" class="fund-select" data-wealth-select="'+esc(row.object_id)+'" aria-pressed="'+(view.selected===row.object_id)+'">'+esc(row.code||'—')+'</button></td><td><button type="button" class="fund-select" data-wealth-select="'+esc(row.object_id)+'">'+esc(row.name||'已删除产品')+'</button></td><td>'+money(row.principal,account.Currency)+'</td><td class="'+fundProfitClass(row.income)+'">'+money(row.income,account.Currency)+'</td><td class="wealth-row-actions">'+(writable()?'<button type="button" data-wealth-buy="'+esc(row.object_id)+'">'+(Number(row.principal)>0?'追加申购':'重新申购')+'</button>'+(Number(row.principal)>0?'<button type="button" data-supplement-sell="'+esc(row.object_id)+'">赎回</button>':'')+'<button type="button" data-supplement-income="'+esc(row.object_id)+'">'+(moneyFund?'红利':'分红')+'</button>':'')+'</td></tr>').join('')+'<tr '+(rows.length?'hidden':'')+'><td colspan="5"><div class="empty"><b>还没有'+(view.held?'正在持有的':'')+title+'</b><p>在产品管理中添加产品，再记录申购；已赎回产品可取消“仅显示持有产品”查看。</p></div></td></tr></tbody></table></div><p class="file-info">账户总金额 = 持有本金 + 账户内可用资金。'+(moneyFund?'红利到账或再投分别记录，再投增加持有金额。':'赎回分别核算本金和实际收益，分红不冲减本金。')+'累计收益不重复加进账户金额。</p></section>';
}
function bindWealthPanel(account,data,valuation){
 const view=lifeView('investment:'+account.AccountID),refresh=()=>renderAccountLedger().catch(notice),rows=wealthHoldings(account,data),moneyFund=Number(account.AccountTypeID)===20;
 lifeButton('wealthCashAdjust',()=>openRecordForm(null,{kind:'balance',account_id:account.AccountID,defaults:{account_id:account.AccountID,amount:wealthSummary(rows,valuation).cash==null?'':String(wealthSummary(rows,valuation).cash)},display_name:'调整账户可用资金'}));
 lifeButton('wealthHoldAdjust',()=>showWealthHoldingAdjustment(account,data));
 lifeButton('wealthIncomeReport',()=>showInvestmentReport({account:account.AccountID,family:moneyFund?'money':'wealth'}));
 $('#wealthHeld').onchange=e=>{view.held=e.target.checked;refresh()};
 $('#wealthLinked').onchange=e=>{if(e.target.checked&&!view.selected){e.target.checked=false;return notice('请先选择一个产品')};state.accountObjectFilter=e.target.checked?view.selected:'';state.accountOffset=0;refresh()};
 document.querySelectorAll('[data-wealth-select]').forEach(button=>button.onclick=()=>{view.selected=button.dataset.wealthSelect;if(state.accountObjectFilter)state.accountObjectFilter=view.selected;state.accountOffset=0;refresh()});
 document.querySelectorAll('[data-wealth-sort]').forEach(button=>button.onclick=()=>{view.desc=(view.sort||'code')===button.dataset.wealthSort?!view.desc:false;view.sort=button.dataset.wealthSort;refresh()});
 document.querySelectorAll('[data-wealth-buy]').forEach(button=>button.onclick=()=>openRecordForm(null,{kind:moneyFund?'money_buy':'wealth_buy',account_id:account.AccountID,defaults:{account_id:account.AccountID,to_account_id:data.cash_account_id||account.AccountID,object_id:button.dataset.wealthBuy,fund_id:moneyFund?button.dataset.wealthBuy:undefined}}));
 $('#wealthExport').onclick=()=>exportRowsCSV(wealthVisibleHoldings(rows,view),[['code','产品代码'],['name','产品名称'],['principal','持有本金'],['income','累计收益']].map(([key,label])=>({key,label})),account.AccountName+'-持有明细.csv');
}

function showWealthHoldingAdjustment(account,data){
 const view=lifeView('investment:'+account.AccountID),moneyFund=Number(account.AccountTypeID)===20;
 const launch=id=>{const holding=(data.holdings||[]).find(row=>row.object_id===id);return openRecordForm(null,{kind:moneyFund?'money_adjust':'wealth_adjust',account_id:account.AccountID,defaults:{account_id:account.AccountID,object_id:id,fund_id:moneyFund?id:undefined,cost:String(holding?.principal||0)}})};
 if(view.selected)return launch(view.selected);
 return openSearchPicker({kind:moneyFund?'Fund':'BankProduct',title:moneyFund?'选择货币基金':'选择理财产品',selected:'',allowAdd:true,onPick:launch});
}

function wealthTradeCashAccounts(accountID,selected=''){
 const account=(state.refs.Account||[]).find(a=>a.AccountID===accountID),types=[1,2,3,8,10,14,20,21,66];
 return (state.refs.Account||[]).filter(a=>!a.isDeleted&&(a.AccountID!==accountID||wealthAmountAdjustmentsAvailable(account?.AccountTypeID))&&(!a.isWriteoff||a.AccountID===selected)&&(!account||a.Currency===account.Currency)&&(types.includes(Number(a.AccountTypeID))||a.AccountID===accountID&&Number(a.AccountTypeID)===15));
}
function bindWealthTradeCash(form){
 const account=form.elements.account_id,cash=form.elements.to_account_id;if(!account||!cash)return;
 const dividend=form.elements.reinvest;let reinvesting=false,payoutCash=dividend?.value==='true'?'':cash.value;
 const update=useDefault=>{
  const row=(state.refs.Account||[]).find(a=>a.AccountID===account.value),table=Number(row?.AccountTypeID)===15?'BankFinanc':'MoneyFund',setting=(state.refs[table]||[]).find(c=>c.AccountID===account.value),preferred=setting?.FundAccountID&&!/^ACCOUNT0+$/.test(setting.FundAccountID)?setting.FundAccountID:account.value,rows=wealthTradeCashAccounts(account.value,payoutCash);
  if(useDefault||!rows.some(r=>r.AccountID===payoutCash))payoutCash=rows.some(r=>r.AccountID===preferred)?preferred:'';
  reinvesting=dividend?.value==='true'&&wealthAmountAdjustmentsAvailable(row?.AccountTypeID);
  cash.innerHTML=workflowOptions(rows,'AccountID','AccountName',reinvesting?account.value:payoutCash);cash.disabled=reinvesting;cash.closest('label')?.classList.toggle('hidden',reinvesting);
  cash.dataset.accountTypes='1,2,3,8,10,14,20,21,66';cash.dataset.accountCurrency=row?.Currency||'';cash.dispatchEvent(new Event('change',{bubbles:true}));
 };
 cash.addEventListener('change',()=>{if(!reinvesting)payoutCash=cash.value});dividend?.addEventListener('change',()=>update(false));account.addEventListener('change',()=>update(true));update(false);
}
