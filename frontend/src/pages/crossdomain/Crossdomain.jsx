import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useApp } from '../../ctx'
import Map3D from '../../components/map3d/Map3D'
import { addLineLayer, addPointLayer, bindInteraction, EMPTY_FC, escapeHtml, fc, pointFeature, setData, setVisible } from '../../components/map3d/layers'
import { applyCity3DStyle } from '../../components/map3d/scene3d'
import { useMap3D } from '../../components/map3d/useMap3D'
import StormSimBar from '../../components/twin3d/StormSimBar'
import { STORM_PRESETS, useStormSim } from '../../components/twin3d/stormSim.js'
import { CaliberPopover } from '../../components/hud'
import { crossdomainApi } from './api'
import BusinessLinePanel from './BusinessLinePanel'
import './crossdomain.css'

function stormReadout(state) {
  const preset = STORM_PRESETS.find(item => item.key === state.preset)
  const label = preset?.label || (state.rainMmH >= 70 ? '特大暴雨' : state.rainMmH >= 35 ? '大暴雨' : state.rainMmH >= 8 ? '中雨' : '晴天基准')
  const tip = state.rainMmH >= 70 ? '全城联排情景，地图已切暴雨光照' : state.rainMmH >= 35 ? '暴雨光照与径流为本地情景' : state.rainMmH >= 8 ? '地图转阴，径流提示为本地情景' : '地图保持晴空，实况指标仍来自接口'
  return label + ' · ' + Math.round(state.rainMmH) + ' mm/h · ' + tip
}

function StormCallout() {
  const { state } = useStormSim()
  if (!(Number(state?.rainMmH) > 0)) return null
  return <div className="cd-storm-callout" role="status">本地暴雨推演 · {stormReadout(state)} · 不改写接口口径</div>
}

const NODE_COLORS = ['match', ['get', 'type'], 'source', '#58a6ff', 'raw_pump', '#38bdf8', 'water_plant', '#2dd4bf', 'user_zone', '#a78bfa', 'pumphouse', '#fbbf24', 'plant', '#22d3a6', 'pump', '#fb923c', 'storage', '#c084fc', 'cso', '#fb7185', 'outfall', '#f472b6', '#94a3b8']
const NODE_NAMES = { source: '水源', raw_pump: '原水泵站', water_plant: '水厂', user_zone: '供水分区', pumphouse: '二供泵房', plant: '污水厂', pump: '排水泵站', storage: '调蓄池', cso: '溢流口', outfall: '排口' }
const STATUS_NAMES = { normal: '正常', ok: '正常', running: '运行', standby: '备用', warn: '关注', warning: '告警', over: '超负荷', fault: '故障', offline: '离线', nodata: '无数据', unknown: '状态未接入', draft: '草稿', issued: '已下达', executing: '执行中', done: '已完成', rejected: '已驳回' }
const METRICS = { outputM3h: ['出厂流量', 'm³/h'], capacityM3h: ['设计能力', 'm³/h'], loadPct: ['负荷', '%'], intakeM3h: ['取水流量', 'm³/h'], levelM: ['水位', 'm'], supplyM3d: ['日供水', 'm³'], nightFlowM3h: ['夜间流量', 'm³/h'], users: ['用户', '户'], flowM3h: ['流量', 'm³/h'], tankPct: ['水箱液位', '%'], chlorineMgL: ['余氯', 'mg/L'], turbidityNTU: ['浊度', 'NTU'], inflowM3h: ['进水流量', 'm³/h'], pressureMPa: ['压力', 'MPa'], outputPressureMPa: ['出水压力', 'MPa'], lossRatePct: ['产销差', '%'] }
const fmt = (value, digits = 0) => value != null && Number.isFinite(Number(value)) ? Number(value).toLocaleString('zh-CN', { maximumFractionDigits: digits, minimumFractionDigits: digits }) : '—'
const hasCoord = node => Number.isFinite(Number(node.lng)) && Number.isFinite(Number(node.lat)) && Math.abs(Number(node.lng)) <= 180 && Math.abs(Number(node.lat)) <= 90 && Number(node.lng) !== 0 && Number(node.lat) !== 0

