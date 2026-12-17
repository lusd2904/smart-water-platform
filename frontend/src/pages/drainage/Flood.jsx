import P5BPanel from './P5BPanel'
// 防汛排涝（T23 C 范式 + T24 Map3D + T25 第 2b 批 F01-F07、X36、X41）：
// 标准降雨等级(GB/T 28592) + 易涝点分级与视频 + 窨井液位关联 + 预计算内涝网格推演 + 雷达短临格点 + 雨前预排空 + 布防签到 + 积水事件闭环 + 台风路径
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudRankBar, HudAiCard, HudChart, HudDeepLink, Icon, CaliberPopover, CompactEmpty, deepLink } from '../../components/hud'
import { useApi } from '../../api'
import { dapi } from './api'
import { grad, aiProps, useToast, tsLabel, DEPTH_COLOR, LEVEL_NAME, LEVEL_COLOR, VideoPreviewModal } from './common'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addPointLayer, addExtrusionLayer, addPolygonLayer, addHeatLayer, bindInteraction, setData, setVisible, fc, pointFeature, circlePolygon, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { addPlainLine, lineFeature } from './geo3d'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { WaterlogManholePanel, FloodDeployPanel, FloodEventsPanel } from './flood/FloodPanels'
import { FLOOD_DEPTH_CM, SOURCE_META, isFreshIot, pointSourceMeta, currentWaterlog, waterlogLevel as depthLevel } from './flood/waterlog'
import { JointPanel } from './flood/JointPanel'
import { useStormSim } from '../../components/twin3d/stormSim'
import './drainage.css'
import './drainage-hud.css'
import './flood.css'

const STORM_BANDS = [[8, '小雨'], [18, '中雨'], [35, '大雨'], [50, '暴雨'], [70, '大暴雨'], [Infinity, '特大暴雨']]
function stormGrade(rainMmH) {
  const rain = Number(rainMmH) || 0
  if (rain <= 0) return { level: 0, name: '晴天基准' }
  const index = STORM_BANDS.findIndex(([max]) => rain < max)
  const i = index < 0 ? STORM_BANDS.length - 1 : index
  return { level: i + 1, name: STORM_BANDS[i][1] }
}

const UnderpassFlood3D = lazy(() => import('./flood3d/UnderpassFlood3D'))

const RES_COLOR = '#a78bfa' // F06 布防位置仍是演示来源。
const SCEN = [[30, 2], [50, 2], [80, 3], [120, 3]]
const LV_TAG = { 1: 'red', 2: 'orange', 3: 'amber', 4: 'cyan' }
const LAUNCH_ST = { draft: ['gray', '待确认'], confirmed: ['red', '已启动'], cancelled: ['gray', '已撤销'], closed: ['green', '已解除'] }
const PUMP_ST = { running: '运行', standby: '待机', fault: '故障', maintain: '检修', stopped: '停机' }
const COL_SCALE = 25, COL_RADIUS_M = 160

const cellPoly = (lng, lat, dlng, dlat, props) => ({
  type: 'Feature',
  geometry: { type: 'Polygon', coordinates: [[[lng - dlng, lat - dlat], [lng + dlng, lat - dlat], [lng + dlng, lat + dlat], [lng - dlng, lat + dlat], [lng - dlng, lat - dlat]]] },
  properties: props,
})
const kmCircle = (lng, lat, km, props) => circlePolygon(lng, lat, km * 1000, props, 36)

const RISK_FILTERS = [
  { k: 'all', t: '全部' },
  { k: 'depthOver', t: '仅积水超警' },
  { k: 'backwater', t: '顶托风险' },
]

