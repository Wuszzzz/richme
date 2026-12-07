'use strict';

function xiaobeiUnits(value){const s=String(value??'').trim();if(!/^-?\d{1,12}(\.\d{1,8})?$/.test(s))return null;const negative=s.startsWith('-'),[whole,fraction='']=s.replace(/^-/,'').split('.');return (BigInt(whole)*100000000n+BigInt(fraction.padEnd(8,'0')))*(negative?-1n:1n)}
function xiaobeiMoney(units){if(units==null)return '';const negative=units<0n,absolute=negative?-units:units,cents=(absolute+500000n)/1000000n;return (negative&&cents?'-':'')+(cents/100n)+'.'+String(cents%100n).padStart(2,'0')}
function xiaobeiDefaultCost(row,mode='minus-profit'){if(mode==='minus-profit'&&row.source_cost!=null&&xiaobeiUnits(row.source_cost)!=null)return xiaobeiMoney(xiaobeiUnits(row.source_cost));const amount=xiaobeiUnits(row.amount),earnings=xiaobeiUnits(row.earnings);return xiaobeiMoney(mode==='amount'?amount:amount==null||earnings==null?null:amount-earnings)}

function confirmXiaobeiDisconnect(){return new Promise(resolve=>{const previous=document.activeElement,box=document.createElement('dialog');box.className='transaction-delete-confirm';box.setAttribute('aria-label','断开小倍连接');box.innerHTML='<form><h2>断开小倍连接？</h2><p>只移除当前账户保存的小倍授权并清除当前核对草稿，已导入的持仓和交易保留。下次读取需要重新登录。</p><div class="transaction-delete-actions"><button type="button">保持连接</button><button type="submit" class="danger">断开连接</button></div></form>';let done=false;const finish=value=>{if(done)return;done=true;box.close();box.remove();if(previous?.isConnected)previous.focus();resolve(value)};box.addEventListener('cancel',event=>{event.preventDefault();finish(false)});box.addEventListener('close',()=>finish(false));box.querySelector('button[type=button]').onclick=()=>finish(false);box.querySelector('form').onsubmit=event=>{event.preventDefault();finish(true)};document.body.append(box);box.showModal();box.querySelector('button').focus()})}

