'use strict';

const scheduleStatusNames={due:'待执行',active:'进行中',paused:'已暂停',blocked:'需处理',completed:'已完成'};
function scheduleStatus(plan,date=today()){
 if(plan.paused)return 'paused';
 if(plan.blocked)return 'blocked';
 return plan.next?(plan.next<=date?'due':'active'):'completed';
}
function scheduleView(){return lifeView('schedules:'+(state.user?.id||''))}
function scheduleTransactionsPerRun(plan){return Number(plan.transactions_per_run)||1}
function scheduleBatchTotal(amount,count){
 const text=String(amount??'');if(text.length>32||!Number.isInteger(count)||count<1||count>9||!(/^-?\d+(?:\.\d{1,2})?$/).test(text))return '';
 const sign=text.startsWith('-')?-1n:1n,[whole,fraction='']=text.replace(/^-/,'').split('.'),value=(BigInt(whole)*100n+BigInt(fraction.padEnd(2,'0')))*sign*BigInt(count),magnitude=value<0n?-value:value;
 return (value<0n?'-':'')+(magnitude/100n)+'.'+String(magnitude%100n).padStart(2,'0');
}
function scheduleFundAmount(price,quantity,fee,kind){
 const scaled=(value,places)=>{const text=String(value??'0');if(!new RegExp('^\\d{1,12}(?:\\.\\d{1,'+places+'})?$').test(text))throw Error('请填写有效的净值、份额和手续费');const [whole,fraction='']=text.split('.');return BigInt(whole)*100000000n+BigInt(fraction.padEnd(8,'0'))};
 const p=scaled(price,8),q=scaled(quantity,8),f=scaled(fee||'0',2);if(p<=0n||q<=0n)throw Error('确认净值和份额须大于零');
 const raw=p*q+(kind==='fund_sell'?-f:f)*100000000n;if(raw<=0n)throw Error('扣除手续费后的金额须大于零');
 const cents=(raw+50000000000000n)/100000000000000n;if(cents>100000000000000n)throw Error('确认金额超出范围');
 return (cents/100n)+'.'+String(cents%100n).padStart(2,'0');
}
function scheduleHistoryPage(rows,view){view.offset=Math.min(Math.max(0,view.offset||0),Math.max(0,Math.ceil(rows.length/30)-1)*30);return rows.slice(view.offset,view.offset+30)}
function scheduleHistoryRows(rows,currency){
 return rows.map(row=>{
  let op={};try{op=JSON.parse(row.operation||'{}')||{}}catch{}
  let amount=op.amount??'';
  if(op.kind==='fund_buy'||op.kind==='fund_sell'){amount='';try{amount=scheduleFundAmount(op.price,op.quantity,op.fee||'0',op.kind)}catch{}}
  return {...row,item_index:row.item_index??0,transaction_count:row.transaction_count??1,kind:op.kind,amount,currency:currency||'',price:op.price??'',quantity:op.quantity??'',fee:op.fee||'0'};
 });
}
function scheduleFilteredRows(plans,view,date=today()){
 const term=String(view.search||'').normalize('NFKC').toLowerCase().trim();
 return plans.filter(plan=>(!view.status||view.status==='all'||scheduleStatus(plan,date)===view.status)&&(!view.kind||plan.template.kind===view.kind)&&(!term||[plan.name,scheduleSummary(plan),scheduleKindNames[plan.template.kind]||operationNames[plan.template.kind],plan.template.remark].join(' ').normalize('NFKC').toLowerCase().includes(term))).sort((a,b)=>{
  if(view.sort!=='name'){const x=a.next||'9999-12-31',y=b.next||'9999-12-31';if(x!==y)return x.localeCompare(y)}
  return String(a.name).localeCompare(String(b.name),'zh-CN',{numeric:true})||String(a.id).localeCompare(String(b.id));
 });
}
function schedulePageRows(rows,view){view.offset=Math.min(Math.max(0,view.offset||0),Math.max(0,Math.ceil(rows.length/20)-1)*20);return rows.slice(view.offset,view.offset+20)}
function scheduleExportRows(plans,view,date=today()){
 return scheduleFilteredRows(plans,view,date).map(p=>{
  const op=p.template,account=(state.refs.Account||[]).find(a=>a.AccountID===op.account_id),cash=(state.refs.Account||[]).find(a=>a.AccountID===op.to_account_id),fee=(state.refs.Account||[]).find(a=>a.AccountID===op.fee_account_id),category=(state.refs.Subject||[]).find(s=>s.SubjectID===op.category_id),fund=(state.refs.Fund||[]).find(f=>f.FundID===op.fund_id);
  return {final_adjustment:p.final_adjustment||'',amortization_rounding:p.amortization?amortizationRoundingNote(p):'',amortization_total:p.amortization?.principal||'',amortization_remainder:p.amortization?({first:'首期',last:'末期'})[p.amortization.remainder]:'',transactions_per_run:scheduleTransactionsPerRun(p),name:p.name,status:scheduleStatusNames[scheduleStatus(p,date)],kind:scheduleKindNames[op.kind]||operationNames[op.kind]||op.kind,account:account?.AccountName||'',currency:account?.Currency||'',cash:cash?.AccountName||'',category:category?.SubjectName||'',amount:op.amount??'',quantity:op.quantity??'',fund:fund?.FundName||'',fee:op.fee??'',fee_account:fee?.AccountName||'',discount:op.discount??'',included:op.include_in_reports===false?'否':'是',start:p.start,end:p.end||'',next:p.next||'',interval:p.interval,unit:({once:'一次性',day:'天',week:'周',month:'月',year:'年'})[p.unit],limit:p.limit||'不限',completed:p.completed,automatic:p.automatic?'自动记账':'手动确认',remind_days:p.remind_days??'',weekdays:(p.weekdays||[]).join('、'),month_days:(p.month_days||[]).join('、'),exclude_dates:(p.exclude_dates||[]).join('、'),tags:(op.tags||[]).map(id=>(state.refs.Tag||[]).find(t=>t.TagID===id)?.TagName||'未找到标签').join('、'),remark:op.remark||''};
 });
}
function scheduleClone(plan){
 const copy=JSON.parse(JSON.stringify(plan));
 for(const key of ['id','revision','next','blocked','request_id','index'])delete copy[key];
 copy.name=Array.from(copy.name||'计划').slice(0,76).join('')+'（副本）';copy.completed=0;copy.paused=true;
 return copy;
}
function scheduleTemplateFromDraft(draft){
 const result=JSON.parse(JSON.stringify(draft));
 for(const key of ['id','revision','request_id','managed_schedule','managed_deposit','managed_futures','_fund_mode'])delete result[key];
 if(result.kind==='fund_buy'||result.kind==='fund_sell'){
  if(draft._fund_mode==='quantity')delete result.amount;else delete result.quantity;
  delete result.price;
 }
 return result;
}
function scheduleDrafts(template){
 const drafts=new Map(),copy=value=>JSON.parse(JSON.stringify(value));
 return {get(kind){if(!drafts.has(kind)){const draft=kind===template.kind?copy(template):{kind,tags:[],remark:'',include_in_reports:true};if(kind==='fund_buy'||kind==='fund_sell')draft._fund_mode=draft.quantity?'quantity':'amount';drafts.set(kind,draft)}return drafts.get(kind)},set(kind,values){Object.assign(this.get(kind),values)}};
}
function scheduleDateList(text){return String(text||'').split(/[,，、\s]+/).filter(Boolean)}
function scheduleNumberList(text,max,label){
 const values=scheduleDateList(text);if(values.some(value=>!/^\d+$/.test(value)||Number(value)<1||Number(value)>max))throw Error(label+'须填写 1–'+max+' 的整数');
 const numbers=values.map(Number);if(new Set(numbers).size!==numbers.length)throw Error(label+'不能重复');return numbers;
}
function scheduleSavePayload(values,draft,plan,request){
 const locked=(plan.completed||0)>0,unit=locked?plan.unit:values.unit,once=unit==='once',limit=once?1:Number(values.limit),interval=once?1:Number(values.interval),template=scheduleTemplateFromDraft(draft),weekdays=(values.weekdays||[]).map(Number),name=String(values.name||'').trim();
 if(!name||Array.from(name).length>80)throw Error('计划名称须为 1–80 个字');
 if(!Number.isInteger(interval)||interval<1||interval>366||!Number.isInteger(limit)||limit<0||limit>10000)throw Error('请核对执行间隔和总次数');
 if(!once&&(!weekdays.length||new Set(weekdays).size!==weekdays.length||weekdays.some(n=>!Number.isInteger(n)||n<1||n>7)))throw Error('请至少选择一个允许执行的星期，且不能重复');

 if(once&&values.rules_supported===false)throw Error('当前服务暂不支持一次性计划');
 const include=values.assets_supported!==false&&!!values.include_in_assets&&['income','expense'].includes(template.kind);
 if(include&&!limit&&!values.end&&!once)throw Error('计入计划收支时，请设置总次数或截止日期');
 const exclude=once?[]:scheduleDateList(values.exclude_dates);if(exclude.some(date=>!/^\d{4}-\d{2}-\d{2}$/.test(date)))throw Error('跳过日期请使用 YYYY-MM-DD，可用逗号或换行分隔');
 if(!/^\d{4}-\d{2}-\d{2}$/.test(values.start)||!once&&values.end&&(!/^\d{4}-\d{2}-\d{2}$/.test(values.end)||values.end<values.start))throw Error('请核对首次日期和截止日期');
 if(limit&&limit<(plan.completed||0))throw Error('总次数不能少于已执行次数');

 const payload={name,start:locked?plan.start:values.start,end:once?'':values.end||'',unit:locked?plan.unit:values.unit,interval:once?1:locked?plan.interval:interval,limit:once?1:limit,automatic:values.automatic==='true',paused:values.paused==='true',weekdays:once?[]:locked?[...(plan.weekdays||[])]:weekdays.length===7?[]:weekdays,month_days:locked?[...(plan.month_days||[])]:values.unit==='month'?scheduleNumberList(values.month_days,31,'每月执行日'):[],exclude_dates:once?[]:exclude,include_in_assets:include,latest_price:template.kind==='fund_buy'||template.kind==='fund_sell'||!Object.hasOwn(scheduleKindNames,template.kind)&&!!plan.latest_price,template,revision:plan.revision||0,request_id:request};
 if(values.remainder_supported){const adjustment=String(values.final_adjustment||'0');if(!/^-?\d{1,12}(?:\.\d{1,2})?$/.test(adjustment))throw Error('末期金额调整须精确到分');if(Number(adjustment)!==0&&(!['income','expense'].includes(template.kind)||limit<1))throw Error('末期金额调整需要日常收支及明确总次数');payload.final_adjustment=adjustment}else if(Number(plan.final_adjustment||0)!==0)throw Error('当前服务不支持末期金额调整，请更新服务后核对');
 if(values.rules_supported!==false){const remind=Number(values.remind_days??plan.remind_days??0);if(!Number.isInteger(remind)||remind<0||remind>7)throw Error('请选择当天或提前1至7天提醒');payload.remind_days=remind}
 if(values.assets_supported===false)delete payload.include_in_assets;
 if(values.batches_supported){const count=locked?scheduleTransactionsPerRun(plan):Number(values.transactions_per_run??plan.transactions_per_run??1);if(!Number.isInteger(count)||count<1||count>9)throw Error('每次生成笔数须为1至9');payload.transactions_per_run=count}
 else if(scheduleTransactionsPerRun(plan)>1)throw Error('当前服务端不支持多笔计划，请更新服务端后核对');
 return payload;
}
function scheduleSaveSubmission(save,refresh){
 let pending=null,committed=null;
 return {get pending(){return pending},get committed(){return committed},async submit(payload){
  if(!committed){pending||=JSON.parse(JSON.stringify(payload));try{const result=await save(pending);if(!result?.id)throw Error('计划保存结果缺少标识，请重试读取保存结果');committed=result}catch(error){if(error.status&&error.status<500)pending=null;throw error}}
  return refresh(committed);
 }};
}
function scheduleOpeningContext(){
 const context=bookReadContext(),form=$('#modalForm'),open=$('#modal').open,revision=state.renderRevision||0,serial=state.scheduleOpening=(state.scheduleOpening||0)+1;
 return {...context,current:()=>context.current()&&serial===state.scheduleOpening&&form===$('#modalForm')&&open===$('#modal').open&&revision===(state.renderRevision||0)};
}

