import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=file=>readFileSync(new URL('../web/'+file,import.meta.url),'utf8');
function load(ctx){for(const f of ['pickers.js','investment-workspace.js','catalog-center.js','product-catalog-workspace.js'])vm.runInContext(source(f),ctx);return ctx}

test('product catalogs retain all matching rows, filter hidden and preserve leading-zero codes',()=>{
 const ctx=load(vm.createContext({state:{refs:{}}}));const rows=Array.from({length:1203},(_,i)=>({CryptoID:String(i),CryptoCode:String(i).padStart(6,'0'),CryptoName:'产品'+i,CryptoNamePY:'ChanPin'+i}));
 assert.equal(ctx.productCatalogRows('Crypto',rows,{}).length,1203);assert.equal(ctx.productCatalogRows('Crypto',rows,{search:'cp1202'})[0].CryptoCode,'001202');assert.equal(ctx.productCatalogRows('Crypto',rows,{search:'000514'})[0].CryptoID,'514');
 assert.equal(ctx.productCatalogRows('Fund',[{FundID:'reserved',FundTypeID:0},{FundID:'F',FundTypeID:7,FundCode:'000001',FundName:'旧分类'}],{}).length,1);
 const metal=[{MetalProductID:'M',MetalProductCode:'GOLD',MetalProductName:'黄金',MetalProductType:'金',isHide:1}];assert.equal(ctx.productCatalogRows('MetalProduct',metal,{}).length,0);assert.equal(ctx.productCatalogRows('MetalProduct',metal,{hidden:true,type:'金'}).length,1);
 const wealth=[{BankProductID:'BANKPRODUCT000000',BankProductName:'无理财产品'},{BankProductID:'B',BankProductCode:'000001',BankProductName:'理财资料',BankProductNamePY:'LiCaiZiLiao'}];assert.equal(ctx.productCatalogRows('BankProduct',wealth,{}).length,1);assert.equal(ctx.productCatalogRows('BankProduct',wealth,{search:'lczl'})[0].BankProductID,'B');
});

test('a product catalog read finishing after switching books cannot open the old manager',async()=>{
 let current=true,resolve,opened=0;const form={isConnected:true},modal={open:true},ctx=load(vm.createContext({state:{},$:key=>key==='#modalForm'?form:modal,bookReadContext:()=>({current:()=>current}),viewReadContext:()=>({current:()=>current}),allCatalogRows:()=>new Promise(r=>resolve=r),dialog:()=>opened++}));
 const pending=ctx.showProductCatalog('Crypto');current=false;resolve([]);await pending;assert.equal(opened,0);
});

function editor({readFailure=false,writeFailure=false,table='Crypto',extra={}}={}){
 const values={product_code:'BTC',product_name:'合成币',product_pinyin:'',product_price_code:'bitcoin',product_precision:'8',...extra},elements=Object.fromEntries(Object.entries(values).map(([k,value])=>[k,{value,disabled:false}])),button={disabled:false,textContent:'保存'},form={isConnected:true,elements,querySelector:()=>button,querySelectorAll:()=>Object.values(elements)},modal={open:true,classList:{add(){}},close(){this.open=false}},nodes={'#modal':modal,'#modalForm':form,'#cancelModal':{},'#modalError':{}},writes=[];let reads=0;
 const ctx=load(vm.createContext({state:{refs:{},book:{id:'A',currency:'CNY'}},crypto:{randomUUID:()=> 'product-request'},writable:()=>true,bookReadContext:()=>({root:'/books/A/native',current:()=>true}),$:key=>nodes[key],dialog(){},input:()=>'',select:()=>'',opt:()=>'',esc:String,lifeRevision:()=>0,confirm:()=>true,FormData:class{constructor(){this.entries=Object.entries(elements).filter(([,el])=>!el.disabled).map(([k,el])=>[k,el.value])}get(k){return this.entries.find(([key])=>key===k)?.[1]}has(k){return this.entries.some(([key])=>key===k)}[Symbol.iterator](){return this.entries[Symbol.iterator]()}},api:async(path,method,body)=>{writes.push({path,method,body});if(writeFailure&&writes.length===1)throw Error('字段无效');return {id:'created'}},preload:async()=>{reads++;if(readFailure&&reads===1)throw Error('读取暂时失败')},render:async()=>{}}));
 ctx.editCatalogProduct(table);return {ctx,form,button,elements,modal,nodes,writes};
}

test('a committed product save retries only reading after refresh fails',async()=>{
 const a=editor({readFailure:true}),event={preventDefault(){}};await a.form.onsubmit(event);assert.equal(a.writes.length,1);assert.equal(a.button.textContent,'重试读取');assert.equal(a.modal.open,true);assert.equal(a.elements.product_name.disabled,true);
 await a.form.onsubmit(event);assert.equal(a.writes.length,1);assert.equal(a.modal.open,false);assert.equal(a.writes[0].body.fields.CryptoPriceCode,'bitcoin');assert.equal(a.writes[0].body.fields.CryptoMinUnit,8);
});

