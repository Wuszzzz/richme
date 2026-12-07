'use strict';

const simpleAccountTypes = new Set([1, 2, 3, 21]);

const accountTypeFamilies=[
 {key:'common',title:'常用',items:[[1,'现金','现','放在钱包里的现金'],[2,'银行卡','卡','储蓄卡、工资卡'],[3,'信用卡','信','银行卡、花呗、白条与月付'],[21,'网络账户','网','微信零钱、支付宝余额'],[5,'定期存款','定','整存整取等定期存款']]},
 {key:'debt',title:'债权债务',items:[[6,'借入','借','跟别人借的钱'],[16,'预收款','收','预先收到的款项'],[17,'借出','借','借给别人的钱'],[18,'预付款','付','储值卡、预付消费'],[17,'垫付款','垫','出差垫付、待报销款','advance'],[19,'待摊收支','摊','预缴费用，按期分摊']]},
 {key:'insurance',title:'保险',items:[[13,'社保','社','五险一金等保障','InsureSocial'],[13,'人身保险','人','寿险、医疗、意外保障','InsurePersonal'],[13,'财产保险','财','车辆、家庭财产保障','InsureProperty'],[13,'投资分红险','投','保费、分红与现金价值','InsureBonus'],[13,'公益保险','益','互助及公益保障','InsurePublic']]},
 {key:'investment',title:'金融投资',items:[[8,'上市证券','股','A 股、港股、美股'],[10,'开放式基金','基','常见的基金投资'],[20,'货币基金','基','现金管理类基金'],[15,'理财产品','理','银行等机构的理财'],[9,'债券','债','国债及其他债券'],[14,'贵金属','贵','黄金等贵金属投资'],[66,'数字货币','数','加密数字资产'],[24,'期货','期','期货合约与保证金']]},
 {key:'fixed',title:'固定资产',items:[[7,'贵重资产','房','房产、汽车、商铺等'],[11,'物品','物','按数量管理物品资产']]}
];
function accountTypeCanCreate(type){return accountTypeFamilies.some(family=>family.items.some(([id])=>id===Number(type)))}
function accountTypeGroups(types,{insuranceModels=true}={}){
 const available=new Map(types.filter(type=>Number(type.AccountTypeID)>0).map(type=>[Number(type.AccountTypeID),type])),groups=[];
 for(const family of accountTypeFamilies){
  let items=family.items;if(family.key==='insurance'&&!insuranceModels)items=[[13,'保险','保','人身、财产等保险保障']];
  const choices=items.filter(([id])=>available.has(id)).map(([id,name,symbol,description,variant=''])=>({id,name,symbol,description,variant,key:id+':'+variant}));
  if(choices.length)groups.push({...family,items:choices});
 }
 return groups;
}
function accountTypeBadge(family,symbol){
 const shapes={common:'<circle cx="26" cy="26" r="25"/>',debt:'<rect x="1" y="1" width="50" height="50" rx="13"/>',insurance:'<path d="M26 1 49 10v20c0 9-12 17-23 22C15 47 3 39 3 30V10Z"/>',investment:'<path d="m26 1 23 13v25L26 52 3 39V14Z"/>',fixed:'<path d="M15 1h22l14 14v22L37 51H15L1 37V15Z"/>',other:'<rect x="1" y="1" width="50" height="50" rx="16"/>'};
 return '<span class="account-type-badge" aria-hidden="true"><svg viewBox="0 0 52 54" focusable="false">'+shapes[family]+'<text x="26" y="28" text-anchor="middle" dominant-baseline="central">'+esc(symbol)+'</text></svg></span>';
}
function renderAccountTypeGroups(types,{insuranceModels=true,prefix='account-type',attribute='data-create-account-type'}={}){
 return '<div class="account-type-sections">'+accountTypeGroups(types,{insuranceModels}).map(group=>'<section class="account-type-section account-family-'+group.key+'" aria-labelledby="'+esc(prefix+'-'+group.key)+'"><h3 id="'+esc(prefix+'-'+group.key)+'">'+esc(group.title)+'</h3><div class="account-type-tiles">'+group.items.map(item=>'<button type="button" class="account-type-tile" '+attribute+'="'+item.id+'" data-account-type-variant="'+esc(item.variant)+'" aria-label="'+esc(item.name+'，'+item.description)+'">'+accountTypeBadge(group.key,item.symbol)+'<span class="account-type-copy"><b>'+esc(item.name)+'</b><small>'+esc(item.description)+'</small></span></button>').join('')+'</div></section>').join('')+'</div>';
}
function accountTypeChoiceName(type,variant=''){
 return {6:'借入',17:variant==='advance'?'垫付款':'借出',5:'定期存款',11:'物品'}[type];
}
async function openAccountTypeChoice(type,variant=''){
 type=Number(type);if(!accountTypeCanCreate(type))throw Error('该类型暂不支持新建，可继续查看已有账户');
 if(simpleAccountTypes.has(type))return showAccountSetup(null,type);
 if(type===13){
  if(variant==='InsureSocial')return showSocialAccountBatch();
  const model=insuranceModels.find(([code])=>code===variant)?.[0];
  if(!model)return showInsuranceTypePicker();
  const insuranceType=(state.refs.Insuretype||[]).find(row=>row.ModelCode===model);
  if(!insuranceType)throw Error('保险类别资料未能加载，请刷新账本后重试');
  return policyAccountForm(null,{InsuretypeID:insuranceType.InsuretypeID},{model});
 }
 if(type===10)return editFundAccount(null);
 return configuredAccountForm(null,type,{typeName:accountTypeChoiceName(type,variant)});
}
function showAccountTypePicker(options={}) {
 if(!writable())return notice('当前账本权限为只读');
 const context=bookReadContext(),types=(state.refs.AccountType||[]).filter(type=>Number(type.AccountTypeID)>0&&(!options.accountTypes?.length||options.accountTypes.includes(Number(type.AccountTypeID))));
 dialog(options.title||'选择账户类型',renderAccountTypeGroups(types),async()=>{});
 $('#modal').classList.add('account-setup-dialog','account-type-picker-dialog');$('#modal').scrollTop=0;
 const form=$('#modalForm');form.querySelector('.modal-buttons').innerHTML='<button type="button" id="cancelAccountTypes">取消</button>';
 $('#cancelAccountTypes').onclick=()=>$('#modal').close();form.onsubmit=event=>event.preventDefault();
 let opening=false;
 form.querySelectorAll('[data-create-account-type]').forEach(button=>button.onclick=async()=>{
  if(opening||!context.current()||!form.isConnected)return;opening=true;button.disabled=true;
  try{await openAccountTypeChoice(Number(button.dataset.createAccountType),button.dataset.accountTypeVariant)}catch(error){if(form.isConnected)$('#modalError').textContent=error.message;else notice(error)}finally{opening=false;if(button.isConnected)button.disabled=false}
 });
}

