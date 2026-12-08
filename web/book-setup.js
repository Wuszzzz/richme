'use strict';

const bookEmojiChoices = [
  ['📒','账本'],['📔','日记'],['💰','储蓄'],['🏠','家庭'],['👨‍👩‍👧‍👦','家人'],['🧑','个人'],['💑','两个人'],['🐱','猫咪'],
  ['🐶','狗狗'],['🍼','育儿'],['🎓','学习'],['💼','工作'],['🏪','小店'],['📈','投资'],['🏦','银行'],['🎯','目标'],
  ['✈️','旅行'],['🏖️','度假'],['🚗','汽车'],['🚲','骑行'],['🍜','餐饮'],['☕','咖啡'],['🛒','购物'],['🎁','礼物'],
  ['🎮','游戏'],['🎨','爱好'],['🎵','音乐'],['🏕️','露营'],['🏃','运动'],['🌱','成长'],['🌸','花开'],['⭐','星星'],
];
function bookEmoji(book){return book?.emoji||'📒'}
function bookDisplayName(book){return bookEmoji(book)+' '+(book?.name||'未命名账本')}
function bookEmojiPicker(selected){return '<div class="book-emoji-grid" role="group" aria-label="账本 emoji">'+bookEmojiChoices.map(([emoji,name])=>'<button type="button" data-book-emoji="'+esc(emoji)+'" aria-label="'+esc(name+' '+emoji)+'" aria-pressed="'+(emoji===selected)+'" title="'+esc(name)+'">'+esc(emoji)+'</button>').join('')+'</div>'}
function bookCreationValues(name,emoji,books){
  name=String(name).trim();
  if(!name||[...name].length>80||/[\u0000-\u001f\u007f]/.test(name))throw Error('请填写 1–80 个字的账本名称');
  if(!bookEmojiChoices.some(([value])=>value===emoji))throw Error('请选择一个账本 emoji');
  if(books.some(book=>book.name.trim().toLocaleLowerCase()===name.toLocaleLowerCase()))throw Error('你已有同名账本，请换一个更明确的名称');
  return {name,emoji,currency:'CNY'};
}

