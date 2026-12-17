import { T29supfMeta, T29supfChart as Chart, T29supfKpi as HudKpi } from './t29supf-ui'
import { t29supfNumber, t29supfQualityKnown, t29supfReadingDetail, t29supfReadingText, t29supfState, t29supfSum, t29supfValue } from './t29supf'
import P5BPanel from '../drainage/P5BPanel'
// 供水总览（综合一张图）：三维连贯管网（原水管+供水主干/支管+阀门+大口径点+水质点+水厂/DMA 3D柱）
// 供水业务主线：水源→制水→管网→DMA→二供→水质
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudAlertList, HudRankBar, HudTag, CaliberPopover, CompactEmpty } from '../../components/hud'
import {
  addExtrusionLayer, addLineLayer, addPointLayer, bindInteraction,
  circlePolygon, setData, setVisible, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC,
} from '../../components/map3d/layers'
import { useApi, http } from '../../api'
import { supApi } from './api'
import { t29n02PipeFeatures, t29n02FacilityFeatures } from './overview/supplyNetLayers'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { fetchIotOnline, iotPick } from '../../lib/iotOnline'
import {
  SupPop, SupKpi, SupSeg, SupRole, usePerm, supAlarmItems, SUP_C,
  supNrwColor, supRateColor, supLoadColor, SUP_LEGEND, supGrad, supCatAxis, supValAxis, supLine, supBar,
} from './common'
import { SupStage3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'

const LAYERS = [
  ['rawPipe', '原水管线', '#38bdf8'],
  ['supPipe', '供水管网', '#2dd4bf'],
  ['source', '水源/原水泵站', SUP_C.primary],
  ['plant', '水厂', SUP_C.aqua],
  ['dma', 'DMA分区', SUP_C.warn],
  ['pumphouse', '二供泵房', SUP_C.ok],
  ['valve', '阀门/大口径', '#a78bfa'],
  ['quality', '水质点', '#60a5fa'],
]
const QUICK_LAYERS = ['supPipe', 'dma', 'quality']

const nrwCls = v => v == null ? 'muted' : v > 12 ? 'danger' : v > 10 ? 'warn' : 'ok'
const rateGlow = v => v == null ? undefined : v >= 99 ? undefined : v >= 95 ? 'warn' : 'danger'
const PH_COLOR = { running: SUP_C.ok, standby: SUP_C.blue, fault: SUP_C.danger, offline: SUP_C.warn }
const PLANT_R = 260, PLANT_H = 180
const dmaRadius = supply => 450 + Math.min(1300, Math.sqrt(supply || 0) * 6)
const DMA_H_PER_PCT = 90
const HglProfileCard = lazy(() => import('./HglProfileCard'))

function safeFly(mObj, lngLat, zoom, panelsOpen = true) {
  const mapInst = mObj?.map
  if (!mapInst || !Array.isArray(lngLat) || lngLat[0] == null || lngLat[1] == null) return
  const side = panelsOpen ? (typeof window !== 'undefined' && window.innerWidth <= 1600 ? 360 : 430) : 40
  const padding = { top: 185, right: side, bottom: 240, left: side }
  const targetZoom = zoom ?? Math.max(mapInst.getZoom?.() || 10, 12)
  if (typeof mapInst.easeTo === 'function') {
    if (mObj.lowEnd) mapInst.jumpTo({ center: lngLat, zoom: targetZoom, padding })
    else mapInst.easeTo({ center: lngLat, zoom: targetZoom, padding, duration: 700 })
  } else {
    mObj.flyTo?.(lngLat, targetZoom)
  }
}

export default function Overview() {
  const location = useLocation()
  const navigate = useNavigate()
  const ov = useApi(() => supApi.overview(), [])
  const t25 = useApi(() => supApi.t25Overview(), [])
  const net = useApi(() => http.get('/supply/v2/network').catch(() => supApi.network()), [])
  const raw = useApi(() => supApi.rawWater(), [])
  const perm = usePerm(supApi.perm)
  const iotS = iotPick(useApi(() => fetchIotOnline(), []).data, 'supply')

  const d = ov.data
  const k = d?.kpi || {}
  const td = t25.data
  const cjj = td?.cjj92 || {}
  const eng = td?.energy || {}

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const landmarkRef = useRef(null)
  const [profileTarget, setProfileTarget] = useState(null)
  const [nodePop, setNodePop] = useState(null)
  const [zoom, setZoom] = useState(10)
  const [on, setOn] = useState({
    rawPipe: true, supPipe: true, source: true, plant: true,
    dma: true, pumphouse: true, valve: true, quality: false,
  })
  const [ltab, setLtab] = useState('trend') // trend | hourly | energy
  const [rtab, setRtab] = useState('plants') // plants | unit | energy
  const [deepLink, setDeepLink] = useState(null)
  const [focusPt, setFocusPt] = useState(null)
  const [panelsOpen, setPanelsOpen] = useState(true)
  const panelsOpenRef = useRef(panelsOpen); panelsOpenRef.current = panelsOpen
  const mapClickRef = useRef(null)

  useEffect(() => {
    if (!nodePop) return undefined
    const onKey = e => { if (e.key === 'Escape') setNodePop(null) }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [nodePop])

  useEffect(() => {
    const params = new URLSearchParams(location.search)
    const entry = ['dmaId', 'pipeId', 'stationId', 'plantId'].map(key => [key, params.get(key)]).find(([, value]) => value)
    if (!entry) { setDeepLink(null); return }
    const [key, id] = entry
    const entity = key === 'dmaId' ? (d?.dmaPoints || []).find(x => String(x.id) === id) : key === 'pipeId' ? (net.data?.pipes || []).find(x => String(x.id) === id) : [...(d?.points || []), ...(raw.data?.rawPumps || [])].find(x => String(x.id) === id)
    if (!entity) return
    const name = entity.name || entity.code || id
    setDeepLink({ key, id, name })
    if (key === 'dmaId' || key === 'pipeId') setProfileTarget({ [key]: entity.id, name: entity.name })
    if (entity.lng != null && entity.lat != null) {
      setFocusPt({ lng: entity.lng, lat: entity.lat, name })
      safeFly(m, [entity.lng, entity.lat], key === 'pipeId' ? 14 : 12, panelsOpenRef.current)
    }
  }, [location.search, d, net.data, raw.data, map])
  const clearDeepLink = () => { navigate(location.pathname, { replace: true }); setDeepLink(null); setFocusPt(null); setProfileTarget(null); setNodePop(null) }

  useEffect(() => {
    if (!ready || !map || !ml) return
    const cityStyle = applyCity3DStyle(map, { rivers: true, buildings: true, sky: true, light: true })
    const landmarks = addThreeLandmarkLayer(map, ml, 'sup-ov-3d', { items: [], lowEnd: m.lowEnd })
    landmarkRef.current = landmarks
    addLineLayer(map, 'ov-rawpipe', {
      data: EMPTY_FC, colors: { normal: '#38bdf8', backup: '#fb923c', warn: '#f87171' },
      widthStops: [[600, 2.2], [1200, 3.6], [1800, 4.8]], opacity: 0.88, flow: true,
    })
    addLineLayer(map, 'ov-suppipe', {
      data: EMPTY_FC, colors: { 高压区: '#f87171', 中压区: '#2dd4bf', 低压区: '#60a5fa', raw: '#38bdf8', factory: '#fbbf24', distribution: '#2dd4bf' },
      widthStops: [[100, 1.2], [200, 1.8], [400, 2.6], [800, 3.6], [1200, 4.8], [1400, 5.2]], opacity: 0.9, flow: true,
    })
    map.setPaintProperty('ov-rawpipe-base', 'line-gap-width', 3)
    map.setPaintProperty('ov-rawpipe-base', 'line-width', 1.8)
    map.setPaintProperty('ov-suppipe-base', 'line-opacity', ['interpolate', ['linear'], ['zoom'], 10, ['case', ['==', ['get', 'trunk'], true], 0.95, 0.18], 12, ['case', ['==', ['get', 'trunk'], true], 1, 0.7]])
    map.setPaintProperty('ov-suppipe-flow', 'line-opacity', ['interpolate', ['linear'], ['zoom'], 10, ['case', ['==', ['get', 'trunk'], true], 0.65, 0.1], 12, 0.55])
    addExtrusionLayer(map, 'sup-dma', { data: EMPTY_FC, heightProp: 'h', color: ['get', 'color'], opacity: 0.24 })
    addExtrusionLayer(map, 'sup-plant', { data: EMPTY_FC, heightProp: 'h', color: SUP_C.aqua, opacity: 0.24 })
    addPointLayer(map, 'sup-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.4, opacity: 1 })
    addPointLayer(map, 'ov-dev', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1, opacity: 0.92 })
    addPointLayer(map, 'ov-sel', { data: EMPTY_FC, color: '#ffffff', radius: 16, opacity: 0, strokeColor: '#38bdf8', strokeWidth: 2.5 })

    const s1 = startFlow(map, 'ov-rawpipe-flow')
    const s2 = startFlow(map, 'ov-suppipe-flow')
    const off = bindInteraction(map, ml, ['ov-dev', 'sup-pt', 'sup-plant', 'sup-dma', 'ov-suppipe-base', 'ov-rawpipe-base'], {
      tip: f => {
        const p = f.properties || {}
        if (p.ftype === 'pipe') return `<b>${escapeHtml(p.name)}</b><br/>DN${p.diameter} · ${escapeHtml(p.pressZone)} · 流量 ${escapeHtml(p.flowText)} · 压力 ${escapeHtml(p.pressText)}`
        if (p.ftype === 'rawpipe') return `<b>${escapeHtml(p.name)}</b><br/>原水管 DN${p.diameter} · 流量 ${escapeHtml(p.flowText)}`
        if (p.kind === 'dma') return `<b>${escapeHtml(p.name)}</b><br/>昨日供水 ${escapeHtml(p.supply == null ? '缺测（未接入同日计量）' : fmt(p.supply, 0) + ' m³')} · 产销差 ${escapeHtml(p.nrw == null ? '缺测（未接入同日计量）' : fmt(p.nrw, 1) + '%')}<br/>用户 ${escapeHtml(fmt(p.users, 0))} 户`
        return `<b>${escapeHtml(p.name)}</b><br/>${escapeHtml(p.info || '')}`
      },
      onClick: f => {
        const p = f.properties || {}
        if (p.ftype === 'pipe') {
          setNodePop(null)
          setProfileTarget({ pipeId: p.id, name: p.name })
          const coords = f.geometry?.coordinates
          if (Array.isArray(coords) && coords.length) safeFly(m, coords[Math.floor(coords.length / 2)], 13, panelsOpenRef.current)
          return
        }
        if (p.kind === 'dma' && p.id != null) {
          setNodePop(null)
          setProfileTarget({ dmaId: p.id, name: p.name })
          mapClickRef.current?.({ kind: 'dma', id: p.id, name: p.name })
          return
        }
        mapClickRef.current?.(p, f.geometry?.coordinates)
      },
    })
    const zoomed = () => setZoom(map.getZoom())
    zoomed(); map.on('zoomend', zoomed)
    return () => { map.off('zoomend', zoomed); s1(); s2(); off(); landmarks.remove?.(); cityStyle.remove?.(); landmarkRef.current = null }
  }, [ready, map, ml, m.lowEnd])

  useEffect(() => {
    if (!ready || !map) return
    const pts = (d?.points || []).filter(p => p.lng && p.lat && on[p.type])
    const rawPumps = on.source ? (raw.data?.rawPumps || []).filter(p => p.lng && p.lat) : []
    const dmas = on.dma ? (d?.dmaPoints || []).filter(p => p.lng && p.lat) : []
    landmarkRef.current?.update([
      ...pts.filter(p => p.type === 'plant' || p.type === 'source' || p.type === 'pumphouse').map(p => ({
        lng: p.lng, lat: p.lat, kind: p.type === 'plant' ? 'waterplant' : 'pump',
        name: p.name, state: p.status, info: p.info,
      })),
      ...rawPumps.map(p => ({
        lng: p.lng, lat: p.lat, kind: 'pump', name: p.name, state: p.status,
        info: `原水泵站 · ${t29supfReadingDetail(p.readings?.pumpsOn, 0, '台')} · ${t29supfReadingDetail(p.readings?.flowM3h, 0, 'm³/h')}`,
      })),
    ])

    setData(map, 'sup-dma', fc(dmas.filter(p => p.nrw != null).map(p => circlePolygon(p.lng, p.lat, dmaRadius(p.supply) * 0.68,
      { kind: 'dma', id: p.id, name: p.name, supply: p.supply, nrw: p.nrw, users: p.users, color: supNrwColor(p.nrw), h: p.nrw * DMA_H_PER_PCT * 0.3 }))))
    setData(map, 'sup-plant', fc(pts.filter(p => p.type === 'plant').map(p => circlePolygon(p.lng, p.lat, PLANT_R, { kind: 'plant', name: p.name, info: p.info, h: PLANT_H }))))
    setData(map, 'sup-pt', fc([
      ...dmas.filter(p => p.nrw == null).map(p => pointFeature(p.lng, p.lat, { kind: 'dma', id: p.id, name: p.name, info: '漏损缺测（未接入同日计量）', color: SUP_C.muted, r: 6 })),
      ...pts.filter(p => p.type !== 'plant').map(p => pointFeature(p.lng, p.lat, {
        kind: p.type, name: p.name, info: p.info,
        color: p.type === 'source' ? SUP_C.primary : (PH_COLOR[p.status] || SUP_C.muted),
        r: p.type === 'source' ? 8 : 5.5,
      })),
      ...rawPumps.map(p => pointFeature(p.lng, p.lat, {
        kind: 'rawpump', name: p.name, info: `原水泵站 · ${t29supfReadingDetail(p.readings?.pumpsOn, 0, '台')} · ${t29supfReadingDetail(p.readings?.flowM3h, 0, 'm³/h')}`,
        color: '#38bdf8', r: 5.5,
      })),
    ]))

    const rawPipes = on.rawPipe ? (raw.data?.rawPipes || []).filter(p => p.path?.length > 1) : []
    setData(map, 'ov-rawpipe', fc(rawPipes.map(p => ({
      type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path },
      properties: { ftype: 'rawpipe', id: p.id, kind: p.status || 'normal', d: p.diameter || 1000, name: p.name, diameter: p.diameter, flowM3h: p.flowM3h, flowText: t29supfReadingText(p.readings?.flowM3h, 0, 'm³/h') },
    }))))
    setVisible(map, ['ov-rawpipe-base', 'ov-rawpipe-flow'], on.rawPipe)

    setData(map, 'ov-suppipe', on.supPipe ? t29n02PipeFeatures(net.data?.pipes || []) : EMPTY_FC)
    setVisible(map, ['ov-suppipe-base', 'ov-suppipe-flow'], on.supPipe)

    const devs = net.data?.facilities ? (on.valve ? t29n02FacilityFeatures(net.data.facilities, zoom).features : []) : []
    if (!net.data?.facilities && on.valve) {
      for (const v of (zoom >= 11.8 ? (net.data?.valves || []) : (net.data?.valves || []).filter(x => x.status === 'fault'))) {
        if (v.lng && v.lat) devs.push(pointFeature(v.lng, v.lat, {
          name: v.name, info: `${v.kind} DN${v.diameter} · ${v.pressZone}`,
          color: v.status === 'fault' ? SUP_C.danger : '#a78bfa', r: 3.5,
        }))
      }
      for (const b of (net.data?.bigMeters || [])) {
        if (b.lng && b.lat) devs.push(pointFeature(b.lng, b.lat, {
          name: b.name, info: `大口径点 DN${b.diameter} · ${t29supfReadingText(b.readings?.flowM3h, 0, 'm³/h')} · ${t29supfReadingText(b.readings?.pressMPa, 3, 'MPa')}`,
          color: b.pressMPa == null ? SUP_C.muted : b.pressMPa < b.pressMinMPa ? SUP_C.danger : '#fbbf24', r: 4.5,
        }))
      }
    }
    if (on.quality) {
      for (const q of (net.data?.qualityPoints || [])) {
        if (q.lng && q.lat) {
          const missingMetric = ['cl', 'turb', 'ph'].find(key => t29supfValue(q.readings?.[key]) == null)
          const info = missingMetric
            ? `${missingMetric === 'cl' ? '余氯' : missingMetric === 'turb' ? '浊度' : 'pH'}缺测（${t29supfState(q.readings?.[missingMetric])}）`
            : `余氯 ${t29supfReadingText(q.readings.cl, 2, 'mg/L')} · 浊度 ${t29supfReadingText(q.readings.turb, 2, 'NTU')} · pH ${t29supfReadingText(q.readings.ph)}`
          const known = t29supfQualityKnown(q)
          devs.push(pointFeature(q.lng, q.lat, {
            name: q.name, info,
            color: !known ? SUP_C.muted : q.qualityOk === false ? SUP_C.danger : q.qualityOk === true ? '#60a5fa' : SUP_C.muted, r: 4,
          }))
        }
      }
    }
    setData(map, 'ov-dev', fc(devs))
  }, [ready, map, d, net.data, raw.data, on, zoom])

  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'ov-sel', fc(focusPt?.lng != null && focusPt?.lat != null ? [pointFeature(focusPt.lng, focusPt.lat, {})] : []))
  }, [ready, map, focusPt])

  const fitPts = useMemo(() => d ? [...(d.points || []), ...(d.dmaPoints || [])].map(p => [p.lng, p.lat]) : [], [d])
  useSupFit3D(m, fitPts, d && 'ok', { pad: SUP_FIT_PAD })

  const trendO = useMemo(() => {
    const rows = Array.isArray(d?.trend) ? d.trend : []
    if (!rows.length) return null
    return {
    grid: { left: 44, right: 44, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(rows.map(x => x.date)),
    yAxis: [supValAxis('万m³'), supValAxis('%', { position: 'right', splitLine: { show: false } })],
    series: [
      supBar('供水量', rows.map(x => x.supply ?? null), SUP_C.primary, { barMaxWidth: 8 }),
      supBar('售水量', rows.map(x => x.sales ?? null), SUP_C.ok, { barMaxWidth: 8 }),
      supLine('产销差率', rows.map(x => x.nrw ?? null), SUP_C.warn, { yAxisIndex: 1 }),
    ],
    }
  }, [d])

  const energyTrendO = useMemo(() => eng.trend?.length && {
    grid: { left: 48, right: 16, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(eng.trend.map(x => x.date)),
    yAxis: supValAxis('kWh/m³'),
    series: [
      supBar('取水电耗', eng.trend.map(x => x.intakeUnit), SUP_C.primary, { stack: 'e', barMaxWidth: 8 }),
      supBar('送水电耗', eng.trend.map(x => x.deliveryUnit), SUP_C.aqua, { stack: 'e', barMaxWidth: 8 }),
      supBar('二供电耗', eng.trend.map(x => x.secUnit), SUP_C.ai, { stack: 'e', barMaxWidth: 8 }),
    ],
  }, [eng])

  const hourlyO = useMemo(() => d && {
    grid: { left: 52, right: 16, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 0) + ' m³/h' },
    xAxis: supCatAxis(d.hourly.map(x => String(x.hour).padStart(2, '0') + ':00')),
    yAxis: supValAxis('m³/h'),
    series: [
      supLine('昨日', d.hourly.map(x => x.yesterday), SUP_C.muted, { lineStyle: { color: SUP_C.muted, type: 'dashed', width: 1.5 } }),
      supLine('今日', d.hourly.map(x => x.today ?? null), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191') } }),
    ],
  }, [d])

  const energyRankO = useMemo(() => eng.byPlant?.length && {
    grid: { left: 82, right: 20, top: 28, bottom: 20 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('kWh/m³', { scale: false }),
    yAxis: { ...supCatAxis(eng.byPlant.map(x => x.name)), inverse: true },
    series: [
      supBar('取水', eng.byPlant.map(x => x.intakeUnit), SUP_C.primary, { stack: 'p', barMaxWidth: 11 }),
      supBar('送水', eng.byPlant.map(x => x.deliveryUnit), SUP_C.aqua, { stack: 'p', barMaxWidth: 11 }),
      supBar('二供', eng.byPlant.map(x => x.secUnit), SUP_C.ai, { stack: 'p', barMaxWidth: 11 }),
    ],
  }, [eng])

  const loading = <div className={ov.error ? 'hud-empty' : 'loading'}>{ov.error || '加载中…'}</div>
  const grp = d?.scope?.groupBy || '下级单位'
  const units = d && (d.byUnit || []).map(x => ({ name: x.name, v: x.nrw, c: nrwCls(x.nrw) }))
  const plantCapItems = useMemo(() => {
    const list = (raw.data?.plants || []).filter(p => p.capacity != null)
    return list
      .slice()
      .sort((a, b) => Number(b.capacity) - Number(a.capacity))
      .map(p => ({ id: p.id, name: p.name, v: Number(p.capacity), c: 'ok' }))
  }, [raw.data])

  const openFacilityPop = (target) => {
    if (!target) return
    const kindLabels = {
      plant: ['水厂设施', 'factory', SUP_C.aqua],
      source: ['原水水源', 'drop', SUP_C.primary],
      rawpump: ['原水泵站', 'pump', SUP_C.primary],
      pumphouse: ['二供泵房', 'building', PH_COLOR[target.status] || SUP_C.ok],
      valve: ['管网阀门', 'sliders', target.status === 'fault' ? SUP_C.danger : '#a78bfa'],
      bigMeter: ['大口径监测', 'gauge', SUP_C.warn],
      quality: ['水质监测点', 'flask', SUP_C.blue],
      rawpipe: ['原水输水干管', 'route', SUP_C.primary],
    }
    const [kindText, icon, color] = kindLabels[target.type] || ['供水设施', 'pin', SUP_C.primary]
    const rows = []
    if (target.type === 'plant') {
      rows.push(['设计规模', target.capacity != null ? `${fmt(target.capacity, 0)} 万m³/d` : '--'])
      rows.push(['实时出水量', t29supfReadingText(target.readings?.output, 0, 'm³/h')])
      rows.push(['出厂浊度 / 余氯', `${t29supfReadingText(target.readings?.turb, 2, 'NTU')} · ${t29supfReadingText(target.readings?.cl, 2, 'mg/L')}`])
      rows.push(['出厂压力 / 清水池', `${t29supfReadingText(target.readings?.press, 3, 'MPa')} · ${t29supfReadingText(target.readings?.tankPct, 0, '%')}`])
    } else if (target.type === 'source') {
      rows.push(['水源类别', target.kind || target.sourceType || '--'])
      rows.push(['切换状态', target.switchStatus || '待接入'])
      rows.push(['原水浊度 / 水位', `${t29supfReadingText(target.readings?.turb, 1, 'NTU')} · ${t29supfReadingText(target.readings?.level, 2, 'm')}`])
      rows.push(['许可余量', target.remainWanM3 != null ? `${fmt(target.remainWanM3, 0)} 万m³` : '待接入同日计量'])
    } else if (target.type === 'rawpump') {
      rows.push(['运行台数', `${t29supfReadingText(target.readings?.pumpsOn, 0, '台')} / ${target.pumpsTotal ?? '--'} 台`])
      rows.push(['取水流量', t29supfReadingText(target.readings?.flowM3h, 0, 'm³/h')])
      rows.push(['出口压力', t29supfReadingText(target.readings?.outPressMPa, 3, 'MPa')])
    } else if (target.info) {
      rows.push(['运行态势', target.info])
    }
    if (target.info && rows.length === 0) rows.push(['节点信息', target.info])
    setProfileTarget(null)
    setNodePop({ icon, title: target.name, sub: kindText, color, rows })
  }

  mapClickRef.current = (p, geomCoords) => {
    if (!p) return
    if (p.kind === 'dma' && p.id != null) {
      const dma = (d?.dmaPoints || []).find(x => String(x.id) === String(p.id))
      if (dma?.lng != null && dma?.lat != null) safeFly(m, [dma.lng, dma.lat], 12, panelsOpenRef.current)
      return
    }
    const pointPools = [
      ...(raw.data?.plants || []).map(x => ({ ...x, type: 'plant' })),
      ...(raw.data?.sources || []).map(x => ({ ...x, type: 'source' })),
      ...(raw.data?.rawPumps || []).map(x => ({ ...x, type: 'rawpump' })),
      ...(d?.points || []),
    ]
    const matched = pointPools.find(x => x.name === p.name)
    if (matched) {
      setFocusPt({ lng: matched.lng, lat: matched.lat, name: matched.name })
      openFacilityPop(matched)
      if (matched.lng != null && matched.lat != null) safeFly(m, [matched.lng, matched.lat], 12, panelsOpenRef.current)
      return
    }
    const lngLat = Array.isArray(geomCoords) && typeof geomCoords[0] === 'number' ? geomCoords : null
    if (lngLat) {
      setFocusPt({ lng: lngLat[0], lat: lngLat[1], name: p.name })
      safeFly(m, lngLat, 13, panelsOpenRef.current)
    }
    const kind = p.ftype === 'rawpipe' ? 'rawpipe' : (p.kind || 'valve')
    const rows = p.ftype === 'rawpipe'
      ? [['管径', p.diameter ? `DN${p.diameter}` : '--'], ['实时流量', p.flowText || '--']]
      : [['节点明细', p.info || '暂无进一步明细']]
    setProfileTarget(null)
    setNodePop({ icon: 'pin', title: p.name, sub: p.ftype === 'rawpipe' ? '原水输水干管' : '供水监测设施', color: p.color || SUP_C.primary, rows })
  }

  const focusMapEntity = ({ id, name, preferType } = {}) => {
    const pointPools = [
      ...(raw.data?.plants || []).map(x => ({ ...x, type: 'plant' })),
      ...(raw.data?.sources || []).map(x => ({ ...x, type: 'source' })),
      ...(raw.data?.rawPumps || []).map(x => ({ ...x, type: 'rawpump' })),
      ...(d?.points || []),
      ...(d?.dmaPoints || []).map(x => ({ ...x, type: 'dma' })),
      ...(net.data?.qualityPoints || []).map(x => ({ ...x, type: 'quality' })),
      ...(net.data?.bigMeters || []).map(x => ({ ...x, type: 'bigMeter' })),
      ...(net.data?.valves || []).map(x => ({ ...x, type: 'valve' })),
    ].filter(x => x?.lng != null && x?.lat != null)
    const matchBy = x => (id != null && x.id != null && String(x.id) === String(id) && (!preferType || x.type === preferType))
      || (name && (x.name === name || x.code === name))
      || (name && x.name && (name.includes(x.name) || x.name.includes(name)))
    let target = pointPools.find(matchBy)
    if (!target && name) {
      const pipe = (net.data?.pipes || []).find(p => p.path?.length > 1 && (p.name === name || name.includes(p.name) || p.name?.includes(name)))
      if (pipe) {
        const mid = pipe.path[Math.floor(pipe.path.length / 2)]
        target = { id: pipe.id, name: pipe.name, lng: mid[0], lat: mid[1], type: 'pipe' }
      }
    }
    if (!target) return
    setFocusPt({ lng: target.lng, lat: target.lat, name: target.name || name })
    if (target.type === 'dma' && target.id != null) { setNodePop(null); setProfileTarget({ dmaId: target.id, name: target.name }) }
    else if (target.type === 'pipe' && target.id != null) { setNodePop(null); setProfileTarget({ pipeId: target.id, name: target.name }) }
    else openFacilityPop(target)
    safeFly(m, [target.lng, target.lat], 13, panelsOpen)
  }

  const alarmItems = useMemo(() => {
    const rawAlarms = d?.alarms || []
    return supAlarmItems(d?.alarms)?.map((item, idx) => ({ ...item, raw: rawAlarms[idx] }))
  }, [d?.alarms])

  const pipeKm = net.data?.kpi?.pipeKm ?? k.pipeKm
  const activeLayerCount = LAYERS.filter(([key]) => on[key]).length
  const supplyLoad = k.loadRate != null ? k.loadRate : k.supplyY != null && k.capacity > 0 ? k.supplyY / k.capacity * 100 : null
  const rawPumpFlows = (raw.data?.rawPumps || []).map(p => t29supfValue(p.readings?.flowM3h))
  const rawIntakeSum = t29supfSum(rawPumpFlows)

  const kpis = <HudKpis>
    <SupKpi k="昨日供水与负荷率" icon="drop" v={k.supplyY != null ? fmt(k.supplyY, 2) : null} unit="万m³" c={SUP_C.aqua}
      sub={k.supplyY != null ? `设计 ${k.capacity != null ? fmt(k.capacity, 0) : '—'} 万m³/d · 负荷 ${supplyLoad != null ? fmt(supplyLoad, 1) : '—'}%${k.salesY != null ? ` · 售水 ${fmt(k.salesY, 2)} 万m³` : ''}` : '未接入实测 · 待绑定SCADA'} />
    <SupKpi k="CJJ 92 修正漏损率 RBL" icon="trendUp" v={cjj.rblPct != null ? fmt(cjj.rblPct, 2) : null} unit="%"
      c={cjj.rblPct != null ? (cjj.rblPct <= 9 ? SUP_C.ok : SUP_C.warn) : undefined}
      sub={cjj.rblPct != null ? `CJJ 92 一级 ≤9% · 产销差 ${k.nrw != null ? fmt(k.nrw, 1) : '—'}% · ${cjj.grade || '--'}级` : '未接入同日计量 · 不评定'} />
    <HudGaugeKpi k="管网末梢压力合格率" v={k.pressRate} sub={k.pressRate != null ? '≥99% 达标' : '未接入测压点 · 缺测'} />
    <HudGaugeKpi k="全链水质合格率" v={k.qualityRate} sub={k.qualityRate != null ? `${k.qualityKnown ?? '--'} 点实测 · ≥99% 达标` : '未接入在线水质 · 缺测'} />
    <SupKpi k="综合吨水电耗" icon="zap" v={eng.totalUnit != null ? fmt(eng.totalUnit, 3) : null} unit="kWh/m³" c={SUP_C.primary}
      sub={eng.totalUnit != null ? `取水 ${eng.intakeUnit != null ? fmt(eng.intakeUnit, 2) : '—'} · 送水 ${eng.deliveryUnit != null ? fmt(eng.deliveryUnit, 2) : '—'} · 二供 ${eng.secUnit != null ? fmt(eng.secUnit, 2) : '—'}` : '未接入分项电表 · 缺测'} />
  </HudKpis>

  const left = <>
    <HudPanel title="全链供水负荷与资产总览" icon="grid" flex="none"
      ext={<HudTag c={iotS ? 'cyan' : 'gray'}>{iotS ? `物联在线 ${iotS.online}/${iotS.devices}` : '物联未接入'}</HudTag>}>
      <div className="sup-asset-grid">
        <div className="sup-asset-card is-primary">
          <span className="sup-asset-k">水厂设计规模 / 日负荷率</span>
          <b className="sup-asset-v">{k.plants ?? '--'} <small>座</small> · {k.capacity != null ? fmt(k.capacity, 0) : '--'} <small>万m³/d</small> · <span style={{ color: supLoadColor(supplyLoad) }}>{supplyLoad != null ? fmt(supplyLoad, 1) + '%' : '--'}</span></b>
        </div>
        <div className="sup-asset-card">
          <span className="sup-asset-k">水源地 / 原水泵站</span>
          <b className="sup-asset-v">{k.sources ?? '--'} <small>处</small> · {raw.data?.rawPumps?.length ?? '--'} <small>座</small></b>
          <span className="sup-asset-sub">取水流量 {rawIntakeSum != null ? fmt(rawIntakeSum, 0) + ' m³/h' : '待接入'}</span>
        </div>
        <div className="sup-asset-card">
          <span className="sup-asset-k">管网与 DMA 分区</span>
          <b className="sup-asset-v">{pipeKm != null ? fmt(pipeKm, 1) : '--'} <small>km</small> · {k.dmas ?? '--'} <small>区</small></b>
          <span className="sup-asset-sub">阀门 {net.data?.kpi?.valveCount ?? net.data?.valves?.length ?? '--'} 座 · 服务 {k.users != null ? fmt(k.users / 10000, 1) + ' 万户' : '--'}</span>
        </div>
        <div className="sup-asset-card">
          <span className="sup-asset-k">二供泵房与加压</span>
          <b className="sup-asset-v">{k.pumphouses ?? '--'} <small>座</small> · {k.phRunning != null ? k.phRunning : '--'} <small>运行</small></b>
          <span className="sup-asset-sub">二供电耗 {eng.secUnit != null ? fmt(eng.secUnit, 3) + ' kWh/m³' : '待接入'}</span>
        </div>
        <div className="sup-asset-card">
          <span className="sup-asset-k">实时总流量 / 在线率</span>
          <b className="sup-asset-v">{k.flowNow != null ? <>{fmt(k.flowNow, 0)} <small>m³/h</small></> : '--'}</b>
          <span className="sup-asset-sub">物联在线 {iotS?.rate != null ? fmt(iotS.rate, 1) + '%' : '--'}</span>
        </div>
      </div>

      <div className="sup-chain-strip" aria-label="供水四级全链运行态势">
        <div className="sup-chain-step">
          <div className="sup-chain-step-hd"><span>原水采集</span><b>{k.sources ?? '--'} 处</b></div>
          <div className="sup-chain-step-sub">原水泵站 {raw.data?.rawPumps?.length ?? '--'} 座 · {rawIntakeSum != null ? `${fmt(rawIntakeSum, 0)} m³/h` : '待接实测'}</div>
        </div>
        <div className="sup-chain-step">
          <div className="sup-chain-step-hd"><span>水厂制水</span><b style={{ color: supLoadColor(supplyLoad) }}>{supplyLoad != null ? `${fmt(supplyLoad, 1)}%` : '--'}</b></div>
          <div className="sup-chain-step-sub">日供 {k.supplyY != null ? `${fmt(k.supplyY, 2)} 万m³` : '--'} · 送水单耗 {eng.deliveryUnit != null ? `${fmt(eng.deliveryUnit, 2)}` : '--'}</div>
        </div>
        <div className="sup-chain-step">
          <div className="sup-chain-step-hd"><span>管网输配</span><b style={{ color: supRateColor(k.pressRate) }}>{k.pressRate != null ? `${fmt(k.pressRate, 1)}%` : '--'}</b></div>
          <div className="sup-chain-step-sub">RBL {cjj.rblPct != null ? `${fmt(cjj.rblPct, 2)}%` : '--'} · 产销差 {k.nrw != null ? `${fmt(k.nrw, 1)}%` : '--'}</div>
        </div>
        <div className="sup-chain-step">
          <div className="sup-chain-step-hd"><span>二次加压</span><b>{k.phRunning ?? '--'}/{k.pumphouses ?? '--'}</b></div>
          <div className="sup-chain-step-sub">末端保压 · 水质 {k.qualityRate != null ? `${fmt(k.qualityRate, 1)}%` : '--'}</div>
        </div>
      </div>

      <div className="sup-insight-bar">
        <span>全链洞察：日供负荷 <b>{supplyLoad != null ? `${fmt(supplyLoad, 1)}%` : '--'}</b> · 末梢压力达标 <b>{k.pressRate != null ? `${fmt(k.pressRate, 1)}%` : '--'}</b> · 漏损 RBL <b>{cjj.rblPct != null ? `${fmt(cjj.rblPct, 2)}%` : '--'}</b>{k.nrw != null && cjj.rblPct != null ? `（产销差与修正漏损差值 ${fmt(k.nrw - cjj.rblPct, 2)}pp）` : ''}</span>
      </div>
    </HudPanel>

    <HudPanel title={ltab === 'trend' ? '近 30 日供售水与产销差' : ltab === 'hourly' ? '今日 / 昨日逐时总流量' : '分项吨水电耗趋势'}
      icon="chart" flex={1} className="sup-panel-compact-chart"
      ext={<SupSeg value={ltab} onChange={setLtab} options={[['trend', '近30日供售水'], ['hourly', '逐时流量'], ['energy', '电耗']]} />}>
      {ltab === 'trend' ? (trendO ? <Chart option={trendO} emptyHint="需接入日供水/售水计量总表后自动绘制近 30 日曲线" /> : loading)
        : ltab === 'hourly' ? (hourlyO ? <Chart option={hourlyO} emptyHint="需接入出厂总流量瞬时测点后绘制逐时曲线" /> : loading)
          : (energyTrendO ? <Chart option={energyTrendO} emptyHint="需接入取水/送水/二供分项电表后绘制吨水电耗" /> : td ? <Chart option={null} hasData={false} emptyHint="需接入取水/送水/二供分项电表后绘制吨水电耗" /> : loading)}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={rtab === 'plants' ? '水厂设计产能排行' : rtab === 'unit' ? `按${grp}昨日产销差` : '水厂分项吨水电耗'} icon="list"
      ext={<><SupSeg value={rtab} onChange={setRtab} options={[['plants', '水厂产能'], ['unit', '产销差'], ['energy', '电耗']]} /><SupRole perm={perm} /></>} flex={1.05}>
      {rtab === 'plants' ? (
        plantCapItems.length
          ? <div className="sup-rank-wrap">
              <HudRankBar items={plantCapItems} unit="万m³/d" n={1} avg limit={10} onItem={x => focusMapEntity({ id: x.id, name: x.name, preferType: 'plant' })} />
              <div className="sup-rank-foot"><span>合计设计规模 {fmt(k.capacity, 0)} 万m³/d</span><span>共 {plantCapItems.length} 座净水厂</span></div>
            </div>
          : (raw.loading ? loading : <CompactEmpty title="暂无水厂设计产能台账" hint="接入水厂基础台账后自动展示" />)
      ) : rtab === 'unit' ? (
        units?.length
          ? <HudRankBar items={units} unit="%" n={1} avg limit={10} />
          : <CompactEmpty title="暂无下级实测产销差" hint="各分公司及 DMA 分区接入同日供售水计量后自动生成" />
      ) : (
        energyRankO ? <Chart option={energyRankO} /> : td ? <Chart option={null} hasData={false} emptyHint="分项电表与日供水量接入后展示水厂能耗对比" /> : loading
      )}
    </HudPanel>

    <HudPanel title="运行告警与工单态势" icon="bell"
      ext={<div className="sup-ext">
        {k.leakOpen != null && <HudTag c={k.leakOpen > 0 ? 'amber' : 'green'}>待处置工单 {k.leakOpen} 条</HudTag>}
        <span>{d ? `${(d.alarms || []).length} 条告警` : ''}</span>
      </div>} flex={0.95}>
      <div className="sup-alarm-summary">
        <span>水质实测点 <b>{k.qualityKnown ?? '--'}</b> 处</span>
        <span>待闭环漏损单 <b>{k.leakOpen ?? '--'}</b> 项</span>
        <span>缺测测点不触发误报</span>
      </div>
      <HudAlertList items={alarmItems} empty="暂无可信实测超限告警（缺测测点不参与误报）" onItem={a => focusMapEntity({ name: a.raw?.object || a.raw?.unit })} />
    </HudPanel>
  </>

  return <SupStage3D m={m} kpis={kpis} left={panelsOpen ? left : null} right={panelsOpen ? right : null} mapRight={panelsOpen ? 452 : 24} mapBottom={16} mapClassName="sup-safe-map">
    <div className="sup-stage-mid sup-l02-stage">
      <div className="sup-ov-toolbar">
        <div className="sup-ov-toolbar-l">
          <div className="sup-ov-quick-layers" role="group" aria-label="常用图层开关">
            {LAYERS.filter(([key]) => QUICK_LAYERS.includes(key)).map(([key, name, color]) => (
              <button key={key} type="button" className={'sup-8pill' + (on[key] ? ' on' : '')}
                onClick={() => setOn(x => ({ ...x, [key]: !x[key] }))}>
                <i className="sup-pill-dot" style={{ background: color }} />{name}
              </button>
            ))}
          </div>
          <CaliberPopover label="图层" badge={`${activeLayerCount}/${LAYERS.length}`} align="left" width={310} title="供水管网全量图层控制">
            <div className="sup-layer-pop-grid">
              {LAYERS.map(([key, name, color]) => (
                <label key={key} className="sup-layer-pop-item">
                  <input type="checkbox" checked={on[key]} onChange={e => setOn(x => ({ ...x, [key]: e.target.checked }))} />
                  <span className="sup-lg"><i className={key === 'plant' ? 'sq' : key.includes('Pipe') ? 'ln' : ''} style={{ background: color }} />{name}</span>
                </label>
              ))}
            </div>
          </CaliberPopover>
          {(deepLink || focusPt) && <HudTag c="cyan">定位：{(deepLink || focusPt).name}<button type="button" onClick={clearDeepLink} aria-label="清除定位" style={{ marginLeft: 4, background: 'none', border: 0, color: 'inherit', cursor: 'pointer' }}>×</button></HudTag>}
        </div>

        <div className="sup-ov-toolbar-r">
          <CaliberPopover label="图例" align="right" width={360} title="供水管网分级与设施图例">
            <div className="sup-legend-pop">
              <div className="sup-legend-pop-sec">
                <b>管网拓扑链路（环状配水干网）</b>
                <p>水源 → 原水双线 → 水厂 → 环状配水干网 → 支管 → DMA 总表 → 二供泵房；线宽按 DN100–1400 分级，按高/中/低压分区着色。</p>
              </div>
              <div className="sup-legend-pop-sec">
                <b>管网设施与监测点图例</b>
                <div className="sup-legend-chips">
                  <span><i style={{ background: '#a78bfa' }} />阀门井</span>
                  <span><i style={{ background: '#fb923c' }} />消火栓</span>
                  <span><i style={{ background: '#2dd4bf' }} />测压点</span>
                  <span><i style={{ background: '#fbbf24' }} />DMA 总表</span>
                  <span><i style={{ background: '#eab308' }} />流量计</span>
                  <span><i style={{ background: '#60a5fa' }} />水质点</span>
                  <span><i style={{ background: SUP_C.muted }} />缺测测点</span>
                </div>
                <p className="sup-mute">口径提示：产销差 ≠ CJJ 92 漏损率；缺测测点灰色标示且不按正常着色。</p>
              </div>
            </div>
          </CaliberPopover>

          <CaliberPopover label="数据源与口径" badge="4源" align="right" width={390} title="供水总览多源数据口径">
            <div className="t29supf-meta-stack">
              <T29supfMeta data={d} label="总览运行" inline />
              <T29supfMeta data={td} label="漏损 / 电耗" inline />
              <T29supfMeta data={net.data} label="管网拓扑" inline />
              <T29supfMeta data={raw.data} label="原水系统" inline />
            </div>
          </CaliberPopover>

          <P5BPanel domain="supply" topic="overview" title="消火栓 · 表务 · 安全" compact />
          <button type="button" className="sup-8pill" onClick={() => navigate('/supply/rural-supply')}>农村供水</button>
          <button type="button" className={'sup-8pill' + (!panelsOpen ? ' on' : '')} onClick={() => setPanelsOpen(v => !v)}>
            {panelsOpen ? '收起侧栏' : '展开侧栏'}
          </button>
        </div>
      </div>
    </div>
    {nodePop && <SupPop icon={nodePop.icon} title={nodePop.title} sub={nodePop.sub} color={nodePop.color} rows={nodePop.rows} onClose={() => setNodePop(null)} />}
    {profileTarget && <Suspense fallback={null}><HglProfileCard target={profileTarget} network={net.data} onClose={() => setProfileTarget(null)} /></Suspense>}
  </SupStage3D>
}

function HudGaugeKpi({ k, v, sub }) {
  const c = v != null ? supRateColor(v) : undefined
  return <HudKpi kind="gauge" k={k} v={v} unit="%" n={1} pct={v} ringColor={c} color={c} sub={sub || '≥99% 达标'} glow={rateGlow(v)} />
}
