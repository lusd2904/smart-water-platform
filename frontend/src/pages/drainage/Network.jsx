import P5BPanel from './P5BPanel'
import { useChainFocus } from '../../components/waterchain/useChainFocus'
// 管网一张图（T23 A 范式 + T24 Map3D + T25 第 2b 批 N01-N08、X35、X38、X39）
import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudStage, HudCols, HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudAiCard, HudChart, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { MiniPager, aiProps, NET_COLOR, KIND_NET, PUMP_KIND, PUMP_STATUS, OUT_KIND, riskColor, riskTag, pieOpt, barOpt, dateLabel, useToast, GRADE_COLOR, CaliberNote } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { addLineLayer, addPointLayer, startFlow, bindInteraction, linesToFC, setData, setVisible, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useNetLines, useManholes, drainageLod, minDiaOf, MANHOLE_MIN_Z, MANHOLE_STATUS, manholesToFC, addPlainLine, lineFeature, kindFilter } from './geo3d'
import { NetTopDetail, NetBottomAnalysis, NetSensorPanel, QualityNodePopup } from './network/NetPanels'
import './drainage.css'
import './drainage-hud.css'

const PR_C = { P1: 'red', P2: 'orange', P3: 'yellow' }
const GRADE_LV = { A: 4, B: 4, C: 3, D: 1 }
const GRADE_TAG = { A: 'green', B: 'blue', C: 'yellow', D: 'red' }
const pumpColor = s => s === 'fault' ? '#ff4d4f' : s === 'standby' ? '#7a9ab8' : '#2ee6a6'
const CC_COLOR = { 待整改: '#ff4d4f', 整改中: '#ff8a3d', 已销号: '#2ee6a6' }
const UndergroundNet3D = lazy(() => import('./net3d/UndergroundNet3D'))
const PipeProfileDrawer = lazy(() => import('./network/PipeProfileDrawer'))

function NetworkMapView({ onState, onViewport }) {
  const m = useMap3D({ zoom: 11, onViewport })
  useEffect(() => { onState(m) }, [m.map, m.ml, m.ready, m.lowEnd, m.mode, onState])
  return <Map3D m={m} />
}

export default function Network() {
  const [stageMode, setStageMode] = useState('map')
  const [mapState, setMapState] = useState(null)
  const [viewport, setViewport] = useState(null)
  const onState = useCallback(next => setMapState(next), [])
  const m = stageMode === 'map' ? (mapState || { lowEnd: false, fitPoints() {}, flyTo() {} }) : { lowEnd: false, fitPoints() {}, flyTo() {} }
  return <NetworkContent stageMode={stageMode} setStageMode={setStageMode} clearMapState={() => setMapState(null)} m={m} viewport={viewport} mapView={stageMode === 'map' ? <NetworkMapView onState={onState} onViewport={setViewport} /> : null} />
}

function distToSeg(px, py, x1, y1, x2, y2, k) {
  const ax = (x1 - px) * k, ay = y1 - py, bx = (x2 - px) * k, by = y2 - py
  const dx = bx - ax, dy = by - ay, l2 = dx * dx + dy * dy
  const t = l2 ? Math.max(0, Math.min(1, -(ax * dx + ay * dy) / l2)) : 0
  return Math.hypot(ax + t * dx, ay + t * dy)
}

