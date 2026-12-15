// Shared calculation rules. Missing readings stay null; all chart money uses 元/m³.
export const number = value => value == null || value === '' || typeof value === 'boolean' || !Number.isFinite(Number(value)) ? null : Number(value)
export const pick = (row, keys) => keys.map(key => number(row?.[key])).find(value => value != null) ?? null
export const sumKnown = values => {
  const known = values.map(number).filter(value => value != null)
  return known.length ? known.reduce((sum, value) => sum + value, 0) : null
}
const bounded = value => Math.max(0, Math.min(100, value))

export function costBreakdown(total, depreciation = .12) {
  if (!(number(total?.inflow) > 0) || number(depreciation) == null || depreciation < 0) return null
  const parts = [
    ['drug', '药耗', '#2ee6a6'], ['power', '电耗', '#2fb4ff'], ['labor', '人工', '#ffc53d'],
    ['depreciation', '折旧', '#b37feb'], ['sludge', '污泥处置', '#ff8a3d'], ['repair', '维修', '#5f89ff'],
  ].map(([key, name, color]) => ({ key, name, color, value: key === 'depreciation' ? depreciation : number(total[key]) == null ? null : total[key] / total.inflow }))
  if (parts.some(part => part.value == null || part.value < 0)) return null
  let cumulative = 0
  const steps = parts.map(part => { const base = cumulative; cumulative += part.value; return { ...part, base } })
  return { parts: steps, ton: cumulative, amount: cumulative * total.inflow, depreciation, operatingTon: cumulative - depreciation }
}

// A plant can only inherit its actual region's supply result, never the group total.
export function supplyForRegion(supply, region) {
  if (!supply || !region) return null
  if (supply.scope?.org === region.name) return { supply: number(supply.kpi?.supplyY), sales: number(supply.kpi?.salesY), nrw: number(supply.kpi?.nrw) }
  return (supply.byUnit || []).find(row => row.name === region.name) || null
}

export function balanceFallback(summary, plants, supply) {
  const scoped = supplyForRegion(supply, summary)
  const input = number(scoped?.supply), sales = number(scoped?.sales)
  return {
    unit: '万m³/d', period: '昨日', supply: input, legal: sales,
    gap: input != null && sales != null ? input - sales : null,
    collection: null, treatment: number(summary?.inflowYesterday) ?? sumKnown((plants || []).map(p => p.inflowYesterday)),
    reuse: null, discharge: null, selfUse: null,
    note: '聚合推算：供售水按同名区域匹配；合法用水仅有计费售水，未含免费授权用水。污水取昨日处理量，收集、回用及排放缺项留空。',
  }
}

export function normalizeBalance(data) {
  const root = data?.balance || data?.summary || data || {}
  return {
    unit: data?.unit || root.unit || '接口单位待确认', period: data?.periodLabel || root.periodLabel || '接口统计期',
    supply: pick(root, ['supplyVolume', 'totalSupply', 'supply']),
    gap: pick(root, ['productionSalesGap', 'nonRevenueWater', 'loss']),
    legal: pick(root, ['authorizedUse', 'legalUse', 'salesVolume', 'sales']),
    collection: pick(root, ['collectedVolume', 'sewageCollected', 'collection']),
    treatment: pick(root, ['treatedVolume', 'treatmentVolume', 'treated', 'treatment']),
    reuse: pick(root, ['reuseVolume', 'reclaimedReuse', 'reuse']),
    discharge: pick(root, ['effluentVolume', 'dischargeVolume', 'discharge', 'effluent', 'tailwater']),
    selfUse: pick(root, ['selfUse', 'plantUse']), note: data?.caliberNote || data?.caliber || '',
  }
}

// The first two dimensions reward lower NRW/cost. Carbon combines green share
// with net indirect emissions; the metric named "carbon" is dosing carbon source.
export function scoreBenchmark(rows) {
  const positive = key => rows.map(row => number(row[key])).filter(v => v != null && v >= 0)
  const costs = positive('costTon'), carbons = positive('carbonIntensity')
  const bestCost = costs.length ? Math.min(...costs) : null
  const bestCarbon = carbons.length ? Math.min(...carbons) : null
  const inverse = (value, best) => value == null || best == null ? null : value === 0 ? 100 : bounded(best / value * 100)
  return rows.map(row => ({ ...row, scores: [
    number(row.nrw) == null ? null : bounded(100 - row.nrw),
    inverse(number(row.costTon), bestCost),
    number(row.dailyCompRate) == null ? null : bounded(row.dailyCompRate),
    number(row.greenShare) == null || number(row.carbonIntensity) == null ? null : .5 * bounded(row.greenShare) + .5 * inverse(row.carbonIntensity, bestCarbon),
  ] }))
}
