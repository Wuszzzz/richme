'use strict';
function futuresTradeEstimate(product,quantity,price,margin='0'){
 const scale=100000000n;
 const decimal=(value,metadata=false)=>{let text=String(value??'');if(metadata&&Number.isFinite(Number(text))&&/[eE]/.test(text)){const fixed=Number(text).toFixed(8);if(Number(fixed)!==Number(text))throw Error('品种参数超过8位小数，请核对后手填实际费用');text=fixed}if(!/^\d{1,13}(?:\.\d{1,8})?$/.test(text))throw Error('请填写最多8位小数的普通十进制数');const [whole,fraction='']=text.split('.');return BigInt(whole)*scale+BigInt(fraction.padEnd(8,'0'))};
 const money=(n,d)=>{const cents=(n*100n+d/2n)/d;if(cents<0n||cents>100000000000000n)throw Error('预计金额超出范围');return (cents/100n)+'.'+String(cents%100n).padStart(2,'0')};
 const q=decimal(quantity),p=decimal(price),m=decimal(product.ProductFuturesQuantity,true),rate=decimal(product.ProductFuturesFee??0,true),r=decimal(margin||'0');
 if(q<=0n||q%scale||p<=0n||m<=0n)throw Error('请选择有效品种，并填写正整数手数及大于0的价格');if(r>scale)throw Error('保证金比例须不超过1');const hands=q/scale,notional=p*m*hands,denominator=scale*scale,amount=money(notional,denominator),amountCents=BigInt(amount.replace('.',''));
 const type=Number(product.ProductFuturesFeeTypeID);let fee;if(type===0)fee=money(rate*hands,scale);else if(type===1)fee=money(amountCents*rate,100n*scale*10000n);else throw Error('该品种费用方式需手工核对，请填写实际手续费');
 return {fee,notional:amount,margin:money(amountCents*r,100n*scale)};
}
function bindFuturesTrade(form,values={}){
 const f=form.elements,kind=f.kind?.value;if(!['futures_open','futures_close'].includes(kind))return;
 const preview=form.querySelector('#futuresTradePreview'),calculate=form.querySelector('#futuresFeeCalculate'),defaults=form.querySelector('#futuresApplyMargin');if(!preview||!calculate)return;
 const setMargin=value=>{f.margin.value=String(value);if(f.margin_percent)f.margin_percent.value=String(Number((Number(value)*100).toFixed(6)))};
 let marginTouched=values.margin!==undefined&&values.margin!=='',calculated=null;
 const product=()=>state.refs.ProductFutures?.find(row=>row.ProductFuturesID===f.object_id.value&&!row.isDeleted),signature=()=>JSON.stringify([f.object_id.value,f.quantity.value,f.price.value,f.product_revision.value]);
 f.quantity.step='1';f.quantity.min='1';
 function update(){
  const row=product();f.product_revision.value=row?String(row._revision||0):'';calculate.disabled=!row;if(defaults)defaults.disabled=!row||!(Number(row.ProductFuturesMargin)>0&&Number(row.ProductFuturesMargin)<=1);
  if(!row){preview.textContent='选择期货品种后核对乘数、默认保证金及费用。';return}
  if(f.margin&&!values.id&&!marginTouched&&Number(row.ProductFuturesMargin)>0&&Number(row.ProductFuturesMargin)<=1)setMargin(row.ProductFuturesMargin);
  if(calculated&&calculated!==signature()){f.fee.setCustomValidity('成交信息已变化，请重新计算手续费或填写实际费用');calculated=null}
  const basis='每手数量 '+row.ProductFuturesQuantity+' · 品种手续费 '+row.ProductFuturesFee+(Number(row.ProductFuturesFeeTypeID)===1?' 元/万元':' 元/手')+'。';
  try{const estimate=futuresTradeEstimate(row,f.quantity.value,f.price.value,f.margin?.value||'0');preview.textContent=basis+'名义金额 '+estimate.notional+(f.margin?' · 保证金占用 '+estimate.margin:'')+' · 按品种计算手续费 '+estimate.fee+'。按实际成交信息核对。'}catch(error){preview.textContent=basis+'金额核对：'+error.message}
 }
 calculate.onclick=()=>{const row=product();if(!row)return;try{f.fee.value=futuresTradeEstimate(row,f.quantity.value,f.price.value,f.margin?.value||'0').fee;f.fee.setCustomValidity('');calculated=signature();update()}catch(error){preview.textContent=error.message}};
 if(defaults)defaults.onclick=()=>{const row=product();if(row&&Number(row.ProductFuturesMargin)>0&&Number(row.ProductFuturesMargin)<=1){setMargin(row.ProductFuturesMargin);marginTouched=false;update()}};
 f.fee.addEventListener('input',()=>{calculated=null;f.fee.setCustomValidity('');update()});(f.margin_percent||f.margin)?.addEventListener('input',()=>{marginTouched=true;if(f.margin_percent)f.margin.value=f.margin_percent.value===''?'':(Number(f.margin_percent.value)/100).toFixed(8).replace(/0+$/,'').replace(/\.$/,'');update()});for(const key of ['quantity','price'])f[key].addEventListener('input',update);f.object_id.addEventListener('change',update);update();
}
function collectFuturesTradeFields(op,form){if(op.kind.startsWith('futures_')&&form.has('product_revision')&&form.get('product_revision')!=='')op.product_revision=Number(form.get('product_revision'))}