class XiaoBeiImportSession {
 constructor(context,account){
  this.persistent=!!state.workflowFeatures?.xiaobei_connections;this.remember=this.persistent;this.connection=null;this.context=context;this.account=account;this.token=state.token;this.user=state.user?.id;this.credentials=null;this.snapshot=null;this.source='';this.rows=[];this.selected=new Set();this.date=today();this.mode='skip';this.basis='minus-profit';this.acknowledged=false;this.prices=true;this.preview=null;this.approved='';this.attempt=null;this.committed=false;this.destroyed=false;
  this.storageKey='richme-xiaobei-confirm:'+JSON.stringify([this.user,context.root,account.AccountID]);
  try{const saved=JSON.parse(sessionStorage.getItem(this.storageKey)||'null');if(saved?.request_id&&typeof saved.request_id==='string'&&saved.request_id.length<=100&&typeof saved.preview_etag==='string'&&saved.preview_etag.length===64&&Array.isArray(saved.rows)&&saved.rows.length>0&&saved.rows.length<=1000&&!('token'in saved)&&!('credentials'in saved))this.attempt=saved}catch{}
 }
 current(){return !this.destroyed&&this.context.current()&&state.token===this.token&&state.user?.id===this.user}
 async post(action,body){
  if(!this.current())throw Error('账号或账本已切换，请重新打开导入');
  const response=await fetch('/api'+this.context.root+'/accounts/'+encodeURIComponent(this.account.AccountID)+'/xiaobei/'+action,{method:'POST',headers:{Authorization:'Bearer '+this.token,'Content-Type':'application/json'},body:JSON.stringify(body),cache:'no-store'});
  const result=await response.json().catch(()=>({}));if(!response.ok){
   if(action==='snapshot'&&(result.error_code==='xiaobei_login_expired'||result.error==='小贝登录已失效，请重新登录')){this.credentials=null;this.connection=result.connection||{...this.connection,connected:false,state:'expired'};this.snapshot=null;this.rows=[];this.selected.clear();this.invalidate()}
   const connectionConflict=response.status===409&&this.persistent&&['bind','snapshot','disconnect','login'].includes(action);
   if(connectionConflict){try{const latest=await this.post('connection',{});this.connection=latest.connection||null}catch{this.connection=null}this.credentials=null;this.snapshot=null;this.rows=[];this.selected.clear();this.source=this.connection?.source_account_id||'';this.mode=this.source?'adjust':'skip';this.invalidate()}
   throw Object.assign(Error(connectionConflict?'小倍连接已在其他页面变更，旧核对内容已失效，请重新读取。':response.status===404?'当前服务端还未提供小贝导入，请更新RICHME服务端后使用。':result.error||'小贝导入请求失败'),{status:response.status,connectionConflict});
  }
  if(!this.current())throw Error('账号或账本已切换，本次结果已忽略');return result;
 }
 async initialize(){if(!this.persistent||this.attempt)return null;const value=await this.post('connection',{});this.connection=value.connection||null;if(this.connection?.connected){this.mode=this.connection.source_account_id?'adjust':'skip';return this.load()}return null}
 async disconnect(){if(!this.connection?.id)return;const value=await this.post('disconnect',{connection_id:this.connection.id,connection_revision:this.connection.revision});this.connection=value.connection||null;this.credentials=null;this.snapshot=null;this.rows=[];this.source='';this.selected.clear();this.mode='skip';this.invalidate()}
 async bind(){if(!this.connection?.connected)return;const source=this.snapshot?.accounts.find(a=>a.id===this.source);if(!source)throw Error('请选择小倍来源账户');if(this.connection.source_account_id===source.id&&this.connection.source_account_name===source.name)return;const value=await this.post('bind',{connection_id:this.connection.id,connection_revision:this.connection.revision,source_account_id:source.id,source_account_name:source.name});this.connection=value.connection}
 async sendSMS(phone){return this.post('send-sms',{phone})}
 async login(phone,code){const persistent=this.persistent&&this.remember,body={phone,code};if(persistent)Object.assign(body,{remember:true,connection_id:this.connection?.id||'',connection_revision:this.connection?.revision||0});const value=await this.post('login',body);if(persistent){if(!value.connection?.connected||!value.connection.id)throw Error('小倍连接未保存，请重试');this.connection=value.connection;this.credentials=null;this.source=this.connection.source_account_id||'';this.mode=this.source?'adjust':'skip'}else{if(typeof value.token!=='string'||!value.token||typeof value.union_id!=='string'||!value.union_id)throw Error('小贝登录信息不完整');this.credentials={token:value.token,union_id:value.union_id}}return this.load()}
 async load(){if(this.attempt)throw Error('请先核对上次导入结果');const saved=this.connection?.connected;if(!saved&&!this.credentials)throw Error('请先登录小贝');const body=saved?{connection_id:this.connection.id,connection_revision:this.connection.revision}:this.credentials,value=await this.post('snapshot',body);if(!Array.isArray(value.accounts)||!Array.isArray(value.holdings)||value.holdings.length>1000)throw Error('小贝返回的持仓不完整');this.snapshot=value;if(value.connection)this.connection=value.connection;const desired=this.source||this.connection?.source_account_id,first=desired?value.accounts.find(a=>a.id===desired):value.accounts.find(a=>value.holdings.some(h=>h.account_id===a.id))||value.accounts[0];this.missingSource=!!desired&&!first;this.choose(first?.id||'');return value}
 choose(id){this.source=id;this.rows=(this.snapshot?.holdings||[]).filter(row=>row.account_id===id).map((row,index)=>({...row,index,cost:xiaobeiDefaultCost(row,this.basis),manualCost:false,manualQuantity:false}));this.selected=new Set(this.rows.map(row=>row.index));this.acknowledged=false;this.invalidate()}
 invalidate(){this.preview=null;this.approved=''}
 payload(){return {...(this.connection?.connected?{connection_id:this.connection.id}:{}),source_account_id:this.source,source_account_name:this.snapshot?.accounts.find(a=>a.id===this.source)?.name||'',date:this.date,existing_mode:this.mode,acknowledge_estimated:this.acknowledged,import_prices:this.prices,rows:this.rows.filter(row=>this.selected.has(row.index)).map(row=>({code:String(row.code),name:String(row.name),quantity:String(row.quantity||''),cost:String(row.cost||''),estimated:!!row.estimated&&!row.manualQuantity,nav:String(row.nav||''),nav_date:String(row.nav_date||'')}))}}
 async review(){if(this.attempt)throw Error('请先核对上次导入结果');await this.bind();const body=this.payload(),fingerprint=JSON.stringify(body),value=await this.post('preview',body);if(fingerprint!==JSON.stringify(this.payload()))throw Error('持仓选择已变化，请重新核对');if(typeof value.etag!=='string'||!Array.isArray(value.rows)||value.rows.length!==body.rows.length)throw Error('持仓核对结果不完整');this.preview=value;this.approved=value.valid?fingerprint:'';return value}
 async save(){
  if(this.committed)return this.result;
  if(!this.attempt){const body=this.payload();if(!this.approved||this.approved!==JSON.stringify(body)||!this.preview?.valid||!(this.preview.imported||this.preview.skipped))throw Error('请先核对当前持仓选择');const attempted={...body,preview_etag:this.preview.etag,request_id:crypto.randomUUID()};try{sessionStorage.setItem(this.storageKey,JSON.stringify(attempted))}catch{throw Error('请检查设备存储，暂未发起导入')};this.attempt=attempted}
  try{const value=await this.post('import',this.attempt);if(!value.applied)throw Error('尚未确认导入结果，请重试核对原请求');this.committed=true;this.result=value;this.attempt=null;try{sessionStorage.removeItem(this.storageKey)}catch{}return value}
  catch(error){if([400,409,422].includes(error.status)){this.attempt=null;this.invalidate();try{sessionStorage.removeItem(this.storageKey)}catch{}}throw error}
 }
 destroy(){this.destroyed=true;this.credentials=null;this.connection=null;this.snapshot=null;this.rows=[];this.selected.clear()}
}

