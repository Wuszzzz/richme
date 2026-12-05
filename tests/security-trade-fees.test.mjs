import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=name=>readFileSync(new URL('../web/'+name,import.meta.url),'utf8');
const load=(extra={})=>{const c=vm.createContext(extra);vm.runInContext(source('balance-sheet.js'),c);vm.runInContext(source('security-trade-fees.js'),c);return c};
test('security fee totals retain exact cents and original trailing zero decimals without accepting fractional-cent or negative manual entries',()=>{
 const c=load();assert.equal(c.securityFeeTotal({commission:'5.00000000',stamp:'0.1',transfer:'0.01',levy:'0.02',other:'0.03'}),'5.16');assert.equal(c.securityFeeCents('0.001'),null);assert.equal(c.securityFeeCents('-0.01'),null);assert.equal(c.securityFeeCents('1e2'),null);assert.throws(()=>c.securityFeeTotal({commission:'0.005'}),/精确到分/);
 assert.equal(c.securityFeeTotal({commission:'99999999999999.01',stamp:'0.01',transfer:'0.01',levy:'0.01',other:'0.01'}),'99999999999999.05');
});
test('collecting security details preserves original values and requires an explicit total-only mode to omit the breakdown',()=>{
 const c=load(),fields=new Map([['security_fee_mode','details'],['security_fee_commission','5.00000000'],['security_fee_stamp','0.01'],['security_fee_transfer','0.02'],['security_fee_levy','0.03'],['security_fee_other','0.04']]);const op={kind:'security_buy',fee:'5.10'};c.collectSecurityTradeFees(op,fields);assert.equal(op.security_fees.commission,'5.00000000');assert.equal(op.security_fee_mode,'details');assert.equal(op.fee,'5.10');fields.set('security_fee_mode','total');const total={kind:'security_buy'};c.collectSecurityTradeFees(total,fields);assert.equal(total.security_fee_mode,'total');assert.equal(total.security_fees,undefined);const other={kind:'expense'};c.collectSecurityTradeFees(other,new Map());assert.equal(other.security_fee_mode,undefined);
});

function feeFlow(){
 const callbacks={},nodes=Object.fromEntries(['securityFeeDetails','securityFeeStatus','securityFeeCalculate'].map(id=>[id,{hidden:false,disabled:false,open:false,textContent:''}])),save={disabled:false},modal={open:true},error={textContent:''},requests=[];
 const element=(value='')=>({value,disabled:false,readOnly:false,addEventListener(name,fn){callbacks[this.name+':'+name]=fn}}),elements={fee:element('0'),account_id:element('A'),object_id:element('S'),price:element('10'),quantity:element('100'),security_fee_mode:element('details'),auto_fee:element('true')};
 for(const key of ['commission','stamp','transfer','levy','other'])elements['security_fee_'+key]=element('0');for(const [key,el]of Object.entries(elements))el.name=key;
 elements.fee.closest=()=>({parentElement:{insertAdjacentElement(){}}});const form={isConnected:true,elements,dataset:{},querySelectorAll:()=>[save],addEventListener:(key,fn)=>callbacks[key]=fn},state={recordBusy:false};let current=true;
 const box={innerHTML:'',className:'',querySelector:selector=>nodes[selector.slice(1)]};const c=load({state,document:{createElement:()=>box},recordingPreferences:()=>({securityFeeDetails:true}),bookReadContext:()=>({root:'/books/B/native',current:()=>current}),select:()=>'',opt:()=>'',input:()=>'',esc:String,$:key=>key==='#modal'?modal:error,api:(path,method,body)=>new Promise(resolve=>requests.push({resolve,path,body}))});
 c.bindSecurityTradeFees(form,'security_buy',{auto_fee:true},true);return {c,elements,form,save,requests,nodes,error,callbacks,setCurrent:value=>current=value};
}
test('fee previews lock submission while pending, retain actual historic fees, and reject changed or closed forms',async()=>{
 const f=feeFlow();assert.equal(f.elements.auto_fee.value,'false');const pending=f.nodes.securityFeeCalculate.onclick();assert.equal(f.save.disabled,true);let stopped=0;f.callbacks.submit({preventDefault:()=>stopped++,stopImmediatePropagation:()=>stopped++});assert.equal(stopped,2);f.elements.price.value='11';f.requests[0].resolve({fee:'6.05',fees:{commission:'5',stamp:'.5',transfer:'.02',levy:'.03',other:'.5'},currency:'CNY'});await pending;assert.match(f.error.textContent,/已变化/);assert.equal(f.elements.fee.value,'0');assert.equal(f.save.disabled,false);
 const next=f.nodes.securityFeeCalculate.onclick();f.requests[1].resolve({fee:'6.05',fees:{commission:'5',stamp:'0.50',transfer:'0.02',levy:'0.03',other:'0.50'},currency:'CNY'});await next;assert.equal(f.elements.fee.value,'6.05');assert.equal(f.elements.security_fee_commission.value,'5');assert.equal(f.elements.auto_fee.value,'false');assert.equal(f.form.dataset.securityFeePreview,undefined);
 const closed=feeFlow(),late=closed.nodes.securityFeeCalculate.onclick();closed.form.isConnected=false;closed.requests[0].resolve({fee:'99',fees:{}});await late;assert.equal(closed.elements.fee.value,'0');
});
