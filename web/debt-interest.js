'use strict';
function debtInterestFields(c={}){
 return '<fieldset class="debt-replan-section"><legend>计息规则与利率变更</legend><div class="form-grid">'+select('interest_basis','计息基础',opt('period','按期初利率折算周期',!c.interest_basis||c.interest_basis==='period')+opt('actual365','实际天数 / 365',c.interest_basis==='actual365')+opt('actual360','实际天数 / 360',c.interest_basis==='actual360'))+input('interest_start','首期计息开始日期',c.interest_start||c.loan_date||'','type="date"')+'</div><label>年利率变更（每行：生效日期,年利率%）<textarea name="rate_change_lines" rows="4" placeholder="2026-02-01,6\n2026-05-01,5.5">'+esc((c.rate_changes||[]).map(r=>r.date+','+String(Number((Number(r.annual_rate)*100).toFixed(6)))).join('\n'))+'</textarea></label><button type="button" id="debtLoadRateHistory">从账户利率历史填入</button><p class="file-info">按实际天数时须填计息开始日，区间为开始日（含）至还款日（不含），日内利率变化按生效日期分段。按周期使用各期起始日的年利率，月按 1/12 年、日按 1/365 年；起始日留空按首期向前一个周期计算。等额本息根据全部已填利率折现计算统一期付金额，尾期调整尾差；机构重新计算月供时，可调整剩余计划。利率记录保存为合同快照，不会随账户历史编辑自动改写。固定本金手续费不另计利息，逐期自定义以填写金额为准。</p></fieldset>';
}
function debtInterestData(form){
 const f=form instanceof FormData?form:new FormData(form),raw=String(f.get('rate_change_lines')||''),rows=raw.split(/\r?\n/).map(s=>s.trim()).filter(Boolean);if(rows.length>1200)throw Error('利率变更最多 1200 条');
 return {interest_basis:f.get('interest_basis')||'period',interest_start:f.get('interest_start')||'',rate_changes:rows.map((row,i)=>{const parts=row.split(/[,，\t]/).map(s=>s.trim());if(parts.length!==2||!/^\d{4}-\d{2}-\d{2}$/.test(parts[0]))throw Error('第 '+(i+1)+' 行请填写 生效日期,年利率%');return {date:parts[0],annual_rate:debtPercentRate(parts[1])}})};
}
function bindDebtInterest(form,account){
 const button=form.querySelector('#debtLoadRateHistory');if(!button)return;
 button.onclick=async()=>{button.disabled=true;try{const id=typeof account==='function'?account():account;if(!id)throw Error('请先选择借贷账户');const context=bookReadContext(),rows=await allCatalogRows('DebtRate',{AccountID:id});if(!form.isConnected||!context.current())return;rows.sort((a,b)=>a.ChangeDate.localeCompare(b.ChangeDate));form.elements.rate_change_lines.value=rows.map(r=>r.ChangeDate+','+String(Number((Number(r.Rate)*100).toFixed(6)))).join('\n');form.elements.rate_change_lines.dispatchEvent(new Event('input',{bubbles:true}));$('#modalError').textContent=rows.length?'':'该账户尚未记录利率变更，请填写合同年利率'}catch(e){if(form.isConnected)$('#modalError').textContent=e.message}finally{button.disabled=false}};
}

function debtInterestSummary(c){
 if(c.method==='custom')return '逐期本息以已保存金额为准';
 if(c.method==='fixed_principal_fee')return '固定本金及每期费用，不另计年利息';
 return ({period:'按期初利率折算周期',actual365:'实际天数 / 365',actual360:'实际天数 / 360'}[c.interest_basis||'period']||'计息基础待核对')+(c.interest_start?' · 起息 '+c.interest_start:'')+' · '+(c.rate_changes?.length||0)+' 次利率变更';
}
