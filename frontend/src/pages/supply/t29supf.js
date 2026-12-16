// Supply read adapters: preserve missing values and keep provenance attached.
export const t29supfSources = { measured: '实测', seed: '演示/台账种子', estimated: '推算', missing: '缺测' }
export const t29supfStates = { quality_error: '坏质量', non_measured: '非实测', stale: '过期', missing: '未接入', unbound: '未接入', ambiguous: '绑定重复', ambiguous_binding: '绑定重复', missing_daily_counter: '未接入同日计量', measured: '实测', good: '实测' }
export const t29supfNumber = value => value == null || typeof value === 'boolean' || (typeof value === 'string' && value.trim() === '') || !Number.isFinite(Number(value)) ? null : Number(value)
export const t29supfState = reading => t29supfStates[reading?.state || reading?.quality] || (reading?.source === 'measured' && reading?.q === 0 && reading?.value != null ? '实测' : '未接入')
export const t29supfUsable = reading => !!reading && reading.source === 'measured' && reading.isDemo !== true && reading.q === 0 && !['unbound', 'quality_error', 'non_measured', 'stale', 'missing', 'ambiguous', 'ambiguous_binding', 'missing_daily_counter'].includes(reading.state || reading.quality) && t29supfNumber(reading.value) != null
export const t29supfValue = reading => t29supfUsable(reading) ? t29supfNumber(reading.value) : null
export const t29supfTime = reading => {
  const value = reading?.asOf || reading?.collectedAt
  return value && Number.isFinite(Date.parse(value)) ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : '--'
}
export const t29supfReadingText = (reading, digits = 2, unit = '') => {
  if (!t29supfUsable(reading)) return '缺测（' + t29supfState(reading) + '）'
  const value = t29supfNumber(reading.value)
  return (value == null ? String(reading.value) : value.toLocaleString('zh-CN', { maximumFractionDigits: digits })) + (unit ? ' ' + unit : '')
}
export const t29supfReadingDetail = (reading, digits = 2, unit = '') => t29supfReadingText(reading, digits, unit) + ' · ' + (t29supfSources[reading?.source] || '缺测') + ' · 采集 ' + t29supfTime(reading)
export const t29supfQualityKnown = row => row?.isDemo !== true && ['cl', 'turb', 'ph'].every(key => t29supfValue(row?.readings?.[key]) != null)
export const t29supfSum = values => values.length && values.every(value => t29supfNumber(value) != null) ? values.reduce((sum, value) => sum + Number(value), 0) : null
export const t29supfMax = values => values.length && values.every(value => t29supfNumber(value) != null) ? Math.max(...values.map(Number)) : null
export const t29supfHasChartData = option => (option?.series || []).some(series => (series.data || []).some(point => {
  const value = point && !Array.isArray(point) && typeof point === 'object' ? point.value : point
  return t29supfNumber(Array.isArray(value) ? value.at(-1) : value) != null
}))
export const t29supfChartOption = option => ({ ...option, series: (option?.series || []).map(series => ({ ...series, ...(series.type === 'line' ? { connectNulls: false } : {}) })) })

// Read each field independently: a row can have one measured point and another missing point.
const t29supfReadingAliases = { flowM3h: 'flow', pressMPa: 'press', velocityMs: 'velocity' }
export const t29supfScalar = (row, key) => {
  const reading = row?.readings?.[key] || row?.readings?.[t29supfReadingAliases[key]]
  return reading ? t29supfValue(reading) : row?.source === 'measured' && row.isDemo !== true && row.q === 0 && (!row.state || row.state === 'measured') ? t29supfNumber(row[key]) : null
}
export const t29supfLabels = { press: '压力', pressMPa: '压力', outP: '出口压力', inP: '进口压力', flow: '流量', flowM3h: '流量', cl: '余氯', turb: '浊度', ph: 'pH', temp: '水温', level: '水位', tankPct: '液位', output: '出水流量', pumpsOn: '运行台数', status: '设备状态', door: '门禁', kwhDay: '日电量', volumeDay: '日水量', coagTurb: '沉淀浊度', headLoss: '水头损失', contactMin: '接触时间', freqHz: '机组频率' }