async function reviewFuturesProductConflict(row,path,user,token,currentSession,mapping){
 if(!['futures_open','futures_close'].includes(row.body?.kind)||row.body.product_revision==null)return false;
 const root=path.match(/^(\/books\/[^/]+\/native)\/transactions(?:\/[^/]+)?$/)?.[1];if(!root)return false;
 const body=replaceOfflineIDs(row.body,mapping),product=(await offlineConflictRead(root+'/rows/ProductFutures?limit=1&filter.ProductFuturesID='+encodeURIComponent(body.object_id),token)).rows?.[0];
 if(!currentSession())return true;if(!product)throw Error('原期货品种已不存在，本机草稿已保留，请先核对资料');
 const revision=Number(product._revision||0);if(revision===Number(body.product_revision))return false;
 const current=row.method==='POST'?null:await offlineConflictRead(path,token);if(!currentSession())return true;
 if(row.method!=='POST'&&!current)throw Error('原交易已不存在，本机草稿已保留，请核对后重新处理');
 const transactionChanged=current&&Number(current.revision??current._revision??0)!==Number(body.revision??0);
 const refs=transactionChanged?await offlineConflictReferences({...row,body},current,currentSession,p=>offlineConflictRead(p,token)):{};if(!currentSession())return true;
 const estimate=futuresTradeEstimate(product,body.quantity,body.price,body.margin||'0');let busy=false;
 const items=[['所属账本',offlinePendingBook(row)],['品种',product.ProductFuturesCode+' · '+product.ProductFuturesName],['本机交易',body.quantity+' 手 × '+body.price],['本机实际手续费',body.fee||'0'],...(body.kind==='futures_open'?[['本机保证金比例',body.margin]]:[]),['当前合约乘数',product.ProductFuturesQuantity],['按当前乘数计算的名义金额',estimate.notional],...(body.kind==='futures_open'?[['按本机比例计算的保证金占用',estimate.margin]]:[]),['当前品种计算手续费',estimate.fee]];
 dialog('核对期货品种变化','<p class="file-info">品种资料在离线期间发生变化。请核对当前乘数与预计金额，金额按原业务账户币种显示；本机填写的实际手续费和保证金比例会保留。</p><dl class="transaction-detail-fields">'+items.map(([name,value])=>'<div><dt>'+esc(name)+'</dt><dd>'+esc(value)+'</dd></div>').join('')+'</dl>'+(transactionChanged?'<h3>这笔交易也已被修改</h3><p class="note">请同时核对下列交易差异。确认后会以本机草稿替换服务器当前交易内容。</p>'+offlineConflictHTML({...row,body},current,refs):''),async()=>{busy=true;try{await withOfflineQueueLock(user,async()=>{
  if(!currentSession())throw Error('登录用户已切换，请重新核对');const latest=await localRecords('pending','get',row.key);if(!latest||latest.user!==user||JSON.stringify(latest.body)!==JSON.stringify(row.body)||latest.path!==row.path||latest.method!==row.method)throw Error('本机草稿已在其他页面变化，请关闭后重新核对');
  latest.body={...latest.body,product_revision:revision,...(current?{revision:current.revision??current._revision??0}:{}) ,request_id:crypto.randomUUID()};latest.resolved_revision=true;latest.error='';latest.status=0;latest.sending=false;latest.attempted=false;await localRecords('pending','put',latest);
  if(navigator.onLine)await syncPendingLocked(user,token);const remaining=await localRecords('pending','get',row.key);if(remaining&&navigator.onLine)throw Error(remaining.status===409?'品种或账目再次变化，请关闭后重新核对；本机草稿已保留。':remaining.error||'同步尚未完成，本机草稿已保留。');
 })}finally{busy=false}});
 $('#modal').classList.add('fund-dialog');$('#modalForm .primary').textContent='确认当前品种参数并重试';state.recordCloseGuard=()=>!busy;return true;
}
