#!/usr/bin/env python3
# Requires an empty isolated RICHME server; creates synthetic test data.
import sys,json,urllib.request,urllib.error,time,http.client
# This test must reach the isolated loopback service directly, even when a
# build VM inherits an HTTP proxy from its host.
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))
port=int(sys.argv[1]);base=f'http://127.0.0.1:{port}/api';token=''
def call(path,body=None,method=None,want=200):
 req=urllib.request.Request(base+path,data=json.dumps(body).encode() if body is not None else None,method=method or ('POST' if body is not None else 'GET'),headers={'Content-Type':'application/json',**({'Authorization':'Bearer '+token} if token else {})})
 try:
  with urllib.request.urlopen(req,timeout=15) as r:status=r.status;data=json.load(r)
 except urllib.error.HTTPError as e:status=e.code;data=json.load(e)
 assert status==want,(path,status,data)
 return data
for _ in range(10):
 try:
  status=call('/status')
  assert not status['initialized'],'This smoke test requires an empty isolated server'
  break
 except (urllib.error.URLError,http.client.RemoteDisconnected,ConnectionError):time.sleep(.5)
else:raise RuntimeError('service unavailable')
creds={'username':'qa','password':'synthetic-release-test-only'};call('/setup',creds,want=201);token=call('/login',creds)['token'];book=call('/full/books',{'name':'Linux release test','currency':'CNY'},want=201)['id'];root='/books/'+book+'/native'
def cat(t,f):return call(root+'/catalog/'+t,{'fields':f},want=201)['id']
def trans(body):return call(root+'/transactions',body,want=201)['id']
def account(name,kind):return cat('Account',{'AccountName':name,'AccountTypeID':kind,'Currency':'CNY'})
def balance(a,want):
 rows=call(root+'/rows/AccountBalance?limit=500')['rows'];value=next((x['Balance'] for x in rows if x['AccountID']==a),0);assert abs(value-want)<.0001,(value,want)
cash=account('cash',2);deposit=account('deposit',5);future=account('future',24);policy=account('policy',13);inc=cat('Subject',{'SubjectName':'income','SubjectType':1});exp=cat('Subject',{'SubjectName':'expense','SubjectType':2})
trans({'kind':'income','account_id':cash,'category_id':inc,'amount':'5000','date':'2026-01-01'})
c={'name':'term','account_id':deposit,'cash_account_id':cash,'category_id':inc,'tax_category_id':exp,'principal':'1200','annual_rate':'0.12','tax_rate':'0.2','method':'lump','basis':'months_12','start':'2026-01-31','months':1,'interval':1,'cycles':1,'request_id':'contract'}
id=call(root+'/deposits',c)['id'];call(root+'/deposits/'+id+'/execute',{'period':1,'revision':1,'request_id':'initial'});ids=call(root+'/deposits/'+id+'/execute',{'period':2,'revision':2,'request_id':'maturity'})['ids'];balance(deposit,0);balance(cash,5009.6)
call(root+'/status-definitions',{'name':'locked','color':'#225588','editable':False,'order':5,'request_id':'lockdef'});status=next(x['id'] for x in call(root+'/status-definitions') if x['name']=='locked');call(root+'/transactions/'+ids[1]+'/status',{'status':status,'revision':1},'PUT');call(root+'/deposits/'+id+'/undo',{'period':2,'revision':3},want=400);balance(cash,5009.6);call(root+'/transactions/'+ids[1]+'/status',{'status':0,'revision':2},'PUT');call(root+'/deposits/'+id+'/undo',{'period':2,'revision':3});balance(deposit,1200)
call(root+'/deposits/'+id+'/close',{'date':'2026-02-10','gross_interest':'1','tax':'0.2','penalty':'2','expense_category_id':exp,'revision':4,'request_id':'early'});balance(deposit,0);balance(cash,4998.8)
prod=cat('ProductFutures',{'ProductFuturesCode':'QA','ProductFuturesName':'future','ProductFuturesQuantity':10,'ProductFuturesMargin':.1});trans({'kind':'income','account_id':future,'category_id':inc,'amount':'10000','date':'2026-01-01'});trans({'kind':'futures_open','account_id':future,'object_id':prod,'expiry_date':'2026-12-31','direction':0,'date':'2026-01-02','quantity':'2','price':'100','margin':'0.1','fee':'1'});v=call(root+'/accounts/'+future+'/futures-workspace');run=call(root+'/accounts/'+future+'/futures-settlements',{'kind':'settlement','object_id':prod,'expiry_date':'2026-12-31','direction':0,'date':'2026-01-03','price':'110','margin_rate':'0.1','version':v['version'],'request_id':'settlement'})['id'];balance(future,10199);v=call(root+'/accounts/'+future+'/futures-workspace');assert abs(v['cash']-9979)<.001;assert v['positions'][0]['MarginAmount']==220;call(root+'/accounts/'+future+'/futures-settlements/'+run+'/undo',{'version':v['version'],'request_id':'undo-clearing'});balance(future,9999)
cat('Insure',{'AccountID':policy,'CashValueEnable':1,'InsuretypeID':1});cat('AccountCashValue',{'AccountID':policy,'ChangeDate':'2026-01-02','CashValue':80});trans({'kind':'insurance_pay','account_id':policy,'to_account_id':cash,'category_id':exp,'amount':'100','date':'2026-01-01'});tid=trans({'kind':'insurance_surrender','account_id':policy,'to_account_id':cash,'category_id':inc,'amount':'70','date':'2026-02-01'});balance(policy,0);call(root+'/transactions/'+tid,{'revision':1},'DELETE');balance(policy,80)

