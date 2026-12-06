'use strict';

const ledgerSortFields=[['date','日期'],['time','时间'],['type','交易类型'],['in','现金流入'],['out','现金流出'],['cash','现金净变动'],['remark','备注'],['status','对账状态']];
function accountLedgerView(id=state.accountID){
 state.accountLedgerViews||={};const key=JSON.stringify([state.user?.id||'',state.book?.id||'',id]);
 return state.accountLedgerViews[key]||={search:'',start:'',end:'',status:'',type:'',category:'',tag:'',cash_flow:'',sort:'',scope:'',offset:0,object:'',etag:'',queryKey:''};
}
function restoreAccountLedgerView(id){
 const v=accountLedgerView(id);Object.assign(state,{accountOffset:v.offset,accountSearch:v.search,accountStart:v.start,accountEnd:v.end,accountObjectFilter:v.object});
}
function captureAccountLedgerView(id){
 const v=accountLedgerView(id);Object.assign(v,{offset:state.accountOffset||0,search:state.accountSearch||'',start:state.accountStart||'',end:state.accountEnd||'',object:state.accountObjectFilter||''});return v;
}
function ledgerQueryAvailable(){return !!state.workflowFeatures?.account_ledger_query}
function ledgerQueryExtraParams(q,view){
 if(view.status!=='')q.set('status',view.status);
 if(ledgerQueryAvailable())for(const key of ['type','category','tag','cash_flow','sort'])if(view[key])q.set(key,view[key]);
 if(state.workflowFeatures?.transaction_report_scope&&view.scope)q.set('scope',view.scope);
 return q;
}
function ledgerQueryKey(q){return [...q].filter(([k])=>!['limit','offset','etag'].includes(k)).sort(([a],[b])=>a.localeCompare(b)).map(pair=>JSON.stringify(pair)).join('|')}
function ledgerQueryVersion(q,view,exporting=false,available=ledgerQueryAvailable()){
 const key=ledgerQueryKey(q);if(view.queryKey!==key){view.queryKey=key;view.etag=''}
 q.delete('etag');if(available&&view.etag&&(exporting||Number(q.get('offset'))>0))q.set('etag',view.etag);return q;
}
function ledgerQueryAccept(view,q,result){if(view.queryKey!==ledgerQueryKey(q))return false;view.etag=result.etag||'';return true}
function ledgerQueryExportRows(result){
 if(!Array.isArray(result?.rows)||!Number.isSafeInteger(result.total)||result.total<0||result.rows.length!==result.total||new Set(result.rows.map(r=>r.TransID)).size!==result.rows.length)throw Error('未能读取完整交易，请联网刷新流水后重新导出');
 return result.rows;
}
function ledgerScopeControls(view){
 if(!state.workflowFeatures?.transaction_report_scope)return '';
 return '<div class="ledger-scope-controls" role="group" aria-label="收支范围">'+[['','全部'],['inout','仅收支'],['income','仅收入'],['expense','仅支出']].map(([id,label])=>'<button type="button" data-ledger-scope="'+id+'" aria-pressed="'+((view.scope||'')===id)+'">'+label+'</button>').join('')+'</div>';
}
function ledgerSortControls(view,fields){
 const names=new Map(fields),summary=String(view.sort||'').split(',').filter(Boolean).map(rule=>{const [field,direction]=rule.split(':');return (names.get(field)||field)+(direction==='asc'?' ↑':' ↓')}).join('、');
 return '<div class="ledger-sort-summary"><button type="button" data-ledger-sort>多列排序</button><span>'+esc(summary||'日期、时间从新到旧')+'</span>'+(view.sort?'<button type="button" data-ledger-sort-clear>清除排序</button>':'')+'</div>';
}
function ledgerQueryControls(view,statuses,{fund=false}={}){
 const advanced=ledgerQueryAvailable(),active=['type','category','tag','cash_flow'].some(k=>view[k]);
 const sorts=fund?[...ledgerSortFields,['fund','基金名称'],['quantity','份额'],['price','成交净值'],['fee','手续费']]:ledgerSortFields;
 return '<div class="ledger-query-controls">'+ledgerScopeControls(view)+(!fund?'<label class="ledger-status-filter"><span>对账状态</span><select name="status" aria-label="流水对账筛选">'+opt('','不限',view.status==='')+statuses.map(s=>opt(s.id,s.name,String(s.id)===view.status)).join('')+'</select></label>':'')+
 (advanced?'<details class="ledger-advanced-filters" '+(active?'open':'')+'><summary>更多筛选'+(active?' · 已启用':'')+'</summary><div class="ledger-filter-grid">'+select('type','交易类型',opt('','全部类型')+(state.transactionTypes||[]).map(t=>opt(t.id,t.name,String(t.id)===view.type)).join(''))+select('category','收支分类（含子类）',opt('','全部分类')+(state.refs.Subject||[]).filter(s=>[1,2].includes(s.SubjectType)).map(s=>opt(s.SubjectID,s.SubjectName,s.SubjectID===view.category)).join(''))+select('tag','标签',opt('','全部标签')+(state.refs.Tag||[]).filter(t=>!t.isDeleted).map(t=>opt(t.TagID,t.TagName,t.TagID===view.tag)).join(''))+select('cash_flow','本账户现金变动',opt('','不限',!view.cash_flow)+opt('in','现金流入',view.cash_flow==='in')+opt('out','现金流出',view.cash_flow==='out')+opt('zero','无现金变动',view.cash_flow==='zero'))+'</div><p>按整笔交易筛选；现金流入、流出包含转账等业务，收支统计请查看报表。</p></details>':'')+
 (advanced?ledgerSortControls(view,sorts):'')+'</div><div id="accountLedgerQueryNotice" class="ledger-query-notice" role="status" hidden></div>';
}
function ledgerQueryFilterValues(form,view){
 const next={...view};next.status=String(form.get('status')||'');
 if(ledgerQueryAvailable())for(const k of ['type','category','tag','cash_flow'])next[k]=String(form.get(k)||'');
 return next;
}
function bindLedgerQueryControls(form,view,refresh,{fund=false}={}){
 const current=bookReadContext(),owner=$('#page');
 form.querySelectorAll('[data-ledger-scope]').forEach(button=>button.onclick=()=>{if(!current.current()||!form.isConnected)return;view.scope=button.dataset.ledgerScope;view.offset=0;view.etag='';if(!fund)state.accountOffset=0;Promise.resolve(refresh()).catch(notice)});
 form.querySelector('[data-ledger-sort]')?.addEventListener('click',()=>editLedgerSort(view,async()=>{view.offset=0;if(!fund)state.accountOffset=0;view.etag='';await refresh()},{fund,current:()=>current.current()&&owner===$('#page')&&form.isConnected}));
 form.querySelector('[data-ledger-sort-clear]')?.addEventListener('click',()=>{view.sort='';view.offset=0;view.etag='';if(!fund)state.accountOffset=0;Promise.resolve(refresh()).catch(notice)});
}
function editLedgerSort(view,refresh,{fund=false,fields:customFields,current=()=>true}={}){
 const fields=customFields||(fund?[...ledgerSortFields,['fund','基金名称'],['quantity','份额'],['price','成交净值'],['fee','手续费']]:ledgerSortFields);
 const rules=view.sort?view.sort.split(',').map(s=>s.split(':')):[['date','desc']];
 dialog('多列排序','<p class="file-info">按从上到下的优先级排序，最多5项。日期按天排序，时间可以单独添加。</p><div id="ledgerSortRules" class="ledger-sort-rules"></div><button type="button" id="ledgerSortAdd">＋ 添加排序字段</button>',async()=>{
  if(!current())throw Error('查询页面已切换，请重新打开排序');
  if(new Set(rules.map(r=>r[0])).size!==rules.length)throw Error('同一字段只能使用一次');
  view.sort=rules.map(r=>r.join(':')).join(',');await refresh();
 });const form=$('#modalForm');
 function draw(){
  form.querySelector('#ledgerSortRules').innerHTML=rules.map(([field,direction],index)=>'<div class="ledger-sort-rule"><span class="ledger-sort-priority">'+(index+1)+'</span><label>字段<select data-sort-field="'+index+'" aria-label="第'+(index+1)+'排序字段">'+fields.map(([key,label])=>opt(key,label,field===key)).join('')+'</select></label><label>顺序<select data-sort-direction="'+index+'" aria-label="第'+(index+1)+'排序顺序">'+opt('asc','升序 ↑',direction==='asc')+opt('desc','降序 ↓',direction==='desc')+'</select></label><div class="ledger-sort-actions"><button type="button" data-sort-up="'+index+'" aria-label="上移第'+(index+1)+'排序" '+(!index?'disabled':'')+'>↑</button><button type="button" data-sort-remove="'+index+'" aria-label="删除第'+(index+1)+'排序">✕</button></div></div>').join('');
  form.querySelectorAll('[data-sort-field]').forEach(el=>el.onchange=()=>{rules[Number(el.dataset.sortField)][0]=el.value});
  form.querySelectorAll('[data-sort-direction]').forEach(el=>el.onchange=()=>{rules[Number(el.dataset.sortDirection)][1]=el.value});
  form.querySelectorAll('[data-sort-up]').forEach(el=>el.onclick=()=>{const i=Number(el.dataset.sortUp);[rules[i-1],rules[i]]=[rules[i],rules[i-1]];draw()});
  form.querySelectorAll('[data-sort-remove]').forEach(el=>el.onclick=()=>{rules.splice(Number(el.dataset.sortRemove),1);draw()});
  form.querySelector('#ledgerSortAdd').disabled=rules.length>=5;enhanceDialogSelects(form);
 }
 form.querySelector('#ledgerSortAdd').onclick=()=>{const field=fields.find(([id])=>!rules.some(r=>r[0]===id));if(field&&rules.length<5){rules.push([field[0],'asc']);draw()}};draw();
}
function ledgerQueryFailed(error,view,refresh,current=()=>true,{noticeID='accountLedgerQueryNotice',reset}={}){
 if(!current())return;
 if(error.status!==409){notice(error);return}
 const node=$('#'+noticeID);if(!node){notice('账目已发生变化，请重新打开流水或刷新查询后继续');return}
 node.hidden=false;node.innerHTML='<span>账目已发生变化，当前列表可能过期。请刷新查询后继续翻页或导出。</span><button type="button">刷新查询</button>';
 node.querySelector('button').onclick=()=>{view.etag='';view.offset=0;if(reset)reset();else state.accountOffset=0;Promise.resolve(refresh()).catch(notice)};
}
async function ledgerDetailFromList(id,refresh,current,returnLabel='返回流水'){
 if(!current())return;
 await loadTransaction(id,{returnLabel,returnTo:async()=>{$('#modal').close();if(current())await refresh()}});
}
