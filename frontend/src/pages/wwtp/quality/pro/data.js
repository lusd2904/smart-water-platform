// GB 18918-2002 表 1 一级 A 对标参考；许可证是运行判定的唯一限值来源。
// 氨氮括号值、TP 建厂年份与回用要求以许可证为准，不按季节自动套用。
export const FACTORS = [
  { key: 'cod', code: 'cod_out', name: 'COD', unit: 'mg/L', reference: 50 },
  { key: 'bod5', code: 'bod_out', name: 'BOD₅', unit: 'mg/L', reference: 10 },
  { key: 'ss', code: 'ss_out', name: 'SS', unit: 'mg/L', reference: 10 },
  { key: 'nh3', code: 'nh3_out', name: '氨氮', unit: 'mg/L', reference: 5 },
  { key: 'tn', code: 'tn_out', name: '总氮', unit: 'mg/L', reference: 15 },
  { key: 'tp', code: 'tp_out', name: '总磷', unit: 'mg/L', reference: 0.5 },
  { key: 'ph', code: 'ph_out', name: 'pH', unit: '', reference: 9, lower: 6 },
  { key: 'fecal', code: 'fecal_out', name: '粪大肠菌群', unit: '个/L', reference: 1000 },
]
export const PAIRS = [
  { input: 'cod_in', output: 'cod_out', name: 'COD', color: '#38bdf8' },
  { input: 'nh3_in', output: 'nh3_out', name: '氨氮', color: '#2dd4bf' },
  { input: 'tn_in', output: 'tn_out', name: '总氮', color: '#fbbf24' },
  { input: 'tp_in', output: 'tp_out', name: '总磷', color: '#a78bfa' },
]
export const CODES = [...new Set([...FACTORS.map(f => f.code), ...PAIRS.map(f => f.input)])]
export const number = value => value == null || value === '' || !Number.isFinite(Number(value)) ? null : Number(value)
export const display = (value, digits = 2) => number(value) == null ? '—' : Number(value).toFixed(digits)
export const escape = value => String(value ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c])

export function calendarDays(days, now = Date.now()) {
  const end = new Date(now + 8 * 3600000).toISOString().slice(0, 10)
  const endMs = Date.parse(end + 'T00:00:00Z')
  // 滚动 N 天包含首尾两个不完整自然日，共 N+1 格。
  return Array.from({ length: days + 1 }, (_, i) => new Date(endMs - (days - i) * 86400000).toISOString().slice(0, 10))
}

export function aggregate(points = [], dates, flags = []) {
  const dateMap = new Map(dates.map(day => [day.slice(5), day]))
  const quality = new Map(flags.map(p => [p.t, p.q]))
  const buckets = new Map()
  const seen = new Set()
  points.forEach(([time, raw]) => {
    const value = number(raw), date = dateMap.get(String(time).slice(0, 5))
    if (!date || value == null || seen.has(time)) return
    seen.add(time)
    const bucket = buckets.get(date) || { sum: 0, count: 0, min: Infinity, max: -Infinity, invalid: 0 }
    // 四项在线因子使用接口质控标记；其余因子原始小时数据另在页面标注。
    const q = quality.get(String(time).slice(0, 8) + ':00')
    if (q != null && q !== 0) bucket.invalid++
    else {
      bucket.sum += value; bucket.count++
      bucket.min = Math.min(bucket.min, value); bucket.max = Math.max(bucket.max, value)
    }
    buckets.set(date, bucket)
  })
  return buckets
}

export function periodMean(buckets) {
  const rows = [...buckets.values()].filter(row => row.count)
  return rows.length ? rows.reduce((sum, row) => sum + row.sum / row.count, 0) / rows.length : null
}

export function referenceRatio(factor, value) {
  if (number(value) == null) return null
  // pH 双边区间：中心 7.5 为 0%，任一边界为 100%。
  return factor.lower == null ? value / factor.reference * 100 : Math.abs(value - 7.5) / 1.5 * 100
}

export function assess(factor, bucket, permit, track) {
  const limit = number(track === 'daily' ? permit?.dailyLimit : permit?.instantLimit)
  const daily = track === 'daily'
  const value = bucket?.count ? daily ? bucket.sum / bucket.count : bucket.max : null
  if (limit == null || limit <= 0) return { status: 0, label: '限值未配置', value, limit: null }
  if (value == null) return { status: 0, label: bucket?.invalid ? '质控数据无效' : '缺测', value: null, limit }
  const over = value > limit || (factor.lower != null && (daily ? value : bucket.min) < factor.lower)
  if (over) return { status: 3, label: '超限', value, limit }
  if (bucket.count < 24) return { status: 1, label: '数据不足，暂未见超限', value, limit }
  return { status: 2, label: '达标', value, limit }
}

export function reductionRows(series, dates, flags = {}) {
  return PAIRS.map(pair => {
    const input = new Map((series[pair.input] || []).map(([time, raw]) => [time, number(raw)]))
    const matchedIn = [], matchedOut = []
    const quality = new Map((flags[pair.output] || []).map(p => [p.t, p.q]))
    ;(series[pair.output] || []).forEach(([time, raw]) => {
      const a = input.get(time), b = number(raw)
      const q = quality.get(String(time).slice(0, 8) + ':00')
      if (a == null || b == null || a <= 0 || b < 0 || (q != null && q !== 0)) return
      matchedIn.push([time, a]); matchedOut.push([time, b])
    })
    const ins = aggregate(matchedIn, dates), outs = aggregate(matchedOut, dates)
    return { ...pair, values: dates.map(date => {
      const a = ins.get(date), b = outs.get(date)
      if (!a?.count || !b?.count) return null
      return +((1 - b.sum / a.sum) * 100).toFixed(2)
    }) }
  })
}
