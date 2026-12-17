import React, { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useApi, http } from '../../api'
import { useApp } from '../../ctx'
import { fmt } from '../../components/ui'
import {
  Icon, HudStage, HudCols, HudKpis, HudKpi, HudPanel, HudChart,
  HudKv, HudTag, HudRankBar, HudAiCard, CaliberPopover,
} from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { useMap3D } from '../../components/map3d/useMap3D'
import {
  addLineLayer, addPointLayer, addExtrusionLayer, addPolygonLayer,
  startFlow, bindInteraction, linesToFC, circlePolygon, setData, setVisible,
  fc, pointFeature, escapeHtml, EMPTY_FC,
} from '../../components/map3d/layers'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { ck } from './api'
import { fetchIotOnline, iotPick } from '../../lib/iotOnline'
import './cockpit.css'

// 城市全息孪生（A 范式：全屏 GIS + 3D 沙盘双视图，四水统筹态势与厂站空间联动）
const BUDGET = 8000
const KPI_H = 96, GAP = 12, COL_W = 328, TL_H = 148
const TL_BOTTOM = 'calc(var(--hud-copilot-safe-h, 60px) + 22px)'
const MAP_PAD = [248, 368, 360, 368]
const minDiaOf = z => z < 11.5 ? 1200 : z < 12.5 ? 800 : z < 13.5 ? 400 : 0
const PLANT_H_SCALE = 100
const ZONE_H_SCALE = 30
const CitySandtable3D = lazy(() => import('./city3d/CitySandtable3D'))

const num = v => (v == null || v === '' || typeof v === 'boolean' || !Number.isFinite(Number(v))) ? null : Number(v)
const sumNums = values => {
  const valid = values.map(num).filter(v => v != null)
  return valid.length ? valid.reduce((a, b) => a + b, 0) : null
}

const LAYERS = [
  { g: '四水', k: 'source', n: '原水水源', c: '#58b9ff', cnt: (_s, ex) => ex.sources },
  { g: '四水', k: 'supPlant', n: '净水厂', c: '#2dd4bf', cnt: (_s, ex) => ex.supPlants },
  { g: '四水', k: 'reservoir', n: '水利水库', c: '#60a5fa', cnt: (_s, ex) => ex.reservoirs },
  { g: '厂网', k: 'plant', n: '污水厂', c: '#3ff2ff', cnt: s => s.plant },
  { g: '厂网', k: 'WS', n: '污水管网', c: '#ffb547', line: 1, cnt: s => s.pipes?.WS && `${fmt(s.pipes.WS.km, 0)}km` },
  { g: '厂网', k: 'YS', n: '雨水管网', c: '#2fb4ff', line: 1, cnt: s => s.pipes?.YS && `${fmt(s.pipes.YS.km, 0)}km` },
  { g: '设施', k: 'pump', n: '泵站', c: '#2ee6a6', cnt: s => s.pump },
  { g: '设施', k: 'storage', n: '调蓄池', c: '#b37feb', cnt: s => s.storage },
  { g: '设施', k: 'outfall', n: '排口', c: '#5ce1e6', cnt: s => s.outfall },
  { g: '设施', k: 'rural', n: '农污站', c: '#9be15d', cnt: s => s.rural },
  { g: '监测', k: 'river', n: '河道断面', c: '#5b8ff9', cnt: s => s.river },
  { g: '监测', k: 'monitor', n: '监测点', c: '#ffd666', cnt: s => s.monitor && `${s.online}/${s.monitor}` },
  { g: '监测', k: 'household', n: '排水户', c: '#ff9c6e', cnt: s => s.household },
  { g: '研判', k: 'zone', n: '内涝热力', c: '#ff4d4f' },
  { g: '研判', k: 'replay', n: '72h回放', c: '#ff4d4f' },
  { g: '研判', k: 'event', n: '关联事件', c: '#ff6b81' },
]

const DEF_ON = {
  source: 1, supPlant: 1, reservoir: 1,
  plant: 1, WS: 1, YS: 0, pump: 1, storage: 1, outfall: 0, rural: 0,
  river: 1, monitor: 0, household: 0, zone: 1, replay: 1, event: 1,
}
const ALL_OFF = Object.fromEntries(LAYERS.map(l => [l.k, 0]))
const mkPreset = (...keys) => keys.reduce((acc, k) => ({ ...acc, [k]: 1 }), { ...ALL_OFF })
const SCENE_PRESETS = [
  { key: 'overview', label: '全城四水', on: DEF_ON },
  { key: 'flood', label: '防汛内涝', on: mkPreset('YS', 'pump', 'storage', 'reservoir', 'zone', 'replay', 'event', 'monitor') },
  { key: 'supply', label: '供水保供', on: mkPreset('source', 'supPlant', 'river', 'monitor') },
  { key: 'trace', label: '溯源排污', on: mkPreset('WS', 'plant', 'outfall', 'river', 'household') },
]

const FOUR_DOMAINS = [
  { key: 'raw', label: '原水', color: '#58b9ff' },
  { key: 'supply', label: '供水', color: '#2dd4bf' },
  { key: 'drain', label: '排水', color: '#ffb547' },
  { key: 'hydro', label: '水利', color: '#60a5fa' },
]

const REPLAY_SPEEDS = [1, 2, 4]
const POINT_LAYERS = ['pump', 'storage', 'outfall', 'rural', 'river', 'monitor', 'household']
const HH_MAX = 3000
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
const cntText = (l, s, ex) => { const v = l.cnt?.(s, ex); return typeof v === 'number' ? fmt(v, 0) : (v ?? '') }
const heatC = h => h >= 75 ? '#ff4d4f' : h >= 45 ? '#ff8a3d' : h >= 20 ? '#ffc53d' : '#2ee6a6'
const heatCls = h => h >= 75 ? 'danger' : h >= 20 ? 'warn' : 'ok'
const gradeTag = g => <HudTag c={{ 高: 'red', 中: 'orange', 低: 'yellow', 正常: 'green' }[g] || 'gray'}>{g}</HudTag>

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

const hhLayer = bb => http.get('/drainage/households/geo', { params: { ...bb, limit: HH_MAX } }).then(r => ({
  list: (r.list || []).map(h => ({
    id: h.id, lng: h.lng, lat: h.lat, name: h.name, code: h.code,
    kind: h.industry, status: h.risk, x: h.dailyFlow, permit: h.permit, level: h.level, _pc: h.color,
  })),
}))

