'use strict';

const fundHoldingColumns = [
 ['fund_code','基金代码'],['fund_name','基金名称'],['quantity','持仓份额'],['cost_price','成本价'],
 ['cost','持仓成本'],['market_value','市值'],['unrealized','浮动盈亏'],['price','基金净值'],
 ['return_rate','浮动收益率'],['realized','历史盈亏'],['carried_profit','清仓待结转'],['weight','持仓占比'],['price_date','净值更新日期']
];
function fundViewState(id) {
 state.fundViews||={};const key=JSON.stringify([state.user?.id||'',state.book?.id||'',id]);
 state.fundView=state.fundViews[key]||={account:id,selected:'',held:true,linked:false,month:today().slice(0,7),status:'',search:'',offset:0,sort:'fund_code',desc:false};return state.fundView;
}
function sortFundHoldings(rows,view){return [...rows].sort((a,b)=>{const av=a[view.sort],bv=b[view.sort],missing=v=>v==null||v==='';let n=missing(av)?(missing(bv)?0:1):missing(bv)?-1:typeof av==='number'?av-bv:String(av).localeCompare(String(bv),'zh-CN');if(n&&!missing(av)&&!missing(bv)&&view.desc)n=-n;return n||a.fund_id.localeCompare(b.fund_id)})}
function fundProfitClass(value){return value==null?'':Number(value)>0?'fund-gain':Number(value)<0?'fund-loss':''}
function fundNumber(value,places){if(value==null)return '—';const n=Number(places);return formatDisplayNumber(value,n,n)}
function fundCell(row,key,metadata={}) {
 const value=row[key];
 if(value==null)return '<span class="muted">—</span>';
 if(['fund_code','fund_name','price_date'].includes(key))return esc(value);
 if(['return_rate','weight'].includes(key))return Number(value).toFixed(2)+'%';
 if(['price','cost_price'].includes(key))return fundNumber(value,metadata.price_decimals??4);
 if(key==='quantity')return fundNumber(value,metadata.quantity_decimals??2);
 return money(value);
}
function fundLedgerParams(view,exporting=false){
 const q=new URLSearchParams({limit:exporting?500:30,offset:exporting?0:view.offset,search:view.search});
 if(view.month){const [y,m]=view.month.split('-').map(Number);q.set('start',view.month+'-01');q.set('end',dateString(new Date(y,m,0)))}
 if(view.linked&&view.selected)q.set('fund_id',view.selected);
 if(view.status!=='')q.set('status',view.status);
 const query=view.ledgerQuery||={status:'',type:'',category:'',tag:'',cash_flow:'',sort:'',etag:'',queryKey:''};query.status=view.status;
 return ledgerQueryVersion(ledgerQueryExtraParams(q,query),query,exporting);
}
function fundAccountActionsHTML(account){
 const canWrite=writable(),button=(id,label,danger=false)=>'<button type="button" id="'+id+'"'+(danger?' class="danger"':'')+'>'+label+'</button>',group=(title,html)=>html?'<section class="fund-action-group"><h3>'+title+'</h3><div>'+html+'</div></section>':'';

 const holdings=button('fundManage','基金管理')+(state.workflowFeatures?.fund_market_reference?button('fundMarketReference','基金行情'):'')+(canWrite?button('fundRefreshNAV','获取基金净值')+button('fundHoldAdjust','持仓调整')+button('fundCashAdjust','资金调整'):'')+button('fundNAVChart','净值曲线')+button('fundInvestmentReport','收益与费用报表');
 const transfers=(canWrite?button('fundXiaoBeiImport','小贝基金持仓同步')+button('fundImport','导入交易'):'')+button('fundExportHoldings','导出持仓')+button('fundExportTransactions','导出交易明细');
 const settings=canWrite?button('fundEditAccount','修改账户')+button('fundCostMethod','成本核算方式'):'';
 return '<details id="fundAccountActions" class="fund-account-actions"><summary><span>账户操作</span><span aria-hidden="true">⌄</span></summary><div class="fund-actions-panel">'+group('持仓与行情',holdings)+group('同步与导入导出',transfers)+group('账户设置',settings+'<div class="fund-action-flags"><label class="fund-check"><input type="checkbox" id="fundHideAccount" '+(account.isHide?'checked':'')+' '+(canWrite?'':'disabled')+'> 隐藏账户</label><label class="fund-check"><input type="checkbox" id="fundIncludeAssets" '+(!account.isInvestment?'checked':'')+' '+(canWrite?'':'disabled')+'> 计入资产</label></div>')+(canWrite?'<div class="fund-action-danger">'+button('fundDeleteAccount','删除账户',true)+'</div>':'')+'</div></details>';
}
function fundAccountQuickActionsHTML(){
 if(!writable())return '';
 return '<div class="fund-context-actions">'+[['fund_buy','基金申购'],['fund_sell','基金赎回'],['fund_dividend','现金分红'],['fund_reinvest','红利再投'],['fund_convert','基金转换'],['fund_split','份额拆分']].map(([kind,label])=>'<button type="button" data-fund-trade="'+kind+'">'+label+'</button>').join('')+'<button type="button" id="fundMoreOperations">其他交易</button></div>';
}
function bindFundAccountActions(){
 const menu=$('#fundAccountActions');if(!menu)return;
 menu.addEventListener('click',event=>{if(event.target.closest('button'))menu.open=false});
 menu.addEventListener('keydown',event=>{if(event.key==='Escape'&&menu.open){event.preventDefault();event.stopPropagation();menu.open=false;menu.querySelector('summary').focus()}});
}
async function renderFundAccount(account){
 const id=account.AccountID,book=state.book.id,view=fundViewState(id),serial=state.fundRenderSerial=(state.fundRenderSerial||0)+1,context=bookReadContext(),params=fundLedgerParams(view),query=view.ledgerQuery;
 const current=()=>context.current()&&state.accountID===id&&state.book?.id===book&&state.module==='accountDetail'&&serial===state.fundRenderSerial;
 let results;try{results=await Promise.all([
  api(context.root+'/accounts/'+id+'/fund-workspace'),api(context.root+'/accounts/'+id+'/transactions?'+params),modernData(),api(context.root+'/transaction-statuses')
 ])}catch(error){ledgerQueryFailed(error,query,()=>{view.offset=query.offset||0;return renderFundAccount(account)},current);return}
 const [portfolio,ledger,data,statuses]=results;if(!data||!current())return;ledgerQueryAccept(query,params,ledger);
 const s=portfolio.summary,metadata=portfolio.metadata||{},cashAccountID=metadata.cash_account_id||id;let holdings=portfolio.holdings;
 // Unchecking “held only” includes closed positions and unused fund records.
 if(!view.held){const ids=new Set(holdings.map(h=>h.fund_id));holdings=[...holdings,...(state.refs.Fund||[]).filter(f=>f.FundTypeID!==0&&!ids.has(f.FundID)).map(f=>({fund_id:f.FundID,fund_code:f.FundCode,fund_name:f.FundName,quantity:0,cost:0,market_value:0,unrealized:0,realized:0}))]}
 else holdings=holdings.filter(h=>Math.abs(h.quantity)>1e-9);
 holdings=sortFundHoldings(holdings,view);
 const selected=(state.refs.Fund||[]).find(f=>f.FundID===view.selected),stat=(label,key,percent=false)=>`<div><small>${label}</small><strong class="${['unrealized','return_rate','realized'].includes(key)?fundProfitClass(s[key]):''}">${s[key]==null?'—':percent?Number(s[key]).toFixed(2)+'%':money(s[key])}</strong></div>`;
 $('#pageTitle').textContent=account.AccountName;
 $('#page').innerHTML=`<div class="fund-workspace">${accountBrowserHTML()}
 <div class="fund-main"><div class="account-context-header"><section class="card fund-context-summary"><div class="fund-account-heading"><span class="account-mark">${accountLogo(account)}</span><div><h2>${esc(account.AccountName)}</h2><small>基金账户 · ${esc(account.Currency)} · ${s.held_count} 只持仓${account.isWriteoff?' · 已停用，可在修改账户中恢复':''}</small></div></div>
 ${fundAccountActionsHTML(account)}</section>${fundAccountQuickActionsHTML()}</div><section class="card fund-account-overview"><div class="fund-summary">${stat('持仓总成本','cost')}${stat('持仓总市值','market_value')}${stat('总浮动收益率','return_rate',true)}${stat('总浮动盈亏','unrealized')}${stat('总历史盈亏','realized')}${stat('可用资金','cash')}</div>
 ${Number(s.carried_profit)?'<p class="file-info">清仓待结转摊薄盈亏 '+money(s.carried_profit)+'。取消“仅显示持仓基金”可查看各基金的结转额。</p>':''}

 ${s.missing_prices?`<p class="fund-valuation-note">${s.missing_prices} 只持仓尚无净值，市值、总收益率和持仓占比暂不汇总。已知市值 ${money(s.priced_market_value,account.Currency)}。可获取基金净值或手动录入。</p>`:''}</section>
 <section class="card fund-position-card"><div class="fund-section-head"><div><h2>基金持仓</h2><small>${selected?'已选：'+esc(selected.FundName):'选择基金，可联动查看交易与净值'}</small></div><label class="fund-check"><input type="checkbox" id="fundHeldOnly" ${view.held?'checked':''}> 仅显示持仓基金</label></div><div class="fund-table-scroll"><table class="fund-holdings-table"><thead><tr>${fundHoldingColumns.map(([key,label])=>`<th scope="col" aria-sort="${view.sort===key?(view.desc?'descending':'ascending'):'none'}"><button data-fund-sort="${key}">${label}${view.sort===key?(view.desc?' ↓':' ↑'):''}</button></th>`).join('')}</tr></thead><tbody>${holdings.map(h=>`<tr class="${view.selected===h.fund_id?'selected':''}"><th scope="row"><button type="button" class="fund-select" data-select-fund="${esc(h.fund_id)}" aria-pressed="${view.selected===h.fund_id}">${esc(h.fund_code||'—')}</button></th>${fundHoldingColumns.slice(1).map(([key])=>`<td class="${['unrealized','return_rate','realized'].includes(key)?fundProfitClass(h[key]):''}" ${key==='fund_name'?`title="${esc(h.fund_name)}"`:''}>${key==='fund_name'?`<button type="button" class="fund-select fund-name" data-select-fund="${esc(h.fund_id)}">${fundCell(h,key,metadata)}</button>`:fundCell(h,key,metadata)}${key==='price_date'&&writable()?'<button type="button" class="small" data-fund-set-nav="'+esc(h.fund_id)+'">设置净值</button>':''}</td>`).join('')}</tr>`).join('')||`<tr><td colspan="${fundHoldingColumns.length}"><div class="empty"><b>还没有基金持仓</b><p>添加基金后，录入申购或调整期初持仓。</p>${writable()?'<button id="fundEmptyCreate" class="primary">添加基金</button>':''}</div></td></tr>`}</tbody></table></div><div class="fund-position-footer"><small>净值为已发布的单位净值；历史盈亏按投资收益口径统计。摊薄盈亏计入持仓成本；清仓待结转值在再次买入同一基金时接续。</small></div></section>
 <section class="card fund-transactions"><div class="fund-section-head"><div><h2>交易明细 <small>${ledger.total} 笔</small></h2><label class="fund-check"><input type="checkbox" id="fundLinked" ${view.linked?'checked':''}> 仅显示选中基金的交易</label></div></div>
 <form id="fundTransactionFilter" class="fund-transaction-filter"><div class="fund-month-switch"><button type="button" id="fundPrevMonth" aria-label="上个月">‹</button><input type="month" name="month" value="${esc(view.month)}" aria-label="交易月份"><button type="button" id="fundNextMonth" aria-label="下个月">›</button></div><label>对账<select name="status" aria-label="对账筛选">${opt('','不限',view.status==='')+statuses.map(s=>opt(s.id,s.name,String(s.id)===view.status)).join('')}</select></label><input type="search" name="search" placeholder="搜索备注或交易类型" aria-label="搜索基金交易" value="${esc(view.search)}"><button>筛选</button><button type="button" id="fundAllMonths">全部日期</button>${ledgerQueryControls(query,statuses,{fund:true})}</form>
 <div class="fund-table-scroll"><table class="fund-transactions-table"><thead><tr><th>日期</th><th>交易类型 / 基金</th><th>份额</th><th>成交净值</th><th>手续费</th><th>现金变动</th><th>对账状态</th><th>备注</th></tr></thead><tbody>${ledger.rows.map(r=>`<tr><td>${esc(ledgerDisplayDate(r.TransDate))}<small>${esc(r.TransTime?.slice(0,5)||'')}</small></td><td><button type="button" data-fund-transaction="${esc(r.TransID)}">${esc(r.TranstypeName)}</button>${r.ProfitTreatment?'<small>'+(r.ProfitTreatment==='dilute_cost'?'摊薄成本':'投资收益')+'</small>':''}<small>${r.FromFund?esc(r.FromFund)+' → '+esc(r.ToFund):esc(r.FundNames||'资金交易')}</small></td><td>${r.FromQuantity!=null?'−'+fundNumber(r.FromQuantity,metadata.quantity_decimals??2)+' / +'+fundNumber(r.ToQuantity,metadata.quantity_decimals??2):fundNumber(r.Quantity,metadata.quantity_decimals??2)}${r.NewQuantity!=null?'<small>调整后 '+fundNumber(r.NewQuantity,metadata.quantity_decimals??2)+' 份</small>':''}</td><td>${r.FromPrice!=null?fundNumber(r.FromPrice,metadata.price_decimals??4)+' / '+fundNumber(r.ToPrice,metadata.price_decimals??4):fundNumber(r.Price,metadata.price_decimals??4)}</td><td>${money(r.Fee)}</td><td>${Number(r.ChangeAmount)===0?'<span class="muted">无现金变动</span>':(Number(r.ChangeAmount)>0?'+':'')+money(r.ChangeAmount)}</td><td><select aria-label="${esc(r.TransDate+' '+r.TranstypeName+' 对账状态')}" data-fund-status="${esc(r.TransID)}" data-revision="${r._revision}" ${writable()?'':'disabled'}>${statuses.map(s=>opt(s.id,s.name,Number(s.id)===r.Status)).join('')}</select></td><td>${esc(r.Remark||'—')}</td></tr>`).join('')||'<tr><td colspan="8"><div class="empty"><b>这段时间没有交易记录</b><p>切换月份、查看全部日期，或记一笔基金交易。</p></div></td></tr>'}</tbody></table></div>
 <div class="pager"><span>${ledger.total?view.offset+1:0}–${Math.min(view.offset+30,ledger.total)} / ${ledger.total}</span><button id="fundLedgerPrev" ${view.offset===0?'disabled':''}>上一页</button><button id="fundLedgerNext" ${view.offset+30>=ledger.total?'disabled':''}>下一页</button></div></section></div></div>`;
 bindAccountBrowser(data.accounts,id);bindFundAccountActions();
 const refresh=()=>renderFundAccount((state.refs.Account||[]).find(a=>a.AccountID===id)||account).catch(notice);
 const on=(id,fn)=>{const el=$('#'+id);if(el)el.onclick=()=>Promise.resolve().then(fn).catch(notice)};
 on('fundAllAccounts',()=>modernNavigate('accounts','management'));on('fundMoreOperations',()=>openRecordMenu({account_id:id}));on('fundAddAccount',showAccountTypePicker);
 for(const [el,field,inverse]of [['fundHideAccount','isHide',false],['fundIncludeAssets','isInvestment',true]])$('#'+el).onchange=async e=>{e.target.disabled=true;try{await api(native()+'/catalog/Account/'+id,'PATCH',{fields:{[field]:Number(inverse?!e.target.checked:e.target.checked)},revision:account._revision||0,request_id:crypto.randomUUID()});await preload();await refresh()}catch(err){e.target.checked=!e.target.checked;e.target.disabled=false;notice(err)}};
 on('fundEditAccount',()=>editFundAccount(account,metadata));on('fundDeleteAccount',async()=>{if(!confirm('确定删除该账户？有交易引用的账户需要先处理交易，或使用隐藏账户。'))return;await api(native()+'/catalog/Account/'+id,'DELETE',{revision:account._revision||0,request_id:crypto.randomUUID()});await preload();await modernNavigate('accounts')});
 on('fundCashAdjust',()=>openRecordForm(null,{kind:'balance',account_id:id,defaults:{account_id:id,amount:String(s.cash)},display_name:'调整基金账户可用资金'}));
 on('fundHoldAdjust',()=>fundChooseAction('fund_adjust',id,view.selected,portfolio.holdings,cashAccountID));
 on('fundManage',showFundManager);on('fundEmptyCreate',()=>editFundRecord());on('fundNAVChart',()=>showFundNAVChart(view.selected));
 on('fundRefreshNAV',()=>showFundNAVRefresh(portfolio.holdings));on('fundMarketReference',()=>showFundMarketReference(view.selected));
 on('fundCostMethod',()=>showCostMethod(id));on('fundInvestmentReport',()=>showInvestmentReport({account:id}));
 on('fundImport',()=>openStatementWizard('fund','导入基金交易',{account_id:id,to_account_id:cashAccountID}));
 on('fundXiaoBeiImport',()=>showXiaoBeiImport(account));
 on('fundExportHoldings',()=>exportRowsCSV(holdings.map(h=>({...h,price_date:h.price_date||''})),[...fundHoldingColumns.map(([key,label])=>({key,label})),{key:'cost_method',label:'成本核算方式'}],account.AccountName+'-基金持仓.csv'));
 let ledgerExporting=false;on('fundExportTransactions',async()=>{if(ledgerExporting||!current())return;ledgerExporting=true;const button=$('#fundExportTransactions');button.disabled=true;try{const key=query.queryKey;let result;try{result=await api(context.root+'/accounts/'+id+'/transactions/export?'+fundLedgerParams(view,true))}catch(error){ledgerQueryFailed(error,query,()=>{view.offset=query.offset||0;return refresh()},current);return}if(!current()||key!==query.queryKey)return;await exportRowsCSV(ledgerQueryExportRows(result).map(r=>({...r,StatusName:statuses.find(s=>Number(s.id)===r.Status)?.name||r.Status,ProfitTreatmentName:r.ProfitTreatment==='dilute_cost'?'摊薄成本':r.ProfitTreatment?'投资收益':''})),[['TransDate','日期'],['TransTime','时间'],['TranstypeName','交易类型'],['FundNames','基金'],['Quantity','份额变动'],['Price','成交净值'],['FromFund','转换转出基金'],['ToFund','转换转入基金'],['FromQuantity','转换转出份额'],['ToQuantity','转换转入份额'],['FromPrice','转换转出净值'],['ToPrice','转换转入净值'],['NewQuantity','调整后份额'],['NewCost','调整后总成本'],['Fee','手续费'],['ChangeAmount','现金变动'],['StatusName','对账状态'],['ProfitTreatmentName','盈亏处理'],['Remark','备注']].map(([key,label])=>({key,label})),account.AccountName+'-交易明细.csv');notice('已导出当前筛选范围内全部 '+result.total+' 笔交易')}finally{ledgerExporting=false;if(button.isConnected)button.disabled=false}});
 $('#fundHeldOnly').onchange=e=>{view.held=e.target.checked;refresh()};
 document.querySelectorAll('[data-select-fund]').forEach(b=>b.onclick=()=>{view.selected=b.dataset.selectFund;view.offset=0;refresh()});
 document.querySelectorAll('[data-fund-set-nav]').forEach(b=>b.onclick=()=>editFundHoldingNAV(holdings.find(h=>h.fund_id===b.dataset.fundSetNav)).catch(notice));
 document.querySelectorAll('[data-fund-sort]').forEach(b=>b.onclick=()=>{view.desc=view.sort===b.dataset.fundSort?!view.desc:false;view.sort=b.dataset.fundSort;refresh()});
 document.querySelectorAll('[data-fund-trade]').forEach(b=>b.onclick=()=>fundChooseAction(b.dataset.fundTrade,id,view.selected,portfolio.holdings,cashAccountID));
 $('#fundLinked').onchange=e=>{view.linked=e.target.checked;view.offset=0;refresh()};
 on('fundRecord',()=>openRecordMenu({account_id:id,defaults:{fund_id:view.selected,to_account_id:cashAccountID}}));
 $('#fundTransactionFilter').onsubmit=e=>{e.preventDefault();const f=new FormData(e.target);Object.assign(query,ledgerQueryFilterValues(f,query),{etag:''});view.month=f.get('month');view.status=f.get('status');view.search=f.get('search');view.offset=0;refresh()};
 $('#fundTransactionFilter [name=month]').onchange=()=>$('#fundTransactionFilter').requestSubmit();
 $('#fundTransactionFilter [name=status]').onchange=()=>$('#fundTransactionFilter').requestSubmit();
 const shift=delta=>{const [y,m]=(view.month||today().slice(0,7)).split('-').map(Number);view.month=dateString(new Date(y,m-1+delta,1)).slice(0,7);view.offset=0;return refresh()};
 on('fundPrevMonth',()=>shift(-1));on('fundNextMonth',()=>shift(1));on('fundAllMonths',()=>{view.month='';view.offset=0;return refresh()});
 on('fundLedgerPrev',()=>{view.offset=Math.max(0,view.offset-30);return refresh()});on('fundLedgerNext',()=>{view.offset+=30;return refresh()});
 document.querySelectorAll('[data-fund-transaction]').forEach(b=>b.onclick=()=>ledgerDetailFromList(b.dataset.fundTransaction,refresh,current).catch(notice));
 bindLedgerQueryControls($('#fundTransactionFilter'),query,()=>{view.offset=query.offset||0;return refresh()},{fund:true});
 document.querySelectorAll('[data-fund-status]').forEach(el=>el.onchange=async()=>{el.disabled=true;try{await api(native()+'/transactions/'+el.dataset.fundStatus+'/status','PUT',{status:Number(el.value),revision:Number(el.dataset.revision),request_id:crypto.randomUUID()});await refresh()}catch(e){notice(e);await refresh()}});
}
async function editFundAccount(account,settings,options={}){
 const context=bookReadContext();
 if(account&&!settings)settings=(await api(native()+'/accounts/'+account.AccountID+'/fund-workspace')).metadata;
 if(!context.current())return;settings||={cash_account_id:'',price_decimals:4,quantity_decimals:2,config_revision:0};const request=crypto.randomUUID();
 const cashOptions=(currency,selected)=>configuredCashAccountOptions(currency,selected,account).replace('使用此账户内资金','本基金账户可用资金');
 const decimals=selected=>Array.from({length:9},(_,n)=>opt(n,n+' 位',n===Number(selected))).join('')+(!Number.isInteger(Number(selected))||Number(selected)<0||Number(selected)>8?opt(selected,'原显示位数 '+selected,true):'');
 const host=mountAccountForm(options,account?'修改基金账户':'添加基金账户',accountIconForm(account||{AccountTypeID:10})+'<div class="form-grid">'+input('name','账户名称',account?.AccountName||'','required maxlength="100"')+(account?'<label>币种<strong>'+esc(account.Currency)+'</strong></label>':select('currency','币种',(state.refs.Currency||[]).filter(c=>!options.currency||c.EnAbbr===options.currency).map(c=>opt(c.EnAbbr,c.CurrencyName+' · '+c.EnAbbr,c.EnAbbr===(options.currency||state.book.currency))).join('')))+select('cash_account','默认资金账户',cashOptions(account?.Currency||options.currency||state.book.currency,settings.cash_account_id))+select('price_decimals','净值与成本价显示小数位',decimals(settings.price_decimals??4))+select('quantity_decimals','基金份额显示小数位',decimals(settings.quantity_decimals??2))+select('group','账户分组',basicAccountGroupOptions(account))+input('remark','备注',account?.Remark||'','maxlength="2000"')+'</div><p class="file-info">默认资金账户用于申购、赎回、现金分红和交易导入。显示小数位应用到持仓及流水，交易金额按分核算。</p>'+basicAccountExtras(account),async f=>{
 if(!context.current())throw Error('账本已切换，请重新打开基金账户');const fields={AccountName:f.get('name').trim(),AccountNamePY:String(f.get('AccountNamePY')||'').trim(),Remark:f.get('remark'),AccountGroupID:f.get('group')||'',AccountIcon:f.get('AccountIcon')||'',AccountIconExtension:f.get('AccountIconExtension')||'',...basicAccountMetadata(f,account)};if(!account){fields.AccountTypeID=10;fields.Currency=f.get('currency')}
 return saveConfiguredAccountForm(context,account,{fields,config:account?accountConfigurationChanges({FundAccountID:f.get('cash_account')||'',RoundPlaces:Number(f.get('price_decimals')),RoundPlacesWithQuantity:Number(f.get('quantity_decimals'))},{FundAccountID:settings.cash_account_id,RoundPlaces:settings.price_decimals??4,RoundPlacesWithQuantity:settings.quantity_decimals??2},account.AccountID):{FundAccountID:f.get('cash_account')||'',RoundPlaces:Number(f.get('price_decimals')),RoundPlacesWithQuantity:Number(f.get('quantity_decimals'))},revision:account?._revision||0,config_revision:settings.config_revision||0,request_id:request});
 });host.modal.classList.add('fund-dialog');const form=host.form;bindAccountIconForm(account||{AccountTypeID:10},form);bindBasicAccountExtras(form);bindAccountMetadataPinyin(form);const signature=()=>JSON.stringify([...new FormData(form)]),initial=signature();host.setCloseGuard(async()=>signature()===initial||await confirmDiscardChanges('还有未保存的基金账户资料，确定放弃？'));form.elements.cash_account.dataset.accountTypes='1,2,3,8,10,14,20,21,66';form.elements.cash_account.dataset.accountCurrency=account?.Currency||options.currency||state.book.currency;enhanceRecordPickers(form);
 if(!account)form.elements.currency.onchange=e=>{form.elements.cash_account.dataset.accountCurrency=e.target.value;form.elements.cash_account.innerHTML=cashOptions(e.target.value,'');form.elements.cash_account.dispatchEvent(new Event('change',{bubbles:true}))};
}
function fundChooseAction(kind,accountID,fundID,holdings=[],cashAccountID=accountID){
 const account=(state.refs.Account||[]).find(a=>a.AccountID===accountID);if(account?.isWriteoff)return rejectStoppedRecordAccount(account);
 const launch=id=>{const h=holdings.find(h=>h.fund_id===id),defaults={account_id:accountID,fund_id:id,to_account_id:cashAccountID};if(kind==='fund_adjust'&&h){defaults.quantity=String(h.quantity);defaults.cost=String(h.cost)}if(kind==='fund_split'&&h)defaults.quantity=String(h.quantity);return openRecordForm(null,{kind,account_id:accountID,defaults})};
 if(fundID)return launch(fundID);
 const funds=(state.refs.Fund||[]).filter(f=>f.FundTypeID!==0);if(!funds.length)return editFundRecord();
 dialog('选择基金 · '+operationNames[kind],select('fund','基金',opt('','请选择基金')+funds.map(f=>opt(f.FundID,f.FundCode+' · '+f.FundName)).join('')),async()=>{});$('#modalForm [name=fund]').required=true;$('#modalForm .primary').textContent='继续';$('#modalForm').onsubmit=e=>{e.preventDefault();launch(new FormData(e.target).get('fund'))};
}
function showFundManager(){return showProductCatalog('Fund')}
function editFundRecord(fund){return editCatalogProduct('Fund',fund)}
function editFundNAV(id){
 if(!writable())return;const fund=state.refs.Fund.find(f=>f.FundID===id);if(fund)return editFundNAVRecord(fund);return openSearchPicker({kind:'Fund',title:'选择录入净值的基金',allowAdd:false,onPick:next=>{const row=state.refs.Fund.find(f=>f.FundID===next);if(row)editFundNAVRecord(row)}});
}
function showFundNAVRefresh(holdings){
 if(state.workflowFeatures?.fund_nav_review)return showFundNAVReview(holdings);
 const context=bookReadContext(),funds=(state.refs.Fund||[]).filter(f=>f.FundTypeID!==0&&/^\d{6}$/.test(String(f.FundCode))),held=new Set(holdings.filter(h=>h.quantity!==0).map(h=>h.fund_id));let running=false,stopped=false;
 dialog('获取基金净值','<p class="file-info">从东方财富获取已发布的历史单位净值。公开源支持6位数字代码；其他代码可手动维护。停止后续获取会在当前基金处理结束后生效。</p><div class="tag-link-toolbar"><input type="search" id="fundRefreshSearch" aria-label="搜索待更新基金" placeholder="基金代码或名称"><button type="button" id="fundRefreshSelect">选择筛选结果</button><button type="button" id="fundRefreshClear">清空选择</button><button type="button" id="fundRefreshStop" class="hidden">停止后续获取</button></div><div class="fund-refresh-list">'+funds.map(f=>`<label data-refresh-row="${esc(f.FundID)}"><input type="checkbox" name="funds" value="${esc(f.FundID)}" ${held.has(f.FundID)?'checked':''}><span>${esc(f.FundCode)} · ${esc(f.FundName)}</span><small data-refresh-result="${esc(f.FundID)}"></small></label>`).join('')+'</div>'+(funds.length?'':'<div class="empty">没有可自动获取的6位数字基金代码，可返回手动录入净值。</div>')+'<div id="fundRefreshSummary" role="status"></div>',async()=>{});
 $('#modal').classList.add('fund-dialog');const form=$('#modalForm'),button=form.querySelector('.modal-buttons .primary'),cancel=$('#cancelModal'),close=$('#modalClose'),stop=$('#fundRefreshStop'),valid=()=>context.current()&&form.isConnected;button.textContent='获取所选净值';button.disabled=!funds.length;
 const shown=()=>funds.filter(f=>pickerMatches('Fund',f,$('#fundRefreshSearch').value));$('#fundRefreshSearch').oninput=()=>{const ids=new Set(shown().map(f=>f.FundID));form.querySelectorAll('[data-refresh-row]').forEach(r=>r.classList.toggle('hidden',!ids.has(r.dataset.refreshRow)))};$('#fundRefreshSelect').onclick=()=>{const ids=new Set(shown().map(f=>f.FundID));form.querySelectorAll('[name=funds]').forEach(el=>{if(ids.has(el.value))el.checked=true})};$('#fundRefreshClear').onclick=()=>form.querySelectorAll('[name=funds]').forEach(el=>el.checked=false);stop.onclick=()=>{stopped=true;stop.disabled=true;stop.textContent='当前结束后停止'};
 state.recordCloseGuard=()=>!running;cancel.onclick=requestModalClose;
 form.onsubmit=async e=>{e.preventDefault();if(running||!valid())return;const ids=new FormData(form).getAll('funds');if(!ids.length){$('#modalError').textContent='请至少选择一只基金';return}running=true;stopped=false;state.recordBusy=true;$('#modalError').textContent='';const controls=new Map([...form.querySelectorAll('input,button')].map(el=>[el,el.disabled]));for(const el of controls.keys())el.disabled=true;close.disabled=true;stop.classList.remove('hidden');stop.disabled=false;stop.textContent='停止后续获取';let success=0,processed=0;
  try{for(const id of ids){if(stopped||!valid())break;const status=form.querySelector('[data-refresh-result="'+CSS.escape(id)+'"]');status.textContent='正在获取…';try{const result=await api(context.root+'/funds/'+id+'/refresh-nav','POST',{});success++;if(valid()){status.textContent='完成 · '+result.records+' 条；保持 '+(result.unchanged||0)+' 条';form.querySelector('[name=funds][value="'+CSS.escape(id)+'"]').checked=false}}catch(err){if(valid())status.textContent='失败 · '+(err.status===409?'获取期间资料已变化，请刷新核对':err.message)}processed++;if(valid())$('#fundRefreshSummary').textContent='已处理 '+processed+' / '+ids.length+' 只；成功 '+success+' 只'}if(valid()){await preload();await render();if(valid())$('#fundRefreshSummary').textContent=(stopped?'已停止：':'获取结束：')+'已处理 '+processed+' / '+ids.length+' 只，成功 '+success+'，失败 '+(processed-success)+'。未处理或失败的基金保留勾选。'}}catch(error){if(valid())$('#modalError').textContent=error.message}finally{running=false;state.recordBusy=false;close.disabled=false;if(valid()){for(const [el,disabled]of controls)el.disabled=disabled;stop.classList.add('hidden');button.textContent=stopped?'继续获取所选净值':'获取所选净值'}}
 };
}
async function showFundNAVChart(selected){
 const funds=(state.refs.Fund||[]).filter(fund=>fund.FundTypeID!==0);
 if(!funds.length)return writable()?editFundRecord():notice('账本中还没有基金');
 return showHistoricalPriceChart({family:'fund',title:'基金净值',productLabel:'基金',kind:'nav',products:funds.map(fund=>({id:fund.FundID,code:fund.FundCode,name:fund.FundName})),selected:funds.some(fund=>fund.FundID===selected)?selected:undefined,endpoint:id=>'/funds/'+encodeURIComponent(id)+'/nav-history',history:showFundNAVHistory,edit:editFundNAV});
}