function showInstitutionPicker(type, selected, onPick, origin) {
  let picker = document.querySelector('#institutionPicker');
  if (!picker) {
    picker = document.createElement('dialog');
    picker.id = 'institutionPicker';
    picker.className = 'search-picker institution-picker';
    document.body.append(picker);
  }
  const online = type === 21, credit = type === 3, subject = online?'支付工具':credit?'银行或信用平台':'银行', title = '选择'+subject;
  const icons = accountInstitutionChoices(type);
  picker.innerHTML = '<div class="picker-heading"><h2>' + title + '</h2><button type="button" id="closeInstitution" aria-label="关闭选择">×</button></div><input id="institutionSearch" type="search" aria-label="搜索' + subject + '" placeholder="'+(credit?'搜索花呗、白条、月付或银行':'输入名称或简称，如招商、招行、CMB')+'" autocomplete="off"><div id="institutionResults" class="institution-results" role="listbox" aria-label="' + title + '"></div><button type="button" id="useCustomInstitution" class="custom-institution hidden"></button>';
  const pick = value => {picker.close(); onPick(value); origin?.focus()};
  const search = $('#institutionSearch');
  function draw() {
    const term = search.value.trim().toLowerCase();
    const rows = icons.filter(i => !term || (i.name + ' ' + i.pinyin + ' ' + (bankAliases[i.name] || '')).toLowerCase().includes(term));
    $('#institutionResults').innerHTML = rows.map(i => `<button type="button" role="option" aria-selected="${i.id === selected}" class="institution-option" data-institution-icon="${esc(i.id)}"><img src="${esc(i.url)}" alt=""><span>${esc(i.name)}</span>${i.id === selected?'<span class="institution-check">✓</span>':''}</button>`).join('') || '<div class="empty">没有找到匹配的' + subject + '</div>';
    document.querySelectorAll('[data-institution-icon]').forEach(button => button.onclick = () => pick(accountIconsByID.get(button.dataset.institutionIcon)));
    const custom = $('#useCustomInstitution');
    custom.classList.toggle('hidden', !term);
    custom.disabled=type!==3&&isCreditPaymentInstitution({name:search.value.trim()});
    custom.textContent = custom.disabled?'该平台属于信用卡，请返回选择信用卡类型':'使用名称“' + search.value.trim() + '”';
    custom.onclick = () => pick({name:search.value.trim(), id:'', extension:''});
  }
  $('#closeInstitution').onclick = () => picker.close();
  search.oninput = draw;
  picker.onclose = () => origin?.focus();
  draw();
  picker.showModal();
  search.focus();
}

