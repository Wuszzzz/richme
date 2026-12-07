'use strict';

let bookSwitcherEvents = null;

function closeBookSwitcher(restoreFocus=false){
  const trigger=$('#bookSwitchTrigger'),menu=$('#bookSwitchMenu');
  if(!trigger||!menu)return;
  menu.hidden=true;trigger.setAttribute('aria-expanded','false');
  bookSwitcherEvents?.abort();bookSwitcherEvents=null;
  if(restoreFocus)trigger.focus();
}

function bookSwitcherItems(){return [...$('#bookSwitchMenu').querySelectorAll('[role^="menuitem"]:not(:disabled)')]}

function openBookSwitcher(last=false){
  const root=$('#bookSwitcher'),trigger=$('#bookSwitchTrigger'),menu=$('#bookSwitchMenu');
  if(!root||!trigger||!menu)return;
  if(!menu.hidden){closeBookSwitcher(true);return}
  renderBookSwitcher();menu.hidden=false;trigger.setAttribute('aria-expanded','true');
  bookSwitcherEvents=new AbortController();const signal=bookSwitcherEvents.signal;
  document.addEventListener('pointerdown',event=>{if(!root.contains(event.target))closeBookSwitcher()},{capture:true,signal});
  document.addEventListener('keydown',event=>{
    if(event.key==='Escape'){event.preventDefault();event.stopPropagation();closeBookSwitcher(true)}
    else if(event.key==='Tab')closeBookSwitcher(true);
  },{capture:true,signal});
  window.addEventListener('resize',()=>closeBookSwitcher(),{signal});
  const items=bookSwitcherItems(),current=menu.querySelector('[aria-checked="true"]');
  (last?items.at(-1):current||items[0])?.focus();
}

function renderBookSwitcher(){
  const trigger=$('#bookSwitchTrigger'),menu=$('#bookSwitchMenu');if(!trigger||!menu)return;
  const book=state.book,books=state.books||[];
  $('#bookSwitchEmoji').textContent=bookEmoji(book);$('#bookSwitchName').textContent=book?.name||'选择账本';
  trigger.setAttribute('aria-label','切换账本'+(book?'，当前：'+book.name:''));trigger.title=book?.name||'切换账本';
  $('#bookSwitchCount').textContent=books.length+' 本';
  $('#bookSwitchOptions').innerHTML=books.map(item=>{
    const selected=item.id===book?.id,role=({owner:'账本所有者',editor:'共同记账',viewer:'只读成员'})[item.role]||'账本成员';
    return '<button type="button" role="menuitemradio" tabindex="-1" aria-checked="'+selected+'" data-switch-book="'+esc(item.id)+'"><span class="book-switch-row-emoji">'+esc(bookEmoji(item))+'</span><span class="book-switch-row-label"><b>'+esc(item.name)+'</b><small>'+esc(role)+'<span>·</span>'+esc(item.currency||'CNY')+'</small></span><span class="book-switch-check" aria-hidden="true">'+(selected?'<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m4 10 4 4 8-8"/></svg>':'')+'</span></button>';
  }).join('')||'<p class="book-switch-empty">还没有账本，先创建一本吧。</p>';
  trigger.onclick=()=>openBookSwitcher();
  trigger.onkeydown=event=>{if(['ArrowDown','ArrowUp'].includes(event.key)){event.preventDefault();openBookSwitcher(event.key==='ArrowUp')}};
  $('#bookSwitchOptions').onclick=async event=>{
    const row=event.target.closest('[data-switch-book]');if(!row)return;
    const id=row.dataset.switchBook;if(!state.books?.some(item=>item.id===id))return;
    closeBookSwitcher(true);if(id===state.book?.id)return;
    try{if(typeof appRouteCanLeave==='function'&&!await appRouteCanLeave())return;await loadBooks(id)}catch(error){notice(error)}
  };
  $('#bookSwitchCreate').onclick=()=>{closeBookSwitcher(true);newBook()};
  menu.onkeydown=event=>{
    if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key))return;
    event.preventDefault();event.stopPropagation();const items=bookSwitcherItems();if(!items.length)return;
    const index=items.indexOf(document.activeElement),next=event.key==='Home'?0:event.key==='End'?items.length-1:(index+(event.key==='ArrowDown'?1:-1)+items.length)%items.length;
    items[next].focus();
  };
}