function openBookCreation(){
  let emoji='📒',stage='details',busy=false,request=null,sent=false,created=null;
  const user=state.user?.id,token=state.token;
  dialog('新建账本',
    '<ol class="book-setup-steps" aria-label="创建步骤"><li id="bookDetailsStep" aria-current="step"><span>1</span>基本信息</li><li id="bookReviewStep"><span>2</span>确认创建</li></ol>'+
    '<section id="bookDetails"><div class="book-setup-intro"><span id="bookEmojiPreview" class="book-cover-emoji">📒</span><div><h3>开始一本新的账本</h3><p>为不同的生活安排，留一份独立的记录。</p></div></div>'+
    '<label class="book-name-label" for="newBookName">账本名称 <span>必填</span></label><input id="newBookName" name="book_name" required maxlength="80" autocomplete="off" placeholder="例如：家庭日常、旅行计划" aria-describedby="bookNameHint"><p id="bookNameHint" class="book-field-hint">起一个容易区分的名字，避免和已有账本重名。</p>'+
    '<div class="book-emoji-heading"><h4>选择一个 emoji</h4><span>显示在账本名称旁</span></div>'+bookEmojiPicker(emoji)+
    '<div class="book-base-currency"><span>本位币</span><strong>人民币 · CNY</strong></div><p class="book-field-hint">当前新账本以人民币开始；其他币种账户可在账本内添加。</p></section>'+
    '<section id="bookReview" class="hidden"><div class="book-setup-intro"><span id="bookReviewEmoji" class="book-cover-emoji"></span><div><h3>确认这本账本的信息</h3><p>确认后，我们会为你建立独立的账本。</p></div></div><div class="book-review-card"><strong id="bookReviewName"></strong><dl><div><dt>本位币</dt><dd>人民币 · CNY</dd></div><div><dt>初始成员</dt><dd>仅你自己</dd></div><div><dt>初始收支项</dt><dd>21 大类 · 191 项（含图标）</dd></div><div><dt>账目记录</dt><dd>与其他账本独立</dd></div></dl></div><p class="book-review-note">创建后，你可以添加账户、开始记账；需要一起记录时，再邀请成员。</p><label class="book-confirm-check"><input id="bookCreateConsent" type="checkbox" required disabled><span>我已核对以上信息，确认新建这本账本。</span></label></section>',()=>{});
  $('#modal').classList.add('book-setup-dialog');
  const form=$('#modalForm'),name=form.querySelector('#newBookName'),consent=form.querySelector('#bookCreateConsent');
  const valid=()=>form.isConnected&&$('#modalForm')===form&&state.user?.id===user&&state.token===token;
  const footer=form.querySelector('.modal-buttons');
  footer.innerHTML='<button type="button" id="bookCreateCancel">取消</button><button type="button" id="bookCreateBack" class="hidden">返回修改</button><button type="submit" id="bookCreateNext" class="primary">下一步：确认信息</button>';
  const next=form.querySelector('#bookCreateNext'),back=form.querySelector('#bookCreateBack'),cancel=form.querySelector('#bookCreateCancel');
  const draw=()=>{
    const review=stage==='review';
    form.querySelector('#bookDetails').classList.toggle('hidden',review);form.querySelector('#bookReview').classList.toggle('hidden',!review);
    form.querySelector('#bookDetailsStep').setAttribute('aria-current',review?'false':'step');form.querySelector('#bookReviewStep').setAttribute('aria-current',review?'step':'false');
    consent.disabled=!review||busy;back.classList.toggle('hidden',!review);back.disabled=busy||sent||!!created;
    name.disabled=review||busy;cancel.disabled=busy;next.disabled=busy;
    next.textContent=busy?(created?'正在打开账本…':'正在创建…'):created?'打开已创建的账本':review?'确认创建账本':'下一步：确认信息';
    form.querySelectorAll('[data-book-emoji]').forEach(button=>{button.disabled=busy;button.setAttribute('aria-pressed',String(button.dataset.bookEmoji===emoji))});
  };
  form.querySelectorAll('[data-book-emoji]').forEach(button=>button.onclick=()=>{if(busy||stage!=='details')return;emoji=button.dataset.bookEmoji;form.querySelector('#bookEmojiPreview').textContent=emoji;draw()});
  cancel.onclick=()=>requestModalClose();
  back.onclick=()=>{if(busy||sent||created)return;stage='details';request=null;consent.checked=false;$('#modalError').textContent='';draw();name.focus()};
  state.recordCloseGuard=()=>!busy&&(created||!name.value.trim()&&emoji==='📒'||confirmDiscardChanges('还有未完成的账本信息，确定放弃这次创建？'));
  form.onsubmit=async event=>{
    event.preventDefault();if(busy||!valid())return;$('#modalError').textContent='';
    try{
      if(stage==='details'){
        const draft=bookCreationValues(name.value,emoji,state.books||[]);name.value=draft.name;
        form.querySelector('#bookReviewName').textContent=draft.name;form.querySelector('#bookReviewEmoji').textContent=draft.emoji;
        request={...draft,request_id:crypto.randomUUID()};stage='review';draw();next.focus();return;
      }
      if(!consent.checked)throw Error('请先核对信息并勾选确认');
      if(navigator.onLine===false&&!created)throw Error('新建账本需要联网，请连接后重试');
      busy=true;state.recordBusy=true;draw();
      if(!created){sent=true;created=await api('/full/books','POST',request)}
      if(!valid())return;
      await loadBooks(created.id);
      if(!valid())return;
      if(state.book?.id!==created.id||state.bookLoadError)throw Error('账本已创建，读取暂时失败，请点击“打开已创建的账本”重试。');
      state.recordCloseGuard=null;$('#modal').close();notice('已创建 '+bookDisplayName(created));
    }catch(error){
      if(!valid())return;
      if(!created&&error.status>=400&&error.status<500)sent=false;
      $('#modalError').textContent=error.message;
    }finally{if(valid()){busy=false;state.recordBusy=false;draw()}}
  };
  draw();name.focus();
}

async function showBookProfile(){
  const context=bookReadContext(),profile=await api(context.root+'/book-profile');if(!context.current())return;
  let emoji=profile.emoji||'📒';
  dialog('账本信息','<div class="book-setup-intro"><span id="bookProfileEmoji" class="book-cover-emoji">'+esc(emoji)+'</span><div><h3>'+esc(profile.name)+'</h3><p>本位币 '+esc(profile.currency)+' · '+(state.book.role==='owner'?'账本所有者':'仅所有者可修改')+'</p></div></div>'+bookEmojiPicker(emoji),async()=>{
    if(!context.current())throw Error('账本已切换，请重新打开');
    if(state.book.role!=='owner')throw Error('仅账本所有者可修改');
    await api(context.root+'/book-profile','PUT',{emoji,revision:profile.profile_revision});await loadBooks(profile.id);
  });
  $('#modal').classList.add('book-setup-dialog');const form=$('#modalForm');
  form.querySelectorAll('[data-book-emoji]').forEach(button=>{button.disabled=state.book.role!=='owner';button.onclick=()=>{emoji=button.dataset.bookEmoji;form.querySelector('#bookProfileEmoji').textContent=emoji;form.querySelectorAll('[data-book-emoji]').forEach(b=>b.setAttribute('aria-pressed',String(b===button)))}});
  if(state.book.role!=='owner')lifeCloseOnly();
}
