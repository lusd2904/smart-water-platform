import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { http } from '../../api'
import './waterchain.css'

const FALLBACK = [
  { key: 'leak', name: '供水漏损与爆管关阀闭环', description: '监测异常、研判漏点、调度关阀、抢修复核。', steps: [{ name: 'DMA 漏损监测', route: '/supply/leak' }, { name: 'AI 漏损研判', route: '/ai/ask' }, { name: '供水调度关阀', route: '/supply/dispatch' }, { name: '抢修工单', route: '/biz/order/workorders' }] },
  { key: 'flood', name: '暴雨内涝厂站网河联排闭环', description: '汇聚雨情水情、预演联排并完成处置复盘。', steps: [{ name: 'IoT 雨情', route: '/biz/iot/overview' }, { name: '内涝预警', route: '/biz/work/alarms' }, { name: 'AI 洪涝预演', route: '/ai/ask' }, { name: '排水调度', route: '/drainage/dispatch' }] },
  { key: 'outfall', name: '排口异常溯源与工单销号闭环', description: '从排口异常逐级溯源，整改办理后核验销号。', steps: [{ name: '排口监测', route: '/drainage/outfall' }, { name: '异常预警', route: '/biz/work/alarms' }, { name: '排口溯源', route: '/drainage/outfall' }, { name: '整改工单', route: '/biz/order/workorders' }] },
]
const PHYSICAL = [['source', '水利原水与水库', '/hydro/reservoir'], ['intake', '取水与原水干管', '/supply/source'], ['treatment', '净水厂制水', '/supply/overview'], ['distribution', '供水环网与 DMA', '/supply/leak'], ['drainage', '排水管网与泵站', '/drainage/network'], ['reuse', '污水处理、再生与河湖', '/cockpit/overview']]
const OPS = [['IoT 采集监测', '/biz/iot/overview'], ['异常预警汇聚', '/biz/work/alarms'], ['AI 根因研判与预演', '/ai/ask'], ['辅助调度', '/drainage/dispatch'], ['工单办理', '/biz/order/workorders'], ['复盘与经营考核', '/cockpit/benchmark']]

const fallbackPhysical = () => PHYSICAL.map(([key, name, route]) => ({ key, name, route, count: null }))
const fallbackOps = () => OPS.map(([name, route], i) => ({ key: 'ops-' + i, name, route, count: null }))

