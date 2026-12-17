import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { http } from '../../../api'
import { biz, Card, Tag, Btn, Empty, Drawer, fmtT, BizIcon } from '../kit'
import CockpitCmds from './CockpitCmds'
import { AlarmLevelBadge, AlarmSlaBadge, useAlarmClock } from './alarmMeta'
import './work.css'

const SECTORS = [
  { id: 'raw', name: '原水水利', path: '/hydro/reservoir', keys: /原水|水利|水库|水源|河湖|堤防|水闸|hydro|reservoir|levee|raw.?water/i },
  { id: 'supply', name: '城市供水', path: '/supply/overview', keys: /城市供水|供水|水厂|管网|漏损|二次供水|supply|water.?supply/i },
  { id: 'drainage', name: '排水防汛', path: '/drainage/flood', keys: /排水|防汛|内涝|泵站|管渠|排口|drainage|flood|storm/i },
  { id: 'wwtp', name: '污水处理', path: '/wwtp/twin', keys: /污水|污水厂|污水处理|污泥|wwtp|sewage|wastewater/i },
  { id: 'rural', name: '农村水务', path: '/supply/rural-supply', keys: /农村|农污|农水|村镇|rural/i },
  { id: 'safety', name: '综合安全', path: '/cockpit/safety', keys: /安全|综合安全|隐患|应急|危化|作业票|safety|hazard/i },
]

const DOMAIN_SECTOR = {
  hydro: 'raw',
  supply: 'supply',
  drainage: 'drainage',
  wwtp: 'wwtp',
  rural: 'rural',
  safety: 'safety',
}

const ENTITY_META = {
  alarm: { tag: '运行预警', color: 'orange' },
  leak_order: { tag: '漏损工单', color: 'blue' },
  pump_station: { tag: '泵站故障', color: 'red' },
  outfall: { tag: '晴天排口', color: 'orange' },
  device: { tag: '设备异常', color: 'purple' },
  levee_hazard: { tag: '堤防险情', color: 'red' },
}

const recordsOf = value => Array.isArray(value) ? value : value?.events || value?.items || value?.list || value?.data?.events || value?.data?.items || value?.data?.list || []
const recordText = x => [x.sector, x.sectorName, x.domain, x.domainName, x.board, x.boardName, x.module, x.moduleName, x.category, x.type, x.title, x.name, x.plantName, x.entity?.type, x.entity?.name].filter(Boolean).join(' ')
const sectorOf = x => {
  const text = recordText(x)
  if (/农村|农污|农水|村镇|rural/i.test(text) || x.domain === 'rural') return SECTORS.find(s => s.id === 'rural')
  const byDomain = x.domain && DOMAIN_SECTOR[x.domain] ? SECTORS.find(s => s.id === DOMAIN_SECTOR[x.domain]) : null
  if (byDomain) return byDomain
  if (/污水|污水厂|污水处理|污泥|wwtp|sewage|wastewater/i.test(text)) return SECTORS.find(s => s.id === 'wwtp')
  return SECTORS.find(s => s.keys.test(text))
}

const entityTypeOf = x => {
  if (x.entityType) return x.entityType
  if (x.source === 'sup_leak_orders') return 'leak_order'
  if (x.source === 'pump_stations') return 'pump_station'
  if (x.source === 'outfalls_dry_flow') return 'outfall'
  if (x.source === 'devices') return 'device'
  if (x.source === 'hyd_hazards') return 'levee_hazard'
  return x.id != null && ['ai', 'rule', 'video', 'alarms'].includes(x.source) ? 'alarm' : ''
}

const entityId = x => x.entityId ?? x.targetId ?? x.objectId ?? x.id ?? x.eventId ?? x.deviceId ?? x.pointId
const titleOf = x => x.title || x.name || x.content || x.message || '业务预警'
const outfallKw = x => String(x.title || '').replace(/^晴天排口[:：]\s*/, '').trim() || '排口'

function resolveBizAction(item) {
  const etype = entityTypeOf(item)
  const id = entityId(item)
  if (id == null) return null
  switch (etype) {
    case 'alarm':
      return { path: `/biz/work/alarms?status=all&id=${encodeURIComponent(id)}`, label: '预警处置 / 转工单' }
    case 'leak_order':
      return { path: `/biz/order/leak?status=all&id=${encodeURIComponent(id)}`, label: '漏损工单处置' }
    case 'device':
      return { path: `/biz/equip/ledger?id=${encodeURIComponent(id)}`, label: '设备台账处置' }
    case 'levee_hazard':
      return { path: `/biz/safety/levee?status=all&hazardId=${encodeURIComponent(id)}`, label: '堤防险情处置' }
    case 'pump_station':
      return { path: `/biz/equip/ledger?stationType=pump&facility=drainage&stationId=${encodeURIComponent(id)}`, label: '泵站设备台账' }
    case 'outfall':
      return { path: `/biz/order/workorders?kw=${encodeURIComponent(outfallKw(item))}`, label: '排口排查工单' }
    default:
      if (item.bizRoute && item.bizRoute !== '/biz/work/alarms') {
        return { path: item.bizRoute, label: '去业务系统办理' }
      }
      return null
  }
}

