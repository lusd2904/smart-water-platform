import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useApi, http } from '../../api'
import { useApp } from '../../ctx'
import { fmt } from '../../components/ui'
import { Icon, HudStage, HudCols, HudKpis, HudKpi, HudPanel, HudChart, HudKv, HudTag, HudRankBar, HudAiCard, HudDeepLink } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import { addLineLayer, addPointLayer, addExtrusionLayer, addPolygonLayer, startFlow, bindInteraction, linesToFC, circlePolygon, setData, setVisible, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import StormSimBar from '../../components/twin3d/StormSimBar'
import { STORM_PRESETS, useStormSim } from '../../components/twin3d/stormSim.js'
import { ck } from './api'
import { fetchIotOnline, iotPick } from '../../lib/iotOnline'
import CityChain from './pro/CityChain'
import useChainLayers from './pro/useChainLayers'
import './cockpit.css'

// 城市数字孪生（A 范式：全屏 GIS + 两侧浮层）：厂-站-网-河一张图（详细设计 2.2）
// T24-D：地图由 Leaflet 迁移到 MapLibre 三维底座（components/map3d）
// 数据：/cockpit/twin/summary（图层计数、片区内涝风险评分、厂站点位）、/cockpit/twin/layer（按视窗取点要素）、
//      /cockpit/twin/plant/:id（汇水片区+上游主干管）、/cockpit/twin/replay（近72h 降雨/液位/超限帧）、/monitor/points/:id/series
// 管网：改用 GET /api/netgeo/lines（按拓扑串链，干管连贯），视窗外扩 10%，AbortController 取消过期请求
// 三维：污水厂 = 柱高按设计规模；片区 = 柱高按内涝热力；其余设备为 circle 点图层；片区名/厂名无字体 glyphs，改为 hover 提示
const BUDGET = 8000
const KPI_H = 96, GAP = 12, COL_W = 320, TL_H = 150
const TL_BOTTOM = 'calc(var(--hud-copilot-safe-h, 60px) + 22px)'
const MAP_PAD = [268, 372, 372, 372]
const CITY_GIS_STYLE = `
.ck-gis-tune .hud-panel {
  background: linear-gradient(180deg, rgba(255,255,255,.07), transparent 22%), linear-gradient(165deg, rgba(8, 24, 44, .62), rgba(4, 14, 28, .46));
  border-color: rgba(166, 222, 255, .34);
  box-shadow: inset 0 1px 0 rgba(255,255,255,.14), 0 16px 36px rgba(0,0,0,.32);
}
.ck-gis-tune .hud-kpi {
  background: linear-gradient(180deg, rgba(255,255,255,.08), transparent 40%), linear-gradient(160deg, rgba(8, 26, 48, .7), rgba(5, 16, 32, .48));
  border-color: rgba(166, 222, 255, .34);
}
.ck-gis-tune .hud-kpi-val, .ck-gis-tune .hud-kv-item .v, .ck-gis-tune .ck-tl-t b { text-shadow: 0 0 14px rgba(103, 232, 249, .28); }
.ck-gis-tune .hud-panel-h { height: 40px; padding: 0 12px; }
.ck-gis-tune .hud-panel-b { padding: 8px 12px; }
.ck-gis-tune .ck-tree-i { line-height: 24px; font-size: 12px; }
.ck-gis-tune .ck-tw-status { flex-wrap: wrap; white-space: normal; max-width: 440px; justify-content: flex-end; row-gap: 4px; }
.ck-gis-legend { display: flex; flex-direction: column; align-items: flex-start; gap: 6px; }
.ck-gis-legend > button { border: 1px solid rgba(166, 222, 255, .4); border-radius: 9px; padding: 5px 10px; background: rgba(6, 22, 40, .72); color: #e7f7ff; font: inherit; font-size: 12px; cursor: pointer; backdrop-filter: blur(14px); }
.ck-gis-legend > button.on { border-color: rgba(103, 232, 249, .72); }
.ck-gis-legend-pop { display: grid; gap: 4px; max-width: 168px; padding: 8px 10px; border-radius: 12px; border: 1px solid rgba(166, 222, 255, .36); background: rgba(6, 20, 38, .78); color: #e7f3fb; font-size: 12px; backdrop-filter: blur(16px); }
.ck-gis-legend-pop span { display: flex; align-items: center; gap: 6px; }
.ck-gis-legend-pop i { width: 8px; height: 8px; border-radius: 50%; flex: none; }
.ck-storm-callout { overflow: hidden; padding: 5px 10px; border-radius: 10px; color: #e7fbff; background: rgba(8, 40, 64, .72); border: 1px solid rgba(103, 232, 249, .35); font-size: 12px; line-height: 1.35; text-overflow: ellipsis; white-space: nowrap; }
.ck-storm-dock .storm-sim-bar, .ck-storm-dock .storm-sim-bar.is-compact { position: relative; left: auto; right: auto; bottom: auto; width: 100%; max-width: 100%; transform: none; }
.ck-gis-tune .ck-scene-presets { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 4px; flex: none; height: 28px; max-height: 36px; align-items: center; }
.ck-gis-tune .ck-scene-btn { height: 26px; padding: 0 4px; border-radius: 999px; border: 1px solid rgba(148, 195, 240, .28); background: rgba(7, 22, 44, .72); color: #9ec3e6; font: 500 11px/1 var(--font-sans, "PingFang SC", sans-serif); cursor: pointer; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; transition: border-color .15s, background .15s, color .15s; }
.ck-gis-tune .ck-scene-btn:hover { border-color: rgba(103, 232, 249, .55); color: #e8f7ff; }
.ck-gis-tune .ck-scene-btn.on { border-color: rgba(63, 242, 255, .75); background: linear-gradient(135deg, rgba(14, 165, 233, .34), rgba(56, 189, 248, .2)); color: #f0fbff; font-weight: 600; box-shadow: 0 0 10px rgba(63, 242, 255, .2); }
.ck-gis-tune .ck-tree { flex: 1; min-height: 0; overflow-y: auto; padding-right: 2px; }
.ck-gis-tune .ck-tl-ctl { gap: 8px; }
.ck-gis-tune .ck-tl-t { font-size: 11.5px; }
.ck-gis-tune .ck-tl-t b { font-size: 12.5px; margin-left: 4px; }
.ck-gis-tune .ck-range { min-width: 72px; }
.ck-gis-tune .ck-tl-speed span { padding: 2px 6px; font-size: 11px; }
.ck-gis-tune .ck-tl-peak { height: 24px; padding: 0 8px; font-size: 11px; border-radius: 6px; gap: 4px; }
.ck-gis-tune .ck-tl-peak.on { border-color: rgba(255, 77, 79, .65); color: #ffd6d6; background: rgba(255, 77, 79, .18); }
.ck-gis-tune .ck-csv-btn { height: 24px; padding: 0 8px; font-size: 11px; border-radius: 6px; gap: 4px; }
.ck-gis-tune .ck-zone-focus { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 6px; padding: 4px 8px; border-radius: 7px; border: 1px solid rgba(63, 242, 255, .45); background: rgba(14, 58, 92, .45); color: #dff8ff; font-size: 11.5px; flex: none; }
.ck-gis-tune .ck-zone-focus b { color: #3ff2ff; font-weight: 600; }
`
function stormReadout(state) {
  const preset = STORM_PRESETS.find(item => item.key === state.preset)
  const label = preset?.label || (state.rainMmH >= 70 ? '特大暴雨' : state.rainMmH >= 35 ? '大暴雨' : state.rainMmH >= 8 ? '中雨' : '晴天基准')
  const tip = state.rainMmH >= 70 ? '全城联排情景，地图已切暴雨光照' : state.rainMmH >= 35 ? '暴雨光照与积水提示为本地情景' : state.rainMmH >= 8 ? '地图转阴，径流提示为本地情景' : '地图保持晴空，回放与图层仍来自接口'
  return label + ' · ' + Math.round(state.rainMmH) + ' mm/h · ' + tip
}
function StormCallout() {
  const { state } = useStormSim()
  return <div className="ck-storm-callout" role="status">本地暴雨推演 · {stormReadout(state)} · 不改写接口口径</div>
}
const minDiaOf = z => z < 11.5 ? 1200 : z < 12.5 ? 800 : z < 13.5 ? 400 : 0
const PLANT_H_SCALE = 100 // 柱高(m) = 设计规模(万m³/d) × 100
const ZONE_H_SCALE = 30 // 柱高(m) = 内涝热力(0-100) × 30
const CitySandtable3D = lazy(() => import('./city3d/CitySandtable3D'))

const LAYERS = [
  { g: '厂站', k: 'plant', n: '污水厂', c: '#3ff2ff', cnt: s => s.plant },
  { g: '管网', k: 'WS', n: '污水管网', c: '#ffb547', line: 1, cnt: s => s.pipes?.WS && `${fmt(s.pipes.WS.km, 0)} km` },
  { g: '管网', k: 'YS', n: '雨水管网', c: '#2fb4ff', line: 1, cnt: s => s.pipes?.YS && `${fmt(s.pipes.YS.km, 0)} km` },
  { g: '设施', k: 'pump', n: '泵站', c: '#2ee6a6', cnt: s => s.pump },
  { g: '设施', k: 'storage', n: '调蓄池', c: '#b37feb', cnt: s => s.storage },
  { g: '设施', k: 'outfall', n: '排口', c: '#5ce1e6', cnt: s => s.outfall },
  { g: '设施', k: 'rural', n: '农污站', c: '#9be15d', cnt: s => s.rural },
  { g: '监测', k: 'river', n: '河道监测断面', c: '#5b8ff9', cnt: s => s.river },
  { g: '监测', k: 'monitor', n: '监测点', c: '#ffd666', cnt: s => s.monitor && `${s.online}/${s.monitor}` },
  { g: '监测', k: 'household', n: '排水户', c: '#ff9c6e', cnt: s => s.household },
  { g: '分析', k: 'zone', n: '内涝风险热力', c: '#ff4d4f', ai: 1 },
  { g: '分析', k: 'replay', n: '72h 超限回放', c: '#ff4d4f' },
  { g: '分析', k: 'event', n: '关联事件', c: '#ff6b81' },
]
const DEF_ON = { plant: 1, WS: 1, YS: 0, pump: 1, storage: 1, outfall: 0, rural: 0, river: 1, monitor: 0, household: 0, zone: 1, replay: 1, event: 1 }
const ALL_OFF = { plant: 0, WS: 0, YS: 0, pump: 0, storage: 0, outfall: 0, rural: 0, river: 0, monitor: 0, household: 0, zone: 0, replay: 0, event: 0 }
const mkPreset = (...keys) => keys.reduce((acc, k) => ({ ...acc, [k]: 1 }), { ...ALL_OFF })
const SCENE_PRESETS = [
  { key: 'overview', label: '全城总览', on: DEF_ON },
  { key: 'flood', label: '防汛内涝联防', on: mkPreset('YS', 'pump', 'storage', 'zone', 'replay', 'event', 'monitor') },
  { key: 'source', label: '排污溯源核查', on: mkPreset('WS', 'plant', 'outfall', 'river', 'household') },
  { key: 'load', label: '厂网负荷态势', on: mkPreset('plant', 'WS', 'pump', 'rural', 'monitor') },
]
const REPLAY_SPEEDS = [1, 2, 4]
const POINT_LAYERS = ['pump', 'storage', 'outfall', 'rural', 'river', 'monitor', 'household']
const HH_MAX = 3000 // 排水户单次最多 3000
const PT_PREFIX = 'pt-'
const ZONE_VIS = ['zhalo-fill', 'zhalo-line', 'zones']
const PLANT_VIS = ['plants-3d', 'plants']

const ST_C = { running: '#2ee6a6', standby: '#8aa', stopped: '#8aa', fault: '#ff4d4f', offline: '#ffc53d', maintain: '#ffc53d', normal: '#5ce1e6', silted: '#ffc53d', damaged: '#ff4d4f', online: null }
const HH_C = { 高: '#ff4d4f', 中: '#ffc53d', 低: '#2ee6a6' }
const PT_C = { level: '#ffd666', flow: '#36cfc9', quality: '#5b8ff9', rain: '#69b1ff', gas: '#ff85c0' }
const PT_N = { level: '液位', flow: '流量', quality: '水质', rain: '雨量', gas: '有毒气体' }
const PUMP_N = { sewage: '污水提升', rain: '雨水排涝', integrated: '一体化', storage: '调蓄池' }
const ST_N = { running: '运行', standby: '待机', stopped: '停机', fault: '故障', offline: '离线', maintain: '检修', normal: '正常', silted: '淤堵', damaged: '破损', online: '在线' }
const OUT_N = { rain: '雨水排口', cso: '合流溢流口', plant: '厂区排口' }
const LAYER_N = { pump: '泵站', storage: '调蓄池', outfall: '排口', rural: '农污站', river: '河道监测断面', monitor: '监测点', household: '排水户' }
const cntText = (l, s) => { const v = l.cnt?.(s); return typeof v === 'number' ? fmt(v, 0) : (v ?? '') }
const heatC = h => h >= 75 ? '#ff4d4f' : h >= 45 ? '#ff8a3d' : h >= 20 ? '#ffc53d' : '#2ee6a6'
const heatCls = h => h >= 75 ? 'danger' : h >= 20 ? 'warn' : 'ok'
const gradeTag = g => <HudTag c={{ 高: 'red', 中: 'orange', 低: 'yellow', 正常: 'green' }[g] || 'gray'}>{g}</HudTag>

// 沿用原 pointStyle 口径：radius 为像素半径，color 为描边色，fillColor 为填充色
function pointStyle(layer, f) {
  switch (layer) {
    case 'pump': return { radius: 5, color: ST_C[f.status] || '#2ee6a6', fillColor: ST_C[f.status] || '#2ee6a6' }
    case 'storage': return { radius: 7, color: '#b37feb', fillColor: '#b37feb' }
    case 'outfall': return { radius: 3.5, color: ST_C[f.status] || '#5ce1e6', fillColor: ST_C[f.status] || '#5ce1e6' }
    case 'rural': return { radius: 3, color: ST_C[f.status] || '#9be15d', fillColor: f.status === 'running' ? '#9be15d' : ST_C[f.status] || '#9be15d' }
    case 'river': return { radius: 5, color: '#5b8ff9', fillColor: '#5b8ff9' }
    case 'monitor': return { radius: 3, color: PT_C[f.kind] || '#ffd666', fillColor: f.status === 'offline' ? '#555' : PT_C[f.kind] || '#ffd666' }
    case 'household': return { radius: f.level === '重点' ? 3.2 : 2.2, color: HH_C[f.status] || '#ff9c6e', fillColor: f._pc || HH_C[f.status] || '#ff9c6e' }
    default: return { radius: 4, color: '#fff', fillColor: '#fff' }
  }
}

// 排水户图层改读 /drainage/households/geo：填充色按排污许可状态（有效/临期/过期/未办），描边按风险等级；临期/过期/未办与重点户优先返回。字段对齐原 twinLayer 口径（kind/status/x）
const hhLayer = bb => http.get('/drainage/households/geo', { params: { ...bb, limit: HH_MAX } }).then(r => ({
  list: (r.list || []).map(h => ({ id: h.id, lng: h.lng, lat: h.lat, name: h.name, code: h.code, kind: h.industry, status: h.risk, x: h.dailyFlow, permit: h.permit, level: h.level, _pc: h.color })),
}))

export default function CityTwin() {
  const { ver, setOrgId } = useApp()
  const go = useNavigate()
  const sumSt = useApi(() => ck.twinSummary(), [ver]), sum = sumSt.data
  const supplySt = useApi(() => http.get('/supply/overview'), [ver])
  const rawSt = useApi(() => http.get('/supply/t25/raw-water'), [ver])
  const networkSt = useApi(() => http.get('/supply/t25/network'), [ver])
  const regionSt = useApi(() => ck.region(), [ver])
  const repSt = useApi(() => ck.twinReplay(72), [ver]), rep = repSt.data
  const evSt = useApi(() => ck.twinEvents(), [ver]), evts = evSt.data?.events
  // 监测点在线率统一读 /iot/overview 的排水类设备；无数据时回退 twinSummary 原口径
  const iotD = iotPick(useApi(() => fetchIotOnline(), [ver]).data, 'drainage')
  const [on, setOn] = useState(DEF_ON)
  const [view, setView] = useState(null) // { w,s,e,n,z }
  const [pts, setPts] = useState({}) // 点图层 -> list
  const [geo, setGeo] = useState(null) // /netgeo/lines 返回
  const [loadingL, setLoadingL] = useState(false)
  const [loadingP, setLoadingP] = useState(false)
  const [layerErr, setLayerErr] = useState(null)
  const [sel, setSel] = useState(null) // { type, data }
  const [plantHL, setPlantHL] = useState(null) // twinPlant 返回
  const [frame, setFrame] = useState(null)
  const [playing, setPlaying] = useState(false)
  const [speed, setSpeed] = useState(1)
  const [mapView, setMapView] = useState('gis')
  const [mapM, setMapM] = useState(null)
  const [chainLayer, setChainLayer] = useState('drain')
  const [legendOpen, setLegendOpen] = useState(false)

  const onMap = useCallback(next => setMapM(next), [])
  const m = mapM || {}
  const { map, ml, ready } = m
  useChainLayers({ map, ml, ready, active: chainLayer, raw: rawSt.loading ? null : rawSt.data, supply: supplySt.loading ? null : supplySt.data, network: networkSt.loading ? null : networkSt.data })
  const lowRef = useRef(false); lowRef.current = m.lowEnd
  const sumRef = useRef(null); sumRef.current = sum
  const repRef = useRef(null); repRef.current = rep
  const geoCtl = useRef(null)
  const evRef = useRef(null); evRef.current = evts
  const landmarkRef = useRef(null)
  const cityStyleRef = useRef(null)

  const select = useCallback((type, data) => setSel({ type, data }), [])

  // ---------- 选厂高亮：汇水片区 + 上游主干管 ----------
  const pickPlant = p => {
    select('plant', p)
    ck.twinPlant(p.id).then(d => setPlantHL({ ...d, geo: p })).catch(e => setPlantHL({ error: e.message, geo: p }))
  }
  const pickRef = useRef(); pickRef.current = pickPlant

  // ---------- 图层只建一次（数据为空），之后只 setData；交互统一 bindInteraction ----------
  useEffect(() => {
    if (!ready || !map || !ml) return
    cityStyleRef.current = applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'ck-city-3d', { items: [], lowEnd: m.lowEnd })
    addPolygonLayer(map, 'zhalo', { data: EMPTY_FC, fillColor: ['get', 'color'], fillOpacity: 0.12, lineColor: ['get', 'color'], lineWidth: 0.6 })
    addExtrusionLayer(map, 'zones', { data: EMPTY_FC, heightProp: 'h', scale: ZONE_H_SCALE, color: ['get', 'color'], opacity: 0.7 })
    const net = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true })
    POINT_LAYERS.forEach(k => addPointLayer(map, PT_PREFIX + k, { data: EMPTY_FC, color: ['get', '_fc'], radius: ['get', '_r'], strokeColor: ['get', '_sc'], strokeWidth: 1, opacity: 0.9 }))
    addExtrusionLayer(map, 'plants-3d', { data: EMPTY_FC, heightProp: 'h', scale: PLANT_H_SCALE, color: '#3ff2ff', opacity: 0.18 })
    addPointLayer(map, 'plants', { data: EMPTY_FC, color: '#3ff2ff', radius: ['get', 'r'], opacity: 0.85, strokeColor: ['case', ['==', ['get', 'act'], 1], '#ffffff', '#3ff2ff'], strokeWidth: 2 })
    // 选厂高亮：汇水片区环 + 上游主干管
    addPolygonLayer(map, 'hlz', { data: EMPTY_FC, fillColor: '#3ff2ff', fillOpacity: 0.06, lineColor: '#3ff2ff', lineWidth: 2 })
    addLineLayer(map, 'hl', { data: EMPTY_FC, flow: false, colors: { WS: '#3ff2ff', YS: '#3ff2ff', HL: '#3ff2ff' }, opacity: 1.1, widthStops: [[0, 2.4], [1200, 3.5], [2000, 5]] })
    // 72h 回放：预警点 + 超限点（带光晕）
    addPointLayer(map, 'rp-warn', { data: EMPTY_FC, color: '#ffc53d', radius: 5, strokeColor: '#ffc53d', strokeWidth: 1, opacity: 0.8 })
    addPointLayer(map, 'rp-halo', { data: EMPTY_FC, color: '#ff4d4f', radius: 12, strokeColor: '#ff4d4f', strokeWidth: 2, opacity: 0 })
    addPointLayer(map, 'rp-over', { data: EMPTY_FC, color: '#ff4d4f', radius: 6, strokeColor: '#ffffff', strokeWidth: 1, opacity: 0.95 })
    addPointLayer(map, 'ev', { data: EMPTY_FC, color: ['get', 'color'], radius: 7, strokeColor: '#ffffff', strokeWidth: 1.5, opacity: 0.95 })
    map.setPaintProperty('rp-halo', 'circle-stroke-opacity', 0.8)

    const stopFlow = startFlow(map, net.flowId, { enabled: () => !lowRef.current })
    const ptIds = POINT_LAYERS.map(k => PT_PREFIX + k)
    const off = bindInteraction(map, ml, ['ev', 'rp-over', 'rp-warn', ...ptIds, 'plants', 'zones', 'net-base'], {
      tip: f => {
        const p = f.properties, id = f.layer.id
        if (id === 'ev') { const e = (evRef.current || []).find(x => String(x.id) === String(p.id)); return e ? `<b>${escapeHtml(e.title)}</b><br/>${escapeHtml(e.plantName || '')} · ${escapeHtml(e.location || '')}` : null }
        if (id === 'plants') return `<b>${escapeHtml(p.shortName || p.name)}</b>（污水厂）<br/>设计规模 ${escapeHtml(p.capacity)} 万m³/d`
        if (id === 'zones') return `<b>${escapeHtml(p.name)}</b>（片区）<br/>内涝风险 ${escapeHtml(p.grade)} · 热力 ${escapeHtml(fmt(p.h, 0))}`
        if (id === 'net-base') return `<b>${p.kind === 'YS' ? '雨水管' : p.kind === 'WS' ? '污水管' : '合流管'}</b> DN${escapeHtml(p.d)}`
        if (id === 'rp-over' || id === 'rp-warn') { const q = repRef.current?.points?.[+p.i]; return q ? `<b>${escapeHtml(q.name)}</b>（${id === 'rp-over' ? '超限' : '预警'}）` : null }
        const k = id.slice(PT_PREFIX.length)
        return `<b>${escapeHtml(p.name)}</b>（${LAYER_N[k] || k}）`
      },
      onClick: (f, lngLat) => {
        const p = f.properties, id = f.layer.id
        if (id === 'ev') { const e = (evRef.current || []).find(x => String(x.id) === String(p.id)); if (e) select('event', e) }
        else if (id === 'plants') { const pl = sumRef.current?.plants?.find(x => String(x.id) === String(p.id)); if (pl) pickRef.current(pl) }
        else if (id === 'zones') { const z = sumRef.current?.zones?.find(x => String(x.id) === String(p.id)); if (z) select('zone', z) }
        else if (id === 'net-base') select('pipe', { id: p.id, kind: p.kind, d: p.d, risk: p.risk, lat: lngLat.lat, lng: lngLat.lng })
        else if (id === 'rp-over' || id === 'rp-warn') { const q = repRef.current?.points?.[+p.i]; if (q) select('rp', q) }
        else select(id.slice(PT_PREFIX.length), p)
      },
    })
    return () => { stopFlow(); off(); landmarkRef.current?.remove?.(); cityStyleRef.current?.remove?.(); landmarkRef.current = null; cityStyleRef.current = null }
  }, [ready, map, ml])

  // ---------- 组织切换 / 首次载入 → 视野适配到厂站与片区 ----------
  useEffect(() => {
    if (!ready || !map || !sum) return
    const all = [...(sum.plants || []).map(p => [p.lng, p.lat]), ...(sum.zones || []).map(z => [z.lng, z.lat])].filter(p => p[0] && p[1])
    if (all.length) m.fitPoints?.(all, { pad: MAP_PAD, maxZoom: 13 })
    setSel(null); setPlantHL(null)
    // eslint-disable-next-line
  }, [ready, map, sum])

  // ---------- 厂站柱（高度 = 设计规模）+ 片区热力柱（高度 = 内涝热力） ----------
  useEffect(() => {
    if (!ready || !map) return
    const plants = (sum?.plants || []).filter(p => p.lng && p.lat)
    const maxCap = Math.max(...plants.map(p => p.capacity), 1)
    const hid = plantHL?.geo?.id
    setData(map, 'plants-3d', fc(plants.map(p => circlePolygon(p.lng, p.lat, 300, { id: p.id, h: p.capacity || 0 }))))
    setData(map, 'plants', fc(plants.map(p => pointFeature(p.lng, p.lat, { id: p.id, name: p.name, shortName: p.shortName, capacity: p.capacity, r: 7 + p.capacity / maxCap * 7, act: hid === p.id ? 1 : 0 }))))
  }, [ready, map, sum, plantHL])
  useEffect(() => {
    if (!ready || !map) return
    const plants = on.plant ? (sum?.plants || []).filter(p => p.lng && p.lat).map(p => ({ id: p.id, lng: p.lng, lat: p.lat, kind: 'wwtp', scale: 0.9 + (p.capacity || 0) / Math.max(...(sum?.plants || []).map(x => x.capacity || 0), 1), color: '#3ff2ff', state: 'normal' })) : []
    const facilities = ['pump', 'storage'].filter(k => on[k]).flatMap(k => (pts[k] || []).filter(p => p.lng && p.lat).map(p => ({ id: `${k}-${p.id}`, lng: p.lng, lat: p.lat, kind: 'pump', scale: k === 'storage' ? 0.85 : 0.7, color: pointStyle(k, p).fillColor, state: p.status === 'fault' || p.status === 'offline' ? 'alert' : 'normal' })))
    const events = on.event ? (evts || []).filter(e => e.lng && e.lat).map(e => ({ id: `event-${e.id}`, lng: e.lng, lat: e.lat, kind: 'beacon', scale: 0.85, color: '#ff4d4f', state: 'alert' })) : []
    landmarkRef.current?.update([...plants, ...facilities, ...events])
  }, [ready, map, sum, pts, evts, on])
  useEffect(() => {
    if (!ready || !map) return
    const zs = (sum?.zones || []).filter(z => z.lat && z.lng)
    setData(map, 'zhalo', fc(zs.map(z => circlePolygon(z.lng, z.lat, Math.sqrt((z.areaKm2 || 4) / Math.PI) * 1000 * 1.15, { id: z.id, color: heatC(z.heat) }, 32))))
    setData(map, 'zones', fc(zs.map(z => circlePolygon(z.lng, z.lat, Math.sqrt((z.areaKm2 || 4) / Math.PI) * 1000 * 0.6, { id: z.id, name: z.name, grade: z.grade, h: z.heat || 0, color: heatC(z.heat) }, 24))))
  }, [ready, map, sum])

  // ---------- 图层树开关 → 显隐 ----------
  useEffect(() => {
    if (!ready || !map) return
    setVisible(map, ZONE_VIS, !!on.zone)
    setVisible(map, PLANT_VIS, !!on.plant)
    setVisible(map, ['net-base', 'net-flow'], !!(on.WS || on.YS))
    POINT_LAYERS.forEach(k => setVisible(map, PT_PREFIX + k, !!on[k]))
    setVisible(map, ['rp-warn', 'rp-halo', 'rp-over'], !!on.replay)
    setVisible(map, 'ev', !!on.event)
  }, [ready, map, on])

  // ---------- 视窗要素取数：点要素（保持原 twinLayer 口径：按视窗、按勾选、≤ 预算） ----------
  const onKey = JSON.stringify(on)
  useEffect(() => {
    if (!view || !sum) return
    let alive = true
    const bb = { w: view.w, s: view.s, e: view.e, n: view.n }
    const pls = POINT_LAYERS.filter(k => on[k])
    setLoadingL(true); setLayerErr(null)
    Promise.all(pls.map(k => (k === 'household' ? hhLayer(bb) : ck.twinLayer({ layer: k, ...bb, limit: BUDGET })).then(r => [k, r.list || []])))
      .then(res => { if (alive) { setPts(Object.fromEntries(res)); setLoadingL(false) } })
      .catch(e => alive && (setLayerErr(e.message), setLoadingL(false)))
    return () => { alive = false }
  }, [view, onKey, sum])

  // ---------- 视窗要素取数：管网改用 /netgeo/lines（外扩 10%，取消过期请求） ----------
  useEffect(() => {
    if (!view || !sum) return
    if (!(on.WS || on.YS)) { geoCtl.current?.abort(); setGeo(null); setLoadingP(false); return }
    const kind = on.WS && on.YS ? '' : on.WS ? 'WS' : 'YS'
    geoCtl.current?.abort()
    const c = new AbortController(); geoCtl.current = c
    const padX = (view.e - view.w) * 0.1, padY = (view.n - view.s) * 0.1
    const params = { w: view.w - padX, s: view.s - padY, e: view.e + padX, n: view.n + padY, minDiameter: minDiaOf(view.z) }
    if (kind) params.kind = kind
    setLoadingP(true)
    http.get('/netgeo/lines', { params, signal: c.signal })
      .then(d => { if (geoCtl.current === c) { setGeo(d); setLoadingP(false) } })
      .catch(e => { if (!c.signal.aborted && geoCtl.current === c) { setLayerErr(e.message); setLoadingP(false) } })
    return () => c.abort()
  }, [view, on.WS, on.YS, sum])

  // ---------- 绘制：管网 + 点要素 ----------
  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'net', linesToFC(geo?.lines || []))
  }, [ready, map, geo])
  useEffect(() => {
    if (!ready || !map) return
    POINT_LAYERS.forEach(k => setData(map, PT_PREFIX + k, fc((pts[k] || []).filter(f => f.lng && f.lat).map(f => {
      const st = pointStyle(k, f)
      return pointFeature(f.lng, f.lat, { ...f, _r: st.radius, _fc: st.fillColor, _sc: st.color })
    }))))
  }, [ready, map, pts])
  useEffect(() => {
    if (!ready || !map) return
    const color = t => t === 'vision' ? '#b37feb' : t === 'outfall' ? '#ffb547' : '#ff4d4f'
    setData(map, 'ev', fc((evts || []).filter(e => e.lng && e.lat).map(e => pointFeature(e.lng, e.lat, { id: e.id, color: color(e.eventType) }))))
  }, [ready, map, evts])

  // ---------- 选厂 / 选片区高亮绘制 ----------
  useEffect(() => {
    if (!ready || !map) return
    if (plantHL && !plantHL.error) {
      const bounds = [[plantHL.geo.lng, plantHL.geo.lat]]
      const rings = []
      plantHL.zones.forEach(z => {
        const r = Math.sqrt((z.areaKm2 || 4) / Math.PI) * 1000
        rings.push(circlePolygon(z.lng, z.lat, r * 1.15, { id: z.id, name: z.name }, 32))
        bounds.push([z.lng, z.lat + r / 111000], [z.lng, z.lat - r / 111000])
      })
      setData(map, 'hlz', fc(rings))
      setData(map, 'hl', linesToFC(plantHL.lines.map(([id, d, c], i) => [id ?? i, 'WS', d, 0, [[c[0], c[1]], [c[2], c[3]]]])))
      let w = 180, s = 90, e = -180, n = -90
      bounds.forEach(([x, y]) => { w = Math.min(w, x); e = Math.max(e, x); s = Math.min(s, y); n = Math.max(n, y) })
      map.fitBounds([[w, s], [e, n]], { padding: { top: MAP_PAD[0], right: MAP_PAD[1], bottom: MAP_PAD[2], left: MAP_PAD[3] }, maxZoom: 14, duration: lowRef.current ? 0 : 600 })
      return
    }
    if (sel?.type === 'zone' && sel.data?.lng && sel.data?.lat) {
      const z = sel.data
      const r = Math.sqrt((z.areaKm2 || 4) / Math.PI) * 1000 * 1.2
      setData(map, 'hlz', fc([circlePolygon(z.lng, z.lat, r, { id: z.id, name: z.name }, 32)]))
      setData(map, 'hl', EMPTY_FC)
      return
    }
    setData(map, 'hlz', EMPTY_FC)
    setData(map, 'hl', EMPTY_FC)
  }, [ready, map, plantHL, sel])

  // ---------- 72h 回放 ----------
  const nF = rep?.frames?.length || 0
  // 默认定位到最近一个有数据的整点（当前小时数据可能尚未入库）
  const lastF = useMemo(() => { const f = rep?.frames || []; for (let i = f.length - 1; i >= 0; i--) if (f[i].level > 0 || f[i].over.length || f[i].warn.length) return i; return f.length - 1 }, [rep])
  // 峰值帧：优先超限数最多，其次液位/限值比最高，再其次预警数最多
  const peakF = useMemo(() => {
    const f = rep?.frames || []
    if (!f.length) return -1
    let best = 0
    for (let i = 1; i < f.length; i++) {
      const a = f[i], b = f[best]
      const ao = a.over?.length || 0, bo = b.over?.length || 0
      const al = +(a.level || 0), bl = +(b.level || 0)
      const aw = a.warn?.length || 0, bw = b.warn?.length || 0
      if (ao > bo || (ao === bo && (al > bl || (al === bl && aw > bw)))) best = i
    }
    return best
  }, [rep])
  const jumpPeak = () => {
    if (peakF < 0) return
    setPlaying(false)
    setFrame(peakF)
  }
  useEffect(() => { if (nF) setFrame(lastF) }, [rep])
  useEffect(() => {
    if (!playing || !nF) return
    const t = setInterval(() => setFrame(f => (f == null || f >= nF - 1) ? 0 : f + 1), Math.round(700 / speed))
    return () => clearInterval(t)
  }, [playing, nF, speed])
  useEffect(() => {
    if (!ready || !map) return
    const fr = rep && on.replay && frame != null ? rep.frames[frame] : null
    const mk = (list, props) => fc((list || []).map(i => rep.points[i]).filter(p => p && p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, { i: rep.points.indexOf(p), ...props })))
    setData(map, 'rp-warn', fr ? mk(fr.warn) : EMPTY_FC)
    setData(map, 'rp-halo', fr ? mk(fr.over) : EMPTY_FC)
    setData(map, 'rp-over', fr ? mk(fr.over) : EMPTY_FC)
  }, [ready, map, rep, frame, on.replay])
  // 超限点闪烁（低端设备不闪）
  useEffect(() => {
    if (!ready || !map || !on.replay) return
    let b = false
    const t = setInterval(() => {
      if (lowRef.current || !map.getLayer('rp-over')) return
      b = !b
      map.setPaintProperty('rp-over', 'circle-opacity', b ? 0.25 : 0.95)
      map.setPaintProperty('rp-halo', 'circle-stroke-opacity', b ? 0.1 : 0.8)
      map.setPaintProperty('rp-halo', 'circle-radius', b ? 16 : 12)
    }, 480)
    return () => clearInterval(t)
  }, [ready, map, on.replay])

  const fr = rep?.frames?.[frame]
  const tlOpt = useMemo(() => rep && {
    grid: { left: 34, right: 34, top: 22, bottom: 20 }, legend: { top: 0, left: 'center', textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: rep.frames.map(f => f.t), axisLabel: { color: '#7fb0dd', fontSize: 10, interval: 11 } },
    yAxis: [{ type: 'value', axisLabel: { fontSize: 10 } },
      { type: 'value', splitLine: { show: false }, minInterval: 1, axisLabel: { fontSize: 10 } }],
    series: [
      { name: '平均降雨(mm)', type: 'bar', barWidth: '60%', itemStyle: { color: '#69b1ff' }, data: rep.frames.map(f => f.rain),
        markLine: frame == null ? undefined : { symbol: 'none', silent: true, animation: false, lineStyle: { color: '#3ff2ff', width: 2 }, label: { show: false }, data: [{ xAxis: frame }] } },
      { name: '超限监测点', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', lineStyle: { color: '#ff4d4f', width: 2 }, itemStyle: { color: '#ff4d4f' }, areaStyle: { color: 'rgba(255,77,79,.12)' }, data: rep.frames.map(f => f.over.length) },
      { name: '预警(≥80%)', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', lineStyle: { color: '#ffc53d', width: 1.5 }, itemStyle: { color: '#ffc53d' }, data: rep.frames.map(f => f.warn.length) },
    ],
  }, [rep, frame])
  const onTl = useCallback(p => { if (p?.dataIndex != null) { setPlaying(false); setFrame(p.dataIndex) } }, [])

  const s = sum?.counts || {}
  const onl = iotD || (s.monitor ? { online: s.online, devices: s.monitor, rate: s.online / s.monitor * 100 } : null)
  const zones = sum?.zones || []
  const hi = zones.filter(z => z.grade === '高')
  const zoneById = useMemo(() => Object.fromEntries(zones.map(z => [z.id, z])), [sum])
  const pipeKm = k => sum?.counts?.pipes?.[k]?.km
  const overByZone = useMemo(() => {
    const counts = {}
    if (!zones.length || !rep?.points?.length) return counts
    const overIdx = fr?.over || (peakF >= 0 ? rep.frames?.[peakF]?.over : null) || []
    overIdx.forEach(idx => {
      const p = rep.points[idx]
      if (!p) return
      if (p.zoneId && zoneById[p.zoneId]) { counts[p.zoneId] = (counts[p.zoneId] || 0) + 1; return }
      if (p.lng == null || p.lat == null) return
      let bestId = null, bestD = Infinity
      zones.forEach(z => {
        if (z.lng == null || z.lat == null) return
        const cosLat = Math.cos(z.lat * Math.PI / 180)
        const d = Math.hypot((p.lng - z.lng) * 111000 * cosLat, (p.lat - z.lat) * 111000)
        if (d < bestD) { bestD = d; bestId = z.id }
      })
      if (bestId != null) counts[bestId] = (counts[bestId] || 0) + 1
    })
    return counts
  }, [zones, zoneById, rep, fr, peakF])
  const flyZone = z => {
    if (!z) return
    setPlantHL(null)
    select('zone', z)
    setOn(o => (o.zone ? o : { ...o, zone: 1 }))
    if (z.lng != null && z.lat != null) {
      if (m.flyTo) m.flyTo([z.lng, z.lat], 13.5)
      else m.map?.flyTo?.({ center: [z.lng, z.lat], zoom: 13.5 })
    }
  }
  const csvCell = v => {
    const s = String(v ?? '')
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const exportZonesCsv = () => {
    if (!zones.length) return
    const header = ['片区名', '风险分值', '高风险管段占比', '超限测点数', '关联污水厂']
    const rows = zones.map(z => {
      const highRatio = z.segments > 0 ? `${((z.highRisk || 0) / z.segments * 100).toFixed(1)}%` : '0.0%'
      const overCnt = z.overCount ?? z.overPoints ?? overByZone[z.id] ?? 0
      return [z.name || '--', z.score != null ? Number(z.score).toFixed(1) : '0.0', highRatio, overCnt, z.plantName || '--']
    })
    const lines = [header, ...rows].map(row => row.map(csvCell).join(','))
    const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `片区热力风险评估-${new Date().toISOString().slice(0, 10)}.csv`
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
  const activePreset = useMemo(() => SCENE_PRESETS.find(p => LAYERS.every(l => !!on[l.k] === !!p.on[l.k]))?.key || '', [on])
  const errBox = t => <div className='hud-empty' style={{ color: 'var(--hud-danger)' }}>{t}</div>
  const total = POINT_LAYERS.reduce((a, k) => a + (pts[k]?.length || 0), 0) + (geo?.lines?.length || 0)
  const chooseChainLayer = key => {
    setChainLayer(key)
    const focus = key === 'source' ? rawSt.data?.sources : key === 'plant' ? rawSt.data?.plants : key === 'ring' ? supplySt.data?.dmaPoints : key === 'wwtp' ? sum?.plants : key === 'water' ? pts.river : sum?.zones
    const coords = (focus || []).filter(p => p.lng != null && p.lat != null && Number.isFinite(+p.lng) && Number.isFinite(+p.lat)).map(p => [+p.lng, +p.lat])
    if (coords.length) m.fitPoints?.(coords, { pad: MAP_PAD, maxZoom: 13 })
    const enabled = key === 'drain'
    setOn(o => ({ ...o, plant: key === 'wwtp' ? 1 : 0, WS: enabled ? 1 : 0, YS: enabled ? 1 : 0,
      pump: enabled ? 1 : 0, storage: enabled ? 1 : 0, river: key === 'water' || enabled ? 1 : 0,
      zone: key === 'drain' ? 1 : 0, outfall: key === 'water' || enabled ? 1 : 0 }))
  }

  const chain = <CityChain counts={sum ? s : null} supply={supplySt.loading ? null : supplySt.data} raw={rawSt.loading ? null : rawSt.data} network={networkSt.loading ? null : networkSt.data} regions={regionSt.loading ? [] : regionSt.data?.regions} summary={sum} rivers={pts.river} active={chainLayer} onSelect={chooseChainLayer} sandtable={mapView === 'sandtable'} error={supplySt.error || rawSt.error || networkSt.error} />
  const left = <>
    {chain}
    <HudPanel title='图层' icon='layers' flex={1.5} ext={<span>点位按视窗加载 ≤ {BUDGET}</span>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6, overflow: 'hidden' }}>
      <div className='ck-scene-presets' role='group' aria-label='孪生场景预设'>
        {SCENE_PRESETS.map(p => (
          <button key={p.key} type='button' className={'ck-scene-btn' + (activePreset === p.key ? ' on' : '')}
            aria-pressed={activePreset === p.key} onClick={() => setOn({ ...p.on })} title={`切换场景：${p.label}`}>
            {p.label}
          </button>
        ))}
      </div>
      {sumSt.error ? errBox('加载失败：' + sumSt.error) : !sum ? <div className='hud-skel' style={{ height: 200 }} /> :
        <div className='ck-tree'>
          {[...new Set(LAYERS.map(l => l.g))].map(g => <div key={g} className='ck-tree-g'><div className='gt'>{g}</div>
            {LAYERS.filter(l => l.g === g).map(l => <label key={l.k} className={'ck-tree-i' + (on[l.k] ? ' on' : '')}>
              <input type='checkbox' checked={!!on[l.k]} onChange={() => setOn(o => ({ ...o, [l.k]: o[l.k] ? 0 : 1 }))} />
              <i className={l.line ? 'ln' : ''} style={{ background: l.c }} /><span>{l.n}{l.ai && <HudTag c='ai'>AI</HudTag>}</span>
              <b>{l.k === 'event' ? (evts ? evts.length : '') : cntText(l, s)}</b>
            </label>)}</div>)}
        </div>}
    </HudPanel>
    <HudPanel title='片区热力风险排行' icon='cloudRain' flex={1} ext={<button type='button' className='hud-btn ghost sm ck-csv-btn' onClick={exportZonesCsv} disabled={!zones.length} title='点击列表项飞往定位，点击导出片区热力风险评估 CSV'><Icon n='file' s={12} />导出 CSV</button>}>
      {sel?.type === 'zone' && sel.data && <div className='ck-zone-focus' role='status'><span>已高亮：<b>{sel.data.name}</b></span><span>{fmt(sel.data.score, 1)} 分 · {sel.data.grade}风险</span></div>}
      <HudRankBar items={sum ? zones.slice(0, 6).map(z => ({ id: z.id, name: z.name, v: z.score, c: heatCls(z.heat) })) : null}
        n={1} limit={6} empty='暂无片区' onItem={x => zoneById[x.id] && flyZone(zoneById[x.id])} />
    </HudPanel>
  </>

  const right = <Detail sel={sel} sum={sum} hi={hi} plantHL={plantHL} fr={fr} onl={onl}
    onEnter={p => { setOrgId(p.orgId); go('/wwtp/twin') }} onClear={() => { setSel(null); setPlantHL(null) }} />

  return <HudStage bg={mapView === 'gis' ? <CityGisMap onMapReady={onMap} onViewport={setView} controlRight={COL_W + 40} controlBottom={250} /> : null}>
    <div className="ck-gis-tune" style={{ position: 'absolute', inset: 0, pointerEvents: 'none' }}>
    <style>{CITY_GIS_STYLE}</style>
    <div className="ck-city-copilot-safe" aria-hidden="true" />
    <div className='ck-view-switch' role='tablist' aria-label='驾驶舱地图视图' style={{ top: KPI_H + 6 }}>
      <button type='button' role='tab' aria-selected={mapView === 'gis'} className={mapView === 'gis' ? 'on' : ''} onClick={() => setMapView('gis')}>🗺️ GIS 三维地图</button>
      <button type='button' role='tab' aria-selected={mapView === 'sandtable'} className={mapView === 'sandtable' ? 'on' : ''} onClick={() => setMapView('sandtable')}>🌐 城市水务 3D 沙盘</button>
    </div>
    {mapView === 'sandtable' && <div className='pro-city-dock'>{chain}</div>}
    {mapView === 'sandtable' && <div style={{ position: 'fixed', top: 122, left: 370, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)', pointerEvents: 'auto' }}>
      <Suspense fallback={<div className='loading'>城市三维沙盘加载中…</div>}>
        <CitySandtable3D plants={sum?.plants} zones={sum?.zones} events={evts} replay={rep} selectedPlantId={sel?.type === 'plant' ? sel.data?.id : null} onSelectPlant={pickPlant} onEnterPlant={p => { setOrgId(p.orgId); go('/wwtp/twin') }} />
      </Suspense>
    </div>}
    {mapView === 'gis' && <div className='ck-ov-kpis'>
      <HudKpis>
        <HudKpi k='污水厂' icon='factory' v={s.plant} n={0} unit='座' sub='厂站图层' />
        <HudKpi kind='dual' k='排水管网' icon='pipe' sv={[{ k: '污水管', v: pipeKm('WS'), unit: 'km', n: 0 }, { k: '雨水管', v: pipeKm('YS'), unit: 'km', n: 0 }]} />
        <HudKpi kind='dual' k='泵站 / 调蓄池' icon='pump' sv={[{ k: '泵站', v: s.pump, unit: '座', n: 0 }, { k: '调蓄池', v: s.storage, unit: '座', n: 0 }]} />
        <HudKpi kind='gauge' k='监测点在线' icon='activity' v={onl?.online} n={0} unit='个'
          pct={onl ? onl.rate : 0} sub={onl ? `共 ${fmt(onl.devices, 0)} 个 · 在线率 ${fmt(onl.rate, 1)}%${iotD ? ' · 物联网口径' : ''}` : ''} />
        <HudKpi k='高风险片区' icon='alert' v={sum ? hi.length : null} n={0} unit='个' glow={hi.length ? 'danger' : null}
          color={hi.length ? 'var(--hud-danger)' : undefined} sub={sum ? `共 ${zones.length} 个汇水片区` : ''} />
      </HudKpis>
    </div>}

    {mapView === 'gis' && <HudCols top={KPI_H + GAP} width={COL_W} left={left} right={right} />}

    {mapView === 'gis' && <div className="ck-float ck-gis-legend" style={{ top: KPI_H + GAP + 46, left: COL_W + 16 }}>
      <button type="button" className={legendOpen ? 'on' : ''} aria-expanded={legendOpen} onClick={() => setLegendOpen(open => !open)}>{legendOpen ? '收起图例' : '图例'}</button>
      {legendOpen && <div className="ck-gis-legend-pop" role="list">{LAYERS.map(layer => <span key={layer.k}><i style={{ background: layer.c }} />{layer.n}</span>)}</div>}
    </div>}

    {/* 顶部渲染状态（右上，避开图例与两侧栏） */}
    {mapView === 'gis' && <div className='ck-float' style={{ top: KPI_H + GAP + 46, right: COL_W + 20 }}>
      <div className='ck-tw-status'>
        <span>缩放 <b>{view ? view.z.toFixed(1) : '--'}</b></span>
        <span>管径 ≥ <b>{view ? minDiaOf(view.z) : '--'}</b> mm</span>
        <span>渲染要素 <b>{fmt(total, 0)}</b></span>
        {(loadingL || loadingP) && <span>加载中…</span>}
        {layerErr && <span className='er'>图层加载失败：{layerErr}</span>}
        {geo?.truncated && <span>管网已按管径截取，放大查看更多</span>}
        <span>柱高：厂=设计规模 · 片区=内涝热力</span>
      </div>
    </div>}

    {mapView === 'gis' && <div className="ck-float ck-storm-dock ck-city-bottom-control" style={{ left: COL_W + 24, right: COL_W + 64, bottom: 'calc(var(--hud-copilot-safe-h, 60px) + 180px)' }}>
      <StormCallout />
      <StormSimBar scope="city" compact />
    </div>}

    {/* 底部 72h 回放：位于两列之间、暴雨推演条下方、AI 提问条上方 */}
    {mapView === 'gis' && <div className='ck-float ck-city-timeline ck-city-bottom-control' style={{ left: COL_W + 24, right: COL_W + 64, bottom: TL_BOTTOM, height: TL_H }}>
      <HudPanel style={{ height: '100%' }} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6, overflow: 'hidden', padding: '10px 14px' }}>
        <div className='ck-tl-ctl'>
          <button type='button' className='hud-btn sm' onClick={() => setPlaying(p => !p)} disabled={!nF}><Icon n={playing ? 'pause' : 'play'} s={13} />{playing ? '暂停' : '播放'}</button>
          <div className='hud-seg ck-tl-speed' role='group' aria-label='回放倍速'>
            {REPLAY_SPEEDS.map(sp => (
              <span key={sp} role='button' tabIndex={0} aria-pressed={speed === sp} className={speed === sp ? 'on' : ''}
                onClick={() => setSpeed(sp)} onKeyDown={e => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), setSpeed(sp))}>
                {sp}x
              </span>
            ))}
          </div>
          <button type='button' className={'hud-btn ghost sm ck-tl-peak' + (peakF >= 0 && frame === peakF ? ' on' : '')}
            onClick={jumpPeak} disabled={peakF < 0} title={peakF >= 0 ? `跳至峰值帧：${rep?.frames?.[peakF]?.t || ''}` : '暂无峰值数据'}>
            <Icon n='zap' s={12} />峰值时刻
          </button>
          <div className='ck-tl-t'>回放时刻<b>{fr?.t || '--'}</b></div>
          <div className='ck-tl-t'>超限 / 预警<b><em style={{ color: 'var(--hud-danger)' }}>{fr ? fr.over.length : '--'}</em> / <em style={{ color: 'var(--hud-warn)' }}>{fr ? fr.warn.length : '--'}</em></b></div>
          <div className='ck-tl-t'>降雨 · 液位/限值<b>{fr ? `${fmt(fr.rain, 2)} mm · ${fmt(fr.level * 100, 0)}%` : '--'}</b></div>
          <input type='range' className='ck-range' min={0} max={Math.max(0, nF - 1)} value={frame ?? 0} onChange={e => { setPlaying(false); setFrame(+e.target.value) }} />
        </div>
        {repSt.error ? errBox('回放数据加载失败：' + repSt.error) : !rep ? <div className='hud-skel' style={{ flex: 1 }} /> :
          !nF ? <div className='hud-empty'>近 72 小时无监测数据</div> : <HudChart option={tlOpt} onClick={onTl} />}
      </HudPanel>
    </div>}
    </div>
  </HudStage>
}