const csvCell = v => {
  const s = v == null ? '--' : String(v)
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

const downloadFloodCsv = (filename, rows) => {
  const lines = rows.map(r => r.map(csvCell).join(','))
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

const backwaterLabel = jp => {
  if (!jp) return '--'
  if (!jp.linked) return jp.linkNote || '未关联外江测站'
  if (jp.startStatus === 'no_stop' || !(jp.stopDrainLevelM > 0)) return '已关联（未登记停排水位）'
  const marginTxt = jp.marginM == null ? '--' : fmt(jp.marginM, 2)
  if (jp.simultaneous) return `已顶托·同时超阈（余量 ${marginTxt}m）`
  if (jp.backed || jp.startStatus === 'already') return `已顶托（外江 ${jp.outerLevelM == null ? '--' : fmt(jp.outerLevelM, 2)}m/停排 ${fmt(jp.stopDrainLevelM, 2)}m，余量 ${marginTxt}m）`
  if (jp.startStatus === 'forecast' && jp.startAt) return `预计 ${tsLabel(jp.startAt)} 顶托（余量 ${marginTxt}m）`
  return `未顶托（余量 ${marginTxt}m）`
}

const isBackwaterRiskPoint = jp => Boolean(jp && (
  jp.simultaneous || jp.backed || jp.startStatus === 'already' || jp.startStatus === 'forecast'
  || (jp.linked && jp.marginM != null && Number(jp.marginM) <= 0.3)
))

export default function Flood() {
  const navigate = useNavigate()
  const [snapshotClock, setSnapshotClock] = useState(() => Date.now())
  const ov = useApi(() => dapi.floodOverview(), [])
  const rp = useApi(() => dapi.floodReplay(168), [])
  const wl = useApi(() => dapi.floodWaterlog(), [snapshotClock])
  const rg = useApi(() => dapi.floodRainGrade(), [])
  const rad = useApi(() => dapi.floodRadar(), [])
  const typ = useApi(() => dapi.floodTyphoon(), [])
  const ops = useApi(() => dapi.floodOps(), [])
  const joint = useApi(() => dapi.floodJoint(), [])
  const launches = useApi(() => dapi.floodLaunches(), [])

  const [mode, setMode] = useState('now') // now | replay | predict
  const [idx, setIdx] = useState(null)
  const [play, setPlay] = useState(false)
  const [scen, setScen] = useState(1)
  const [pred, setPred] = useState(null)
  const [inund, setInund] = useState(null)
  const [radIdx, setRadIdx] = useState(2) // 默认展示 +60 min 短临雷达
  const [selPt, setSelPt] = useState(null)
  const mhSeries = useApi(() => selPt ? dapi.floodManholeSeries(selPt.id) : Promise.resolve(null), [selPt?.id])

  const [showL, setShowL] = useState({ flood: true, grid: true, radar: true, typhoon: true, deploy: true, mh: true })
  const [rtTopTab, setRtTopTab] = useState('plan') // plan | preEmpty
  const [rtMidTab, setRtMidTab] = useState('deploy') // deploy | res
  const [rtBotTab, setRtBotTab] = useState('warn') // warn | events
  const [videoModal, setVideoModal] = useState(null)
  const [draftBusy, setDraftBusy] = useState(false)
  const [stageMode, setStageMode] = useState('map')
  const [riskFilter, setRiskFilter] = useState('all') // all | depthOver | backwater
  const [mapOverlay, setMapOverlay] = useState(null) // null | 'layers' | 'legend'
  const dockRef = useRef(null)
  const [toast, say] = useToast()
  const storm = useStormSim()

  useEffect(() => {
    if (!mapOverlay) return undefined
    const onDown = e => { if (!dockRef.current?.contains(e.target)) setMapOverlay(null) }
    const onKey = e => { if (e.key === 'Escape') setMapOverlay(null) }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [mapOverlay])

  const m = useMap3D({ zoom: 10.5 })
  const { map, ml, ready } = m
  const ptsRef = useRef([]), depthRef = useRef({})
  const landmarkRef = useRef(null)

  const o = ov.data, r = rp.data
  const wlPts = wl.data?.points || []
  const mergedPts = useMemo(() => {
    const mapWl = Object.fromEntries(wlPts.map(x => [x.id, x]))
    return (o?.points || []).map(p => currentWaterlog({ ...p, ...(mapWl[p.id] || {}) }))
  }, [o, wlPts, snapshotClock])
  const displayPts = useMemo(() => mergedPts.map(p => mode === 'now' ? p : ({ ...p, source: 'seed', freshness: 'demo' })), [mergedPts, mode])
  const selectedPoint = displayPts.find(p => p.id === selPt?.id)
  const stagePoint = selectedPoint || displayPts[0]
  ptsRef.current = displayPts

  useEffect(() => {
    const timer = setInterval(() => setSnapshotClock(Date.now()), 60000)
    return () => clearInterval(timer)
  }, [])

  useEffect(() => {
    if (!r || idx != null) return
    let mx = 0
    r.rain.forEach((v, i) => { if (v > r.rain[mx]) mx = i })
    setIdx(mx)
  }, [r])
  useEffect(() => {
    if (!play || !r) return
    const t = setInterval(() => setIdx(i => (i + 1) % r.ts.length), 450)
    return () => clearInterval(t)
  }, [play, r])

  const runPred = k => {
    setScen(k); setPred({ loading: true }); setInund({ loading: true })
    dapi.floodPredict(...SCEN[k]).then(d => setPred({ data: d })).catch(e => setPred({ err: e.message }))
    dapi.floodInundation(...SCEN[k]).then(d => setInund({ data: d })).catch(e => setInund({ err: e.message }))
  }
  useEffect(() => { if (mode === 'predict' && !pred) runPred(scen) }, [mode])

  const depthOf = useMemo(() => {
    const dm = {}
    if (!o) return dm
    if (mode === 'now') mergedPts.forEach(p => dm[p.id] = p.depthCm ?? p.depth ?? 0)
    else if (mode === 'replay' && r && idx != null) o.points.forEach(p => dm[p.id] = r.depth[p.id]?.[idx] ?? 0)
    else if (mode === 'predict' && pred?.data) pred.data.points.forEach(p => dm[p.id] = p.depth)
    return dm
  }, [o, mergedPts, r, idx, mode, pred])
  depthRef.current = depthOf

  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'flood-risk-landmarks', { items: [], lowEnd: m.lowEnd })
    return () => { landmarkRef.current?.remove(); landmarkRef.current = null; city.remove() }
  }, [ready, map, ml, m.lowEnd])

  useEffect(() => {
    landmarkRef.current?.update(displayPts.filter(p => p.lng && p.lat && isFreshIot(p) && (depthOf[p.id] || 0) > FLOOD_DEPTH_CM.yellow).map(p => ({
      lng: p.lng, lat: p.lat, kind: 'beacon', state: 'alert', label: p.name,
    })))
  }, [displayPts, depthOf])

  // Map3D 图层初始化（只建一次）
  useEffect(() => {
    if (!ready || !map || !ml) return
    addPolygonLayer(map, 'typhoon-wind', { data: EMPTY_FC, fillColor: ['get', 'fc'], fillOpacity: 0.14, lineColor: ['get', 'lc'], lineWidth: 1.4 })
    addHeatLayer(map, 'radar-heat', { data: EMPTY_FC, weightProp: 'w', maxWeight: 45, radius: 34, intensity: 1.15 })
    addExtrusionLayer(map, 'inundation-3d', { data: EMPTY_FC, heightProp: 'h', scale: 18, color: ['get', 'c'], opacity: 0.68 })
    addPointLayer(map, 'zone-risk', { data: EMPTY_FC, color: ['get', 'c'], radius: 28, opacity: 0.16, strokeColor: ['get', 'c'], strokeWidth: 1 })
    addExtrusionLayer(map, 'flood-col', { data: EMPTY_FC, heightProp: 'h', scale: COL_SCALE, color: ['get', 'c'], opacity: 0.85 })
    addPlainLine(map, 'typhoon-track', { color: ['get', 'c'], width: 2.5, opacity: 0.9, dash: [3, 2] })
    addPointLayer(map, 'typhoon-pts', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#ffffff', strokeWidth: 1.4, opacity: 0.95 })
    addPointLayer(map, 'mh-over', { data: EMPTY_FC, color: '#ffc53d', radius: 4.5, strokeColor: '#ff4d4f', strokeWidth: 1.5, opacity: 0.95 })
    addPointLayer(map, 'flood-pts', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: ['get', 'sc'], strokeWidth: ['get', 'sw'], opacity: 0.95 })
    addPointLayer(map, 'res', { data: EMPTY_FC, color: RES_COLOR, radius: 5.5, strokeColor: '#ffffff', strokeWidth: 1.5, opacity: 1 })

    const offs = [
      bindInteraction(map, ml, ['flood-pts'], {
        tip: f => {
          const p = ptsRef.current.find(x => x.id === f.properties.id); if (!p) return null
          const d = depthRef.current[p.id] || 0, lv = depthLevel(d)
          const src = pointSourceMeta(p)
          const observed = p.observedAt ? `${tsLabel(p.observedAt)} · ${p.freshnessMinutes ?? 0} 分钟前` : '无观测时刻'
          const depthColor = isFreshIot(p) ? DEPTH_COLOR[lv] : src.color
          return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.plant)}）<br/><b style='color:${src.color}'>${src.label}</b> · ${escapeHtml(observed)}<br/>积水 <b style='color:${depthColor}'>${fmt(d, 1)} cm</b>${isFreshIot(p) && p.manhole?.warnAhead ? ' · <b style="color:#ffc53d">窨井超前预警</b>' : ''}<br/>关联泵站：${escapeHtml(p.pumpName || '--')} · 停排水位 ${fmt(p.stopDrainLevelM, 2)}m`
        },
        onClick: f => { const p = ptsRef.current.find(x => x.id === f.properties.id); if (p) setSelPt(p) },
      }),
      bindInteraction(map, ml, ['mh-over'], {
        tip: f => `<b>关联窨井：${escapeHtml(f.properties.code)}</b><br/>液位 ${escapeHtml(f.properties.lv)}m / 限 ${escapeHtml(f.properties.lim)}m（超前 ${escapeHtml(f.properties.lead)}min）`,
      }),
      bindInteraction(map, ml, ['res'], {
        tip: f => { const x = f.properties; return `${escapeHtml(x.name)}<br/>演示布防点位（非现场实测）<br/>${escapeHtml(x.kind)} · ${escapeHtml(x.status)}` },
      }),
      bindInteraction(map, ml, ['typhoon-pts'], {
        tip: f => `<b>${escapeHtml(f.properties.storm)}</b> · ${escapeHtml(f.properties.grade)}<br/>气压 ${escapeHtml(f.properties.pres)} hPa · 风速 ${escapeHtml(f.properties.wind)} m/s`,
      }),
    ]
    return () => offs.forEach(f => f())
  }, [ready, map, ml])

  // 布防队伍/应急资源图层 + 初始视野
  useEffect(() => {
    if (!ready || !map || !o) return
    const deps = ops.data?.deploy?.items
    if (deps?.length) {
      setData(map, 'res', fc(deps.filter(x => x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, { name: `${x.resourceName} → ${x.targetPointName}`, kind: x.kind, status: x.status }))))
    } else {
      setData(map, 'res', fc(o.resources.filter(x => x.kind !== '防汛物资' && x.lng && x.lat).map(x => pointFeature(x.lng, x.lat, { name: x.name, kind: x.kind, status: x.status }))))
    }
    const fit = () => { map.resize(); m.fitPoints(o.points.filter(p => p.lng && p.lat).map(p => [p.lng, p.lat]), { pad: [60, 40, 80, 40], maxZoom: 13.5 }) }
    fit(); const t = setTimeout(fit, 400)
    return () => clearTimeout(t)
    // eslint-disable-next-line
  }, [ready, map, o, ops.data])

  // 易涝点 3D 柱 + 窨井超限关联点 + 预计算内涝网格 3D
  useEffect(() => {
    if (!ready || !map || !mergedPts.length) return
    const ps = displayPts.filter(p => p.lng && p.lat)
    setData(map, 'flood-pts', fc(ps.map(p => {
      const d = depthOf[p.id] || 0, lv = depthLevel(d)
      const live = isFreshIot(p)
      const source = pointSourceMeta(p)
      return pointFeature(p.lng, p.lat, {
        id: p.id, c: live ? DEPTH_COLOR[lv] : source.color, r: 4 + Math.min(12, d / 4),
        sc: source.color,
        sw: selPt?.id === p.id ? 2.8 : 1.8,
      })
    })))
    setData(map, 'flood-col', fc(ps.filter(p => (depthOf[p.id] || 0) > FLOOD_DEPTH_CM.wet).map(p => {
      const live = isFreshIot(p)
      const color = live ? DEPTH_COLOR[depthLevel(depthOf[p.id] || 0)] : pointSourceMeta(p).color
      return circlePolygon(p.lng, p.lat, COL_RADIUS_M, { id: p.id, h: depthOf[p.id] || 0, c: color })
    })))
    setData(map, 'mh-over', fc(ps.filter(p => isFreshIot(p) && p.manhole?.over && p.lng && p.lat).map(p => pointFeature(p.lng + 0.0006, p.lat + 0.0005, {
      code: p.manhole.code || '检查井', lv: p.manhole.levelM, lim: p.manhole.limitM, lead: p.manhole.leadMinutes,
    }))))
    setData(map, 'zone-risk', mode === 'predict' && pred?.data
      ? fc(pred.data.zones.filter(z => z.level !== '低' && z.lng && z.lat).map(z => pointFeature(z.lng, z.lat, { c: z.level === '高' ? '#ff4d4f' : '#ff8a3d' })))
      : EMPTY_FC)
    setData(map, 'inundation-3d', mode === 'predict' && inund?.data?.cells
      ? fc(inund.data.cells.map(c => cellPoly(c.lng, c.lat, c.dLng, c.dLat, { h: c.depthCm, c: DEPTH_COLOR[c.level] || '#2fb4ff' })))
      : EMPTY_FC)
  }, [ready, map, displayPts, mergedPts, depthOf, selPt?.id, mode, pred, inund])

  // 雷达短临热力图层更新（F04）
  useEffect(() => {
    if (!ready || !map || !rad.data?.frames?.length) return
    const frame = rad.data.frames[radIdx] || rad.data.frames[0]
    setData(map, 'radar-heat', fc((frame?.cells || []).map(c => pointFeature(c.lng, c.lat, { w: c.rate }))))
  }, [ready, map, rad.data, radIdx])

  // 台风路径与 7/10 级风圈更新（X41）
  useEffect(() => {
    if (!ready || !map || !typ.data?.track?.length) return
    const trk = typ.data.track
    const actual = trk.filter(x => !x.forecast)
    const fore = trk.filter(x => x.forecast)
    const lines = []
    if (actual.length > 1) lines.push(lineFeature(actual.map(x => [x.lng, x.lat]), { c: '#ff8a3d' }))
    if (fore.length > 0 && actual.length > 0) lines.push(lineFeature([[actual[actual.length - 1].lng, actual[actual.length - 1].lat], ...fore.map(x => [x.lng, x.lat])], { c: '#ffc53d' }))
    setData(map, 'typhoon-track', fc(lines))
    setData(map, 'typhoon-pts', fc(trk.map(p => pointFeature(p.lng, p.lat, {
      storm: typ.data.stormName, grade: p.grade, pres: p.pressureHpa, wind: p.windMs,
      c: p.forecast ? '#ffc53d' : '#ff4d4f', r: p.forecast ? 4 : 5.5,
    }))))
    const cur = typ.data.current
    const rings = []
    if (cur?.radius7Km > 0) rings.push(kmCircle(cur.lng, cur.lat, cur.radius7Km, { fc: '#ffc53d', lc: '#ffc53d' }))
    if (cur?.radius10Km > 0) rings.push(kmCircle(cur.lng, cur.lat, cur.radius10Km, { fc: '#ff4d4f', lc: '#ff4d4f' }))
    setData(map, 'typhoon-wind', fc(rings))
  }, [ready, map, typ.data])

  // 图层显隐
  useEffect(() => {
    if (!ready || !map) return
    setVisible(map, ['flood-pts', 'flood-col'], showL.flood)
    setVisible(map, 'inundation-3d', showL.grid)
    setVisible(map, 'radar-heat', showL.radar)
    setVisible(map, ['typhoon-track', 'typhoon-pts', 'typhoon-wind', 'typhoon-wind-fill', 'typhoon-wind-line'], showL.typhoon)
    setVisible(map, 'res', showL.deploy)
    setVisible(map, 'mh-over', showL.mh)
  }, [ready, map, showL])

  // GB/T 28592 着色降雨过程图
  const curTs = r && idx != null ? r.ts[idx] : null
  const rainO = useMemo(() => {
    const ser = rg.data?.series
    if (!ser?.length) return null
    return {
      animation: false,
      grid: { left: 32, right: 36, top: 34, bottom: 20 }, tooltip: { trigger: 'axis' },
      legend: { top: 0, right: 4, itemWidth: 10, itemHeight: 6, itemGap: 8, textStyle: { fontSize: 10, color: '#94b2d0' } },
      xAxis: { type: 'category', data: ser.map(x => tsLabel(x.ts)), axisLabel: { fontSize: 10, color: '#88a9ca', hideOverlap: true, alignMinLabel: 'left', alignMaxLabel: 'right', formatter: v => v.endsWith('00:00') ? v.slice(0, 5) : v.slice(-5) } },
      yAxis: [
        { type: 'value', name: 'mm/h', nameGap: 8, nameTextStyle: { fontSize: 10, color: '#7f9bb8' }, axisLabel: { fontSize: 10, color: '#88a9ca' }, splitNumber: 3 },
        { type: 'value', name: '24h累计', nameGap: 8, nameTextStyle: { fontSize: 10, color: '#7f9bb8' }, axisLabel: { fontSize: 10, color: '#88a9ca' }, splitNumber: 3, splitLine: { show: false } },
      ],
      series: [
        { name: '小时雨强', type: 'bar', barMaxWidth: 5, data: ser.map(x => ({ value: x.rain1h, itemStyle: { color: x.color24h || '#38bdf8' } })),
          markLine: mode === 'replay' && idx != null ? { silent: true, symbol: 'none', lineStyle: { color: '#fff' }, label: { show: false }, data: [{ xAxis: idx }] } : undefined },
        { name: '24h滑动累计', type: 'line', yAxisIndex: 1, showSymbol: false, smooth: true, lineStyle: { color: '#3ff2ff', width: 1.5 }, data: ser.map(x => x.cum24h) },
      ],
    }
  }, [rg.data, idx, mode])

  const onChartClick = useMemo(() => p => { if (p.dataIndex != null && r?.ts?.length) { setMode('replay'); setPlay(false); setIdx(Math.min(p.dataIndex, r.ts.length - 1)) } }, [r])
  const cntL = lv => displayPts.filter(p => isFreshIot(p) && depthLevel(depthOf[p.id] || 0) === lv).length
  const alerts = useMemo(() => displayPts.map(p => ({ ...p, d: depthOf[p.id] || 0 }))
    .filter(p => isFreshIot(p) && (p.d > FLOOD_DEPTH_CM.yellow || p.manhole?.warnAhead))
    .sort((a, b) => b.d - a.d), [displayPts, depthOf])
  const nonRealtimePoints = displayPts.filter(p => !isFreshIot(p))
  const manholeAhead = displayPts.filter(p => isFreshIot(p) && p.manhole?.warnAhead).length
  const curRain = mode === 'now' ? o?.rain.last1h : mode === 'replay' ? r?.rain[idx] : SCEN[scen][0] / SCEN[scen][1]
  const sugLevel = useMemo(() => {
    if (!o) return 0
    if (mode === 'predict') return pred?.data?.suggestLevel || 0
    const ds = displayPts.filter(isFreshIot).map(p => depthOf[p.id] || 0)
    let lv = 0
    o.plans.forEach(p => { if (((curRain || 0) >= p.rain || ds.filter(d => d > p.depth).length >= p.points) && (!lv || p.level < lv)) lv = p.level })
    return lv
  }, [o, mode, pred, depthOf, curRain, displayPts])

  const modeTxt = { now: '实时', replay: curTs ? '回放 ' + tsLabel(curTs) : '回放', predict: '网格推演' }[mode]
  const t29fluLaunchParams = lv => {
    const t29fluReason = mode === 'predict' && pred?.data?.ai?.conclusion
      ? pred.data.ai.conclusion
      : modeTxt + '：面雨量 ' + fmt(curRain, 1) + ' mm/h，实时积水>' + FLOOD_DEPTH_CM.red + 'cm ' + cntL('red') + ' 处'
    const t29fluScenarioMatches = mode === 'predict' && inund?.data?.scenario?.rainMm === SCEN[scen][0] && inund?.data?.scenario?.hours === SCEN[scen][1]
    return { from: '/drainage/flood', level: lv, reason: t29fluReason.slice(0, 255),
      ...(mode === 'predict' ? { rainMm: SCEN[scen][0], hours: SCEN[scen][1],
        gridRunId: t29fluScenarioMatches ? inund.data.gridResult?.runId : undefined } : {}) }
  }
  const createPreEmptyDraft = item => {
    setDraftBusy(true)
    dapi.dispatchCreate({
      reason: item.reason, fromAi: true,
      targets: [{ type: item.targetType, id: item.targetId, command: item.command }],
    }).then(ws => say(`已生成雨前预排空草稿 ${ws.map(w => w.code).join('、')}`))
      .catch(e => say('生成失败：' + e.message, true)).finally(() => setDraftBusy(false))
  }

  const rgSum = rg.data?.summary || {}
  const rainQuality = rg.data?.rain_quality
  const rainRate = Number.isFinite(rainQuality?.valid_rate) ? rainQuality.valid_rate.toFixed(1) + '%' : '--'
  const rainLive = rainQuality?.source === 'iot' && !rainQuality?.stale
  const rainSource = { iot: '物联网', seed: '种子回退', stale: '雨量站' }[rainQuality?.source] || '未知'
  const deploy = ops.data?.deploy
  const deployDemo = deploy?.source === 'demo'
  const deployLive = Boolean(deploy && !deployDemo)
  const openEvents = ops.data?.events?.openCount ?? 0
  const radFrame = rad.data?.frames?.[radIdx]
  const res = o?.resSum || {}
  const sourceCounts = displayPts.reduce((counts, p) => { counts[p.source] = (counts[p.source] || 0) + 1; return counts }, {})
  const stormRain = Number(storm.state?.rainMmH) || 0
  const stormGradeNow = stormGrade(stormRain)
  const simUnderpassCm = Math.round(Number(storm.hydraulics?.flood?.underpassDepthCm) || 0)
  const simBackwaterM = Number(storm.hydraulics?.flood?.riverBackwaterM) || 0
  const simPlume = Number(storm.hydraulics?.flood?.csoPlumeIntensity) || 0
  const planItems = o ? [...o.plans].reverse().map(p => ({
    id: p.level, p, lv: p.level, tag: <HudTag c={LV_TAG[p.level]}>{LEVEL_NAME[p.level]}</HudTag>,
    title: `${p.name} · 雨强≥${p.rain}mm/h 或 ≥${p.points}处>${p.depth}cm`, time: sugLevel === p.level ? '建议' : '',
  })) : null
  const launchItems = launches.data ? launches.data.slice(0, 4).map(x => {
    const [c, t] = LAUNCH_ST[x.status] || ['gray', x.status]
    return { id: x.batch, x, lv: x.status === 'confirmed' ? 1 : x.status === 'draft' ? 2 : 4, tag: <HudTag c={c}>{t}</HudTag>, title: `${LEVEL_NAME[x.level]} · ${x.batch} · ${x.issuer}` }
  }) : null

  const jointById = useMemo(() => new Map((joint.data?.points || []).map(x => [x.id, x])), [joint.data])
  const deploysByPoint = useMemo(() => {
    const byId = new Map()
    const byName = new Map()
    ;(ops.data?.deploy?.items || []).forEach(item => {
      if (item.waterlogPointId) {
        const arr = byId.get(item.waterlogPointId) || []
        arr.push(item)
        byId.set(item.waterlogPointId, arr)
      }
      if (item.targetPointName) {
        const arr = byName.get(item.targetPointName) || []
        arr.push(item)
        byName.set(item.targetPointName, arr)
      }
    })
    return { byId, byName }
  }, [ops.data])
  const eventsByPoint = useMemo(() => {
    const byId = new Map()
    const byName = new Map()
    ;(ops.data?.events?.items || []).forEach(ev => {
      if (ev.waterlogPointId) {
        const prev = byId.get(ev.waterlogPointId)
        if (!prev || (prev.status !== 'drained' && ev.status === 'drained')) byId.set(ev.waterlogPointId, ev)
      }
      if (ev.pointName) {
        const prev = byName.get(ev.pointName)
        if (!prev || (prev.status !== 'drained' && ev.status === 'drained')) byName.set(ev.pointName, ev)
      }
    })
    return { byId, byName }
  }, [ops.data])

  const getDeploysFor = p => deploysByPoint.byId.get(p?.id) || deploysByPoint.byName.get(p?.name) || []
  const getEventFor = p => eventsByPoint.byId.get(p?.id) || eventsByPoint.byName.get(p?.name) || null
  const isPointDepthOver = p => isFreshIot(p) && ((depthOf[p.id] ?? p.depthCm ?? 0) > FLOOD_DEPTH_CM.yellow || Boolean(p.manhole?.warnAhead))
  const isPointBackwater = p => isBackwaterRiskPoint(jointById.get(p.id))

  const riskCounts = useMemo(() => ({
    all: displayPts.length,
    depthOver: displayPts.filter(isPointDepthOver).length,
    backwater: displayPts.filter(isPointBackwater).length,
  }), [displayPts, depthOf, jointById])

  const filteredRealtimeList = useMemo(() => {
    if (riskFilter === 'depthOver') return alerts
    if (riskFilter === 'backwater') {
      return displayPts
        .map(p => ({ ...p, d: depthOf[p.id] || 0 }))
        .filter(p => isFreshIot(p) && isPointBackwater(p))
        .sort((a, b) => b.d - a.d)
    }
    return alerts
  }, [riskFilter, alerts, displayPts, depthOf, jointById])

  const filteredNonRealtime = useMemo(() => {
    if (riskFilter === 'depthOver') return []
    if (riskFilter === 'backwater') return nonRealtimePoints.filter(isPointBackwater)
    return nonRealtimePoints
  }, [riskFilter, nonRealtimePoints, jointById])

  const exportFloodCsv = () => {
    if (!displayPts.length) return
    const exportPts = riskFilter === 'depthOver'
      ? displayPts.filter(isPointDepthOver)
      : riskFilter === 'backwater'
        ? displayPts.filter(isPointBackwater)
        : displayPts
    if (!exportPts.length) {
      say('当前筛选条件下暂无可导出的积水点记录', true)
      return
    }
    const filterLabel = RISK_FILTERS.find(x => x.k === riskFilter)?.t || '全部'
    const nowStr = new Date().toLocaleString('zh-CN', { hour12: false })
    const rainNote = rainLive ? `实时在线（有效率 ${rainRate}）` : `${rainSource}${rainQuality?.stale ? '·陈旧数据' : ''}（有效率 ${rainRate}）`
    const demoNote = deployDemo
      ? '含演示热备数据（布防签到/积水事件 source=demo，及非实时演示/陈旧积水点不计真实预警）'
      : '现场实测/签到口径（非实时点位标注实际来源且不计预警）'
    const banner = `导出时间：${nowStr}；模式：${modeTxt}；筛选：${filterLabel}；降雨：${rainNote}；是否演示热备：${demoNote}；缺测或非实时有效观测输出 --`
    const headers = [
      '点位名称',
      '所属厂站/片区',
      '实时积水深度(cm)',
      '预警阈值',
      '退水历时',
      '外河顶托状态',
      '责任抢险单元',
      '数据口径（是否演示热备）',
    ]
    const rows = exportPts.map(p => {
      const live = mode === 'now' && isFreshIot(p)
      const rawDepth = depthOf[p.id] ?? p.depthCm
      const hasNumDepth = rawDepth != null && rawDepth !== '' && Number.isFinite(Number(rawDepth))
      const liveDepthCell = live && hasNumDepth ? Number(rawDepth).toFixed(1) : '--'
      const thresholdParts = [`积水 黄>${FLOOD_DEPTH_CM.yellow}cm/红>${FLOOD_DEPTH_CM.red}cm`]
      if (p.manhole?.limitM > 0) thresholdParts.push(`井液位限${fmt(p.manhole.limitM, 2)}m`)
      if (p.stopDrainLevelM > 0) thresholdParts.push(`停排水位${fmt(p.stopDrainLevelM, 2)}m`)
      const ev = getEventFor(p)
      const drainCell = ev && ev.durationMin != null && Number.isFinite(Number(ev.durationMin)) && Number(ev.durationMin) > 0
        ? `${ev.durationMin} min（${ev.status === 'drained' ? '已排干' : '处置中'}${ev.source === 'demo' ? '·演示热备' : ''}）`
        : '--'
      const jp = jointById.get(p.id)
      const backwaterCell = backwaterLabel(jp)
      const deps = getDeploysFor(p)
      const unitCell = deps.length
        ? deps.map(d => `${d.resourceName || '--'}（${d.status || '待命'}${d.source === 'demo' ? '·演示热备' : ''}）`).join('；')
        : (ev?.teamName ? `${ev.teamName}${ev.source === 'demo' ? '（演示热备）' : ''}` : '--')
      const pointCaliber = mode !== 'now'
        ? `${modeTxt}（演示参考，非实时实测${hasNumDepth ? `，参考 ${Number(rawDepth).toFixed(1)}cm` : ''}，不计预警）`
        : live
          ? `实时IoT（${p.freshnessMinutes ?? 0}分钟内有效，计入预警）`
          : p.source === 'stale'
            ? '陈旧数据（超过30分钟，不计真实预警）'
            : `演示热备数据（source=seed，非实时实测${hasNumDepth ? `，参考 ${Number(rawDepth).toFixed(1)}cm` : ''}，不计真实预警）`
      const deployCaliber = deps.some(d => d.source === 'demo') || deployDemo
        ? '布防:演示热备(source=demo)'
        : deployLive
          ? '布防:现场签到'
          : '布防:待载入'
      return [
        p.name || p.code || '--',
        p.plant || '--',
        liveDepthCell,
        thresholdParts.join('；'),
        drainCell,
        backwaterCell,
        unitCell,
        `${pointCaliber}；${deployCaliber}`,
      ]
    })
    const stamp = new Date().toISOString().slice(0, 10)
    downloadFloodCsv(`防汛积水与顶托风险台账_${filterLabel}_${stamp}.csv`, [
      ['# 口径说明（含演示热备标识）', banner],
      headers,
      ...rows,
    ])
    say(`已导出 ${exportPts.length} 条防汛风险台账 CSV（${filterLabel}）`)
  }

  return <div className='drh-c drh-flood-layout'>
    {toast}
    <VideoPreviewModal video={videoModal} onClose={() => setVideoModal(null)} />
    <HudKpis>
      <HudKpi k='24h 降雨等级' icon='cloudRain' v={rgSum.grade24h || '--'} color={rgSum.color24h} sub={`1h ${fmt(rgSum.rain1h, 1)}mm · 12h ${fmt(rgSum.cum12h, 1)}mm(${rgSum.grade12h || '--'})`} />
      <HudKpi k='24h / 72h 累计雨量' icon='drop' kind='dual' sv={[{ k: '24h累计', v: rgSum.cum24h, unit: 'mm' }, { k: '72h累计', v: rgSum.cum72h, unit: 'mm' }]} />
      <HudKpi k='易涝点实时预警' icon='alert' v={o ? cntL('red') : null} n={0} unit='红' color={cntL('red') ? 'var(--hud-danger)' : 'var(--hud-t1)'} glow={cntL('red') ? 'danger' : undefined} sub={`黄 ${cntL('yellow')} · 窨井超前 ${manholeAhead} 处`} />
      <HudKpi k='布防签到 / 积水事件' icon='box' v={deployDemo ? (deploy?.total ?? '--') : deployLive ? deploy.checkRatePct : '--'} n={1} unit={deployDemo ? '组待命' : deployLive ? '%' : ''} color={deployDemo ? '#c4b5fd' : 'var(--hud-t1)'} sub={deployDemo ? `演示数据 · 常态热备 · ${openEvents}起演示事件待闭环` : deployLive ? `现场签到 · 到岗 ${deploy.checkedIn ?? '--'}/${deploy.total ?? '--'} · 未闭环 ${openEvents}起` : '布防数据待载入'} />
      <HudKpi k='建议响应预案' icon='shield' v={o ? (sugLevel ? LEVEL_NAME[sugLevel] : '未达条件') : null} color={sugLevel ? LEVEL_COLOR[sugLevel] : 'var(--hud-ok)'} glow={sugLevel && sugLevel <= 2 ? 'danger' : undefined} sub={typ.data ? `${typ.data.stormName?.slice(0, 9)} 距${fmt(typ.data.distKm, 0)}km` : modeTxt} />
    </HudKpis>

    <div className='drh-grid' style={{ gridTemplateColumns: 'minmax(300px, 380px) minmax(420px, 1fr) minmax(320px, 400px)' }}>
      <div className='drh-col'>
        <HudPanel title='降雨过程' icon='cloudRain' ext={
          <span className='fl-panel-ext'>
            <HudTag c={rainLive ? 'green' : 'amber'} title='雨量数据有效率与来源'>
              {rainLive ? '实时在线' : rainQuality?.stale ? '陈旧数据' : rainSource} · 有效率 {rainRate}
            </HudTag>
            <CaliberPopover label='口径' title={`降雨等级与质量口径（${rg.data?.standard || 'GB/T 28592-2012'}）`} width={290} align='left'>
              <div className='fl-caliber-block'>
                <b>雨量数据质量</b>
                <p>{rainLive ? '实时在线' : `${rainSource}${rainQuality?.stale ? '，当前数据已陈旧，仅作过程参考' : ''}`} · 有效率 {rainRate}</p>
              </div>
              {!!rg.data?.palette?.length && <div className='fl-caliber-block'>
                <b>降雨强度色标</b>
                <div className='fl-palette-grid'>
                  {rg.data.palette.map(p => <span key={p.name} className='drh-lg' style={{ fontSize: 11 }}><i className='dot' style={{ background: p.color }} />{p.name}</span>)}
                </div>
              </div>}
            </CaliberPopover>
          </span>
        } flex={0.9}>
          {rainO ? <HudChart option={rainO} onClick={onChartClick} /> : <div className='hud-skel' style={{ flex: 1 }} />}
          {!!rg.data?.palette?.length && <div className='fl-palette-strip'>
            {rg.data.palette.map(p => <span key={p.name} className='drh-lg' style={{ fontSize: 10, marginRight: 0 }}><i className='dot' style={{ background: p.color }} />{p.name}</span>)}
          </div>}
        </HudPanel>
        <HudPanel title='雷达短临预报' icon='target' ext={
          <span className='fl-panel-ext'>
            {radFrame && <HudTag c='cyan'>{radFrame.label} · 峰值 {fmt(radFrame.maxRate, 1)}mm/h</HudTag>}
            {rad.data?.note && <CaliberPopover label='口径' title='雷达短临预报口径说明' width={320} align='left'>
              <div className='fl-caliber-block'><p>{rad.data.note}</p></div>
            </CaliberPopover>}
          </span>
        } style={{ flex: 'none' }}>
          <div className='dr2-tabs' style={{ marginBottom: typ.data ? 4 : 0 }}>
            {(rad.data?.frames || []).map((fr, fi) => <span key={fr.leadMin} className={'dr2-tab' + (radIdx === fi ? ' on' : '')} onClick={() => setRadIdx(fi)}>{fr.label}</span>)}
          </div>
          {typ.data && <div className='fl-typhoon-tip'>台风影响：{typ.data.impact}</div>}
        </HudPanel>
        <HudPanel title='外江顶托联排' icon='drop' ext={<span>{joint.data?.summary?.simultaneous ?? 0} 处同时超阈</span>} flex={1.3}>
          <JointPanel
            data={joint.data}
            loading={joint.loading}
            error={joint.error}
            activeId={selPt?.id}
            filter={riskFilter}
            onFilterChange={setRiskFilter}
            onFocus={p => {
              const hit = mergedPts.find(x => x.id === p.id)
              if (hit) setSelPt(hit)
              if (map && p.lng && p.lat) m.flyTo([p.lng, p.lat], 14)
            }}
          />
        </HudPanel>
        <HudPanel title='内涝网格推演' icon='layers' ext={<span>情景模拟</span>} flex={0.75}>
          <div className='drh-bar fl-scenario-control' style={{ marginBottom: mode === 'predict' ? 8 : 6 }}>
            <HudSeg items={SCEN.map(([a, b], i) => ({ k: i, t: `${a}mm/${b}h` }))} value={mode === 'predict' ? scen : -1} onChange={k => { setMode('predict'); setPlay(false); runPred(k) }} />
          </div>
          {mode !== 'predict' && <CompactEmpty title='请选择降雨情景' hint='点击上方情景切换 3D 淹没网格与风险片区' />}
          {mode === 'predict' && inund?.data && <div className='drh-scroll' style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            <HudKv cols={3} items={[
              { k: '淹没面积', v: inund.data.summary?.areaKm2, unit: 'km²', n: 2, color: 'var(--hud-orange)' },
              { k: '最大水深', v: inund.data.summary?.maxDepthCm, unit: 'cm', n: 1, color: 'var(--hud-danger)' },
              { k: '最早峰现', v: inund.data.summary?.peakMin, unit: 'min', n: 0 },
            ]} />
            {pred?.data?.ai && <HudAiCard {...aiProps(pred.data.ai)} style={{ flex: 'none' }} />}
            <HudRankBar items={(inund.data.zones || []).map(z => ({ id: z.zoneId, name: `${z.zoneName}(${fmt(z.areaKm2, 2)}km²)`, v: z.maxDepth, c: z.level === '高' ? 'danger' : z.level === '中' ? 'warn' : 'ok' }))} unit='cm' n={1} limit={5} />
          </div>}
        </HudPanel>
      </div>

      <HudPanel title='城市内涝积水与联排态势一张图' icon='map' noPad flex={1}
        ext={<span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>{modeTxt} · 实时预警 红 <b className='num t-danger'>{cntL('red')}</b> · 黄 <b className='num' style={{ color: 'var(--hud-warn)' }}>{cntL('yellow')}</b> · 一点一策完成 {fmt(wl.data?.summary?.policyDoneRate, 0)}%<P5BPanel domain="drainage" topic="flood" title="历史场次 · 内涝复盘" compact /></span>}>
        <div className='drh-mapwrap' style={{ display: 'flex', flexDirection: 'column' }}>
          <div className='fl-map-bar'>
            <div className='fl-map-bar-left'>
              <HudSeg items={[{ k: 'map', t: '防汛态势图' }, { k: '3d', t: '下凹立交 3D 实景' }]} value={stageMode} onChange={setStageMode} />
              {stageMode === '3d' && <button type='button' className='hud-btn sm' onClick={() => setStageMode('map')}>返回防汛态势图</button>}
            </div>
            <div className='fl-map-bar-right'>
              {stormRain <= 0 && <>
                <HudTag c='gray'>晴天推演待命</HudTag>
                <CaliberPopover label='推演口径' title='本地暴雨推演说明（非实测）' tone='muted' width={340}>
                  <div className='fl-caliber-block'>
                    <b>当前参考态（晴天基准 · 0 mm/h）</b>
                    <p>立交积水参考 {simUnderpassCm} cm · 排口顶托 {simBackwaterM.toFixed(2)} m · 溢流强度 {Math.round(simPlume * 100)}%</p>
                  </div>
                  <div className='fl-caliber-block'>
                    <b>口径隔离</b>
                    <p>与下凹立交 3D、排口顶托读取同一本地推演状态，不计入实时物联红黄预警。</p>
                  </div>
                </CaliberPopover>
              </>}
              <button
                type='button'
                className='hud-btn ghost sm'
                disabled={!displayPts.length}
                onClick={exportFloodCsv}
                title='导出积水点与外江顶托风险台账（UTF-8 BOM CSV，缺测输出 --，标注是否演示热备）'
              >
                <Icon n='file' s={12} />导出台账 CSV
              </button>
              <button
                type='button'
                className='hud-btn ai sm'
                onClick={() => navigate(deepLink('/biz/safety/flood-launch', t29fluLaunchParams(sugLevel || 4), '/drainage/flood'))}
                title='直达防汛应急启动与会签台账（/biz/safety/flood-launch）'
              >
                <Icon n='shield' s={12} />应急启动会签
              </button>
              <button
                type='button'
                className='hud-btn sm'
                onClick={() => navigate(deepLink('/biz/work', { from: '/drainage/flood' }, '/drainage/flood'))}
                title='直达防汛应急调度工作台（/biz/work）'
              >
                <Icon n='dispatch' s={12} />调度工作台
              </button>
            </div>
          </div>
          {stormRain > 0 && <div role='status' aria-label='本地暴雨推演（非实测）' className='fl-storm-banner'>
            <b>暴雨应急推演（非实测）</b>
            <span>{stormGradeNow.level}/6 档 · {stormGradeNow.name} · {Math.round(stormRain)} mm/h · 历时 {(Number(storm.state?.durationH) || 0).toFixed(1)}/6.0 h</span>
            <span>立交参考 {simUnderpassCm} cm</span>
            <span>排口顶托 {simBackwaterM.toFixed(2)} m · 溢流 {Math.round(simPlume * 100)}%</span>
            <CaliberPopover label='口径' title='暴雨推演状态说明' tone='warn' width={320}>
              <div className='fl-caliber-block'>
                <p>与下凹立交 3D、排口顶托读取同一本地推演状态，不计入实时物联红黄预警。</p>
              </div>
            </CaliberPopover>
          </div>}
          {stageMode === 'map' ? <div style={{ flex: 1, minHeight: 0, position: 'relative' }}><Map3D m={m} right={12} bottom={-40}>
            <div ref={dockRef} className='fl-map-dock'>
              <HudSeg items={[{ k: 'now', t: '实时' }, { k: 'replay', t: '回放' }, { k: 'predict', t: '网格推演' }]} value={mode} onChange={v => { setMode(v); setPlay(false) }} />
              <button
                type='button'
                className={`fl-dock-btn${mapOverlay === 'layers' ? ' is-open' : ''}`}
                onClick={() => setMapOverlay(v => (v === 'layers' ? null : 'layers'))}
                aria-expanded={mapOverlay === 'layers'}
              >
                图层 ▾
              </button>
              <button
                type='button'
                className={`fl-dock-btn${mapOverlay === 'legend' ? ' is-open' : ''}`}
                onClick={() => setMapOverlay(v => (v === 'legend' ? null : 'legend'))}
                aria-expanded={mapOverlay === 'legend'}
              >
                图例 ▾
              </button>

              {mapOverlay === 'layers' && <div className='fl-map-popover' role='dialog' aria-label='地图图层与点位统计'>
                <div className='fl-map-pop-head'>
                  <span>图层显隐与监测点统计</span>
                  <button type='button' className='sw-caliber-x' onClick={() => setMapOverlay(null)} aria-label='关闭图层面板'>×</button>
                </div>
                <div className='fl-map-pop-grid'>
                  {[['flood', '易涝3D柱'], ['grid', '淹没网格'], ['radar', '雷达回波'], ['typhoon', '台风路径'], ['deploy', '应急布防'], ['mh', '超限窨井']].map(([k, lbl]) =>
                    <label key={k} className='drh-chk'><input type='checkbox' checked={showL[k]} onChange={e => setShowL(x => ({ ...x, [k]: e.target.checked }))} />{lbl}</label>)}
                </div>
                <div className='fl-map-pop-tags'>
                  {Object.entries(SOURCE_META).map(([source, meta]) => <HudTag key={source} c={meta.hud}>{meta.label} {sourceCounts[source] || 0}点</HudTag>)}
                </div>
              </div>}

              {mapOverlay === 'legend' && <div className='fl-map-popover' role='dialog' aria-label='防汛态势图例'>
                <div className='fl-map-pop-head'>
                  <span>防汛监测与预警图例</span>
                  <button type='button' className='sw-caliber-x' onClick={() => setMapOverlay(null)} aria-label='关闭图例面板'>×</button>
                </div>
                <div className='fl-map-pop-legend'>
                  {['red', 'yellow', 'blue', 'none'].map(k => <span key={k} className='drh-lg'><i className='dot' style={{ background: DEPTH_COLOR[k] }} />{{ red: '实时积水 >27cm', yellow: '实时积水 15–27cm', blue: '实时积水 0.5–15cm', none: '实时正常' }[k]}</span>)}
                  <span className='drh-lg'><i className='dot' style={{ background: SOURCE_META.seed.color }} />演示点位</span>
                  <span className='drh-lg'><i className='dot' style={{ background: SOURCE_META.stale.color }} />陈旧点位</span>
                  <span className='drh-lg'><i className='dot' style={{ background: '#ffc53d', border: '1.5px solid #ff4d4f' }} />超限窨井</span>
                  <span className='drh-lg'><i className='dot' style={{ background: RES_COLOR }} />演示布防</span>
                </div>
                <div className='fl-map-pop-note'>实时物联有效观测≤30分钟；演示/陈旧数据不计实时预警。</div>
              </div>}
            </div>
            {mode === 'replay' && r && <div className='drh-ovl bc drh-float' style={{ background: 'rgba(11,26,49,.55)' }}><div className='row' style={{ flexWrap: 'nowrap' }}>
              <button className='hud-btn sm' onClick={() => setPlay(p => !p)}><Icon n={play ? 'pause' : 'play'} s={13} />{play ? '暂停' : '播放'}</button>
              <input className='drh-range' type='range' min={0} max={r.ts.length - 1} value={idx ?? 0} onChange={e => { setPlay(false); setIdx(+e.target.value) }} />
              <span className='num t-cyan' style={{ minWidth: 86 }}>{curTs && tsLabel(curTs)}</span>
              <span className='t-muted' style={{ whiteSpace: 'nowrap' }}>雨强 <b className='num t-cyan'>{fmt(r.rain[idx], 1)}</b> mm/h</span>
            </div></div>}
          </Map3D></div> : <div style={{ flex: 1, minHeight: 0, position: 'relative' }}>
            <Suspense fallback={<div className='hud-empty'>下凹立交 3D 实景加载中…</div>}>
              <UnderpassFlood3D point={stagePoint} depthCm={isFreshIot(stagePoint) ? depthOf[stagePoint.id] || 0 : 0} rainMmH={stormRain} manhole={isFreshIot(stagePoint) ? stagePoint?.manhole : null} onClose={() => setStageMode('map')} />
            </Suspense>
            {stagePoint && !isFreshIot(stagePoint) && <div className='drh-ovl tl' style={{ top: 'auto', bottom: 16, left: 12, maxWidth: '46%' }}><HudTag c={pointSourceMeta(stagePoint).hud}>{pointSourceMeta(stagePoint).label}；此视图不按实时预警显示水深</HudTag></div>}
          </div>}
        </div>
      </HudPanel>

      <div className='drh-col'>
        <HudPanel title={rtTopTab === 'plan' ? '预案建议与待办' : '雨前预排空联动'} icon='shield'
          ext={<span className='fl-panel-ext'>
            {rtTopTab === 'preEmpty' && ops.data?.preEmpty?.note && <CaliberPopover label='口径' title='雨前预排空联动口径' width={320}>
              <div className='fl-caliber-block'><p>{ops.data.preEmpty.note}</p></div>
            </CaliberPopover>}
            <HudSeg items={[{ k: 'plan', t: '预案' }, { k: 'preEmpty', t: `预排空(${ops.data?.preEmpty?.items?.length || 0})` }]} value={rtTopTab} onChange={setRtTopTab} />
          </span>} flex={1.05}>
          {rtTopTab === 'plan' ? <div className='drh-scroll'>
            <HudAlertList items={planItems} act={a => <HudDeepLink to='/biz/safety/flood-launch' params={t29fluLaunchParams(a.p.level)} inline>生成待办</HudDeepLink>} />
            <div className='drh-hint' style={{ margin: '6px 0 4px' }}>启动记录（含演示演练场次）：</div>
            <HudAlertList items={launchItems} empty='暂无启动记录' />
            <HudDeepLink to='/biz/safety/flood-launch' params={{ from: '/drainage/flood' }}>启动单办理 · 去业务系统</HudDeepLink>
          </div> : <div className='drh-scroll'>
            <HudAlertList items={(ops.data?.preEmpty?.items || []).map(x => ({
              id: `${x.targetType}-${x.targetId}`, x, lv: 2,
              tag: <HudTag c='cyan'>{x.targetType === 'storage' ? '调蓄' : '泵站'}</HudTag>,
              title: `${x.name} · 现${x.currentLevelM}m → 目标${x.targetLevelM}m · 腾容 ${fmt(x.releaseM3, 0)}m³`,
            }))} act={a => <button className='hud-btn sm' disabled={draftBusy} onClick={() => createPreEmptyDraft(a.x)}>调度草稿</button>} empty='暂无建议预排站池' />
          </div>}
        </HudPanel>
        <HudPanel title={rtMidTab === 'deploy' ? '应急布防签到' : '防汛物资统计'} icon='box'
          ext={<HudSeg items={[{ k: 'deploy', t: '布防签到' }, { k: 'res', t: '物资' }]} value={rtMidTab} onChange={setRtMidTab} />} flex={0.9}>
          {rtMidTab === 'deploy' ? <FloodDeployPanel deploy={ops.data?.deploy} onFocusPoint={(lng, lat) => map && lng && lat && m.flyTo([lng, lat], 14)} />
            : <HudKv cols={4} items={[
              { k: '移动泵车', v: res['移动泵车'] || 0, unit: '台', n: 0 },
              { k: '抢险队伍', v: res['抢险队伍'] || 0, unit: '支', n: 0 },
              { k: '抢险人员', v: res['抢险人员'] || 0, unit: '人', n: 0 },
              { k: '发电车', v: res['发电车'] || 0, unit: '台', n: 0 },
              { k: '防汛沙袋', v: (res['防汛物资'] || 0) / 1000, unit: '千袋', n: 1 },
              ...(o?.rainPumps || []).map(x => ({ k: `雨水泵站·${PUMP_ST[x.k] || x.k}`, v: x.n, unit: `座`, n: 0 })),
            ]} />}
        </HudPanel>
        <HudPanel title={rtBotTab === 'warn' ? '易涝点分级预警' : '积水事件闭环'} icon='alert'
          ext={<HudSeg items={[{ k: 'warn', t: '易涝预警' }, { k: 'events', t: '事件闭环' }]} value={rtBotTab} onChange={setRtBotTab} />} flex={1.25}>
          {rtBotTab === 'warn' ? <>
            <WaterlogManholePanel
              selPt={selectedPoint}
              mhSeries={mhSeries.data}
              depthOf={depthOf}
              mode={mode}
              observedAt={mode === 'replay' ? curTs : null}
              jointPoint={selectedPoint ? jointById.get(selectedPoint.id) : null}
              deployItems={selectedPoint ? getDeploysFor(selectedPoint) : []}
              onOpenVideo={setVideoModal}
              onClose={() => setSelPt(null)}
            />
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flexWrap: 'wrap', marginBottom: 6, flex: 'none' }}>
              <div className='dr2-tabs' role='group' aria-label='易涝点风险状态快捷过滤' style={{ marginBottom: 0 }}>
                {RISK_FILTERS.map(item => (
                  <button
                    key={item.k}
                    type='button'
                    className={'dr2-tab num' + (riskFilter === item.k ? ' on' : '')}
                    style={{ fontVariantNumeric: 'tabular-nums' }}
                    aria-pressed={riskFilter === item.k}
                    onClick={() => setRiskFilter(item.k)}
                  >
                    {item.t} ({riskCounts[item.k] ?? 0})
                  </button>
                ))}
              </div>
              <button
                type='button'
                className='hud-btn ghost sm'
                disabled={!displayPts.length}
                onClick={exportFloodCsv}
                title='按当前筛选口径导出积水点/防汛风险台账 CSV（UTF-8 BOM，缺测输出 --）'
              >
                <Icon n='file' s={12} />CSV
              </button>
            </div>
            <div className='drh-scroll num' style={{ fontVariantNumeric: 'tabular-nums' }}>
              <HudAlertList items={filteredRealtimeList.map(p => {
                const jp = jointById.get(p.id)
                const bwTag = jp && (jp.backed || jp.startStatus === 'already') ? ' · 已顶托' : jp?.startStatus === 'forecast' ? ' · 预顶托' : ''
                const tagColor = p.d > FLOOD_DEPTH_CM.red ? 'red' : p.d > FLOOD_DEPTH_CM.yellow ? 'yellow' : p.manhole?.warnAhead ? 'orange' : 'cyan'
                const tagText = p.d > FLOOD_DEPTH_CM.red ? '红色' : p.d > FLOOD_DEPTH_CM.yellow ? '黄色' : p.manhole?.warnAhead ? '井超前' : '顶托关注'
                return {
                  id: p.id, p, lv: p.d > FLOOD_DEPTH_CM.red ? 1 : p.d > FLOOD_DEPTH_CM.yellow || p.manhole?.warnAhead ? 2 : 3,
                  tag: <HudTag c={tagColor}>{tagText}</HudTag>,
                  title: `${p.name} · 泵 ${p.pumpName || '--'} · 停排 ${fmt(p.stopDrainLevelM, 2)}m${bwTag}`,
                  time: `${fmt(p.d, 1)} cm`,
                }
              })} onItem={a => { setSelPt(a.p); map && m.flyTo([a.p.lng, a.p.lat], 14) }} empty={riskFilter === 'backwater' ? '暂无实时顶托风险易涝点' : '暂无积水超 15cm 或窨井预警易涝点'} />
              {riskFilter === 'depthOver' && nonRealtimePoints.length > 0 && <div className='drh-hint' style={{ marginTop: 4 }}>已过滤 {nonRealtimePoints.length} 处演示 / 陈旧点位（不计真实预警）</div>}
              {filteredNonRealtime.length > 0 && <><div className='drh-hint'>演示 / 陈旧数据（不计实时预警）</div>
                <HudAlertList items={filteredNonRealtime.map(p => {
                  const jp = jointById.get(p.id)
                  const bwText = jp && (jp.backed || jp.startStatus === 'already') ? ' · 已顶托' : jp?.startStatus === 'forecast' ? ' · 预顶托' : ''
                  return {
                    id: p.id, p, lv: 4, tag: <HudTag c={pointSourceMeta(p).hud}>{pointSourceMeta(p).label}</HudTag>,
                    title: `${p.name} · ${fmt(depthOf[p.id], 1)}cm${bwText}`,
                    time: mode === 'now' && p.observedAt ? tsLabel(p.observedAt) : modeTxt,
                  }
                })} onItem={a => { setSelPt(a.p); map && m.flyTo([a.p.lng, a.p.lat], 14) }} />
              </>}
            </div>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, flexWrap: 'wrap', marginTop: 4, flex: 'none' }}>
              <HudDeepLink to='/biz/work/alarms'>预警处置 · 去业务系统办理</HudDeepLink>
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                <button
                  type='button'
                  className='hud-btn ghost sm'
                  onClick={() => navigate(deepLink('/biz/safety/flood-launch', t29fluLaunchParams(sugLevel || 4), '/drainage/flood'))}
                  title='直达防汛应急启动与会签台账'
                >
                  应急启动单
                </button>
                <button
                  type='button'
                  className='hud-btn ghost sm'
                  onClick={() => navigate(deepLink('/biz/work', { from: '/drainage/flood' }, '/drainage/flood'))}
                  title='直达业务系统工作台'
                >
                  工作台
                </button>
              </span>
            </div>
          </> : <FloodEventsPanel events={ops.data?.events} pts={mergedPts} onFocusPoint={(lng, lat, p) => { setSelPt(p); setRtBotTab('warn'); map && m.flyTo([lng, lat], 14) }} />}
        </HudPanel>
      </div>
    </div>
  </div>
}
