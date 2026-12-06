'use strict';

async function offlinePriceHistory(path){
 const match=path.match(/^(\/books\/([^/]+)\/native)\/(?:funds\/([^/]+)\/nav-history|prices\/([^/]+)\/([^/]+)\/history)(?:\?(.*))?$/);
 if(!match)return;
 const query=new URLSearchParams(match[6]||''),start=query.get('start')||'',end=query.get('end')||'',fund=!!match[3],family=fund?'fund':match[4],id=decodeURIComponent(match[3]||match[5]),workspace=match[1]+(fund?'/funds/'+encodeURIComponent(id)+'/nav-workspace':'/prices/'+family+'/'+encodeURIComponent(id)+'/workspace'),user=offlineUser(),cached=await localRecords('reads','get',user+':'+workspace),snapshot=await localRecords('snapshots','get',user+':'+match[2]);
 if(start&&!priceChartDate(start)||end&&!priceChartDate(end)||start&&end&&start>end)throw Error('日期范围无效');
 const exact=await localRecords('reads','get',user+':'+path),latest=Math.max(Number(cached?.at||0),Number(snapshot?.at||0)),table=fund?'FundPrice':offlineInvestmentDefinition(family)?.[2],pending=(await pendingRecords()).some(row=>row.path.startsWith(match[1]+'/catalog/'+table));
 if(exact&&!pending&&Number(exact.at||0)>=latest)return {...await offlineCachedValue(path,exact),offline:true};
 let data;
 if(cached&&(!snapshot||Number(cached.at||0)>Number(snapshot.at||0)))data=await applyOfflineOperation(workspace,cached.data);
 else if(snapshot)data=await readOfflineSnapshot(workspace);
 else if(cached)data=await applyOfflineOperation(workspace,cached.data);
 if(!data){if(snapshot){const definition=fund?['Fund','FundID']:offlineInvestmentDefinition(family),table=definition&&snapshot.data.objects?.[definition[0]];if(table&&table.total===table.rows.length&&!table.rows.some(row=>row[definition[1]]===id))throw offlineMissingRecord()}if(pending)throw Error('本机价格有待同步修改，请联网核对后再查看曲线。');return}
 const relevant=data.rows.filter(row=>(!start||row.ChangeDate>=start)&&(!end||row.ChangeDate<=end));
 if(relevant.some(row=>row.effective==null||row.pending))throw Error('这个范围有待同步价格或尚未核对的重复日期，请联网核对历史记录后再看曲线。');
 const rows=relevant.filter(row=>Number(row.effective)===1).map(row=>({date:row.ChangeDate,price:row.Price,...(family==='crypto'?{quote_currency:row.CurrencyCode||''}:{})})).sort((a,b)=>a.date.localeCompare(b.date));
 return {rows,kind:fund?'published':'price',source:'已下载并核对的账本历史记录',offline:true};
}