function CityGisMap({ onMapReady, onViewport, controlRight, controlBottom }) {
  const m = useMap3D({ center: [120.65, 31.33], zoom: 11, onViewport })
  useEffect(() => {
    if (m.map && m.ready) onMapReady(m)
    return () => onMapReady(null)
  }, [m.map, m.ready, onMapReady])
  return <Map3D m={m} right={controlRight} bottom={controlBottom} />
}

// ---------- 右侧详情（A 范式右栏） ----------
// 详情面板与字段行放在模块级：避免渲染期新建组件类型导致子树（含 PtSeries 请求）在回放播放时反复重挂载
const F = ({ k, children }) => <div className='ck-f'><span>{k}</span><b>{children}</b></div>
function DP({ title, icon, sub, children, ai, onClose }) {
  return <HudPanel title={title} icon={icon} ai={ai} flex={1}
    ext={<>{sub && <span>{sub}</span>}{onClose && <span className='ck-x' onClick={onClose} title='关闭'><Icon n='x' s={14} /></span>}</>}>{children}</HudPanel>
}
function Detail({ sel, sum, hi, plantHL, fr, onl, onEnter, onClear }) {

  if (!sel) {
    if (!sum) return <DP onClose={sel ? onClear : null} title='城市排水态势' icon='map'><div className='hud-skel' style={{ height: 160 }} /></DP>
    const z = sum.zones, c = sum.counts
    const top = z.slice(0, 3)
    const conf = onl ? Math.min(0.92, 0.55 + 0.4 * onl.rate / 100) : 0.5
    const over = fr?.over?.length
    return <DP onClose={sel ? onClear : null} title='城市排水态势' icon='map'>
      <HudKv cols={2} items={[
        { k: '汇水片区', v: z.length, unit: '个', n: 0 },
        { k: `超限点 ${fr ? fr.t.slice(6) : ''}`, v: over, unit: '个', n: 0, color: over ? 'var(--hud-danger)' : undefined },
      ]} />
      {z.length ? <HudAiCard title='内涝风险研判' conf={conf} style={{ marginTop: 12 }}
        conclusion={`${top.map(x => x.name).join('、')} 内涝风险相对最高，${hi.length} 个片区列为高风险，需在下次降雨前重点关注。`}
        basis={[sum.formula, `排名第一 ${top[0].name}：管段平均风险 ${fmt(top[0].avgRisk, 1)}，高风险管段 ${top[0].highRisk}/${top[0].segments} 段，近72h 液位峰值达限值 ${fmt(top[0].levelPeak * 100, 0)}%`,
          onl && `监测点在线率 ${fmt(onl.rate, 1)}%，置信度据此折算`].filter(Boolean).join('；')}
        tips={['高风险片区雨前开展管道疏通与检查井清掏', '对应泵站预降液位、调蓄池腾空', '在一体化调度生成预案草稿，人工确认后下发']} />
        : <div className='hud-empty'>暂无片区数据</div>}
      <div className='ck-note' style={{ marginTop: 10 }}>点击地图上的厂站、设施、管段或片区查看详情；选中污水厂高亮其汇水片区与上游主干管。</div>
    </DP>
  }
  const { type, data: d } = sel

  if (type === 'event') {
    const cam = d.camera || {}
    const kindN = d.eventType === 'vision' ? '视频AI' : d.eventType === 'outfall' ? '旱天出流' : '告警'
    return <DP onClose={sel ? onClear : null} title={d.title} icon='alert' sub={d.plantName}>
      <F k='类型'>{kindN}</F>
      <F k='位置'>{d.location || '--'}</F>
      <F k='说明'>{d.desc || '--'}</F>
      {cam.name && <>
        <div className='ck-sub'>关联摄像头</div>
        <F k='名称'>{cam.name}{cam.online ? ' · 在线' : ' · 离线'}</F>
        {cam.algoName && <F k='算法'>{cam.algoName}</F>}
        {cam.confidence != null && <F k='置信度'>{fmt(cam.confidence * 100, 0)}%</F>}
        {cam.bbox && <F k='识别框'>{typeof cam.bbox === 'string' ? cam.bbox : JSON.stringify(cam.bbox)}</F>}
      </>}
      <div className='ck-note' style={{ marginTop: 8 }}>事件来自 /cockpit/twin/events，已按当前组织厂站过滤。驾驶舱只看态势，处置在业务系统。</div>
      {(d.eventType === 'alarm' || d.eventType === 'vision') && <div className='ck-acts'><HudDeepLink inline to='/biz/work/alarms' params={{ id: d.rawId, plantId: d.plantId }}>去业务系统处置</HudDeepLink></div>}
    </DP>
  }
  if (type === 'plant') {
    const h = plantHL?.geo?.id === d.id ? plantHL : null, st = h?.stats, lt = h?.latest || {}
    return <DP onClose={sel ? onClear : null} title={d.name} icon='factory' sub='污水厂'>
      <F k='设计规模'>{d.capacity} 万m³/d</F><F k='所在区域'>{d.district || '--'}</F><F k='工艺'>{d.process || '--'}</F>
      {!h ? <div className='hud-skel' style={{ height: 120, marginTop: 10 }} /> : h.error ? <div className='hud-empty' style={{ color: 'var(--hud-danger)' }}>{h.error}</div> : <>
        <div style={{ margin: '10px 0' }}><HudKv cols={3} items={[
          { k: '汇水片区', v: h.zones.length, n: 0 }, { k: '管网', v: st.pipeKm, unit: 'km', n: 0 }, { k: '泵站/调蓄', v: st.pumps, n: 0 },
          { k: '排口', v: st.outfalls, n: 0 }, { k: '排水户', v: st.households, n: 0 }, { k: '农污站', v: st.rural, n: 0 },
        ]} /></div>
        <div className='ck-sub'>实时进出水</div>
        <F k='进水流量'>{fmt(lt.inflow, 0)} m³/h</F>
        <F k='出水 COD / 氨氮'>{fmt(lt.cod_out, 1)} / {fmt(lt.nh3_out, 2)} mg/L</F>
        <F k='出水 TN / TP'>{fmt(lt.tn_out, 1)} / {fmt(lt.tp_out, 2)} mg/L</F>
        <F k='未关闭预警'>{st.openAlarms} 条</F>
        <div className='ck-note' style={{ margin: '6px 0' }}>地图已高亮其 {h.zones.length} 个汇水片区及 {fmt(h.lines.length, 0)} 段上游主干管（≥600mm 污水/合流，按拓扑端点连贯）</div>
        <div className='ck-sub'>关联泵站液位</div>
        <div className='ck-scroll' style={{ maxHeight: 110 }}>
          {(h.pumps || []).map(p => <div key={p.id} className='ck-f'><span>{p.name}</span><b>{fmt(p.level, 2)} / {fmt(p.limit, 1)} m · {ST_N[p.status] || p.status}</b></div>)}
          {!h.pumps?.length && <div className='hud-empty'>暂无关联泵站</div>}
        </div>
        <div className='ck-sub'>排口</div>
        <div className='ck-scroll' style={{ maxHeight: 110 }}>
          {(h.outfalls || []).map(o => <div key={o.id} className='ck-f'><span>{o.code}</span><b>{OUT_N[o.kind] || o.kind}{o.dryFlow ? ' · 旱天出流' : ''} · {o.river || ''}</b></div>)}
          {!h.outfalls?.length && <div className='hud-empty'>暂无排口</div>}
        </div>
        <div className='ck-sub'>重点排水户</div>
        <div className='ck-scroll' style={{ maxHeight: 110 }}>
          {(h.keyHouseholds || []).map(x => <div key={x.id} className='ck-f'><span>{x.name}</span><b>{x.industry} · {fmt(x.dailyFlow, 0)} m³/d · {x.risk || x.level}</b></div>)}
          {!h.keyHouseholds?.length && <div className='hud-empty'>暂无重点排水户</div>}
        </div>
      </>}
      <div className='ck-acts'><button className='hud-btn sm' onClick={() => onEnter(d)}><Icon n='layers' s={13} />进入厂级孪生</button></div>
    </DP>
  }
  if (type === 'zone') {
    const conf = Math.min(0.9, 0.6 + Math.min(d.segments, 1500) / 1500 * 0.25)
    return <DP onClose={sel ? onClear : null} title={d.name} icon='cloudRain' sub={d.plantName}>
      <HudKv cols={3} items={[{ k: '风险评分', v: d.score, n: 1, color: heatC(d.heat) }, { k: '等级', v: gradeTag(d.grade) }, { k: '热力', v: d.heat, n: 0 }]} />
      <div style={{ marginTop: 8 }}>
        <F k='片区面积'>{fmt(d.areaKm2, 2)} km²</F><F k='所属区域'>{d.district || '--'}</F>
        <F k='管网长度'>{fmt(d.pipeKm, 1)} km（{fmt(d.segments, 0)} 段）</F>
        <F k='管段平均风险'>{fmt(d.avgRisk, 1)}</F><F k='高风险管段(≥70)'>{fmt(d.highRisk, 0)} 段 · {fmt(d.highRisk / d.segments * 100, 1)}%</F>
        <F k='近72h 液位峰值/限值'>{fmt(d.levelPeak * 100, 0)}%</F>
      </div>
      <HudAiCard title='片区内涝风险' conf={conf} style={{ marginTop: 12 }}
        conclusion={`${d.name}内涝风险${d.grade === '正常' ? '处于正常水平' : '等级为「' + d.grade + '」'}，评分 ${fmt(d.score, 1)}。`}
        basis={`管段平均风险 ${fmt(d.avgRisk, 1)}（权重 0.6）；高风险管段占比 ${fmt(d.highRisk / d.segments * 100, 1)}%（权重 0.25）；近72h 检查井液位峰值达限值 ${fmt(d.levelPeak * 100, 0)}%（权重 0.15）`}
        tips={d.grade === '高' || d.grade === '中' ? ['安排高风险管段 CCTV 检测与疏通', '雨前对片区检查井液位加密监测', '生成巡检工单草稿，待人工确认派发'] : ['保持常规巡检频次']} />
    </DP>
  }
  if (type === 'pipe') return <DP onClose={sel ? onClear : null} title={`管段 #${d.id}`} icon='pipe' sub={d.kind === 'YS' ? '雨水管' : d.kind === 'WS' ? '污水管' : '合流管'}>
    <F k='管径'>DN{d.d}</F><F k='风险评分'><span style={{ color: heatC(d.risk) }}>{fmt(d.risk, 1)}</span></F>
    <div className='ck-acts'><HudDeepLink inline to='/drainage/network' params={{ id: d.id }}>管段明细与 CCTV 缺陷</HudDeepLink></div>
  </DP>
  if (type === 'monitor' || type === 'river' || type === 'rp') return <DP onClose={sel ? onClear : null} title={d.name} icon='activity' sub={PT_N[d.kind] || '监测点'}>
    {type !== 'rp' && <F k='最新值'>{fmt(d.x, 2)}</F>}
    {type === 'rp' && <F k='限值'>{d.limit} {d.unit}</F>}
    <div className='ck-sub'>近 72 小时曲线</div>
    <div style={{ height: 220, display: 'flex', flexDirection: 'column' }}><PtSeries id={d.id} /></div>
  </DP>
  const T = { pump: '泵站', storage: '调蓄池', outfall: '排口', rural: '农污站', household: '排水户' }[type]
  return <DP onClose={sel ? onClear : null} title={d.name} icon={type === 'pump' || type === 'storage' ? 'pump' : 'pin'} sub={T}>
    {type === 'pump' || type === 'storage' ? <><F k='类型'>{PUMP_N[d.kind] || d.kind}</F><F k='状态'>{ST_N[d.status] || d.status}</F><F k='规模'>{fmt(d.x, 0)} m³/h</F></> : null}
    {type === 'outfall' ? <><F k='类型'>{OUT_N[d.kind] || d.kind}</F><F k='状态'>{ST_N[d.status] || d.status}</F><F k='旱天出流'>{d.x ? <span style={{ color: 'var(--hud-danger)' }}>有</span> : '无'}</F></> : null}
    {type === 'rural' ? <><F k='工艺'>{d.kind}</F><F k='状态'>{ST_N[d.status] || d.status}</F><F k='规模'>{fmt(d.x, 0)} t/d</F></> : null}
    {type === 'household' ? <><F k='行业'>{d.kind}</F><F k='风险等级'>{d.status}</F><F k='排污许可'>{d.permit || '--'}</F><F k='管理等级'>{d.level || '--'}</F><F k='日排水量'>{fmt(d.x, 1)} m³/d</F></> : null}
    <F k='坐标'>{d.lng?.toFixed(5)}, {d.lat?.toFixed(5)}</F>
  </DP>
}

