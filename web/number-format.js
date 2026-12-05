'use strict';
const displayNumberFormatters=new Map();
function numberGroupSize(){return typeof viewPreferences==='function'&&viewPreferences().numberGrouping===4?4:3}
function groupNumberText(text,size=numberGroupSize()){
 const match=String(text).match(/^([+-]?)(\d+)(\.\d+)?$/);if(!match)return String(text);
 const grouped=match[2].replace(size===4?/\B(?=(\d{4})+(?!\d))/g:/\B(?=(\d{3})+(?!\d))/g,',');
 return match[1]+grouped+(match[3]||'');
}
function formatDisplayNumber(value,minimum=0,maximum=8,grouping=numberGroupSize()){
 if(value==null||!Number.isFinite(Number(value)))return '—';
 const key=minimum+':'+maximum;let formatter=displayNumberFormatters.get(key);
 if(!formatter){formatter=new Intl.NumberFormat('zh-CN',{useGrouping:false,minimumFractionDigits:minimum,maximumFractionDigits:maximum});displayNumberFormatters.set(key,formatter)}
 return groupNumberText(formatter.format(Number(value)),grouping);
}
