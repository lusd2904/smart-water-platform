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
import BusinessLinePanel, { SelectedNodeDeepLinks } from './BusinessLinePanel'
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
const DOMAIN_NAMES = { supply: '供水', drainage: '排水' }
const STATUS_NAMES = { normal: '正常', ok: '正常', running: '运行', standby: '备用', warn: '关注', warning: '告警', over: '超负荷', fault: '故障', offline: '离线', nodata: '无数据', unknown: '状态未接入', draft: '草稿', issued: '已下达', executing: '执行中', done: '已完成', rejected: '已驳回' }
const ABNORMAL_STATES = new Set(['warning', 'warn', 'fault', 'over', 'offline'])
const METRICS = { outputM3h: ['出厂流量', 'm³/h'], capacityM3h: ['设计能力', 'm³/h'], loadPct: ['负荷', '%'], intakeM3h: ['取水流量', 'm³/h'], levelM: ['水位', 'm'], supplyM3d: ['日供水', 'm³'], nightFlowM3h: ['夜间流量', 'm³/h'], users: ['用户', '户'], flowM3h: ['流量', 'm³/h'], tankPct: ['水箱液位', '%'], chlorineMgL: ['余氯', 'mg/L'], turbidityNTU: ['浊度', 'NTU'], inflowM3h: ['进水流量', 'm³/h'], pressureMPa: ['压力', 'MPa'], outputPressureMPa: ['出水压力', 'MPa'], lossRatePct: ['产销差', '%'] }
const fmt = (value, digits = 0) => value != null && Number.isFinite(Number(value)) ? Number(value).toLocaleString('zh-CN', { maximumFractionDigits: digits, minimumFractionDigits: digits }) : '—'
const hasCoord = node => Number.isFinite(Number(node.lng)) && Number.isFinite(Number(node.lat)) && Math.abs(Number(node.lng)) <= 180 && Math.abs(Number(node.lat)) <= 90 && Number(node.lng) !== 0 && Number(node.lat) !== 0
const isAbnormalNode = (node, alertNames) => {
  const state = String(node?.status || '').toLowerCase()
  return ABNORMAL_STATES.has(state) || node?.online === false || (alertNames?.has(node?.name) ?? false)
}
const csvCell = value => {
  const raw = value == null ? '' : String(value)
  return /[",\r\n]/.test(raw) ? `"${raw.replace(/"/g, '""')}"` : raw
}
const formatNodeMetrics = node => Object.entries(node?.metrics || {})
  .filter(([, value]) => value != null && value !== '')
  .map(([key, value]) => {
    const meta = METRICS[key]
    const label = meta ? meta[0] : key
    const unit = meta?.[1] ? ` ${meta[1]}` : ''
    const rendered = typeof value === 'number' && Number.isFinite(value) ? Number(value).toLocaleString('zh-CN', { maximumFractionDigits: 2 }) : String(value)
    return `${label}: ${rendered}${unit}`
  }).join('；')

function downloadCrossdomainCsv({ data, nodes, balance, counts, visible, onlyAbnormal, alerts, alertNames }) {
  const activeDomains = ['supply', 'drainage'].filter(d => visible[d])
  const domainLabel = activeDomains.length === 2 ? '供水+排水' : activeDomains.length === 1 ? DOMAIN_NAMES[activeDomains[0]] : '全部隐藏（导出全量）'
  const domainNodes = activeDomains.length ? nodes.filter(n => visible[n.domain]) : nodes
  const scopedNodes = onlyAbnormal ? domainNodes.filter(n => isAbnormalNode(n, alertNames)) : domainNodes
  const scopedAlerts = activeDomains.length ? alerts.filter(a => visible[a.domain]) : alerts
  const lines = []
  const pushRow = cols => lines.push(cols.map(csvCell).join(','))

  pushRow(['# 区块一：水量平衡与全链态势汇总'])
  pushRow(['指标项', '数值', '单位', '口径与备注'])
  pushRow(['数据更新时间', data?.asOf ? new Date(data.asOf).toLocaleString('zh-CN') : '—', '', '跨域只读态势'])
  pushRow(['当前导出域范围', domainLabel, '', onlyAbnormal ? '已开启「仅看告警/异常」过滤' : '全部状态节点'])
  pushRow(['供水量', balance.supplyM3h ?? '', 'm³/h', `供水负荷 ${fmt(balance.supplyLoadPct, 1)}%`])
  pushRow(['供水设计能力', balance.supplyCapacityM3h ?? '', 'm³/h', '供水厂设计能力折算'])
  pushRow(['污水进水量', balance.wastewaterM3h ?? '', 'm³/h', `厂网负荷 ${fmt(balance.wastewaterLoadPct, 1)}%`])
  pushRow(['污水设计能力', balance.wastewaterCapacityM3h ?? '', 'm³/h', '污水厂设计能力'])
  pushRow(['污水/供水参考比例', balance.wastewaterSupplyRatioPct ?? '', '%', balance.note || '比例非闭合水量平衡'])
  pushRow(['在线状态节点', counts.known ? `${counts.online}/${counts.known}` : '—', '个', `范围总节点 ${counts.total} 个`])
  lines.push('')

  pushRow(['# 区块二：当前域内节点态势明细'])
  pushRow(['节点ID', '节点名称', '节点类型', '所属域', '运行状态', '在线状态', '数据来源', '实测关键指标', '经度', '纬度', '数据时间'])
  for (const node of scopedNodes) {
    const statusKey = String(node.status || 'unknown').toLowerCase()
    const onlineLabel = node.online === true ? '在线' : node.online === false ? '离线' : '未接入'
    const sourceLabel = node.dataSource === 'demo' ? '演示数据' : node.dataSource === 'real' ? '数据库测点' : (node.dataSource || '未标注')
    pushRow([
      node.id,
      node.name || '未命名节点',
      NODE_NAMES[node.type] || node.type || '厂站节点',
      DOMAIN_NAMES[node.domain] || node.domain || '—',
      STATUS_NAMES[statusKey] || node.status || '状态未接入',
      onlineLabel,
      sourceLabel,
      formatNodeMetrics(node) || '—',
      hasCoord(node) ? node.lng : '',
      hasCoord(node) ? node.lat : '',
      node.dataTs || '',
    ])
  }
  lines.push('')

  pushRow(['# 区块三：当前域内告警摘要'])
  pushRow(['所属域', '告警类别', '对象名称', '告警描述', '数据来源'])
  for (const item of scopedAlerts) {
    pushRow([
      DOMAIN_NAMES[item.domain] || item.domain || '—',
      item.kind || '—',
      item.object || '—',
      item.text || '—',
      item.source === 'demo' ? '演示' : '测点',
    ])
  }

  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `跨域水循环态势_${new Date().toISOString().slice(0, 16).replace(/[:T]/g, '-')}.csv`
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

function pointCollection(nodes, domain, alertNames) {
  return fc((nodes || []).filter(node => node.domain === domain && hasCoord(node)).map(node => pointFeature(Number(node.lng), Number(node.lat), {
    id: node.id, name: node.name, type: node.type, domain: node.domain, status: node.status, online: node.online, source: node.dataSource, metrics: node.metrics,
    abnormal: isAbnormalNode(node, alertNames) ? 1 : 0,
  })))
}

function lineCollection(lines, domain) {
  return fc((lines || []).filter(line => line.domain === domain && (line.coordinates || []).length > 1).map(line => ({
    type: 'Feature', id: line.id, geometry: { type: 'LineString', coordinates: line.coordinates },
    properties: { id: line.id, kind: line.kind, verified: line.verified, domain },
  })))
}

function NetworkMap({ data, visible, onlyAbnormal, alertNames, selectedId, onPick, fitKey, mapFocusRef }) {
  const pickRef = useRef(onPick)
  const fittedRef = useRef(null)
  const m = useMap3D({ center: [120.65, 31.32], zoom: 9.7, pitch: 26 })
  pickRef.current = onPick

  useEffect(() => {
    if (!mapFocusRef) return undefined
    mapFocusRef.current = node => {
      if (!m.ready || !m.map || !node || !hasCoord(node)) return
      const targetZoom = Math.max(m.map.getZoom?.() || 0, 13.2)
      if (typeof m.flyTo === 'function') m.flyTo([Number(node.lng), Number(node.lat)], targetZoom)
      else m.map.easeTo?.({ center: [Number(node.lng), Number(node.lat)], zoom: targetZoom, duration: 700 })
    }
    return () => { mapFocusRef.current = null }
  }, [mapFocusRef, m.ready, m.map, m.flyTo])

  useEffect(() => {
    if (!m.ready || !m.map || !m.ml) return undefined
    applyCity3DStyle(m.map, { rivers: true, buildings: true, sky: true, light: true })
    addLineLayer(m.map, 'crossdomain-supply-lines', { data: EMPTY_FC, flow: false, colors: { raw: '#40bfff', network: '#30dfc8' }, opacity: 0.86 })
    addLineLayer(m.map, 'crossdomain-drain-lines', { data: EMPTY_FC, flow: false, colors: { pipe: '#f5a742', colocated: '#f5a742', catchment: '#f5a742', plant_outfall: '#f5a742', ledger: '#f5a742' }, opacity: 0.8 })
    addPointLayer(m.map, 'crossdomain-abnormal-halo', { data: EMPTY_FC, color: 'rgba(255, 82, 104, 0.24)', radius: ['interpolate', ['linear'], ['zoom'], 8, 9.5, 13, 15], strokeColor: '#ff6b7a', strokeWidth: 1.8 })
    addPointLayer(m.map, 'crossdomain-selected-halo', { data: EMPTY_FC, color: 'rgba(56, 232, 255, 0.22)', radius: ['interpolate', ['linear'], ['zoom'], 8, 10.5, 13, 16.5], strokeColor: '#5ef2ff', strokeWidth: 2 })
    addPointLayer(m.map, 'crossdomain-supply-nodes', { data: EMPTY_FC, color: NODE_COLORS, radius: ['interpolate', ['linear'], ['zoom'], 8, 3.8, 13, 6.5], strokeColor: '#06111f', strokeWidth: 1.3 })
    addPointLayer(m.map, 'crossdomain-drain-nodes', { data: EMPTY_FC, color: NODE_COLORS, radius: ['interpolate', ['linear'], ['zoom'], 8, 3.8, 13, 6.5], strokeColor: '#06111f', strokeWidth: 1.3 })
    return bindInteraction(m.map, m.ml, ['crossdomain-supply-nodes', 'crossdomain-drain-nodes'], {
      tip: feature => '<strong>' + escapeHtml(NODE_NAMES[feature.properties.type] || '厂站节点') + '</strong><br>' + escapeHtml(feature.properties.name) + '<br><span>' + escapeHtml(STATUS_NAMES[feature.properties.status] || feature.properties.status || '状态未接入') + '</span>',
      onClick: feature => pickRef.current?.(feature.properties),
    })
  }, [m.ready, m.map, m.ml])

  useEffect(() => {
    if (!m.ready || !m.map) return
    const nodes = data?.nodes || []
    setData(m.map, 'crossdomain-supply-lines', lineCollection(data?.lines, 'supply'))
    setData(m.map, 'crossdomain-drain-lines', lineCollection(data?.lines, 'drainage'))
    setData(m.map, 'crossdomain-supply-nodes', pointCollection(nodes, 'supply', alertNames))
    setData(m.map, 'crossdomain-drain-nodes', pointCollection(nodes, 'drainage', alertNames))
    const abnormalFilter = onlyAbnormal ? ['==', ['get', 'abnormal'], 1] : null
    if (m.map.getLayer('crossdomain-supply-nodes')) m.map.setFilter('crossdomain-supply-nodes', abnormalFilter)
    if (m.map.getLayer('crossdomain-drain-nodes')) m.map.setFilter('crossdomain-drain-nodes', abnormalFilter)
    const abnormalFeatures = onlyAbnormal
      ? nodes.filter(n => visible[n.domain] && hasCoord(n) && isAbnormalNode(n, alertNames)).map(n => pointFeature(Number(n.lng), Number(n.lat), { id: n.id }))
      : []
    setData(m.map, 'crossdomain-abnormal-halo', fc(abnormalFeatures))
    const activeNode = selectedId ? nodes.find(n => n.id === selectedId && visible[n.domain] && hasCoord(n)) : null
    setData(m.map, 'crossdomain-selected-halo', activeNode ? fc([pointFeature(Number(activeNode.lng), Number(activeNode.lat), { id: activeNode.id })]) : EMPTY_FC)
    setVisible(m.map, ['crossdomain-supply-lines-base', 'crossdomain-supply-nodes'], visible.supply)
    setVisible(m.map, ['crossdomain-drain-lines-base', 'crossdomain-drain-nodes'], visible.drainage)
    setVisible(m.map, ['crossdomain-abnormal-halo'], onlyAbnormal && (visible.supply || visible.drainage))
    setVisible(m.map, ['crossdomain-selected-halo'], Boolean(activeNode))
  }, [m.ready, m.map, data, visible, onlyAbnormal, alertNames, selectedId])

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
  const [searchQuery, setSearchQuery] = useState('')
  const [onlyAbnormal, setOnlyAbnormal] = useState(false)
  const [legendOpen, setLegendOpen] = useState(false)
  const [businessLineOpen, setBusinessLineOpen] = useState(() => new URLSearchParams(location.search).get('bizline') === '1')
  const [businessScenario, setBusinessScenario] = useState(() => new URLSearchParams(location.search).get('scenario') || 'storm')
  const [businessStep, setBusinessStep] = useState(() => Math.max(0, Number(new URLSearchParams(location.search).get('step') || 1) - 1))
  const mapFocusRef = useRef(null)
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
  const alertNames = useMemo(() => new Set(alerts.map(a => a.object).filter(Boolean)), [alerts])
  const abnormalNodes = useMemo(() => nodes.filter(n => isAbnormalNode(n, alertNames)), [nodes, alertNames])
  const trimmedQuery = searchQuery.trim().toLowerCase()
  const jumpNodes = useMemo(() => {
    const base = onlyAbnormal ? abnormalNodes : nodes
    if (!trimmedQuery) return onlyAbnormal ? base : []
    return base.filter(node => {
      const hay = [
        node.name,
        node.type,
        NODE_NAMES[node.type],
        node.domain,
        DOMAIN_NAMES[node.domain],
        node.code,
        node.id,
      ].filter(Boolean).join(' ').toLowerCase()
      return hay.includes(trimmedQuery)
    })
  }, [nodes, abnormalNodes, onlyAbnormal, trimmedQuery])
  const showJumpList = Boolean(trimmedQuery) || onlyAbnormal
  const selectedNode = selected && nodes.find(node => node.id === selected.id)
  const selectedMetrics = selectedNode ? Object.entries(selectedNode.metrics || {}).filter(([key, value]) => METRICS[key] && value != null).slice(0, 3) : []

  const focusNode = node => {
    if (!node) return
    setSelected(node)
    if (node.domain && !visible[node.domain]) {
      setVisible(v => ({ ...v, [node.domain]: true }))
    }
    mapFocusRef.current?.(node)
  }

  const handleExportCsv = () => {
    if (!data) return
    downloadCrossdomainCsv({ data, nodes, balance, counts, visible, onlyAbnormal, alerts, alertNames })
  }

  return <div className="cd-page hud-stage">
    <NetworkMap
      data={data}
      visible={visible}
      onlyAbnormal={onlyAbnormal}
      alertNames={alertNames}
      selectedId={selectedNode?.id || null}
      onPick={setSelected}
      fitKey={ver}
      mapFocusRef={mapFocusRef}
    />
    <header className="cd-header">
      <div className="cd-title"><span className="cd-mark">水</span><div><h1>供排水全链态势</h1><p>水源 · 水厂 · 供水管网 · 用户 · 污水厂 · 排口</p></div></div>
      <div className="cd-meta"><span className="cd-live"><i />跨域只读态势</span><span className="cd-demo">供水演示</span><span className="cd-mixed">排水测点 / 估算混合</span><span className="cd-time">更新于 {data?.asOf ? new Date(data.asOf).toLocaleTimeString('zh-CN') : '—'}</span></div>
      <nav className="cd-actions" aria-label="驾驶舱快捷入口">
        <div className="cd-layers">{[['supply', '供水'], ['drainage', '排水']].map(([key, label]) => <button type="button" key={key} className={visible[key] ? 'active' : ''} aria-pressed={visible[key]} onClick={() => setVisible(v => ({ ...v, [key]: !v[key] }))}><i className={key} />{label}</button>)}</div>
        <button type="button" className="cd-link-btn cd-export-btn" disabled={!data} onClick={handleExportCsv}>导出跨域态势 CSV</button>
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
      <div className="cd-search-box" role="search" aria-label="厂站与设施节点快搜">
        <div className="cd-search-row">
          <input
            type="search"
            className="cd-search-input"
            value={searchQuery}
            onChange={e => setSearchQuery(e.target.value)}
            placeholder="搜厂站/设施/类型/供排水…"
            aria-label="搜索厂站或设施节点"
          />
          {searchQuery && (
            <button type="button" className="cd-search-clear" aria-label="清空搜索" onClick={() => setSearchQuery('')}>×</button>
          )}
        </div>
        <div className="cd-filter-row">
          <button
            type="button"
            className={'cd-filter-pill' + (onlyAbnormal ? ' active' : '')}
            aria-pressed={onlyAbnormal}
            onClick={() => setOnlyAbnormal(v => !v)}
          >
            <i />仅看告警/异常 <b>{abnormalNodes.length}</b>
          </button>
          {showJumpList && <span className="cd-jump-count">命中 {jumpNodes.length}</span>}
        </div>
        {showJumpList && (
          <div className="cd-search-results" role="list" aria-label={onlyAbnormal ? '异常节点快跳列表' : '节点搜索结果'}>
            {jumpNodes.length ? jumpNodes.slice(0, 24).map(node => (
              <button
                type="button"
                role="listitem"
                key={node.id}
                className={'cd-jump-item' + (selectedNode?.id === node.id ? ' active' : '')}
                onClick={() => focusNode(node)}
              >
                <i className={node.domain === 'supply' ? 'supply' : 'drainage'} />
                <span>
                  <b>{node.name}</b>
                  <small>{NODE_NAMES[node.type] || node.type || '节点'} · {DOMAIN_NAMES[node.domain] || node.domain}</small>
                </span>
                <StatusTag value={node.status} />
              </button>
            )) : (
              <div className="cd-jump-empty">{onlyAbnormal ? '当前范围暂无异常节点' : '未匹配到厂站或设施节点'}</div>
            )}
          </div>
        )}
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
    {selectedNode && (
      <div className="cd-node-card">
        <div className="cd-node-head">
          <button type="button" aria-label="关闭节点信息" onClick={() => setSelected(null)}>×</button>
          <small>{NODE_NAMES[selectedNode.type] || '厂站节点'}</small>
          <b>{selectedNode.name}</b>
          <StatusTag value={selectedNode.status} />
          {selectedMetrics.map(([key, value]) => <span key={key}>{METRICS[key][0]} {fmt(value, 1)} {METRICS[key][1]}</span>)}
          <span>{selectedNode.dataSource === 'demo' ? '演示数据' : selectedNode.dataSource === 'real' ? '数据库测点' : '数据源未标注'}</span>
        </div>
        <div className="cd-node-actions">
          <SelectedNodeDeepLinks node={selectedNode} />
          <button type="button" className="cd-node-cockpit-btn" onClick={() => navigate(selectedNode.domain === 'supply' ? '/supply/dispatch' : '/drainage/dispatch')}>查看驾驶舱 ↗</button>
        </div>
      </div>
    )}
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
