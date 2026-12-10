// 污水厂板块（孪生/生产/水质/污泥）扩展接口，后端见 backend/internal/handler/ext_wwtp.go
import { http } from '../../../api'

export const wapi = {
  unitStats: id => http.get(`/wwtp/plants/${id}/unit-stats`),
  compliance: params => http.get('/wwtp/compliance', { params }),
  alarms: params => http.get('/wwtp/alarms', { params }),
  // T25 第 1 批：厂级态势。plantId 不在当前 PlantIDs 内时后端返回 403。
  productionDetail: id => http.get(`/wwtp/production/${id}/detail`),
  qualityDetail: params => http.get('/wwtp/quality/detail', { params }),
  controlEval: id => http.get(`/wwtp/control/${id}/eval`),
  alarmAnchors: id => http.get(`/wwtp/plants/${id}/alarm-anchors`),
  predictExt: plantId => http.get('/wwtp/predict/ext', { params: { plantId } }),
  askCatalog: () => http.get('/wwtp/ask/catalog'),
}

// 时间范围预设 → 指标 DSL 的 timeRange/粒度
export const RANGES = [
  { k: '24h', t: '24小时', preset: 'last_24h', gran: 'hour' },
  { k: '7d', t: '7天', preset: 'last_7d', gran: 'hour' },
  { k: '30d', t: '30天', preset: 'last_30d', gran: 'day' },
]
export const rangeOf = k => RANGES.find(r => r.k === k) || RANGES[0]

// 时间维度标签缩短：2026-12-08 13:00 → 12-08 13时 ；2026-12-08 → 12-08
export const shortDim = d => {
  const s = String(d)
  if (s.length >= 16) return s.slice(5, 13) + '时'
  if (s.length === 10) return s.slice(5)
  return s
}
