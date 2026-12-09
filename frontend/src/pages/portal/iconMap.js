// T23 门户私有图标映射：把 biz/menu.js 的 pic 旧名、navGroups 的分组图标、驾驶舱 code 映射到 hud Icon 的 PATHS 名
// （旧的 ./icons.jsx 仍被驾驶舱 widgets / Safety / Overview 引用，保留不动，门户本身不再使用）
import { PATHS } from '../../components/hud'

const COCKPIT = { cockpit: 'building', ai: 'spark', drainage: 'cloudRain', wwtp: 'cpu', supply: 'drop', hydro: 'wave' }

const PIC = {
  layout: 'grid', flask: 'flask', tool: 'wrench', pump: 'pump', shield: 'shield', house: 'home',
  report: 'file', user: 'users', chat: 'headset', db: 'db', ai: 'bot', gear: 'settings', eye: 'eye',
  cockpit: 'gauge', water: 'drop', drain: 'cloudRain', plant: 'factory', hydro: 'wave',
}

const has = n => !!(n && PATHS && PATHS[n])

// biz 卡片 / 分组图标
export const picIcon = n => PIC[n] || (has(n) ? n : 'grid')

// 驾驶舱节点：优先按 code，其次按后端给的 icon
export const cockpitIcon = node => COCKPIT[node?.code] || PIC[node?.icon] || (has(node?.icon) ? node.icon : 'grid')
