'use strict';

// Keep the original select as the form's source of truth, including validation.
const dialogSelectControls=new WeakMap();
function releaseDialogSelect(source){
 const control=dialogSelectControls.get(source);if(!control)return;
 control.destroy();dialogSelectControls.delete(source);
}
function enhanceDialogSelects(root){
 if(!root?.closest?.('#modal,.account-create-dialog'))return;
 for(const source of root.querySelectorAll('select')){
  if(source.multiple||source.size>1||source.hidden||source.classList.contains('hidden')||source.classList.contains('choice-source')||source.dataset.pickerReady)continue;
  const existing=dialogSelectControls.get(source);if(existing){existing.update();continue}
  const label=source.getAttribute('aria-label')||source.labels?.[0]?.childNodes[0]?.textContent?.trim()||'请选择';
  const button=document.createElement('button');button.type='button';button.className='dialog-select-button';
  button.setAttribute('aria-label',label);button.setAttribute('aria-haspopup','dialog');button.setAttribute('aria-expanded','false');
  const oldTabIndex=source.getAttribute('tabindex'),oldHidden=source.getAttribute('aria-hidden');
  source.classList.add('dialog-select-source');source.tabIndex=-1;source.setAttribute('aria-hidden','true');source.after(button);
  let picker=null;
  const update=()=>{
   const selected=source.selectedOptions[0],text=selected?.textContent||source.options[0]?.textContent||'请选择';
   button.replaceChildren();const value=document.createElement('span');value.textContent=source.hasAttribute('data-select-code')&&source.value?source.value:text;button.title=text;
   const chevron=document.createElement('span');chevron.className='dialog-select-chevron';chevron.setAttribute('aria-hidden','true');
   button.append(value,chevron);button.disabled=source.disabled;button.classList.toggle('unselected',!source.value);
   if(source.validity.valid)button.removeAttribute('aria-invalid');
  };
  const invalid=event=>{
   event.preventDefault();source.closest('details')?.setAttribute('open','');button.setAttribute('aria-invalid','true');button.focus();
   const error=source.closest('dialog')?.querySelector('#modalError,.account-create-error');if(error)error.textContent='请选择'+label;
  };
  const open=()=>{
   if(source.disabled||!source.isConnected||picker?.open)return;
   update();const context=bookReadContext();picker=document.createElement('dialog');picker.className='dialog-select-picker';
   const titleID='select-title-'+crypto.randomUUID();picker.setAttribute('aria-labelledby',titleID);
   const heading=document.createElement('div');heading.className='dialog-select-heading';
   const title=document.createElement('h2');title.id=titleID;title.textContent=label;
   const close=document.createElement('button');close.type='button';close.textContent='✕';close.setAttribute('aria-label','关闭选择');heading.append(title,close);
   const search=document.createElement('input');search.type='search';search.className='dialog-select-search';search.placeholder='搜索选项';search.setAttribute('aria-label','搜索'+label);search.autocomplete='off';search.hidden=source.options.length<=8;
   const list=document.createElement('div');list.className='dialog-select-options';list.setAttribute('role','listbox');list.setAttribute('aria-label',label);
   const count=document.createElement('p');count.className='dialog-select-count';
   picker.append(heading,search,list,count);document.body.append(picker);const menu=picker;
   const current=()=>source.isConnected&&source.closest('dialog')?.open&&context.current();
   const finish=()=>menu.close();close.onclick=finish;
   const draw=()=>{
    if(!current())return finish();
    const term=search.value.trim().normalize('NFKC').toLowerCase();
    const matches=[...source.options].map((option,index)=>({option,index})).filter(({option})=>!option.hidden&&!option.parentElement.hidden&&(option.textContent+' '+(option.parentElement.label||'')).normalize('NFKC').toLowerCase().includes(term));
    list.replaceChildren();let previousGroup=null;
    for(const {option,index} of matches.slice(0,100)){
     const group=option.parentElement.tagName==='OPTGROUP'?option.parentElement:null;
     if(group&&group!==previousGroup){const caption=document.createElement('p');caption.className='dialog-select-group';caption.textContent=group.label;list.append(caption)}previousGroup=group;
     const choice=document.createElement('button');choice.type='button';choice.className='dialog-select-option';choice.setAttribute('role','option');choice.setAttribute('aria-selected',String(index===source.selectedIndex));choice.disabled=option.disabled||!!group?.disabled;
     const text=document.createElement('span');text.textContent=option.textContent;const check=document.createElement('span');check.className='dialog-select-check';check.setAttribute('aria-hidden','true');check.textContent=index===source.selectedIndex?'✓':'';choice.append(text,check);
     choice.onclick=()=>{if(!current()||source.disabled)return finish();const changed=source.selectedIndex!==index;source.selectedIndex=index;if(changed){source.dispatchEvent(new Event('input',{bubbles:true}));source.dispatchEvent(new Event('change',{bubbles:true}))}update();finish()};list.append(choice);
    }
    if(!matches.length){const empty=document.createElement('p');empty.className='dialog-select-empty';empty.textContent='没有找到匹配项';list.append(empty)}
    count.hidden=matches.length<=100;count.textContent='显示前 100 项，共 '+matches.length+' 项，请输入名称缩小范围';
   };
   search.oninput=draw;
   picker.addEventListener('keydown',event=>{
    const choices=[...list.querySelectorAll('button:not(:disabled)')];let index=choices.indexOf(document.activeElement);
    if(['ArrowDown','ArrowUp','Home','End'].includes(event.key)&&choices.length){
     if((event.key==='Home'||event.key==='End')&&document.activeElement===search)return;
     event.preventDefault();index=event.key==='Home'?0:event.key==='End'?choices.length-1:index<0?(event.key==='ArrowUp'?choices.length-1:0):(index+(event.key==='ArrowUp'?-1:1)+choices.length)%choices.length;choices[index].focus();
    }else if(event.key==='Enter'&&document.activeElement===search){event.preventDefault();choices[0]?.click()}
   });
   picker.addEventListener('click',event=>{if(event.target!==picker)return;const box=picker.getBoundingClientRect();if(event.clientX<box.left||event.clientX>box.right||event.clientY<box.top||event.clientY>box.bottom)finish()});
   const parent=source.closest('dialog');parent.addEventListener('close',finish,{once:true});
   picker.addEventListener('close',()=>{parent.removeEventListener('close',finish);menu.remove();if(picker===menu){picker=null;button.setAttribute('aria-expanded','false');if(current())button.focus()}},{once:true});
   draw();button.setAttribute('aria-expanded','true');menu.showModal();
   if(!search.hidden)search.focus();else(list.querySelector('[aria-selected="true"]:not(:disabled)')||list.querySelector('button:not(:disabled)')||close).focus();
  };
  button.onclick=open;button.onkeydown=event=>{if(event.key==='ArrowDown'||event.key==='ArrowUp'){event.preventDefault();open()}};
  source.addEventListener('change',update);source.addEventListener('invalid',invalid);
  const observer=new MutationObserver(()=>{update();if(picker?.open)picker.close()});observer.observe(source,{attributes:true,childList:true,subtree:true,characterData:true});
  dialogSelectControls.set(source,{update,destroy(){observer.disconnect();picker?.close();source.removeEventListener('change',update);source.removeEventListener('invalid',invalid);source.classList.remove('dialog-select-source');if(oldTabIndex==null)source.removeAttribute('tabindex');else source.setAttribute('tabindex',oldTabIndex);if(oldHidden==null)source.removeAttribute('aria-hidden');else source.setAttribute('aria-hidden',oldHidden);button.remove()}});update();
 }
}
