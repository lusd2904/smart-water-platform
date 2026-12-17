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

// ================================================================ 业务单型分类、状态流转时间线与通用统计/表单样式
export const ORDER_CATEGORIES = [
  { key: 'leak', label: '漏损抢修单', color: 'orange', guide: '止水定位 → 现场抢修 → 恢复供水 → 漏失核销', match: /爆管|漏损|明漏|暗漏|抢修/ },
  { key: 'dispatch', label: '调度指令单', color: 'purple', guide: '指令生成 → 通道下发 → 设备执行 → 效果复盘', match: /调度|指令|联排|开泵|关阀/ },
  { key: 'equip', label: '设备维修单', color: 'blue', guide: '故障确认 → 拆检维修 → 试车验收 → 归档', match: /维修|保养|设备|泵组|故障|试车|仪表/ },
  { key: 'quality', label: '水质闭环单', color: 'green', guide: '超标研判 → 工艺/溯源处置 → 采样复测 → 达标销号', match: /水质|超标|余氯|浊度|cod|氨氮|总磷|工艺调整|溯源排查|复测|销号/i },
  { key: 'general', label: '常规巡检单', color: 'gray', guide: '接单派发 → 现场处置 → 审核归档', match: /.*/ },
]

export function classifyOrder(w) {
  const text = `${w?.type || ''} ${w?.title || ''} ${w?.category || ''}`
  return ORDER_CATEGORIES.find(c => c.key !== 'general' && c.match.test(text)) || ORDER_CATEGORIES[ORDER_CATEGORIES.length - 1]
}

export function OrderCategoryTag({ w }) {
  const cat = classifyOrder(w)
  return <Tag c={cat.color} title={`闭环路径：${cat.guide}`}>{cat.label}</Tag>
}

export function formatSpan(ms) {
  if (!Number.isFinite(ms) || ms <= 0) return ''
  const mins = Math.round(ms / MINUTE)
  if (mins < 1) return '<1分钟'
  if (mins < 60) return `${mins}分钟`
  const h = Math.floor(mins / 60), m = mins % 60
  return m ? `${h}小时${m}分` : `${h}小时`
}

export function OrderTimeline({ items = [], emptyText = '暂无流转记录' }) {
  if (!items.length) return <div className="biz-muted">{emptyText}</div>
  const sorted = [...items].sort((a, b) => {
    const ta = timestamp(a.at), tb = timestamp(b.at)
    if (ta == null && tb == null) return 0
    if (ta == null) return 1
    if (tb == null) return -1
    return ta - tb
  })
  return (
    <div className="bo-tl">
      {sorted.map((item, idx) => {
        const curTs = timestamp(item.at)
        const prevTs = idx > 0 ? timestamp(sorted[idx - 1].at) : null
        const span = curTs != null && prevTs != null && curTs >= prevTs ? formatSpan(curTs - prevTs) : ''
        const tone = item.tone || 'info'
        return (
          <div key={item.key || idx} className={`bo-tl-item bo-tl-${tone}${item.highlight ? ' bo-tl-hl' : ''}`}>
            <div className="bo-tl-hd">
              <span className="bo-tl-title">{item.title}</span>
              {item.transition && <Tag c={tone === 'danger' ? 'red' : tone === 'success' ? 'green' : tone === 'warn' ? 'orange' : 'blue'}>{item.transition}</Tag>}
              {item.badge && <Tag c={item.badgeColor || 'gray'}>{item.badge}</Tag>}
              {span && <span className="bo-tl-span">+{span}</span>}
              <span className="bo-tl-time">{item.at ? fmtT(item.at, true) : '--'}</span>
            </div>
            {(item.actor || item.meta) && (
              <div className="bo-tl-meta">{[item.actor && `经办人：${item.actor}`, item.meta].filter(Boolean).join(' · ')}</div>
            )}
            {item.opinion && <div className="bo-tl-bd">{item.opinion}</div>}
          </div>
        )
      })}
    </div>
  )
}

export function buildBarDistOption({ items, horizontal = false, color = '#1677ff' }) {
  const valid = (items || []).filter(x => x && x.name != null)
  if (!valid.length) return null
  const names = valid.map(x => x.name)
  const data = valid.map(x => ({ value: Number(x.value || 0), itemStyle: x.color ? { color: x.color, borderRadius: horizontal ? [0, 4, 4, 0] : [4, 4, 0, 0] } : undefined }))
  return {
    animation: false,
    animationDuration: 0,
    animationDurationUpdate: 0,
    color: [color],
    grid: horizontal ? { left: 82, right: 24, top: 10, bottom: 20 } : { left: 36, right: 16, top: 16, bottom: 26 },
    legend: { show: false },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: horizontal
      ? { type: 'value', minInterval: 1, axisLabel: { fontSize: 11 } }
      : { type: 'category', data: names, axisLabel: { fontSize: 11, interval: 0 } },
    yAxis: horizontal
      ? { type: 'category', data: names, inverse: true, axisLabel: { fontSize: 11 } }
      : { type: 'value', minInterval: 1, axisLabel: { fontSize: 11 } },
    series: [{
      type: 'bar',
      barMaxWidth: 20,
      data,
      label: { show: true, position: horizontal ? 'right' : 'top', fontSize: 11, color: '#475569' },
    }],
  }
}

