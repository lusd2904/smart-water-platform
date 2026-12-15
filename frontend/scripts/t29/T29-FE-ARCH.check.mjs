// T29-FE-ARCH：档案页固定高度、局部表格滚动与缺测值显示契约。
import { runInNewContext } from 'node:vm'

export default async function ({ root, readFile, join }) {
  const fail = message => { throw new Error('T29-FE-ARCH：' + message) }
  const [page, css] = await Promise.all([
    readFile(join(root, 'src/pages/biz/Archive.jsx'), 'utf8'),
    readFile(join(root, 'src/pages/biz/archive-t29.css'), 'utf8'),
  ])
  const requireText = (source, text, label) => {
    if (!source.includes(text)) fail('缺少' + label)
  }

  requireText(page, "import './archive-t29.css'", '本页样式导入')
  requireText(page, 'className="t29-archive-shell"', '100% 高外层容器')
  requireText(css, 'height: 100%', '容器满高约束')
  requireText(css, 'overflow: hidden', '页面滚动边界')
  requireText(css, 'var(--hud-copilot-safe-h, 60px)', 'AI 输入条安全区')
  requireText(css, 't29-archive-secondary-panel', '辅助统计展开面板')
  requireText(css, '.biz-root:has(.t29-archive-shell)', '仅档案页生效的父级布局边界')
  requireText(css, 'max-height: calc(100% - 48px)', '分析面板的可用高度上限')
  requireText(css, 'min-height: 0', '弹性布局子级收缩边界')

  const tableCount = (page.match(/<Table\b/g) || []).length
  const tableLimitCount = (page.match(/\bmaxH=/g) || []).length
  if (tableCount !== tableLimitCount || tableCount < 5) fail('每张档案表都应使用 Table maxH 局部滚动')

  requireText(page, '—', '空字段占位符')
  requireText(page, '缺测', '数值缺测文案')
  requireText(page, 'const sumCounts', '缺失值安全的分组汇总')
  requireText(page, '有值', '合计有效项数量标注')
  requireText(page, 'h.dailyFlow', '档案日排量引用')
  requireText(page, 'p.approved', '许可核定量缺测处理')
  requireText(page, 'p.measured', '实测接入量缺测处理')
  requireText(page, '来源未接入', '数据来源缺失标识')
  requireText(page, '时间未接入', '采集时间缺失标识')
  requireText(page, '不作为告警事实或考核结论', '模型画像非事实声明')
  if (/\|\|\s*0\b|\?\?\s*0\b/.test(page)) fail('数值缺测不得兜底为 0')
  if (/(?:'|")--(?:'|")/.test(page)) fail('空字段应使用「—」或「缺测」')

  const numericSource = page.slice(page.indexOf('const finiteNumber ='), page.indexOf('const dateValue ='))
  const helperSource = page.slice(page.indexOf('const day ='), page.indexOf('const profileGrid ='))
  const helpers = runInNewContext(numericSource + helperSource + '\n({ displayText, displayNumber, displayCoordinate, displayMetric, metricProvenance, monitorExceedsLimit, cnt, sumCounts })', {
    fmtN: (value, digits) => Number(value).toFixed(digits),
  })
  for (const value of [null, undefined, '', '  ', false, NaN, Infinity]) {
    if (helpers.displayNumber(value) !== '缺测') fail('无效数值必须显示缺测')
  }
  if (helpers.displayNumber(0, 1) !== '0.0' || helpers.displayNumber(-12.5, 1) !== '-12.5') fail('真实零值或负偏差被错误处理')
  if (helpers.displayText(null) !== '—' || helpers.displayText('  ') !== '—') fail('空文本必须显示破折号')
  if (helpers.displayCoordinate(null) !== '缺测' || helpers.displayCoordinate('  ') !== '缺测' || helpers.displayCoordinate('bad') !== '缺测') fail('空或非法坐标必须显示缺测')
  if (helpers.displayCoordinate(0) !== '0.00000' || helpers.displayMetric(12.5, 'missing', 1) !== '缺测' || helpers.displayMetric(null, 'measured', 1) !== '缺测') fail('合法零坐标和显式缺测来源必须区分')
  if (helpers.metricProvenance({ source: 'measured', isDemo: true, asOf: '2026-12-16' }) !== '演示 · 实测 · 2026-12-16') fail('来源、演示标记和时间必须如实显示')
  if (helpers.monitorExceedsLimit({ last: null, limit: 1 }) || helpers.monitorExceedsLimit({ last: 2, limit: 1, source: 'missing' }) || !helpers.monitorExceedsLimit({ last: 2, limit: 1, source: 'measured' })) fail('缺测值不得参与超限判断')
  if (helpers.cnt([{ k: '高', n: 0 }], '高') !== 0 || helpers.cnt([], '高') !== null) fail('分组缺项与真实零值必须区分')
  const partial = helpers.sumCounts([{ n: 5 }, { n: null }])
  const missing = helpers.sumCounts([{ n: null }, { n: '' }])
  if (partial.value !== 5 || partial.known !== 1 || partial.total !== 2 || partial.complete) fail('合计必须只计算有值项并保留覆盖数')
  if (missing.value !== null || missing.known !== 0 || missing.complete) fail('全部缺测时不得显示合计 0')

  return 'T29-FE-ARCH：满高布局、AI 安全区、表格局部滚动与空值/真实零值/部分合计检查通过'
}
