import P5BPanel from './P5BPanel'
// 防汛排涝（T23 C 范式 + T24 Map3D + T25 第 2b 批 F01-F07、X36、X41）：
// 标准降雨等级(GB/T 28592) + 易涝点分级与视频 + 窨井液位关联 + 预计算内涝网格推演 + 雷达短临格点 + 雨前预排空 + 布防签到 + 积水事件闭环 + 台风路径
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudKv, HudSeg, HudTag, HudAlertList, HudRankBar, HudAiCard, HudChart, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { dapi } from './api'
import { grad, aiProps, useToast, tsLabel, DEPTH_COLOR, LEVEL_NAME, LEVEL_COLOR, CaliberNote, VideoPreviewModal } from './common'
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

export default function Flood() {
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
  const [toast, say] = useToast()
  const storm = useStormSim()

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
        tip: f => { const x = f.properties; return `${escapeHtml(x.name)}<br/>演示来源 · source=demo<br/>${escapeHtml(x.kind)} · ${escapeHtml(x.status)}` },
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

  // GB/T 28592 着色降雨过程图（F01）
  const curTs = r && idx != null ? r.ts[idx] : null
  const rainO = useMemo(() => {
    const ser = rg.data?.series
    if (!ser?.length) return null
    return {
      grid: { left: 36, right: 40, top: 32, bottom: 22 }, tooltip: { trigger: 'axis' },
      legend: { top: 0, left: 'center', itemWidth: 10, itemHeight: 7, textStyle: { fontSize: 10 } },
      xAxis: { type: 'category', data: ser.map(x => tsLabel(x.ts)), axisLabel: { fontSize: 10, interval: 23, formatter: v => v.slice(0, 5) } },
      yAxis: [{ type: 'value', name: 'mm/h' }, { type: 'value', name: '24h累计', splitLine: { show: false } }],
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
  const rainSource = { iot: '物联网', seed: '种子回退', stale: '陈旧' }[rainQuality?.source] || '未知'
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

  return <div className='drh-c drh-flood-layout'>
    {toast}
    <VideoPreviewModal video={videoModal} onClose={() => setVideoModal(null)} />
    <HudKpis>
      <HudKpi k='降雨等级(GB/T 28592)' icon='cloudRain' v={rgSum.grade24h || '--'} color={rgSum.color24h} sub={`1h ${fmt(rgSum.rain1h, 1)}mm · 12h ${fmt(rgSum.cum12h, 1)}mm(${rgSum.grade12h || '--'})`} />
      <HudKpi k='24h / 72h 累计雨量' icon='drop' kind='dual' sv={[{ k: '24h累计', v: rgSum.cum24h, unit: 'mm' }, { k: '72h累计', v: rgSum.cum72h, unit: 'mm' }]} />
      <HudKpi k='易涝点实时预警' icon='alert' v={o ? cntL('red') : null} n={0} unit='红' color={cntL('red') ? 'var(--hud-danger)' : 'var(--hud-t1)'} glow={cntL('red') ? 'danger' : undefined} sub={`黄 ${cntL('yellow')} · 窨井超前 ${manholeAhead} 处`} />
      <HudKpi k='布防签到 / 积水事件' icon='box' v={ops.data?.deploy?.source === 'demo' ? '--' : ops.data?.deploy?.checkRatePct} n={1} unit={ops.data?.deploy?.source === 'demo' ? '' : '%'} color='var(--hud-t1)' sub={`演示数据 · 到岗 ${ops.data?.deploy?.checkedIn ?? '--'}/${ops.data?.deploy?.total ?? '--'} · 未闭环 ${ops.data?.events?.openCount ?? 0}起`} />
      <HudKpi k='建议响应预案' icon='shield' v={o ? (sugLevel ? LEVEL_NAME[sugLevel] : '未达条件') : null} color={sugLevel ? LEVEL_COLOR[sugLevel] : 'var(--hud-ok)'} glow={sugLevel && sugLevel <= 2 ? 'danger' : undefined} sub={typ.data ? `${typ.data.stormName?.slice(0, 9)} 距${fmt(typ.data.distKm, 0)}km` : modeTxt} />
    </HudKpis>

    <div className='drh-grid' style={{ gridTemplateColumns: 'minmax(300px, 380px) minmax(420px, 1fr) minmax(320px, 400px)' }}>
      <div className='drh-col'>
        <HudPanel title='降雨过程（GB/T 28592 着色）' icon='cloudRain' ext={<span>{rg.data?.standard || 'GB/T 28592-2012'}</span>} flex={0.75}>
          {rainO ? <HudChart option={rainO} onClick={onChartClick} /> : <div className='hud-skel' style={{ flex: 1 }} />}
          <div className='drh-bar' style={{ justifyContent: 'space-between', marginTop: 4, marginBottom: 0 }}>
            <span>雨量数据有效率</span>
            <HudTag c={rainQuality?.stale ? 'amber' : 'green'}>{rainRate} · 来源 {rainSource}{rainQuality?.stale ? ' · 陈旧' : ''}</HudTag>
          </div>
          <div className='drh-bar' style={{ marginTop: 4, marginBottom: 0 }}>
            {(rg.data?.palette || []).map(p => <span key={p.name} className='drh-lg' style={{ fontSize: 10 }}><i className='dot' style={{ background: p.color }} />{p.name}</span>)}
          </div>
        </HudPanel>
        <HudPanel title='雷达短临预报（F04 · 0–3h）' icon='target' ext={radFrame && <HudTag c='cyan'>{radFrame.label} · 峰值 {fmt(radFrame.maxRate, 1)}mm/h</HudTag>} style={{ flex: 'none' }}>
          <div className='dr2-tabs' style={{ marginBottom: 4 }}>
            {(rad.data?.frames || []).map((fr, fi) => <span key={fr.leadMin} className={'dr2-tab' + (radIdx === fi ? ' on' : '')} onClick={() => setRadIdx(fi)}>{fr.label}</span>)}
          </div>
          {typ.data && <div className='drh-hint' style={{ color: 'var(--hud-t1)' }}>台风叠加(X41)：{typ.data.impact}</div>}
          <CaliberNote text={rad.data?.note} style={{ marginTop: 4 }} />
        </HudPanel>
        <HudPanel title='外江顶托联排（Y10）' icon='drop' ext={<span>{joint.data?.summary?.simultaneous ?? 0} 处同时超阈</span>} flex={1.25}>
          <JointPanel data={joint.data} loading={joint.loading} error={joint.error} activeId={selPt?.id} onFocus={p => {
            const hit = mergedPts.find(x => x.id === p.id)
            if (hit) setSelPt(hit)
            if (map && p.lng && p.lat) m.flyTo([p.lng, p.lat], 14)
          }} />
        </HudPanel>
        <HudPanel title='内涝网格推演（F03）' icon='layers' ext={<span>情景模拟</span>} flex={0.7}>
          <div className='drh-bar'>
            <HudSeg items={SCEN.map(([a, b], i) => ({ k: i, t: `${a}mm/${b}h` }))} value={mode === 'predict' ? scen : -1} onChange={k => { setMode('predict'); setPlay(false); runPred(k) }} />
          </div>
          {mode !== 'predict' && <div className='hud-empty'>选择降雨情景，切换 3D 淹没网格与风险片区</div>}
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
          <div className='drh-bar' style={{ position: 'relative', zIndex: 5, flex: 'none', padding: '6px 10px', background: 'rgba(6,19,38,0.72)', pointerEvents: 'auto' }}>
            <HudSeg items={[{ k: 'map', t: '🗺️ 防汛态势图' }, { k: '3d', t: '🌊 下凹立交 3D 实景' }]} value={stageMode} onChange={setStageMode} />
            {stageMode === '3d' && <button type='button' className='hud-btn sm' onClick={() => setStageMode('map')}>返回防汛态势图</button>}
          </div>
          <div role='status' aria-label='本地暴雨推演（非实测）' style={{ flex: 'none', display: 'flex', flexWrap: 'wrap', gap: '4px 12px', alignItems: 'center', margin: '0 8px 6px', padding: '6px 10px', borderRadius: 8, border: '1px solid rgba(251,191,36,.45)', background: 'rgba(69,36,8,.55)', color: '#fde68a', fontSize: 12, lineHeight: 1.45 }}>
            <b style={{ color: '#fbbf24' }}>本地暴雨推演（非实测）</b>
            <span>{stormRain > 0 ? `${stormGradeNow.level}/6 档 · ${stormGradeNow.name}` : '晴天基准 · 推演待命'} · {Math.round(stormRain)} mm/h · 历时 {(Number(storm.state?.durationH) || 0).toFixed(1)}/6.0 h</span>
            <span>立交积水参考 {simUnderpassCm} cm</span>
            <span>排口顶托 {simBackwaterM.toFixed(2)} m · 溢流强度 {Math.round(simPlume * 100)}%</span>
            <span>与立交 3D、排口顶托读取同一本地状态；不计入实时 iot / fresh 红黄预警</span>
          </div>
          {stageMode === 'map' ? <div style={{ flex: 1, minHeight: 0, position: 'relative' }}><Map3D m={m} right={12} bottom={-40}>
            <div className='drh-ovl tl drh-float' style={{ maxWidth: '38%', background: 'rgba(11,26,49,.5)', boxSizing: 'border-box' }}>
              <div className='row'><span className='t-muted'>视图</span>
                <HudSeg items={[{ k: 'now', t: '实时' }, { k: 'replay', t: '回放' }, { k: 'predict', t: '网格推演' }]} value={mode} onChange={v => { setMode(v); setPlay(false) }} /></div>
              <div className='row'>{[['flood', '易涝3D柱'], ['grid', '淹没网格'], ['radar', '雷达回波'], ['typhoon', '台风路径'], ['deploy', '布防'], ['mh', '超限窨井']].map(([k, lbl]) =>
                <label key={k} className='drh-chk'><input type='checkbox' checked={showL[k]} onChange={e => setShowL(x => ({ ...x, [k]: e.target.checked }))} />{lbl}</label>)}</div>
              <div className='row'>{Object.entries(SOURCE_META).map(([source, meta]) => <HudTag key={source} c={meta.hud}>{meta.label} {sourceCounts[source] || 0}点</HudTag>)}</div>
            </div>
            <div className='drh-ovl tr drh-float' style={{ maxWidth: '38%', background: 'rgba(11,26,49,.5)', boxSizing: 'border-box' }}><div className='row'>
              {['red', 'yellow', 'blue', 'none'].map(k => <span key={k} className='drh-lg'><i className='dot' style={{ background: DEPTH_COLOR[k] }} />{{ red: '实时 IoT >27cm', yellow: '实时 IoT 15–27', blue: '实时 IoT 0.5–15', none: '实时 IoT 正常' }[k]}</span>)}
              <span className='drh-lg'><i className='dot' style={{ background: SOURCE_META.seed.color }} />演示 seed</span>
              <span className='drh-lg'><i className='dot' style={{ background: SOURCE_META.stale.color }} />陈旧 stale</span>
              <span className='drh-lg'><i className='dot' style={{ background: '#ffc53d', border: '1.5px solid #ff4d4f' }} />超限窨井</span>
              <span className='drh-lg'><i className='dot' style={{ background: RES_COLOR }} />演示布防</span>
            </div><div className='drh-hint'>实时 IoT：有效观测≤30分钟；演示/陈旧数据不计实时预警。</div></div>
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
        <HudPanel title={rtTopTab === 'plan' ? '预案建议与待办' : '雨前预排空联动（F05）'} icon='shield'
          ext={<HudSeg items={[{ k: 'plan', t: '预案' }, { k: 'preEmpty', t: `预排空(${ops.data?.preEmpty?.items?.length || 0})` }]} value={rtTopTab} onChange={setRtTopTab} />} flex={1.05}>
          {rtTopTab === 'plan' ? <div className='drh-scroll'>
            <HudAlertList items={planItems} act={a => <HudDeepLink to='/biz/safety/flood-launch' params={t29fluLaunchParams(a.p.level)} inline>生成待办</HudDeepLink>} />
            <div className='drh-hint' style={{ margin: '6px 0 4px' }}>启动记录（含演示演练场次）：</div>
            <HudAlertList items={launchItems} empty='暂无启动记录' />
            <HudDeepLink to='/biz/safety/flood-launch' params={{ from: '/drainage/flood' }}>启动单办理 · 去业务系统</HudDeepLink>
          </div> : <div className='drh-scroll'>
            <CaliberNote text={ops.data?.preEmpty?.note} style={{ marginBottom: 6 }} />
            <HudAlertList items={(ops.data?.preEmpty?.items || []).map(x => ({
              id: `${x.targetType}-${x.targetId}`, x, lv: 2,
              tag: <HudTag c='cyan'>{x.targetType === 'storage' ? '调蓄' : '泵站'}</HudTag>,
              title: `${x.name} · 现${x.currentLevelM}m → 目标${x.targetLevelM}m · 腾容 ${fmt(x.releaseM3, 0)}m³`,
            }))} act={a => <button className='hud-btn sm' disabled={draftBusy} onClick={() => createPreEmptyDraft(a.x)}>调度草稿</button>} empty='暂无建议预排站池' />
          </div>}
        </HudPanel>
        <HudPanel title={rtMidTab === 'deploy' ? '应急布防签到（F06）' : '防汛物资统计'} icon='box'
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
        <HudPanel title={rtBotTab === 'warn' ? '易涝点分级与窨井关联（F02·X36）' : '积水事件闭环（F07）'} icon='alert'
          ext={<HudSeg items={[{ k: 'warn', t: '易涝预警' }, { k: 'events', t: '事件闭环' }]} value={rtBotTab} onChange={setRtBotTab} />} flex={1.25}>
          {rtBotTab === 'warn' ? <>
            <WaterlogManholePanel selPt={selectedPoint} mhSeries={mhSeries.data} depthOf={depthOf} mode={mode} observedAt={mode === 'replay' ? curTs : null} onOpenVideo={setVideoModal} onClose={() => setSelPt(null)} />
            <div className='drh-scroll'>
              <HudAlertList items={alerts.map(p => ({
                id: p.id, p, lv: p.d > FLOOD_DEPTH_CM.red ? 1 : 2,
                tag: <HudTag c={p.d > FLOOD_DEPTH_CM.red ? 'red' : p.d > FLOOD_DEPTH_CM.yellow ? 'yellow' : 'orange'}>{p.d > FLOOD_DEPTH_CM.red ? '红色' : p.d > FLOOD_DEPTH_CM.yellow ? '黄色' : '井超前'}</HudTag>,
                title: `${p.name} · 泵 ${p.pumpName || '--'} · 停排水位 ${fmt(p.stopDrainLevelM, 2)}m`,
                time: `${fmt(p.d, 1)} cm`,
              }))} onItem={a => { setSelPt(a.p); map && m.flyTo([a.p.lng, a.p.lat], 14) }} empty='暂无积水超 15cm 或窨井预警易涝点' />
              {nonRealtimePoints.length > 0 && <><div className='drh-hint'>演示 / 陈旧数据（不计实时预警）</div>
                <HudAlertList items={nonRealtimePoints.map(p => ({
                  id: p.id, p, lv: 4, tag: <HudTag c={pointSourceMeta(p).hud}>{pointSourceMeta(p).label}</HudTag>,
                  title: p.name + ' · ' + fmt(depthOf[p.id], 1) + 'cm',
                  time: mode === 'now' && p.observedAt ? tsLabel(p.observedAt) : modeTxt,
                }))} onItem={a => { setSelPt(a.p); map && m.flyTo([a.p.lng, a.p.lat], 14) }} />
              </>}
            </div>
            <HudDeepLink to='/biz/work/alarms'>预警处置 · 去业务系统办理</HudDeepLink>
          </> : <FloodEventsPanel events={ops.data?.events} pts={mergedPts} onFocusPoint={(lng, lat, p) => { setSelPt(p); setRtBotTab('warn'); map && m.flyTo([lng, lat], 14) }} />}
        </HudPanel>
      </div>
    </div>
  </div>
}
