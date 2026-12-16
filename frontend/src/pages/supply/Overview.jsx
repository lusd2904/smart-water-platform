import { T29supfMeta } from './t29supf-ui'
import { T29supfChart as Chart, T29supfKpi as HudKpi, T29supfKv as HudKv } from './t29supf-ui'
import { t29supfQualityKnown, t29supfReadingDetail, t29supfReadingText, t29supfState, t29supfValue } from './t29supf'
import P5BPanel from '../drainage/P5BPanel'
// 供水总览（T25 综合一张图）：三维连贯管网（原水管+供水主干/支管+阀门+大口径点+水质点+水厂/DMA 3D柱）
// 八张图主链导览(X47) + CJJ 92 RBL漏损评定摘要(S04) + 供水吨水电耗分项(S14/X02: 取水/送水/二供)
import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudRankBar, HudTag } from '../../components/hud'
import {
  addExtrusionLayer, addLineLayer, addPointLayer, bindInteraction,
  circlePolygon, setData, setVisible, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC,
} from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { fetchIotOnline, iotPick } from '../../lib/iotOnline'
import EightMapsBar from './EightMapsBar'
import { useStormSim } from '../../components/twin3d/stormSim'
import {
  SupFloat, SupKpi, SupSeg, SupRole, usePerm, SupAlarms, SUP_C,
  supNrwColor, supRateColor, SUP_LEGEND, supGrad, supCatAxis, supValAxis, supLine, supBar,
} from './common'
import { SupStage3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'

const STORM_TIERS = [
  { tier: 1, key: 'clear', label: '1档·晴天基准', rainMmH: 0, durationH: 0, tag: 'green', turb: '1.0× 常规', flush: '24h 常规', peak: '常规稳压', rural: '常规巡检' },
  { tier: 2, key: 'light', label: '2档·小雨关注', rainMmH: 10, durationH: 1.0, tag: 'cyan', turb: '1.35× 预升投药', flush: '20h 预加速', peak: '末梢稳压 +0.01MPa', rural: '取水口拦截巡检' },
  { tier: 3, key: 'moderate', label: '3档·中雨警戒', rainMmH: 18, durationH: 1.5, tag: 'blue', turb: '1.85× 强化混凝', flush: '16h 反冲加密', peak: '清水池预蓄削峰 12%', rural: '村镇加氯 +15%' },
  { tier: 4, key: 'heavy', label: '4档·大雨响应', rainMmH: 38, durationH: 2.5, tag: 'yellow', turb: '2.60× 高浊拦截', flush: '12h 双倍反冲', peak: '高需水削峰调压 22%', rural: '山溪浅井防浊溢流' },
  { tier: 5, key: 'storm', label: '5档·暴雨应急', rainMmH: 50, durationH: 3.0, tag: 'orange', turb: '3.40× 应急投加', flush: '9h 轮冲加速', peak: '削峰 32%·备源待命', rural: '联村转供+强消毒' },
  { tier: 6, key: 'extreme', label: '6档·特大暴雨', rainMmH: 90, durationH: 4.5, tag: 'red', turb: '4.50× 极限降浊', flush: '6h 极速反冲', peak: '全链削峰 42%·切备源', rural: '村镇封源防汛保供' },
]
const resolveStormTier = (rainMmH = 0) => {
  const r = Number(rainMmH) || 0
  if (r <= 0) return STORM_TIERS[0]
  if (r < 15) return STORM_TIERS[1]
  if (r < 30) return STORM_TIERS[2]
  if (r < 45) return STORM_TIERS[3]
  if (r < 70) return STORM_TIERS[4]
  return STORM_TIERS[5]
}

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

const nrwCls = v => v == null ? 'muted' : v > 12 ? 'danger' : v > 10 ? 'warn' : 'ok'
const rateGlow = v => v == null ? undefined : v >= 99 ? undefined : v >= 95 ? 'warn' : 'danger'
const PH_COLOR = { running: SUP_C.ok, standby: SUP_C.blue, fault: SUP_C.danger, offline: SUP_C.warn }
const PLANT_R = 260, PLANT_H = 180
const dmaRadius = supply => 450 + Math.min(1300, Math.sqrt(supply || 0) * 6)
const DMA_H_PER_PCT = 90
const HglProfileCard = lazy(() => import('./HglProfileCard'))

export default function Overview() {
  const location = useLocation()
  const navigate = useNavigate()
  const ov = useApi(() => supApi.overview(), [])
  const t25 = useApi(() => supApi.t25Overview(), [])
  const net = useApi(() => supApi.network(), [])
  const raw = useApi(() => supApi.rawWater(), [])
  const perm = usePerm(supApi.perm)
  // 监测在线率统一读 /iot/overview 的供水类设备（后端 iotRates 同口径，已替换原 iotPlaceholder 占位值）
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
  const [zoom, setZoom] = useState(10)
  const [on, setOn] = useState({
    rawPipe: true, supPipe: true, source: true, plant: true,
    dma: true, pumphouse: true, valve: true, quality: false,
  })
  const [ltab, setLtab] = useState('trend') // trend | energy | hourly
  const [rtab, setRtab] = useState('unit') // unit | energy
  const [deepLink, setDeepLink] = useState(null)
  const [panelsOpen, setPanelsOpen] = useState(true)
  const [stormOpen, setStormOpen] = useState(false)
  const storm = useStormSim()
  const stormRain = Number(storm.state?.rainMmH) || 0
  const stormActive = stormRain > 0 || Boolean(storm.state?.playing)
  const stormTier = resolveStormTier(stormRain)
  const applyStormTier = t => storm.setParams({ rainMmH: t.rainMmH, durationH: t.durationH, playing: t.rainMmH > 0 ? storm.state.playing : false })
  useEffect(() => {
    const params = new URLSearchParams(location.search)
    const entry = ['dmaId', 'pipeId', 'stationId', 'plantId'].map(key => [key, params.get(key)]).find(([, value]) => value)
    if (!entry) { setDeepLink(null); return }
    const [key, id] = entry
    const entity = key === 'dmaId' ? (d?.dmaPoints || []).find(x => String(x.id) === id) : key === 'pipeId' ? (net.data?.pipes || []).find(x => String(x.id) === id) : [...(d?.points || []), ...(raw.data?.rawPumps || [])].find(x => String(x.id) === id)
    if (!entity) return
    setDeepLink({ key, id, name: entity.name || entity.code || id })
    if (key === 'dmaId' || key === 'pipeId') setProfileTarget({ [key]: entity.id, name: entity.name })
    if (entity.lng != null && entity.lat != null && map) map.flyTo({ center: [entity.lng, entity.lat], zoom: key === 'pipeId' ? 14 : 12, duration: 900 })
  }, [location.search, d, net.data, raw.data, map])
  const clearDeepLink = () => { navigate(location.pathname, { replace: true }); setDeepLink(null); setProfileTarget(null) }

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
      data: EMPTY_FC, colors: { 高压区: '#f87171', 中压区: '#2dd4bf', 低压区: '#60a5fa' },
      widthStops: [[200, 1.3], [500, 2.4], [900, 3.8]], opacity: 0.82, flow: true,
    })
    map.setPaintProperty('ov-rawpipe-base', 'line-gap-width', 3)
    map.setPaintProperty('ov-rawpipe-base', 'line-width', 1.8)
    map.setPaintProperty('ov-suppipe-base', 'line-opacity', ['interpolate', ['linear'], ['zoom'], 10, ['case', ['==', ['get', 'trunk'], true], 0.95, 0.18], 12, ['case', ['==', ['get', 'trunk'], true], 1, 0.7]])
    map.setPaintProperty('ov-suppipe-flow', 'line-opacity', ['interpolate', ['linear'], ['zoom'], 10, ['case', ['==', ['get', 'trunk'], true], 0.65, 0.1], 12, 0.55])
    addExtrusionLayer(map, 'sup-dma', { data: EMPTY_FC, heightProp: 'h', color: ['get', 'color'], opacity: 0.24 })
    addExtrusionLayer(map, 'sup-plant', { data: EMPTY_FC, heightProp: 'h', color: SUP_C.aqua, opacity: 0.24 })
    addPointLayer(map, 'sup-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.4, opacity: 1 })
    addPointLayer(map, 'ov-dev', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1, opacity: 0.92 })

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
        if (p.ftype === 'pipe') setProfileTarget({ pipeId: p.id, name: p.name })
        else if (p.kind === 'dma' && p.id != null) setProfileTarget({ dmaId: p.id, name: p.name })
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

    const supPipes = on.supPipe ? (net.data?.pipes || []).filter(p => p.path?.length > 1) : []
    setData(map, 'ov-suppipe', fc(supPipes.map(p => ({
      type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path },
      properties: {
        ftype: 'pipe', id: p.id, kind: p.pressZone || '中压区', d: p.diameter || 400, name: p.name, trunk: !!p.isTrunk,
        diameter: p.diameter, pressZone: p.pressZone, flowM3h: p.flowM3h, pressMPa: p.pressMPa,
        flowText: t29supfReadingText(p.readings?.flowM3h, 1, 'm³/h'), pressText: t29supfReadingText(p.readings?.pressMPa, 3, 'MPa'),
      },
    }))))
    setVisible(map, ['ov-suppipe-base', 'ov-suppipe-flow'], on.supPipe)

    const devs = []
    if (on.valve) {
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

  const fitPts = useMemo(() => d ? [...(d.points || []), ...(d.dmaPoints || [])].map(p => [p.lng, p.lat]) : [], [d])
  useSupFit3D(m, fitPts, d && 'ok', { pad: SUP_FIT_PAD })

  const trendO = useMemo(() => d && {
    grid: { left: 44, right: 44, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(d.trend.map(x => x.date)),
    yAxis: [supValAxis('万m³'), supValAxis('%', { position: 'right', splitLine: { show: false } })],
    series: [
      supBar('供水量', d.trend.map(x => x.supply), SUP_C.primary, { barMaxWidth: 8 }),
      supBar('售水量', d.trend.map(x => x.sales), SUP_C.ok, { barMaxWidth: 8 }),
      supLine('产销差率', d.trend.map(x => x.nrw), SUP_C.warn, { yAxisIndex: 1 }),
    ],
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

  const kpis = <HudKpis>
    <SupKpi k="昨日供水" icon="drop" v={k.supplyY != null ? fmt(k.supplyY, 2) : null} unit="万m³" c={SUP_C.aqua}
      sub={`售水 ${k.salesY != null ? fmt(k.salesY, 2) : '--'} 万m³ · 负荷率 ${k.loadRate != null ? fmt(k.loadRate, 1) : '--'}%`} />
    <SupKpi k="CJJ 92 修正漏损率 RBL" icon="trendUp" v={cjj.rblPct != null ? fmt(cjj.rblPct, 2) : null} unit="%"
      c={cjj.rblPct != null ? (cjj.rblPct <= 10 ? SUP_C.ok : cjj.rblPct <= 12 ? SUP_C.warn : SUP_C.danger) : undefined}
      sub={`RWL ${fmt(cjj.rwlPct, 1)}% · 产销差 ${fmt(k.nrw, 1)}% · ${cjj.grade || '--'}级`} />
    <HudGaugeKpi k="服务压力合格率" v={k.pressRate} />
    <HudGaugeKpi k="水质合格率" v={k.qualityRate} />
    <SupKpi k="综合吨水电耗(S14/X02)" icon="zap" v={eng.totalUnit != null ? fmt(eng.totalUnit, 3) : null} unit="kWh/m³" c={SUP_C.primary}
      sub={`取水 ${fmt(eng.intakeUnit, 2)} · 送水 ${fmt(eng.deliveryUnit, 2)} · 二供 ${fmt(eng.secUnit, 2)}`} />
  </HudKpis>

  const left = <>
    <HudPanel title={ltab === 'trend' ? '近 30 日供售水与产销差' : ltab === 'energy' ? '分项吨水电耗趋势(S14)' : '今日 / 昨日逐时流量'}
      icon="chart" flex={1.15} bodyStyle={{ padding: '6px 8px' }}
      ext={<SupSeg value={ltab} onChange={setLtab} options={[['trend', '供售差'], ['energy', '吨水电耗'], ['hourly', '逐时']]} />}>
      {ltab === 'trend' ? (trendO ? <Chart option={trendO} /> : loading)
        : ltab === 'energy' ? (energyTrendO ? <Chart option={energyTrendO} /> : td ? <div className="hud-empty">暂无带来源的历史</div> : loading)
          : (hourlyO ? <Chart option={hourlyO} /> : loading)}
    </HudPanel>

    <HudPanel title="供水设施与物联口径" icon="grid" ext={<HudTag c="cyan">{iotS ? `在线率读物联网 ${iotS.online}/${iotS.devices}` : "缺测（未接入）"}</HudTag>} flex="none">
      <HudKv cols={3} items={[
        { k: '水厂 / 水源', v: `${k.plants ?? '--'} / ${k.sources ?? '--'}`, unit: '座/处' },
        { k: '二供泵房', v: `${k.phRunning ?? '--'}/${k.pumphouses ?? '--'}`, unit: '运行' },
        { k: 'DMA / 阀门', v: `${k.dmas ?? '--'} / ${net.data?.kpi?.valveCount ?? '--'}` },
        { k: '管网总长', v: net.data?.kpi?.pipeKm ?? k.pipeKm, unit: 'km', n: 1 },
        { k: '当前总流量', v: k.flowNow, unit: 'm³/h', n: 0, color: SUP_C.ok },
        { k: '监测在线率', v: iotS?.rate, unit: '%', n: 1 },
      ]} />
    </HudPanel>

    <HudPanel title="今日 / 昨日逐时总流量" icon="wave" flex={0.95} bodyStyle={{ padding: '6px 8px' }}>
      {hourlyO ? <Chart option={hourlyO} /> : loading}
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={rtab === 'unit' ? `按${grp}昨日产销差` : '水厂分项吨水电耗排行(X02)'} icon="list"
      ext={<><SupSeg value={rtab} onChange={setRtab} options={[['unit', '产销差'], ['energy', '电耗分项']]} /><SupRole perm={perm} /></>} flex={1}>
      {rtab === 'unit'
        ? <HudRankBar items={units} unit="%" n={1} avg limit={10} empty="暂无下级单位数据" />
        : (energyRankO ? <Chart option={energyRankO} /> : td ? <div className="hud-empty">暂无带来源的历史</div> : loading)}
    </HudPanel>
    <HudPanel title="运行告警" icon="bell" ext={<span className="sup-ext">{d ? `${(d.alarms || []).length} 条 · 按等级排序` : ''}</span>} flex={1.15}>
      <SupAlarms list={d?.alarms} empty="暂无可信实测告警；缺测不评定" deep={{ to: '/biz/work/alarms', text: '去业务系统处置预警' }} />
    </HudPanel>
  </>

  return <SupStage3D m={m} kpis={kpis} left={panelsOpen ? left : null} right={panelsOpen ? right : null}>
    <P5BPanel domain="supply" topic="overview" title="消火栓 · 表务 · 安全" />
    <EightMapsBar active="overview" stage />
    <div style={{ position: 'absolute', top: 176, left: panelsOpen ? 440 : 20, right: panelsOpen ? 440 : 20, zIndex: 21, pointerEvents: 'none', display: 'flex', flexDirection: 'column', gap: 12 }}>
      {(stormActive || stormOpen) && <div className="sup-a-float" style={{ position: 'relative', left: 'auto', top: 'auto', maxWidth: '100%', borderColor: 'rgba(56,189,248,.45)' }}>
        <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <HudTag c={stormTier.tag}>{stormTier.label}</HudTag>
            <b style={{ color: '#e0f2fe' }}>本地暴雨供水保障推演（非实测）</b>
            <span className="sup-mute">降雨 {Math.round(stormRain)} mm/h · 历时 {(storm.state?.durationH || 0).toFixed(1)}h · 原水浊度{stormTier.turb} · 滤池反冲洗{stormTier.flush} · {stormTier.peak} · 村镇{stormTier.rural}（不覆盖 NRW/RBL 实测）</span>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}>
            {STORM_TIERS.map(t => <button key={t.key} type="button" className={'sup-8pill' + (stormTier.tier === t.tier ? ' on' : '')} onClick={() => applyStormTier(t)}>{t.tier}档</button>)}
            {!stormActive && <button type="button" className="sup-8pill" onClick={() => setStormOpen(false)}>收起</button>}
          </div>
        </div>
      </div>}
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 14, flexWrap: 'wrap' }}>
        <SupFloat pos="tl" style={{ position: 'relative', left: 'auto', top: 'auto', maxWidth: panelsOpen ? 920 : '100%' }}>
          <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <T29supfMeta data={d} /><T29supfMeta data={td} /><T29supfMeta data={net.data} /><T29supfMeta data={raw.data} />
              {deepLink && <HudTag c="cyan">定位：{deepLink.name} · {deepLink.key}<button type="button" onClick={clearDeepLink} aria-label="清除定位" style={{ marginLeft: 4, background: 'none', border: 0, color: 'inherit', cursor: 'pointer' }}>×</button></HudTag>}
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
              <button type="button" className={'sup-8pill' + (stormActive || stormOpen ? ' on' : '')} onClick={() => setStormOpen(v => !v)}>暴雨推演{stormActive ? `(${stormTier.tier}档)` : ''}</button>
              <button type="button" className={'sup-8pill' + (!panelsOpen ? ' on' : '')} onClick={() => setPanelsOpen(v => !v)}>{panelsOpen ? '收起两侧栏' : '展开两侧栏'}</button>
            </div>
          </div>
          <div className="row">{LAYERS.map(([key, n, c]) => <label key={key}>
            <input type="checkbox" checked={on[key]} onChange={e => setOn(x => ({ ...x, [key]: e.target.checked }))} />
            <span className="sup-lg"><i className={key === 'plant' ? 'sq' : key.includes('Pipe') ? 'ln' : ''} style={{ background: c }} />{n}</span></label>)}</div>
          <div className="row sup-mute">连贯三维管网（原水管→水厂→压力分区供水干支管→DMA/泵房/阀门） · 产销差 ≠ CJJ 92 漏损率</div>
        </SupFloat>
      </div>
    </div>
    {profileTarget && <Suspense fallback={null}><HglProfileCard target={profileTarget} network={net.data} onClose={() => setProfileTarget(null)} /></Suspense>}
  </SupStage3D>
}

function HudGaugeKpi({ k, v }) {
  const c = v != null ? supRateColor(v) : undefined
  return <HudKpi kind="gauge" k={k} v={v} unit="%" n={1} pct={v} ringColor={c} color={c} sub="≥99% 达标" glow={rateGlow(v)} />
}
