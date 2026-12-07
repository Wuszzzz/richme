'use strict';
const reportCenterGroups=[
 ['收支与优惠',[['summary','收支统计表','按分类对比收入、支出与结余'],['details','收支明细表','查看每笔收支的分类与账户'],['expense','支出排行榜','按金额和占比查看支出'],['income','收入排行榜','按金额和占比查看收入'],['comparison','收支对比表','按时间、分类或账户对比'],['discount','省钱优惠表','核对优惠金额和原账目']]],
 ['标签分析',[['tag_expense','标签支出分布图','查看各标签支出占比'],['tag_income','标签收入分布图','查看各标签收入占比'],['tag_comparison','标签收支对比表','核对标签收入、支出和结余']]],
 ['资产与资金',[['assets','资产负债表','核对截至日的资产和负债'],['trend','资产走势图','查看历史资产变化'],['cash','可用资金分布图','核对现金分布与透支'],['cashflow','现金流与资金核对','核对流入、流出和资金差额']]],
 ['物品库存',[['items','物品库存进出查询','跨账户核对数量、购售和历史成本']]],
 ['投资收益与费用',[['security','证券费用及收益','按证券账户与产品查询'],['fund','基金费用及收益','按基金账户与产品查询'],['metal','贵金属费用及收益','核对贵金属成本与收益'],['crypto','数字货币费用及收益','保留原币种统计'],['bond','债券费用及收益','核对债券交易收益与费用'],['wealth','理财收益与本金','核对申赎、分红、再投和持有调整'],['money','货币基金收益与本金','核对货基收益、再投与现金']]]
];
function reportCenterHTML(){return '<details class="card report-center"><summary><span>财务报表</span><small>收支排行、标签、资产与投资</small></summary><div class="report-center-groups">'+reportCenterGroups.map(([title,rows])=>'<section><h3>'+title+'</h3><div>'+rows.filter(([key])=>!['wealth','money'].includes(key)||state.workflowFeatures?.amount_investment_reports).map(([key,name,note])=>'<button type="button" data-report-center="'+key+'"><b>'+name+'</b><small>'+note+'</small><span aria-hidden="true">›</span></button>').join('')+'</div></section>').join('')+'</div></details>'}
function bindReportCenter(){
 const actions={items:()=>showItemMovementReport(),summary:()=>showAnalysisReport({group:'top_category'}),details:()=>showReportDetails(),expense:()=>showRankingReport({subject_type:2}),income:()=>showRankingReport({subject_type:1}),comparison:()=>showAnalysisReport(),discount:()=>showReportDetails({metric:'discount'}),tag_expense:()=>showRankingReport({subject_type:2,group:'tag'}),tag_income:()=>showRankingReport({subject_type:1,group:'tag'}),tag_comparison:()=>showAnalysisReport({group:'tag'}),assets:()=>showBalanceSheet(),cash:()=>showBalanceSheet({mode:'cash'}),cashflow:()=>showCashflowReport(),trend:()=>{const el=$('#assetChartTitle');el?.closest('section')?.scrollIntoView({behavior:'smooth',block:'center'})}};
 for(const family of ['security','fund','metal','crypto','bond','wealth','money'])actions[family]=()=>showInvestmentReport({family});
 document.querySelectorAll('[data-report-center]').forEach(button=>button.onclick=()=>Promise.resolve().then(()=>button.dataset.reportCenter==='trend'?actions.trend():openAppPanel('report-'+button.dataset.reportCenter)).catch(notice));
}
