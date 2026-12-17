import React, { useEffect, useState } from 'react'
import { BizIcon, Tag, fmtT } from '../kit'

export const ALARM_LEVELS = {
  1: { code: 1, label: '严重', legacy: '紧急', short: 'L1', color: 'red', slaHours: 2, ackMinutes: 30, desc: '30分钟内响应 · 2小时闭环' },
  2: { code: 2, label: '重要', legacy: '重要', short: 'L2', color: 'orange', slaHours: 8, ackMinutes: 120, desc: '2小时内响应 · 8小时闭环' },
  3: { code: 3, label: '一般', legacy: '一般', short: 'L3', color: 'yellow', slaHours: 24, ackMinutes: 240, desc: '4小时内响应 · 24小时闭环' },
}

export const ALARM_SECTORS = [
  { key: 'supply', label: '供水', full: '城市供水', icon: 'drop', color: 'blue', keys: /城市供水|供水|水厂|管网|漏损|爆管|二供|二次供水|泵房|余氯|浊度|加压|清水池|水压|dma|supply/i },
  { key: 'drainage', label: '排水', full: '排水防汛', icon: 'cloudRain', color: 'aqua', keys: /排水|防汛|内涝|积水|泵站|管渠|排口|雨量|雨水|溢流|drainage|flood|storm|outfall/i },
  { key: 'wwtp', label: '污水', full: '污水处理', icon: 'flask', color: 'purple', keys: /污水|污水厂|污水处理|污泥|cod|氨氮|总磷|总氮|曝气|二沉池|进水|出水|wwtp|sewage|wastewater/i },
  { key: 'hydro', label: '水利', full: '原水水利', icon: 'wave', color: 'green', keys: /水利|原水|水库|水源|河湖|堤防|水闸|大坝|库容|渗流|hydro|reservoir|levee/i },
  { key: 'rural', label: '农污', full: '农村水务', icon: 'home', color: 'orange', keys: /农村|农污|农水|村镇|农饮|村级|rural/i },
  { key: 'vision', label: 'AI视觉', full: 'AI视觉', icon: 'eye', color: 'purple', keys: /视觉|摄像头|安全帽|闯入|烟火|井盖|漂浮物|浮泥|表盘|ocr|video|vision/i },
]

export const COCKPIT_FROM_LABELS = {
  '/cockpit/overview': '综合态势驾驶舱',
  '/cockpit/safety': '综合安全驾驶舱',
  '/cockpit/city': '城市水网数字孪生',
  '/supply/overview': '城市供水总览',
  '/supply/source': '原水与水源驾驶舱',
  '/supply/quality': '供水水质监控',
  '/supply/secondary': '二次供水驾驶舱',
  '/supply/leak': '管网漏损驾驶舱',
  '/supply/dispatch': '供水调度驾驶舱',
  '/supply/rural-supply': '农村供水驾驶舱',
  '/drainage/flood': '防汛排涝驾驶舱',
  '/drainage/network': '排水管网驾驶舱',
  '/drainage/dispatch': '排水一体化调度',
  '/drainage/twin': '排水数字孪生',
  '/drainage/outfall': '入河排口监控',
  '/drainage/rural': '农污治理驾驶舱',
  '/wwtp/twin': '污水厂数字孪生',
  '/wwtp/quality': '污水水质驾驶舱',
  '/wwtp/safety': '污水厂安全监控',
  '/hydro/reservoir': '水库大坝驾驶舱',
  '/hydro/rain': '雨情水情驾驶舱',
  '/hydro/levee': '堤防安全驾驶舱',
  '/ai/vision': 'AI 视觉识别中心',
  '/ai/agent': 'AI 研判中心',
  '/ai/assistant': 'AI 水务助手',
  '/ai/predict': 'AI 预测预警',
}

export const KIND_SECTOR_MAP = {
  rural: 'rural',
  source: 'hydro',
  pumphouse: 'supply',
  rain: 'drainage',
  'quality-closure': 'supply',
}

