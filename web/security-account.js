'use strict';

const securityMarkets=[{id:1,name:'A股',currency:'CNY'},{id:2,name:'沪市B股',currency:'USD'},{id:3,name:'深市B股',currency:'HKD'},{id:4,name:'港股',currency:'HKD'},{id:5,name:'美股',currency:'USD'},{id:6,name:'其他市场',currency:''}];
function securityMarket(id){return securityMarkets.find(m=>m.id===Number(id))}
function securityDecimals(value,fallback=4){const n=Number(value??fallback);return Number.isInteger(n)&&n>=0&&n<=8?n:fallback}
function securityDisplay(value,decimals){if(value==null||!Number.isFinite(Number(value)))return '—';return formatDisplayNumber(value,decimals,decimals)}
function securityAccountFields(account,config={}){
 const market=securityMarket(config.SecurityTypeID??1),marketField=account?'<label>证券市场<strong>'+esc(market?.name||'原市场编码 '+config.SecurityTypeID)+'</strong></label>':select('market','证券市场',securityMarkets.map(m=>opt(m.id,m.name,m.id===1)).join(''));
 const decimalOptions=value=>Array.from({length:9},(_,i)=>opt(i,i+' 位',Number(value)===i)).join('')+(!Number.isInteger(Number(value))||value<0||value>8?opt(value,'原显示位数 '+value,true):'');
 return marketField+select('Company','开户机构',policyPersonOptions(config.Company,true))+select('security_price_decimals','价格与成本价显示小数位',decimalOptions(config.RoundPlacesWithPrice??4))+select('security_quantity_decimals','数量显示小数位',decimalOptions(config.RoundPlacesWithQuantity??2))+'<div class="security-market-note file-info" style="grid-column:1/-1" data-security-market-note></div>';
}
function securityAccountValues(form,config,account){
 const fields={Company:form.get('Company')||'',RoundPlacesWithPrice:Number(form.get('security_price_decimals')),RoundPlacesWithQuantity:Number(form.get('security_quantity_decimals'))};
 if(!account)fields.SecurityTypeID=Number(form.get('market'));else if(config?.SecurityTypeID!=null)fields.SecurityTypeID=Number(config.SecurityTypeID);
 return fields;
}
function bindSecurityAccountForm(form,account,options={}){
 const context=bookReadContext(),currency=form.elements.currency,market=form.elements.market,note=form.querySelector('[data-security-market-note]');
 const refresh=()=>{
  if(!form.isConnected||!context.current())return;const model=securityMarket(account?options.config?.SecurityTypeID:market?.value),code=model?.currency,current=account?.Currency||currency?.value,missing=!!current&&!(state.refs.Currency||[]).some(c=>c.EnAbbr===current);
  note.innerHTML=(account?'交易市场按原账户保存；不同市场请分别建立账户。':code?'此市场默认以 '+esc(code)+' 记账。':'其他市场可自行选择账本中已有的币种。')+' 价格与数量小数位只影响显示，记账计算保留原精度。'+(missing?'<p>账本中尚未配置 '+esc(current)+' 汇率，保存前请补充。</p><button type="button" data-security-add-currency>添加 '+esc(current)+' 汇率</button>':'');
  const button=note.querySelector('[data-security-add-currency]');if(button)button.onclick=()=>showSecurityCurrencyForm(current,form,()=>{if(!context.current()||!currency)return;currency.innerHTML=(state.refs.Currency||[]).filter(c=>!options.currency||c.EnAbbr===options.currency).map(c=>opt(c.EnAbbr,c.CurrencyName+' · '+c.EnAbbr,c.EnAbbr===current)).join('');currency.dispatchEvent(new Event('change',{bubbles:true}));refresh()});
 };
 if(market)market.addEventListener('change',()=>{const expected=securityMarket(market.value)?.currency;if(expected&&currency&&!options.currency){if(![...currency.options].some(o=>o.value===expected))currency.add(new Option(expected+'（需添加汇率）',expected));currency.value=expected;currency.dispatchEvent(new Event('change',{bubbles:true}))}refresh()});
 currency?.addEventListener('change',refresh);refresh();
}
async function showSecurityCurrencyForm(code,origin,onSaved){
 const context=bookReadContext(),dialogNode=document.createElement('dialog');dialogNode.className='account-create-dialog';dialogNode.innerHTML='<div class="picker-heading"><h2>添加币种与汇率</h2><button type="button" data-currency-close aria-label="关闭币种设置">✕</button></div><p class="file-info">汇率用于将此币种的资产折合账本本位币，请填写你要使用的实际汇率。</p><form>'+input('code','币种代码',code,'readonly')+input('name','币种名称',({USD:'美元',HKD:'港币'})[code]||code,'required maxlength="100"')+input('rate','1 '+code+' 折合本位币金额','','type="number" min="0.00000001" step="0.00000001" inputmode="decimal" required')+'<p class="account-create-error" role="alert"></p><div class="modal-buttons"><button type="button" data-currency-close>取消</button><button class="primary">保存汇率并返回</button></div></form>';document.body.append(dialogNode);
 const form=dialogNode.querySelector('form'),request=crypto.randomUUID();let busy=false,committed=null;const close=()=>{if(busy)return;dialogNode.close();dialogNode.remove();origin.querySelector('[data-security-add-currency]')?.focus()};dialogNode.querySelectorAll('[data-currency-close]').forEach(b=>b.onclick=close);dialogNode.addEventListener('cancel',e=>{e.preventDefault();close()});
 form.onsubmit=async e=>{e.preventDefault();if(busy)return;busy=true;const button=form.querySelector('.primary');button.disabled=true;form.querySelector('[role="alert"]').textContent='';try{
  if(!context.current()||!origin.isConnected)throw Error('账本已切换，请重新打开账户资料');
  if(!committed){const f=new FormData(form),rate=Number(f.get('rate'));if(!Number.isFinite(rate)||rate<=0)throw Error('请填写大于零的汇率');committed=await api(context.root+'/catalog/Currency','POST',{fields:{CurrencyName:String(f.get('name')||'').trim(),EnAbbr:code,RMBPrice:rate,isLocal:0},request_id:request});form.querySelectorAll('input').forEach(el=>el.disabled=true)}
  await preload();if(!context.current())return;if(!(state.refs.Currency||[]).some(c=>c.EnAbbr===code))throw Error('币种已保存，暂未读取到，请重试读取');dialogNode.close();dialogNode.remove();onSaved();if($('#modalError')?.textContent==='请先添加所选币种与汇率')$('#modalError').textContent='';
 }catch(error){if(dialogNode.isConnected){form.querySelector('[role="alert"]').textContent=(committed?'币种已保存。':'')+error.message;if(committed)button.textContent='重试读取币种'}}finally{busy=false;button.disabled=false}};
 dialogNode.showModal();form.elements.rate.focus();
}
