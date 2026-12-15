// 坐标与标高只表达工艺层次；颜色和告警只来自实测采样。
export const STAGES = [
  { key: 'source', name: '水源地', x: -22, y: 0.15, z: -1.8, color: 0x5bafbb },
  { key: 'factory', name: '净水厂', x: -11, y: 0.55, z: 0.7, color: 0x64cbdc },
  { key: 'network', name: '主干管网', x: 0, y: 0.05, z: -0.8, color: 0x65aaf0 },
  { key: 'tank', name: '二供水箱', x: 11, y: 1.1, z: 0.8, color: 0x79dfca },
  { key: 'tap', name: '末梢用户', x: 22, y: 0.35, z: -0.4, color: 0x9bcdf0 },
]
export const QUALITY_TONES = Object.freeze({ rich: 0x69cfff, safe: 0x57ddc0, near: 0xffcd78, low: 0xff647c, missing: 0x667a90, turb: 0xffb65c })
export const valueOf = value => value == null || String(value).trim() === '' || !Number.isFinite(Number(value)) ? null : Number(value)

export function stageOf(point) {
  const kind = point.stage || point.kind
  if (['source', 'raw', 'intake'].includes(kind)) return 'source'
  if (['tank', 'secondary', 'secondary_supply'].includes(kind)) return 'tank'
  return ['factory', 'network', 'tap'].includes(kind) ? kind : 'network'
}

export function thresholds(point, limits) {
  const kind = stageOf(point)
  // 原水不套用饮用水限值；采样点自身限值优先。
  return {
    clMin: valueOf(point.clMin) ?? (kind === 'source' ? null : valueOf(kind === 'factory' ? limits.clFactory : limits.clTap)),
    clMax: valueOf(point.clMax) ?? (kind === 'source' ? null : valueOf(limits.clMax)),
    turbMax: valueOf(limits.turb), phMin: valueOf(limits.phMin) ?? 6.5, phMax: valueOf(limits.phMax) ?? 8.5,
  }
}

export function outOfRange(point, key, limits) {
  const value = valueOf(point[key]), range = thresholds(point, limits)
  if (value == null) return false
  if (key === 'cl') return (range.clMin != null && value < range.clMin) || (range.clMax != null && value > range.clMax)
  if (key === 'turb') return range.turbMax != null && value > range.turbMax
  return value < range.phMin || value > range.phMax
}

export function alertOf(point, limits) {
  return ['cl', 'turb', 'ph'].some(key => outOfRange(point, key, limits)) ? 'bad' : point.issues?.length ? 'issue' : null
}

export function stageMean(points, stage) {
  const average = { stage: stage.key }
  for (const key of ['cl', 'turb', 'ph']) {
    const values = points.map(point => valueOf(point[key])).filter(value => value != null)
    average[key] = values.length ? values.reduce((sum, value) => sum + value, 0) / values.length : null
  }
  return average
}
