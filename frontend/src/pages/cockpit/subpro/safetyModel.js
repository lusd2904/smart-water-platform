export const RISK_LEVELS = [
  { id: 'red', name: '红色', label: '重大风险', color: '#ff6b6b' },
  { id: 'orange', name: '橙色', label: '较大风险', color: '#ff9a52' },
  { id: 'yellow', name: '黄色', label: '一般风险', color: '#ffcf66' },
  { id: 'blue', name: '蓝色', label: '低风险', color: '#63baff' },
]

export const RISK_SCENARIOS = [
  { id: 'burst', name: '爆管抢修', pattern: /burst|pipe|leak|爆管|抢修|漏水|管道|管网|破裂|渗漏/i, response: '现场警戒 → 抢修工单 → 修复复核 → 隐患验收', permit: '抢修涉及下井、动火等危险作业时，关联作业票。' },
  { id: 'flood', name: '城市内涝', pattern: /flood|waterlog|rain|内涝|积水|防汛|排涝|泵站|倒灌/i, response: '风险排查 → 防汛调度 → 排涝处置 → 复盘销号', permit: '排涝涉及临时用电、下井等危险作业时，关联作业票。' },
  { id: 'confined', name: '有限空间', pattern: /confined|\bspace\b|有限空间|浓缩池|检查井|湿井|化粪池|厌氧池|下井/i, response: '风险辨识 → 作业审批 → 现场监护 → 完工验收', permit: '查看有限空间作业票、负责人、监护人及气体检测记录。' },
  { id: 'chemical', name: '危化品', pattern: /chemical|hazmat|危化|化学品|次氯酸钠|\bpac\b|液氧|加药/i, response: '隐患排查 → 隔离整改 → 现场复核 → 闭环验收', permit: '检修、动火等关联危险作业须在作业票台账审批。' },
]

export const riskLevel = value => ({
  重大: 'red', 一级: 'red', 红色: 'red',
  较大: 'orange', 二级: 'orange', 橙色: 'orange',
  一般: 'yellow', 三级: 'yellow', 黄色: 'yellow',
  低风险: 'blue', 低: 'blue', 四级: 'blue', 蓝色: 'blue',
}[value] || null)

const closed = status => ['已闭环', '已验收', '已关闭', 'closed'].includes(String(status || '').toLowerCase())
const searchableHazard = hazard => [hazard.category, hazard.title, hazard.location, hazard.description, hazard.measure, hazard.rectificationPlan].filter(Boolean).join(' ')
export function riskScenario(hazard) {
  const category = RISK_SCENARIOS.find(s => s.pattern.test(hazard.category || ''))
  if (category) return category.id
  const text = searchableHazard(hazard)
  return RISK_SCENARIOS.find(s => s.pattern.test(text))?.id || null
}

export function buildRiskMatrix(hazards) {
  const open = hazards.filter(h => !closed(h.status))
  const groups = RISK_SCENARIOS.map(s => {
    const records = hazards.filter(h => riskScenario(h) === s.id)
    const rows = records.filter(h => !closed(h.status))
    return { ...s, records, rows, closed: records.length - rows.length,
      ungraded: rows.filter(h => !riskLevel(h.level)),
      cells: RISK_LEVELS.map(level => ({ ...level, rows: rows.filter(h => riskLevel(h.level) === level.id) })),
    }
  })
  return { groups, unmatched: open.filter(h => !riskScenario(h)).length }
}

export function scenarioPermits(permits, scenario) {
  const match = RISK_SCENARIOS.find(s => s.id === scenario)
  if (!match) return []
  return permits.filter(p => ['待审批', '作业中'].includes(p.status) && match.pattern.test((p.kind || '') + ' ' + (p.location || '')))
}