export const KIND_LABEL_MAP = {
  rural: '农污站点告警',
  source: '水源监测告警',
  pumphouse: '泵房运行告警',
  rain: '暴雨内涝预警',
  'quality-closure': '水质超标复测销号',
}

export function alarmLevelMeta(level) {
  return ALARM_LEVELS[Number(level)] || ALARM_LEVELS[3]
}

export function AlarmLevelBadge({ level, compact = false }) {
  const m = alarmLevelMeta(level)
  return (
    <span className={`bw-lv-badge bw-lv-b${m.code}`} title={`${m.label}（${m.legacy}）· ${m.desc}`}>
      <i className="bw-lv-dot" />
      <span>{m.label}</span>
      {!compact && <span className="bw-lv-code">{m.short}</span>}
    </span>
  )
}

export function useAlarmClock(intervalMs = 15_000) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), intervalMs)
    return () => clearInterval(timer)
  }, [intervalMs])
  return now
}

const tsMs = v => {
  if (!v || /^0001-/.test(String(v))) return null
  const t = new Date(v).getTime()
  return Number.isFinite(t) ? t : null
}

export function formatDuration(ms) {
  const abs = Math.max(0, ms)
  const totalSec = Math.floor(abs / 1000)
  const days = Math.floor(totalSec / 86400)
  const hours = Math.floor((totalSec % 86400) / 3600)
  const mins = Math.floor((totalSec % 3600) / 60)
  if (days > 0) return `${days}天${hours}时`
  if (hours > 0) return `${hours}时${String(mins).padStart(2, '0')}分`
  const m = Math.max(1, Math.ceil(abs / 60_000))
  return `${m}分钟`
}

export function getAlarmSla(alarm, now, workorder) {
  const meta = alarmLevelMeta(alarm?.level)
  const created = tsMs(alarm?.createdAt || alarm?.time)
  const rawDue = tsMs(alarm?.dueAt) || tsMs(workorder?.dueAt)
  const deadline = rawDue || (created != null ? created + meta.slaHours * 3600_000 : null)
  const estimated = !rawDue
  const closedAt = tsMs(alarm?.closedAt)

  if (alarm?.status === 'closed') {
    if (created != null && closedAt != null && closedAt >= created) {
      const used = closedAt - created
      const late = deadline != null && closedAt > deadline
      return {
        state: late ? 'closed-late' : 'done',
        label: `${late ? '超时闭环' : '已闭环'} · ${formatDuration(used)}`,
        deadline,
        estimated,
        title: `闭环耗时 ${formatDuration(used)}（参考时限 ${meta.slaHours}h）`,
      }
    }
    return { state: 'done', label: '已闭环', deadline, estimated, title: '预警已关闭' }
  }

  if (deadline == null || created == null) {
    return { state: 'unknown', label: '时效待核验', deadline: null, estimated: true, title: '缺少发生时间' }
  }

  const remaining = deadline - now
  const dueText = fmtT(new Date(deadline).toISOString())
  const caliber = estimated ? `按${meta.label}级参考时效（${meta.slaHours}h）推算` : '按关联工单/规定时限'
  if (remaining <= 0) {
    const prefix = alarm?.status === 'open' ? '待响应超时' : '处置超时'
    return {
      state: 'overdue',
      label: `${prefix} ${formatDuration(-remaining)}`,
      deadline,
      estimated,
      title: `应于 ${dueText} 前闭环（${caliber}）`,
    }
  }
  const nearThreshold = Math.min(30 * 60_000, meta.slaHours * 3600_000 * 0.2)
  const state = remaining <= nearThreshold ? 'near' : 'normal'
  return {
    state,
    label: `${state === 'near' ? '临期' : '剩余'} ${formatDuration(remaining)}`,
    deadline,
    estimated,
    title: `倒计时截止 ${dueText}（${caliber}）`,
  }
}

