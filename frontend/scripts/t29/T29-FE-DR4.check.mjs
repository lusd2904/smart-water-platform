export default async ({ root, readFile, join }) => {
  const read = path => readFile(join(root, path), 'utf8')
  const [page, panels, model, css, loader] = await Promise.all([
    'src/pages/drainage/Pump.jsx', 'src/pages/drainage/pump/DR4Panels.jsx',
    'src/pages/drainage/pump/dr4.js', 'src/pages/drainage/pump/dr4.css', 'scripts/check.mjs',
  ].map(read))
  const require = (condition, label) => { if (!condition) throw new Error('T29-FE-DR4 契约失败：' + label) }
  require(loader.includes('runT29Checks') && loader.includes("endsWith('.check.mjs')"), '检查器自动加载')
  require(page.includes("from './pump/DR4Panels'") && page.includes("from './pump/dr4'"), '本页接入契约组件')
  for (const field of ['source', 'isDemo', 'asOf', 'valid', 'alarmGrade', 'totalCount', 'totalDurMin', 'totalVolM3', 'interceptionRatePct', 'headUnitKwh', 'unitKwhPerKm3', 'energyCoverage', 'candidateCount', 'eligible_not_ranked', 'invalidCount', 'missingCount', 'reason']) {
    require((page + panels + model).includes(field), '引用后端字段 ' + field)
  }
  for (const label of ['缺测', '待核实', '同一采样时刻口径', 'kWh/(m³·m)', 'kWh/千m³', '不参与排名', '未入榜不能直接判定为缺测', '有值', '原因未接入']) {
    require(panels.includes(label), '页面契约文案 ' + label)
  }
  require(!/\|\|\s*0|\?\?\s*0|Math\.random|setInterval|TextureLoader/.test(panels + model), '不补零、不随机、不轮询')
  require(css.includes('var(--hud-copilot-safe-h,60px)') && css.includes('overflow:auto'), '安全区与局部滚动')
  require(!/(^|\n)(?:\.hud|\.page|body|html)[^\n]*\{/.test(css), '样式仅限 dr4 前缀')
  const contract = await import('data:text/javascript;base64,' + Buffer.from(model).toString('base64'))
  const measured = { source: 'measured', isDemo: false, valid: true, asOf: '2026-12-16T00:00:00Z' }
  const event = { ...measured, id: 1, active: true, alarmGrade: 'overflow', volumeM3: 0 }
  require(contract.metricText({ ...measured, value: null }, 'value') === '缺测', 'null 显示缺测')
  require(contract.metricText({ source: 'missing', value: 42 }, 'value') === '缺测', 'missing 优先于数值')
  require(contract.metricText({ ...measured, value: 0 }, 'value') === '0', '实测零保持零')
  require(contract.overflowState(event).alarm, '有效实测告警')
  for (const change of [{ valid: false }, { source: 'estimated' }, { source: 'seed' }, { isDemo: true }, { source: 'missing' }, { alarmGrade: '' }]) {
    require(!contract.overflowState({ ...event, ...change }).alarm, '无效/演示/缺测/无等级不得告警')
  }
  require(contract.overflowState({ ...event, valid: false }).label === '待核实', '无效事件待核实')
  require(contract.overflowState({ ...event, source: 'missing', valid: false }).label === '缺测', '缺测优先于待核实')
  const counts = contract.overflowCounts({ ...measured, totalCount: 2, items: [event, { ...event, id: 2, valid: false, volumeM3: null }] })
  require(counts.total === 2 && counts.confirmed === 1 && counts.pending === 1 && counts.volumes === 1 && counts.samples === 2, '有效/待核实/体积覆盖分别计数')
  require(contract.overflowCounts({ source: 'missing', totalCount: 0, items: [] }).total === null, '缺测次数不为零')
  const energy = { ...measured, id: 1, name: '实测站', headUnitKwh: 0, unitKwhPerKm3: 0 }
  require(contract.energyEligible(energy), '有效零电耗可以入榜')
  for (const change of [{ source: 'missing' }, { source: 'estimated' }, { source: 'seed' }, { isDemo: true }, { valid: false }, { headUnitKwh: null }, { unitKwhPerKm3: null }, { headUnitKwh: NaN }]) {
    require(!contract.energyEligible({ ...energy, ...change }), '能耗入榜校验')
  }
  const groups = contract.energyGroups([energy, { ...energy, id: 2, source: 'missing' }], [{ id: 3, kind: 'rain' }], null)
  require(groups.ranked.length === 1 && groups.missing.length === 1 && groups.unknown.length === 1, '缺测与未入返回榜单区分')
  const covered = contract.energyGroups([energy], [{ id: 3, kind: 'rain' }], null, { candidateCount: 2, rankedCount: 1, items: [{ id: 2, name: '候选站', status: 'missing', reason: '无电表读数' }] })
  require(covered.coverage && covered.missing.length === 1 && covered.missing[0].reason === '无电表读数' && covered.unknown.length === 0, 'energyCoverage 优先并展示原因')
  require(contract.metaText({ source: 'seed', isDemo: true, asOf: null }).includes('种子 · 演示'), '来源和演示标记')
  return 'T29-FE-DR4：溢流有效性、同期截流率、能耗单位与缺测排名契约通过'
}