function schedulePreviewReader(read,current,signature){
 let serial=0,snapshot=null,data=null,stamp='',pending=false,stale=false;
 return {get data(){return data},get pending(){return pending},get stale(){return stale},assertCurrent(required=false){
  if(pending)throw Error('执行预览正在读取，请等待完成后再保存');
  if(required&&!data)throw Error('请先预览，核对末期调整后的金额再保存');
  if(stale||data&&signature()!==stamp)throw Error('计划内容已变化，请重新预览后再保存');
 },invalidate(){++serial;pending=false;stale=!!data},async load(plan,options={}){
  const paging=Object.hasOwn(options,'offset')||!!options.export;
  if(paging&&(!data||stale||signature()!==stamp))throw Error('计划内容已变化，请重新预览');
  const version=++serial,expected=signature(),body=JSON.parse(JSON.stringify({plan:paging?snapshot:plan,limit:30,offset:options.offset||0,export:!!options.export,...paging?{etag:data.etag}:{}}));pending=true;
  try{
   const result=await read(body);
   if(!current()||version!==serial)return null;
   if(signature()!==expected){stale=!!data;return null}
   if(!Array.isArray(result.rows)||!Number.isInteger(result.total)||result.total<result.rows.length||!result.etag)throw Error('预览结果不完整，请重新读取');
   if(options.export&&result.rows.length!==result.total)throw Error('预览导出条数不完整，请重新读取');
   if(!options.export){data=result;snapshot=body.plan;stamp=expected;stale=false}
   return result;
  }catch(error){if(version===serial&&error.status===409)stale=true;throw error}
  finally{if(version===serial)pending=false}
 }};
}
