'use strict';
const subjectEmojiChoices=['💸','💰','🍜','☕','🛒','🚗','🏠','📱','🎮','🎁','🎓','🏥','🐱','✈️','💼','🏦','📈','🤝','💳','📜','🧾','🌱','⭐','❤️'];
function subjectEmojiFields(symbol='',enabled=true){return '<div class="subject-emoji-editor"><label>Emoji 图标<input name="symbol" value="'+esc(symbol)+'" maxlength="32" placeholder="选择下方图标，或输入自己的 emoji" aria-label="项目 emoji"></label><div class="subject-emoji-grid" role="group" aria-label="选择收支项目 emoji">'+subjectEmojiChoices.map(emoji=>'<button type="button" data-subject-emoji="'+esc(emoji)+'" aria-label="图标 '+esc(emoji)+'" aria-pressed="'+(enabled&&symbol===emoji)+'">'+esc(emoji)+'</button>').join('')+'</div><label class="fund-check"><input name="use_symbol" type="checkbox" '+(enabled&&symbol?'checked':'')+'> 显示 emoji 图标</label></div>'}
function bindSubjectEmojiPicker(form){
 const input=form.elements.symbol,enabled=form.elements.use_symbol;if(!input||!enabled)return;
 const draw=()=>form.querySelectorAll('[data-subject-emoji]').forEach(button=>button.setAttribute('aria-pressed',String(enabled.checked&&button.dataset.subjectEmoji===input.value)));
 form.querySelectorAll('[data-subject-emoji]').forEach(button=>button.onclick=()=>{input.value=button.dataset.subjectEmoji;enabled.checked=true;draw();input.dispatchEvent(new Event('input',{bubbles:true}))});
 input.addEventListener('input',()=>{enabled.checked=!!input.value.trim();draw()});enabled.addEventListener('change',draw);
}
