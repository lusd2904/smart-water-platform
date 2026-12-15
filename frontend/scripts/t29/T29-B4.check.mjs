// T29-B4：运行月报、供水/污水业态区分化验、统一巡检验收闭环、定期维保与主厂设备故障报修前端契约检查
export default async function ({ root, readFile, join }) {
  const read = path => readFile(join(root, path), 'utf8')
  const fail = msg => { throw new Error('T29-B4 检查失败：' + msg) }

  const [report, monthly, maint] = await Promise.all([
    'src/pages/biz/Report.jsx',
    'src/pages/biz/ReportMonthly.jsx',
    'src/pages/biz/MaintPlanPanel.jsx',
  ].map(read))

  if (!report.includes("import ReportMonthly from './ReportMonthly'")) fail('Report.jsx 未引入 ReportMonthly')
  if (!report.includes("import MaintPlanPanel from './MaintPlanPanel'")) fail('Report.jsx 未引入 MaintPlanPanel')
  if (!report.includes('/report/ops/lab') || !report.includes("sector === 'supply'")) fail('Lab 未接入按业态区分化验接口')
  if (!report.includes('/report/ops/inspect/plans') || !report.includes('/report/ops/inspect/records') || !report.includes('/report/ops/inspect/accept')) {
    fail('Inspect 未接入统一巡检计划、记录与验收闭环接口')
  }

  for (const ep of ['/report/ops/monthly', '/report/ops/monthly/list', '/approve']) {
    if (!monthly.includes(ep)) fail('ReportMonthly.jsx 缺少接口调用：' + ep)
  }
  if (!monthly.includes('missing') || !monthly.includes('measured')) fail('ReportMonthly.jsx 未区分数据来源口径')

  for (const ep of ['/report/ops/devices/availability', '/report/ops/maint/plans', '/report/ops/maint/records', '/report/ops/faults']) {
    if (!maint.includes(ep)) fail('MaintPlanPanel.jsx 缺少接口调用：' + ep)
  }

  return 'T29-B4：运行月报、供水/污水化验、统一巡检验收与设备维保报修页面契约检查通过'
}
