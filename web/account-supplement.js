'use strict';
function accountSupplementHTML(account,data,valuation){
 if(!data)return '';const type=Number(account.AccountTypeID),rows=data.holdings||[],c=data.config||{};
 if(type===24)return futuresPanelHTML(account,data.futures);
 if(type===5)return depositPanelHTML(account,data.deposit);
 if([15,20].includes(type))return wealthPanelHTML(account,data,valuation);
 if(type===11)return itemsPanelHTML(account,data.items_workspace);
 if(type===13)return policyPanelHTML(account,data);
 if(type===19&&state.workflowFeatures?.amortization_plan&&typeof amortizationAccountHTML==='function')return amortizationAccountHTML(account,data);
 if(type===3){const plans=data.installments||[];return creditPanelHTML(account,data.credit)+`<section class="card account-supplement"><div class="life-section-heading"><h2>信用卡与分期</h2></div><div class="supplement-stats"><div><small>信用额度</small><b>${money(c.Amount,account.Currency)}</b></div><div><small>每月还款日</small><b>${c.RepayDate||'—'} 日</b></div><div><small>分期计划</small><b>${plans.length} 项</b></div></div><div class="table-wrap"><table><thead><tr><th>办理日期</th><th>总本金</th><th>已入账期数</th><th>剩余本金</th><th>下次入账日</th><th></th></tr></thead><tbody>${plans.map(p=>`<tr><td>${esc(p.CreateDate)}</td><td>${money(p.Amount)}</td><td>${p.PeriodCompleted} / ${p.Period}</td><td>${money(p.remaining_principal)}</td><td>${esc(p.next_date||'已完成')}</td><td>${p.plan?`<button data-installment-view="${esc(p.CreditCardInstallmentID)}">分摊安排</button>`:''}${writable()&&p.next_date?`<button data-installment-next="${esc(p.CreditCardInstallmentID)}" ${p.next_date>today()?'disabled':''}>入账下一期</button><button data-installment-settle="${esc(p.CreditCardInstallmentID)}">提前结清</button>`:''}</td></tr>`).join('')||'<tr><td colspan="6">通过分期购物或账单分期建立计划。</td></tr>'}</tbody></table></div></section>`}
 if(type===17&&(data.advances||[]).length)return debtPanelHTML(account,data.debt)+`<section class="card account-supplement"><div class="life-section-heading"><h2>垫付与报销</h2></div><div class="table-wrap"><table><thead><tr><th>垫付日期</th><th>备注</th><th>垫付总额</th><th>已冲销</th><th>待报销</th><th></th></tr></thead><tbody>${data.advances.map(r=>`<tr><td>${esc(r.TransDate)}</td><td>${esc(r.Remark)}</td><td>${money(r.AmountIn)}</td><td>${money(r.reimbursed)}</td><td>${money(r.outstanding)}</td><td>${r.outstanding>0&&writable()?`<button data-advance-collect="${esc(r.TransID)}" data-amount="${esc(r.outstanding)}">报销记账</button>`:''}</td></tr>`).join('')}</tbody></table></div></section>`;
 return [6,17].includes(type)?debtPanelHTML(account,data.debt):'';
}
function bindAccountSupplement(account,data,valuation){if(!data)return;const type=Number(account.AccountTypeID),cash=data.cash_account_id||'';const record=(kind,object,extra={})=>openRecordForm(null,{kind,account_id:account.AccountID,defaults:{account_id:account.AccountID,to_account_id:cash,object_id:object,fund_id:type===20?object:undefined,...extra}});
 if([15,20].includes(type))bindWealthPanel(account,data,valuation);
 if(type===3)bindCreditPanel(account,data.credit);
 if([6,17].includes(type))bindDebtPanel(account,data.debt);
 if(type===11)bindItemsPanel(account,data.items_workspace);
 if(type===24)bindFuturesPanel(account,data.futures);
 if(type===5)bindDepositPanel(account,data.deposit);
 lifeButton('policySurrender',()=>record('insurance_surrender',''));lifeButton('viewPolicySurrender',()=>loadTransaction(data.policy_end_transaction));
 lifeButton('supplementProducts',()=>supplementProductManager(account));lifeButton('supplementNewItem',()=>itemCatalogForm(account));lifeButton('supplementCashValue',()=>policyCashValueForm(account));lifeButton('policyCashHistory',()=>showPolicyCashHistory(account));
 document.querySelectorAll('[data-supplement-sell]').forEach(b=>b.onclick=()=>record(type===20?'money_sell':'wealth_sell',b.dataset.supplementSell));document.querySelectorAll('[data-supplement-income]').forEach(b=>b.onclick=()=>record(type===20?'money_dividend':'wealth_dividend',b.dataset.supplementIncome));document.querySelectorAll('[data-item-sell]').forEach(b=>b.onclick=()=>record('item_sell',b.dataset.itemSell));document.querySelectorAll('[data-item-quote]').forEach(b=>b.onclick=()=>{dialog('录入物品估价','<div class="form-grid">'+input('date','估价日期',today(),'type="date" required')+input('price','物品单价','','type="number" min="0.01" step="0.01" required')+'</div>',f=>api(native()+'/catalog/SkuPrice','POST',{fields:{SkuID:b.dataset.itemQuote,ChangeDate:f.get('date'),Price:Number(f.get('price'))},request_id:crypto.randomUUID()}))});
 document.querySelectorAll('[data-amortization-detail]').forEach(b=>b.onclick=()=>showAmortizationPlan(b.dataset.amortizationDetail).catch(notice));
 document.querySelectorAll('[data-amortization-history]').forEach(b=>b.onclick=()=>showScheduleDetail(b.dataset.amortizationHistory).catch(notice));
 document.querySelectorAll('[data-installment-view]').forEach(b=>b.onclick=()=>showSavedInstallmentPlan(account,b.dataset.installmentView).catch(notice));
 document.querySelectorAll('[data-installment-next]').forEach(b=>b.onclick=()=>state.workflowFeatures?.installment_execution&&(data.installments||[]).find(p=>p.CreditCardInstallmentID===b.dataset.installmentNext)?.plan?showSavedInstallmentPlan(account,b.dataset.installmentNext).catch(notice):record('installment_charge','',{installment_id:b.dataset.installmentNext}));document.querySelectorAll('[data-installment-settle]').forEach(b=>b.onclick=()=>record('installment_settle','',{installment_id:b.dataset.installmentSettle}));document.querySelectorAll('[data-advance-collect]').forEach(b=>b.onclick=()=>record('reimburse','',{original_id:b.dataset.advanceCollect,amount:b.dataset.amount}));
}
function supplementProductManager(account){return showProductCatalog(Number(account.AccountTypeID)===20?'Fund':'BankProduct',{account})}
function itemCatalogForm(account,row){return editItemCatalog(account,row)}

function initializeReminders(){if(!$('#productReminders')){const b=document.createElement('button');b.id='productReminders';b.className='tool-button';b.textContent='提醒';b.onclick=()=>showProductReminders().catch(notice);$('.toolbar-actions').prepend(b)}}
async function showProductReminders(){return state.pendingPushBook?openPushReminder(state.pendingPushBook,state.pendingPushKind):showReminderWorkspace()}
