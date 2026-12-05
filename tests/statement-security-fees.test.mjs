import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
const source=readFileSync(new URL('../web/statement-wizard.js',import.meta.url),'utf8');
test('security import exposes fee mappings and templates while ordinary imports keep their own fields',()=>{
 const c=vm.createContext({});vm.runInContext(source,c);const security=c.statementFieldsForSource('security'),daily=c.statementFieldsForSource('daily');for(const key of ['commission','stamp','transfer_fee','levy','other_fee','settlement_fee','regulatory_fee']){assert.ok(security[key]);assert.equal(daily[key],undefined)}
 const headers=c.statementTemplateHeaders('security');assert.ok(headers.includes('佣金'));assert.ok(headers.includes('监管费'));assert.equal(headers.filter(h=>h==='手续费').length,1);assert.ok(!c.statementTemplateHeaders('fund').includes('佣金'));
});
test('security import previews and CSV export retain total and individual fees including the folded remaining charges',()=>{
 const c=vm.createContext({});vm.runInContext(source,c);const row={fee:'6.05',security_fees:{commission:'5.00',stamp:'0.50',transfer:'0.02',levy:'0.03',other:'0.50'}};const summary=c.statementFeeSummary(row);assert.match(summary,/手续费 6.05/);assert.match(summary,/佣金 5.00/);assert.match(summary,/其他 0.50/);const exported=c.statementFeeExport(row);assert.equal(exported.fee,'6.05');assert.equal(exported.other_fee,'0.50');assert.equal(c.statementFeeSummary({}),'');
});
