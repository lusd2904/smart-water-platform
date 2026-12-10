export const GREEN = '#16a34a'
export const RED = '#dc2626'
export const ORANGE = '#d97706'
export const BLUE = '#1677ff'

export const rateColor = r => (r >= 98 ? GREEN : r >= 95 ? BLUE : r >= 90 ? ORANGE : RED)

export const pct = v => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : Number(v).toFixed(2))

export function offlineText(sec) {
  if (sec == null) return '--'
  if (sec < 0) return '从未上报'
  if (sec === 0) return '在线'
  const s = Math.floor(sec)
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (d) return `${d} 天 ${h} 小时`
  if (h) return `${h} 小时 ${m} 分`
  if (m) return `${m} 分`
  return `${s} 秒`
}

export const LINK = { online: ['在线', 'green'], delay: ['延迟', 'orange'], offline: ['离线', 'red'], idle: ['空闲', 'gray'] }