function xiaobeiRowNeedsReview(row,change){
 const quantity=xiaobeiUnits(row.quantity),cost=xiaobeiUnits(row.cost);
 return !!(row.warning||row.estimated&&!row.manualQuantity||change?.error||quantity==null||quantity<=0n||cost==null||cost%1000000n!==0n);
}
function xiaobeiSelectionSummary(rows,selected){
 let cost=0n,value=0n,completeCost=true,completeValue=true,count=0,estimated=0,issues=0;
 for(const row of rows){if(!selected.has(row.index))continue;count++;const c=xiaobeiUnits(row.cost),v=xiaobeiUnits(row.amount);
  if(c==null||c%1000000n!==0n)completeCost=false;else cost+=c;
  if(v==null)completeValue=false;else value+=v;
  if(row.estimated&&!row.manualQuantity)estimated++;
  if(xiaobeiRowNeedsReview(row))issues++;
 }
 return {count,estimated,issues,cost:completeCost?xiaobeiMoney(cost):null,value:completeValue?xiaobeiMoney(value):null};
}
function xiaobeiFilteredRows(rows,query,onlyIssues,changes=new Map()){
 const term=String(query||'').trim().normalize('NFKC').toLowerCase();
 return rows.filter(row=>(!term||(row.code+' '+row.name).normalize('NFKC').toLowerCase().includes(term))&&(!onlyIssues||xiaobeiRowNeedsReview(row,changes.get(row.code))));
}
function xiaobeiShortQuantity(value){const units=xiaobeiUnits(value);return units==null?String(value||'—'):String(value).replace(/(\.\d*?)0+$/,'$1').replace(/\.$/,'')}

