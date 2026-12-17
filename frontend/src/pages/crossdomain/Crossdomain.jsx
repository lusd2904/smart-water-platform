import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useApp } from '../../ctx'
import Map3D from '../../components/map3d/Map3D'
import { addLineLayer, addPointLayer, bindInteraction, EMPTY_FC, escapeHtml, fc, pointFeature, setData, setVisible } from '../../components/map3d/layers'
import { applyCity3DStyle } from '../../components/map3d/scene3d'
import { useMap3D } from '../../components/map3d/useMap3D'
import { CaliberPopover } from '../../components/hud'
import { crossdomainApi } from './api'
import './crossdomain.css'

const NODE_COLORS = ['match', ['get', 'type'], 'source', '#58a6ff', 'raw_pump', '#38bdf8', 'water_plant', '#2dd4bf', 'user_zone', '#a78bfa', 'pumphouse', '#fbbf24', 'plant', '#22d3a6', 'pump', '#fb923c', 'storage', '#c084fc', 'cso', '#fb7185', 'outfall', '#f472b6', '#94a3b8']
const NODE_NAMES = { source: '水源', raw_pump: '原水泵站', water_plant: '水厂', user_zone: '供水分区', pumphouse: '二供泵房', plant: '污水厂', pump: '排水泵站', storage: '调蓄池', cso: '溢流口', outfall: '排口' }
const DOMAIN_NAMES = { supply: '供水', drainage: '排水' }
const STATUS_NAMES = { normal: '正常', ok: '正常', running: '运行', standby: '备用', warn: '关注', warning: '告警', over: '超负荷', fault: '故障', offline: '离线', nodata: '无数据', unknown: '状态未接入', draft: '草稿', issued: '已下达', executing: '执行中', done: '已完成', rejected: '已驳回' }
const ABNORMAL_STATES = new Set(['warning', 'warn', 'fault', 'over', 'offline'])
const CHAIN_STAGES = [
  { key: 'source', step: '01', label: '水源与取水', match: node => node.type === 'source' || node.type === 'raw_pump' },
  { key: 'water_plant', step: '02', label: '制水与出厂', match: node => node.type === 'water_plant' },
  { key: 'user_zone', step: '03', label: '管网与用户', match: node => node.type === 'user_zone' || node.type === 'pumphouse' },
  { key: 'drainage', step: '04', label: '污水厂与排口', match: node => node.domain === 'drainage' },
]
const METRICS = {
  outputM3h: ['出厂流量', 'm³/h'],
  capacityM3h: ['设计能力', 'm³/h'],
  loadPct: ['实时负荷', '%'],
  intakeM3h: ['取水流量', 'm³/h'],
  levelM: ['液位/水位', 'm'],
  supplyM3d: ['日供水量', 'm³'],
  nightFlowM3h: ['夜间流量', 'm³/h'],
  users: ['服务用户', '户'],
  flowM3h: ['实时流量', 'm³/h'],
  tankPct: ['水箱液位', '%'],
  chlorineMgL: ['余氯', 'mg/L'],
  turbidityNTU: ['浊度', 'NTU'],
  inflowM3h: ['进水流量', 'm³/h'],
  pressureMPa: ['压力', 'MPa'],
  outputPressureMPa: ['出水压力', 'MPa'],
  lossRatePct: ['产销差', '%'],
}
const fmt = (value, digits = 0) => value != null && Number.isFinite(Number(value)) ? Number(value).toLocaleString('zh-CN', { maximumFractionDigits: digits, minimumFractionDigits: digits }) : '—'
const hasCoord = node => Number.isFinite(Number(node?.lng)) && Number.isFinite(Number(node?.lat)) && Math.abs(Number(node.lng)) <= 180 && Math.abs(Number(node.lat)) <= 90 && Number(node.lng) !== 0 && Number(node.lat) !== 0
const isAbnormalNode = (node, alertNames) => {
  const state = String(node?.status || '').toLowerCase()
  return ABNORMAL_STATES.has(state) || node?.online === false || (alertNames?.has(node?.name) ?? false) || (alertNames?.has(node?.code) ?? false)
}
const normalizeKey = value => String(value || '').trim().toLowerCase()

