'use strict';

const returnButtonArrow='<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m11.5 5-5 5 5 5"/></svg>';
const returnButtonSelector='.return-button,.history-return-button,[data-memo-back],[data-account-create-cancel],[data-create-cancel],.record-mobile-back,#bookCreateBack,#bookDeleteBack,#creditBackPeriods,#templateBack,#templateFormBack,#templateRunsBack,#plannedAssetBack,#productCatalogCenter,#debtReplanBack,#debtHistoryBack';

function pageReturnHTML(id,destination,scope=''){
 return '<div class="page-return-bar"><button type="button" id="'+esc(id)+'" class="return-button" aria-label="'+esc('返回'+destination)+'">'+returnButtonArrow+'<span class="return-button-label">返回'+esc(destination)+'</span></button>'+(scope?'<span class="page-return-scope">'+esc(scope)+'</span>':'')+'</div>';
}
function createPageReturn(destination,scope,action){
 const bar=document.createElement('div');bar.className='page-return-bar';
 const button=document.createElement('button');button.type='button';button.className='return-button';
 button.innerHTML=returnButtonArrow;const label=document.createElement('span');label.className='return-button-label';label.textContent='返回'+destination;button.append(label);
 button.setAttribute('aria-label','返回'+destination);button.onclick=()=>Promise.resolve().then(action).catch(notice);bar.append(button);
 if(scope){const text=document.createElement('span');text.className='page-return-scope';text.textContent=scope;bar.append(text)}
 return bar;
}
function enhanceReturnButtons(root){
 const buttons=[...(root.matches?.(returnButtonSelector)?[root]:[]),...(root.querySelectorAll?.(returnButtonSelector)||[])];
 for(const button of buttons){
  if(button.tagName!=='BUTTON'||button.querySelector('.return-button-label')||button.closest?.('.picker-heading,.modal-head,.dialog-select-heading'))continue;
  const text=button.textContent.trim().replace(/^[‹←]\s*/, '');if(!text)continue;
  const label=document.createElement('span');label.className='return-button-label';label.textContent=text;
  button.classList.add('return-button');button.innerHTML=returnButtonArrow;button.append(label);
 }
}
const dialogDismissSelector='#modalClose,.picker-heading>button:not(.dialog-back-button),.dialog-select-heading>button';
const dialogDismissSVG='<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true"><path d="m6 6 12 12M18 6 6 18"/></svg>';
function enhanceDialogDismissButtons(root){
 const buttons=[...(root.matches?.(dialogDismissSelector)?[root]:[]),...(root.querySelectorAll?.(dialogDismissSelector)||[])];
 for(const button of buttons){
  if(button.dataset.dialogDismissReady||button.classList.contains('dialog-back-button'))continue;
  // Only the known heading controls are decorated. Their existing handlers remain intact.
  button.dataset.dialogDismissReady='1';button.classList.add('dialog-icon-button','dialog-dismiss-button');
  if(!button.getAttribute('aria-label'))button.setAttribute('aria-label','关闭');
  button.innerHTML=dialogDismissSVG;
 }
}
// Decorate only known navigation controls. Never infer navigation from user data.
if(typeof document!=='undefined'&&typeof MutationObserver!=='undefined'){
 enhanceReturnButtons(document);
 enhanceDialogDismissButtons(document);
 const observer=new MutationObserver(records=>{
  const roots=new Set();for(const record of records){
   if(record.target.nodeType===1&&record.target.matches?.(returnButtonSelector))roots.add(record.target);
   for(const node of record.addedNodes)if(node.nodeType===1)roots.add(node);
  }
  for(const root of roots){enhanceReturnButtons(root);enhanceDialogDismissButtons(root)}
 });
 observer.observe(document.body,{childList:true,subtree:true});
}
