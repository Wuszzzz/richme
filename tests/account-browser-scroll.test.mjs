import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/account-browser.js',import.meta.url),'utf8');
function fixture(){
 const nodes=new Map(),state={user:{id:'U'},book:{id:'B'},refs:{Account:[{AccountID:'last',AccountTypeID:8,AccountIcon:'chosen'}],AccountType:[]}},window={innerWidth:1280};
 const node=key=>{if(!nodes.has(key))nodes.set(key,{isConnected:true,dataset:{browserContext:'["U","B"]'},scrollTop:0,scrollLeft:0,innerHTML:'',querySelectorAll:()=>[]});return nodes.get(key)};
 const scope=vm.createContext({state,window,$:node,document:{querySelectorAll:()=>[]},esc:String,money:String,accountLogo:a=>'<img src="/'+a.AccountIcon+'.svg">',writable:()=>false,showAccountTypePicker(){},modernNavigate(){},openAccountLedger:async()=>{},viewPreferences:()=>({lastLedger:'first'}),initialLedgerAccount:()=>state.refs.Account[0]});vm.runInContext(source,scope);return {scope,state,window,node};
}
test('replacing the account list preserves desktop scroll and restores compact scrolling separately',()=>{
 const f=fixture(),panel=f.node('.fund-account-browser'),groups=f.node('#fundAccountGroups');panel.scrollTop=780;groups.scrollLeft=0;f.scope.accountBrowserHTML();panel.scrollTop=0;f.scope.bindAccountBrowser([],'last');assert.equal(panel.scrollTop,780);
 f.window.innerWidth=390;panel.scrollTop=50;groups.scrollLeft=480;panel.onscroll();panel.scrollTop=0;groups.scrollLeft=0;f.scope.bindAccountBrowser([],'last');assert.equal(panel.scrollTop,50);assert.equal(groups.scrollLeft,480);
 f.window.innerWidth=1280;panel.scrollTop=0;groups.scrollLeft=0;f.scope.bindAccountBrowser([],'last');assert.equal(panel.scrollTop,780);assert.equal(groups.scrollLeft,0);
});
test('an old book list cannot write scroll memory into another user or book',()=>{
 const f=fixture();f.node('.fund-account-browser').scrollTop=500;f.scope.captureAccountBrowserScroll();f.state.book.id='C';f.scope.captureAccountBrowserScroll();assert.equal(f.scope.accountBrowserView().scroll,undefined);f.state.book.id='B';assert.equal(f.scope.accountBrowserView().scroll.desktop.top,500);f.state.user.id='other';f.scope.captureAccountBrowserScroll();assert.equal(f.scope.accountBrowserView().scroll,undefined);
});
test('returning to Accounts remembers a deliberately selected hidden account and invalid records fall back safely',async()=>{
 const f=fixture(),opened=[];f.scope.openAccountLedger=async id=>opened.push(id);f.state.refs.Account.push({AccountID:'last-hidden',AccountTypeID:3,isHide:1});f.scope.accountBrowserView().selected='last-hidden';await f.scope.renderAccountStart();assert.equal(opened.at(-1),'last-hidden');f.state.refs.Account[1].isDeleted=1;await f.scope.renderAccountStart();assert.equal(opened.at(-1),'last');
});
test('the account list renders selected institution artwork beside names and balances',()=>{
 const f=fixture();f.scope.renderAccountBrowserGroups([{AccountID:'last',AccountTypeID:8,AccountName:'证券',Currency:'CNY',Balance:10}],'last');const html=f.node('#fundAccountGroups').innerHTML;assert.match(html,/fund-account-logo/);assert.match(html,/chosen\.svg/);assert.match(html,/fund-account-name/);assert.match(html,/fund-account-amount/);
});