test('a rejected product write keeps the draft editable and can be corrected',async()=>{
 const a=editor({writeFailure:true}),event={preventDefault(){}};await a.form.onsubmit(event);assert.equal(a.modal.open,true);assert.equal(a.elements.product_name.disabled,false);assert.equal(a.button.disabled,false);a.elements.product_name.value='修正币名';await a.form.onsubmit(event);assert.equal(a.writes.length,2);assert.equal(a.writes[1].body.fields.CryptoName,'修正币名');assert.equal(a.modal.open,false);
});

test('original fund and metal classifications have readable labels while unknown values survive',()=>{
 const ctx=load(vm.createContext({state:{refs:{}}}));assert.equal(ctx.productCatalogTypeName('Fund',1),'货币基金');assert.equal(ctx.productCatalogTypeName('Fund',2),'开放式基金');assert.equal(ctx.productCatalogTypeName('Fund',7),'原分类（7）');
 for(const [code,name]of [['Sh','上海黄金交易所'],['Yh','银行纸黄金'],['Gj','国际黄金'],['Jb','金币'],['Jt','金条'],['Sw','实物黄金'],['Qt','其他']])assert.equal(ctx.productCatalogTypeName('MetalProduct',code),name);
 const funds=[{FundID:'one',FundTypeID:1},{FundID:'two',FundTypeID:2}];assert.equal(ctx.productCatalogRows('Fund',funds,{type:'2'})[0].FundID,'two');
});

test('global catalogs work before accounts exist and preserve complete futures defaults',async()=>{
 const a=editor({table:'ProductFutures',extra:{product_code:'IF',product_name:'指数期货',future_type:'1',future_multiplier:'300',future_margin:'12.5',future_quotation:'元/点',future_trading:'300元/点',future_fee:'0.23',future_fee_type:'1',future_exchange:'合成交易所'}});await a.form.onsubmit({preventDefault(){}});
 const fields=a.writes[0].body.fields;assert.equal(fields.ProductFuturesQuantity,300);assert.equal(fields.ProductFuturesMargin,.125);assert.equal(fields.ProductFuturesFee,.23);assert.equal(fields.ProductFuturesFeeTypeID,1);assert.equal(fields.ProductFuturesTypeID,1);assert.equal(fields.ProductFuturesQuotationUnit,'元/点');assert.equal(fields.ProductFuturesTradingUnit,'300元/点');assert.equal(fields.ProductFuturesExchange,'合成交易所');
 const context=a.ctx.catalogPriceContext('Bond');assert.equal(context.AccountTypeID,8);assert.equal(context.Currency,'CNY');assert.equal(context.AccountID,undefined);
});
test('global item editor saves its name once without inventing a code and keeps currency, units and category',async()=>{
 const a=editor({table:'Sku',extra:{product_name:'相机',item_category:'category',item_currency:'CNY',item_unit:'台',item_remark:'合成物品'}});await a.form.onsubmit({preventDefault(){}});const fields=a.writes[0].body.fields;
 assert.equal(a.writes[0].path,'/books/A/native/catalog/Sku');assert.equal(fields.SkuName,'相机');assert.equal(fields.SkutypeID,'category');assert.equal(fields.Currency,'CNY');assert.equal(fields.Unit,'台');assert.equal(fields.Remark,'合成物品');assert.equal(fields.SkuCode,undefined);
});
test('futures classifications and item remarks support complete filtering without an account',()=>{
 const ctx=load(vm.createContext({state:{refs:{Skutype:[{SkutypeID:'S',SkutypeName:'设备'}]}}}));const rows=Array.from({length:521},(_,i)=>({ProductFuturesID:String(i),ProductFuturesCode:'P'+i,ProductFuturesName:'合成期货'+i,ProductFuturesTypeID:i===520?1:0}));assert.equal(ctx.productCatalogRows('ProductFutures',rows,{type:'0'}).length,520);assert.equal(ctx.productCatalogRows('ProductFutures',rows,{type:'1'})[0].ProductFuturesID,'520');assert.equal(ctx.productCatalogRows('ProductFutures',rows,{search:'P520'})[0].ProductFuturesID,'520');assert.equal(ctx.productCatalogRows('ProductFutures',rows,{search:'合成期货520'})[0].ProductFuturesID,'520');
 const item={SkuID:'I',SkuName:'相机',SkuNamePY:'XiangJi',SkutypeID:'S',Currency:'CNY',Unit:'台',Remark:'独立备注',isHide:1};assert.equal(ctx.productCatalogRows('Sku',[item],{}).length,0);assert.equal(ctx.productCatalogRows('Sku',[item],{hidden:true,search:'独立备注'}).length,1);assert.match(ctx.productCatalogDetails(ctx.catalogProductDefinition('Sku'),item),/设备.*CNY.*台/);assert.equal(ctx.productCatalogRows('Sku',[item],{hidden:true,search:'相机'}).length,1);assert.equal(ctx.productCatalogRows('Sku',[item],{hidden:true,search:'xj'}).length,1);
});