function pointCollection(nodes, domain) {
  return fc((nodes || []).filter(node => node.domain === domain && hasCoord(node)).map(node => pointFeature(Number(node.lng), Number(node.lat), {
    id: node.id, name: node.name, type: node.type, domain: node.domain, status: node.status, online: node.online, source: node.dataSource, metrics: node.metrics,
  })))
}

function lineCollection(lines, domain) {
  return fc((lines || []).filter(line => line.domain === domain && (line.coordinates || []).length > 1).map(line => ({
    type: 'Feature', id: line.id, geometry: { type: 'LineString', coordinates: line.coordinates },
    properties: { id: line.id, kind: line.kind, verified: line.verified, domain },
  })))
}

function NetworkMap({ data, visible, onPick, fitKey }) {
  const pickRef = useRef(onPick)
  const fittedRef = useRef(null)
  const m = useMap3D({ center: [120.65, 31.32], zoom: 9.7, pitch: 26 })
  pickRef.current = onPick

  useEffect(() => {
    if (!m.ready || !m.map || !m.ml) return undefined
    applyCity3DStyle(m.map, { rivers: true, buildings: true, sky: true, light: true })
    addLineLayer(m.map, 'crossdomain-supply-lines', { data: EMPTY_FC, flow: false, colors: { raw: '#40bfff', network: '#30dfc8' }, opacity: 0.86 })
    addLineLayer(m.map, 'crossdomain-drain-lines', { data: EMPTY_FC, flow: false, colors: { pipe: '#f5a742', colocated: '#f5a742', catchment: '#f5a742', plant_outfall: '#f5a742', ledger: '#f5a742' }, opacity: 0.8 })
    addPointLayer(m.map, 'crossdomain-supply-nodes', { data: EMPTY_FC, color: NODE_COLORS, radius: ['interpolate', ['linear'], ['zoom'], 8, 3.8, 13, 6.5], strokeColor: '#06111f', strokeWidth: 1.3 })
    addPointLayer(m.map, 'crossdomain-drain-nodes', { data: EMPTY_FC, color: NODE_COLORS, radius: ['interpolate', ['linear'], ['zoom'], 8, 3.8, 13, 6.5], strokeColor: '#06111f', strokeWidth: 1.3 })
    return bindInteraction(m.map, m.ml, ['crossdomain-supply-nodes', 'crossdomain-drain-nodes'], {
      tip: feature => '<strong>' + escapeHtml(NODE_NAMES[feature.properties.type] || '厂站节点') + '</strong><br>' + escapeHtml(feature.properties.name) + '<br><span>' + escapeHtml(STATUS_NAMES[feature.properties.status] || feature.properties.status || '状态未接入') + '</span>',
      onClick: feature => pickRef.current?.(feature.properties),
    })
  }, [m.ready, m.map, m.ml])

  useEffect(() => {
    if (!m.ready || !m.map) return
    setData(m.map, 'crossdomain-supply-lines', lineCollection(data?.lines, 'supply'))
    setData(m.map, 'crossdomain-drain-lines', lineCollection(data?.lines, 'drainage'))
    setData(m.map, 'crossdomain-supply-nodes', pointCollection(data?.nodes, 'supply'))
    setData(m.map, 'crossdomain-drain-nodes', pointCollection(data?.nodes, 'drainage'))
    setVisible(m.map, ['crossdomain-supply-lines-base', 'crossdomain-supply-nodes'], visible.supply)
    setVisible(m.map, ['crossdomain-drain-lines-base', 'crossdomain-drain-nodes'], visible.drainage)
  }, [m.ready, m.map, data, visible])

  useEffect(() => {
    if (!m.ready || !data?.nodes?.length || fittedRef.current === fitKey) return
    const coords = data.nodes.filter(hasCoord).map(node => [Number(node.lng), Number(node.lat)])
    if (coords.length) {
      m.fitPoints(coords, { pad: [96, 310, 188, 310], maxZoom: 11.5 })
      fittedRef.current = fitKey
    }
  }, [m.ready, data, fitKey])

  return <Map3D m={m} right={304} bottom={20} />
}

