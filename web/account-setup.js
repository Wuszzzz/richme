'use strict';

const simpleAccountTypes = new Set([1, 2, 3, 21]);

function showAccountTypePicker() {
  if (!writable()) return notice('当前账本权限为只读');
  const common = [2, 1, 3, 21];
  const descriptions = {2:'储蓄卡、工资卡', 1:'钱包、备用现金', 3:'信用卡与待还款', 21:'微信、支付宝等'};
  const types = (state.refs.AccountType || []).filter(t => t.AccountTypeID > 0);
  const choice = t => `<button type="button" class="account-type-choice" data-create-account-type="${t.AccountTypeID}"><span class="account-type-symbol">${accountLogo({AccountTypeID:t.AccountTypeID})}</span><span><b>${esc(t.AccountTypeName)}</b><small>${esc(descriptions[t.AccountTypeID] || '管理' + t.AccountTypeName + '账户')}</small></span><span class="account-type-arrow">›</span></button>`;
  dialog('添加账户', '<p class="account-form-intro">选择你要记录的账户类型</p><div class="account-type-grid">' + common.map(id => types.find(t => t.AccountTypeID === id)).filter(Boolean).map(choice).join('') + '</div><details class="other-account-types"><summary>投资、借贷与其他账户</summary><div class="account-type-grid">' + types.filter(t => !common.includes(t.AccountTypeID)).map(choice).join('') + '</div></details>', async () => {});
  $('#modal').classList.add('account-setup-dialog');
  $('.modal-buttons').innerHTML = '<button type="button" id="cancelAccountTypes">取消</button>';
  $('#cancelAccountTypes').onclick = () => $('#modal').close();
  $('#modalForm').onsubmit = e => e.preventDefault();
  document.querySelectorAll('[data-create-account-type]').forEach(button => button.onclick = () => {
    const type = Number(button.dataset.createAccountType);
    if (simpleAccountTypes.has(type)) showAccountSetup(null, type).catch(notice);
    else if(type===13)showInsuranceTypePicker();
    else catalogForm(state.objects.find(o => o.name === 'Account'), null, {raw:true, defaultType:type}).catch(notice);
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
  const online = type === 21, title = online ? '选择支付工具' : '选择银行';
  let icons = accountIconLibrary.icons.filter(i => i.group === (online ? 2 : 1));
  if (type === 2) icons = icons.filter(i => !i.name.includes('信用卡'));
  picker.innerHTML = '<div class="picker-heading"><h2>' + title + '</h2><button type="button" id="closeInstitution" aria-label="关闭选择">×</button></div><input id="institutionSearch" type="search" aria-label="搜索' + (online?'支付工具':'银行') + '" placeholder="输入名称或简称，如招商、招行、CMB" autocomplete="off"><div id="institutionResults" class="institution-results" role="listbox" aria-label="' + title + '"></div><button type="button" id="useCustomInstitution" class="custom-institution hidden"></button>';
  const pick = value => {picker.close(); onPick(value); origin?.focus()};
  const search = $('#institutionSearch');
  function draw() {
    const term = search.value.trim().toLowerCase();
    const rows = icons.filter(i => !term || (i.name + ' ' + i.pinyin + ' ' + (bankAliases[i.name] || '')).toLowerCase().includes(term));
    $('#institutionResults').innerHTML = rows.map(i => `<button type="button" role="option" aria-selected="${i.id === selected}" class="institution-option" data-institution-icon="${esc(i.id)}"><img src="${esc(i.url)}" alt=""><span>${esc(i.name)}</span>${i.id === selected?'<span class="institution-check">✓</span>':''}</button>`).join('') || '<div class="empty">没有找到匹配的' + (online?'支付工具':'银行') + '</div>';
    document.querySelectorAll('[data-institution-icon]').forEach(button => button.onclick = () => pick(accountIconsByID.get(button.dataset.institutionIcon)));
    const custom = $('#useCustomInstitution');
    custom.classList.toggle('hidden', !term);
    custom.textContent = '使用名称“' + search.value.trim() + '”';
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
  const bankField = isCard || online ? '<div class="account-institution-field"><span>' + (online?'支付工具':'所属银行') + '</span><button type="button" id="chooseInstitution" class="institution-trigger"><span id="setupInstitutionLogo"></span><span id="setupInstitutionName"></span><span>⌄</span></button></div>' : '';
  const balanceField = account ? '<p class="account-form-help">账户资料修改不会改变余额。需要调整余额时，请在账户流水中选择“余额调整”。</p>' : '<div class="account-balance-section"><h3>' + (credit?'目前需要还多少':'账户里现在有多少') + '</h3><div class="form-grid">' + input('opening_balance', credit?'当前待还金额':'当前余额', '0', 'type="number" step="0.01" inputmode="decimal" ' + (credit?'min="0" ':'') + 'required') + input('opening_date', '余额日期', today(), 'type="date" required') + '</div><p class="account-form-help">用于建立初始余额，不计入收入或支出。</p></div>';
  const creditFields = credit ? '<div class="form-grid">' + input('credit_limit', '信用额度（选填）', card?.Amount || '', 'type="number" min="0" step="0.01" inputmode="decimal"') + input('repayment_day', '每月还款日（选填）', card?.RepayDate || '', 'type="number" min="1" max="31" step="1"') + '</div>' : '';
  const host=mountAccountForm(options,account?'编辑' + typeName:'添加' + typeName, '<p class="account-form-intro">' + (account?'更新名称、银行和卡片资料。':'把账户加进账本，收支和余额就有了去处。') + '</p>' + bankField + input('AccountName', '账户名称', account?.AccountName || '', 'required maxlength="100" autocomplete="off" placeholder="如：招商工资卡"') + '<div class="form-grid">' + select('Currency', '币种', currencyOptions) + (isCard ? input('CardNo', '卡号或后四位（选填）', card?.CardNo || '', 'inputmode="numeric" maxlength="40" autocomplete="off" placeholder="可只填写后四位"') : select('AccountGroupID', '账户分组（选填）', groupOptions)) + '</div>' + balanceField + '<details class="account-optional-fields"><summary>更多设置</summary>' + creditFields + (isCard?select('AccountGroupID', '账户分组（选填）', groupOptions):'') + basicAccountExtras(account)+'<label>备注<textarea name="Remark" maxlength="2000" rows="2" placeholder="给这个账户加点说明">' + esc(account?.Remark || '') + '</textarea></label></details>', async form => {
    if (!context.current()) throw Error('账本已切换，请重新添加账户');
    const name = String(form.get('AccountName') || '').trim();
    if (!name) throw Error('请填写账户名称');
    if (isCard && !institution) throw Error('请先选择所属银行');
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
    find('#setupInstitutionName').textContent = institution || (online?'选择微信、支付宝等':'请选择所属银行');
    find('#chooseInstitution').classList.toggle('unselected', !institution);
    find('#chooseInstitution').setAttribute('aria-label', (online?'选择支付工具':'选择银行') + (institution?'：' + institution:''));
  }
  drawInstitution();
  if (find('#chooseInstitution')) find('#chooseInstitution').onclick = () => showInstitutionPicker(type, iconID, icon => {
    const previous = institution;
    institution = icon.name.replace(/信用卡$/, '');
    iconID = icon.id || ''; extension = icon.extension || '';
    if (!form.elements.AccountName.value.trim() || form.elements.AccountName.value === previous || form.elements.AccountName.value === previous + '信用卡') {form.elements.AccountName.value = institution + (credit?'信用卡':'');if(!pinyinEdited)form.elements.AccountNamePY.value=''}
    drawInstitution();
  }, find('#chooseInstitution'));
  const signature = () => JSON.stringify([...new FormData(form)].concat([['institution',institution], ['icon',iconID]]));
  const initial = signature();
  host.setCloseGuard(async () => signature() === initial || await confirmDiscardChanges('还有未保存的账户资料，确定放弃？'));
  form.elements.AccountName.focus();
}