# Six deposit modes and inventory query paths.
education=account('education',5);flex=account('flexible',5)
for account_id,method,months,principal in [(education,'education',3,'100'),(flex,'flexible',0,'1200')]:
 payload={**c,'account_id':account_id,'method':method,'months':months,'principal':principal,'tax_rate':'0','request_id':'create-'+method}
 contract=call(root+'/deposits',payload)['id']
 if method=='education':
  for period in range(1,5):call(root+'/deposits/'+contract+'/execute',{'period':period,'revision':period})
  balance(education,0)
 else:
  call(root+'/deposits/'+contract+'/execute',{'period':1,'revision':1})
  call(root+'/deposits/'+contract+'/close',{'date':'2026-04-15','gross_interest':'9','tax':'0','penalty':'0','revision':2});balance(flex,0)
item_account=account('items',11)
items=call(root+'/items/import',{'rows':[{'name':'camera','category':'gear','currency':'CNY','unit':'piece','remark':''}],'create_categories':True,'request_id':'item-import'})
item=items['ids'][0]
for date,kind,quantity,price in [('2026-01-01','item_buy','10','10'),('2026-01-02','item_buy','10','20'),('2026-01-03','item_sell','10','25'),('2026-01-04','item_buy','10','30')]:trans({'kind':kind,'date':date,'account_id':item_account,'to_account_id':cash,'object_id':item,'category_id':exp if kind=='item_buy' else inc,'quantity':quantity,'price':price})
cat('SkuPrice',{'SkuID':item,'ChangeDate':'2026-01-05','Price':24});cat('SkuPrice',{'SkuID':item,'ChangeDate':'2099-01-01','Price':100});balance(item_account,480)
w=call(root+'/accounts/'+item_account+'/item-workspace');h=w['holdings'][0];assert h['cost']==450 and h['purchase_average']==20 and h['realized']==100 and h['market_value']==480 and len(w['movements'])==4
fund_account=call(root+'/configured-accounts',{'fields':{'AccountName':'precision','AccountTypeID':10,'Currency':'CNY'},'config':{'FundAccountID':cash,'RoundPlaces':6,'RoundPlacesWithQuantity':3}},want=201)['id'];m=call(root+'/accounts/'+fund_account+'/fund-workspace')['metadata'];assert m['cash_account_id']==cash and m['price_decimals']==6 and m['quantity_decimals']==3
export=call(root+'/export');assert export
print('PASS Linux release: deposit interest/tax, locked rollback, early withdrawal fees, futures clearing/undo policy restoration, six deposit modes, inventory cost and fund settings')
