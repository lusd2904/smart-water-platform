// 与后端 drFloodWaterlog 保持一致：只有 30 分钟内、质量正常的 IoT 读数参与实时预警。
export const FLOOD_DEPTH_CM = { wet: 0.5, yellow: 15, red: 27 }
export const IOT_FRESH_MS = 30 * 60 * 1000
export const SOURCE_META = {
  iot: { label: '实时 IoT', color: '#22d3ee', hud: 'cyan' },
  seed: { label: '演示数据', color: '#a78bfa', hud: 'purple' },
  stale: { label: '陈旧数据', color: '#94a3b8', hud: 'gray' },
}
export const pointSourceMeta = point => SOURCE_META[point?.source] || SOURCE_META.seed
export const isFreshIot = point => point?.source === 'iot' && point.freshness === 'fresh'
export const waterlogLevel = depth => depth > FLOOD_DEPTH_CM.red ? 'red' : depth > FLOOD_DEPTH_CM.yellow ? 'yellow' : depth > FLOOD_DEPTH_CM.wet ? 'blue' : 'none'

// 页面保持打开时也会自然过期；旧接口缺少来源或观测时间时按演示处理。
export function currentWaterlog(point, now = Date.now()) {
  const observed = Date.parse(point.observedAt)
  let source = SOURCE_META[point.source] ? point.source : 'seed'
  if (source === 'iot' && (!Number.isFinite(observed) || point.freshness !== 'fresh' || now - observed > IOT_FRESH_MS || observed > now)) source = 'stale'
  return {
    ...point, source,
    freshness: source === 'iot' ? 'fresh' : source === 'stale' ? 'stale' : 'demo',
    freshnessMinutes: Number.isFinite(observed) ? Math.max(0, Math.ceil((now - observed) / 60000)) : null,
  }
}
