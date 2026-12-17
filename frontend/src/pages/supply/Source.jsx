import { t29supfScalar, t29supfReadingDetail, t29supfReadingText, t29supfNumber, t29supfState, t29supfTime, t29supfSources } from './t29supf'
import { T29supfMeta, T29supfRowMeta, T29supfVerdict, T29supfChart as Chart, T29supfKpi as HudKpi } from './t29supf-ui'
import P5BPanel from '../drainage/P5BPanel'
// 水源水厂：
// 1. 原水一张图（?view=raw）：A 范式全屏 Map3D「水源→连贯原水管→原水泵站→水厂」+ 取水许可与切换 + 水源在线四项
// 2. 制水生产（?view=plant）：6 阶段高程工艺 SCADA + 过程曲线 + GB 5749-2022 出厂水全项检核
import React, { Suspense, useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { DataTable, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudTag, HudBar, HudDropdown, HudDeepLink, CaliberPopover, deepLink } from '../../components/hud'
import {
  addLineLayer, addPointLayer, bindInteraction,
  setData, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC,
} from '../../components/map3d/layers'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import { useApi } from '../../api'
import { supApi } from './api'
import { useStormSim } from '../../components/twin3d/stormSim'
import {
  SupChainMenu, SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, useSupToast, supLoadColor, supRateColor, SUP_LEGEND, supGrad, SUP_C,
  supTimeAxis, supValAxis, supLine, supLimit,
} from './common'
import { SupStage3D, useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'
import './source.css'
import PlantScada from './pro/PlantScada'

const WaterPlant3D = React.lazy(() => import('./twin3d/WaterPlant3D'))

const CLS = ['', 'Ⅰ', 'Ⅱ', 'Ⅲ', 'Ⅳ', 'Ⅴ']
const loadCls = v => v == null ? 'muted' : v > 100 ? 'danger' : v > 75 ? 'warn' : 'ok'
const rateGlow = v => v == null ? undefined : v >= 99 ? undefined : v >= 95 ? 'warn' : 'danger'
const t29supfSeedText = (value, digits = 0, unit = '', reason = '许可台账缺失') => value == null ? '缺测（' + reason + '）' : fmt(value, digits) + (unit ? ' ' + unit : '')
const PLANT_STAGE_STYLE = { position: 'fixed', top: 122, left: 16, right: 16, bottom: 0, zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }
const HUD_GLASS = { background: 'rgba(11,26,49,.56)' }
const STORM_BANDS = [[8, '小雨'], [18, '中雨'], [35, '大雨'], [50, '暴雨'], [70, '大暴雨'], [Infinity, '特大暴雨']]

const readingShort = (reading, digits = 2, unit = '') => {
  const txt = t29supfReadingText(reading, digits, unit)
  return txt.startsWith('缺测') ? '--' : txt
}
const readingTip = reading => {
  const src = t29supfSources[reading?.source] || '缺测'
  return `${src} · ${t29supfState(reading)} · 采集 ${t29supfTime(reading)}`
}

const SOURCE_FILTERS = [
  ['all', '全部'],
  ['alert', '告警异常'],
]
const csvCell = value => {
  const text = value == null || value === '' ? '--' : String(value)
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
}
const csvNum = (value, digits = 2) => {
  if (value == null || typeof value === 'boolean' || (typeof value === 'string' && value.trim() === '')) return '--'
  const num = Number(value)
  return Number.isFinite(num) ? num.toFixed(digits) : '--'
}
const downloadCsv = (filename, headers, rows) => {
  const lines = [headers.map(csvCell).join(','), ...rows.map(r => r.map(csvCell).join(','))]
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
const latestReadingTime = (row, fallbackMeta) => {
  let latest = -Infinity
  for (const reading of Object.values(row?.readings || {})) {
    const raw = reading?.asOf || reading?.collectedAt
    const parsed = raw ? Date.parse(raw) : NaN
    if (Number.isFinite(parsed) && parsed > latest) latest = parsed
  }
  if (Number.isFinite(latest)) return new Date(latest).toLocaleString('zh-CN', { hour12: false })
  const rowTs = t29supfTime(row)
  if (rowTs !== '--') return rowTs
  return t29supfTime(fallbackMeta)
}
const sourceAlertReasons = src => {
  if (!src) return []
  const reasons = Array.isArray(src.issues) ? [...src.issues] : []
  const turb = t29supfScalar(src, 'turb')
  const level = t29supfScalar(src, 'level')
  const nh3 = t29supfScalar(src, 'nh3')
  const codMn = t29supfScalar(src, 'codMn')
  const ph = t29supfScalar(src, 'ph')
  if (turb != null && turb > 30) reasons.push('浊度偏高')
  if (level != null && src.lowLevel != null && level < src.lowLevel) reasons.push('低于警戒水位')
  if (nh3 != null && nh3 > 1.0) reasons.push('氨氮超限')
  if (codMn != null && codMn > 6.0) reasons.push('高锰酸盐超限')
  if (ph != null && (ph < 6.5 || ph > 8.5)) reasons.push('pH异常')
  if (src.quotaPct != null && src.quotaPct > 85) reasons.push('许可额度预警')
  return reasons
}
const isSourceAlert = src => sourceAlertReasons(src).length > 0
const sourceComplianceText = src => {
  const reasons = sourceAlertReasons(src)
  if (reasons.length) return `告警异常（${reasons.join('、')}）`
  const hasMeasured = ['intake', 'intakeM3h', 'turb', 'nh3', 'cl', 'codMn', 'ph', 'level'].some(k => t29supfScalar(src, k) != null)
  return hasMeasured ? '正常达标' : '待监测（缺测）'
}
const isPlantAlert = plant => {
  if (!plant) return false
  if (plant.ok === false || (plant.load != null && plant.load > 100)) return true
  const turb = t29supfScalar(plant, 'turb')
  const cl = t29supfScalar(plant, 'cl')
  const ph = t29supfScalar(plant, 'ph')
  return (turb != null && turb > 1.0) || (cl != null && cl < 0.3) || (ph != null && (ph < 6.5 || ph > 8.5))
}
const exportSourcesCsv = (rows, fallbackMeta, say) => {
  if (!rows.length) {
    say('当前筛选条件下暂无可导出的水源取水数据', true)
    return
  }
  const headers = ['水源编码', '水源名称', '水源类型', '切换状态', '取水量(m³/h)', '浊度(NTU)', '氨氮(mg/L)', '前加氯/余氯(mg/L)', '高锰酸盐指数(mg/L)', 'pH', '达标状态', '更新时间']
  const body = rows.map(s => [
    s.code || '--',
    s.name || '--',
    s.kind || '--',
    s.switchStatus || '--',
    csvNum(t29supfScalar(s, 'intake') ?? t29supfScalar(s, 'intakeM3h'), 1),
    csvNum(t29supfScalar(s, 'turb'), 2),
    csvNum(t29supfScalar(s, 'nh3'), 2),
    csvNum(t29supfScalar(s, 'cl'), 2),
    csvNum(t29supfScalar(s, 'codMn'), 1),
    csvNum(t29supfScalar(s, 'ph'), 2),
    sourceComplianceText(s),
    latestReadingTime(s, fallbackMeta),
  ])
  const day = new Date().toISOString().slice(0, 10)
  downloadCsv(`source_intake_quality_${day}.csv`, headers, body)
  say(`已导出 ${body.length} 条水源取水监测 CSV`)
}

function stormGrade(rainMmH) {
  const rain = Number(rainMmH) || 0
  if (rain <= 0) return { level: 0, name: '晴天基准' }
  const index = STORM_BANDS.findIndex(([max]) => rain < max)
  const i = index < 0 ? STORM_BANDS.length - 1 : index
  return { level: i + 1, name: STORM_BANDS[i][1] }
}
function supplyStormAdvice(rainMmH, durationH, measuredTurb) {
  const rain = Math.max(0, Number(rainMmH) || 0)
  const hours = Math.max(0, Number(durationH) || 0)
  const intensity = Math.min(1, rain / 100)
  const lag = 1 - Math.exp(-(hours || 0.2) / 1.35)
  const turbUp = rain <= 0 ? 0 : Math.round((8 + 92 * Math.pow(intensity, 1.05)) * (0.35 + 0.65 * Math.max(lag, 0.12)))
  const measured = t29supfNumber(measuredTurb)
  const expect = measured != null ? Math.round((measured + turbUp) * 10) / 10 : null
  const dose = rain <= 0 ? 0 : Math.round((0.3 + turbUp / 16) * 10) / 10
  const backwash = turbUp >= 48 || rain >= 50 ? '立即准备反冲洗，缩短滤程' : turbUp >= 16 || rain >= 18 ? '水损上升时启动反冲洗' : '维持常规反冲洗周期'
  return { turbUp, expect, dose, backwash }
}
function RawStormStrip({ storm, measuredTurb }) {
  const rain = Number(storm.state?.rainMmH) || 0
  if (rain <= 0) return null
  const grade = stormGrade(rain)
  const advice = supplyStormAdvice(rain, storm.state?.durationH, measuredTurb)
  return <div role="status" aria-label="本地暴雨原水推演（非实测）" style={{ flex: 'none', display: 'flex', flexWrap: 'wrap', gap: '4px 12px', alignItems: 'center', marginTop: 4, padding: '5px 10px', borderRadius: 8, border: '1px solid rgba(251,191,36,.45)', background: 'rgba(69,36,8,.42)', color: '#fde68a', fontSize: 12, lineHeight: 1.4 }}>
    <b style={{ color: '#fbbf24' }}>本地暴雨原水推演（非实测）</b>
    <span>{grade.level}/6 档 · {grade.name} · {Math.round(rain)} mm/h · 历时 {(Number(storm.state?.durationH) || 0).toFixed(1)}/6.0 h</span>
    <span>原水浊度预计 +{advice.turbUp} NTU{advice.expect != null ? `（约 ${fmt(advice.expect, 1)} NTU）` : ''}</span>
    <span>混凝剂投加 +{fmt(advice.dose, 1)} mg/L</span>
    <span>反冲洗：{advice.backwash}</span>
  </div>
}

export default function Source() {
  const { pathname, search } = useLocation()
  const go = useNavigate()
  const qView = new URLSearchParams(search).get('view')
  const mode = (qView === 'raw' || (pathname === '/supply/raw' && qView !== 'plant')) ? 'raw' : 'plant'
  const setMode = v => go(`/supply/source?view=${v}`, { replace: true })

  return mode === 'raw' ? <RawWaterView onSwitch={setMode} /> : <PlantProcessView onSwitch={setMode} />
}

// ---------------- 视图一：原水一张图 ----------------
function RawWaterView({ onSwitch }) {
  const go = useNavigate()
  const { pathname } = useLocation()
  const raw = useApi(() => supApi.rawWater(), [])
  const storm = useStormSim()
  const perm = usePerm(supApi.perm)
  const [toast, say] = useSupToast()
  const d = raw.data
  const k = d?.kpi || {}
  const sources = d?.sources || []
  const [selSrc, setSelSrc] = useState(null)
  const [pop, setPop] = useState(false)
  const [panelsOpen, setPanelsOpen] = useState(true)
  const [srcFilter, setSrcFilter] = useState('all') // all | alert
  const [srcQuery, setSrcQuery] = useState('')
  const srcCounts = useMemo(() => ({
    all: sources.length,
    alert: sources.filter(isSourceAlert).length,
  }), [sources])
  const filteredSources = useMemo(() => {
    const kw = srcQuery.trim().toLowerCase()
    return sources.filter(s => {
      if (srcFilter === 'alert' && !isSourceAlert(s)) return false
      if (kw) {
        const hay = `${s.name || ''} ${s.code || ''} ${s.permitNo || ''} ${s.kind || ''}`.toLowerCase()
        if (!hay.includes(kw)) return false
      }
      return true
    })
  }, [sources, srcFilter, srcQuery])
  const curSrc = sources.find(s => s.id === selSrc) || filteredSources[0] || sources[0]
  const ser = useApi(() => curSrc ? supApi.sourceSeries(curSrc.id) : Promise.resolve(null), [curSrc?.id])

  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const landmarkLayer = useRef(null)
  const pick = id => { setSelSrc(id); setPop(true) }
  const pickRef = useRef(pick); pickRef.current = pick

  useEffect(() => {
    if (!ready || !map || !ml) return
    const cityStyle = applyCity3DStyle(map)
    landmarkLayer.current = addThreeLandmarkLayer(map, ml, 'sup-raw-3d', { items: [], lowEnd: m.lowEnd })
    addLineLayer(map, 'raw-pipe', {
      data: EMPTY_FC, colors: { normal: '#38bdf8', backup: '#fb923c', warn: '#f87171' },
      widthStops: [[800, 2.6], [1200, 4], [1800, 5.2]], opacity: 0.9, flow: true,
    })
    addPointLayer(map, 'raw-sel', { data: EMPTY_FC, color: '#ffffff', radius: 15, opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'raw-pt', { data: EMPTY_FC, color: ['get', 'c'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.5, opacity: 1 })
    const stopFlow = startFlow(map, 'raw-pipe-flow')
    const off = bindInteraction(map, ml, ['raw-pt', 'raw-pipe-base'], {
      tip: f => {
        const p = f.properties || {}
        if (p.ftype === 'pipe') return `<b>${escapeHtml(p.name)}</b><br/>管径 DN${p.diameter} · ${fmt(p.lengthKm, 2)} km · 流量 ${escapeHtml(p.flowText)}`
        if (p.kind === 'plant') return `<b>${escapeHtml(p.name)}</b><br/>规模 ${fmt(p.capacity, 0)} 万m³/d · 供水 ${escapeHtml(p.outputText)}`
        if (p.kind === 'pump') return `<b>${escapeHtml(p.name)}</b><br/>运行 ${escapeHtml(p.runningText)} · 出口压力 ${escapeHtml(p.headText)} · ${escapeHtml(p.flowText)}`
        return `<b>${escapeHtml(p.name)}</b>（${escapeHtml(p.srcKind)}）<br/>许可余量 ${escapeHtml(p.remainWanM3 == null ? '缺测（未接入同日计量）' : fmt(p.remainWanM3, 0) + ' 万m³')}<br/>浊度 ${escapeHtml(p.turbText)} · pH ${escapeHtml(p.phText)} · 水温 ${escapeHtml(p.tempText)}`
      },
      onClick: f => {
        const p = f.properties || {}
        if (p.kind === 'source' && p.id) pickRef.current(Number(p.id))
      },
    })
    return () => { stopFlow(); off(); landmarkLayer.current?.remove?.(); landmarkLayer.current = null; cityStyle?.remove?.() }
  }, [ready, map, ml, m.lowEnd])

  useEffect(() => {
    if (!ready || !map || !d) return
    setData(map, 'raw-pipe', fc((d.rawPipes || []).filter(p => p.path?.length > 1).map(p => ({
      type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path },
      properties: { ftype: 'pipe', id: p.id, kind: p.status || 'normal', d: p.diameter, name: p.name, diameter: p.diameter, lengthKm: p.lengthKm, flowM3h: p.flowM3h, flowText: t29supfReadingDetail(p.readings?.flowM3h, 0, 'm³/h') },
    }))))
    setData(map, 'raw-pt', fc([
      ...sources.filter(s => s.lng && s.lat).map(s => pointFeature(s.lng, s.lat, {
        kind: 'source', id: s.id, name: s.name, srcKind: s.kind, remainWanM3: s.remainWanM3, quotaPct: s.quotaPct,
        turb: s.turb, ph: s.ph, temp: s.temp,
        turbText: t29supfReadingDetail(s.readings?.turb, 1, 'NTU'), phText: t29supfReadingDetail(s.readings?.ph, 2), tempText: t29supfReadingDetail(s.readings?.temp, 1, '℃'),
        c: s.issues?.length ? SUP_C.warn : (s.kind === '应急备用' ? SUP_C.orange : SUP_C.primary),
        r: s.kind === '应急备用' ? 7.5 : 9,
      })),
      ...(d.rawPumps || []).filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, {
        kind: 'pump', name: p.name, pumpsOn: p.pumpsOn, pumpsTotal: p.pumpsTotal, headM: p.headM, flowM3h: p.flowM3h,
        runningText: t29supfReadingDetail(p.readings?.pumpsOn, 0, '台'), headText: t29supfReadingDetail(p.readings?.outPressMPa, 3, 'MPa'), flowText: t29supfReadingDetail(p.readings?.flowM3h, 0, 'm³/h'),
        c: p.status === 'running' ? SUP_C.ok : SUP_C.muted, r: 6,
      })),
      ...(d.plants || []).filter(p => p.lng && p.lat).map(p => pointFeature(p.lng, p.lat, {
        kind: 'plant', name: p.name, capacity: p.capacity, output: p.output, outputText: t29supfReadingDetail(p.readings?.output, 0, 'm³/h'), c: SUP_C.aqua, r: 7,
      })),
    ]))
    landmarkLayer.current?.update?.([
      ...sources.filter(s => s.lng && s.lat).map(s => ({
        kind: 'source', id: s.id, name: s.name, lng: s.lng, lat: s.lat,
        state: s.issues?.length ? 'alert' : s.switchStatus,
      })),
      ...(d.rawPumps || []).filter(p => p.lng && p.lat).map(p => ({
        kind: 'pump', id: p.id, name: p.name, lng: p.lng, lat: p.lat, state: p.status,
      })),
      ...(d.plants || []).filter(p => p.lng && p.lat).map(p => ({
        kind: 'waterplant', id: p.id, name: p.name, lng: p.lng, lat: p.lat, state: p.status,
      })),
    ])
  }, [ready, map, d])

  useEffect(() => {
    if (!ready || !map) return
    setData(map, 'raw-sel', fc(curSrc?.lng && curSrc?.lat ? [pointFeature(curSrc.lng, curSrc.lat, {})] : []))
  }, [ready, map, curSrc?.id, d])

  const fitPts = useMemo(() => d ? [...sources, ...(d.plants || [])].map(x => [x.lng, x.lat]) : [], [d])
  useSupFit3D(m, fitPts, d && 'ok', { pad: SUP_FIT_PAD })

  const serO = useMemo(() => {
    const rows = ser.data?.series
    if (!rows?.length) return null
    return {
      grid: { left: 46, right: 46, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis(),
      yAxis: [supValAxis('浊度 NTU'), supValAxis('pH / 水温', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('原水浊度', rows.map(r => [r.ts, t29supfScalar(r, 'turb')]), SUP_C.warn, { areaStyle: { color: supGrad('251,191,36', 0.2) } }),
        supLine('pH', rows.map(r => [r.ts, t29supfScalar(r, 'ph')]), SUP_C.ai, { yAxisIndex: 1 }),
        supLine('水温 ℃', rows.map(r => [r.ts, t29supfScalar(r, 'temp')]), SUP_C.aqua, { yAxisIndex: 1 }),
      ],
    }
  }, [ser.data])

  const srcCols = [
    { k: 'name', t: '水源地', r: r => <span className="sup-ell" style={{ maxWidth: 120 }} title={r.permitNo}>{r.name}</span> },
    { k: 'switchStatus', t: '切换状态', w: 68, r: r => <HudTag c={r.switchStatus === '主供' ? 'green' : r.switchStatus === '待命' ? 'gray' : 'cyan'}>{r.switchStatus ?? '待接入'}</HudTag> },
    { k: 'annualQuotaWanM3', t: '年许可(万m³)', w: 108, r: r => <span className="num">{r.annualQuotaWanM3 != null ? <>{fmt(r.annualQuotaWanM3, 0)} <HudTag c="yellow" title="演示/台账种子">种子</HudTag></> : '--'}</span> },
    { k: 'remainWanM3', t: '已用 / 余量', w: 104, r: r => <span className="num t-aqua" title={r.remainWanM3 == null ? '未接入同日取水计量' : undefined}>{r.ytdIntakeWanM3 != null ? `${fmt(r.ytdIntakeWanM3, 0)} / ${fmt(r.remainWanM3, 0)}` : '待接入计量'}</span> },
  ]

  const kpis = <HudKpis>
    <SupKpi k="水源与原水泵站" icon="drop" v={k.sources != null ? `${k.sources} / ${k.rawPumps}` : null} unit="处/座" sub={`原水干管 ${k.rawPipes ?? '--'} 条`} />
    <SupKpi k="年取水许可总量" icon="clipboard" v={k.annualQuotaWanM3 != null ? fmt(k.annualQuotaWanM3, 0) : null} unit="万m³"
      sub={k.ytdIntakeWanM3 != null ? `已用 ${fmt(k.ytdIntakeWanM3, 0)} 万m³` : '未接入同日取水计量'} />
    <HudKpi kind="gauge" k="许可额度消耗率" icon="gauge" v={k.quotaPct} pct={k.quotaPct} n={1} unit="%" ringColor={k.quotaPct > 85 ? SUP_C.warn : SUP_C.primary}
      sub={k.remainWanM3 != null ? `剩余额度 ${fmt(k.remainWanM3, 0)} 万m³` : '未接入同日计量 · 缺测'} />
    <SupKpi k="主备切换 / 联供" icon="route" v={k.switchingCount} n={0} unit="处" c={SUP_C.aqua} sub="原水管线联通保障" />
    <SupKpi k="水源风险预警" icon="alert" v={k.warnCount} n={0} unit="处" c={k.warnCount ? SUP_C.warn : SUP_C.ok} sub="藻密度 / 水位 / 许可" glow={k.warnCount ? 'warn' : undefined} />
  </HudKpis>

  const left = <>
    <HudPanel title="取水许可台账与切换状态" icon="clipboard" flex={1.1} data-code="S01"
      ext={<><CaliberPopover label="台账口径" align="right" title="取水许可台账说明"><span>年取水许可额度来自「演示/台账种子」，累计已用与余量需接入原水取水流量计同日计量后自动核销。</span></CaliberPopover><SupRole perm={perm} /></>} style={HUD_GLASS}>
      <div style={{ flex: 'none', display: 'flex', flexDirection: 'column', gap: 6, marginBottom: 6 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          <input className="sup-in" type="search" aria-label="搜索水源名称" value={srcQuery}
            onChange={e => setSrcQuery(e.target.value)} placeholder="搜索水源名称/编码…"
            style={{ flex: '1 1 120px', height: 26, fontSize: 11.5 }} />
          <button type="button" className="hud-btn sm" disabled={!filteredSources.length}
            onClick={() => exportSourcesCsv(filteredSources, d?.dataMeta, say)}
            style={{ height: 26, padding: '0 9px', fontSize: 11.5 }}>导出 CSV</button>
          <button type="button" className="hud-btn sm ghost"
            onClick={() => go(deepLink('/biz/work', { tab: 'alarm', sector: 'supply', id: curSrc?.id }, pathname))}
            style={{ height: 26, padding: '0 9px', fontSize: 11.5 }}>巡检/异常处置</button>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }} role="group" aria-label="水源告警快筛">
          {SOURCE_FILTERS.map(([key, label]) => <button key={key} type="button"
            className={'sup-8pill' + (srcFilter === key ? ' on' : '')}
            style={{ fontSize: 11, padding: '2px 7px' }}
            onClick={() => setSrcFilter(key)}>{label}({srcCounts[key]})</button>)}
          {(srcFilter !== 'all' || srcQuery.trim()) && <button type="button" className="sup-8pill"
            style={{ fontSize: 11, padding: '2px 6px' }}
            onClick={() => { setSrcFilter('all'); setSrcQuery('') }}>重置</button>}
        </div>
      </div>
      <div className="sup-tb"><DataTable columns={srcCols} rows={filteredSources} selected={curSrc?.id} onRow={r => pick(r.id)} /></div>
    </HudPanel>
    <HudPanel title="原水泵站运行" icon="pump" flex={0.9} data-code="X42" style={HUD_GLASS}>
      <div className="sup-cards" style={{ gridTemplateColumns: '1fr' }}>
        {(d?.rawPumps || []).map(p => <div key={p.id} className="sup-card">
          <div className="t">
            <b>{p.name}</b>
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <T29supfRowMeta row={p} label="测点" align="right" />
              <HudTag c={p.status === 'running' ? 'green' : 'gray'}>{p.status == null ? '待接入' : p.status === 'running' ? '运行' : '待命'}</HudTag>
            </div>
          </div>
          <div className="d">
            运行 {readingShort(p.readings?.pumpsOn, 0, '台')} / {p.pumpsTotal ?? '--'} 台 · 流量 {t29supfReadingText(p.readings?.flowM3h, 0, 'm³/h')} · 压力 {readingShort(p.readings?.outPressMPa, 3, 'MPa')} · 功率 {readingShort(p.readings?.powerKw, 0, 'kW')}
          </div>
        </div>)}
      </div>
    </HudPanel>
  </>

  const right = <>
    <HudPanel title={curSrc ? `${curSrc.name} · 在线四项监测` : '水源监测'} icon="flask" className="sup-panel-cap" flex="none" data-code="X43" style={HUD_GLASS}
      ext={curSrc ? <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}><T29supfRowMeta row={curSrc} label="在线测点" align="right" /><T29supfMeta data={d} label="总览口径" align="right" /></div> : null}>
      {curSrc ? <div className="sup-kv-compact">
        <div title={readingTip(curSrc.readings?.turb)}><span>原水浊度</span><b>{readingShort(curSrc.readings?.turb, 2, 'NTU')}</b></div>
        <div title={readingTip(curSrc.readings?.cl)}><span>前加氯 / 余氯</span><b>{readingShort(curSrc.readings?.cl, 2, 'mg/L')}</b></div>
        <div title={readingTip(curSrc.readings?.ph)}><span>pH / 水温</span><b>{readingShort(curSrc.readings?.ph, 2)} / {readingShort(curSrc.readings?.temp, 1, '℃')}</b></div>
        <div title={readingTip(curSrc.readings?.nh3)}><span>氨氮 / CODMn</span><b>{readingShort(curSrc.readings?.nh3, 2)} / {readingShort(curSrc.readings?.codMn, 1)}</b></div>
        <div title={readingTip(curSrc.readings?.algae)}><span>藻密度 / 嗅味</span><b>{readingShort(curSrc.readings?.algae, 0)} / {curSrc.odorLevel == null ? '--' : curSrc.odorLevel + '级'}</b></div>
        <div><span>许可余量</span><b className="t-aqua">{curSrc.remainWanM3 == null ? '待接入计量' : fmt(curSrc.remainWanM3, 0) + ' 万m³'}</b></div>
      </div> : <div className="hud-empty">暂无水源</div>}
      <RawStormStrip storm={storm} measuredTurb={curSrc?.turb} />
    </HudPanel>
    <HudPanel title={curSrc ? `${curSrc.name} · 近 24h 水质趋势` : '24h 水质趋势'} icon="activity" flex={1} style={HUD_GLASS} bodyStyle={{ padding: '6px 8px' }}
      ext={<T29supfMeta data={ser.data} label="序列口径" align="right" />}>
      {ser.loading ? <div className="loading">加载中…</div> : <Chart option={serO} emptyHint="接入水源在线浊度/pH/水温历史序列后自动绘图" />}
    </HudPanel>
  </>

  return <SupStage3D m={m} kpis={kpis} left={panelsOpen ? left : null} right={panelsOpen ? right : null} mapRight={panelsOpen ? 452 : 24} mapBottom={16} mapClassName="sup-safe-map">
    {toast}
    <div className="sup-stage-mid sup-l02-stage">
      <div className="sup-ov-toolbar">
        <div className="sup-ov-toolbar-l">
          <SupChainMenu active="raw" />
          <SupSeg value="raw" onChange={onSwitch} options={[['raw', '原水一张图'], ['plant', '制水生产']]} />
        </div>
        <div className="sup-ov-toolbar-r">
          <CaliberPopover label="图例" align="right" width={260} title="原水输配网络图例">
            <div className="sup-legend-chips">
              <span><i style={{ background: '#38bdf8' }} />主供原水管</span>
              <span><i style={{ background: '#fb923c' }} />备用水源连线</span>
              <span><i style={{ background: SUP_C.ok }} />原水泵站</span>
              <span><i style={{ background: SUP_C.aqua }} />自来水厂</span>
            </div>
          </CaliberPopover>
          <P5BPanel domain="supply" topic="source" title="加药 · 反冲洗 · 排泥 · 矾花" compact />
          <T29supfMeta data={d} align="right" />
          <button type="button" className={'sup-8pill' + (!panelsOpen ? ' on' : '')} onClick={() => setPanelsOpen(v => !v)}>{panelsOpen ? '收起侧栏' : '展开侧栏'}</button>
        </div>
      </div>

      <div className="sup-stage-mid-row">
        {pop && curSrc && <SupPop icon="drop" title={curSrc.name} sub={`${curSrc.permitNo || '水源档案'} · ${curSrc.switchStatus || '状态待接入'}`} color={SUP_C.primary}
          onClose={() => setPop(false)} rows={[
            ['取水许可进度', `${t29supfSeedText(curSrc.ytdIntakeWanM3, 0, '万m³', '未接入同日计量')} / ${t29supfSeedText(curSrc.annualQuotaWanM3, 0, '万m³')} (${t29supfSeedText(curSrc.quotaPct, 1, '%', '许可台账缺失')}) · 演示/台账种子`],
            ['水位 / 警戒下限', `${t29supfReadingDetail(curSrc.readings?.level, 2, 'm')} / ${t29supfSeedText(curSrc.lowLevel, 1, 'm', '许可台账缺失')}`],
            ['在线四项', `浊度 ${t29supfReadingDetail(curSrc.readings?.turb, 1, 'NTU')} · 余氯 ${t29supfReadingDetail(curSrc.readings?.cl, 2, 'mg/L')} · pH ${t29supfReadingDetail(curSrc.readings?.ph, 2)} · ${t29supfReadingDetail(curSrc.readings?.temp, 1, '℃')}`],
            ['类别 · 藻密度', `${CLS[curSrc.waterClass] || curSrc.waterClass || '--'}类 · ${t29supfReadingDetail(curSrc.readings?.algae, 0, '万个/L')}`],
          ]} foot={<HudDeepLink to="/biz/work/alarms" params={{ kind: 'source', id: curSrc.id }}>去业务系统查看水源档案</HudDeepLink>} />}
      </div>
    </div>
  </SupStage3D>
}

// ---------------- 视图二：制水生产与出厂全项 ----------------
function PlantProcessView({ onSwitch }) {
  const go = useNavigate()
  const { pathname } = useLocation()
  const sv = useApi(() => supApi.source(), [])
  const raw = useApi(() => supApi.rawWater(), [])
  const storm = useStormSim()
  const perm = usePerm(supApi.perm)
  const [toast, say] = useSupToast()
  const d = sv.data
  const k = d?.kpi || {}
  const plants = d?.plants || []
  const rawSources = raw.data?.sources || d?.sources || []
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('proc') // proc | output | quality
  const [plantView, setPlantView] = useState('2d')
  const [processTab, setProcessTab] = useState('scada')
  const [immersive, setImmersive] = useState(false)
  const [plantFilter, setPlantFilter] = useState('all') // all | alert
  const [plantQuery, setPlantQuery] = useState('')
  const plantCounts = useMemo(() => ({
    all: plants.length,
    alert: plants.filter(isPlantAlert).length,
  }), [plants])
  const filteredPlants = useMemo(() => {
    const kw = plantQuery.trim().toLowerCase()
    return plants.filter(p => {
      if (plantFilter === 'alert' && !isPlantAlert(p)) return false
      if (kw) {
        const hay = `${p.name || ''} ${p.code || ''} ${p.sourceName || ''}`.toLowerCase()
        if (!hay.includes(kw)) return false
      }
      return true
    })
  }, [plants, plantFilter, plantQuery])
  const filteredExportSources = useMemo(() => {
    const kw = plantQuery.trim().toLowerCase()
    return rawSources.filter(s => {
      if (plantFilter === 'alert' && !isSourceAlert(s)) return false
      if (kw) {
        const hay = `${s.name || ''} ${s.code || ''} ${s.permitNo || ''} ${s.kind || ''}`.toLowerCase()
        const linkedPlant = filteredPlants.some(p => Number(p.sourceId) === Number(s.id) || (p.sourceName && p.sourceName === s.name))
        if (!hay.includes(kw) && !linkedPlant) return false
      }
      return true
    })
  }, [rawSources, filteredPlants, plantFilter, plantQuery])
  useEffect(() => {
    if (!immersive) return
    const close = event => { if (event.key === 'Escape') setImmersive(false) }
    window.addEventListener('keydown', close)
    return () => window.removeEventListener('keydown', close)
  }, [immersive])
  const cur = plants.find(p => p.id === sel) || filteredPlants[0] || plants[0]
  const ser = useApi(() => cur ? supApi.plantSeries(cur.id) : Promise.resolve(null), [cur?.id])
  const proc = useApi(() => cur ? supApi.plantProcess(cur.id) : Promise.resolve(null), [cur?.id])
  const loading = <div className={sv.error ? 'hud-empty' : 'loading'}>{sv.error || '加载中…'}</div>

  const pd = proc.data && Number(proc.data.plant?.id) === Number(cur?.id) ? proc.data : null
  const gb = pd?.gb5749 || {}

  const serO = useMemo(() => {
    if (metric === 'proc' && pd?.series?.length) {
      const x = pd.series
      return {
        grid: { left: 48, right: 48, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis(),
        yAxis: [supValAxis('浊度 / 水损'), supValAxis('接触(min) / 液位(%)', { position: 'right', splitLine: { show: false } })],
        series: [
          supLine('沉淀浊度 NTU', x.map(r => [r.ts, t29supfScalar(r, 'coagTurb')]), SUP_C.warn),
          supLine('滤池水损 m', x.map(r => [r.ts, t29supfScalar(r, 'headLoss')]), SUP_C.primary),
          supLine('接触时间 min', x.map(r => [r.ts, t29supfScalar(r, 'contactMin')]), SUP_C.ok, { yAxisIndex: 1, markLine: supLimit(30, '接触≥30min', SUP_C.ok) }),
          supLine('清水池 %', x.map(r => [r.ts, t29supfScalar(r, 'tankPct')]), SUP_C.ai, { yAxisIndex: 1 }),
        ],
      }
    }
    const s = ser.data
    if (!s) return null
    const x = s.series || []
    const base = { grid: { left: 52, right: 50, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis() }
    if (metric === 'output') return { ...base,
      yAxis: supValAxis('m³/h', { scale: false }),
      series: [supLine('出水量', x.map(r => [r.ts, t29supfScalar(r, 'output')]), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191') }, markLine: supLimit(s.capH, '设计能力 ' + fmt(s.capH, 0), SUP_C.orange) })] }
    return { ...base,
      yAxis: [supValAxis('余氯 mg/L'), supValAxis('浊度 NTU', { position: 'right', splitLine: { show: false } })],
      series: [supLine('余氯', x.map(r => [r.ts, t29supfScalar(r, 'cl')]), SUP_C.ok, { markLine: supLimit(0.3, '余氯≥0.3') }), supLine('浊度', x.map(r => [r.ts, t29supfScalar(r, 'turb')]), SUP_C.warn, { yAxisIndex: 1 })] }
  }, [pd, ser.data, metric])

  const gbCols = [
    { k: 'itemName', t: '检测项目(GB 5749)', r: r => <span className="sup-ell" style={{ maxWidth: 165 }} title={r.itemName}>{r.itemName}</span> },
    { k: 'sourceType', t: '来源', w: 112, r: r => {
      const isMeasured = r.source === 'measured'
      const isSeed = r.isDemo || r.source === 'seed'
      return <HudTag c={isMeasured ? 'cyan' : isSeed ? 'yellow' : 'gray'}>{isMeasured ? '实测' : isSeed ? '演示/台账种子' : '缺测'}</HudTag>
    } },
    { k: 'value', t: '记录值', w: 80, r: r => <span className="num" style={{ color: r.source === 'measured' && r.pass === false ? SUP_C.danger : undefined }}>{r.value != null ? `${fmt(r.value, 2)} ${r.unit}` : '--'}</span> },
    { k: 'limitText', t: '国标限值', w: 94, r: r => <span className="num sup-mute">{r.limitText}</span> },
    { k: 'pass', t: '判定', w: 98, r: r => <T29supfVerdict value={r.pass} row={r} /> },
  ]

  const lc = k.load != null ? supLoadColor(k.load) : undefined
  const qc = k.qualityRate != null ? supRateColor(k.qualityRate) : undefined
  const measuredRawTurb = raw.data?.sources?.[0]?.turb

  return <div className="sup-ce sup-source-page sup-l02-stage">
    {toast}
    <div className="sup-fbar sup-src-toolbar">
      <div className="sup-src-toolbar-l">
        <SupChainMenu active="plant" />
        <SupSeg value="plant" onChange={onSwitch} options={[['raw', '原水一张图'], ['plant', '制水与国标水质']]} />
        <HudDropdown value={cur?.id} icon="factory" menuWidth={260} onChange={setSel} label={plants.length ? cur?.name : '暂无水厂'}
          items={plants.map(p => ({ k: p.id, t: p.name, r: `${fmt(p.capacity, 0)} 万m³/d` }))} />
      </div>
      <div className="sup-src-toolbar-r">
        <button type="button" className="hud-btn sm" disabled={!filteredExportSources.length}
          onClick={() => exportSourcesCsv(filteredExportSources, raw.data?.dataMeta || d?.dataMeta, say)}
          style={{ height: 26, padding: '0 10px', fontSize: 11.5 }}>导出水源 CSV</button>
        <button type="button" className="hud-btn sm ghost"
          onClick={() => go(deepLink('/biz/work', { tab: 'alarm', sector: 'supply', id: cur?.id }, pathname))}
          style={{ height: 26, padding: '0 10px', fontSize: 11.5 }}>巡检/异常处置</button>
        <P5BPanel domain="supply" topic="source" title="加药 · 反冲洗 · 排泥 · 矾花" compact />
        <T29supfMeta data={d} align="right" />
      </div>
    </div>

    <HudKpis>
      <SupKpi k="水源与设计规模" icon="drop" v={k.sources} unit="处" sub={`水厂 ${k.plants ?? '--'} 座 · ${fmt(k.capacity, 0)} 万m³/d`} />
      <HudKpi kind="dual" k="水厂当前出水" icon="factory" sv={[
        { k: '折日出水', v: k.output, unit: '万m³/d', n: 2, color: SUP_C.aqua },
        { k: '接触时间(≥30)', v: gb.contactMin, unit: 'min', n: 1, color: gb.contactMin == null ? SUP_C.muted : gb.contactMin >= 30 ? SUP_C.ok : SUP_C.danger },
      ]} />
      <HudKpi kind="gauge" k="综合负荷率" icon="gauge" v={k.load} unit="%" n={1} pct={k.load} ringColor={lc} color={lc} sub={k.load != null ? '出水 / 设计规模' : '待接入出厂流量'} />
      <HudKpi kind="gauge" k="出厂在线达标" icon="shield" v={k.qualityRate} unit="%" n={1} pct={k.qualityRate} ringColor={qc} color={qc} sub={k.qualityRate != null ? 'GB 5749-2022 表4' : '待接入在线水质'} glow={rateGlow(k.qualityRate)} />
      <SupKpi k="GB 5749 全项检核" icon="flask" v={gb.pass != null && gb.testedCount > 0 ? `${gb.pass}/${gb.total}` : '--'} unit="项"
        c={gb.fail ? SUP_C.danger : gb.hasLabData || gb.testedCount > 0 ? SUP_C.ok : SUP_C.warn} glow={gb.fail ? 'danger' : undefined}
        sub={gb.fail ? `超标：${(gb.failedItems || []).join('、')}` : gb.hasLabData || gb.testedCount > 0 ? '全项达标 · 含微生物/毒理' : `台账 ${gb.total ?? '--'} 项 · 待核验化验`} />
    </HudKpis>

    <div className="sup-grid sup-source-grid">
      <HudPanel title={cur ? cur.name + ' · ' + (plantView === '3d' ? '水厂三维孪生' : processTab === 'scada' ? '高程工艺 SCADA' : '工艺过程趋势') : '水厂工艺剖面'} icon="activity"
        data-code="S02"
        className={'sup-plant-panel' + (plantView === '3d' ? ' is-3d' : '') + (immersive ? ' sup-source-stage' : '')}
        style={{ gridColumn: 'span 2', ...(immersive ? PLANT_STAGE_STYLE : {}) }}
        ext={<div className="sup-3d-switch" role="group" aria-label="水厂视图">
          <button type="button" className={plantView === '3d' ? 'on' : ''} aria-pressed={plantView === '3d'} onClick={() => { setPlantView('3d'); setImmersive(true) }}>三维水厂孪生</button>
          <button type="button" className={plantView === '2d' && processTab === 'scada' ? 'on' : ''} aria-pressed={plantView === '2d' && processTab === 'scada'} onClick={() => { setPlantView('2d'); setProcessTab('scada'); setImmersive(false) }}>2D SCADA</button>
          <button type="button" className={plantView === '2d' && processTab === 'trend' ? 'on' : ''} aria-pressed={plantView === '2d' && processTab === 'trend'} onClick={() => { setPlantView('2d'); setProcessTab('trend'); setImmersive(false) }}>过程趋势</button>
          <button type="button" className={'sup-3d-full-toggle' + (immersive ? ' sup-source-return' : '')} aria-pressed={immersive} onClick={() => setImmersive(v => !v)}>{immersive ? '← 返回制水生产' : plantView === '3d' ? '全屏沉浸' : '展开工艺'}</button>
        </div>}>
        {plantView !== '3d' && <RawStormStrip storm={storm} measuredTurb={measuredRawTurb ?? cur?.turb} />}
        {plantView === '3d' ? <div className="sup-3d-wrap">
          <Suspense fallback={<div className="loading">自来水厂三维孪生加载中…</div>}>
            <WaterPlant3D plant={cur} processData={pd} rawData={raw.data} loading={proc.loading} immersive={immersive} />
          </Suspense>
        </div> : !pd ? loading : processTab === 'scada' ? <PlantScada key={cur?.id} plant={cur} process={pd} rawData={raw.data} /> : <>
          <div className="sup-proc">
            {(pd.stages || []).map(st => <div key={st.step} className={'sup-proc-step' + (st.ok === false ? ' bad' : '')}>
              <div className="hd"><span>{st.step}.{st.name}</span><T29supfVerdict value={st.ok} row={st} good="正常" bad="超限" /></div>
              <div className="val">{st.value != null ? fmt(st.value, 2) : '--'} <small style={{ fontSize: 11, color: '#94b2d0', fontWeight: 400 }}>{st.unit}</small></div>
              <div className="sub">{st.metric} · {st.limit}</div>
            </div>)}
          </div>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            <SupSeg value={metric} onChange={setMetric} options={[['proc', '工艺过程(浊度/水损/接触/液位)'], ['output', '出水量'], ['quality', '余氯/浊度']]} />
            <div style={{ marginLeft: 'auto', display: 'inline-flex', alignItems: 'center', gap: 6 }}>
              <T29supfMeta data={pd} label="过程口径" align="right" />
            </div>
          </div>
          <div style={{ flex: 1, minHeight: 120, marginTop: 6 }}><Chart option={serO} emptyHint="接入水厂工艺 SCADA 历史序列后绘制曲线" /></div>
        </>}
      </HudPanel>

      <HudPanel title={`水厂运行列表（${filteredPlants.length}/${plants.length} 座）`} icon="factory" ext={<SupRole perm={perm} />} style={HUD_GLASS}>
        <div style={{ flex: 'none', display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', marginBottom: 6 }}>
          <input className="sup-in" type="search" aria-label="搜索水厂或水源名称" value={plantQuery}
            onChange={e => setPlantQuery(e.target.value)} placeholder="搜索水厂/水源名称…"
            style={{ flex: '1 1 130px', height: 26, fontSize: 11.5 }} />
          <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }} role="group" aria-label="水厂告警快筛">
            {SOURCE_FILTERS.map(([key, label]) => <button key={key} type="button"
              className={'sup-8pill' + (plantFilter === key ? ' on' : '')}
              style={{ fontSize: 11, padding: '2px 7px' }}
              onClick={() => setPlantFilter(key)}>{label}({plantCounts[key]})</button>)}
            {(plantFilter !== 'all' || plantQuery.trim()) && <button type="button" className="sup-8pill"
              style={{ fontSize: 11, padding: '2px 6px' }}
              onClick={() => { setPlantFilter('all'); setPlantQuery('') }}>重置</button>}
          </div>
        </div>
        {!d ? loading : !filteredPlants.length ? <div className="hud-empty">{plantFilter === 'alert' ? '暂无告警异常水厂（缺测不误报）' : '暂无匹配水厂'}</div> : <div className="sup-cards sup-plant-list">
          {filteredPlants.map(p => <div key={p.id} className={'sup-card sup-plant-card' + (cur?.id === p.id ? ' on' : '')} onClick={() => setSel(p.id)}>
            <div className="t">
              <b title={p.name}>{p.name}</b>
              <div className="sup-plant-badges">
                <span className="sup-cap-chip">{fmt(p.capacity, 0)} 万m³/d</span>
                {(p.stages || []).length > 0 && <span className="sup-proc-chip" title={(p.stages || []).join(' + ')}>{(p.stages || []).slice(0, 2).join('+')}</span>}
                <T29supfVerdict value={p.ok} row={p} good="在线" bad="超限" />
              </div>
            </div>
            {p.load != null
              ? <HudBar v={p.load} max={100} unit="%" n={0} c={loadCls(p.load)} />
              : <div className="sup-plant-sub">水源：{p.sourceName || '--'} · 实时负荷待接入</div>}
            <div className="sup-plant-metrics">
              <span title={readingTip(p.readings?.turb)}>浊度 <b>{readingShort(p.readings?.turb, 2, 'NTU')}</b></span>
              <span title={readingTip(p.readings?.cl)}>余氯 <b>{readingShort(p.readings?.cl, 2, 'mg/L')}</b></span>
              <span title={readingTip(p.readings?.press)}>压力 <b>{readingShort(p.readings?.press, 3, 'MPa')}</b></span>
            </div>
          </div>)}
        </div>}
      </HudPanel>

      <HudPanel title={cur ? `${cur.name} · 出厂水 GB 5749-2022 全项` : 'GB 5749 全项'} icon="flask" style={HUD_GLASS} data-code="S03/X44"
        ext={<div className="sup-ext">
          <CaliberPopover label="检核口径" align="right" width={360} title="GB 5749-2022 出厂水检核口径">
            <div className="t29supf-pop-row"><span>执行标准</span><b>{gb.standard || 'GB 5749-2022'}</b></div>
            <div className="t29supf-pop-note">{gb.note || '既有化验表缺少可校验来源，不进入全项合格率或考核'}</div>
          </CaliberPopover>
          <T29supfMeta data={pd} label="数据口径" align="right" />
          <HudTag c={gb.allPass ? 'green' : !gb.hasLabData && !gb.testedCount ? 'yellow' : 'red'}>
            {gb.allPass ? '全部合格' : !gb.hasLabData && !gb.testedCount ? '待核验化验' : `超标 ${gb.fail || 0} 项`}
          </HudTag>
        </div>}>
        <div className="sup-tb"><DataTable columns={gbCols} rows={gb.items} rowKey="id" /></div>
      </HudPanel>
    </div>
  </div>
}