function Metric({ label, value, unit, tone, note }) {
  return <div className={'cd-metric ' + (tone || '')}><span>{label}</span><strong>{value}<small>{unit}</small></strong><em>{note}</em></div>
}

function StatusTag({ value }) {
  const state = String(value || 'unknown').toLowerCase()
  const tone = ['warning', 'warn', 'fault', 'over', 'offline'].includes(state) ? 'bad' : state === 'unknown' || state === 'nodata' ? 'muted' : 'good'
  return <span className={'cd-status ' + tone}>{STATUS_NAMES[state] || value || '状态未接入'}</span>
}

export default function Crossdomain() {
  const navigate = useNavigate()
  const location = useLocation()
  const { ver } = useApp()
  const [data, setData] = useState(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)
  const [visible, setVisible] = useState({ supply: true, drainage: true })
  const [selected, setSelected] = useState(null)
  const [legendOpen, setLegendOpen] = useState(false)
  const [businessLineOpen, setBusinessLineOpen] = useState(() => new URLSearchParams(location.search).get('bizline') === '1')
  const [businessScenario, setBusinessScenario] = useState(() => new URLSearchParams(location.search).get('scenario') || 'storm')
  const [businessStep, setBusinessStep] = useState(() => Math.max(0, Number(new URLSearchParams(location.search).get('step') || 1) - 1))
  useEffect(() => {
    const params = new URLSearchParams(location.search)
    if (params.get('bizline') === '1') setBusinessLineOpen(true)
    if (params.get('scenario')) setBusinessScenario(params.get('scenario'))
    if (params.get('step')) setBusinessStep(Math.max(0, Number(params.get('step')) - 1))
  }, [location.search])
  useEffect(() => {
    const controller = new AbortController()
    let active = true, pending = false
    setData(null); setSelected(null); setLoading(true); setError('')
    const load = async () => {
      if (pending) return
      pending = true
      try {
        const result = await crossdomainApi.overview(controller.signal)
        if (active) { setData(result); setError('') }
      } catch (e) { if (active) setError(e?.message || '跨域态势数据暂不可用') }
      finally { pending = false; if (active) setLoading(false) }
    }
    load()
    const timer = setInterval(load, 60_000)
    return () => { active = false; controller.abort(); clearInterval(timer) }
  }, [ver, refresh])

  const nodes = data?.nodes || []
  const alerts = data?.alerts || []
  const orders = data?.dispatchOrders || []
  const balance = data?.balance || {}
  const counts = useMemo(() => ({ total: nodes.length, known: nodes.filter(n => n.online !== null && n.online !== undefined).length, online: nodes.filter(n => n.online === true).length }), [nodes])
  const selectedNode = selected && nodes.find(node => node.id === selected.id)
  const selectedMetrics = selectedNode ? Object.entries(selectedNode.metrics || {}).filter(([key, value]) => METRICS[key] && value != null).slice(0, 3) : []

  return <div className="cd-page hud-stage">
    <NetworkMap data={data} visible={visible} onPick={setSelected} fitKey={ver} />
    <header className="cd-header">
      <div className="cd-title"><span className="cd-mark">水</span><div><h1>供排水全链态势</h1><p>水源 · 水厂 · 供水管网 · 用户 · 污水厂 · 排口</p></div></div>
      <div className="cd-meta"><span className="cd-live"><i />跨域只读态势</span><span className="cd-demo">供水演示</span><span className="cd-mixed">排水测点 / 估算混合</span><span className="cd-time">更新于 {data?.asOf ? new Date(data.asOf).toLocaleTimeString('zh-CN') : '—'}</span></div>
      <nav className="cd-actions" aria-label="驾驶舱快捷入口">
        <div className="cd-layers">{[['supply', '供水'], ['drainage', '排水']].map(([key, label]) => <button type="button" key={key} className={visible[key] ? 'active' : ''} aria-pressed={visible[key]} onClick={() => setVisible(v => ({ ...v, [key]: !v[key] }))}><i className={key} />{label}</button>)}</div>
        <button type="button" className="cd-link-btn" onClick={() => setBusinessLineOpen(true)}>全平台业务线</button>
        <button className="cd-link-btn" onClick={() => navigate('/supply/dispatch')}>供水调度 ↗</button>
        <button className="cd-link-btn" onClick={() => navigate('/drainage/dispatch')}>排水调度 ↗</button>
      </nav>
    </header>

    <aside className="cd-left cd-panel">
      <div className="cd-panel-head">
        <div><small>全链运行</small><h2>供排水负荷</h2></div>
        <div className="cd-panel-head-r">
          <CaliberPopover label="口径" title="跨域数据口径与来源" width={224} align="right" tone="warn">
            <p><b>比例口径：</b>{balance.note || '供水与污水统计范围和时间覆盖不同，比例仅作态势参考。'}（比例非闭合水量平衡）</p>
            <p><b>数据来源：</b>供水为 ext_seed 演示数据；排水复用监测库、拓扑与既有估算，现场采集链路未核验。未关联的跨域关系不补画。</p>
          </CaliberPopover>
          <span className="cd-scope">{counts.total} 节点</span>
        </div>
      </div>
      <div className="cd-metrics">
        <Metric label="供水量" value={fmt(balance.supplyM3h)} unit="m³/h" tone="blue" note={'负荷 ' + fmt(balance.supplyLoadPct, 1) + '%'} />
        <Metric label="污水进水" value={fmt(balance.wastewaterM3h)} unit="m³/h" tone="orange" note={'厂网负荷 ' + fmt(balance.wastewaterLoadPct, 1) + '%'} />
        <Metric label="污水 / 供水" value={fmt(balance.wastewaterSupplyRatioPct, 1)} unit="%" tone="violet" note="跨域参考比例" />
        <Metric label="在线状态" value={counts.known ? counts.online + '/' + counts.known : '—'} unit={counts.known ? '已知节点' : ''} tone="green" note="已接入状态节点" />
      </div>
      <div className="cd-chain">{[['01', '水源与取水', 'source'], ['02', '制水与出厂', 'water_plant'], ['03', '管网与用户', 'user_zone'], ['04', '污水厂与排口', 'plant']].map(([step, label, type]) => <div className="cd-chain-row" key={step}><b>{step}</b><span>{label}</span><strong>{nodes.filter(n => n.type === type || (type === 'plant' && n.domain === 'drainage')).length}</strong><i /></div>)}</div>
      <div className="cd-panel-foot-slim"><span className="cd-demo">供水：演示</span><span>比例非闭合水量平衡</span></div>
    </aside>

    <aside className="cd-right cd-panel">
      <div className="cd-panel-head"><div><small>当前关注</small><h2>告警摘要</h2></div><span className={alerts.length ? 'cd-count alert' : 'cd-count'}>{alerts.length}</span></div>
      {loading && !data ? <div className="cd-empty compact">正在读取当前组织范围…</div> : error && !data ? <div className="cd-empty compact"><b>暂时无法加载</b><span>{error}</span><button onClick={() => setRefresh(v => v + 1)}>重新加载</button></div> : alerts.length ? <div className="cd-list">{alerts.slice(0, 6).map((item, index) => <button type="button" className="cd-alert" key={item.domain + item.kind + index} onClick={() => navigate(item.domain === 'supply' ? '/supply/dispatch' : '/drainage/dispatch')}><i className={item.domain === 'supply' ? 'supply' : 'drainage'} /><span><b>{item.object || item.kind}</b><small>{item.text}</small></span><em>{item.source === 'demo' ? '演示' : '测点'}</em></button>)}</div> : <div className="cd-empty compact"><b>当前范围暂无告警</b><span>告警由供水与排水只读接口汇总</span></div>}
      {error && data && <p className="cd-footnote" role="status">刷新失败，保留上次态势：{error}</p>}
      <div className="cd-divider" />
      <div className="cd-panel-head"><div><small>运行指挥</small><h2>调度单摘要</h2></div><span className="cd-count">{orders.length}</span></div>
      {orders.length ? <div className="cd-list cd-orders">{orders.slice(0, 5).map((order, index) => <button type="button" className="cd-order" key={order.domain + order.id + index} onClick={() => navigate(order.domain === 'supply' ? '/supply/dispatch' : '/drainage/dispatch')}><span className={'cd-order-domain ' + order.domain}>{order.domain === 'supply' ? '供' : '排'}</span><span className="cd-order-main"><b>{order.name || order.code || '调度任务'}</b><small>{order.command || order.code || '只读摘要'}</small></span><StatusTag value={order.status} /></button>)}</div> : <div className="cd-empty compact"><b>暂无调度单</b><span>供水与排水驾驶舱可查看调度态势</span></div>}
    </aside>

    {data && nodes.length === 0 && <div className="cd-empty-map"><b>当前组织范围暂无厂站或管网数据</b><span>切换组织范围，或稍后刷新态势数据。</span></div>}
    {selectedNode && <div className="cd-node-card"><button aria-label="关闭节点信息" onClick={() => setSelected(null)}>×</button><small>{NODE_NAMES[selectedNode.type] || '厂站节点'}</small><b>{selectedNode.name}</b><StatusTag value={selectedNode.status} />{selectedMetrics.map(([key, value]) => <span key={key}>{METRICS[key][0]} {fmt(value, 1)} {METRICS[key][1]}</span>)}<span>{selectedNode.dataSource === 'demo' ? '演示数据' : selectedNode.dataSource === 'real' ? '数据库测点' : '数据源未标注'}</span><button onClick={() => navigate(selectedNode.domain === 'supply' ? '/supply/dispatch' : '/drainage/dispatch')}>查看驾驶舱 ↗</button></div>}
    <BusinessLinePanel open={businessLineOpen} onClose={() => setBusinessLineOpen(false)} ver={ver} initialScenario={businessScenario} initialStep={businessStep} />
    <div className="cd-center-dock">
      <StormCallout />
      <div className="cd-dock-row">
        <div className="cd-compare" aria-label="供排水实况对比">
          <span>供水<strong>{fmt(balance.supplyM3h)}</strong><small>m³/h</small></span>
          <span>污水<strong>{fmt(balance.wastewaterM3h)}</strong><small>m³/h</small></span>
          <span>污水/供水<strong>{fmt(balance.wastewaterSupplyRatioPct, 1)}</strong><small>%</small></span>
          <em>接口实况</em>
          <button type="button" className={'cd-legend-btn' + (legendOpen ? ' on' : '')} aria-expanded={legendOpen} onClick={() => setLegendOpen(open => !open)}>{legendOpen ? '收起图例' : '图例'}</button>
          <CaliberPopover label="推演说明" title="本地暴雨推演说明" direction="up" align="center" width={320}>
            <p>本地暴雨一体化推演（非现场远控）：切换暴雨档位仅联动三维地图光照与本地径流情景提示，不改写供排水接口实况口径。</p>
          </CaliberPopover>
          {legendOpen && <div className="cd-legend-pop" role="list"><span><i className="supply" />供水与用户</span><span><i className="drainage" />排水与厂站</span><span>点色区分设施类型</span></div>}
        </div>
        <div className="cd-storm">
          <StormSimBar scope="city" compact defaultCollapsed />
        </div>
      </div>
    </div>
  </div>
}