function nodeSourceLabel(source) {
  if (source === 'demo') return '演示数据'
  if (source === 'real') return '数据库测点'
  return source || '数据源未标注'
}

function nodePrimarySummary(node) {
  const metrics = node?.metrics || {}
  if (Number.isFinite(Number(metrics.loadPct))) return `负荷 ${fmt(metrics.loadPct, 1)}%`
  if (Number.isFinite(Number(metrics.outputM3h))) return `出厂 ${fmt(metrics.outputM3h, 0)} m³/h`
  if (Number.isFinite(Number(metrics.inflowM3h))) return `进水 ${fmt(metrics.inflowM3h, 0)} m³/h`
  if (Number.isFinite(Number(metrics.tankPct))) return `水箱 ${fmt(metrics.tankPct, 0)}%`
  if (Number.isFinite(Number(metrics.levelM))) return `水位 ${fmt(metrics.levelM, 2)} m`
  if (Number.isFinite(Number(metrics.intakeM3h))) return `取水 ${fmt(metrics.intakeM3h, 0)} m³/h`
  if (Number.isFinite(Number(metrics.supplyM3d))) return `日供 ${fmt(metrics.supplyM3d, 0)} m³`
  return NODE_NAMES[node?.type] || '厂站节点'
}

function findLinkedNode(nodes, { domain, targetName, kind }) {
  if (!nodes.length) return { node: null, exact: false }
  const scoped = domain ? nodes.filter(node => node.domain === domain) : nodes
  const pool = scoped.length ? scoped : nodes
  const needle = normalizeKey(targetName)

  if (needle) {
    const exact = pool.find(node => [node.name, node.code, node.id, node.sourceId].some(v => normalizeKey(v) === needle))
    if (exact) return { node: exact, exact: true }
    const fuzzy = pool.find(node => {
      const hay = [node.name, node.code, node.id].map(normalizeKey).filter(Boolean)
      return hay.some(item => item.includes(needle) || needle.includes(item))
    })
    if (fuzzy) return { node: fuzzy, exact: true }
  }

  const preferredTypes = kind === '溢流风险'
    ? ['cso', 'outfall', 'pump', 'plant']
    : kind === '厂站负荷'
      ? ['plant', 'pump', 'storage']
      : kind === '水源'
        ? ['source', 'raw_pump', 'water_plant']
        : kind === '二供泵房'
          ? ['pumphouse', 'water_plant']
          : kind === '漏损关注'
            ? ['user_zone', 'water_plant']
            : domain === 'supply'
              ? ['water_plant', 'source', 'pumphouse', 'user_zone']
              : ['plant', 'pump', 'storage', 'cso', 'outfall']

  for (const type of preferredTypes) {
    const candidate = pool.find(node => node.type === type && hasCoord(node)) || pool.find(node => node.type === type)
    if (candidate) return { node: candidate, exact: false }
  }
  const fallback = pool.find(hasCoord) || pool[0] || null
  return { node: fallback, exact: false }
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
      m.fitPoints(coords, { pad: [96, 310, 148, 310], maxZoom: 11.5 })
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
  const { ver } = useApp()
  const [data, setData] = useState(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [refresh, setRefresh] = useState(0)
  const [visible, setVisible] = useState({ supply: true, drainage: true })
  const [selected, setSelected] = useState(null)
  const [focusContext, setFocusContext] = useState(null)
  const [nodeDomainFilter, setNodeDomainFilter] = useState('all')
  const [activeStage, setActiveStage] = useState(null)
  const [onlyAbnormal, setOnlyAbnormal] = useState(false)
  const [legendOpen, setLegendOpen] = useState(false)
  const mapFocusRef = useRef(null)

  useEffect(() => {
    const controller = new AbortController()
    let active = true, pending = false
    setData(null); setSelected(null); setFocusContext(null); setLoading(true); setError('')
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
  const counts = useMemo(() => ({
    total: nodes.length,
    known: nodes.filter(n => n.online !== null && n.online !== undefined).length,
    online: nodes.filter(n => n.online === true).length,
  }), [nodes])
  const alertNames = useMemo(() => new Set(alerts.map(a => a.object).filter(Boolean)), [alerts])
  const abnormalNodes = useMemo(() => nodes.filter(n => isAbnormalNode(n, alertNames)), [nodes, alertNames])

  const filteredNodes = useMemo(() => {
    const stageRule = activeStage ? CHAIN_STAGES.find(item => item.key === activeStage) : null
    return nodes.filter(node => {
      if (nodeDomainFilter !== 'all' && node.domain !== nodeDomainFilter) return false
      if (stageRule && !stageRule.match(node)) return false
      if (onlyAbnormal && !isAbnormalNode(node, alertNames)) return false
      return true
    })
  }, [nodes, nodeDomainFilter, activeStage, onlyAbnormal, alertNames])

  const selectedNode = selected && nodes.find(node => node.id === selected.id)
  const selectedMetrics = selectedNode
    ? Object.entries(selectedNode.metrics || {}).filter(([key, value]) => METRICS[key] && value != null && value !== '')
    : []
  const selectedLoadPct = selectedNode && Number.isFinite(Number(selectedNode.metrics?.loadPct))
    ? Number(selectedNode.metrics.loadPct)
    : selectedNode && Number.isFinite(Number(selectedNode.metrics?.tankPct))
      ? Number(selectedNode.metrics.tankPct)
      : null
  const selectedLoadLabel = selectedNode && Number.isFinite(Number(selectedNode.metrics?.loadPct))
    ? '节点实时负荷'
    : '水箱实时液位'
  const domainLoadPct = selectedNode?.domain === 'supply'
    ? balance.supplyLoadPct
    : selectedNode?.domain === 'drainage'
      ? balance.wastewaterLoadPct
      : null

  const focusNode = (node, context = null) => {
    if (!node) return
    setSelected(node)
    setFocusContext(context)
    if (node.domain && !visible[node.domain]) {
      setVisible(v => ({ ...v, [node.domain]: true }))
    }
    if (onlyAbnormal && !isAbnormalNode(node, alertNames)) {
      setOnlyAbnormal(false)
    }
    mapFocusRef.current?.(node)
  }

  const handleMapPick = props => {
    const matched = nodes.find(node => node.id === props?.id)
    if (matched) focusNode(matched, null)
  }

  const handleStageClick = stage => {
    const next = activeStage === stage.key ? null : stage.key
    setActiveStage(next)
    if (next) {
      setNodeDomainFilter('all')
      const stageNodes = nodes.filter(stage.match)
      const target = stageNodes.find(hasCoord) || stageNodes[0]
      if (target) {
        focusNode(target, {
          key: `stage:${stage.key}`,
          badge: `${stage.step} ${stage.label}`,
          summary: `当前环节共 ${stageNodes.length} 个厂站与设施节点`,
        })
      }
    }
  }

  const handleAlertClick = (item, index) => {
    const { node, exact } = findLinkedNode(nodes, { domain: item.domain, targetName: item.object, kind: item.kind })
    if (!node) return
    focusNode(node, {
      key: `alert:${index}`,
      tone: 'alert',
      badge: `告警聚焦 · ${item.kind || '异常'}`,
      summary: exact
        ? `${item.object ? `${item.object}：` : ''}${item.text || '需要关注'}`
        : `未找到同名坐标点，已聚焦同域代表厂站（原告警：${item.object || item.kind} · ${item.text || '需要关注'}）`,
    })
  }

  const handleOrderClick = (order, index) => {
    const { node, exact } = findLinkedNode(nodes, { domain: order.domain, targetName: order.name || order.code })
    if (!node) return
    focusNode(node, {
      key: `order:${index}`,
      tone: 'order',
      badge: `调度聚焦 · ${DOMAIN_NAMES[order.domain] || '跨域'}`,
      summary: exact
        ? `${order.name || order.code || '调度任务'}：${order.command || '只读调度摘要'}`
        : `未找到同名坐标点，已聚焦同域代表厂站（调度单：${order.name || order.code || '调度任务'} · ${order.command || '只读摘要'}）`,
    })
  }

  return <div className="cd-page hud-stage">
    <NetworkMap
      data={data}
      visible={visible}
      onlyAbnormal={onlyAbnormal}
      alertNames={alertNames}
      selectedId={selectedNode?.id || null}
      onPick={handleMapPick}
      fitKey={ver}
      mapFocusRef={mapFocusRef}
    />
    <header className="cd-header">
      <div className="cd-title"><span className="cd-mark">水</span><div><h1>供排水全链态势</h1><p>水源 · 水厂 · 供水管网 · 用户 · 污水厂 · 排口</p></div></div>
      <div className="cd-meta"><span className="cd-live"><i />跨域只读态势</span><span className="cd-demo">供水演示</span><span className="cd-mixed">排水测点 / 估算混合</span><span className="cd-time">更新于 {data?.asOf ? new Date(data.asOf).toLocaleTimeString('zh-CN') : '—'}</span></div>
      <nav className="cd-actions" aria-label="全城图层切换">
        <div className="cd-layers">{[['supply', '供水'], ['drainage', '排水']].map(([key, label]) => <button type="button" key={key} className={visible[key] ? 'active' : ''} aria-pressed={visible[key]} onClick={() => setVisible(v => ({ ...v, [key]: !v[key] }))}><i className={key} />{label}</button>)}</div>
      </nav>
    </header>

    <aside className="cd-left cd-panel">
      <div className="cd-panel-head">
        <div><small>全链运行</small><h2>供排水负荷</h2></div>
        <div className="cd-panel-head-r">
          <CaliberPopover label="口径" title="跨域数据口径与来源" width={224} align="right" tone="warn">
            <p><b>比例口径：</b>{balance.note || '供水与污水统计范围和时间覆盖不同，比例仅作态势参考。'}（比例非闭合水量平衡）</p>
            <p><b>数据源：</b>供水为 ext_seed 演示数据；排水复用监测库、拓扑与既有估算，现场采集链路未核验。未关联的跨域关系不补画。</p>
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
      <div className="cd-chain" role="group" aria-label="全链环节聚焦">
        {CHAIN_STAGES.map(stage => {
          const count = nodes.filter(stage.match).length
          const isActive = activeStage === stage.key
          return (
            <button
              type="button"
              className={'cd-chain-row' + (isActive ? ' active' : '')}
              key={stage.step}
              aria-pressed={isActive}
              onClick={() => handleStageClick(stage)}
            >
              <b>{stage.step}</b>
              <span>{stage.label}</span>
              <strong>{count}</strong>
              <i />
            </button>
          )
        })}
      </div>
      <div className="cd-node-directory">
        <div className="cd-filter-row">
          <div className="cd-domain-tabs" role="tablist" aria-label="节点域筛选">
            {[['all', '全部'], ['supply', '供水'], ['drainage', '污水/排水']].map(([key, label]) => (
              <button
                type="button"
                role="tab"
                key={key}
                aria-selected={nodeDomainFilter === key}
                className={nodeDomainFilter === key ? 'active' : ''}
                onClick={() => { setNodeDomainFilter(key); setActiveStage(null) }}
              >
                {label}
              </button>
            ))}
          </div>
          <button
            type="button"
            className={'cd-filter-pill' + (onlyAbnormal ? ' active' : '')}
            aria-pressed={onlyAbnormal}
            onClick={() => setOnlyAbnormal(v => !v)}
          >
            <i />异常 <b>{abnormalNodes.length}</b>
          </button>
        </div>
        <div className="cd-node-list" role="list" aria-label="厂站与设施空间联动列表">
          {filteredNodes.length ? filteredNodes.slice(0, 36).map(node => (
            <button
              type="button"
              role="listitem"
              key={node.id}
              className={'cd-jump-item' + (selectedNode?.id === node.id ? ' active' : '')}
              onClick={() => focusNode(node, null)}
            >
              <i className={node.domain === 'supply' ? 'supply' : 'drainage'} />
              <span>
                <b>{node.name}</b>
                <small>{NODE_NAMES[node.type] || node.type || '节点'} · {nodePrimarySummary(node)}</small>
              </span>
              <StatusTag value={node.status} />
            </button>
          )) : (
            <div className="cd-jump-empty">{onlyAbnormal ? '当前筛选范围暂无异常节点' : '当前筛选范围暂无厂站节点'}</div>
          )}
        </div>
      </div>
      <div className="cd-panel-foot-slim"><span className="cd-demo">供水：演示</span><span>比例非闭合水量平衡</span></div>
    </aside>

    <aside className="cd-right cd-panel">
      <div className="cd-panel-head"><div><small>当前关注</small><h2>告警摘要</h2></div><span className={alerts.length ? 'cd-count alert' : 'cd-count'}>{alerts.length}</span></div>
      {loading && !data ? (
        <div className="cd-empty compact">正在读取当前组织范围…</div>
      ) : error && !data ? (
        <div className="cd-empty compact"><b>暂时无法加载</b><span>{error}</span><button type="button" onClick={() => setRefresh(v => v + 1)}>重新加载</button></div>
      ) : alerts.length ? (
        <div className="cd-list">
          {alerts.slice(0, 6).map((item, index) => (
            <button
              type="button"
              className={'cd-alert' + (focusContext?.key === `alert:${index}` ? ' active' : '')}
              key={item.domain + item.kind + index}
              onClick={() => handleAlertClick(item, index)}
            >
              <i className={item.domain === 'supply' ? 'supply' : 'drainage'} />
              <span><b>{item.object || item.kind}</b><small>{item.text}</small></span>
              <em>{item.source === 'demo' ? '演示' : '测点'}</em>
            </button>
          ))}
        </div>
      ) : (
        <div className="cd-empty compact"><b>当前范围暂无告警</b><span>告警由供水与排水只读接口汇总</span></div>
      )}
      {error && data && <p className="cd-footnote" role="status">刷新失败，保留上次态势：{error}</p>}
      <div className="cd-divider" />
      <div className="cd-panel-head"><div><small>运行指挥</small><h2>调度单摘要</h2></div><span className="cd-count">{orders.length}</span></div>
      {orders.length ? (
        <div className="cd-list cd-orders">
          {orders.slice(0, 5).map((order, index) => (
            <button
              type="button"
              className={'cd-order' + (focusContext?.key === `order:${index}` ? ' active' : '')}
              key={order.domain + order.id + index}
              onClick={() => handleOrderClick(order, index)}
            >
              <span className={'cd-order-domain ' + order.domain}>{order.domain === 'supply' ? '供' : '排'}</span>
              <span className="cd-order-main"><b>{order.name || order.code || '调度任务'}</b><small>{order.command || order.code || '只读摘要'}</small></span>
              <StatusTag value={order.status} />
            </button>
          ))}
        </div>
      ) : (
        <div className="cd-empty compact"><b>暂无调度单</b><span>当前组织范围暂无运行调度单</span></div>
      )}
    </aside>

    {data && nodes.length === 0 && <div className="cd-empty-map"><b>当前组织范围暂无厂站或管网数据</b><span>切换组织范围，或稍后刷新态势数据。</span></div>}

    {selectedNode && (
      <section className="cd-node-card" aria-label="节点只读详情与实时负荷">
        <div className="cd-node-head">
          <div className="cd-node-title">
            <span className={'cd-node-domain ' + (selectedNode.domain === 'supply' ? 'supply' : 'drainage')}>
              {DOMAIN_NAMES[selectedNode.domain] || '跨域'}
            </span>
            <small>{NODE_NAMES[selectedNode.type] || '厂站节点'}</small>
            <b>{selectedNode.name}</b>
          </div>
          <div className="cd-node-head-r">
            <StatusTag value={selectedNode.status} />
            <button type="button" aria-label="关闭节点信息" onClick={() => { setSelected(null); setFocusContext(null) }}>×</button>
          </div>
        </div>

        {focusContext?.summary && (
          <div className={'cd-node-context ' + (focusContext.tone || '')}>
            <strong>{focusContext.badge}</strong>
            <span>{focusContext.summary}</span>
          </div>
        )}

        <div className="cd-node-load">
          <div className="cd-node-load-row">
            <span>{selectedLoadPct != null ? selectedLoadLabel : `${DOMAIN_NAMES[selectedNode.domain] || '系统'}域整体负荷参考`}</span>
            <strong>
              {selectedLoadPct != null
                ? `${fmt(selectedLoadPct, 1)}%`
                : domainLoadPct != null
                  ? `${fmt(domainLoadPct, 1)}%`
                  : '—'}
            </strong>
          </div>
          <div className="cd-load-track" role="presentation">
            <i
              className={(selectedLoadPct ?? domainLoadPct ?? 0) >= 85 ? 'warn' : selectedNode.domain === 'supply' ? 'supply' : 'drainage'}
              style={{ width: `${Math.max(0, Math.min(100, Number(selectedLoadPct ?? domainLoadPct ?? 0)))}%` }}
            />
          </div>
        </div>

        {selectedMetrics.length > 0 && (
          <div className="cd-node-metrics">
            {selectedMetrics.slice(0, 6).map(([key, value]) => (
              <div className="cd-node-metric" key={key}>
                <span>{METRICS[key][0]}</span>
                <strong>{fmt(value, key.includes('Pct') || key.includes('MPa') || key.includes('MgL') || key.includes('NTU') ? 2 : 1)}<small>{METRICS[key][1]}</small></strong>
              </div>
            ))}
          </div>
        )}

        <div className="cd-node-meta">
          <span>数据源：{nodeSourceLabel(selectedNode.dataSource)}</span>
          <span>在线：{selectedNode.online === true ? '在线' : selectedNode.online === false ? '离线' : '未接入'}</span>
          {selectedNode.dataTs && <span>时间：{new Date(selectedNode.dataTs).toLocaleTimeString('zh-CN')}</span>}
          {!hasCoord(selectedNode) && <span className="warn">暂无空间坐标</span>}
        </div>
      </section>
    )}

    <div className="cd-center-dock">
      <div className="cd-dock-row">
        <div className="cd-compare" aria-label="供排水实况对比">
          <span>供水<strong>{fmt(balance.supplyM3h)}</strong><small>m³/h</small></span>
          <span>污水<strong>{fmt(balance.wastewaterM3h)}</strong><small>m³/h</small></span>
          <span>污水/供水<strong>{fmt(balance.wastewaterSupplyRatioPct, 1)}</strong><small>%</small></span>
          <em>接口实况</em>
          <button type="button" className={'cd-legend-btn' + (legendOpen ? ' on' : '')} aria-expanded={legendOpen} onClick={() => setLegendOpen(open => !open)}>{legendOpen ? '收起图例' : '图例'}</button>
          {legendOpen && <div className="cd-legend-pop" role="list"><span><i className="supply" />供水与用户</span><span><i className="drainage" />排水与厂站</span><span>点色区分设施类型</span></div>}
        </div>
      </div>
    </div>
  </div>
}
