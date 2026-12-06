'use strict';

function plannedAssetCents(value){return typeof value==='string'&&/^-?\d+\.\d{2}$/.test(value)?BigInt(value.replace('.','')):null}
function buildPlannedAssets(data,view={}){
 const search=String(view.search||'').normalize('NFKC').toLowerCase().trim();
 const rows=(data.planned||[]).filter(row=>(!view.type||String(row.type_id)===view.type)&&(!view.side||view.side==='all'||(row.direction==='income'?'assets':'liabilities')===view.side)&&(!search||[row.name,row.account_name,row.currency].join(' ').normalize('NFKC').toLowerCase().includes(search)));
 rows.sort((a,b)=>{let order;if(view.sort==='report_amount'){const x=plannedAssetCents(a.amount_local),y=plannedAssetCents(b.amount_local);if(x==null||y==null)return x==null?(y==null?String(a.id).localeCompare(String(b.id)):1):-1;order=x===y?0:x<y?-1:1}else{const key=view.sort==='currency'?'currency':view.sort==='type_name'?'account_name':'name';order=String(a[key]).localeCompare(String(b[key]),'zh-CN',{numeric:true})}return(view.desc?-order:order)||String(a.id).localeCompare(String(b.id))});
 let income=0n,expense=0n,installments=0n,missing=0,installmentMissing=0;
 for(const row of rows.filter(r=>r.included)){
  const amount=plannedAssetCents(row.amount_local);
  if(row.in_actual_debt){if(amount==null)installmentMissing++;else installments+=amount;continue}
  if(amount==null)missing++;else if(row.direction==='income')income+=amount;else expense+=amount;
 }
 return {rows,included:rows.filter(r=>r.included),excluded:rows.filter(r=>!r.included),income:missing?null:balanceSheetDecimal(income),expense:missing?null:balanceSheetDecimal(expense),net:missing?null:balanceSheetDecimal(income-expense),installments:installmentMissing?null:balanceSheetDecimal(installments),missing:missing+installmentMissing};
}
function plannedAssetRowsHTML(rows,currency){
 return rows.map(row=>'<article class="planned-asset-row"><div><b>'+esc(row.name)+'</b><small>'+esc(row.account_name||'账户待核对')+' · '+esc(row.currency||'币种待核对')+' · '+(row.direction==='income'?'计划收入':row.in_actual_debt?'分期安排':'计划支出')+'</small><small>剩余 '+esc(row.remaining)+' 次'+(Number(row.transactions_per_run)>1?' · 每次 '+esc(row.transactions_per_run)+' 笔':'')+(row.next?' · 下次 '+esc(row.next):'')+'</small>'+(row.note?'<small class="planned-asset-note">'+esc(row.note)+'</small>':'')+'</div><div><strong>'+(row.amount_local==null&&!row.included?'不累计':balanceSheetMoney(row.amount_local,currency))+'</strong><small>原币 '+(row.amount==null?(row.included?'待核对':'不累计'):esc(row.amount))+'</small><button type="button" data-planned-detail="'+esc(row.id)+'" data-planned-source="'+esc(row.source)+'">查看计划</button></div></article>').join('')||'<p class="empty">当前筛选没有'+(rows.length?'匹配的':'')+'计划。</p>';
}
function renderPlannedAssets(data,view){
 if(!Array.isArray(data.planned))return '<p class="note">当前服务端尚未返回计划快照，请更新服务端后重试。</p>';
 const result=buildPlannedAssets(data,view),excluded=!!view.planExcluded,rows=excluded?result.excluded:result.included;
 view.planOffset=Math.min(view.planOffset||0,Math.max(0,Math.ceil(rows.length/20)-1)*20);
 return '<section class="planned-assets"><div class="planned-assets-heading"><div><h3>当前剩余计划</h3><p>使用本次读取时的计划状态，含到期未记项目；历史日期不还原当时的计划版本。</p></div><button type="button" id="plannedAssetsExport">导出计划快照</button></div><div class="report-detail-summary">'+[['计划收入',result.income],['计划支出',result.expense],['计划净额',result.net]].map(([label,value])=>'<div><small>'+label+' · '+esc(data.currency)+'</small><b>'+balanceSheetMoney(value)+'</b></div>').join('')+'</div><p class="file-info">计划收支单独列示，未改动上方实际资产、负债和净资产。分期安排 '+balanceSheetMoney(result.installments,data.currency)+' 单独核对，避免与信用卡实际负债重复相加。</p>'+(result.missing?'<p class="note">'+result.missing+' 项金额或汇率待核对，相关合计保留未知。</p>':'')+'<div class="planned-assets-tabs"><button type="button" data-planned-tab="included" aria-pressed="'+!excluded+'">计入 '+result.included.length+' 项</button><button type="button" data-planned-tab="excluded" aria-pressed="'+excluded+'">未计入 '+result.excluded.length+' 项</button></div><div class="planned-asset-list">'+plannedAssetRowsHTML(rows.slice(view.planOffset,view.planOffset+20),data.currency)+'</div><div class="pager"><span>'+(rows.length?view.planOffset+1:0)+'–'+Math.min(view.planOffset+20,rows.length)+' / '+rows.length+'</span><button type="button" data-planned-page="-20" '+(!view.planOffset?'disabled data-end="1"':'')+'>上一页</button><button type="button" data-planned-page="20" '+(view.planOffset+20>=rows.length?'disabled data-end="1"':'')+'>下一页</button></div></section>';
}
function plannedAssetExportRows(data,view){
 return buildPlannedAssets(data,view).rows.map(row=>({date:data.date,basis:'本次读取时的剩余计划',name:row.name,source:row.source==='schedule'?'周期计划':'原计划',account:row.account_name,currency:row.currency,direction:row.direction==='income'?'计划收入':row.in_actual_debt?'分期安排':'计划支出',remaining:row.remaining,transactions_per_run:row.transactions_per_run||1,next:row.next,amount:row.amount,local_currency:data.currency,local_amount:row.amount_local,included:row.included?'计入':'未计入',note:row.note||''}));
}
function showPlannedAssetDetail(row,currency,onBack){
 dialog(row.name,'<div class="planned-asset-detail"><dl>'+[['账户',row.account_name||'待核对'],['计划类型',row.direction==='income'?'计划收入':row.in_actual_debt?'分期安排':'计划支出'],['剩余期数',row.remaining],['每次生成笔数',row.transactions_per_run||1],['下次日期',row.next||'—'],['原币剩余金额',row.amount==null?(row.included?'待核对':'不累计'):row.currency+' '+row.amount],['折算金额',row.amount_local==null?(row.included?'待核对':'不累计'):currency+' '+row.amount_local],['统计状态',row.included?'计入':'未计入'],['说明',row.note||'按剩余期数统计']].map(([label,value])=>'<div><dt>'+esc(label)+'</dt><dd>'+esc(value)+'</dd></div>').join('')+'</dl></div>',async()=>{});
 $('#modal').classList.add('life-dialog','compact-dialog');lifeCloseOnly();const buttons=$('#modalForm .modal-buttons');
 buttons.insertAdjacentHTML('afterbegin','<button type="button" id="plannedAssetBack">返回资产负债表</button>'+(row.source==='schedule'?'<button type="button" id="plannedAssetOpen">打开周期计划</button>':''));
 $('#plannedAssetBack').onclick=()=>onBack().catch(notice);
 if(row.source==='schedule')$('#plannedAssetOpen').onclick=()=>showScheduleDetail(row.plan_id).catch(notice);
}
