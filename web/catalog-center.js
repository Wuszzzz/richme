'use strict';
const catalogCenterEntries=[
 ['Bond','证券资料','股票、场内基金与证券价格'],['Fund','基金资料','货币基金、开放式基金与历史净值'],
 ['BankProduct','理财产品','各账户共用的理财产品'],['MetalProduct','贵金属资料','分类、单位与历史价格'],
 ['DebentureProduct','债券资料','代码、名称与每份面值'],['Crypto','数字货币','数量精度、报价代码与价格'],
 ['ProductFutures','期货资料','品种、乘数、保证金与手续费'],['Sku','物品资料','分类、币种、单位与估价']
];
const additionalCatalogDefinitions={
 ProductFutures:{table:'ProductFutures',key:'ProductFuturesID',name:'ProductFuturesName',code:'ProductFuturesCode',title:'期货品种'},
 Sku:{table:'Sku',key:'SkuID',name:'SkuName',code:'SkuName',title:'物品',item:true,noCode:true}
};
function additionalCatalogType(table,row){return table==='ProductFutures'?String(row.ProductFuturesTypeID):table==='Sku'?String(row.SkutypeID||''):''}
function additionalCatalogTypeName(table,value){return table==='ProductFutures'?({0:'期货',1:'期指'}[value]||'原分类（'+value+'）'):(state.refs.Skutype||[]).find(row=>row.SkutypeID===value)?.SkutypeName||'未分类'}
function additionalCatalogDetails(table,row){
 if(table==='Sku')return [additionalCatalogTypeName(table,row.SkutypeID),row.Currency,row.Unit||'件',row.Remark].filter(Boolean).join(' · ');
 if(table==='ProductFutures')return [additionalCatalogTypeName(table,row.ProductFuturesTypeID),'每手 '+num(row.ProductFuturesQuantity),'保证金 '+num(Number(row.ProductFuturesMargin)*100)+'%',row.ProductFuturesQuotationUnit,row.ProductFuturesTradingUnit,'手续费 '+num(row.ProductFuturesFee)+(Number(row.ProductFuturesFeeTypeID)===1?' 元/万元':' 元/手'),row.ProductFuturesExchange].filter(Boolean).join(' · ');
 return '';
}
function catalogPriceContext(table){
 const type=Object.entries(investmentDefinitions).find(([,d])=>d.table===table)?.[0];
 return {AccountTypeID:Number(type||0),Currency:state.book.currency};
}
function showCatalogCenter(){
 const context=bookReadContext();
 dialog('投资与物品资料','<p class="file-info">当前账本共用的产品资料。可以先维护资料，再建立账户和记录交易。</p><div class="catalog-center-grid">'+catalogCenterEntries.map(([table,title,description])=>'<button type="button" data-catalog-center="'+table+'"><b>'+esc(title)+'</b><small>'+esc(description)+'</small><span>'+productCatalogRows(table,state.refs[table]||[],{hidden:true}).length+' 项 ›</span></button>').join('')+'</div>',async()=>{});
 $('#modal').classList.add('life-dialog');lifeCloseOnly();const form=$('#modalForm');
 form.querySelectorAll('[data-catalog-center]').forEach(button=>button.onclick=()=>{if(context.current()&&form.isConnected)showProductCatalog(button.dataset.catalogCenter,{center:true}).catch(notice)});
}
function additionalCatalogFields(table,row){
 if(table==='Sku')return select('item_category','物品分类',opt('','未分类',!row?.SkutypeID)+(state.refs.Skutype||[]).filter(r=>!r.isDeleted).map(r=>opt(r.SkutypeID,r.SkutypeName,r.SkutypeID===row?.SkutypeID)).join(''))+select('item_currency','币种',(state.refs.Currency||[]).map(r=>opt(r.EnAbbr,r.CurrencyName+' · '+r.EnAbbr,r.EnAbbr===(row?.Currency||state.book.currency))).join(''))+input('item_unit','计量单位',row?.Unit||'件','required maxlength="20"')+input('item_remark','备注',row?.Remark||'','maxlength="2000"');
 if(table!=='ProductFutures')return '';
 const type=String(row?.ProductFuturesTypeID??0),types=[...new Set(['0','1',type])],feeType=String(row?.ProductFuturesFeeTypeID??0),feeTypes=[...new Set(['0','1',feeType])];
 return select('future_type','品种类型',types.map(t=>opt(t,additionalCatalogTypeName(table,t),type===t)).join(''))+input('future_multiplier','每手数量／合约乘数',row?.ProductFuturesQuantity??'','type="number" min="0.00000001" max="1000000000000" step="0.00000001" required')+input('future_margin','默认保证金（%）',Number((Number(row?.ProductFuturesMargin??.12)*100).toFixed(8)),'type="number" min="0.000001" max="100" step="0.000001" required')+input('future_quotation','报价单位',row?.ProductFuturesQuotationUnit||'元','required maxlength="100"')+input('future_trading','交易单位',row?.ProductFuturesTradingUnit||'手','required maxlength="100"')+input('future_fee','默认手续费',row?.ProductFuturesFee??0,'type="number" min="0" max="1000000000000" step="0.00000001" required')+select('future_fee_type','手续费计价方式',feeTypes.map(t=>opt(t,t==='0'?'元/手':t==='1'?'元/万元':'原计价方式（'+t+'）',t===feeType)).join(''))+input('future_exchange','交易所',row?.ProductFuturesExchange||'','maxlength="100"');
}
function collectAdditionalCatalogFields(table,form){
 if(table==='Sku')return {SkutypeID:form.get('item_category'),Currency:form.get('item_currency'),Unit:form.get('item_unit').trim(),Remark:form.get('item_remark').trim(),isHide:Number(form.has('product_hidden'))};
 if(table==='ProductFutures')return {ProductFuturesTypeID:Number(form.get('future_type')),ProductFuturesQuantity:Number(form.get('future_multiplier')),ProductFuturesMargin:Number(form.get('future_margin'))/100,ProductFuturesQuotationUnit:form.get('future_quotation').trim(),ProductFuturesTradingUnit:form.get('future_trading').trim(),ProductFuturesFee:Number(form.get('future_fee')),ProductFuturesFeeTypeID:Number(form.get('future_fee_type')),ProductFuturesExchange:form.get('future_exchange').trim()};
 return {};
}
function additionalCatalogExportColumns(table){return table==='Sku'?[['SkutypeID','分类编号'],['Currency','币种'],['Unit','计量单位'],['Remark','备注'],['isHide','是否隐藏']]:table==='ProductFutures'?[['ProductFuturesTypeID','品种类型原值'],['ProductFuturesQuantity','每手数量'],['ProductFuturesMargin','保证金比例'],['ProductFuturesQuotationUnit','报价单位'],['ProductFuturesTradingUnit','交易单位'],['ProductFuturesFee','手续费'],['ProductFuturesFeeTypeID','手续费方式原值'],['ProductFuturesExchange','交易所']]:[]}
