'use strict';

// Native dialog backdrops block clicks, but do not lock document scrolling.
// One lock covers the whole dialog stack, including nested pickers and popovers.
(() => {
  const root=document.documentElement,body=document.body;
  const selector='dialog[open],.record-popup-root';
  let layers=[],saved=null,touch=null;

  const containsLayer=node=>node.nodeType===1&&(node.matches('dialog,.record-popup-root')||node.querySelector('dialog,.record-popup-root'));
  function reconcile(records=[]){
    const current=[...document.querySelectorAll(selector)];
    layers=layers.filter(layer=>current.includes(layer));
    for(const record of records){
      if(record.type==='attributes'&&current.includes(record.target)){
        layers=layers.filter(layer=>layer!==record.target);layers.push(record.target);
      }
    }
    for(const layer of current)if(!layers.includes(layer))layers.push(layer);
    if(layers.length&&!saved){
      saved={x:window.scrollX,y:window.scrollY,top:body.style.getPropertyValue('--modal-scroll-top'),left:body.style.getPropertyValue('--modal-scroll-left')};
      const gutter=Math.max(0,window.innerWidth-root.clientWidth);
      if(gutter)root.classList.add('modal-scroll-gutter');
      body.style.setProperty('--modal-scroll-top',-saved.y+'px');
      body.style.setProperty('--modal-scroll-left',-saved.x+'px');
      root.classList.add('modal-scroll-locked');
    }else if(!layers.length&&saved){
      const previous=saved;saved=null;touch=null;
      root.classList.remove('modal-scroll-locked','modal-scroll-gutter');
      for(const [name,value] of [['--modal-scroll-top',previous.top],['--modal-scroll-left',previous.left]]){
        if(value)body.style.setProperty(name,value);else body.style.removeProperty(name);
      }
      window.scrollTo({left:previous.x,top:previous.y,behavior:'instant'});
    }
  }

  function canScroll(event,dx,dy){
    const layer=layers.at(-1),path=event.composedPath();
    if(!layer||!path.includes(layer))return false;
    const horizontal=Math.abs(dx)>Math.abs(dy),delta=horizontal?dx:dy;
    if(!delta)return true;
    for(const node of path){
      if(node.nodeType===1){
        const style=getComputedStyle(node),overflow=horizontal?style.overflowX:style.overflowY;
        const position=horizontal?node.scrollLeft:node.scrollTop;
        const maximum=horizontal?node.scrollWidth-node.clientWidth:node.scrollHeight-node.clientHeight;
        if(/auto|scroll|overlay/.test(overflow)&&maximum>1&&(delta<0?position>0:position<maximum-1))return true;
      }
      if(node===layer)break;
    }
    return false;
  }

  document.addEventListener('wheel',event=>{
    if(saved&&!event.ctrlKey&&!canScroll(event,event.deltaX,event.deltaY))event.preventDefault();
  },{capture:true,passive:false});
  document.addEventListener('touchstart',event=>{
    touch=event.touches.length===1?{x:event.touches[0].clientX,y:event.touches[0].clientY}:null;
  },{capture:true,passive:true});
  document.addEventListener('touchmove',event=>{
    if(!saved||!touch||event.touches.length!==1)return;
    const next={x:event.touches[0].clientX,y:event.touches[0].clientY};
    if(!canScroll(event,touch.x-next.x,touch.y-next.y))event.preventDefault();
    touch=next;
  },{capture:true,passive:false});
  document.addEventListener('touchend',()=>{touch=null},{capture:true,passive:true});
  document.addEventListener('touchcancel',()=>{touch=null},{capture:true,passive:true});
  document.addEventListener('close',()=>reconcile(),true);
  const observer=new MutationObserver(records=>{
    if(records.some(record=>record.type==='attributes'||[...record.addedNodes,...record.removedNodes].some(containsLayer)))reconcile(records);
  });
  observer.observe(body,{subtree:true,childList:true,attributes:true,attributeFilter:['open']});
  reconcile();
})();