export default function WaterChainBar({ variant = 'portal' }) {
  const [data, setData] = useState(null)
  const [line, setLine] = useState('physical')
  const [open, setOpen] = useState(false)
  const ref = useRef(null)
  const go = useNavigate()
  const loc = useLocation()

  useEffect(() => {
    let alive = true
    http.get('/t27/chain/topology').then(d => alive && setData(d)).catch(() => alive && setData(null))
    return () => { alive = false }
  }, [])

  useEffect(() => {
    if (!open) return undefined
    const closeOutside = event => { if (!ref.current?.contains(event.target)) setOpen(false) }
    const closeOnEscape = event => { if (event.key === 'Escape') setOpen(false) }
    document.addEventListener('mousedown', closeOutside)
    document.addEventListener('keydown', closeOnEscape)
    return () => {
      document.removeEventListener('mousedown', closeOutside)
      document.removeEventListener('keydown', closeOnEscape)
    }
  }, [open])

  const stages = useMemo(() => data?.physicalStages?.length ? data.physicalStages : fallbackPhysical(), [data])
  const ops = useMemo(() => data?.opsLoop?.length
    ? data.opsLoop.map((item, i) => ({ ...fallbackOps()[i], ...item, name: item.name || OPS[i]?.[0], route: item.route || OPS[i]?.[1] }))
    : fallbackOps(), [data])
  const scenarios = data?.scenarios?.length ? data.scenarios : FALLBACK
  const navigate = item => {
    setOpen(false)
    if (item.sampleEntityId) {
      const query = new URLSearchParams({ entityType: item.sampleEntityType || '', entityId: item.sampleEntityId, from: loc.pathname })
      go(item.route + '?' + query.toString())
      return
    }
    go(item.route)
  }

  if (variant === 'cockpit' || variant === 'drawer') {
    const cockpit = variant === 'cockpit'
    const currentItems = line === 'physical' ? stages : ops
    return <div className={'wc-drawer' + (cockpit ? ' wc-drawer-cockpit' : '')} data-component="WaterChainBar" ref={ref}>
      <button className="wc-trigger" type="button" aria-expanded={open} onClick={() => setOpen(value => !value)}>
        <span aria-hidden="true">🔗</span>{cockpit ? '全链路导览' : '全链路演练'}<i className={open ? 'up' : ''} aria-hidden="true" />
      </button>
      {open && <section className="wc-drawer-panel" aria-label="全链路业务导览">
        <header className="wc-drawer-head">
          <div><b>全链路业务导览</b><span>{data ? '实时聚合' : '统计暂不可用，业务入口仍可访问'}</span></div>
          <button type="button" className="wc-close" aria-label="关闭" onClick={() => setOpen(false)}>×</button>
        </header>
        <div className="wc-switch" role="tablist" aria-label="链路类型">
          <button type="button" role="tab" aria-selected={line === 'physical'} className={line === 'physical' ? 'on' : ''} onClick={() => setLine('physical')}>物理水循环</button>
          <button type="button" role="tab" aria-selected={line === 'ops'} className={line === 'ops' ? 'on' : ''} onClick={() => setLine('ops')}>运营闭环</button>
        </div>
        <div className="wc-drawer-steps">{currentItems.map((item, i) => <button type="button" key={item.key || i} onClick={() => navigate(item)} title={'进入' + item.name}>
          <i>{String(i + 1).padStart(2, '0')}</i><span>{item.name}</span><b>{item.count == null ? '查看业务' : item.count}<small>{item.count == null ? '' : ' ' + (item.metricLabel || '项')}</small></b>
        </button>)}</div>
        <div className="wc-drawer-scenarios">
          <div className="wc-drawer-scenarios-title"><b>端到端示范链路</b><span>选择步骤进入业务页面</span></div>
          {scenarios.map(scenario => <article key={scenario.key}>
            <b>{scenario.name}</b><p>{scenario.description}</p>
            <div>{(scenario.steps || []).slice(0, 5).map((step, i) => <button type="button" key={scenario.key + '-' + i} onClick={() => navigate(step)}>{step.name}<span>›</span></button>)}</div>
          </article>)}
        </div>
      </section>}
    </div>
  }

  const items = line === 'physical' ? PHYSICAL.map((item, i) => ({ key: item[0], name: item[1], route: item[2], ...(data?.physicalStages?.[i] || {}) }))
    : ops.map((item, i) => ({ ...item, name: item.name || OPS[i]?.[0], route: item.route || OPS[i]?.[1] }))
  return <section className="wc-portal" data-component="WaterChainBar" aria-label="平台全链路导览">
    <div className="wc-title"><div><small>END-TO-END WATER OPERATIONS</small><h2>全平台业务主线</h2></div><div className="wc-switch"><button type="button" className={line === 'physical' ? 'on' : ''} onClick={() => setLine('physical')}>物理水循环</button><button type="button" className={line === 'ops' ? 'on' : ''} onClick={() => setLine('ops')}>运营闭环</button></div></div>
    <div className="wc-flow">{items.map((item, i) => <button type="button" key={item.key || i} onClick={() => navigate(item)}><i>{String(i + 1).padStart(2, '0')}</i><b>{item.name}</b><span>{item.count == null ? '查看业务' : item.count + ' ' + (item.metricLabel || '项')}</span></button>)}</div>
    <div className="wc-scenarios"><div className="wc-scenario-label"><b>端到端示范链路</b><small>选择一条业务闭环进入演练</small></div>{scenarios.map(scenario => <article key={scenario.key}><b>{scenario.name}</b><p>{scenario.description}</p><div>{(scenario.steps || []).slice(0, 5).map((step, i) => <button type="button" key={scenario.key + '-' + i} onClick={() => navigate(step)}>{step.name}<span>›</span></button>)}</div></article>)}</div>
    {!data && <p className="wc-empty">链路统计暂不可用，仍可通过业务入口继续浏览。</p>}
  </section>
}