function NetworkContent({ stageMode, setStageMode, clearMapState, m, viewport, mapView }) {
  const focus = useChainFocus()
  const { geo, info, load: loadNet } = useNetLines()
  const { list: mhList, truncated: mhTrunc, load: loadMh } = useManholes()
  useEffect(() => { if (viewport) { loadNet(viewport); loadMh(viewport) } }, [viewport, loadNet, loadMh])
  useEffect(() => { if (stageMode === '3d' && viewport) loadMh({ ...viewport, z: Math.max(viewport.z || 0, MANHOLE_MIN_Z) }) }, [stageMode, viewport, loadMh])
  const { map, ml, ready } = m || {}

  const stats = useApi(() => api.netStats(), [])
  const health = useApi(() => dapi.netHealth(), [])
  const analysis = useApi(() => dapi.netAnalysis(), [])
  const diagnose = useApi(() => dapi.netDiagnose(), [])
  const sensors = useApi(() => dapi.netSensors(), [])

  const [mode, setMode] = useState('kind') // kind | risk | fullness | silt | health
  const [show, setShow] = useState({ WS: true, YS: true, pump: true, out: true, mh: true, cc: false, sensor: false, diag: false })
  const [perspective, setPerspective] = useState('all')
  const [fac, setFac] = useState(null)
  const [sel, setSel] = useState(null)
  const [selSensor, setSelSensor] = useState(null)
  const [riskPage, setRiskPage] = useState(1)
  const risk = useApi(() => api.segments({ sort: 'risk', page: riskPage, size: 7 }), [riskPage])

  const [leftTopTab, setLeftTopTab] = useState('struct') // struct | cctv | diag | press
  const [chartTab, setChartTab] = useState('len')
  const [leftBotTab, setLeftBotTab] = useState('health') // health | full | infil | cc | silt
  const [rightTab, setRightTab] = useState('top') // top | plan | sensors
  const [sensorKind, setSensorKind] = useState('all')

  const [zoneSel, setZoneSel] = useState(null)
  const [repPage, setRepPage] = useState(1)
  const [repVer, setRepVer] = useState(0)
  const rep = useApi(() => dapi.repairCandidates({ page: repPage, size: 6, zoneId: zoneSel?.zoneId || '' }), [repPage, zoneSel?.zoneId, repVer])
  const [checked, setChecked] = useState({})
  const [busy, setBusy] = useState(false)
  const [toast, say] = useToast()
  const focusedQuery = useRef('')

  const act = useRef({}), lowRef = useRef(false), hdRef = useRef(null), showRef = useRef(show), perspectiveRef = useRef(perspective)
  const pickCtl = useRef(null), popRef = useRef(null), fitted = useRef(false), sensorRef = useRef([]), landmarkRef = useRef(null)
  lowRef.current = m.lowEnd; hdRef.current = health.data; showRef.current = show; sensorRef.current = sensors.data?.items || []
  perspectiveRef.current = perspective

  // 初始化 Map3D 图层（只建一次）
  useEffect(() => {
    if (!ready || !map || !ml) return
    applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'drainage-network-landmarks', { items: [], lowEnd: m.lowEnd })
    const line = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true })
    if (!map.getLayer('net-hit')) map.addLayer({ id: 'net-hit', type: 'line', source: 'net', layout: { 'line-cap': 'round', 'line-join': 'round' }, paint: { 'line-color': '#000000', 'line-width': 12, 'line-opacity': 0.01 } })
    addPlainLine(map, 'diag-lines', { color: ['get', 'c'], width: 4.5, opacity: 0.9 })
    addPointLayer(map, 'zones', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], opacity: 0.28, strokeColor: ['get', 'color'], strokeWidth: ['get', 'w'] })
    addPlainLine(map, 'trace-up', { color: '#ffb547', width: 2.2, opacity: 0.78, dash: [2, 1.5] })
    addPlainLine(map, 'trace-hh-link', { color: '#ff8a3d', width: 1.4, opacity: 0.75, dash: [1, 1.5] })
    addPlainLine(map, 'trace-glow', { color: '#3ff2ff', width: 9, opacity: 0.25 })
    addPlainLine(map, 'trace-line', { color: '#3ff2ff', width: 3.5, opacity: 1, dash: [2, 1.6] })
    addPlainLine(map, 'trace-seg', { color: '#ffffff', width: 7, opacity: 1 })
    addPointLayer(map, 'manholes', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 0.8, opacity: 0.9 })
    addPointLayer(map, 'pumps', { data: EMPTY_FC, color: ['get', 'c'], radius: ['interpolate', ['linear'], ['zoom'], 10, 3.2, 14, 7], strokeColor: '#021028', strokeWidth: 1, opacity: 1 })
    addPointLayer(map, 'outs', { data: EMPTY_FC, color: ['get', 'c'], radius: ['interpolate', ['linear'], ['zoom'], 10, 2.6, 14, 6], strokeColor: ['get', 'sc'], strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'cc-pts', { data: EMPTY_FC, color: ['get', 'c'], radius: 4.5, strokeColor: '#ffffff', strokeWidth: 1, opacity: 0.95 })
    addPointLayer(map, 'pipe-sensors', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: 1.2, opacity: 0.95 })
    addPointLayer(map, 'trace-hh', { data: EMPTY_FC, color: '#ff8a3d', radius: 5, strokeColor: '#ffffff', strokeWidth: 1.2, opacity: 1 })
    addPointLayer(map, 'trace-pts', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: 2, opacity: 1 })

    popRef.current = new ml.Popup({ closeButton: false, closeOnClick: false, offset: 10, className: 'm3d-tt', maxWidth: '320px' })
    const stopFlow = startFlow(map, line.flowId, { enabled: () => !lowRef.current })
    const offs = [
      bindInteraction(map, ml, ['net-hit'], { onClick: (f, ll) => act.current.pickAt?.(ll) }),
      bindInteraction(map, ml, ['zones'], {
        tip: f => {
          const z = hdRef.current?.zones?.find(x => x.zoneId === f.properties.zoneId); if (!z) return null
          const gc = GRADE_COLOR[z.grade] || '#8aa'
          return `<b>${escapeHtml(z.zone)}</b>（${escapeHtml(z.plant)}）<br/>健康指数 <b style="color:${gc}">${fmt(z.score, 0)} · ${escapeHtml(z.grade)}级</b><br/>缺陷密度 ${fmt(z.density, 1)} 处/km · 平均风险 ${fmt(z.avgRisk, 0)}`
        },
        onClick: f => { const z = hdRef.current?.zones?.find(x => x.zoneId === f.properties.zoneId); if (z) act.current.pickZone?.(z) },
      }),
      bindInteraction(map, ml, ['pipe-sensors'], {
        tip: f => {
          const p = f.properties
          return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.subKind)}）<br/>${p.alarm === true || p.alarm === 'true' ? `<b style="color:#ff4d4f">${escapeHtml(p.alarmReason)}</b>` : '状态正常 · 点击查看详参'}`
        },
        onClick: f => { const s = sensorRef.current.find(x => x.id === f.properties.id); if (s) setSelSensor(s) },
      }),
      bindInteraction(map, ml, ['cc-pts'], {
        tip: f => { const p = f.properties; return `<b>混错接 ${escapeHtml(p.code)}</b>（${escapeHtml(p.status)}）<br/>${escapeHtml(p.kind)} · ${escapeHtml(p.trigger)}` },
      }),
      bindInteraction(map, ml, ['pumps'], { tip: f => { const p = f.properties; return `${escapeHtml(p.name)}<br/>${escapeHtml(PUMP_KIND[p.kind] || p.kind)} · ${escapeHtml(PUMP_STATUS[p.status] || p.status)} · 前池 ${escapeHtml(p.level)}m` } }),
      bindInteraction(map, ml, ['outs'], { tip: f => { const o = f.properties; return `${escapeHtml(o.code)} · ${escapeHtml(OUT_KIND[o.kind] || o.kind)}<br/>${escapeHtml(o.river)}${o.dryFlow === true || o.dryFlow === 'true' ? '<br/><b style="color:#ff4d4f">晴天出流·疑似混接</b>' : ''}` } }),
      bindInteraction(map, ml, ['manholes'], { tip: f => { const h = f.properties; return `${escapeHtml(h.code)} · ${escapeHtml(h.kind)}<br/>${escapeHtml(MANHOLE_STATUS[h.status] || h.status)}${h.depth != null && h.depth !== 'null' ? ` · 井深 ${escapeHtml(h.depth)}m` : ''}` } }),
      bindInteraction(map, ml, ['trace-hh'], { tip: f => `<b>上游排水户：${escapeHtml(f.properties.name)}</b><br/>${escapeHtml(f.properties.industry)} · 风险 ${escapeHtml(f.properties.risk)} · ${escapeHtml(f.properties.dailyFlow)} m³/d` }),
      bindInteraction(map, ml, ['trace-pts'], { tip: f => f.properties.tip || null }),
    ]
    return () => { stopFlow(); offs.forEach(f => f()); popRef.current?.remove(); popRef.current = null; pickCtl.current?.abort(); landmarkRef.current?.remove(); landmarkRef.current = null }
  }, [ready, map, ml])

  useEffect(() => {
    if (!ready || !map || !landmarkRef.current) return
    const pumps = (fac?.pumps || []).filter(p => p.lng && p.lat).map(p => ({ ...p, kind: 'pump', state: p.status, color: pumpColor(p.status) }))
    const hotspots = (analysis.data?.crossConnect?.items || []).filter(x => x.lng && x.lat && x.status !== '已销号' && ((viewport?.z || 11) >= 12 || show.cc || perspective === 'mixed')).map(x => ({ ...x, kind: 'beacon', state: 'alert', name: x.code || '混错接/偷排热点' }))
    landmarkRef.current.update([...pumps, ...hotspots])
  }, [ready, map, fac, analysis.data, viewport?.z, show.cc, perspective])

  // 管网 + 泵站排口
  useEffect(() => {
    if (!ready || !map || !geo) return
    setData(map, 'net', linesToFC(geo.lines))
    setFac(f => f || { pumps: geo.pumps || [], outfalls: geo.outfalls || [] })
  }, [ready, map, geo])

  useEffect(() => {
    if (!ready || !map || !fac) return
    setData(map, 'pumps', fc(fac.pumps.filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, { c: pumpColor(p.status), name: p.name, kind: p.kind, status: p.status, level: p.level }))))
    setData(map, 'outs', fc(fac.outfalls.filter(o => o.lng && o.lat).map(o => pointFeature(o.lng, o.lat, { c: o.dryFlow ? '#ff4d4f' : o.kind === 'plant' ? '#b37feb' : '#3ff2ff', sc: o.dryFlow ? '#ffffff' : '#021028', code: o.code, kind: o.kind, river: o.river, dryFlow: !!o.dryFlow }))))
    if (!fitted.current) {
      fitted.current = true
      const pts = [...fac.pumps, ...fac.outfalls].filter(p => p.lng && p.lat).map(p => [p.lng, p.lat])
      if (pts.length) m.fitPoints(pts)
    }
    // eslint-disable-next-line
  }, [ready, map, fac])

  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'manholes', manholesToFC(mhList))
  }, [ready, map, mhList])

  // 混错接、管网感知(井盖/气体/水质/压力)、结构诊断异常段叠加
  useEffect(() => {
    if (!ready || !map) return
    const ccs = analysis.data?.crossConnect?.items || []
    setData(map, 'cc-pts', fc(ccs.filter(x => x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, {
      id: x.id, code: x.code, kind: x.kind, trigger: x.trigger, status: x.status, c: CC_COLOR[x.status] || '#ffc53d',
    }))))
  }, [ready, map, analysis.data])

  useEffect(() => {
    if (!ready || !map) return
    const items = sensors.data?.items || []
    const kc = { cover: '#38bdf8', gas: '#b37feb', quality: '#2ee6a6', pressure: '#ffc53d' }
    setData(map, 'pipe-sensors', fc(items.filter(x => x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, {
      id: x.id, name: x.name, subKind: x.subKind, alarm: x.alarm, alarmReason: x.alarmReason,
      c: x.alarm ? '#ff4d4f' : (kc[x.kind] || '#38bdf8'), sc: x.alarm ? '#ffffff' : '#021028', r: x.alarm ? 6.5 : 4.2,
    }))))
  }, [ready, map, sensors.data])

  useEffect(() => {
    if (!ready || !map) return
    const iss = (diagnose.data?.items || []).filter(x => x.lng1 && x.lat1 && x.lng2 && x.lat2)
    setData(map, 'diag-lines', fc(iss.slice(0, 150).map(x => lineFeature([[x.lng1, x.lat1], [x.lng2, x.lat2]], {
      c: x.type === 'loop_ring' ? '#3ff2ff' : x.type === 'flow_anomaly' ? '#ff4d4f' : '#ff8a3d',
    }))))
  }, [ready, map, diagnose.data])

  // 图层开关
  useEffect(() => {
    if (!ready || !map) return
    ;['net-base', 'net-flow', 'net-hit'].forEach(i => map.getLayer(i) && map.setFilter(i, kindFilter(show, perspective)))
    setVisible(map, 'pumps', show.pump)
    setVisible(map, 'outs', show.out)
    setVisible(map, 'manholes', show.mh)
    const z = viewport?.z ?? map.getZoom(), lod = drainageLod(z)
    setVisible(map, 'cc-pts', show.cc || perspective === 'mixed' || lod >= 2)
    setVisible(map, 'pipe-sensors', show.sensor || lod >= 2)
    if (map.getLayer('cc-pts')) map.setFilter('cc-pts', show.cc || perspective === 'mixed' || lod === 3 ? null : ['!=', ['get', 'status'], '已销号'])
    if (map.getLayer('pipe-sensors')) map.setFilter('pipe-sensors', show.sensor || lod === 3 ? null : ['==', ['get', 'alarm'], true])
    setVisible(map, 'diag-lines', show.diag)
    setVisible(map, 'zones', z >= 12.2)
  }, [ready, map, show, perspective, viewport?.z])

  // 管网着色模式：类型 / 风险 / 充满度 / 淤积 / 片区健康
  useEffect(() => {
    if (!ready || !map || !map.getLayer('net-base')) return
    const color = mode === 'kind' ? ['match', ['get', 'kind'], ...Object.entries(NET_COLOR).flat(), '#8aa']
      : mode === 'fullness' ? ['step', ['get', 'risk'], '#2ee6a6', 50, '#ffc53d', 75, '#ff8a3d', 88, '#ff4d4f']
      : mode === 'silt' ? ['step', ['get', 'risk'], '#38bdf8', 55, '#ffc53d', 75, '#ff8a3d', 90, '#ff4d4f']
      : mode === 'risk' ? ['step', ['get', 'risk'], riskColor(0), 40, riskColor(40), 70, riskColor(70), 85, riskColor(85)]
      : '#5b7a99'
    map.setPaintProperty('net-base', 'line-color', color)
    map.setPaintProperty('net-base', 'line-opacity', mode === 'health' || perspective === 'mixed' ? 0.25 : 0.9)
    setVisible(map, 'net-flow', mode === 'kind' && perspective !== 'mixed')
  }, [ready, map, mode, perspective])

  // 片区气泡（片区健康或充满度模式显示）
  useEffect(() => {
    if (!ready || !map) return
    if (mode === 'health' && health.data) {
      const zs = health.data.zones, maxL = Math.max(...zs.map(z => z.lengthKm), 1)
      setData(map, 'zones', fc(zs.map(z => pointFeature(z.lng, z.lat, { zoneId: z.zoneId, color: GRADE_COLOR[z.grade] || '#8aa', r: 10 + 22 * Math.sqrt(z.lengthKm / maxL), w: zoneSel?.zoneId === z.zoneId ? 3 : 1.5 }))))
    } else if (mode === 'fullness' && analysis.data?.fullness?.zones) {
      const zs = analysis.data.fullness.zones
      setData(map, 'zones', fc(zs.map(z => pointFeature(z.lng, z.lat, { zoneId: z.zoneId, color: z.high ? '#ff4d4f' : '#3ff2ff', r: 10 + z.fullness * 20, w: 1.5 }))))
    } else {
      setData(map, 'zones', EMPTY_FC)
    }
  }, [ready, map, mode, health.data, analysis.data, zoneSel?.zoneId])

  const pickZone = z => {
    setZoneSel(s => s?.zoneId === z.zoneId ? null : z); setRepPage(1); setChecked({}); setRightTab('plan')
    if (map && z.lng && z.lat) m.flyTo([z.lng, z.lat], Math.max(map.getZoom(), 12.5))
  }
  const repList = rep.data?.list || []
  const nChecked = Object.values(checked).filter(Boolean).length
  const genPlan = () => {
    const ids = Object.entries(checked).filter(([, v]) => v).map(([k]) => +k)
    if (!ids.length) return
    setBusy(true)
    dapi.repairPlan(ids).then(ws => { say(`已生成 ${ws.length} 张修复工单草稿（${ws.map(w => w.code).join('、')}），请在业务系统「我的工作」人工确认`); setChecked({}); setRepVer(v => v + 1) })
      .catch(e => say('生成失败：' + e.message, true)).finally(() => setBusy(false))
  }

  // 选中管段 → 调用 trace-ext（N08 + X39 水质指纹）
  const pick = useCallback((id, lngLat, segment = null) => {
    setSel({ id, lngLat, segment, trace: null })
    dapi.netTraceExt(id).then(t => setSel(s => s?.id === id ? { ...s, trace: t } : s))
      .catch(e => setSel(s => s?.id === id ? { ...s, err: e.message } : s))
  }, [])

  const pickAt = useCallback(async ll => {
    if (!map) return
    const z = map.getZoom(), tol = 8 * 360 / (512 * Math.pow(2, z)), k = Math.cos(ll.lat * Math.PI / 180), box = tol * 1.5
    pickCtl.current?.abort(); const c = new AbortController(); pickCtl.current = c
    try {
      const kinds = ['HL', ...['WS', 'YS'].filter(kind => ['all', 'mixed'].includes(perspectiveRef.current) ? showRef.current[kind] : kind === perspectiveRef.current)]
      const res = await dapi.pick({ lng: ll.lng, lat: ll.lat, tol: Math.max(10, Math.round(box * 111320)), minDiameter: minDiaOf(z), kinds: kinds.join(',') }, c.signal)
      if (pickCtl.current !== c) return
      if (res?.segment?.id) pick(res.segment.id, [ll.lng, ll.lat], res.segment)
    } catch (e) {
      if (e?.name === 'AbortError' || e?.code === 'ERR_CANCELED' || c.signal.aborted || pickCtl.current !== c) return
      try {
        const d = await dapi.geo({ w: ll.lng - box / k, s: ll.lat - box, e: ll.lng + box / k, n: ll.lat + box, minDiameter: minDiaOf(z) }, c.signal)
        if (pickCtl.current !== c) return
        let best = null, bd = box
        for (const [id, kind, diameter, risk, p] of d.lines || []) {
          if (!(kind === 'HL' || (['all', 'mixed'].includes(perspectiveRef.current) ? showRef.current[kind] : kind === perspectiveRef.current)) || !p || p.length < 4) continue
          const dd = distToSeg(ll.lng, ll.lat, p[0], p[1], p[2], p[3], k)
          if (dd < bd) { bd = dd; best = { id, kind, diameter, risk, lng1: p[0], lat1: p[1], lng2: p[2], lat2: p[3] } }
        }
        if (best != null) pick(best.id, [ll.lng, ll.lat], best)
      } catch (fallbackError) { /* 兼容路径失败时忽略 */ }
    }
  }, [map, pick])
  act.current = { pickAt, pickZone }

  // 追溯高亮：下游路径 + 上游管网 + 上游排水户 + 户→井连线
  useEffect(() => {
    if (!ready || !map) return
    const t = sel?.trace
    if (!t) {
      ;['trace-glow', 'trace-line', 'trace-seg', 'trace-up', 'trace-hh-link'].forEach(i => setData(map, i, EMPTY_FC))
      ;['trace-pts', 'trace-hh'].forEach(i => setData(map, i, EMPTY_FC))
      popRef.current?.remove(); return
    }
    const s = t.segment
    const path = [[s.lng1, s.lat1], [s.lng2, s.lat2], ...(t.downstream || []).map(x => [x.lng2, x.lat2])]
    setData(map, 'trace-glow', fc([lineFeature(path)]))
    setData(map, 'trace-line', fc([lineFeature(path)]))
    setData(map, 'trace-seg', fc([lineFeature([[s.lng1, s.lat1], [s.lng2, s.lat2]])]))
    setData(map, 'trace-up', fc((t.upstreamLines || []).map(l => lineFeature(l))))
    setData(map, 'trace-hh-link', fc((t.householdLinks || []).map(l => lineFeature(l))))
    setData(map, 'trace-hh', fc((t.households || []).filter(h => h.lng && h.lat).map(h => pointFeature(h.lng, h.lat, {
      name: h.name, industry: h.industry, risk: h.risk, dailyFlow: h.dailyFlow,
    }))))
    const end = path[path.length - 1]
    const endTip = t.outfall?.id ? `下游排口 ${escapeHtml(t.outfall.code)}（${escapeHtml(t.outfall.river)}）` : `下游追溯终点（${(t.downstream || []).length} 段）`
    setData(map, 'trace-pts', fc([
      pointFeature(s.lng1, s.lat1, { c: '#ff8a3d', sc: '#ffffff', r: 6, tip: `起点 ${escapeHtml(s.code)}` }),
      pointFeature(end[0], end[1], { c: '#021028', sc: '#3ff2ff', r: 8, tip: endTip }),
    ]))
    const html = `<b style="color:#38bdf8">${escapeHtml(s.code)}</b> ${escapeHtml(KIND_NET[s.kind] || s.kind)}管 DN${escapeHtml(s.diameter)}<br/>${escapeHtml(s.road)} · 风险 <b style="color:${riskColor(s.risk)}">${fmt(s.risk, 0)}</b><br/>上游井 <b>${fmt(t.upstreamManholes, 0)}</b> 座 · 排水户 <b>${fmt(t.upstreamHouseholds, 0)}</b> 户`
    popRef.current?.setLngLat(sel.lngLat || [s.lng1, s.lat1]).setHTML(html).addTo(map)
  }, [ready, map, sel?.trace])

  const focusSeg = s => {
    if (!map) return
    const id = s.id || s.segmentId
    const c = [(s.lng1 + s.lng2) / 2, (s.lat1 + s.lat2) / 2]
    if (c[0] && c[1]) m.flyTo(c, 15)
    if (id) pick(id, c, s)
  }
  const focusPoint = (lng, lat) => {
    if (!map || lng == null || lat == null) return
    m.flyTo([lng, lat], 15)
    setData(map, 'trace-pts', fc([pointFeature(lng, lat, { c: '#ff8a3d', sc: '#ffffff', r: 8, tip: '深链定位焦点' })]))
  }

  useEffect(() => {
    if (!ready || !map || (!focus.householdId && !focus.manholeId && !focus.pipeId && !focus.segmentId && !focus.zoneId && !focus.hasCoordinates)) return
    const key = [focus.householdId, focus.manholeId, focus.pipeId, focus.segmentId, focus.zoneId, focus.lng, focus.lat].join(':')
    if (focusedQuery.current === key) return
    let didFocus = false
    const targetSegmentId = focus.segmentId || focus.pipeId
    const line = targetSegmentId && geo?.lines?.find(row => String(row[0]) === targetSegmentId)
    if (line?.[4]?.length >= 4) {
      const segment = { id: line[0], kind: line[1], diameter: line[2], risk: line[3], lng1: line[4][0], lat1: line[4][1], lng2: line[4][2], lat2: line[4][3] }
      focusSeg(segment); didFocus = true
    } else if (targetSegmentId) {
      focusedQuery.current = key
      dapi.netTraceExt(targetSegmentId).then(trace => {
        if (trace?.segment?.lng1 != null && trace?.segment?.lat1 != null && trace?.segment?.lng2 != null && trace?.segment?.lat2 != null) focusSeg(trace.segment)
      }).catch(() => {})
      didFocus = true
    } else if (focus.manholeId) {
      const manhole = mhList.find(row => String(row[0]) === focus.manholeId)
      if (manhole) { focusPoint(manhole[3], manhole[4]); didFocus = true }
    }
    if (!didFocus && focus.zoneId) {
      const zone = health.data?.zones?.find(row => String(row.zoneId) === focus.zoneId)
      if (zone) { setMode('health'); pickZone(zone); didFocus = true }
    }
    if (!didFocus && focus.hasCoordinates) { focusPoint(focus.lng, focus.lat); didFocus = true }
    if (didFocus) focusedQuery.current = key
  }, [ready, map, geo, mhList, health.data, focus.householdId, focus.manholeId, focus.pipeId, focus.segmentId, focus.zoneId, focus.hasCoordinates, focus.lng, focus.lat])

  const st = stats.data, hd = health.data, an = analysis.data, dg = diagnose.data
  const len = k => st?.segments?.find(x => x.k === k)?.len || 0
  const totalLen = len('WS') + len('YS') + len('HL')
  const cctv = st?.cctv || []
  const pieO = useMemo(() => st && pieOpt(st.segments.map(x => ({ name: (KIND_NET[x.k] || x.k) + '管', value: +x.len.toFixed(1), itemStyle: { color: NET_COLOR[x.k] } })), { center: ['32%', '52%'] }), [st])
  const cctvO = useMemo(() => st && barOpt(cctv.map(x => x.k + '级'), [
    { name: '管段数', data: cctv.map(x => ({ value: x.n, itemStyle: { color: ['#34d399', '#38bdf8', '#fbbf24', '#fb923c', '#f87171'][+x.k] } })), barMaxWidth: 26, label: { show: true, position: 'top', color: '#cbd5e1', fontSize: 11 } }],
    { grid: { left: 46, right: 10, top: 22, bottom: 24 } }), [st])
  const ageO = useMemo(() => hd && barOpt(hd.age.map(x => x.k), [{ name: '管长(km)', data: hd.age.map((x, i) => ({ value: x.v, itemStyle: { color: ['#34d399', '#38bdf8', '#fbbf24', '#fb923c'][i] } })), barMaxWidth: 26, label: { show: true, position: 'top', color: '#cbd5e1', fontSize: 11 } }], { grid: { left: 46, right: 10, top: 22, bottom: 24 } }), [hd])
  const matO = useMemo(() => hd && pieOpt(hd.material.map(x => ({ name: x.k, value: +x.v.toFixed(1) })), { center: ['32%', '52%'] }), [hd])
  const chartO = { len: pieO, cctv: cctvO, age: ageO, mat: matO }[chartTab]
  const t = sel?.trace, sg = t?.segment

  const left = <>
    <HudPanel title="结构评估与诊断" icon="chart"
      ext={<HudSeg items={[{ k: 'struct', t: '构成' }, { k: 'cctv', t: 'RI/MI' }, { k: 'diag', t: '诊断' }, { k: 'press', t: '压力' }]} value={leftTopTab} onChange={setLeftTopTab} />}
      style={{ flex: 'none', height: 270 }}>
      {leftTopTab === 'struct' ? <>
        <div className="dr2-tabs" style={{ marginBottom: 4 }}>
          {[['len', '类型'], ['cctv', 'CCTV等级'], ['age', '管龄'], ['mat', '材质']].map(([k, lbl]) =>
            <span key={k} className={'dr2-tab' + (chartTab === k ? ' on' : '')} onClick={() => setChartTab(k)}>{lbl}</span>)}
        </div>
        <div style={{ flex: 1, minHeight: 0 }}>{chartO ? <HudChart option={chartO} /> : <div className="hud-skel" style={{ height: 180 }} />}</div>
      </> : <NetTopDetail tab={leftTopTab} analysis={an} diagnose={dg} onFocusSeg={focusSeg} onFocusPoint={focusPoint} />}
    </HudPanel>
    <HudPanel title="管网运行分析（N01–N04）" icon="shield"
      ext={<HudSeg items={[{ k: 'health', t: '健康' }, { k: 'full', t: '充满度' }, { k: 'infil', t: '晴雨比' }, { k: 'cc', t: '混接' }, { k: 'silt', t: '淤积' }]} value={leftBotTab} onChange={setLeftBotTab} />} flex={1}>
      {leftBotTab === 'health' ? <>
        {hd?.ai && <HudAiCard {...aiProps(hd.ai)} style={{ flex: 'none', marginBottom: 8 }} />}
        <div className="drh-scroll">
          <HudAlertList items={hd ? hd.zones.map(z => ({
            id: z.zoneId, lv: GRADE_LV[z.grade] || 4, z,
            tag: <HudTag c={GRADE_TAG[z.grade] || 'gray'}>{z.grade}级 {fmt(z.score, 0)}</HudTag>,
            title: `${z.zone} · 缺陷 ${z.density}/km · 风险 ${fmt(z.avgRisk, 0)} · 管龄 ${fmt(z.age, 0)}年`,
            time: `待修 ${fmt(z.repairKm, 1)}km`,
          })) : null} onItem={a => { setMode('health'); pickZone(a.z) }} empty="暂无片区评估" />
        </div>
      </> : <NetBottomAnalysis tab={leftBotTab} analysis={an} onFocusZone={z => focusPoint(z.lng, z.lat)} onFocusPoint={focusPoint} onFocusSeg={focusSeg} />}
    </HudPanel>
  </>

  const riskItems = risk.data ? risk.data.list.map((s, i) => ({
    id: s.id, lv: s.risk >= 85 ? 1 : s.risk >= 70 ? 2 : 3, tag: riskTag(s.risk), s,
    title: `${(riskPage - 1) * 7 + i + 1}. ${s.code} · ${s.road} · ${KIND_NET[s.kind]}管 DN${s.diameter} · CCTV ${s.cctvGrade}级`,
    time: `淤积 ${fmt(s.siltRatio, 0)}%`,
  })) : null

  const right = <>
    <HudPanel title={{ top: '高风险管段 Top', plan: '修复计划生成', sensors: '井盖 · 气体 · 水质节点' }[rightTab]}
      icon={rightTab === 'sensors' ? 'flask' : rightTab === 'plan' ? 'wrench' : 'alert'}
      ext={<HudSeg items={[{ k: 'top', t: '风险' }, { k: 'plan', t: '计划' }, { k: 'sensors', t: '感知' }]} value={rightTab} onChange={setRightTab} />} flex={1.2}>
      {rightTab === 'top' && <>
        <div className="drh-scroll"><HudAlertList items={riskItems} onItem={a => focusSeg(a.s)} empty="暂无风险管段" /></div>
        {risk.data && <MiniPager page={riskPage} size={7} total={risk.data.total} onChange={setRiskPage} />}
      </>}
      {rightTab === 'plan' && <>
        {rep.data && <div style={{ flex: 'none', marginBottom: 8 }}>
          <HudKv cols={3} items={[
            { k: '候选管段', v: rep.data.total, unit: '段', n: 0 },
            { k: '管长', v: rep.data.lengthKm, unit: 'km', n: 1 },
            { k: '估算投资', v: rep.data.costWan / 10000, unit: '亿元', n: 2, color: 'var(--hud-warn)' },
          ]} />
        </div>}
        <div className="drh-bar">
          <span className="drh-hint">风险≥85 或 CCTV 4级</span>
          {zoneSel && <span className="hud-chip" onClick={() => { setZoneSel(null); setRepPage(1) }}>片区 {zoneSel.zone} <Icon n="x" s={11} /></span>}
        </div>
        <div className="drh-scroll">
          {repList.map(s => <div key={s.id} className="dr-chk">
            <input type="checkbox" checked={!!checked[s.id]} onChange={e => setChecked(c => ({ ...c, [s.id]: e.target.checked }))} />
            <HudTag c={PR_C[s.priority] || 'gray'}>{s.priority}</HudTag>
            <div className="m" style={{ cursor: 'pointer' }} onClick={() => focusSeg(s)}><b>{s.code} · {s.road} · DN{s.diameter}</b><span>CCTV {s.cctvGrade}级 · {s.method}</span></div>
            <span className="cost num">{fmt(s.cost, 1)}万</span></div>)}
        </div>
        {rep.data && <MiniPager page={repPage} size={6} total={rep.data.total} onChange={setRepPage} />}
        <div className="drh-bar" style={{ marginTop: 6, marginBottom: 0 }}>
          <button className="hud-btn ghost sm" onClick={() => setChecked(c => { const n = { ...c }; repList.forEach(s => n[s.id] = true); return n })}>全选</button>
          <button className="hud-btn ghost sm" onClick={() => setChecked({})}>清空</button>
          <span className="drh-sp" />
          <button className="hud-btn sm" disabled={!nChecked || busy} onClick={genPlan}><Icon n="dispatch" s={13} />{busy ? '生成中…' : `生成工单草稿（${nChecked}）`}</button>
        </div>
        <HudDeepLink to="/biz/order/workorders">工单确认 · 去业务系统办理</HudDeepLink>
      </>}
      {rightTab === 'sensors' && <NetSensorPanel sensors={sensors.data} sensorKind={sensorKind} setSensorKind={setSensorKind} onSelectSensor={setSelSensor} onFocusPoint={focusPoint} />}
    </HudPanel>
    <HudPanel title="上下游追溯到户与指纹匹配（N08·X39）" icon="route" ext={sg && riskTag(sg.risk)} flex={1}>
      {!sel && <div className="hud-empty">点击地图管段或上方高风险段，追溯至排水户与排口</div>}
      {sel && !t && !sel.err && <div className="hud-skel" style={{ height: 150 }} />}
      {sel?.err && <div className="hud-empty">{sel.err}</div>}
      {sg && <div className="drh-scroll" style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <HudKv cols={3} items={[
          { k: '管段', v: `${sg.code} DN${sg.diameter}` }, { k: '材质/坡度', v: `${sg.material} ${fmt(sg.slope, 1)}‰` },
          { k: 'CCTV/淤积', v: `${sg.cctvGrade}级 / ${fmt(sg.siltRatio, 0)}%` },
          { k: '下游管段', v: (t.downstream || []).length, unit: '段', n: 0, color: 'var(--hud-primary)' },
          { k: '上游井', v: t.upstreamManholes, unit: '座', n: 0 },
          { k: '上游排水户', v: t.upstreamHouseholds, unit: '户', n: 0, color: 'var(--hud-warn)' },
        ]} />
        <div className="drh-hint">去向：{t.outfall?.id ? <b className="t-cyan">排口 {t.outfall.code}（{OUT_KIND[t.outfall.kind]}，入 {t.outfall.river}）</b> : <b className="t-cyan">{sg.kind === 'WS' ? '汇入污水厂主干' : '追溯至末端'}</b>}</div>
        {t.fingerprintMatches?.length > 0 && <div style={{ fontSize: 11, color: 'var(--hud-t2)' }}>
          <b>邻近水质节点 {t.nearestQualityNode?.code} 指纹匹配（X39）：</b>
          <div className="drh-bar" style={{ marginTop: 4, marginBottom: 2 }}>
            {t.fingerprintMatches.map(fp => <HudTag key={fp.code} c={fp.similarity >= 80 ? 'orange' : 'cyan'}>{fp.industry}·{fp.name} {fmt(fp.similarity, 0)}%</HudTag>)}
          </div>
        </div>}
        {t.households?.length > 0 && <HudAlertList items={t.households.slice(0, 6).map(h => ({
          id: h.id, h, lv: h.risk === '高' ? 1 : 3,
          tag: <HudTag c={h.risk === '高' ? 'red' : 'yellow'}>{h.industry}</HudTag>,
          title: `${h.name} · 许可 ${h.permit} · 日排 ${fmt(h.dailyFlow, 0)} m³/d`,
        }))} onItem={a => focusPoint(a.h.lng, a.h.lat)} />}
      </div>}
    </HudPanel>
  </>

  if (stageMode === '3d') return <div style={{ position: 'fixed', top: 122, left: 16, right: 16, bottom: 68, zIndex: 32, display: 'flex', minHeight: 0, minWidth: 0, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }}>
    <Suspense fallback={<div className="loading">地下管网三维剖面加载中…</div>}><UndergroundNet3D lines={geo?.lines} manholes={mhList} sensors={sensors.data?.items} crossConnects={analysis.data?.crossConnect?.items} trace={sel?.trace} colorMode={mode} onBack={() => { clearMapState(); setStageMode('map') }} /></Suspense>
  </div>

  return <>
    {toast}
    {focus.hasFocus && <div role="status" style={{ position: 'fixed', zIndex: 90, top: 78, left: 18, display: 'flex', gap: 10, alignItems: 'center', padding: '8px 12px', borderRadius: 8, color: '#dff6ff', background: 'rgba(4,22,40,.94)', border: '1px solid rgba(56,189,248,.45)' }}>
      <span>来自 {focus.from ? new URL(focus.from, window.location.origin).pathname : focus.sector || '业务链路'} 的定位焦点{focus.householdId ? ' · 排水户 #' + focus.householdId : ''}{focus.manholeId ? ' · 检查井 #' + focus.manholeId : ''}{focus.segmentId || focus.pipeId ? ' · 管段 #' + (focus.segmentId || focus.pipeId) : ''}{focus.zoneId ? ' · 片区 #' + focus.zoneId : ''}</span>
      {focus.from && <button type="button" className="hud-btn ghost sm" onClick={focus.returnToFrom}>返回原页面</button>}
      <button type="button" className="hud-btn ghost sm" onClick={focus.clearFocus}>清除聚焦</button>
    </div>}
    <HudStage bg={mapView}>
      <HudCols left={left} right={right} />
      <div className="drh-mid">
        <HudKpis>
          <HudKpi k="管网总长" icon="pipe" v={st ? totalLen : null} unit="km" sub={`检查井 ${fmt(st?.manholes, 0)} 座 · 平均充满度 ${an?.fullness?.avg != null ? fmt(an.fullness.avg * 100, 0) + '%' : '--'}`} />
          <HudKpi k="污水 / 雨水管" icon="cloudRain" kind="dual" sv={[{ k: '污水', v: st ? len('WS') : null, unit: 'km', color: NET_COLOR.WS }, { k: '雨水', v: st ? len('YS') : null, unit: 'km', color: NET_COLOR.YS }]} />
          <HudKpi k="结构异常(N01·X35)" icon="alert" v={dg?.totalIssues} n={0} unit="处" color="var(--hud-orange)" glow="warn" sub={`环网 ${dg?.summary?.loop_ring ?? 0} · 流向 ${dg?.summary?.flow_anomaly ?? 0} · 逆坡 ${dg?.summary?.reverse_slope ?? 0}`} />
          <HudKpi k="混错接销号率" icon="checkSq" v={an?.crossConnect?.closeRate} n={1} unit="%" color="var(--hud-ok)" sub={`已销号 ${an?.crossConnect?.closed ?? '--'}/${an?.crossConnect?.total ?? '--'} 处`} />
          <HudKpi k="感知告警(N06·N07)" icon="activity" v={(sensors.data?.summary?.cover?.alarm || 0) + (sensors.data?.summary?.gas?.alarm || 0) + (sensors.data?.summary?.quality?.alarm || 0)} n={0} unit="点" color="var(--hud-danger)" glow="danger" sub={`井盖 ${sensors.data?.summary?.cover?.alarm || 0} · 气体 ${sensors.data?.summary?.gas?.alarm || 0} · 水质 ${sensors.data?.summary?.quality?.alarm || 0}`} />
        </HudKpis>
        <div className="drh-row">
          <div className="drh-float">
            <button type="button" className="hud-btn" style={{ pointerEvents: 'auto' }} onClick={() => { clearMapState(); setStageMode('3d') }}>🕳️ 地下管网 3D 透视</button>
            <div className="row" aria-label="雨污分流透视切换条"><span className="t-muted">雨污分流透视</span><HudSeg items={[{ k: 'all', t: '全部' }, { k: 'WS', t: '污水 WS' }, { k: 'YS', t: '雨水 YS' }, { k: 'mixed', t: '混错接' }]} value={perspective} onChange={setPerspective} /></div>
            <div className="row"><span className="t-muted">着色</span><HudSeg items={[{ k: 'kind', t: '类型' }, { k: 'risk', t: '风险' }, { k: 'fullness', t: '充满度' }, { k: 'silt', t: '淤积' }, { k: 'health', t: '片区健康' }]} value={mode} onChange={setMode} /></div>
            <div className="row">{[['WS', '污水'], ['YS', '雨水'], ['pump', '泵站'], ['out', '排口'], ['mh', '检查井'], ['cc', '混错接'], ['sensor', '井盖气体水质'], ['diag', '结构诊断']].map(([k, n]) =>
              <label key={k} className="drh-chk"><input type="checkbox" checked={show[k]} onChange={e => setShow(s => ({ ...s, [k]: e.target.checked }))} />{n}</label>)}</div>
          </div>
          <div className="drh-float">
            <div className="row"><Icon n="layers" s={13} c="var(--hud-primary)" /><span>L{drainageLod(info.z)} · z<span className="num">{fmt(info.z, 1)}</span> · ≥DN<span className="num">{info.minD}</span> · 已渲染 <b className="num t-cyan">{fmt(info.n, 0)}</b> 段</span></div>
            {info.z >= MANHOLE_MIN_Z && <div className="row"><span>检查井 <b className="num t-cyan">{fmt(mhList.length, 0)}</b> 座{mhTrunc && '(截断)'}</span></div>}
            <div className="row" style={{ marginTop: 4, justifyContent: 'flex-end' }}><P5BPanel domain="drainage" topic="network" title="水力情景 · 管网养护" compact /></div>
          </div>
        </div>
      </div>
      <div className="drh-bl drh-float">
        <CaliberNote text={an?.caliber} style={{ padding: '2px 6px' }} />
        <div className="row">
          <span className="drh-lg"><i style={{ background: NET_COLOR.WS }} />污水</span><span className="drh-lg"><i style={{ background: NET_COLOR.YS }} />雨水</span>
          <span className="drh-lg"><i style={{ background: '#3ff2ff' }} />环状/下游追溯</span><span className="drh-lg"><i style={{ background: '#ffb547' }} />上游支管</span>
          <span className="drh-lg"><i className="dot" style={{ background: '#ff8a3d' }} />追溯排水户</span>
          <span className="drh-lg"><i className="dot" style={{ background: '#b37feb' }} />气体/感知点</span>
        </div>
      </div>
      <QualityNodePopup sensor={selSensor} onClose={() => setSelSensor(null)} />
      {sel && <Suspense fallback={null}><PipeProfileDrawer segment={{ id: sel.id, ...sel.segment, ...sel.trace?.segment }} manholes={mhList} onClose={() => setSel(null)} /></Suspense>}
    </HudStage>
  </>
}
