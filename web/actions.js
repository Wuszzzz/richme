'use strict';
function catalogActionButton(table,row,index){
 if(!writable())return '';
 if(table==='WishDetail'&&!row.TransID)return `<button class="small primary" data-run-catalog="${index}" data-action="wish">实现并记账</button>`;
 if(table==='Subscribe')return `<button class="small primary" data-run-catalog="${index}" data-action="renew">续费记账</button>`;
 if(table==='Batch')return `<button class="small primary" data-run-catalog="${index}" data-action="batch">执行模板</button>`;
 return '';
}
function executeCatalogAction(kind,row){
 const key=kind==='wish'?row.WishDetailID:kind==='renew'?row.SubscribeID:row.BatchID,request=crypto.randomUUID();
 const title=({wish:'实现心愿并记账',renew:'订阅续费',batch:'执行批量模板'})[kind];let html=input('date','记账日期',today(),'type="date" required');
 if(kind==='wish')html+=select('account_id','记账账户',accountOptions());
 html+='<p class="note">'+({wish:'将按此心愿的金额和分类记账，并关联到账目。',renew:'将按订阅金额扣款，并按续订周期延长到期日。',batch:'模板内所有明细将一并记账，其中一项无效时全部回滚。'})[kind]+'</p>';
 dialog(title,html,async form=>{const result=await api(native()+'/actions/'+kind+'/'+key,'POST',{date:form.get('date'),account_id:form.get('account_id')||'',request_id:request,revision:row._revision||0});notice('已记入 '+result.transaction_ids.length+' 笔交易。')});
}
async function renderAAEvents(){
 const events=await getRows('AAEvent');$('#page').innerHTML='<div class="toolbar"><h2>AA 活动</h2><span class="spacer"></span><button id="aaRaw">管理活动与人员</button></div><div class="quick-links">'+events.map(e=>`<button data-aa-event="${esc(e.AAEventID)}">${esc(e.AAEventName)}</button>`).join('')+'</div><div id="aaOverview"></div>';
 $('#aaRaw').onclick=()=>modernNavigate('aaData','AAEvent');document.querySelectorAll('[data-aa-event]').forEach(b=>b.onclick=()=>loadAAOverview(b.dataset.aaEvent));if(events.length)await loadAAOverview(events[0].AAEventID);else $('#aaOverview').innerHTML='<div class="empty">创建一次 AA 活动，再通过记一笔录入垫付和收款。</div>';
}
async function loadAAOverview(id){
 const data=await api(native()+'/aa/'+id);$('#aaOverview').innerHTML=`<section class="card"><h2>${esc(data.event.AAEventName)}</h2><p class="module-subtitle">活动总额 ${money(data.total)} · ${esc(data.rounding)}</p><div class="table-wrap"><table><thead><tr><th>参与人</th><th>应分摊</th><th>已垫付</th><th>已结算</th><th>还应支付／收回</th></tr></thead><tbody>${data.people.map(p=>`<tr><td>${esc(p.name||'未命名')}</td><td>${money(p.share)}</td><td>${money(p.paid)}</td><td>${money(p.settled)}</td><td>${p.due>0?'应支付 '+money(p.due):p.due<0?'应收回 '+money(-p.due):'已结清'}</td></tr>`).join('')}</tbody></table></div><p class="note">收款操作以活动默认垫付人为收款人、所选付款人为归还人。实际资金请通过“记一笔 → AA 收款”录入。</p></section>`;
}
