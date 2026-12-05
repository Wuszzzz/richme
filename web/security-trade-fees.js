'use strict';
const securityFeeLabels={commission:'佣金',stamp:'印花税',transfer:'过户费',levy:'交易征费',other:'其他费用（结算、监管等）'};
function securityFeeCents(value){const text=String(value||'0'),match=text.match(/^(\d+)(?:\.(\d+))?$/);if(!match||/[1-9]/.test((match[2]||'').slice(2)))return null;return BigInt(match[1])*100n+BigInt((match[2]||'').slice(0,2).padEnd(2,'0'))}
function securityFeeTotal(fees){let total=0n;for(const key of Object.keys(securityFeeLabels)){const cents=securityFeeCents(fees[key]);if(cents==null)throw Error('证券费用明细须为精确到分的非负金额');total+=cents}return balanceSheetDecimal(total)}
function bindSecurityTradeFees(form,kind,values={},editing=false){
 if(!['security_buy','security_sell','security_short','security_cover','security_quota'].includes(kind)||!form.elements.fee)return;
 const context=bookReadContext(),fee=form.elements.fee,initial=values.security_fees||{commission:'0',stamp:'0',transfer:'0',levy:'0',other:String(values.fee||'0')},mode=values.security_fee_mode|| (recordingPreferences().securityFeeDetails?'details':'total');
 const box=document.createElement('section');box.className='security-trade-fees';box.innerHTML=select('security_fee_mode','证券费用填写方式',opt('total','只填总手续费',mode==='total')+opt('details','逐项填写费用明细',mode==='details'))+'<details id="securityFeeDetails" '+(recordingPreferences().securityFeeDetails?'open':'')+'><summary>证券费用明细</summary><div class="form-grid">'+Object.entries(securityFeeLabels).map(([key,label])=>input('security_fee_'+key,label,initial[key]||'0','type="number" step="any"')).join('')+'</div></details><div class="setup-actions"><button type="button" id="securityFeeCalculate">按当前账户费率计算</button></div><p class="file-info" id="securityFeeStatus">明细合计等于总手续费；只填总额会清除本次交易的费用分项。自动计算需核对后保存为本次实际费用。修改旧交易保留原费用，不因账户费率变化自动重算。</p>';
 fee.closest('label').parentElement.insertAdjacentElement('afterend',box);const find=id=>box.querySelector('#'+id),inputs=Object.keys(securityFeeLabels).map(key=>form.elements['security_fee_'+key]),auto=form.elements.auto_fee;let busy=false,serial=0;
 if(editing&&auto)auto.value='false';
 const valid=()=>context.current()&&form.isConnected&&$('#modal').open;
 function refresh(recalculate=false){const details=form.elements.security_fee_mode.value==='details';find('securityFeeDetails').hidden=!details;inputs.forEach(el=>el.disabled=!details);fee.readOnly=details;if(details&&recalculate){try{fee.value=securityFeeTotal(Object.fromEntries(Object.keys(securityFeeLabels).map(key=>[key,form.elements['security_fee_'+key].value])));find('securityFeeStatus').textContent='本次费用明细合计 '+fee.value+'，保存后作为实际手续费。'}catch(error){find('securityFeeStatus').textContent=error.message}}}
 form.addEventListener('submit',event=>{if(busy){event.preventDefault();event.stopImmediatePropagation();$('#modalError').textContent='正在计算费用，请等待完成后再保存。'}},true);
 form.elements.security_fee_mode.onchange=()=>{serial++;if(form.elements.security_fee_mode.value==='details'){const total=securityFeeCents(fee.value),known=inputs.slice(0,4).map(el=>securityFeeCents(el.value));if(total!=null&&known.every(n=>n!=null)){const remaining=total-known.reduce((a,b)=>a+b,0n);if(remaining>=0n)form.elements.security_fee_other.value=balanceSheetDecimal(remaining)}}refresh(false)};

 inputs.forEach(el=>el.addEventListener('input',()=>{serial++;if(auto)auto.value='false';refresh(true)}));
 const fingerprint=()=>JSON.stringify([form.elements.account_id.value,form.elements.object_id.value,form.elements.quantity.value,form.elements.price.value]);
 find('securityFeeCalculate').onclick=async()=>{
  if(busy||!valid()||state.recordBusy)return;const stamp=fingerprint(),sequence=++serial;busy=true;form.dataset.securityFeePreview='1';find('securityFeeCalculate').disabled=true;form.querySelectorAll('.modal-buttons button[type="submit"],.modal-buttons button:not([type])').forEach(b=>b.disabled=true);$('#modalError').textContent='';
  try{const response=await api(context.root+'/security-fee-preview','POST',{kind,account_id:form.elements.account_id.value,object_id:form.elements.object_id.value,quantity:form.elements.quantity.value,price:form.elements.price.value});if(!valid()||sequence!==serial)return;if(stamp!==fingerprint())throw Error('账户、产品、数量或价格已变化，请重新计算');form.elements.security_fee_mode.value='details';for(const key of Object.keys(securityFeeLabels))form.elements['security_fee_'+key].value=response.fees[key];fee.value=response.fee;if(auto)auto.value='false';refresh();find('securityFeeDetails').open=true;find('securityFeeStatus').textContent='按当前账户费率计算合计 '+response.fee+' '+response.currency+'。请核对实际成交费用后保存。'}catch(error){if(valid())$('#modalError').textContent=error.message}finally{busy=false;delete form.dataset.securityFeePreview;if(valid()){find('securityFeeCalculate').disabled=false;if(!state.recordBusy)form.querySelectorAll('.modal-buttons button[type="submit"],.modal-buttons button:not([type])').forEach(b=>b.disabled=false)}}
 };
 refresh();
}
function collectSecurityTradeFees(op,form){
 if(!form.has('security_fee_mode'))return;op.security_fee_mode=String(form.get('security_fee_mode'));
 if(op.security_fee_mode==='details')op.security_fees=Object.fromEntries(Object.keys(securityFeeLabels).map(key=>[key,String(form.get('security_fee_'+key)||'0')]));
}
