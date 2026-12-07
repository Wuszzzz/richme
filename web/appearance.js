'use strict';

const appearanceTextFonts={system:'-apple-system,BlinkMacSystemFont,"Segoe UI","Noto Sans CJK SC",sans-serif',pingfang:'"PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif',serif:'"Noto Serif CJK SC","Songti SC",serif',mono:'"SFMono-Regular",Consolas,"Noto Sans Mono",monospace'};
const appearanceNumberFonts={tabular:'"SFMono-Regular",Consolas,"Roboto Mono",monospace',system:'inherit',din:'"DIN Alternate","DIN Condensed","Arial",sans-serif'};
function appearanceUserID(){let id;try{id=state.user?.id}catch{}try{return id||sessionStorage.getItem('ledger_uid')||'guest'}catch{return id||'guest'}}
function appearanceKey(){return 'richme-appearance:'+appearanceUserID()}
function normalizeAppearance(value={}){return {mode:['light','dark','system'].includes(value?.mode)?value.mode:'light',colors:['income-green','income-red'].includes(value?.colors)?value.colors:'income-red',textFont:Object.hasOwn(appearanceTextFonts,value?.textFont)?value.textFont:'pingfang',numberFont:Object.hasOwn(appearanceNumberFonts,value?.numberFont)?value.numberFont:'system',icons:value?.icons===true}}
function appearancePreferences(){try{return normalizeAppearance(JSON.parse(localStorage.getItem(appearanceKey())||'null'))}catch{return normalizeAppearance()}}
function appearanceMode(preferences=appearancePreferences()){return preferences.mode==='system'?(window.matchMedia?.('(prefers-color-scheme: dark)').matches?'dark':'light'):preferences.mode}
function applyAppearance(preferences=appearancePreferences()){
 const p=normalizeAppearance(preferences),root=document.documentElement,mode=appearanceMode(p);
 root.dataset.theme=mode;root.dataset.amountColors=p.colors;root.dataset.transactionIcons=p.icons?'1':'0';root.style.setProperty('--font-text',appearanceTextFonts[p.textFont]);root.style.setProperty('--font-numeric',appearanceNumberFonts[p.numberFont]);
 const meta=document.querySelector('meta[name="theme-color"]');if(meta)meta.content=mode==='dark'?'#101722':'#f5f5f7';
 return p;
}
function appearanceTransactionColor(kind){const p=appearancePreferences(),dark=appearanceMode(p)==='dark',red=dark?'#f29389':'#df7469',green=dark?'#7bcca2':'#61bd7c';return (kind==='income')===(p.colors==='income-green')?green:red}
function transactionSubjectMark(row){
 if(!row.SubjectID)return '';const subject=(state.refs.Subject||[]).find(item=>item.SubjectID===row.SubjectID);if(!subject)return '';
 return '<span class="transaction-subject-icon" aria-hidden="true">'+esc(subjectIconText(subject))+'</span>';
}
function showAppearanceSettings(){
 const user=appearanceUserID(),token=state.token,current=appearancePreferences();let committed=false;
 dialog('外观设置','<p class="file-info">此设备上当前账号的显示习惯。可以先预览，保存后应用到各本账本；取消会恢复原外观。</p><div class="form-grid">'+select('appearance_mode','显示模式',[['light','浅色'],['dark','深色'],['system','跟随系统']].map(([value,name])=>opt(value,name,value===current.mode)).join(''))+select('appearance_colors','金额颜色',opt('income-red','红色收入 · 绿色支出（默认）',current.colors==='income-red')+opt('income-green','绿色收入 · 红色支出',current.colors==='income-green'))+select('appearance_text','文本字体',[['pingfang','苹方优先'],['system','系统默认'],['serif','衬线字体'],['mono','等宽字体']].map(([value,name])=>opt(value,name,value===current.textFont)).join(''))+select('appearance_numbers','交易金额字体',[['system','跟随文本'],['tabular','等宽数字'],['din','DIN Alternate 优先']].map(([value,name])=>opt(value,name,value===current.numberFont)).join(''))+'</div><label class="fund-check"><input name="appearance_icons" type="checkbox" '+(current.icons?'checked':'')+'> 交易明细显示收支项目图标</label><section class="appearance-preview"><span>外观预览</span><div><span>工资收入</span><b class="income-color appearance-number">+12,000.00</b></div><div><span>日常支出</span><b class="expense-color appearance-number">−128.50</b></div></section><p class="file-info">字体使用此设备已有字体；没有对应字体时使用系统替代。配色和图标只影响显示，账目与导出原值不变。</p>',()=>{
  if(appearanceUserID()!==user||state.token!==token)throw Error('登录账号已变化，请重新打开外观设置');
  const value=read();try{localStorage.setItem(appearanceKey(),JSON.stringify(value))}catch{throw Error('无法保存设备外观，请检查浏览器本地存储')}
  committed=true;applyAppearance(value);
 });
 const form=$('#modalForm'),modal=$('#modal');
 function read(){return normalizeAppearance({mode:form.elements.appearance_mode.value,colors:form.elements.appearance_colors.value,textFont:form.elements.appearance_text.value,numberFont:form.elements.appearance_numbers.value,icons:form.elements.appearance_icons.checked})}
 for(const input of form.querySelectorAll('input,select'))input.onchange=()=>applyAppearance(read());
 const restore=()=>{modal.removeEventListener('close',restore);if(!committed)applyAppearance()};modal.addEventListener('close',restore);state.recordCloseGuard=()=>true;$('#cancelModal').onclick=()=>modal.close();
}
applyAppearance();
const appearanceSystemMedia=window.matchMedia?.('(prefers-color-scheme: dark)'),appearanceSystemChange=()=>{if(appearancePreferences().mode==='system')applyAppearance()};if(appearanceSystemMedia?.addEventListener)appearanceSystemMedia.addEventListener('change',appearanceSystemChange);else appearanceSystemMedia?.addListener?.(appearanceSystemChange);
window.addEventListener('storage',event=>{if(event.key===appearanceKey())applyAppearance()});