export default function CityTwin() {
  const { ver } = useApp()
  const sumSt = useApi(() => ck.twinSummary(), [ver]), sum = sumSt.data
  const supplySt = useApi(() => http.get('/supply/overview').catch(() => null), [ver])
  const supT25St = useApi(() => http.get('/supply/t25/overview').catch(() => null), [ver])
  const supQualSt = useApi(() => http.get('/supply/quality/overview').catch(() => null), [ver])
  const rawSt = useApi(() => http.get('/supply/t25/raw-water').catch(() => null), [ver])
  const hydResSt = useApi(() => http.get('/hydro/reservoir/overview').catch(() => null), [ver])
  const hydFloodSt = useApi(() => http.get('/hydro/flood/overview').catch(() => null), [ver])
  const floodWlSt = useApi(() => http.get('/drainage/flood/waterlog').catch(() => null), [ver])
  const drDispSt = useApi(() => http.get('/drainage/dispatch/overview').catch(() => null), [ver])
  const repSt = useApi(() => ck.twinReplay(72), [ver]), rep = repSt.data
  const evSt = useApi(() => ck.twinEvents(), [ver]), evts = evSt.data?.events
  const iotD = iotPick(useApi(() => fetchIotOnline(), [ver]).data, 'drainage')

  const [on, setOn] = useState(DEF_ON)
  const [fourDomain, setFourDomain] = useState('drain')
  const [view, setView] = useState(null)
  const [pts, setPts] = useState({})
  const [geo, setGeo] = useState(null)
  const [loadingL, setLoadingL] = useState(false)
  const [loadingP, setLoadingP] = useState(false)
  const [layerErr, setLayerErr] = useState(null)
  const [sel, setSel] = useState(null)
  const [plantHL, setPlantHL] = useState(null)
  const [frame, setFrame] = useState(null)
  const [playing, setPlaying] = useState(false)
  const [speed, setSpeed] = useState(1)
  const [mapView, setMapView] = useState('gis')
  const [mapM, setMapM] = useState(null)
  const [legendOpen, setLegendOpen] = useState(false)

  const onMap = useCallback(next => setMapM(next), [])
  const m = mapM || {}
  const { map, ml, ready } = m
  const lowRef = useRef(false); lowRef.current = m.lowEnd
  const sumRef = useRef(null); sumRef.current = sum
  const repRef = useRef(null); repRef.current = rep
  const rawRef = useRef(null); rawRef.current = rawSt.data
  const resRef = useRef(null); resRef.current = hydResSt.data
  const geoCtl = useRef(null)
  const evRef = useRef(null); evRef.current = evts
  const landmarkRef = useRef(null)
  const cityStyleRef = useRef(null)

  const clearSelection = useCallback(() => {
    setSel(null)
    setPlantHL(null)
  }, [])

  const select = useCallback((type, data) => {
    setSel({ type, data })
    if (type !== 'plant') setPlantHL(null)
  }, [])

  const pickPlant = useCallback(p => {
    if (!p) return
    setSel({ type: 'plant', data: p })
    ck.twinPlant(p.id).then(d => setPlantHL({ ...d, geo: p })).catch(e => setPlantHL({ error: e.message, geo: p }))
  }, [])
  const pickRef = useRef(); pickRef.current = pickPlant

  // Esc 收起中央浮层
  useEffect(() => {
    if (!sel) return undefined
    const onKey = e => { if (e.key === 'Escape') clearSelection() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [sel, clearSelection])

  // ---------- 图层只建一次 ----------
  useEffect(() => {
    if (!ready || !map || !ml) return
    cityStyleRef.current = applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'ck-city-3d', { items: [], lowEnd: m.lowEnd })
    addPolygonLayer(map, 'zhalo', { data: EMPTY_FC, fillColor: ['get', 'color'], fillOpacity: 0.12, lineColor: ['get', 'color'], lineWidth: 0.6 })
    addExtrusionLayer(map, 'zones', { data: EMPTY_FC, heightProp: 'h', scale: ZONE_H_SCALE, color: ['get', 'color'], opacity: 0.7 })
    const net = addLineLayer(map, 'net', { data: EMPTY_FC, flow: true })
    POINT_LAYERS.forEach(k => addPointLayer(map, PT_PREFIX + k, {
      data: EMPTY_FC, color: ['get', '_fc'], radius: ['get', '_r'], strokeColor: ['get', '_sc'], strokeWidth: 1, opacity: 0.9,
    }))
    addPointLayer(map, 'four-sources', { data: EMPTY_FC, color: '#58b9ff', radius: 6.5, strokeColor: '#e0f7ff', strokeWidth: 1.5, opacity: 0.92 })
    addPointLayer(map, 'four-supplants', { data: EMPTY_FC, color: '#2dd4bf', radius: 6.5, strokeColor: '#e0f7ff', strokeWidth: 1.5, opacity: 0.92 })
    addPointLayer(map, 'four-reservoirs', { data: EMPTY_FC, color: '#60a5fa', radius: 7, strokeColor: '#f0f9ff', strokeWidth: 1.5, opacity: 0.92 })
    addExtrusionLayer(map, 'plants-3d', { data: EMPTY_FC, heightProp: 'h', scale: PLANT_H_SCALE, color: '#3ff2ff', opacity: 0.18 })
    addPointLayer(map, 'plants', {
      data: EMPTY_FC, color: '#3ff2ff', radius: ['get', 'r'], opacity: 0.85,
      strokeColor: ['case', ['==', ['get', 'act'], 1], '#ffffff', '#3ff2ff'], strokeWidth: 2,
    })
    addPolygonLayer(map, 'hlz', { data: EMPTY_FC, fillColor: '#3ff2ff', fillOpacity: 0.06, lineColor: '#3ff2ff', lineWidth: 2 })
    addLineLayer(map, 'hl', { data: EMPTY_FC, flow: false, colors: { WS: '#3ff2ff', YS: '#3ff2ff', HL: '#3ff2ff' }, opacity: 1.1, widthStops: [[0, 2.4], [1200, 3.5], [2000, 5]] })
    addPointLayer(map, 'rp-warn', { data: EMPTY_FC, color: '#ffc53d', radius: 5, strokeColor: '#ffc53d', strokeWidth: 1, opacity: 0.8 })
    addPointLayer(map, 'rp-halo', { data: EMPTY_FC, color: '#ff4d4f', radius: 12, strokeColor: '#ff4d4f', strokeWidth: 2, opacity: 0 })
    addPointLayer(map, 'rp-over', { data: EMPTY_FC, color: '#ff4d4f', radius: 6, strokeColor: '#ffffff', strokeWidth: 1, opacity: 0.95 })
    addPointLayer(map, 'ev', { data: EMPTY_FC, color: ['get', 'color'], radius: 7, strokeColor: '#ffffff', strokeWidth: 1.5, opacity: 0.95 })
    map.setPaintProperty('rp-halo', 'circle-stroke-opacity', 0.8)

    const stopFlow = startFlow(map, net.flowId, { enabled: () => !lowRef.current })
    const ptIds = POINT_LAYERS.map(k => PT_PREFIX + k)
    const hitLayers = ['ev', 'rp-over', 'rp-warn', ...ptIds, 'plants', 'four-sources', 'four-supplants', 'four-reservoirs', 'zones', 'net-base']
    const off = bindInteraction(map, ml, hitLayers, {
      tip: f => {
        const p = f.properties, id = f.layer.id
        if (id === 'ev') {
          const e = (evRef.current || []).find(x => String(x.id) === String(p.id))
          return e ? `<b>${escapeHtml(e.title)}</b><br/>${escapeHtml(e.plantName || '')} · ${escapeHtml(e.location || '')}` : null
        }
        if (id === 'plants') return `<b>${escapeHtml(p.shortName || p.name)}</b>（污水厂）<br/>规模 ${escapeHtml(p.capacity)} 万m³/d`
        if (id === 'four-sources') return `<b>${escapeHtml(p.name)}</b>（原水水源）`
        if (id === 'four-supplants') return `<b>${escapeHtml(p.name)}</b>（净水厂）<br/>规模 ${escapeHtml(p.capacity ?? '--')} 万m³/d`
        if (id === 'four-reservoirs') return `<b>${escapeHtml(p.name)}</b>（水库）<br/>水位 ${escapeHtml(fmt(p.level, 2))} m · ${escapeHtml(p.state || '')}`
        if (id === 'zones') return `<b>${escapeHtml(p.name)}</b>（片区）<br/>风险 ${escapeHtml(p.grade)} · 热力 ${escapeHtml(fmt(p.h, 0))}`
        if (id === 'net-base') return `<b>${p.kind === 'YS' ? '雨水管' : p.kind === 'WS' ? '污水管' : '合流管'}</b> DN${escapeHtml(p.d)}`
        if (id === 'rp-over' || id === 'rp-warn') {
          const q = repRef.current?.points?.[+p.i]
          return q ? `<b>${escapeHtml(q.name)}</b>（${id === 'rp-over' ? '超限' : '预警'}）` : null
        }
        const k = id.slice(PT_PREFIX.length)
        return `<b>${escapeHtml(p.name)}</b>（${LAYER_N[k] || k}）`
      },
      onClick: (f, lngLat) => {
        const p = f.properties, id = f.layer.id
        if (id === 'ev') { const e = (evRef.current || []).find(x => String(x.id) === String(p.id)); if (e) select('event', e) }
        else if (id === 'plants') { const pl = sumRef.current?.plants?.find(x => String(x.id) === String(p.id)); if (pl) pickRef.current(pl) }
        else if (id === 'four-sources') { const src = rawRef.current?.sources?.find(x => String(x.id) === String(p.id)); if (src) select('source', src) }
        else if (id === 'four-supplants') { const sp = rawRef.current?.plants?.find(x => String(x.id) === String(p.id)); if (sp) select('water_plant', sp) }
        else if (id === 'four-reservoirs') { const res = resRef.current?.reservoirs?.find(x => String(x.id) === String(p.id)); if (res) select('reservoir', res) }
        else if (id === 'zones') { const z = sumRef.current?.zones?.find(x => String(x.id) === String(p.id)); if (z) select('zone', z) }
        else if (id === 'net-base') select('pipe', { id: p.id, kind: p.kind, d: p.d, risk: p.risk, lat: lngLat.lat, lng: lngLat.lng })
        else if (id === 'rp-over' || id === 'rp-warn') { const q = repRef.current?.points?.[+p.i]; if (q) select('rp', q) }
        else select(id.slice(PT_PREFIX.length), p)
      },
    })

    const away = e => {
      const existing = hitLayers.filter(lid => map.getLayer(lid))
      if (!existing.length || !map.queryRenderedFeatures(e.point, { layers: existing }).length) {
        clearSelection()
      }
    }
    map.on('click', away)

    return () => {
      stopFlow(); off(); map.off('click', away)
      landmarkRef.current?.remove?.(); cityStyleRef.current?.remove?.()
      landmarkRef.current = null; cityStyleRef.current = null
    }
  }, [ready, map, ml, select, clearSelection])

  // ---------- 组织切换 / 首次载入 ----------
  useEffect(() => {
    if (!ready || !map || !sum) return
    const all = [...(sum.plants || []).map(p => [p.lng, p.lat]), ...(sum.zones || []).map(z => [z.lng, z.lat])].filter(p => p[0] && p[1])
    if (all.length) m.fitPoints?.(all, { pad: MAP_PAD, maxZoom: 13 })
    clearSelection()
    // eslint-disable-next-line
  }, [ready, map, sum])

  // ---------- 四水点位图层数据同步 ----------
  useEffect(() => {
    if (!ready || !map) return
    const sources = (rawSt.data?.sources || []).filter(x => x.lng && x.lat)
    const supPlants = (rawSt.data?.plants || []).filter(x => x.lng && x.lat)
    const reservoirs = (hydResSt.data?.reservoirs || []).filter(x => x.lng && x.lat)
    setData(map, 'four-sources', fc(sources.map(x => pointFeature(Number(x.lng), Number(x.lat), { id: x.id, name: x.name }))))
    setData(map, 'four-supplants', fc(supPlants.map(x => pointFeature(Number(x.lng), Number(x.lat), { id: x.id, name: x.name, capacity: x.capacity }))))
    setData(map, 'four-reservoirs', fc(reservoirs.map(x => pointFeature(Number(x.lng), Number(x.lat), { id: x.id, name: x.name, level: x.level, state: x.state }))))
  }, [ready, map, rawSt.data, hydResSt.data])

  // ---------- 厂站柱 + 片区热力柱 ----------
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

  // ---------- 图层显隐 ----------
  useEffect(() => {
    if (!ready || !map) return
    setVisible(map, 'four-sources', !!on.source)
    setVisible(map, 'four-supplants', !!on.supPlant)
    setVisible(map, 'four-reservoirs', !!on.reservoir)
    setVisible(map, ZONE_VIS, !!on.zone)
    setVisible(map, PLANT_VIS, !!on.plant)
    setVisible(map, ['net-base', 'net-flow'], !!(on.WS || on.YS))
    POINT_LAYERS.forEach(k => setVisible(map, PT_PREFIX + k, !!on[k]))
    setVisible(map, ['rp-warn', 'rp-halo', 'rp-over'], !!on.replay)
    setVisible(map, 'ev', !!on.event)
  }, [ready, map, on])

  // ---------- 视窗点要素 / 管网 ----------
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

  // ---------- 选厂 / 选片区高亮 ----------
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
  const lastF = useMemo(() => {
    const f = rep?.frames || []
    for (let i = f.length - 1; i >= 0; i--) if (f[i].level > 0 || f[i].over.length || f[i].warn.length) return i
    return f.length - 1
  }, [rep])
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
  useEffect(() => { if (nF) setFrame(lastF) }, [rep, nF, lastF])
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
    yAxis: [{ type: 'value', axisLabel: { fontSize: 10 } }, { type: 'value', splitLine: { show: false }, minInterval: 1, axisLabel: { fontSize: 10 } }],
    series: [
      {
        name: '平均降雨(mm)', type: 'bar', barWidth: '60%', itemStyle: { color: '#69b1ff' }, data: rep.frames.map(f => f.rain),
        markLine: frame == null ? undefined : { symbol: 'none', silent: true, animation: false, lineStyle: { color: '#3ff2ff', width: 2 }, label: { show: false }, data: [{ xAxis: frame }] },
      },
      { name: '超限监测点', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', lineStyle: { color: '#ff4d4f', width: 2 }, itemStyle: { color: '#ff4d4f' }, areaStyle: { color: 'rgba(255,77,79,.12)' }, data: rep.frames.map(f => f.over.length) },
      { name: '预警(≥80%)', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', lineStyle: { color: '#ffc53d', width: 1.5 }, itemStyle: { color: '#ffc53d' }, data: rep.frames.map(f => f.warn.length) },
    ],
  }, [rep, frame])
  const onTl = useCallback(p => { if (p?.dataIndex != null) { setPlaying(false); setFrame(p.dataIndex) } }, [])

  // ---------- 四水统筹指标计算（严守实测/缺测口径）----------
  const s = sum?.counts || {}
  const onl = iotD || (s.monitor ? { online: s.online, devices: s.monitor, rate: s.online / s.monitor * 100 } : null)
  const zones = sum?.zones || []
  const hi = zones.filter(z => z.grade === '高')
  const zoneById = useMemo(() => Object.fromEntries(zones.map(z => [z.id, z])), [zones])
  const pipeKm = k => sum?.counts?.pipes?.[k]?.km
  const totalDrainPipeKm = num(pipeKm('WS')) != null || num(pipeKm('YS')) != null
    ? (num(pipeKm('WS')) ?? 0) + (num(pipeKm('YS')) ?? 0) : null

  const rawSources = rawSt.data?.sources || []
  const rawIntakeSum = sumNums(rawSources.map(x => x.intakeM3h))
  const supKpi = supplySt.data?.kpi || {}
  const supT25 = supT25St.data || {}
  const supQualKpi = supQualSt.data?.kpi || {}
  const rblPct = num(supT25.cjj92?.rblPct)
  const supQualRate = (num(supQualKpi.known) ?? 0) > 0
    ? num(supQualKpi.rate) : ((num(supKpi.qualityKnown) ?? 0) > 0 ? num(supKpi.qualityRate) : null)

  const hydRes = hydResSt.data
  const hydKpi = hydRes?.kpi || {}
  const hydRate = hydRes?.quality && hydRes.quality !== 'missing' ? num(hydKpi.rate) : null
  const hydOverLimit = hydRes?.quality && hydRes.quality !== 'missing' ? num(hydKpi.overLimit) : null
  const hydUnitsOn = hydRes?.quality && hydRes.quality !== 'missing' ? num(hydKpi.unitsOn) : null
  const hydUnitsTot = hydRes?.quality && hydRes.quality !== 'missing' ? num(hydKpi.units) : null
  const hydRain24 = hydFloodSt.data?.h24?.quality && hydFloodSt.data.h24.quality !== 'missing' ? num(hydFloodSt.data.h24.mm) : null

  const floodAss = floodWlSt.data?.summary?.assessment || {}
  const hasMeasuredFlood = floodAss.source === 'measured' && (num(floodAss.eligiblePoints) ?? 0) > 0
  const floodRiskCount = hasMeasuredFlood ? (num(floodAss.red) ?? 0) + (num(floodAss.yellow) ?? 0) : null
  const drCsoRisk = num(drDispSt.data?.cso?.risk)

  const extraCounts = {
    sources: rawSources.length || null,
    supPlants: rawSt.data?.plants?.length || null,
    reservoirs: hydRes?.reservoirs?.length || null,
  }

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

  const focusDomain = domainKey => {
    setFourDomain(domainKey)
    const pool = domainKey === 'raw' ? rawSources
      : domainKey === 'supply' ? (rawSt.data?.plants || [])
        : domainKey === 'hydro' ? (hydRes?.reservoirs || [])
          : (sum?.plants || [])
    const coords = pool.filter(p => num(p.lng) != null && num(p.lat) != null).map(p => [Number(p.lng), Number(p.lat)])
    if (coords.length && mapView === 'gis') m.fitPoints?.(coords, { pad: MAP_PAD, maxZoom: 13 })
    if (domainKey === 'raw') setOn(o => ({ ...o, source: 1, supPlant: 1 }))
    else if (domainKey === 'supply') setOn(o => ({ ...o, source: 1, supPlant: 1, river: 1 }))
    else if (domainKey === 'hydro') setOn(o => ({ ...o, reservoir: 1, river: 1, zone: 1 }))
    else setOn(o => ({ ...o, plant: 1, WS: 1, pump: 1, storage: 1, zone: 1 }))
  }

  const focusHub = (domainKey, item) => {
    if (!item) return
    if (domainKey === 'drain') {
      if (item.grade) { flyZone(item); return }
      pickPlant(item)
      return
    }
    if (domainKey === 'raw') select('source', item)
    else if (domainKey === 'supply') select('water_plant', item)
    else if (domainKey === 'hydro') select('reservoir', item)
    if (mapView === 'gis' && num(item.lng) != null && num(item.lat) != null) {
      if (m.flyTo) m.flyTo([Number(item.lng), Number(item.lat)], 13.5)
      else m.map?.flyTo?.({ center: [Number(item.lng), Number(item.lat)], zoom: 13.5 })
    }
  }

  const domainCards = [
    {
      key: 'raw', label: '原水',
      primary: rawIntakeSum != null ? `${fmt(rawIntakeSum, 0)} m³/h` : `${rawSources.length || '--'} 处水源`,
      sub: `泵站 ${rawSt.data?.rawPumps?.length ?? '--'} 座 · 取水 ${rawIntakeSum != null ? '在线' : '缺测'}`,
    },
    {
      key: 'supply', label: '供水',
      primary: num(supKpi.supplyY) != null ? `${fmt(supKpi.supplyY, 1)} 万m³` : `${supKpi.plants ?? '--'} 座水厂`,
      sub: `水质 ${supQualRate != null ? fmt(supQualRate, 1) + '%' : '缺测'} · RBL ${rblPct != null ? fmt(rblPct, 1) + '%' : '缺测'}`,
    },
    {
      key: 'drain', label: '排水',
      primary: `${s.plant ?? '--'} 座厂 / ${totalDrainPipeKm != null ? fmt(totalDrainPipeKm, 0) : '--'} km`,
      sub: `积水 ${floodRiskCount != null ? floodRiskCount + ' 处' : '缺测'} · CSO ${drCsoRisk ?? '--'}`,
    },
    {
      key: 'hydro', label: '水利',
      primary: hydRate != null ? `蓄水 ${fmt(hydRate, 1)}%` : `${hydKpi.reservoirs ?? '--'} 座水库`,
      sub: `超汛 ${hydOverLimit ?? '--'} · 闸泵 ${hydUnitsTot > 0 ? `${hydUnitsOn ?? 0}/${hydUnitsTot}` : '缺测'}`,
    },
  ]

  const activeHubs = useMemo(() => {
    if (fourDomain === 'raw') return rawSources.slice(0, 4)
    if (fourDomain === 'supply') return (rawSt.data?.plants || []).slice(0, 4)
    if (fourDomain === 'hydro') return (hydRes?.reservoirs || []).slice(0, 4)
    return (sum?.plants || []).slice(0, 4)
  }, [fourDomain, rawSources, rawSt.data, hydRes, sum])

  const activePreset = useMemo(() => SCENE_PRESETS.find(p => LAYERS.every(l => !!on[l.k] === !!p.on[l.k]))?.key || '', [on])
  const errBox = t => <div className='hud-empty' style={{ color: 'var(--hud-danger)' }}>{t}</div>
  const total = POINT_LAYERS.reduce((a, k) => a + (pts[k]?.length || 0), 0) + (geo?.lines?.length || 0)

  const fourWaterPanel = (
    <HudPanel
      title="四水统筹态势"
      icon="wave"
      flex={1.15}
      bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 7, overflow: 'auto' }}
      ext={<CaliberPopover label="口径" title="四水统筹指标口径" width={330}>
        <p><b>原水 / 供水：</b>水量与余氯/浊度仅统计有效实测；CJJ 92 修正漏损率 RBL 缺测时不回填 NRW。</p>
        <p><b>排水 / 水利：</b>实时积水仅计在线物联网点；水库与闸泵运行按水利防汛口径展示，缺测项标注「缺测」。</p>
      </CaliberPopover>}
    >
      <div className="ck-fw-grid" role="tablist" aria-label="四水统筹切换">
        {domainCards.map(item => (
          <button
            key={item.key}
            type="button"
            role="tab"
            aria-selected={fourDomain === item.key}
            className={'ck-fw-card' + (fourDomain === item.key ? ' on' : '')}
            onClick={() => focusDomain(item.key)}
          >
            <div className="ck-fw-top">
              <i style={{ background: FOUR_DOMAINS.find(d => d.key === item.key)?.color }} />
              <span>{item.label}</span>
            </div>
            <b className="ck-num">{item.primary}</b>
            <small>{item.sub}</small>
          </button>
        ))}
      </div>
      <div className="ck-fw-hubs">
        <span>{FOUR_DOMAINS.find(d => d.key === fourDomain)?.label}枢纽</span>
        {activeHubs.length ? activeHubs.map(item => (
          <button key={item.id} type="button" className="ck-fw-hub" onClick={() => focusHub(fourDomain, item)}>
            {item.shortName || item.name}
          </button>
        )) : <small>当前范围暂无枢纽</small>}
      </div>
    </HudPanel>
  )

  const left = <>
    {fourWaterPanel}
    <HudPanel title="孪生图层" icon="layers" flex={1.08} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6, overflow: 'hidden' }}>
      <div className="ck-scene-presets" role="group" aria-label="孪生场景预设">
        {SCENE_PRESETS.map(p => (
          <button
            key={p.key}
            type="button"
            className={'ck-scene-btn' + (activePreset === p.key ? ' on' : '')}
            aria-pressed={activePreset === p.key}
            onClick={() => setOn({ ...p.on })}
          >
            {p.label}
          </button>
        ))}
      </div>
      {sumSt.error ? errBox('加载失败：' + sumSt.error) : !sum ? <div className='hud-skel' style={{ height: 140 }} /> : (
        <div className="ck-tree ck-tree-compact">
          {[...new Set(LAYERS.map(l => l.g))].map(g => (
            <div key={g} className="ck-tree-g">
              <div className="gt">{g}</div>
              <div className="ck-tree-2col">
                {LAYERS.filter(l => l.g === g).map(l => (
                  <label key={l.k} className={'ck-tree-i' + (on[l.k] ? ' on' : '')}>
                    <input type="checkbox" checked={!!on[l.k]} onChange={() => setOn(o => ({ ...o, [l.k]: o[l.k] ? 0 : 1 }))} />
                    <i className={l.line ? 'ln' : ''} style={{ background: l.c }} />
                    <span>{l.n}</span>
                    <b>{l.k === 'event' ? (evts ? evts.length : '') : cntText(l, s, extraCounts)}</b>
                  </label>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}
    </HudPanel>
    <HudPanel title="片区热力风险排行" icon="cloudRain" flex={0.92}>
      {sel?.type === 'zone' && sel.data && (
        <div className='ck-zone-focus' role='status'>
          <span>已聚焦：<b>{sel.data.name}</b></span>
          <span>{fmt(sel.data.score, 1)} 分 · {sel.data.grade}风险</span>
        </div>
      )}
      <HudRankBar
        items={sum ? zones.slice(0, 6).map(z => ({ id: z.id, name: z.name, v: z.score, c: heatCls(z.heat) })) : null}
        n={1}
        limit={6}
        empty='暂无片区'
        onItem={x => zoneById[x.id] && flyZone(zoneById[x.id])}
      />
    </HudPanel>
  </>

  const right = (
    <Detail
      sel={sel}
      sum={sum}
      hi={hi}
      plantHL={plantHL}
      fr={fr}
      onl={onl}
      supKpi={supKpi}
      rblPct={rblPct}
      hydKpi={hydKpi}
      hydRain24={hydRain24}
      floodRiskCount={floodRiskCount}
      onClear={clearSelection}
    />
  )

  return <HudStage bg={mapView === 'gis' ? <CityGisMap onMapReady={onMap} onViewport={setView} controlRight={COL_W + 40} controlBottom={244} /> : null}>
    <div className="ck-gis-tune" style={{ position: 'absolute', inset: 0, pointerEvents: 'none' }}>
      <div className="ck-city-copilot-safe" aria-hidden="true" />
      <div className='ck-view-switch' role='tablist' aria-label='城市全息视图切换' style={{ top: KPI_H + 6 }}>
        <button type='button' role='tab' aria-selected={mapView === 'gis'} className={mapView === 'gis' ? 'on' : ''} onClick={() => setMapView('gis')}>
          <Icon n="map" s={14} />GIS 孪生视图
        </button>
        <button type='button' role='tab' aria-selected={mapView === 'sandtable'} className={mapView === 'sandtable' ? 'on' : ''} onClick={() => setMapView('sandtable')}>
          <Icon n="box" s={14} />3D 城市沙盘
        </button>
      </div>

      {mapView === 'sandtable' && <div className='pro-city-dock'>{fourWaterPanel}</div>}
      {mapView === 'sandtable' && (
        <div style={{ position: 'fixed', top: 122, left: 370, right: 16, bottom: 68, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)', pointerEvents: 'auto' }}>
          <Suspense fallback={<div className='loading'>城市三维沙盘加载中…</div>}>
            <CitySandtable3D
              plants={sum?.plants}
              zones={sum?.zones}
              events={evts}
              replay={rep}
              selectedPlantId={sel?.type === 'plant' ? sel.data?.id : null}
              onSelectPlant={pickPlant}
            />
          </Suspense>
        </div>
      )}

      {mapView === 'gis' && (
        <div className='ck-ov-kpis'>
          <HudKpis>
            <HudKpi kind='dual' k='污水厂 / 净水厂' icon='factory' sv={[{ k: '污水厂', v: s.plant, unit: '座', n: 0 }, { k: '净水厂', v: supKpi.plants, unit: '座', n: 0 }]} />
            <HudKpi kind='dual' k='排水管网' icon='pipe' sv={[{ k: '污水管', v: pipeKm('WS'), unit: 'km', n: 0 }, { k: '雨水管', v: pipeKm('YS'), unit: 'km', n: 0 }]} />
            <HudKpi kind='dual' k='供水保障 / RBL' icon='drop' sv={[{ k: '昨日供水', v: num(supKpi.supplyY), unit: '万m³', n: 1 }, { k: '漏损 RBL', v: rblPct, unit: '%', n: 1 }]} />
            <HudKpi kind='gauge' k='监测点在线' icon='activity' v={onl?.online} n={0} unit='个'
              pct={onl ? onl.rate : 0} sub={onl ? `共 ${fmt(onl.devices, 0)} 个 · ${fmt(onl.rate, 1)}%` : '在线状态缺测'} />
            <HudKpi k='高风险片区 / 积水' icon='alert' v={sum ? hi.length : null} n={0} unit='个' glow={hi.length ? 'danger' : null}
              color={hi.length ? 'var(--hud-danger)' : undefined}
              sub={`共 ${zones.length} 片区 · 实测积水 ${floodRiskCount != null ? floodRiskCount + ' 处' : '缺测'}`} />
          </HudKpis>
        </div>
      )}

      {mapView === 'gis' && <HudCols top={KPI_H + GAP} width={COL_W} left={left} right={right} />}

      {mapView === 'gis' && (
        <div className="ck-float ck-gis-legend" style={{ top: KPI_H + GAP + 4, left: COL_W + 16 }}>
          <div className="ck-gis-bar-row">
            <button type="button" className={legendOpen ? 'on' : ''} aria-expanded={legendOpen} onClick={() => setLegendOpen(open => !open)}>
              {legendOpen ? '收起图例' : '图例'}
            </button>
            <span className="ck-gis-mini-stat">
              要素 <b>{fmt(total, 0)}</b>
              {(loadingL || loadingP) && ' · 加载中'}
              {layerErr && <em className="er"> · 异常</em>}
            </span>
          </div>
          {legendOpen && (
            <div className="ck-gis-legend-pop" role="list">
              {LAYERS.map(layer => <span key={layer.k}><i style={{ background: layer.c }} />{layer.n}</span>)}
            </div>
          )}
        </div>
      )}

      {/* 地图/沙盘点击节点触发的中央安全区悬浮卡（避开左右栏与顶底控件） */}
      {sel && (
        <NodeFocusFloat
          sel={sel}
          plantHL={plantHL}
          sandtable={mapView === 'sandtable'}
          onClose={clearSelection}
        />
      )}

      {/* 底部 72h 回放：位于两列之间、AI 提问条上方 */}
      {mapView === 'gis' && (
        <div className='ck-float ck-city-timeline ck-city-bottom-control' style={{ left: COL_W + 20, right: COL_W + 64, bottom: TL_BOTTOM, height: TL_H }}>
          <HudPanel style={{ height: '100%' }} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 6, overflow: 'hidden', padding: '8px 12px' }}>
            <div className='ck-tl-ctl'>
              <button type='button' className='hud-btn sm' onClick={() => setPlaying(p => !p)} disabled={!nF}>
                <Icon n={playing ? 'pause' : 'play'} s={13} />{playing ? '暂停' : '播放'}
              </button>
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
              <div className='ck-tl-t'>时刻<b>{fr?.t || '--'}</b></div>
              <div className='ck-tl-t'>超限 / 预警<b><em style={{ color: 'var(--hud-danger)' }}>{fr ? fr.over.length : '--'}</em> / <em style={{ color: 'var(--hud-warn)' }}>{fr ? fr.warn.length : '--'}</em></b></div>
              <div className='ck-tl-t'>雨量 · 液位<b>{fr ? `${fmt(fr.rain, 1)} mm · ${fmt(fr.level * 100, 0)}%` : '--'}</b></div>
              <input type='range' className='ck-range' min={0} max={Math.max(0, nF - 1)} value={frame ?? 0} onChange={e => { setPlaying(false); setFrame(+e.target.value) }} />
            </div>
            {repSt.error ? errBox('回放加载失败：' + repSt.error) : !rep ? <div className='hud-skel' style={{ flex: 1 }} /> :
              !nF ? <div className='hud-empty'>近 72 小时无监测数据</div> : <HudChart option={tlOpt} onClick={onTl} />}
          </HudPanel>
        </div>
      )}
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

// ---------- 中央清晰安全区节点浮层卡 ----------
function NodeFocusFloat({ sel, plantHL, sandtable, onClose }) {
  const { type, data: d } = sel
  const titleMap = {
    plant: '污水厂工况',
    zone: '汇水片区',
    source: '原水水源',
    water_plant: '净水厂工况',
    reservoir: '水库调度',
    event: '关联事件',
    pipe: '排水管段',
    pump: '排水泵站',
    storage: '调蓄池',
    outfall: '排水排口',
    rural: '农污站点',
    river: '河道断面',
    monitor: '监测点位',
    rp: '回放超限点',
    household: '重点排水户',
  }

  let kvItems = []
  let note = ''
  if (type === 'plant') {
    const h = plantHL?.geo?.id === d.id ? plantHL : null
    const lt = h?.latest || {}
    const inf = num(lt.inflow)
    const capH = num(d.capacity) ? Number(d.capacity) * 10000 / 24 : null
    const loadPct = inf != null && capH ? inf / capH * 100 : null
    kvItems = [
      { k: '设计规模', v: d.capacity, unit: '万m³/d', n: 1 },
      { k: '实时进水', v: inf, unit: 'm³/h', n: 0 },
      { k: '运行负荷', v: loadPct, unit: '%', n: 1 },
      { k: '出水 COD', v: num(lt.cod_out), unit: 'mg/L', n: 1 },
      { k: '出水氨氮', v: num(lt.nh3_out), unit: 'mg/L', n: 2 },
      { k: '出水 TN/TP', v: num(lt.tn_out) != null ? `${fmt(lt.tn_out, 1)}/${fmt(lt.tp_out, 2)}` : null, unit: 'mg/L' },
    ]
    note = h && !h.error
      ? `工艺 ${d.process || '--'} · 联动 ${h.zones?.length ?? 0} 片区 / ${h.pumps?.length ?? 0} 泵站 · 未关闭预警 ${h.stats?.openAlarms ?? 0} 条`
      : `所在区域：${d.district || '--'} · 工艺：${d.process || '--'}`
  } else if (type === 'zone') {
    kvItems = [
      { k: '风险评分', v: num(d.score), unit: '分', n: 1, color: heatC(d.heat) },
      { k: '内涝热力', v: num(d.heat), n: 0 },
      { k: '72h 液位峰值', v: num(d.levelPeak) != null ? Number(d.levelPeak) * 100 : null, unit: '%', n: 0 },
    ]
    note = `所属污水厂：${d.plantName || '--'} · 高风险管段 ${fmt(d.highRisk, 0)}/${fmt(d.segments, 0)} 段`
  } else if (type === 'source') {
    kvItems = [
      { k: '取水流量', v: num(d.intakeM3h), unit: 'm³/h', n: 0 },
      { k: '水源水位', v: num(d.level), unit: 'm', n: 2 },
      { k: '原水浊度', v: num(d.turb), unit: 'NTU', n: 2 },
    ]
    note = `水质类别：${d.waterClass ? d.waterClass + '类' : '缺测'} · 年许可 ${d.annualQuotaWanM3 != null ? fmt(d.annualQuotaWanM3, 0) + ' 万m³' : '--'}`
  } else if (type === 'water_plant') {
    const capH = num(d.capacity) ? Number(d.capacity) * 10000 / 24 : null
    const out = num(d.output)
    const loadPct = out != null && capH ? out / capH * 100 : null
    kvItems = [
      { k: '设计规模', v: num(d.capacity), unit: '万m³/d', n: 1 },
      { k: '出厂流量', v: out, unit: 'm³/h', n: 0 },
      { k: '制水负荷', v: loadPct, unit: '%', n: 1 },
    ]
    note = `出厂浊度 ${num(d.outTurb) != null ? fmt(d.outTurb, 2) + ' NTU' : '缺测'} · 余氯 ${num(d.outCl) != null ? fmt(d.outCl, 2) + ' mg/L' : '缺测'}`
  } else if (type === 'reservoir') {
    const margin = num(d.gap) != null ? -Number(d.gap) : null
    kvItems = [
      { k: '当前水位', v: num(d.level), unit: 'm', n: 2 },
      { k: '汛限裕度', v: margin, unit: 'm', n: 2, color: margin != null && margin < 0 ? 'var(--hud-danger)' : 'var(--hud-ok)' },
      { k: '蓄水率', v: num(d.rate), unit: '%', n: 1 },
    ]
    note = `规模：${d.scale || '--'} · 入库 ${fmt(d.inflow, 1)} / 出库 ${fmt(d.outflow, 1)} m³/s · ${d.state || '--'}`
  } else if (type === 'pump' || type === 'storage') {
    kvItems = [
      { k: '运行状态', v: ST_N[d.status] || d.status || '--' },
      { k: '设施类型', v: PUMP_N[d.kind] || d.kind || '--' },
      { k: '设计规模', v: num(d.x), unit: 'm³/h', n: 0 },
    ]
  } else if (type === 'pipe') {
    kvItems = [
      { k: '管网类型', v: d.kind === 'YS' ? '雨水管' : d.kind === 'WS' ? '污水管' : '合流管' },
      { k: '管径', v: `DN${d.d}` },
      { k: '风险评分', v: num(d.risk), n: 1, color: heatC(d.risk) },
    ]
  } else if (type === 'event') {
    note = `${d.plantName || ''} · ${d.location || '--'} · ${d.desc || ''}`
  } else {
    kvItems = [
      { k: '最新监测值', v: num(d.x), n: 2 },
      { k: '状态', v: ST_N[d.status] || d.status || '--' },
    ]
  }

  return (
    <section
      className={'ck-city-node-float' + (sandtable ? ' is-sandtable' : '')}
      role="dialog"
      aria-label="节点水力与水质聚焦详情"
    >
      <div className="ck-city-float-head">
        <div className="ck-city-float-title">
          <HudTag c="cyan">{titleMap[type] || '节点详情'}</HudTag>
          <b>{d.name || d.title || `管段 #${d.id}`}</b>
        </div>
        <button type="button" className="ck-x" onClick={onClose} aria-label="关闭节点浮层" title="关闭（Esc）">
          <Icon n="x" s={14} />
        </button>
      </div>
      {kvItems.length > 0 && <HudKv cols={3} items={kvItems} />}
      {note && <div className="ck-city-float-note">{note}</div>}
    </section>
  )
}

// ---------- 右侧详情（A 范式右栏） ----------
const F = ({ k, children }) => <div className='ck-f'><span>{k}</span><b>{children}</b></div>
function DP({ title, icon, sub, children, ai, onClose }) {
  return <HudPanel title={title} icon={icon} ai={ai} flex={1}
    ext={<>{sub && <span>{sub}</span>}{onClose && <span className='ck-x' onClick={onClose} title='关闭'><Icon n='x' s={14} /></span>}</>}>{children}</HudPanel>
}

function Detail({ sel, sum, hi, plantHL, fr, onl, supKpi, rblPct, hydKpi, hydRain24, floodRiskCount, onClear }) {
  if (!sel) {
    if (!sum) return <DP title='四水运行研判' icon='map'><div className='hud-skel' style={{ height: 160 }} /></DP>
    const z = sum.zones
    const top = z.slice(0, 3)
    const conf = onl ? Math.min(0.92, 0.55 + 0.4 * onl.rate / 100) : 0.5
    const over = fr?.over?.length
    return <DP title='四水运行研判' icon='map'>
      <HudKv cols={2} items={[
        { k: '汇水片区', v: z.length, unit: '个', n: 0 },
        { k: `超限点 ${fr ? fr.t.slice(6) : ''}`, v: over, unit: '个', n: 0, color: over ? 'var(--hud-danger)' : undefined },
        { k: '供水 / RBL', v: `${num(supKpi?.supplyY) != null ? fmt(supKpi.supplyY, 1) + '万' : '缺测'} / ${rblPct != null ? fmt(rblPct, 1) + '%' : '缺测'}` },
        { k: '水库 / 降雨', v: hydKpi?.reservoirs ? `${hydKpi.reservoirs}座 · ${hydRain24 != null ? fmt(hydRain24, 1) + 'mm' : '雨缺测'}` : '--' },
      ]} />
      {z.length ? (
        <HudAiCard
          title='全城内涝与四水风险研判'
          conf={conf}
          style={{ marginTop: 10 }}
          conclusion={`${top.map(x => x.name).join('、')} 排水负荷相对偏高，${hi.length} 个片区列为高风险；实测积水点超阈 ${floodRiskCount != null ? floodRiskCount + ' 处' : '暂缺测'}。`}
          basis={[
            sum.formula,
            `重点片区 ${top[0].name}：管段风险 ${fmt(top[0].avgRisk, 1)}，高风险 ${top[0].highRisk}/${top[0].segments} 段，72h 液位峰值 ${fmt(top[0].levelPeak * 100, 0)}%`,
            onl && `监测点在线率 ${fmt(onl.rate, 1)}%`,
          ].filter(Boolean).join('；')}
          tips={['高风险片区雨前开展管道清掏疏通', '联动泵站预降液位并核查调蓄可用容积', '点选地图任意工程节点查看水力与水质工况']}
        />
      ) : <div className='hud-empty'>暂无片区数据</div>}
    </DP>
  }

  const { type, data: d } = sel

  if (type === 'event') {
    const cam = d.camera || {}
    const kindN = d.eventType === 'vision' ? '视频AI' : d.eventType === 'outfall' ? '旱天出流' : '告警'
    return <DP onClose={onClear} title={d.title} icon='alert' sub={d.plantName}>
      <F k='类型'>{kindN}</F>
      <F k='位置'>{d.location || '--'}</F>
      <F k='说明'>{d.desc || '--'}</F>
      {cam.name && <>
        <div className='ck-sub'>关联摄像头</div>
        <F k='名称'>{cam.name}{cam.online ? ' · 在线' : ' · 离线'}</F>
        {cam.algoName && <F k='算法'>{cam.algoName}</F>}
        {cam.confidence != null && <F k='置信度'>{fmt(cam.confidence * 100, 0)}%</F>}
      </>}
    </DP>
  }

  if (type === 'plant') {
    const h = plantHL?.geo?.id === d.id ? plantHL : null, st = h?.stats, lt = h?.latest || {}
    return <DP onClose={onClear} title={d.name} icon='factory' sub='污水厂'>
      <F k='设计规模'>{d.capacity} 万m³/d</F>
      <F k='所在区域'>{d.district || '--'}</F>
      <F k='处理工艺'>{d.process || '--'}</F>
      {!h ? <div className='hud-skel' style={{ height: 120, marginTop: 10 }} /> : h.error ? <div className='hud-empty' style={{ color: 'var(--hud-danger)' }}>{h.error}</div> : <>
        <div style={{ margin: '10px 0' }}><HudKv cols={3} items={[
          { k: '汇水片区', v: h.zones.length, n: 0 },
          { k: '管网', v: st.pipeKm, unit: 'km', n: 0 },
          { k: '泵站/调蓄', v: st.pumps, n: 0 },
          { k: '排口', v: st.outfalls, n: 0 },
          { k: '排水户', v: st.households, n: 0 },
          { k: '农污站', v: st.rural, n: 0 },
        ]} /></div>
        <div className='ck-sub'>实时进出水工况</div>
        <F k='进水流量'>{fmt(lt.inflow, 0)} m³/h</F>
        <F k='出水 COD / 氨氮'>{fmt(lt.cod_out, 1)} / {fmt(lt.nh3_out, 2)} mg/L</F>
        <F k='出水 TN / TP'>{fmt(lt.tn_out, 1)} / {fmt(lt.tp_out, 2)} mg/L</F>
        <F k='未关闭预警'>{st.openAlarms} 条</F>
        <div className='ck-note' style={{ margin: '6px 0' }}>已联动高亮 {h.zones.length} 个汇水片区 · {fmt(h.lines.length, 0)} 段主干管</div>
        <div className='ck-sub'>关联泵站液位</div>
        <div className='ck-scroll' style={{ maxHeight: 110 }}>
          {(h.pumps || []).map(p => <div key={p.id} className='ck-f'><span>{p.name}</span><b>{fmt(p.level, 2)} / {fmt(p.limit, 1)} m · {ST_N[p.status] || p.status}</b></div>)}
          {!h.pumps?.length && <div className='hud-empty'>暂无关联泵站</div>}
        </div>
        <div className='ck-sub'>受纳排口</div>
        <div className='ck-scroll' style={{ maxHeight: 100 }}>
          {(h.outfalls || []).map(o => <div key={o.id} className='ck-f'><span>{o.code}</span><b>{OUT_N[o.kind] || o.kind}{o.dryFlow ? ' · 旱天出流' : ''} · {o.river || '--'}</b></div>)}
          {!h.outfalls?.length && <div className='hud-empty'>暂无排口</div>}
        </div>
        <div className='ck-sub'>重点排水户</div>
        <div className='ck-scroll' style={{ maxHeight: 100 }}>
          {(h.keyHouseholds || []).map(x => <div key={x.id} className='ck-f'><span>{x.name}</span><b>{x.industry} · {fmt(x.dailyFlow, 0)} m³/d · {x.risk || x.level}</b></div>)}
          {!h.keyHouseholds?.length && <div className='hud-empty'>暂无重点排水户</div>}
        </div>
      </>}
    </DP>
  }

  if (type === 'source') {
    return <DP onClose={onClear} title={d.name} icon='drop' sub='原水水源'>
      <F k='取水流量'>{num(d.intakeM3h) != null ? `${fmt(d.intakeM3h, 0)} m³/h` : '缺测'}</F>
      <F k='实时水位'>{num(d.level) != null ? `${fmt(d.level, 2)} m` : '缺测'}</F>
      <F k='原水浊度'>{num(d.turb) != null ? `${fmt(d.turb, 2)} NTU` : '缺测'}</F>
      <F k='水质类别'>{d.waterClass ? `${d.waterClass} 类` : '缺测'}</F>
      <F k='取水许可'>{d.permitNo || '--'}</F>
      <F k='年许可水量'>{num(d.annualQuotaWanM3) != null ? `${fmt(d.annualQuotaWanM3, 0)} 万m³` : '--'}</F>
    </DP>
  }

  if (type === 'water_plant') {
    return <DP onClose={onClear} title={d.name} icon='factory' sub='净水厂'>
      <F k='设计规模'>{num(d.capacity) != null ? `${fmt(d.capacity, 1)} 万m³/d` : '--'}</F>
      <F k='出厂流量'>{num(d.output) != null ? `${fmt(d.output, 0)} m³/h` : '缺测'}</F>
      <F k='出厂浊度'>{num(d.outTurb) != null ? `${fmt(d.outTurb, 2)} NTU` : '缺测'}</F>
      <F k='出厂余氯'>{num(d.outCl) != null ? `${fmt(d.outCl, 2)} mg/L` : '缺测'}</F>
      <F k='出厂 pH'>{num(d.outPH) != null ? fmt(d.outPH, 2) : '缺测'}</F>
      <F k='出厂压力'>{num(d.outPress) != null ? `${fmt(d.outPress, 2)} MPa` : '缺测'}</F>
    </DP>
  }

  if (type === 'reservoir') {
    const margin = num(d.gap) != null ? -Number(d.gap) : null
    return <DP onClose={onClear} title={d.name} icon='wave' sub='水利水库'>
      <F k='工程规模'>{d.scale || '--'}</F>
      <F k='当前水位'>{num(d.level) != null ? `${fmt(d.level, 2)} m` : '--'}</F>
      <F k='汛限水位'>{num(d.floodLimit) != null ? `${fmt(d.floodLimit, 2)} m` : '--'}</F>
      <F k='汛限裕度'>{margin != null ? `${fmt(margin, 2)} m` : '--'}</F>
      <F k='蓄水率'>{num(d.rate) != null ? `${fmt(d.rate, 1)} %` : '--'}</F>
      <F k='入库 / 出库'>{`${fmt(d.inflow, 1)} / ${fmt(d.outflow, 1)} m³/s`}</F>
      <F k='运行状态'>{d.state || '--'}</F>
    </DP>
  }

  if (type === 'zone') {
    const conf = Math.min(0.9, 0.6 + Math.min(d.segments, 1500) / 1500 * 0.25)
    return <DP onClose={onClear} title={d.name} icon='cloudRain' sub={d.plantName}>
      <HudKv cols={3} items={[{ k: '风险评分', v: d.score, n: 1, color: heatC(d.heat) }, { k: '等级', v: gradeTag(d.grade) }, { k: '热力', v: d.heat, n: 0 }]} />
      <div style={{ marginTop: 8 }}>
        <F k='片区面积'>{fmt(d.areaKm2, 2)} km²</F><F k='所属区域'>{d.district || '--'}</F>
        <F k='管网长度'>{fmt(d.pipeKm, 1)} km（{fmt(d.segments, 0)} 段）</F>
        <F k='管段平均风险'>{fmt(d.avgRisk, 1)}</F><F k='高风险管段(≥70)'>{fmt(d.highRisk, 0)} 段 · {fmt(d.highRisk / d.segments * 100, 1)}%</F>
        <F k='近72h 液位峰值/限值'>{fmt(d.levelPeak * 100, 0)}%</F>
      </div>
      <HudAiCard title='片区内涝风险' conf={conf} style={{ marginTop: 10 }}
        conclusion={`${d.name}内涝风险${d.grade === '正常' ? '处于正常水平' : '等级为「' + d.grade + '」'}，评分 ${fmt(d.score, 1)}。`}
        basis={`管段平均风险 ${fmt(d.avgRisk, 1)}；高风险管段占比 ${fmt(d.highRisk / d.segments * 100, 1)}%；72h 液位峰值 ${fmt(d.levelPeak * 100, 0)}%`}
        tips={d.grade === '高' || d.grade === '中' ? ['安排高风险管段 CCTV 检测与疏通', '雨前对片区检查井液位加密监测'] : ['保持常规巡检频次']} />
    </DP>
  }

  if (type === 'pipe') {
    return <DP onClose={onClear} title={`管段 #${d.id}`} icon='pipe' sub={d.kind === 'YS' ? '雨水管' : d.kind === 'WS' ? '污水管' : '合流管'}>
      <F k='管径'>DN{d.d}</F>
      <F k='风险评分'><span style={{ color: heatC(d.risk) }}>{fmt(d.risk, 1)}</span></F>
    </DP>
  }

  if (type === 'monitor' || type === 'river' || type === 'rp') {
    return <DP onClose={onClear} title={d.name} icon='activity' sub={PT_N[d.kind] || '监测点'}>
      {type !== 'rp' && <F k='最新值'>{fmt(d.x, 2)}</F>}
      {type === 'rp' && <F k='限值'>{d.limit} {d.unit}</F>}
      <div className='ck-sub'>近 72 小时曲线</div>
      <div style={{ height: 220, display: 'flex', flexDirection: 'column' }}><PtSeries id={d.id} /></div>
    </DP>
  }

  const T = { pump: '泵站', storage: '调蓄池', outfall: '排口', rural: '农污站', household: '排水户' }[type]
  return <DP onClose={onClear} title={d.name} icon={type === 'pump' || type === 'storage' ? 'pump' : 'pin'} sub={T}>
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
    series: [{
      type: 'line', showSymbol: false, smooth: true, data: d.series.map(r => [r.ts, r.value]),
      lineStyle: { color: '#38bdf8' }, areaStyle: { color: 'rgba(56,189,248,.12)' },
      markLine: lim > 0 ? { silent: true, symbol: 'none', lineStyle: { color: '#f87171', type: 'dashed' }, label: { color: '#f87171', formatter: '限值 ' + lim, position: 'insideEndTop' }, data: [{ yAxis: lim }] } : undefined,
    }],
  }} />
}
