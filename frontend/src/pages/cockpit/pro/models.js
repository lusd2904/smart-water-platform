// Shared calculation rules. Missing readings stay null; all chart money uses 元/m³.
export const number = value => value == null || value === '' || typeof value === 'boolean' || !Number.isFinite(Number(value)) ? null : Number(value)
export const pick = (row, keys) => keys.map(key => number(row?.[key])).find(value => value != null) ?? null
export const sumKnown = values => {
  const known = values.map(number).filter(value => value != null)
  return known.length ? known.reduce((sum, value) => sum + value, 0) : null
}
const bounded = value => Math.max(0, Math.min(100, value))
const ratioPct = (numerator, denominator) => numerator == null || denominator == null || denominator <= 0
  ? null : number(numerator / denominator * 100)

const addBalanceMetrics = balance => {
  const nrwRate = ratioPct(balance.gap, balance.supply)
  const collectionRate = ratioPct(balance.collection, balance.legal)
  const reuseRate = ratioPct(balance.reuse, balance.treatment)
  return {
    ...balance,
    nrwRate,
    nrwPct: nrwRate,
    collectionRate,
    sewageCollectionRate: collectionRate,
    reuseRate,
    reusePct: reuseRate,
  }
}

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
  return addBalanceMetrics({
    unit: '万m³/d', period: '昨日', supply: input, legal: sales,
    gap: input != null && sales != null ? input - sales : null,
    collection: null, treatment: number(summary?.inflowYesterday) ?? sumKnown((plants || []).map(p => p.inflowYesterday)),
    reuse: null, discharge: null, selfUse: null,
    note: '聚合推算：供售水按同名区域匹配；合法用水仅有计费售水，未含免费授权用水。污水取昨日处理量，收集、回用及排放缺项留空。',
  })
}

const balanceText = value => typeof value === 'string' ? value.trim() : ''
const balanceSource = sources => sources.includes('demo') ? 'demo' : sources.includes('estimated') ? 'estimated' : sources.find(Boolean) || ''

function balancePeriod(data, root) {
  const label = balanceText(data?.periodLabel) || balanceText(root.periodLabel) || balanceText(data?.period)
  if (label) return label
  const period = data?.period || root.period
  const from = typeof period?.from === 'string' ? Date.parse(period.from) : NaN
  const to = typeof period?.to === 'string' ? Date.parse(period.to) : NaN
  if (!Number.isFinite(from) || !Number.isFinite(to) || to < from) return '接口统计期'
  if (Math.abs(to - from - 86400000) < 1000) return '近24小时口径'
  return `${period.from.replace('T', ' ')} 至 ${period.to.replace('T', ' ')}`
}

export function normalizeBalance(data) {
  const roots = [data?.balance, data?.summary, data].filter(root => root && typeof root === 'object')
  const root = roots[0] || {}
  const items = Array.isArray(data?.items) ? data.items : []
  const fields = {
    supply: ['supply', 'supplyVolume', 'totalSupply'],
    legal: ['sales', 'authorizedUse', 'legalUse', 'salesVolume', 'legal'],
    gap: ['productionSalesGap', 'gap', 'nonRevenueWater', 'loss'],
    collection: ['inflow', 'collectedVolume', 'sewageCollected', 'collection'],
    treatment: ['treated', 'treatedVolume', 'treatmentVolume', 'treatment'],
    reuse: ['reuse', 'reuseVolume', 'reclaimedReuse'],
    discharge: ['tailwater', 'effluentVolume', 'dischargeVolume', 'discharge', 'effluent'],
    selfUse: ['residual', 'selfUse', 'plantUse'],
  }
  const declaredUnit = balanceText(data?.unit) || balanceText(root.unit)
  const readings = Object.fromEntries(Object.entries(fields).map(([name, aliases]) => {
    let raw
    for (const candidate of roots) {
      const key = aliases.find(key => Object.hasOwn(candidate, key) && candidate[key] !== undefined)
      if (key) { raw = candidate[key]; break }
    }
    const item = aliases.map(key => items.find(item => item?.key === key)).find(Boolean)
    if (raw === undefined && item) raw = item
    const wrapped = raw && typeof raw === 'object' && !Array.isArray(raw) ? raw : null
    const value = wrapped ? wrapped.value : raw
    return [name, {
      // Explicit nulls are authoritative, including when another alias has a value.
      present: raw !== undefined,
      value: typeof value === 'number' || (typeof value === 'string' && value.trim()) ? number(value) : null,
      unit: balanceText(wrapped?.unit) || balanceText(item?.unit) || declaredUnit,
      source: balanceText(wrapped?.source) || balanceText(item?.source) || balanceText(data?.source),
      basis: balanceText(wrapped?.basis) || balanceText(item?.basis),
    }]
  }))

  // Keep a legacy top-level unit. For per-reading contracts, prefer compact daily
  // volumes; only convert an explicitly declared m³/d or 万m³/d reading.
  const firstUnit = Object.values(readings).find(reading => reading.unit)?.unit || ''
  const targetUnit = declaredUnit || (firstUnit === 'm³/d' ? '万m³/d' : firstUnit)
  for (const reading of Object.values(readings)) {
    const factor = reading.unit === 'm³/d' && targetUnit === '万m³/d' ? 1 / 10000
      : reading.unit === '万m³/d' && targetUnit === 'm³/d' ? 10000 : null
    if (factor != null) {
      if (reading.value != null) reading.value = number(reading.value * factor)
      reading.unit = targetUnit
    }
  }
  const { supply, legal, gap } = readings
  if (!gap.present && supply.value != null && legal.value != null && supply.unit === legal.unit) {
    gap.value = number(Math.max(0, supply.value - legal.value))
    gap.unit = supply.unit
    gap.source = balanceSource([supply.source, legal.source])
    gap.basis = '供水 − 合法用水（产销差量，下限为0）'
  }
  const knownUnits = [...new Set(Object.values(readings).map(reading => reading.unit).filter(Boolean))]
  const unit = knownUnits.length > 1 ? '分项单位' : knownUnits[0] || '接口单位待确认'
  const result = {
    unit, period: balancePeriod(data, root), periodRange: data?.period || root.period || null,
    source: balanceText(data?.source) || balanceSource(Object.values(readings).map(reading => reading.source)),
    note: balanceText(data?.note) || balanceText(root.note) || balanceText(data?.caliberNote) || balanceText(data?.caliber),
    units: {}, sources: {}, basis: {},
  }
  for (const [name, reading] of Object.entries(readings)) {
    result[name] = reading.value
    result.units[name] = reading.unit || (reading.value == null && knownUnits.length === 1 ? unit : '接口单位待确认')
    result.sources[name] = reading.source
    result.basis[name] = reading.basis
  }
  result.residual = result.selfUse
  return addBalanceMetrics(result)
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
