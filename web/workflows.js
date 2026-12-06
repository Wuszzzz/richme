'use strict';
async function loadWorkflowLibrary(){
 const context=bookReadContext(),data=await api(context.root+'/workflows');if(!context.current())return;
 state.workflows=data.workflows;state.transactionTypes=data.transaction_types;state.workflowFeatures=data.features||{};
 for(const w of state.workflows)operationNames[w.kind]=w.name;
}
function operationChoices(selected){
 const groups=new Map([['日常记账',Object.entries(operationNames).filter(([k])=>!state.workflows?.some(w=>w.kind===k))]]);
 for(const w of state.workflows||[]){if(!groups.has(w.group))groups.set(w.group,[]);groups.get(w.group).push([w.kind,w.name])}
 return [...groups].map(([group,items])=>`<optgroup label="${esc(group)}">${items.map(([key,name])=>opt(key,name,key===selected)).join('')}</optgroup>`).join('');
}
const workflowObjectTypes={object_security:['Bond','BondID','BondName'],object_metal:['MetalProduct','MetalProductID','MetalProductName'],object_crypto:['Crypto','CryptoID','CryptoName'],object_bond:['DebentureProduct','DebentureProductID','DebentureProductName'],object_bank:['BankProduct','BankProductID','BankProductName'],object_item:['Sku','SkuID','SkuName'],object_futures:['ProductFutures','ProductFuturesID','ProductFuturesName']};
function workflowOptions(rows,key,title,selected){return opt('','请选择',!selected)+rows.map(r=>opt(r[key],r[title]||r[key],r[key]===selected)).join('')}
function renderWorkflowFields(kind,existing){
 if(typeof amortizationEnabled==='function'&&amortizationEnabled(kind,existing))return renderAmortizationFields(kind,existing||{});
 const w=state.workflows.find(w=>w.kind===kind),values=existing||{},accounts=(state.refs.Account||[]).filter(a=>!a.isDeleted&&a.AccountTypeID!==0),eligible=accounts.filter(a=>(!a.isWriteoff||a.AccountID===values.account_id)&&(!w.account_types?.length||w.account_types.includes(a.AccountTypeID)));
 let html='<div class="form-grid">'+select('account_id',w.account_types?.length?'业务账户':'转出账户',workflowOptions(eligible,'AccountID','AccountName',values.account_id));
 const fields=[...w.fields];if(kind==='bond_expire'&&Number(values.interest||0)&&!fields.includes('interest'))fields.splice(fields.indexOf('price')+1,0,'interest');if(['bond_cash','bond_expire'].includes(kind)&&Number(values.fee||0)&&!fields.includes('fee'))fields.push('fee');
 for(const field of fields){
  if(field==='fee'&&['installment_purchase','installment_bill'].includes(kind)&&state.workflowFeatures?.installment_plan)continue;
  if(field==='to_account_id')html+=select(field,['TransFer','TransExchange'].includes(w.table)?'转入账户':'资金账户',workflowOptions(/^(wealth|money)_/.test(kind)?wealthTradeCashAccounts(values.account_id,values[field]):accounts.filter(a=>!a.isWriteoff||a.AccountID===values[field]),'AccountID','AccountName',values[field]));
  else if(field==='object_holding')html+=select('object_id','投资产品',holdingObjectOptions(values.account_id,values.object_id||values.fund_id));
  else if(field.startsWith('category_')){if(field==='category_auto')continue;html+=select('category_id',field==='category_income'?'收入分类':'支出分类',categoryOptions(values.category_id,field==='category_income'?'income':'expense'))}
  else if(workflowObjectTypes[field]){const[table,key,title]=workflowObjectTypes[field];html+=select('object_id','产品',workflowOptions(state.refs[table]||[],key,title,values.object_id))}
  else if(['fund_id','to_fund_id'].includes(field)){html+=select(field,kind==='fund_convert'?(field==='fund_id'?'转出基金':'转入基金'):'基金',workflowOptions((state.refs.Fund||[]).filter(f=>f.FundTypeID!==0),'FundID','FundName',values[field]))}
  else if(field==='first_date'||field==='expiry_date')html+=input(field,field==='first_date'?'首期入账日期':'合约到期日',values[field]||'','type="date" required');
  else if(field==='periods')html+=input(field,'分期期数',values[field]||'12','type="number" min="1" max="120" step="1" required');
  else if(field==='direction')html+=select(field,'合约方向',opt('0','买多',values.direction!==1)+opt('1','卖空',values.direction===1));
  else if(field==='margin')html+=input('margin_percent','保证金比例（%）',values[field]!==undefined&&values[field]!==''?Number((Number(values[field])*100).toFixed(6)):'','type="number" min="0.000001" max="100" step="0.000001" required')+'<input type="hidden" name="margin" value="'+esc(values[field]??'')+'">';
  else if(field==='installment_id')html+=select(field,'分期计划',opt('','请选择')+(state.refs.CreditCardInstallment||[]).map(r=>opt(r.CreditCardInstallmentID,`${(state.refs.Account||[]).find(a=>a.AccountID===r.AccountID)?.AccountName||'信用卡'} · ${money(r.Amount)} · ${r.PeriodCompleted}/${r.Period} 期`,r.CreditCardInstallmentID===values.installment_id)).join(''));
  else if(field==='event_id')html+=select(field,'AA 活动',workflowOptions(state.refs.AAEvent||[],'AAEventID','AAEventName',values.event_id));
  else if(field==='people')html+='<label>参与分摊的人<select name="people" multiple required>'+((state.refs.Person||[]).filter(p=>p.PersonType!==2).map(p=>opt(p.PersonID,p.PersonName,values.people?.includes(p.PersonID))).join(''))+'</select></label>';
  else if(field==='person_id')html+=select(field,'本次付款／收款人',workflowOptions((state.refs.Person||[]).filter(p=>p.PersonType!==2),'PersonID','PersonName',values.person_id));
  else if(field==='items')html+='<div id="workflowItemRows" style="grid-column:1/-1"></div><button type="button" id="addWorkflowItem">＋ 添加物品</button>';
  else if(field==='original_id'){const rows=(state.refs.TransDebt||[]).filter(r=>!r.ReimburseTransID||r.TransID===values.original_id);html+=select(field,'原垫付记录',opt('','请选择')+rows.map(r=>opt(r.TransID,`${money(r.AmountIn)} · ${(state.refs.Account||[]).find(a=>a.AccountID===r.AccountID)?.AccountName||'应收款'} · ${r.TransID.slice(0,6)}`,r.TransID===values.original_id)).join(''))}
  else if(field==='reinvest')html+=select(field,'红利去向',opt('false','转入资金账户',!values.reinvest)+opt('true','红利再投',!!values.reinvest));
  else{
   const fractional=(['quantity','to_quantity','price','to_price'].includes(field)||field==='interest'&&kind.startsWith('bond_')),optional=['fee','discount','interest'].includes(field),negative=field==='interest'&&kind==='wealth_sell'||field==='cost'&&kind==='holding_adjust';
   const names={amount:kind.startsWith('debt_')?'本金金额':kind==='bond_interest'?'实际利息总额':'金额',settlement_fee:'提前结清费用',fee:'手续费',discount:'优惠金额',interest:kind==='bond_expire'?'原每份计息（并入全价后清零）':kind.startsWith('bond_')?'每份计息':kind==='wealth_sell'?'本次收益（可负）':kind==='wealth_dividend'?'分红金额':'本次利息',cost:['wealth_adjust','money_adjust'].includes(kind)?'调整后的持有金额':kind==='holding_adjust'?'调整后的总成本（可负）':'出售部分的账面成本',quantity:kind==='fund_convert'?'转出份额':'数量',price:kind==='bond_expire'?'全价':kind.startsWith('bond_')?'净价':kind==='fund_convert'?'转出净值':'成交价格',to_quantity:'转入份额',to_price:'转入净值'};
   html+=input(field,names[field]||field,values[field]??(optional?'0':''),`type="number" inputmode="decimal" step="${fractional?'0.00000001':'0.01'}" ${negative?'':`min="${optional||['wealth_adjust','money_adjust'].includes(kind)&&field==='cost'?'0':fractional?'0.00000001':'0.01'}"`} ${optional?'':'required'}`);
  }
 }
 html+='</div>';if(typeof installmentFieldsHTML==='function')html+=installmentFieldsHTML(kind,values);if(kind.startsWith('futures_')&&values.contract_id)html+='<input type="hidden" name="contract_id" value="'+esc(values.contract_id)+'">';
 if(!eligible.length)html+='<div class="note">请先在资产中创建对应类型的账户，再录入这项业务。</div>';
 if(w.note)html+='<div class="note">'+esc(w.note)+'</div>';
 if(['bond_buy','bond_sell','bond_cash','bond_expire'].includes(kind))html+='<p id="bondAmountPreview" class="note" role="status"></p>';
 if(kind.startsWith('futures_'))html+='<input type="hidden" name="product_revision" value=""><p id="futuresTradePreview" class="note" role="status"></p><div class="setup-actions"><button type="button" id="futuresFeeCalculate">计算本次手续费</button>'+(kind==='futures_open'?'<button type="button" id="futuresApplyMargin">使用品种默认保证金</button>':'')+'</div>';
 if(kind==='fund_convert')html+='<div id="conversionPreview" class="note" aria-live="polite">填写确认净值和份额后，自动核算退回金额。</div>';
 return html;
}
function exactNumber(value){if(value==null)return '—';const text=String(value);if(!/^-?\d+(?:\.\d{1,20})?$/.test(text))return num(value);let [whole,fraction='']=text.split('.');fraction=fraction.replace(/0+$/,'');whole=groupNumberText(whole);return whole+(fraction?'.'+fraction:'')}
function investmentQuantity(row){return exactNumber(row.quantity_exact??row.quantity)}
function cryptoQuantityError(text,places,zero){if(!/^\d{1,12}(?:\.\d{1,20})?$/.test(text))return '请填写普通十进制数量，整数最多12位、小数最多20位';if(!zero&&!/[1-9]/.test(text))return '数量必须大于零';if(!Number.isInteger(places)||places<0||places>20)return '请先将产品数量小数位设为1至20位';if((text.split('.')[1]||'').replace(/0+$/,'').length>places)return '该数字货币数量最多保留'+places+'位小数';return ''}
function bindCryptoQuantity(form){const f=form.elements,q=f.quantity;if(!q||!(f.kind.value.startsWith('crypto_')||f.kind.value==='holding_adjust'))return;let hint=form.querySelector('[data-crypto-quantity-hint]');if(!hint){hint=document.createElement('small');hint.dataset.cryptoQuantityHint='';hint.className='file-info';q.after(hint)}const update=()=>{const kind=f.kind.value,isCrypto=kind.startsWith('crypto_')||kind==='holding_adjust'&&Number((state.refs.Account||[]).find(a=>a.AccountID===f.account_id.value)?.AccountTypeID)===66;if(isCrypto){q.type='text';q.inputMode='decimal';q.maxLength=33;q.removeAttribute('min');q.removeAttribute('step');const product=(state.refs.Crypto||[]).find(p=>p.CryptoID===f.object_id?.value),places=Number(product?.CryptoMinUnit??20);hint.textContent=product?'数量精确到小数点后 '+places+' 位，最小数量 '+(places?'0.'+'0'.repeat(Math.max(0,Math.min(20,places)-1))+'1':'1'):'先选择数字货币';q.setCustomValidity(q.value?cryptoQuantityError(q.value,places,kind==='holding_adjust'):'')}else{q.type='number';q.removeAttribute('maxlength');q.step='0.00000001';q.min=kind==='holding_adjust'?'0':'0.00000001';q.setCustomValidity('');hint.textContent=''}};q.addEventListener('input',update);f.object_id?.addEventListener('change',update);f.account_id?.addEventListener('change',update);update()}
function bindWorkflowFields(existing){
 $('#operationFields').oninput=null;
 if($('#workflowItemRows')){
  const lines=existing?.items||[{}];lines.forEach(addWorkflowItem);
  $('#addWorkflowItem').onclick=()=>addWorkflowItem({});
 }

 document.querySelectorAll('#operationFields select').forEach(el=>el.required=true);
 if($('#modalForm').elements.kind.value==='holding_adjust'){const select=$('#modalForm').elements.account_id;select.addEventListener('change',()=>{$('#modalForm').elements.object_id.innerHTML=holdingObjectOptions(select.value,'')});$('#modalForm').elements.quantity.min='0';$('#modalForm').elements.cost.removeAttribute('min');}
 if(/^(wealth|money)_/.test($('#modalForm').elements.kind.value))bindWealthTradeCash($('#modalForm'));
 if(typeof bindFuturesTrade==='function')bindFuturesTrade($('#modalForm'),existing);bindCryptoQuantity($('#modalForm'));if(typeof bindBondTrade==='function')bindBondTrade($('#modalForm'));
 if(typeof bindInstallmentPlan==='function')bindInstallmentPlan($('#modalForm'),existing);
 const preview=$('#conversionPreview');if(!preview)return;
 $('#operationFields').oninput=()=>{const f=$('#modalForm').elements;const gross=Number(f.quantity.value)*Number(f.price.value),dest=Number(f.to_quantity.value)*Number(f.to_price.value),refund=Math.round(gross*100)/100-Math.round(dest*100)/100-Number(f.fee.value||0);preview.textContent=`转出 ${money(gross)} − 转入 ${money(dest)} − 费用 ${money(f.fee.value||0)} = 退回 ${money(refund)}。最终以服务端按分计算的结果为准。`};
}
async function renderPortfolio(){
 const request=viewReadContext('portfolio'),data=await api(request.root+'/portfolio');if(!request.current())return;
 $('#moduleContent').innerHTML='<div class="note">成本按移动加权平均法计算；债券按产品保存的每份面值估值，其他品种使用已记录的最新价格。行情缺失时保留空值。</div><div class="holdings-grid">'+data.map(h=>`<section class="card holding"><h3>${esc(h.name)}</h3><small>${esc(h.account_name)} · ${esc(h.currency)}</small><div class="value">${money(h.market_value,h.currency)}</div>${[['持有数量',investmentQuantity(h)],['剩余成本',money(h.cost)],['已实现收益',money(h.realized)],['持有收益',money(h.unrealized)]].map(([name,value])=>`<div class="line"><span class="muted">${name}</span><b>${value}</b></div>`).join('')}<div class="footer"><small>${esc(h.price_date||h.valuation_note||'尚未记录价格')}</small></div></section>`).join('')+'</div>';
 if(!data.length)$('#moduleContent').innerHTML+='<div class="empty">添加投资产品和账户后，通过记一笔录入买入交易。</div>';
}
async function showWorkflowCoverage(){
 const data=await api(native()+'/workflows'),supported=data.transaction_types.filter(t=>t.supported);
 dialog('业务功能覆盖',`<p class="file-info">已开放 ${supported.length} / ${data.transaction_types.length} 种交易类型的基础录入。此比例仅代表写入类型，完整产品还需核对计划、附件、离线和客户端。</p><div class="table-wrap"><table><thead><tr><th>业务</th><th>状态</th></tr></thead><tbody>${data.transaction_types.map(t=>`<tr><td>${esc(t.name)}</td><td><span class="pill">${t.supported?'基础流程已开放':'待实现'}</span></td></tr>`).join('')}</tbody></table></div>`,async()=>{});
}

function addWorkflowItem(line){
 const div=document.createElement('div');div.className='form-array workflow-item';const selling=$('#modalForm').elements.kind.value==='items_sell';
 div.innerHTML='<div class="form-grid">'+select('','物品',workflowOptions(state.refs.Sku||[],'SkuID','SkuName',line.object_id)).replace('<select ','<select data-item-object required ')+select('','分类',categoryOptions(line.category_id,selling?'income':'expense')).replace('<select ','<select data-item-category required ')+input('','数量',line.quantity||'','data-item-quantity type="number" min="0.00000001" step="0.00000001" required')+input('','单价',line.price||'','data-item-price type="number" min="0.00000001" step="0.00000001" required')+'</div><button type="button" class="small danger" data-remove-item>移除</button>';
 $('#workflowItemRows').append(div);div.querySelector('[data-remove-item]').onclick=()=>div.remove();
}
function collectWorkflowItems(){return [...document.querySelectorAll('.workflow-item')].map(el=>({object_id:el.querySelector('[data-item-object]').value,category_id:el.querySelector('[data-item-category]').value,quantity:el.querySelector('[data-item-quantity]').value,price:el.querySelector('[data-item-price]').value}))}