export function AlarmSlaBadge({ alarm, now, workorder, compact = false }) {
  const sla = getAlarmSla(alarm, now, workorder)
  return (
    <span className={`bw-sla-pill ${sla.state}${compact ? ' compact' : ''}`} title={sla.title}>
      <BizIcon n={sla.state === 'done' ? 'checkCircle' : sla.state === 'overdue' ? 'alert' : 'clock'} s={12} />
      <span>{sla.label}</span>
    </span>
  )
}

function alarmText(item) {
  return [
    item?.sector, item?.sectorName, item?.domain, item?.domainName,
    item?.module, item?.moduleName, item?.category, item?.plantName,
    item?.title, item?.content, item?.sub,
  ].filter(Boolean).join(' ')
}

export function resolveAlarmSectors(item) {
  if (!item) return []
  const text = alarmText(item)
  const matched = []
  const domainMap = { supply: 'supply', drainage: 'drainage', wwtp: 'wwtp', hydro: 'hydro', rural: 'rural', vision: 'vision' }
  const explicit = domainMap[String(item.sector || item.domain || '').toLowerCase()]
  if (explicit) matched.push(explicit)

  const isVision = item.source === 'video' || ALARM_SECTORS.find(s => s.key === 'vision').keys.test(text)
  if (/农村|农污|农水|村镇|农饮|rural/i.test(text)) matched.push('rural')
  if (/污水|污水厂|污水处理|污泥|cod|氨氮|总磷|总氮|曝气|二沉池|wwtp|sewage/i.test(text)) matched.push('wwtp')
  if (/水利|原水|水库|水源|河湖|堤防|水闸|大坝|库容|渗流|hydro|reservoir|levee/i.test(text)) matched.push('hydro')
  if (/排水|防汛|内涝|积水|泵站|管渠|排口|雨量|雨水|溢流|drainage|flood|storm|outfall/i.test(text)) matched.push('drainage')
  if (/城市供水|供水|水厂|管网|漏损|爆管|二供|二次供水|泵房|余氯|浊度|加压|清水池|水压|dma|supply/i.test(text)) matched.push('supply')
  if (isVision) matched.push('vision')

  return [...new Set(matched)]
}

export function primaryAlarmSector(item) {
  const list = resolveAlarmSectors(item)
  const primaryKey = list.find(k => k !== 'vision') || list[0]
  return ALARM_SECTORS.find(s => s.key === primaryKey) || null
}

export function alarmMatchesSector(item, sectorKey) {
  if (!sectorKey) return true
  const list = resolveAlarmSectors(item)
  return list.includes(sectorKey)
}

export function SectorBadge({ alarm, showVision = true }) {
  const primary = primaryAlarmSector(alarm)
  const isVision = showVision && alarm?.source === 'video' && primary?.key !== 'vision'
  if (!primary && !isVision) return null
  return (
    <>
      {primary && <Tag c={primary.color} icon={primary.icon}>{primary.label}</Tag>}
      {isVision && <Tag c="purple" icon="eye">AI视觉</Tag>}
    </>
  )
}

export function parseAlarmDeepLink(qs) {
  const id = qs('id') || qs('alarmId')
  const from = qs('from')
  const kind = qs('kind')
  const stationId = qs('stationId')
  const scenario = qs('scenario')
  const explicitSector = qs('sector')
  const mappedSector = explicitSector || KIND_SECTOR_MAP[kind] || ''
  const rawStatus = qs('status')
  const status = rawStatus || (id ? 'all' : 'open')
  const isDeep = Boolean(id || from || kind || stationId || scenario || explicitSector)
  const fromLabel = COCKPIT_FROM_LABELS[from] || (from ? `驾驶舱（${from}）` : '')
  const kindLabel = KIND_LABEL_MAP[kind] || ''
  return {
    id,
    from,
    fromLabel,
    kind,
    kindLabel,
    stationId,
    scenario,
    sector: mappedSector,
    status,
    hasExplicitStatus: Boolean(rawStatus),
    isDeep,
  }
}
