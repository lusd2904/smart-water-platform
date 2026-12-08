// 驾驶舱模块公共口径/工具（只放配置与计算，不放业务数据）
export const LIMITS_KEYS = [
  { k: 'cod_out', n: 'COD' }, { k: 'nh3_out', n: '氨氮' }, { k: 'tn_out', n: '总氮' }, { k: 'tp_out', n: '总磷' },
]
// 时间范围预设 → 天数（用于负荷率等日均折算）
export const RANGES = [
  { v: 'yesterday', n: '昨日' }, { v: 'last_7d', n: '近7天' }, { v: 'last_30d', n: '近30天' },
  { v: 'this_month', n: '本月' }, { v: 'last_month', n: '上月' },
]
export function rangeDays(preset) {
  const now = new Date()
  switch (preset) {
    case 'yesterday': return 1
    case 'last_24h': return 1
    case 'last_7d': return 7
    case 'last_30d': return 30
    case 'this_month': return Math.max((now - new Date(now.getFullYear(), now.getMonth(), 1)) / 864e5, 1 / 24)
    case 'last_month': return new Date(now.getFullYear(), now.getMonth(), 0).getDate()
    default: return 1
  }
}
// 经营测算单价（演示口径，可在此配置）
export const PRICE = { power: 0.65, pac: 2.2, carbon: 3.5, sludge: 280 }
export const PRICE_TEXT = `电价 ${PRICE.power} 元/kWh · PAC ${PRICE.pac} 元/kg · 碳源 ${PRICE.carbon} 元/kg · 污泥处置 ${PRICE.sludge} 元/t`

export const ratioColor = r => r == null ? '#8aa' : r >= 1 ? '#ff4d4f' : r >= .8 ? '#ffc53d' : '#2ee6a6'
export const byPlantMap = rows => Object.fromEntries((rows || []).map(r => [r.plantId, r]))

// 今日日期串 YYYY-MM-DD（剔除当日不完整数据用）
export const todayStr = () => { const d = new Date(), p = n => String(n).padStart(2, '0'); return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}` }

// ===== T12 经营管理口径（可配置） =====
// 水费结算单价（元/m³，按处理量结算）
export const TARIFF = 1.2
// 年度预算单价（元/m³·设计规模）：区间预算 = 设计规模(万m³/d)×1e4×区间天数×单价
export const BUDGET = { power: 0.16, drug: 0.095, sludge: 0.19, labor: 0.15, repair: 0.30 }
export const COST_ITEMS = [
  { k: 'power', n: '电费', c: '#2fb4ff' }, { k: 'drug', n: '药剂费', c: '#2ee6a6' }, { k: 'sludge', n: '污泥处置费', c: '#b37feb' },
  { k: 'labor', n: '人工(运维保养)', c: '#ffc53d' }, { k: 'repair', n: '维修(含大修)', c: '#ff8a3d' },
]
// 由运行量 + 维保费用计算全成本（元）
export function fullCost(m = {}, mt = {}) {
  const power = (m.power || 0) * PRICE.power, drug = (m.pac || 0) * PRICE.pac + (m.carbon || 0) * PRICE.carbon
  const sludge = (m.sludge || 0) * PRICE.sludge, labor = mt.upkeep || 0, repair = mt.repair || 0
  const total = power + drug + sludge + labor + repair, inflow = m.inflow || 0, revenue = inflow * TARIFF
  return { power, drug, sludge, labor, repair, total, inflow, revenue, profit: revenue - total,
    margin: revenue ? (revenue - total) / revenue * 100 : null, ton: inflow ? total / inflow : null }
}
export const budgetOf = (capacity, days) => Object.fromEntries(Object.entries(BUDGET).map(([k, u]) => [k, capacity * 1e4 * days * u]))

// ===== T12 项目建设 / 安全 字典 =====
export const PROJ_TYPES = ['提标改造', '管网修复', '泵站', '农污', '信息化']
export const PROJ_STATUS = ['规划', '招标', '在建', '验收', '完工']
export const PROJ_STATUS_C = { 规划: '#8aa', 招标: '#b37feb', 在建: '#2fb4ff', 验收: '#ffc53d', 完工: '#2ee6a6' }
export const HZ_LEVEL_C = { 重大: 'red', 较大: 'orange', 一般: 'yellow' }
export const HZ_STATUS_C = { 待整改: 'red', 整改中: 'orange', 待验收: 'yellow', 已闭环: 'green' }
export const HZ_NEXT = { 待整改: '整改中', 整改中: '待验收', 待验收: '已闭环' }
// 有限空间气体合格判定（GB 8958 / 有限空间作业规范）
export const GAS_OK = { o2: [19.5, 23.5], h2s: 10, ch4: 10 }