test('hiding a catalog item refreshes the modal after the surrounding page renders',async()=>{
 let row={SkuID:'I',SkuName:'相机',SkuNamePY:'XiangJi',SkutypeID:'S',Currency:'CNY',Unit:'台',isHide:0},form,reads=0,epoch=0;const nodes={},node=id=>nodes[id]??={innerHTML:'',textContent:'',disabled:false};const hide={getAttribute:()=> 'I'},modal={open:true,classList:{add(){}}};
 form={isConnected:true};
 const ctx=load(vm.createContext({state:{refs:{Skutype:[]},book:{currency:'CNY'}},bookReadContext:()=>({root:'/books/A/native',current:()=>true}),viewReadContext:()=>{const captured=epoch;return {current:()=>captured===epoch}},allCatalogRows:async()=>{reads++;return [structuredClone(row)]},lifeView:()=>({search:'',page:0,hidden:true}),$:key=>key==='#modalForm'?form:key==='#modal'?modal:node(key.slice(1)),writable:()=>true,dialog(){if(form)form.isConnected=false;form={isConnected:true,elements:{product_sort:{}},querySelector:()=>node('buttons'),querySelectorAll:selector=>selector==='[data-product-hide]'?[hide]:[]}},input:()=>'',select:()=>'',opt:()=>'',esc:String,num:String,crypto:{randomUUID:()=> 'hide-request'},lifeRevision:()=>1,requestModalClose(){},api:async()=>row={...row,isHide:1},preload:async()=>{},render:async()=>epoch++,notice(){}}));
 await ctx.showProductCatalog('Sku');await hide.onclick();assert.equal(reads,2);assert.match(nodes.productCatalogRows.innerHTML,/恢复显示/);assert.equal(ctx.state.recordBusy,false);
});

test('all nine futures columns sort both ways while missing values remain last',()=>{
 const ctx=load(vm.createContext({state:{refs:{}}}));
 const a={ProductFuturesID:'A',ProductFuturesCode:'F2',ProductFuturesName:'验收2',ProductFuturesTypeID:0,ProductFuturesMargin:.08,ProductFuturesQuotationUnit:'元/1',ProductFuturesTradingUnit:'1吨/手',ProductFuturesQuantity:2,ProductFuturesFeeTypeID:0,ProductFuturesFee:2,ProductFuturesExchange:'交易所1'},b={ProductFuturesID:'B',ProductFuturesCode:'F10',ProductFuturesName:'验收10',ProductFuturesTypeID:1,ProductFuturesMargin:.12,ProductFuturesQuotationUnit:'元/2',ProductFuturesTradingUnit:'2吨/手',ProductFuturesQuantity:10,ProductFuturesFeeTypeID:1,ProductFuturesFee:.23,ProductFuturesExchange:'交易所2'},missing={ProductFuturesID:'missing'};
 assert.equal(ctx.productCatalogSortOptions('ProductFutures').length,9);
 for(const [sort]of ctx.productCatalogSortOptions('ProductFutures'))for(const descending of [false,true]){
  const rows=ctx.productCatalogRows('ProductFutures',[b,missing,a],{sort,descending});assert.deepEqual(Array.from(rows,row=>row.ProductFuturesID),descending?['B','A','missing']:['A','B','missing'],sort+' '+descending);
 }
 const same={...a,ProductFuturesID:'C'};assert.deepEqual(Array.from(ctx.productCatalogRows('ProductFutures',[same,a],{sort:'margin',descending:true}),r=>r.ProductFuturesID),['A','C']);
});
test('futures fee ordering compares rates only within their declared units and retains full ordered results past 500',()=>{
 const ctx=load(vm.createContext({state:{refs:{}}}));
 const rows=[{ProductFuturesID:'amount',ProductFuturesFeeTypeID:1,ProductFuturesFee:.01},{ProductFuturesID:'fixedHigh',ProductFuturesFeeTypeID:0,ProductFuturesFee:10},{ProductFuturesID:'fixedLow',ProductFuturesFeeTypeID:0,ProductFuturesFee:1}];
 assert.deepEqual(Array.from(ctx.productCatalogRows('ProductFutures',rows,{sort:'fee'}),r=>r.ProductFuturesID),['fixedLow','fixedHigh','amount']);
 assert.deepEqual(Array.from(ctx.productCatalogRows('ProductFutures',rows,{sort:'fee',descending:true}),r=>r.ProductFuturesID),['amount','fixedHigh','fixedLow']);
 const complete=Array.from({length:521},(_,i)=>({ProductFuturesID:String(i),ProductFuturesCode:'P'+i,ProductFuturesName:'品种'+i,ProductFuturesQuantity:i+1})).reverse();
 for(const descending of [false,true]){const ordered=ctx.productCatalogRows('ProductFutures',complete,{sort:'quantity',descending}),pages=Array.from({length:27},(_,i)=>ordered.slice(i*20,(i+1)*20)).flat();assert.equal(pages.length,521);assert.equal(new Set(pages.map(r=>r.ProductFuturesID)).size,521);assert.equal(pages[0].ProductFuturesID,descending?'520':'0');assert.equal(pages.at(-1).ProductFuturesID,descending?'0':'520')}
});
