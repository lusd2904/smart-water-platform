export const PRIORITIES = [
  { id: 'plant', name: '水厂扩容', scope: '水厂 / 深度处理扩容', color: '#2fb4ff' },
  { id: 'network', name: '老化管网更新', scope: '老旧管网修复 / 主干管更新', color: '#ffb547' },
  { id: 'separation', name: '雨污分流改造', scope: '雨污分流 / 混错接改造', color: '#2ee6a6' },
]

// 分流优先于一般管网项目；空类保留空态，不填充虚构项目。
export function priorityOf(project) {
  const name = project.name || ''
  if (/雨污.*分流|分流.*改造|混错接/.test(name)) return 'separation'
  if (/老[旧化].*管网|管网.*[更新修复]|主干管.*[更新修复]/.test(name)) return 'network'
  if (/扩容/.test(name) && (project.type === '提标改造' || /水厂|深度处理/.test(name))) return 'plant'
  return null
}

export const DELIVERY_ITEMS = [
  { id: 'network', name: '管网', source: '点表（演示代理项）', index: 1, applies: p => priorityOf(p) !== 'plant' },
  { id: 'equipment', name: '设备', source: '设备台账', index: 3, applies: () => true },
  { id: 'bim', name: 'BIM', source: '三维模型', index: 2, applies: () => true },
  { id: 'documents', name: '文档', source: '图纸文档', index: 0, applies: () => true },
]

export function deliverySummary(projects, details, item) {
  const rows = projects.filter(item.applies)
  const states = rows.map(p => details.get(p.id)?.files?.[item.index])
  const received = states.filter(s => s === '已入库').length
  const review = states.filter(s => s === '待验收').length
  const pending = states.filter(s => s === '未移交').length
  const unknown = rows.length - received - review - pending
  return { total: rows.length, received, review, pending, unknown, percent: rows.length && !unknown ? Math.round(received / rows.length * 100) : null }
}

export function lifecycleNodes(project, detail) {
  const source = detail?.milestones || []
  const stages = ['立项', '设计', '施工', '联调', '验收']
  const byStage = new Map(source.map(node => [node.label, node]))
  const start = Date.parse(project?.start), end = Date.parse(project?.planEnd)
  return stages.map((label, index) => {
    const node = byStage.get(label) || source[index]
    const planned = node?.plannedAt || node?.planDate || node?.due || (Number.isFinite(start) && Number.isFinite(end) ? new Date(start + (end - start) * (index + 1) / stages.length).toISOString().slice(0, 10) : null)
    const actual = node?.actualAt || node?.actualDate || node?.completedAt || null
    const status = node?.status || (actual ? '完成' : Number.isFinite(Date.parse(planned)) && Date.parse(planned) < Date.now() ? '滞后' : '待完成')
    return { label, planned, actual, status, blocker: node?.blocker || node?.lagReason || node?.reason || (status === '滞后' ? '节点已过计划日期，实际完成时间待补' : '') }
  })
}

export function timelineRange(projects) {
  const dates = projects.flatMap(p => [Date.parse(p.start), Date.parse(p.planEnd)]).filter(Number.isFinite)
  if (!dates.length) return null
  const min = Math.min(...dates), max = Math.max(...dates)
  const pad = Math.max(864e5 * 7, (max - min) * 0.03)
  return { min: min - pad, max: max + pad }
}

export function timelinePosition(date, range) {
  const value = Date.parse(date)
  if (!range || !Number.isFinite(value)) return null
  return Math.max(0, Math.min(100, (value - range.min) / (range.max - range.min) * 100))
}