function PtSeries({ id }) {
  const st = useApi(() => ck.pointSeries(id, 72), [id]), d = st.data
  if (st.error) return <div className='hud-empty' style={{ color: 'var(--hud-danger)' }}>{st.error}</div>
  if (!d) return <div className='hud-skel' style={{ flex: 1 }} />
  if (!d.series?.length) return <div className='hud-empty'>近 72 小时无数据</div>
  const lim = d.point?.limit
  return <HudChart option={{
    grid: { left: 40, right: 12, top: 24, bottom: 22 }, tooltip: { trigger: 'axis' },
    xAxis: { type: 'time', axisLabel: { fontSize: 10, formatter: '{MM}-{dd}' } },
    yAxis: { type: 'value', name: d.point?.unit, scale: true, axisLabel: { fontSize: 10 } },
    series: [{ type: 'line', showSymbol: false, smooth: true, data: d.series.map(r => [r.ts, r.value]), lineStyle: { color: '#38bdf8' }, areaStyle: { color: 'rgba(56,189,248,.12)' },
      markLine: lim > 0 ? { silent: true, symbol: 'none', lineStyle: { color: '#f87171', type: 'dashed' }, label: { color: '#f87171', formatter: '限值 ' + lim, position: 'insideEndTop' }, data: [{ yAxis: lim }] } : undefined }],
  }} />
}