export function OrderScopedStyles() {
  return (
    <style>{`
      .bo-table-fit { width: 100%; max-width: 100%; overflow: hidden; }
      .bo-table-fit .biz-table-wrap { overflow-x: auto; max-width: 100%; }
      .bo-table-fit .biz-table { table-layout: fixed; width: 100%; }
      .bo-table-fit .biz-table th, .bo-table-fit .biz-table td { padding: 9px 10px; overflow-wrap: anywhere; word-break: break-word; }
      .bo-table-fit .biz-table .biz-fix-r { position: static; box-shadow: none; }
      .bo-ell { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      .bo-chips { display: flex; flex-wrap: wrap; gap: 6px; padding: 10px 16px; border-bottom: 1px solid #eef2f6; background: #fafcff; align-items: center; }
      .bo-chip-lbl { font-size: 12px; color: #64748b; font-weight: 500; margin-right: 2px; }
      .bo-chip { display: inline-flex; align-items: center; gap: 5px; height: 28px; padding: 0 11px; border-radius: 14px; border: 1px solid #e2e8f0; background: #fff; color: #475569; font: inherit; font-size: 12.5px; cursor: pointer; white-space: nowrap; }
      .bo-chip:hover { border-color: #93c5fd; color: #1677ff; }
      .bo-chip.bo-on { background: #eff6ff; border-color: #1677ff; color: #1d4ed8; font-weight: 600; }
      .bo-chip b { font-size: 11.5px; color: #64748b; font-variant-numeric: tabular-nums; }
      .bo-chip.bo-on b { color: #1d4ed8; }
      .bo-charts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; margin-bottom: 14px; }
      @media (max-width: 1100px) { .bo-charts { grid-template-columns: 1fr; } }
      .bo-chart-box { background: #fff; border: 1px solid #e6ecf5; border-radius: 12px; padding: 12px 14px; box-shadow: 0 1px 2px rgba(15, 23, 42, .04); min-width: 0; }
      .bo-chart-hd { display: flex; align-items: center; justify-content: space-between; font-size: 13px; font-weight: 600; color: #0f172a; margin-bottom: 4px; }
      .bo-chart-sub { font-size: 11.5px; font-weight: 400; color: #64748b; }
      .bo-tl { position: relative; padding-left: 20px; display: flex; flex-direction: column; gap: 12px; }
      .bo-tl-item { position: relative; padding: 8px 12px; border-radius: 8px; border: 1px solid #eef2f6; background: #fafcff; }
      .bo-tl-item::before { content: ''; position: absolute; left: -17px; top: 14px; width: 10px; height: 10px; border-radius: 50%; background: #fff; border: 2.5px solid #1677ff; }
      .bo-tl-item::after { content: ''; position: absolute; left: -13px; top: 26px; bottom: -18px; width: 1.5px; background: #dbeafe; }
      .bo-tl-item:last-child::after { display: none; }
      .bo-tl-success::before { border-color: #10b981; background: #ecfdf5; }
      .bo-tl-danger::before { border-color: #ef4444; background: #fef2f2; }
      .bo-tl-warn::before { border-color: #f59e0b; background: #fffbeb; }
      .bo-tl-muted::before { border-color: #94a3b8; background: #f1f5f9; }
      .bo-tl-hl { border-color: #fecaca; background: #fff8f8; }
      .bo-tl-hd { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: 13px; }
      .bo-tl-title { font-weight: 600; color: #0f172a; }
      .bo-tl-span { font-size: 11px; color: #0284c7; background: #e0f2fe; padding: 0 6px; border-radius: 4px; font-variant-numeric: tabular-nums; }
      .bo-tl-time { margin-left: auto; font-size: 12px; color: #64748b; font-variant-numeric: tabular-nums; }
      .bo-tl-meta { font-size: 12px; color: #64748b; margin-top: 3px; }
      .bo-tl-bd { font-size: 13px; color: #334155; margin-top: 5px; white-space: pre-wrap; word-break: break-word; line-height: 1.55; }
      .bo-field-err { color: #dc2626; font-size: 12px; margin-top: 2px; }
      .bo-count { font-size: 12px; color: #64748b; text-align: right; margin-top: 4px; font-variant-numeric: tabular-nums; }
      .bo-count.over { color: #dc2626; font-weight: 600; }
    `}</style>
  )
}
