import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { http } from '../../../api'
import { biz, Card, Tag, Btn, Empty, fmtT, BizIcon } from '../kit'
import './work.css'

const SECTORS = [
  { id: 'raw', name: '原水水利', path: '/hydro/reservoir', keys: /原水|水利|水库|水源|河湖|堤防|水闸|hydro|reservoir|levee|raw.?water/i },
  { id: 'supply', name: '城市供水', path: '/supply/overview', keys: /城市供水|供水|水厂|管网|漏损|二次供水|supply|water.?supply/i },
  { id: 'drainage', name: '排水防汛', path: '/drainage/flood', keys: /排水|防汛|内涝|泵站|管渠|排口|drainage|flood|storm/i },
  { id: 'wwtp', name: '污水处理', path: '/wwtp/twin', keys: /污水|污水厂|污水处理|污泥|wwtp|sewage|wastewater/i },
  { id: 'rural', name: '农村水务', path: '/supply/rural-supply', keys: /农村|农污|农水|村镇|rural/i },
  { id: 'safety', name: '综合安全', path: '/cockpit/safety', keys: /安全|综合安全|隐患|应急|危化|作业票|safety|hazard/i },
]

const recordsOf = value => Array.isArray(value) ? value : value?.events || value?.items || value?.list || value?.data?.events || value?.data?.items || value?.data?.list || []
const recordText = x => [x.sector, x.sectorName, x.domain, x.domainName, x.board, x.boardName, x.module, x.moduleName, x.category, x.type, x.title, x.name, x.plantName, x.entity?.type, x.entity?.name].filter(Boolean).join(' ')
const sectorOf = x => {
  const text = recordText(x)
  if (/污水|污水厂|污水处理|污泥|wwtp|sewage|wastewater/i.test(text)) return SECTORS.find(s => s.id === 'wwtp')
  if (/农村|农污|农水|村镇|rural/i.test(text)) return SECTORS.find(s => s.id === 'rural')
  return SECTORS.find(s => s.keys.test(text))
}
const entityId = x => x.entityId ?? x.targetId ?? x.pointId ?? x.deviceId ?? x.plantId ?? x.objectId ?? x.id
const titleOf = x => x.title || x.name || x.content || x.message || '业务预警'
const contextOf = (s, x) => [s.name, titleOf(x), x.content, x.plantName && `厂站：${x.plantName}`, x.entityName && `实体：${x.entityName}`, entityId(x) != null && `实体 ID：${entityId(x)}`].filter(Boolean).join('；')

export default function SectorHub({ todos = [] }) {
  const go = useNavigate()
  const [state, setState] = useState({ events: [], alarms: [], loading: true })

  useEffect(() => {
    let alive = true
    Promise.allSettled([http.get('/t27/events/feed'), biz.get('/work/alarms', { status: 'active', page: 1, size: 100 })])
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

  const events = state.events.length ? state.events : state.alarms
  const alarms = useMemo(() => {
    const fromFeed = events.filter(x => /alarm|warning|alert|预警|告警/i.test([x.kind, x.eventType, x.type, x.recordType, x.status, x.title].filter(Boolean).join(' ')))
    return fromFeed.length ? fromFeed : state.alarms
  }, [events, state.alarms])

  const cards = SECTORS.map(sector => {
    const sectorTodos = todos.filter(x => x.kind !== 'alarm' && sectorOf(x)?.id === sector.id)
    const sectorAlarms = alarms.filter(x => sectorOf(x)?.id === sector.id)
    return { ...sector, todoCount: sectorTodos.length, alarms: sectorAlarms.slice(0, 2), alarmCount: sectorAlarms.length }
  })
  const hasRecords = cards.some(x => x.todoCount || x.alarmCount)
  const jump = (sector, item, path = sector.path) => {
    const id = entityId(item)
    go(`${path}${id == null ? '' : `?id=${encodeURIComponent(id)}`}`)
  }
  const ask = (sector, item) => {
    const params = new URLSearchParams({ prompt: contextOf(sector, item), sector: sector.id })
    if (entityId(item) != null) params.set('entityId', entityId(item))
    go(`/ai/ask?${params.toString()}`)
  }

  return <Card className="bw-sector-card" title="六大板块待办与预警" icon="alert" sub="预警 → AI 研判 → 驾驶舱定位 → 工单处置">
    {state.loading ? <div className="biz-muted">正在汇总板块事项…</div> : !hasRecords ? <Empty text="暂无板块待办或预警" icon="checkCircle" /> :
      <div className="bw-sector-grid">{cards.map(sector => <section className="bw-sector" key={sector.id}>
        <header><b>{sector.name}</b><span><Tag c={sector.todoCount ? 'blue' : 'gray'}>待办 {sector.todoCount}</Tag><Tag c={sector.alarmCount ? 'red' : 'gray'}>预警 {sector.alarmCount}</Tag></span></header>
        {sector.alarms.length > 0 ? sector.alarms.map((alarm, i) => <div className="bw-sector-alarm" key={alarm.id ?? alarm.eventId ?? i}>
          <div className="bw-sector-title">{titleOf(alarm)}</div>
          <div className="bw-sector-meta">{alarm.plantName || alarm.entityName || alarm.category || '待核实'}{alarm.createdAt || alarm.time ? ` · ${fmtT(alarm.createdAt || alarm.time)}` : ''}</div>
          <div className="bw-sector-actions">
            <Btn sm onClick={() => jump(sector, alarm)}>定位驾驶舱</Btn>
            <Btn sm kind="pri" onClick={() => ask(sector, alarm)}>AI 研判</Btn>
            {(alarm.id != null || alarm.eventId != null) && <Btn sm kind="soft" onClick={() => go(`/biz/work/alarms?status=all&id=${encodeURIComponent(alarm.id ?? alarm.eventId)}`)}>预警处置 / 转工单</Btn>}
          </div>
        </div>) : <div className="bw-sector-empty">{sector.todoCount ? `有 ${sector.todoCount} 项待办` : '暂无待办或预警'}</div>}
        <button className="bw-sector-link" onClick={() => go(sector.path)}><BizIcon n="arrowUp" s={13} />进入{sector.name}驾驶舱</button>
      </section>)}</div>}
  </Card>
}
