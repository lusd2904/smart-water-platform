import React from 'react'
import { Link } from 'react-router-dom'
import { Tag, fmtT } from './kit'

const MINUTE = 60_000
const RULES = [
  { match: /爆管/, name: '供水爆管', stages: [{ key: 'arrivedAt', name: '到场', minutes: 30 }, { key: 'repairedAt', name: '修复', minutes: 1440 }] },
  { match: /溢流|内涝|积水/, name: '溢流 / 内涝', stages: [{ key: 'controlledAt', name: '应急控制', minutes: 120 }] },
  { match: /巡检|消缺/, name: '巡检消缺', stages: [{ key: 'closedAt', name: '闭环', minutes: 2880 }] },
]
export function orderRule(w) {
  // 专项类型优先；兼容存量“维修”等通用类型的业务标题，不从处理意见推断事件类型。
  return RULES.find(r => r.match.test(w.type || '')) || RULES.find(r => r.match.test(w.title || ''))
}
const timestamp = value => {
  if (!value || /^0001-/.test(String(value))) return null
  const time = new Date(value).getTime()
  return Number.isFinite(time) ? time : null
}
const duration = ms => {
  const minutes = Math.ceil(Math.abs(ms) / MINUTE)
  return minutes >= 60 ? `${Math.floor(minutes / 60)}小时${minutes % 60}分` : `${minutes}分钟`
}
export function orderSla(w, now, logs = []) {
  const rule = orderRule(w)
  if (!rule) return []
  const start = timestamp(w.createdAt)
  const closed = w.status === 'done'
  const approval = closed ? [...logs].reverse().find(l => l.action === 'approve') : null
  return rule.stages.map(stage => {
    const deadline = start == null ? null : start + stage.minutes * MINUTE
    const end = timestamp(w[stage.key]) ?? (stage.key === 'closedAt' && closed ? timestamp(approval?.createdAt) : null)
    const base = { ...stage, deadline, rule: rule.name }
    if (deadline == null || start > now || (end != null && (end < start || end > now))) return { ...base, state: 'unknown', color: 'gray', text: `${stage.name} · 时间待核验` }
    if (end != null) return { ...base, state: end > deadline ? 'late' : 'met', color: end > deadline ? 'red' : 'green', text: `${stage.name} · ${end > deadline ? `超时${duration(end - deadline)}` : '按时完成'}` }
    // 接单、提交审核不等于到场、修复或应急控制；缺少实绩时不冒充达标。
    if (closed) return { ...base, state: 'unknown', color: 'gray', text: `已结案 · ${stage.name}待核验` }
    const remaining = deadline - now
    const state = remaining <= 0 ? 'overdue' : remaining <= Math.min(30, stage.minutes * .2) * MINUTE ? 'near' : 'running'
    return { ...base, state, color: state === 'overdue' ? 'red' : state === 'near' ? 'orange' : 'blue', text: `${stage.name} · ${state === 'overdue' ? '超时' : state === 'near' ? '临期剩余' : '剩余'}${duration(remaining)}（待回执）` }
  })
}
export const slaMatches = (w, now, filter) => !['near', 'overdue'].includes(filter) || orderSla(w, now).some(s => s.state === filter)
export function SlaBadges({ w, now, logs }) {
  const stages = orderSla(w, now, logs)
  return stages.length ? <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }}>
    {stages.map(s => <Tag key={s.key} c={s.color} title={`${s.rule} · ${s.minutes < 60 ? `${s.minutes}分钟` : `${s.minutes / 60}小时`}${s.name}；创建时间起算；${s.deadline == null ? '起算时间缺失' : `应于 ${fmtT(new Date(s.deadline).toISOString())} 前完成`}；实绩以对应回执为准`}>{s.text}</Tag>)}
  </div> : <span className="biz-muted">按工单处理时限</span>
}

const validId = value => /^(?:[1-9]\d*)$/.test(String(value ?? ''))
export function orderEntities(w) {
  const supply = w.domain === 'supply' || /供水|爆管/.test(`${w.type || ''} ${w.title || ''}`) || validId(w.dmaId)
  const result = []
  const add = (kind, id, name, path, param, extra = {}) => {
    if (!validId(id)) return
    const query = new URLSearchParams({ ...extra, [param]: String(id), from: '/biz/order/workorders', workorderId: String(w.id || '') })
    result.push({ key: kind, label: `${kind} · ${name ? `${name}（#${id}）` : `#${id}`}`, href: `${path}?${query}` })
  }
  add('DMA', w.dmaId, w.dmaName, '/supply/leak', 'dmaId', { view: 'network' })
  add('管段', w.segmentId || w.pipeId, w.segmentName || w.pipeName, supply ? '/supply/leak' : '/drainage/network', supply ? 'pipeId' : 'segmentId', supply ? { view: 'network' } : {})
  add('泵站', w.pumpId || w.pumpStationId || (w.stationType === 'pump' ? w.stationId : null), w.pumpName || w.pumpStationName, '/drainage/pump', 'pumpId')
  add('厂站', w.plantId, w.plantName, supply ? '/supply/source' : '/wwtp/twin', 'plantId', supply ? { view: 'plant' } : {})
  return result
}
export function EntityBadges({ w, onOpen }) {
  const entities = orderEntities(w)
  return entities.length ? <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }}>
    {entities.map(e => <Link key={e.key} to={e.href} onClick={event => { event.stopPropagation(); onOpen?.(e) }} title={`打开${e.label}对应驾驶舱查看实时态势；请按链接中的实体编号核对现场`} aria-label={`${e.label}，查看驾驶舱实时态势`}><Tag c="blue">{e.label} ↗</Tag></Link>)}
  </div> : <span className="biz-muted">未关联实体</span>
}