function mountAccountForm(options,title,html,save){
  if(options.mount)return options.mount(title,html,save);
  dialog(title,html,save);
  return {form:$('#modalForm'),modal:$('#modal'),setCloseGuard(guard){state.recordCloseGuard=guard;$('#cancelModal').onclick=requestModalClose}};
}

function basicAccountOwnerOptions(account){
  const selected=account?.Owner||'',rows=(state.refs.Person||[]).filter(p=>!p.isDeleted&&!/^PERSON0+$/.test(p.PersonID)&&(Number(p.PersonType)!==2||p.PersonID===selected)&&(!p.isHide||p.PersonID===selected));
  return opt('','未指定',!selected)+rows.map(p=>opt(p.PersonID,p.PersonName,p.PersonID===selected)).join('')+(selected&&!rows.some(p=>p.PersonID===selected)?opt(selected,/^PERSON0+$/.test(selected)?'未指定（原值）':'原持有人（资料已失效）',true):'');
}
function basicAccountGroupOptions(account){
  const selected=account?.AccountGroupID||'',rows=(state.refs.AccountGroup||[]).filter(g=>!g.isDeleted);
  return opt('','不分组',!selected)+rows.map(g=>opt(g.AccountGroupID,g.AccountGroupName,g.AccountGroupID===selected)).join('')+(selected&&!rows.some(g=>g.AccountGroupID===selected)?opt(selected,/^ACCOUNTGROUP0+$/.test(selected)?'不分组（原值）':'原分组（资料已失效）',true):'');
}
function basicAccountExtras(account){
  return input('AccountNamePY','拼音检索（留空自动）',account?.AccountNamePY||'','maxlength="1000" placeholder="多音字可手工修正"')+select('Owner','持有人',basicAccountOwnerOptions(account))+'<div class="basic-account-tags"><label>账户标签</label><input type="hidden" name="Tags" value="'+esc(account?.Tags||'')+'"><div data-basic-tags class="record-tags"></div><button type="button" data-basic-add-tags>选择账户标签</button></div><div class="fund-account-flags"><label class="fund-check"><input type="checkbox" name="basic_hidden" '+(account?.isHide?'checked':'')+'> 隐藏账户</label><label class="fund-check"><input type="checkbox" name="basic_included" '+(!account?.isInvestment?'checked':'')+'> 计入资产统计</label>'+(account?'<label class="fund-check"><input type="checkbox" name="basic_closed" '+(account.isWriteoff?'checked':'')+'> 停用此账户</label>':'')+'</div><p class="account-form-help">隐藏账户仍可手动选择；停用账户不再用于新记账，可随时恢复。历史和余额会保留。取消计入资产后，余额仍可在账户内查看。</p>';
}
function basicAccountMetadata(form,account){const fields={},owner=String(form.get('Owner')||''),tags=String(form.get('Tags')||'');if(!account||owner!==(account.Owner||''))fields.Owner=owner;if(!account||tags!==(account.Tags||''))fields.Tags=tags;for(const [name,key,inverse]of [['basic_hidden','isHide',false],['basic_included','isInvestment',true],['basic_closed','isWriteoff',false]]){if(name==='basic_closed'&&!account)continue;const value=Number(inverse?!form.has(name):form.has(name));if(!account||value!==Number(!!account[key]))fields[key]=value}return fields}
function accountConfigurationChanges(values,original={},accountID=''){const same=(key,a,b)=>key==='FundAccountID'?String(!a||a===accountID?'':a)===String(!b||b===accountID?'':b):String(a??'')===String(b??'');return Object.keys(values).every(key=>same(key,values[key],original[key]))?{}:values}
function configuredCashAccountOptions(currency,selected,account,required=false,preserveLegacy=true){const rows=(state.refs.Account||[]).filter(a=>!a.isDeleted&&a.AccountID!==account?.AccountID&&a.Currency===currency&&[1,2,3,8,10,14,20,21,66].includes(Number(a.AccountTypeID))&&(!a.isHide&&!a.isWriteoff||a.AccountID===selected)),own=!selected||selected===account?.AccountID;return opt('',required?'请选择同币种资金账户':'使用此账户内资金',own)+rows.map(a=>opt(a.AccountID,a.AccountName+' · '+a.Currency,a.AccountID===selected)).join('')+(!own&&preserveLegacy&&!rows.some(a=>a.AccountID===selected)?opt(selected,'原资金账户（资料已失效）',true):'')}
function bindAccountMetadataPinyin(form){const name=form.elements.AccountName||form.elements.name,py=form.elements.AccountNamePY;if(!name||!py)return;let edited=false;py.addEventListener('input',()=>edited=true);name.addEventListener('input',()=>{if(!edited)py.value=''})}
async function saveConfiguredAccountForm(context,account,payload){try{return await api(context.root+'/configured-accounts'+(account?'/'+account.AccountID:''),account?'PUT':'POST',payload)}catch(error){if(error.status===409)error.message='账户或业务设置已被其他成员修改，当前草稿仍保留，请刷新后再编辑。';throw error}}
function bindBasicAccountExtras(form){const value=form.elements.Tags,root=form.querySelector('[data-basic-tags]');if(!value||!root)return;const draw=()=>{const ids=value.value.split(',').filter(Boolean);root.innerHTML=ids.map(id=>'<button type="button" data-basic-remove-tag="'+esc(id)+'">'+esc((state.refs.Tag||[]).find(t=>t.TagID===id&&!t.isDeleted)?.TagName||'失效标签')+' ×</button>').join('');root.querySelectorAll('[data-basic-remove-tag]').forEach(b=>b.onclick=()=>{value.value=value.value.split(',').filter(id=>id!==b.dataset.basicRemoveTag).join(',');draw()})};draw();const button=form.querySelector('[data-basic-add-tags]');button.onclick=()=>openSearchPicker({kind:'Tag',title:'账户标签',multiple:true,maxSelected:100,selected:value.value.split(',').filter(Boolean),includeHidden:true,origin:button,onPick:ids=>{if(!form.isConnected)return;value.value=ids.join(',');draw()}});enhanceRecordPickers(form)}
async function showAccountSetup(account = null, type = 2, options = {}) {
  if (!writable()) return notice('当前账本权限为只读');
  const context = bookReadContext();
  type = Number(account?.AccountTypeID || type);
  let card = null;
  if (account && [2, 3].includes(type)) {
    card = (await getRows(type === 3 ? 'CreditCard' : 'DebitCard', {AccountID:account.AccountID}))[0];
    if (!card) throw Error('银行卡资料未能加载，请刷新后重试');
  }
  if (!context.current()) return;
  const isCard = [2, 3].includes(type), credit = type === 3, online = type === 21;
  const typeName = state.refs.AccountType.find(t => t.AccountTypeID === type)?.AccountTypeName || '账户';
  let selectedIcon = accountIconsByID.get(account?.AccountIcon);
  let institution = state.refs.Person.find(p => p.PersonID === card?.Bank)?.PersonName || selectedIcon?.name.replace(/信用卡$/, '') || '';
  if (institution === '无') institution = '';
  let iconID = account?.AccountIcon || '', extension = account?.AccountIconExtension || '';
  const requestID = crypto.randomUUID();
  const currencyOptions = (state.refs.Currency || []).filter(c=>!options.currency||c.EnAbbr===options.currency).map(c => opt(c.EnAbbr, c.CurrencyName + ' · ' + c.EnAbbr, c.EnAbbr === (account?.Currency || options.currency || state.book.currency))).join('');
  const groupOptions = basicAccountGroupOptions(account);
  const institutionLabel=online?'支付工具':credit?'银行或信用平台':'所属银行';
  const bankField = isCard || online ? '<div class="account-institution-field"><span>' + institutionLabel + '</span><button type="button" id="chooseInstitution" class="institution-trigger"><span id="setupInstitutionLogo"></span><span id="setupInstitutionName"></span><span>⌄</span></button></div>' : '';
  const balanceField = account ? '<p class="account-form-help">账户资料修改不会改变余额。需要调整时，请在账户详情中选择“'+(credit?'调整待还金额':'调整余额')+'”。</p>' : '<div class="account-balance-section"><h3>' + (credit?'当前欠款与溢缴款':'账户里现在有多少') + '</h3><div class="form-grid">' + input('opening_balance', credit?'当前待还金额':'当前余额', '0', 'type="number" step="0.01" inputmode="decimal" required') + input('opening_date', '余额日期', today(), 'type="date" required') + '</div><p class="account-form-help">' + (credit?'正数表示待还欠款，负数表示溢缴款（多还的钱）。':'') + '用于建立初始余额，不计入收入或支出。</p></div>';
  const creditFields = credit ? '<div class="form-grid">' + input('credit_limit', '信用额度（选填）', card?.Amount || '', 'type="number" min="0" step="0.01" inputmode="decimal"') + input('repayment_day', '每月还款日（选填）', card?.RepayDate || '', 'type="number" min="1" max="31" step="1"') + '</div>' : '';
  const host=mountAccountForm(options,account?'编辑' + typeName:'添加' + typeName, '<p class="account-form-intro">' + (account?'更新名称、银行和卡片资料。':'把账户加进账本，收支和余额就有了去处。') + '</p>' + bankField + input('AccountName', '账户名称', account?.AccountName || '', 'required maxlength="100" autocomplete="off" placeholder="如：招商工资卡"') + '<div class="form-grid">' + select('Currency', '币种', currencyOptions) + (isCard ? input('CardNo', '卡号或后四位（选填）', card?.CardNo || '', 'inputmode="numeric" maxlength="40" autocomplete="off" placeholder="可只填写后四位"') : select('AccountGroupID', '账户分组（选填）', groupOptions)) + '</div>' + balanceField + '<details class="account-optional-fields"><summary>更多设置</summary>' + creditFields + (isCard?select('AccountGroupID', '账户分组（选填）', groupOptions):'') + basicAccountExtras(account)+'<label>备注<textarea name="Remark" maxlength="2000" rows="2" placeholder="给这个账户加点说明">' + esc(account?.Remark || '') + '</textarea></label></details>', async form => {
    if (!context.current()) throw Error('账本已切换，请重新添加账户');
    const name = String(form.get('AccountName') || '').trim();
    if (!name) throw Error('请填写账户名称');
    if(!account&&!credit&&isCreditPaymentInstitution({id:iconID,name:institution}))throw Error('该平台属于信用卡，请从信用卡类型添加');
    if (isCard && !institution) throw Error('请先选择'+institutionLabel);
    const fields = {AccountName:name, AccountNamePY:String(form.get('AccountNamePY')||'').trim(), Currency:form.get('Currency'), AccountTypeID:type, AccountGroupID:form.get('AccountGroupID') || '', AccountIcon:iconID, AccountIconExtension:extension, Remark:form.get('Remark') || '',...basicAccountMetadata(form,account)};if(account&&fields.AccountGroupID===(account.AccountGroupID||''))delete fields.AccountGroupID;
    const payload = {fields, bank_name:institution, card_number:form.get('CardNo') || '', card_revision:card?._revision || 0, credit_limit:form.get('credit_limit') || '', repayment_day:Number(form.get('repayment_day') || 0), revision:account?._revision || 0, request_id:requestID};
    if (!account) {payload.opening_balance = String((credit?-1:1) * Number(form.get('opening_balance'))); payload.opening_date = form.get('opening_date')}
    let result;try{result=await api(context.root + '/accounts' + (account?'/' + account.AccountID:''), account?'PUT':'POST', payload)}catch(error){if(error.status===409)error.message='账户或银行卡资料已被其他成员修改。当前草稿仍保留，请返回列表刷新后再编辑。';throw error}
    if(!options.mount)state.recordCloseGuard = null;
    return result;
  });
  host.modal.classList.add('account-setup-dialog');
  const form = host.form,find=selector=>form.querySelector(selector);bindBasicAccountExtras(form);
  let pinyinEdited=false;form.elements.AccountNamePY.oninput=()=>pinyinEdited=true;form.elements.AccountName.oninput=()=>{if(!pinyinEdited)form.elements.AccountNamePY.value=''};
  form.querySelector('.primary').textContent = account?'保存修改':'添加账户';
  function drawInstitution() {
    if (!find('#chooseInstitution')) return;
    find('#setupInstitutionLogo').innerHTML = accountLogo({AccountTypeID:type, AccountIcon:iconID});
    find('#setupInstitutionName').textContent = institution || (online?'选择微信、支付宝等':credit?'选择银行、花呗、白条或月付':'请选择所属银行');
    find('#chooseInstitution').classList.toggle('unselected', !institution);
    find('#chooseInstitution').setAttribute('aria-label', (online?'选择支付工具':credit?'选择银行或信用平台':'选择银行') + (institution?'：' + institution:''));
  }
  drawInstitution();
  if (find('#chooseInstitution')) find('#chooseInstitution').onclick = () => showInstitutionPicker(type, iconID, icon => {
    const previous = institution;
    institution = icon.name.replace(/信用卡$/, '');
    iconID = icon.id || ''; extension = icon.extension || '';
    if (!form.elements.AccountName.value.trim() || form.elements.AccountName.value === previous || form.elements.AccountName.value === previous + '信用卡') {form.elements.AccountName.value = accountInstitutionDefaultName(type,icon);if(!pinyinEdited)form.elements.AccountNamePY.value=''}
    drawInstitution();
  }, find('#chooseInstitution'));
  const signature = () => JSON.stringify([...new FormData(form)].concat([['institution',institution], ['icon',iconID]]));
  const initial = signature();
  host.setCloseGuard(async () => signature() === initial || await confirmDiscardChanges('还有未保存的账户资料，确定放弃？'));
  form.elements.AccountName.focus();
}