const contextOf = (s, x) => [s.name, titleOf(x), x.content, x.plantName && `厂站：${x.plantName}`, x.entityName && `实体：${x.entityName}`, entityTypeOf(x) && `实体类型：${entityTypeOf(x)}`, entityId(x) != null && `实体 ID：${entityId(x)}`].filter(Boolean).join('；')

export default function SectorHub({ todos = [] }) {
  const go = useNavigate()
  const now = useAlarmClock(15_000)
  const [state, setState] = useState({ events: [], alarms: [], loading: true })
  const [cmdsOpen, setCmdsOpen] = useState(false)

  useEffect(() => {
    let alive = true
    Promise.allSettled([http.get('/t27/events/feed'), biz.get('/work/alarms-enriched', { status: 'active', page: 1, size: 100 })])
      .then(([feed, fallback]) => {
        if (!alive) return
        setState({
          events: feed.status === 'fulfilled' ? recordsOf(feed.value) : [],
          alarms: fallback.status === 'fulfilled' ? recordsOf(fallback.value) : [],
          loading: false,
        })
      })
    return () => { alive = false }
  }, [])

  const items = useMemo(() => (state.events.length ? state.events : state.alarms), [state.events, state.alarms])

  const cards = SECTORS.map(sector => {
    const sectorTodos = todos.filter(x => x.kind !== 'alarm' && sectorOf(x)?.id === sector.id)
    const sectorEvents = items.filter(x => sectorOf(x)?.id === sector.id)
    return { ...sector, todoCount: sectorTodos.length, events: sectorEvents.slice(0, 2), eventCount: sectorEvents.length }
  })
  const hasRecords = cards.some(x => x.todoCount || x.eventCount)
  const jump = (sector, item) => {
    const base = item.cockpitRoute || sector.path
    const id = entityId(item)
    if (id == null) {
      go(base)
      return
    }
    const key = entityTypeOf(item) === 'pump_station' ? 'pumpId' : 'id'
    const sep = base.includes('?') ? '&' : '?'
    go(`${base}${sep}${key}=${encodeURIComponent(id)}`)
  }
  const ask = (sector, item) => {
    const params = new URLSearchParams({ prompt: contextOf(sector, item), sector: sector.id })
    const etype = entityTypeOf(item)
    if (etype) params.set('entityType', etype)
    if (entityId(item) != null) params.set('entityId', entityId(item))
    go(`/ai/ask?${params.toString()}`)
  }

  return <>
    <Card
      className="bw-sector-card"
      title="六大板块待办与预警"
      icon="alert"
      sub="多源事件精确联动 → AI 研判 → 驾驶舱定位 → 工单处置"
      ext={<Btn sm kind="soft" icon="sliders" onClick={() => setCmdsOpen(true)}>驾驶舱控制 / 响应 / 视觉台账</Btn>}
    >
      {state.loading ? <div className="biz-muted">正在汇总板块事项…</div> : !hasRecords ? <Empty text="暂无板块待办或预警" icon="checkCircle" /> :
        <div className="bw-sector-grid">{cards.map(sector => <section className="bw-sector" key={sector.id}>
          <header><b>{sector.name}</b><span><Tag c={sector.todoCount ? 'blue' : 'gray'}>待办 {sector.todoCount}</Tag><Tag c={sector.eventCount ? 'red' : 'gray'}>事件 {sector.eventCount}</Tag></span></header>
          {sector.events.length > 0 ? sector.events.map((ev, i) => {
            const etype = entityTypeOf(ev)
            const meta = ENTITY_META[etype]
            const act = resolveBizAction(ev)
            return <div className="bw-sector-alarm" key={`${etype}-${entityId(ev) ?? i}-${i}`}>
              <div className="bw-sector-title">{ev.level > 0 && <AlarmLevelBadge level={ev.level} compact />}{meta && <Tag c={meta.color}>{meta.tag}</Tag>}<span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{titleOf(ev)}</span></div>
              <div className="bw-sector-meta" style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                <span>{ev.plantName || ev.entityName || ev.category || ev.source || '待核实'}{ev.createdAt || ev.time ? ` · ${fmtT(ev.createdAt || ev.time)}` : ''}</span>
                {(ev.createdAt || ev.time) && <AlarmSlaBadge alarm={ev} now={now} compact />}
              </div>
              <div className="bw-sector-actions">
                <Btn sm onClick={() => jump(sector, ev)}>定位驾驶舱</Btn>
                <Btn sm kind="pri" onClick={() => ask(sector, ev)}>AI 研判</Btn>
                {act && <Btn sm kind="soft" onClick={() => go(act.path)}>{act.label}</Btn>}
              </div>
            </div>
          }) : <div className="bw-sector-empty">{sector.todoCount ? `有 ${sector.todoCount} 项待办` : '暂无待办或预警'}</div>}
          <button className="bw-sector-link" onClick={() => go(sector.path)}><BizIcon n="arrowUp" s={13} />进入{sector.name}驾驶舱</button>
        </section>)}</div>}
    </Card>
    {cmdsOpen && <Drawer
      title="驾驶舱指挥与控制采纳统一台账"
      sub="污水厂智能控制采纳 · 防汛应急响应 · AI 视觉处置（只读追溯）"
      width={1080}
      onClose={() => setCmdsOpen(false)}
    >
      <CockpitCmds embedded />
    </Drawer>}
  </>
}