function showXiaoBeiImport(account){
 if(!writable())return notice('当前账本权限为只读');
 if(Number(account.AccountTypeID)!==10||account.Currency!=='CNY')return notice('请在人民币基金账户中使用小贝基金持仓同步');
 const context=bookReadContext(),session=new XiaoBeiImportSession(context,account);
 let busy=false,loading=true,step=0,page=0,reviewPage=0,needsRefresh=false,dirty=false,query='',onlyIssues=false,onlyChanges=true;
 const pageSize=10;
 dialog('小贝基金持仓同步',`<div class="xb-import">
  <div class="xb-flow-top"><div class="xb-destination"><span class="xb-provider-mark" aria-hidden="true">倍</span><div><strong>小倍养基 <span aria-hidden="true">→</span> ${esc(account.AccountName)}</strong><small>${esc(state.book.name)} · CNY</small></div><span id="xbConnectedPill" class="xb-state-pill" hidden>已连接</span></div>
  <ol class="xb-steps" aria-label="持仓更新步骤"><li data-xb-step="0"><span>1</span>连接账户</li><li data-xb-step="1"><span>2</span>核对持仓</li><li data-xb-step="2"><span>3</span>确认更新</li></ol></div>
  <div id="xbFlowBody" class="xb-flow-body">
   <section id="xbLoading" class="xb-loading" role="status"><span class="xb-loading-dot"></span><h3>正在读取连接</h3><p>稍后即可核对最新持仓</p></section>
   <section id="xbConnectStep" hidden>
    <section id="xbLogin" class="xb-login"><div class="xb-section-heading"><h3>连接小倍养基</h3><p>验证一次，下次直接核对持仓。</p></div>
     <div class="xb-fields">${input('xb_phone','手机号','','type="tel" inputmode="numeric" autocomplete="off" maxlength="11"')}
      <div class="xb-code-field">${input('xb_code','短信验证码','','inputmode="numeric" autocomplete="one-time-code" maxlength="8"')}<button type="button" id="xbSendSMS">获取验证码</button></div></div>
     <label class="fund-check" id="xbRememberLabel" ${session.persistent?'':'hidden'}><input type="checkbox" name="xb_remember" checked><span>保持连接，下次直接读取</span></label>
     <button type="button" id="xbLoginButton" class="primary">登录并读取持仓</button><p class="xb-hint">${session.persistent?'授权由当前服务器加密保存，过期后重新验证。':'本次登录关闭窗口后清除。'}</p>
    </section>
    <button type="button" id="xbReadRetry" hidden>重新读取持仓</button><section id="xbSource" hidden><div class="xb-section-heading xb-heading-actions"><div><h3>选择持仓来源</h3><p>将小倍中的一个账户，关联到当前基金账户。</p></div><button type="button" id="xbSourceReload" class="xb-text-button">重新读取</button></div>
     <div class="xb-fields">${select('xb_source','小倍来源账户','')}${input('xb_date','持仓日期',today(),'type="date" required')}</div>
     <p id="xbSourceInfo" class="xb-source-info"></p>
     <details id="xbOptions" class="xb-options"><summary>更新设置 <small id="xbOptionsSummary"></small></summary><div class="xb-options-content"><div class="xb-fields">${select('xb_existing','已有持仓',opt('skip','保留已有持仓，仅补充新基金')+opt('adjust','按本次份额和成本更新'))}${select('xb_basis','持仓成本',opt('minus-profit','优先使用小倍持仓总成本')+opt('amount','使用小倍持有金额'))}</div><label class="fund-check"><input type="checkbox" name="xb_prices" checked><span>补充缺失的正式净值</span></label><p class="xb-hint">已有净值保留。未选择、小倍未返回的持仓保留，不扣减可用资金。</p></div></details>
    </section>
    <details id="xbConnection" class="xb-options" hidden><summary>连接管理 <small id="xbConnectionAccount"></small></summary><div class="xb-options-content"><p id="xbConnectionState"></p><p id="xbConnectionTimes" class="xb-hint"></p><div class="xb-connection-actions"><button type="button" id="xbReadConnection">重新读取</button><button type="button" id="xbReconnect">重新登录</button><button type="button" id="xbDisconnect" class="xb-text-button">断开连接</button></div></div></details>
   </section>
   <section id="xbHoldingsStep" hidden><div class="xb-section-heading xb-heading-actions"><div><h3>核对本次持仓</h3><p id="xbHoldingsSource"></p></div><button type="button" id="xbChangeSource" class="xb-text-button">账户与设置</button></div>
    <div id="xbSelectionSummary" class="xb-summary"></div>
    <div class="xb-holdings-toolbar"><input id="xbSearch" type="search" aria-label="搜索小倍基金" placeholder="搜索基金名称或代码"><label class="fund-check"><input id="xbIssuesOnly" type="checkbox"><span>仅看需核对</span></label><button type="button" id="xbReload">刷新持仓</button></div>
    <div class="xb-selection-bar"><label class="fund-check"><input type="checkbox" id="xbSelectAll"><span>全选本来源</span></label><span id="xbSelection" role="status"></span><label class="fund-check xb-estimate-check" id="xbEstimateLabel" hidden title="估算份额按持有金额 ÷ 正式净值计算"><input type="checkbox" name="xb_estimated"><span id="xbEstimateText"></span></label><button type="button" id="xbClear" class="xb-text-button">清空选择</button></div>
    <div id="xbRows" class="xb-rows"></div><div class="xb-pager"><span id="xbPageInfo"></span><div><button type="button" id="xbPrev" aria-label="上一页持仓">上一页</button><button type="button" id="xbNext" aria-label="下一页持仓">下一页</button></div></div>
    <p class="xb-hint">可直接修改份额和成本；来源明细中可查看原始数值。下一步只生成预览。</p>
   </section>
   <section id="xbReviewStep" hidden><div class="xb-section-heading"><h3 id="xbReviewTitle">确认本次更新</h3><p id="xbReviewContext"></p></div><div id="xbReviewSummary" class="xb-summary"></div><p class="xb-review-note">确认后新增持仓调整。原交易、可用资金和未选持仓保留。</p><div class="xb-review-toolbar"><span id="xbReviewCount"></span><label class="fund-check"><input type="checkbox" id="xbChangesOnly" checked><span>只看变更</span></label></div><div id="xbReviewRows" class="xb-review-rows"></div><div class="xb-pager"><span id="xbReviewPageInfo"></span><div><button type="button" id="xbReviewPrev">上一页</button><button type="button" id="xbReviewNext">下一页</button></div></div></section>
   <section id="xbPending" class="xb-message-panel" hidden><span class="xb-message-icon" aria-hidden="true">↻</span><h3>核对上次更新结果</h3><p>上次请求的结果尚未确认。沿用原请求重试，不会重复导入。</p><p id="xbPendingCount" class="xb-hint"></p></section>
   <section id="xbResult" class="xb-message-panel" hidden></section>
  </div><p id="xbStatus" class="xb-status" role="status"></p></div>`,async()=>{});
 const modal=$('#modal'),form=$('#modalForm');modal.classList.add('fund-dialog','xb-import-dialog');
 const valid=()=>session.current()&&form.isConnected&&modal.open,find=id=>form.querySelector('#'+id),error=message=>{if(valid())$('#modalError').textContent=message};
 form.querySelector('.modal-buttons').innerHTML='<span id="xbFooterNote" class="xb-footer-note"></span><button type="button" id="xbClose">取消</button><button type="button" id="xbBack" hidden>上一步</button><button type="button" id="xbPreview" class="primary" hidden>下一步</button><button type="button" id="xbApply" class="primary" hidden>确认更新</button>';
 function changes(){return new Map((session.preview?.rows||[]).map(row=>[row.code,row]))}
 function go(next,focus=true){step=next;update();find('xbFlowBody').scrollTop=0;if(focus){const heading=find(next===0?'xbConnectStep':next===1?'xbHoldingsStep':'xbReviewStep').querySelector('h3');if(heading){heading.tabIndex=-1;heading.focus({preventScroll:true})}}}
 function update(){
  if(!valid())return;
  const pending=!!session.attempt,done=session.committed,connection=session.connection,summary=xiaobeiSelectionSummary(session.rows,session.selected),active=pending||done?2:step;
  find('xbLoading').hidden=!loading;find('xbConnectStep').hidden=loading||pending||done||step!==0;find('xbHoldingsStep').hidden=loading||pending||done||step!==1;find('xbReviewStep').hidden=loading||pending||done||step!==2;find('xbPending').hidden=!pending;find('xbResult').hidden=!done;
  form.querySelectorAll('[data-xb-step]').forEach(el=>{const n=Number(el.dataset.xbStep);el.classList.toggle('active',n===active);el.classList.toggle('complete',n<active||done);if(n===active)el.setAttribute('aria-current','step');else el.removeAttribute('aria-current')});
  find('xbLogin').hidden=!!session.snapshot||!!connection?.connected;find('xbSource').hidden=!session.snapshot;find('xbConnection').hidden=!session.persistent||!connection?.id;
  find('xbConnectedPill').hidden=!connection?.connected;find('xbConnectionAccount').textContent=connection?.phone_hint||'';
  find('xbConnectionState').textContent=connection?.connected?'已连接小倍养基':connection?.state==='expired'?'授权已过期，请重新登录':'需要重新登录';
  find('xbConnectionTimes').textContent=[connection?.checked_at?'最近读取 '+new Date(connection.checked_at).toLocaleString('zh-CN'):'',connection?.updated_at?'最近核对 '+new Date(connection.updated_at).toLocaleString('zh-CN'):''].filter(Boolean).join(' · ');
  find('xbReadConnection').hidden=!connection?.connected;find('xbReadRetry').hidden=!connection?.connected||!!session.snapshot;find('xbLoginButton').textContent=session.credentials?'重新读取持仓':'登录并读取持仓';
  const source=session.snapshot?.accounts.find(a=>a.id===session.source)?.name||'';
  find('xbSourceInfo').textContent=session.missingSource?'原关联来源已不存在，请重新选择。':session.snapshot?(source+' · '+session.rows.length+' 只持仓'+(session.snapshot.ignored_no_position?' · 已略过 '+session.snapshot.ignored_no_position+' 项观察基金':'')):'';
  find('xbHoldingsSource').textContent=[source,session.date,session.mode==='skip'?'已有持仓保留':'已有持仓按本次更新'].filter(Boolean).join(' · ');
  find('xbOptionsSummary').textContent=session.mode==='skip'?'仅补充新持仓':'更新已有持仓';
  find('xbSelection').textContent='已选 '+summary.count+' / '+session.rows.length+' 只';find('xbSelectAll').checked=!!session.rows.length&&summary.count===session.rows.length;find('xbSelectAll').indeterminate=summary.count>0&&summary.count<session.rows.length;
  find('xbSelectionSummary').innerHTML=[['已选持仓',summary.count+' 只'],['小倍持有金额',summary.value==null?'待核对':'¥ '+summary.value],['本次持仓成本',summary.cost==null?'待补齐':'¥ '+summary.cost]].map(([label,value])=>'<div><span>'+label+'</span><strong>'+esc(value)+'</strong></div>').join('');
  form.elements.xb_estimated.checked=session.acknowledged;find('xbEstimateLabel').hidden=!summary.estimated;find('xbEstimateText').textContent='已核对 '+summary.estimated+' 只估算份额';form.elements.xb_estimated.setAttribute('aria-label','我已核对 '+summary.estimated+' 只按持有金额除以正式净值估算的份额');
  find('xbBack').hidden=loading||pending||done||step===0;find('xbBack').disabled=busy;
  find('xbPreview').hidden=loading||pending||done||step===2||step===0&&!session.snapshot;
  find('xbPreview').textContent=busy?'正在核对…':step===0?'开始核对持仓':'下一步：查看变更';find('xbPreview').disabled=busy||(step===0?!session.source:!summary.count);
  find('xbApply').hidden=done||(!pending&&(!session.preview?.valid||step!==2));
  find('xbApply').textContent=busy?'正在确认…':pending?'核对上次更新':session.preview?.imported?'确认更新 '+session.preview.imported+' 只':'确认本次核对';find('xbApply').disabled=busy||!pending&&(!session.approved||!session.preview?.valid);
  find('xbClose').textContent=done?'完成':'取消';find('xbClose').classList.toggle('primary',done);find('xbClose').disabled=busy;find('xbFooterNote').textContent=loading?'正在读取…':done?'更新已完成':pending?'原请求已保留':step===1?summary.count+' 只已选':step===2?'核对无误后确认':'读取持仓后再核对';
  if(pending)find('xbPendingCount').textContent=(session.attempt.rows?.length||0)+' 只持仓 · '+session.attempt.date;
 }
 function invalidate(){dirty=true;session.invalidate();form.querySelectorAll('.xb-row-error').forEach(el=>el.remove());form.querySelectorAll('.xb-row-invalid').forEach(el=>el.classList.remove('xb-row-invalid'));form.querySelectorAll('[aria-invalid=true]').forEach(el=>el.removeAttribute('aria-invalid'));error('');find('xbStatus').textContent='';if(step===2)step=1;update()}
 function drawRows(){
  const map=changes(),filtered=xiaobeiFilteredRows(session.rows,query,onlyIssues,map),max=Math.max(0,Math.ceil(filtered.length/pageSize)-1);page=Math.min(page,max);
  find('xbRows').innerHTML=filtered.slice(page*pageSize,(page+1)*pageSize).map(row=>{
   const change=map.get(row.code),issue=xiaobeiRowNeedsReview(row,change),selected=session.selected.has(row.index);
   return `<article class="xb-row ${change?.error?'xb-row-invalid':''} ${!selected?'xb-row-unselected':''}"><div class="xb-row-main"><label class="fund-check xb-fund-name"><input type="checkbox" data-xb-select="${row.index}" ${selected?'checked':''}><span><b>${esc(row.name)}</b><small>${esc(row.code)}${issue?' <span class="xb-review-badge">需核对</span>':''}</small></span></label><div class="xb-source-amount"><small>小倍持有金额</small><b>${esc(row.amount||'待核对')}</b><small>持有收益 ${esc(row.earnings||'未提供')}</small></div><label class="xb-row-field"><span>份额</span><input aria-label="${esc(row.code+' 份额')}" data-xb-quantity="${row.index}" inputmode="decimal" value="${esc(row.quantity||'')}" ${change?.error?'aria-invalid="true"':''}></label><label class="xb-row-field"><span>持仓成本（元）</span><input aria-label="${esc(row.code+' 持仓成本')}" data-xb-cost="${row.index}" inputmode="decimal" value="${esc(row.cost||'')}"></label></div>${change?.error?'<p class="xb-row-error" role="alert">'+esc(change.error)+'</p>':''}<details class="xb-row-details"><summary>${issue?'核对提示与来源明细':'来源明细'}</summary><div>${row.warning?'<p class="xb-warning">'+esc(row.warning)+'</p>':''}<dl><div><dt>小倍返回份额</dt><dd>${esc(row.reported_quantity||row.quantity||'未提供')}</dd></div><div><dt>小倍持仓成本</dt><dd>${esc(row.source_cost||'未提供')}${row.cost_basis==='amount_minus_earnings'?'（金额减收益）':''}</dd></div><div><dt>正式净值</dt><dd>${esc(row.nav||'未提供')} · ${esc(row.nav_date||'日期未提供')}</dd></div></dl></div></details></article>`;
  }).join('')||'<div class="xb-empty">'+(session.rows.length?'没有匹配的基金，可调整搜索或筛选。':'该来源暂无持仓，请返回选择其他账户。')+'</div>';
  find('xbPageInfo').textContent=(filtered.length?page*pageSize+1:0)+'–'+Math.min(filtered.length,(page+1)*pageSize)+' / '+filtered.length+' 只';find('xbPrev').disabled=busy||!page;find('xbNext').disabled=busy||page>=max;find('xbPrev').parentElement.hidden=max===0;
  form.querySelectorAll('[data-xb-select]').forEach(box=>box.onchange=()=>{const i=Number(box.dataset.xbSelect);if(box.checked)session.selected.add(i);else session.selected.delete(i);box.closest('.xb-row').classList.toggle('xb-row-unselected',!box.checked);invalidate()});
  for(const [selector,key,flag]of [['[data-xb-quantity]','quantity','manualQuantity'],['[data-xb-cost]','cost','manualCost']])form.querySelectorAll(selector).forEach(control=>control.oninput=()=>{const i=Number(control.getAttribute('data-xb-'+(key==='quantity'?'quantity':'cost')));session.rows[i][key]=control.value;session.rows[i][flag]=true;invalidate();const small=control.closest('.xb-row').querySelector('.xb-fund-name small'),badge=small.querySelector('.xb-review-badge');if(xiaobeiRowNeedsReview(session.rows[i])&&!badge){const mark=document.createElement('span');mark.className='xb-review-badge';mark.textContent='需核对';small.append(mark)}else if(!xiaobeiRowNeedsReview(session.rows[i]))badge?.remove()});
  update();
 }
 function drawReview(){
  const preview=session.preview;if(!preview)return;
  find('xbReviewTitle').textContent=preview.imported?'确认本次更新':'持仓已一致';find('xbReviewContext').textContent=(session.snapshot?.accounts.find(a=>a.id===session.source)?.name||'')+' → '+account.AccountName+' · '+session.date;
  find('xbReviewSummary').innerHTML=[['将更新',preview.imported+' 只'],['保持不变',preview.skipped+' 只'],['补充正式净值',preview.inserted_prices+' 条']].map(([label,value])=>'<div><span>'+label+'</span><strong>'+value+'</strong></div>').join('');
  const rows=preview.rows.filter(row=>!onlyChanges||row.action==='adjust'),max=Math.max(0,Math.ceil(rows.length/pageSize)-1);reviewPage=Math.min(reviewPage,max);find('xbReviewCount').textContent='共 '+preview.rows.length+' 只已核对';
  find('xbReviewRows').innerHTML=rows.slice(reviewPage*pageSize,(reviewPage+1)*pageSize).map(row=>`<article class="xb-review-row"><div><strong>${esc(row.name)}</strong><small>${esc(row.code)} · ${row.action==='adjust'?'将更新':row.action==='skip_existing'?'保留已有持仓':'无需更新'}</small></div><dl><div><dt>份额</dt><dd><span>${esc(xiaobeiShortQuantity(row.previous_quantity))}</span> <i aria-hidden="true">→</i> <b>${esc(xiaobeiShortQuantity(row.action==='adjust'?row.quantity:row.previous_quantity))}</b></dd></div><div><dt>持仓成本</dt><dd><span>${esc(row.previous_cost)}</span> <i aria-hidden="true">→</i> <b>${esc(row.action==='adjust'?row.cost:row.previous_cost)}</b></dd></div></dl></article>`).join('')||'<div class="xb-empty"><b>没有需要更新的持仓</b><p>可以确认本次核对，或关闭窗口。</p></div>';
  find('xbReviewPageInfo').textContent=rows.length?(reviewPage*pageSize+1)+'–'+Math.min(rows.length,(reviewPage+1)*pageSize)+' / '+rows.length+' 只':'';find('xbReviewPrev').disabled=busy||!reviewPage;find('xbReviewNext').disabled=busy||reviewPage>=max;find('xbReviewPrev').parentElement.hidden=max===0;
 }
 function snapshotReady(advance=false){
  form.elements.xb_existing.value=session.mode;form.elements.xb_source.innerHTML=(session.missingSource?opt('','原来源已不存在，请重新选择',''):'')+session.snapshot.accounts.map(a=>opt(a.id,a.name,a.id===session.source)).join('');
  page=0;query='';onlyIssues=false;find('xbSearch').value='';find('xbIssuesOnly').checked=false;drawRows();enhanceDialogSelects(form);if(advance&&!session.missingSource)go(1,false);else update();
 }
 async function action(task){
  if(busy||!valid())return;busy=true;state.recordBusy=true;form.querySelectorAll('input,select,button').forEach(el=>el.disabled=true);$('#modalClose').disabled=true;error('');update();
  try{await task()}catch(e){if(!session.snapshot&&!session.committed&&!session.attempt)step=0;error(e.status===409&&!e.connectionConflict?'账本或持仓已变化，请返回核对后重试。':e.message);if((session.credentials||session.connection?.connected)&&!session.snapshot)find('xbStatus').textContent='连接已保留，可直接重新读取持仓。'}
  finally{busy=false;loading=false;if(form===$('#modalForm')){state.recordBusy=false;$('#modalClose').disabled=false}if(valid()){form.querySelectorAll('input,select,button').forEach(el=>el.disabled=session.committed&&el.id!=='xbClose');update();if(step===1&&session.snapshot&&!session.committed&&!session.attempt)drawRows()}}
 }
 find('xbSendSMS').onclick=()=>action(async()=>{await session.sendSMS(form.elements.xb_phone.value.trim());find('xbStatus').textContent='验证码已发送，60秒内请勿重复获取。'});
 find('xbLoginButton').onclick=()=>action(async()=>{session.remember=form.elements.xb_remember.checked;if(session.credentials)await session.load();else await session.login(form.elements.xb_phone.value.trim(),form.elements.xb_code.value.trim());form.elements.xb_code.value='';form.elements.xb_phone.value='';find('xbStatus').textContent='';snapshotReady(!!session.connection?.source_account_id)});
 find('xbReconnect').onclick=()=>action(async()=>{if(dirty&&!await confirmDiscardChanges('重新登录将清除本次未提交的修改，确定继续？'))return;session.connection={...session.connection,connected:false,state:'reconnect'};session.credentials=null;session.snapshot=null;session.rows=[];session.selected.clear();session.invalidate();dirty=false;step=0;find('xbStatus').textContent='验证后恢复连接，已有持仓保留。'});
 find('xbDisconnect').onclick=()=>action(async()=>{if(!await confirmXiaobeiDisconnect())return;await session.disconnect();dirty=false;step=0;find('xbStatus').textContent='已断开连接，原持仓保留。'});
 const reload=()=>action(async()=>{if(dirty&&!await confirmDiscardChanges('重新读取将清除本次未提交的修改，确定继续？'))return;await session.load();dirty=false;find('xbStatus').textContent='已读取最新持仓';snapshotReady(step===1)});find('xbReload').onclick=find('xbReadConnection').onclick=find('xbReadRetry').onclick=find('xbSourceReload').onclick=reload;
 find('xbChangeSource').onclick=()=>go(0);find('xbBack').onclick=()=>go(step===2?1:0);
 form.elements.xb_source.onchange=async e=>{const source=e.target.value;if(source===session.source)return;if(dirty&&!await confirmDiscardChanges('切换来源将清除本次未提交的修改，确定继续？')){e.target.value=session.source;enhanceDialogSelects(form);return}session.choose(source);session.missingSource=false;page=0;invalidate();drawRows()};
 form.elements.xb_date.onchange=e=>{session.date=e.target.value;invalidate()};form.elements.xb_existing.onchange=e=>{session.mode=e.target.value;invalidate()};form.elements.xb_basis.onchange=e=>{session.basis=e.target.value;for(const row of session.rows)if(!row.manualCost)row.cost=xiaobeiDefaultCost(row,session.basis);invalidate();drawRows()};form.elements.xb_prices.onchange=e=>{session.prices=e.target.checked;invalidate()};form.elements.xb_estimated.onchange=e=>{session.acknowledged=e.target.checked;invalidate()};
 find('xbSearch').oninput=e=>{query=e.target.value;page=0;drawRows()};find('xbIssuesOnly').onchange=e=>{onlyIssues=e.target.checked;page=0;drawRows()};find('xbSelectAll').onchange=e=>{session.selected=e.target.checked?new Set(session.rows.map(r=>r.index)):new Set();invalidate();drawRows()};find('xbClear').onclick=()=>{session.selected.clear();invalidate();drawRows()};
 find('xbPrev').onclick=()=>{page--;drawRows();find('xbRows').scrollIntoView({block:'start'})};find('xbNext').onclick=()=>{page++;drawRows();find('xbRows').scrollIntoView({block:'start'})};find('xbChangesOnly').onchange=e=>{onlyChanges=e.target.checked;reviewPage=0;drawReview()};find('xbReviewPrev').onclick=()=>{reviewPage--;drawReview()};find('xbReviewNext').onclick=()=>{reviewPage++;drawReview()};
 find('xbPreview').onclick=()=>action(async()=>{
  if(step===0){if(!session.source)throw Error('请选择持仓来源');if(!form.elements.xb_date.value||!form.elements.xb_date.validity.valid)throw Error('请选择有效的持仓日期');go(1);drawRows();return}
  const value=await session.review();if(!value.valid){query='';onlyIssues=false;find('xbSearch').value='';find('xbIssuesOnly').checked=false;const first=session.rows.findIndex(row=>value.rows.some(change=>change.code===row.code&&change.error));page=Math.max(0,Math.floor(first/pageSize));drawRows();error('请先处理标出的持仓，再查看更新预览。');return}
  find('xbStatus').textContent='';onlyChanges=true;find('xbChangesOnly').checked=true;reviewPage=0;drawReview();go(2);
 });
 find('xbApply').onclick=()=>action(async()=>{
  const value=await session.save();needsRefresh=true;dirty=false;session.credentials=null;
  find('xbResult').innerHTML='<span class="xb-message-icon" aria-hidden="true">✓</span><h3>'+(value.imported?'持仓更新完成':'本次核对已完成')+'</h3><p>'+esc(account.AccountName)+' · 更新 '+value.imported+' 只，保持 '+value.skipped+' 只</p><p class="xb-hint">可在基金流水中查看持仓调整记录。</p>';
  find('xbStatus').textContent=value.connection_warning||'';update();find('xbFlowBody').scrollTop=0;
  try{await preload();if(valid())await render();needsRefresh=false}catch{error('更新已完成，账户暂未刷新；关闭后可重新打开账户。')}
 });
 find('xbClose').onclick=async()=>{if(busy||!await allowModalNavigation())return;modal.close();if(needsRefresh&&context.current())try{await preload();await render()}catch{notice('更新已完成，请重新打开账户刷新。')}};
 state.recordCloseGuard=async()=>!busy&&(session.committed||session.attempt||!dirty&&step!==2&&!form.elements.xb_phone.value&&!form.elements.xb_code.value||await confirmDiscardChanges('本次未提交的核对和修改将清除，确定关闭？'));
 form.onsubmit=e=>e.preventDefault();modal.addEventListener('close',()=>{session.destroy();form.elements.xb_phone.value='';form.elements.xb_code.value='';modal.classList.remove('xb-import-dialog')},{once:true});
 update();action(async()=>{if(session.persistent&&!session.attempt){await session.initialize();if(session.snapshot)snapshotReady(!!session.connection?.source_account_id)}loading=false;update()});
 return session;
}
