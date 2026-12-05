import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
function app(){
 const context=vm.createContext({FormData:class {get(){return null}},console});
 vm.runInContext(readFileSync(new URL('../web/debt-workspace.js',import.meta.url),'utf8'),context);
 vm.runInContext(readFileSync(new URL('../web/debt-interest.js',import.meta.url),'utf8'),context);
 return {context,run:code=>vm.runInContext(code,context),data(values){const form=new context.FormData();form.get=name=>values[name]??null;context.form=form;return this.run('debtInterestData(form)')}};
}
test('rate input preserves percentage precision and explicit day basis',()=>{
 const a=app(),data=a.data({interest_basis:'actual365',interest_start:'2026-01-01',rate_change_lines:'2026-01-16,6\n2026-06-01，0.123456'});
 assert.equal(data.interest_basis,'actual365');assert.equal(data.interest_start,'2026-01-01');assert.equal(data.rate_changes[0].annual_rate,'0.06');assert.equal(data.rate_changes[1].annual_rate,'0.00123456');
});
test('invalid rate rows fail before saving a financial schedule',()=>{
 const a=app();for(const raw of ['not-a-date,6','2026-01-01,-2','2026-01-01,1e3','2026-01-01,1,000'])assert.throws(()=>a.data({rate_change_lines:raw}));
 assert.throws(()=>a.data({rate_change_lines:Array.from({length:1201},()=> '2026-01-01,6').join('\n')}),/1200/);
});
test('custom contract editing preserves managed early payment markers',()=>{
 const a=app(),form={get:name=>({method:'custom',annual_percent:'0',interval:'1',periods:'1'}[name]||''),*[Symbol.iterator](){yield ['method','custom'];yield ['annual_percent','0'];yield ['periods','1'];yield ['interval','1']}};
 a.context.fakeForm=form;a.context.rows=[{principal:'100',interest:'1',fee:'2',date:'2026-02-01',early:true}];
 const result=a.run('contractData(fakeForm,{revision:4},rows)');assert.equal(result.lines[0].early,true);assert.equal(result.revision,4);assert.equal(result.lines[0].principal,'100');
});
