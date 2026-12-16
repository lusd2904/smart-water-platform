export const SOURCE_LABELS = { measured: '实测', estimated: '估算', seed: '种子', missing: '缺测' }

// Keep missing values separate from real zeroes, including contradictory payloads.
export function metricNumber(record, key) {
  const value = record?.[key]
  return record?.source === 'missing' || typeof value !== 'number' || !Number.isFinite(value) ? null : value
}

export function metricText(record, key, unit = '', digits = 1) {
  const value = metricNumber(record, key)
  return value == null ? '缺测' : value.toLocaleString('zh-CN', { maximumFractionDigits: digits }) + (unit ? ' ' + unit : '')
}

export function timeText(value) {
  if (!value) return '时间缺测'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) || date.getFullYear() < 1900 ? '时间缺测' : date.toLocaleString('zh-CN', { hour12: false })
}

export function metaText(record) {
  const source = record?.source
  const label = SOURCE_LABELS[source] || (source ? '来源 ' + source : '缺测')
  return label + (record?.isDemo === true ? ' · 演示' : '') + ' · 截至 ' + timeText(record?.asOf)
}

export const measuredValid = record => record?.source === 'measured' && record?.isDemo !== true && record?.valid === true

export function overflowState(record) {
  if (!record || record.source === 'missing') return { alarm: false, label: '缺测', color: 'gray' }
  if (!measuredValid(record)) return { alarm: false, label: '待核实', color: 'amber' }
  return record.alarmGrade === 'overflow'
    ? { alarm: true, label: '溢流告警', color: 'red' }
    : { alarm: false, label: record.active === true ? '未定级记录' : '已结束记录', color: 'gray' }
}

export function overflowCounts(summary) {
  const items = Array.isArray(summary?.items) ? summary.items : null
  const total = metricNumber(summary, 'totalCount')
  const available = total != null && items != null
  return {
    total,
    pending: available ? items.filter(item => !measuredValid(item)).length : null,
    confirmed: available ? items.filter(measuredValid).length : null,
    volumes: available ? items.filter(item => measuredValid(item) && metricNumber(item, 'volumeM3') != null).length : null,
    samples: available ? items.length : null,
  }
}

export function energyEligible(record) {
  const head = metricNumber(record, 'headUnitKwh')
  const volume = metricNumber(record, 'unitKwhPerKm3')
  return measuredValid(record) && head != null && head >= 0 && volume != null && volume >= 0
}

// The backend returns at most 12 ranked stations. Absence from that list alone
// does not establish missing data. Only a returned energy object can do so.
export function energyGroups(entries, stations, selectedScada, coverage) {
  const records = Array.isArray(entries) ? entries : []
  const ranked = records.filter(energyEligible)
  const coverageItems = Array.isArray(coverage?.items) ? coverage.items : null
  if (coverageItems) {
    const missing = coverageItems.filter(item => item?.status === 'missing')
    const reference = coverageItems.filter(item => item?.status === 'eligible_not_ranked' || item?.status === 'invalid')
    return { ranked, missing, reference, unknown: [], returned: records.length, coverage: true, coverageSummary: coverage }
  }
  const excluded = new Map(records.filter(item => !energyEligible(item)).map(item => [String(item.id), item]))
  const rankedIds = new Set(ranked.map(item => String(item.id)))
  if (selectedScada?.station && ['sewage', 'integrated', 'rain'].includes(selectedScada.station.kind) && selectedScada.energy && !rankedIds.has(String(selectedScada.station.id))) {
    excluded.set(String(selectedScada.station.id), { ...selectedScada.station, ...selectedScada.energy })
  }
  const missing = [], reference = []
  for (const record of excluded.values()) {
    if (metricNumber(record, 'headUnitKwh') == null || metricNumber(record, 'unitKwhPerKm3') == null) missing.push(record)
    else reference.push(record)
  }
  const unknown = (Array.isArray(stations) ? stations : []).filter(station =>
    ['sewage', 'integrated', 'rain'].includes(station.kind) && !rankedIds.has(String(station.id)) && !excluded.has(String(station.id)))
  return { ranked, missing, reference, unknown, returned: records.length, coverage: false, coverageSummary: null }
}
