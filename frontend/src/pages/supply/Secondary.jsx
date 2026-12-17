import { t29supfScalar, t29supfReadingText } from './t29supf'
import { T29supfMeta, T29supfRowMeta } from './t29supf-ui'
import { T29supfChart as Chart, T29supfKpi as HudKpi } from './t29supf-ui'
import P5BPanel from '../drainage/P5BPanel'
// 二次供水（T25）：Map3D 叠加连贯供水支管网 + 二供泵房水箱水质（余氯/浊度/液位）+
// 清洗到期天数台账(S07) + 泵运行故障数 + 二供吨水电耗排行(S14/X02) + 八张图导览条(X47)
import React, { Suspense, lazy, useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudAlertList, HudRankBar, HudTag, HudDeepLink, deepLink } from '../../components/hud'
import { addLineLayer, addPointLayer, bindInteraction, setData, setVisible, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { useApi } from '../../api'
import { supApi } from './api'
import EightMapsBar from './EightMapsBar'
import { useStormSim } from '../../components/twin3d/stormSim'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, useSupToast, supStatusTag, supRateColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit, supPie,
} from './common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'
import { HudStage, HudCols } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import PumpDiagnostics, { CleaningCountdown } from './pro/PumpDiagnostics'
import { cleaningState, fitPumpCurve, pumpInput } from './pro/engineering'

const Secondary3D = lazy(() => import('./sec3d/Secondary3D'))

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

export const SUP_PH_ST = { running: ['green', '运行'], standby: ['gray', '备用'], fault: ['red', '故障'], offline: ['yellow', '离线'] }
const ST_COLOR = { running: SUP_C.ok, standby: SUP_C.muted, fault: SUP_C.danger, offline: SUP_C.warn }
const FILTERS = [['all', '全部'], ['alertClean', '异常或临期清洗'], ['highEnergy', '高能耗'], ['fault', '故障'], ['offline', '离线']]
const ST_LV = { fault: 1, offline: 2 }
const HIGH_ENERGY_KWH_M3 = 0.24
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
const qhHealthText = (p, t) => {
  if (!p) return '--'
  if (p.status === 'fault') return '设备故障（暂停实时判定）'
  if (p.status === 'offline') return '通讯离线（暂停实时判定）'
  if (p.status === 'standby') return '备用待命（暂停实时判定）'
  if (p.status !== 'running') return '--'
  const input = pumpInput(p, t, '', '')
  const curve = fitPumpCurve(input)
  if (!curve?.operating) return '工况遥测未接入'
  if (!curve.zone) return '待核验高效区'
  const q = curve.operating[0]
  return q >= curve.zone.qMin && q <= curve.zone.qMax ? '高效区间（参考）' : '偏离高效区'
}
const cleanCycleText = (p, t) => {
  const state = cleaningState(t, p)
  const cycleText = state.cycle > 0 ? `${state.cycle}天周期` : '周期待核验'
  if (state.remaining == null) return `-- (${cycleText})`
  if (state.remaining < 0) return `逾期${Math.abs(state.remaining)}天 (${cycleText})`
  if (state.remaining === 0) return `今日到期 (${cycleText})`
  return `剩余${state.remaining}天 (${cycleText})`
}
const isAlertOrDueClean = (p, t) => {
  if (!p) return false
  if (p.status === 'fault' || p.status === 'offline') return true
  if (p.issues?.length) return true
  const cl = p.status === 'offline' ? null : t29supfScalar(p, 'cl')
  const turb = p.status === 'offline' ? null : t29supfScalar(p, 'turb')
  if ((cl != null && cl < 0.05) || (turb != null && turb > 1)) return true
  if (t?.qualityOk === false) return true
  const clean = cleaningState(t, p)
  return clean.remaining != null && clean.remaining <= 30
}
const isHighEnergyTank = t => t?.kwhPerM3 != null && t?.energyMeta?.source === 'measured' && Number(t.kwhPerM3) > HIGH_ENERGY_KWH_M3

function SecondaryGisBg({ all, tankMap, netData, showPipe, cur, pickRef, mapRef, panelsOpen }) {
  const m = useSupMap3D({ zoom: 10 })
  const { map, ml, ready } = m
  const landmarkRef = useRef(null)
  useEffect(() => { mapRef.current = m; return () => { mapRef.current = null } }, [m, mapRef])
  useEffect(() => {
    if (!ready || !map || !ml) return
    const city = applyCity3DStyle(map)
    addLineLayer(map, 'sec-pipe', { data: EMPTY_FC, colors: { trunk: '#38bdf8', branch: '#2dd4bf' }, widthStops: [[200, 1.2], [500, 2.2], [900, 3.4]], opacity: 0.45, flow: true })
    addPointLayer(map, 'sec-sel', { data: EMPTY_FC, color: '#ffffff', radius: ['get', 'r'], opacity: 0, strokeColor: '#ffffff', strokeWidth: 2.5 })
    addPointLayer(map, 'sec-pt', { data: EMPTY_FC, color: ['get', 'color'], radius: ['get', 'r'], strokeColor: '#021028', strokeWidth: 1.5, opacity: 1 })
    const sFlow = startFlow(map, 'sec-pipe-flow')
    const off = bindInteraction(map, ml, ['sec-pt'], {
      tip: f => {
        const p = f.properties || {}
        const issues = p.issues ? String(p.issues) : ''
        return '<b>' + escapeHtml(p.name) + '</b><br/>' + escapeHtml(p.stText) + ' · ' + escapeHtml(p.mode) + ' · ' + escapeHtml(fmt(p.households, 0)) + ' 户<br/>'
          + '水箱液位 ' + escapeHtml(p.tankText) + ' · 余氯 ' + escapeHtml(p.clText) + ' · 浊度 ' + escapeHtml(p.turbText) + '<br/>'
          + '清洗状态：' + escapeHtml(p.cleanState || '--') + '（剩余 ' + (p.remainDays ?? '--') + ' 天）'
          + (issues ? '<br/><span style="color:' + SUP_C.warn + '">' + escapeHtml(issues) + '</span>' : '')
      },
      onClick: f => { const id = f.properties?.id; if (id != null) pickRef.current(Number(id)) },
    })
    landmarkRef.current = addThreeLandmarkLayer(map, ml, 'sup-sec-3d', { items: [] })
    return () => { city.remove(); landmarkRef.current?.remove(); landmarkRef.current = null; sFlow(); off() }
  }, [ready, map, ml, pickRef])
  useEffect(() => {
    if (!ready || !map) return
    const pipes = (netData?.pipes || []).filter(p => p.path?.length > 1)
    setData(map, 'sec-pipe', fc(pipes.map(p => ({ type: 'Feature', id: p.id, geometry: { type: 'LineString', coordinates: p.path }, properties: { id: p.id, kind: p.isTrunk ? 'trunk' : 'branch', d: p.diameter } }))))
    setVisible(map, ['sec-pipe-base', 'sec-pipe-flow'], showPipe)
  }, [ready, map, netData, showPipe])
  useEffect(() => {
    if (!ready || !map) return
    const ok = all.filter(p => p.lat && p.lng)
    const rank = p => p.status === 'fault' ? 2 : p.issues?.length ? 1 : 0
    setData(map, 'sec-pt', fc([...ok].sort((a, b) => rank(a) - rank(b)).map(p => {
      const t = tankMap.get(p.id)
      return pointFeature(p.lng, p.lat, { id: p.id, name: p.name, status: p.status, stText: SUP_PH_ST[p.status]?.[1] || p.status || '缺测（未接入）', mode: p.mode || '--', households: p.households, outP: p.outP, tank: p.tank, cl: p.cl, turb: p.turb, tankText: t29supfReadingText(p.readings?.tankPct, 0, '%'), clText: t29supfReadingText(p.readings?.cl, 2, 'mg/L'), turbText: t29supfReadingText(p.readings?.turb, 2, 'NTU'), cleanState: t?.cleanState || '--', remainDays: t?.remainDays ?? '--', issues: (p.issues || []).join('、'), color: ST_COLOR[p.status] || SUP_C.muted, r: p.status === 'fault' ? 6.5 : 5 })
    })))
  }, [ready, map, all, tankMap])
  useEffect(() => {
    if (!ready || !map) return
    const c = cur && cur.lat && cur.lng ? cur : null
    setData(map, 'sec-sel', fc(c ? [pointFeature(c.lng, c.lat, { r: 11 })] : []))
  }, [ready, map, cur])
  useEffect(() => {
    if (!ready || !map || !ml) return
    const items = all.filter(p => p.lat && p.lng).map(p => ({ lng: p.lng, lat: p.lat, kind: 'pump', state: p.status === 'fault' ? 'fault' : p.status, name: p.name }))
    landmarkRef.current?.update(items)
  }, [ready, map, ml, all])
  useSupFit3D(m, all.map(p => [p.lng, p.lat]), all.length ? 'ok' : '', { pad: SUP_FIT_PAD })
  return <Map3D m={m} right={panelsOpen ? 452 : 24} bottom={16} className={panelsOpen ? 'sup-safe-map sup-panels-open' : 'sup-safe-map'} />
}

export default function Secondary() {
  const go = useNavigate()
  const { pathname } = useLocation()
  const ov = useApi(() => supApi.secondary(), [])
  const tk = useApi(() => supApi.secondaryTanks(), [])
  const net = useApi(() => supApi.network(), [])
  const perm = usePerm(supApi.perm)
  const [toast, say] = useSupToast()

  const d = ov.data
  const td = tk.data
  const k = d?.kpi || {}
  const tkKpi = td?.kpi || {}
  const all = d?.list || []
  const tanks = td?.tanks || []
  const tankMap = useMemo(() => new Map(tanks.map(t => [t.id, t])), [tanks])

  const [flt, setFlt] = useState('all')
  const [kw, setKw] = useState('')
  const [sel, setSel] = useState(null)
  const [pop, setPop] = useState(false)
  const [metric, setMetric] = useState('qh')
  const [ltab, setLtab] = useState('clean') // clean | unit | mode | kwh
  const [showPipe, setShowPipe] = useState(true)
  const [viewMode, setViewMode] = useState('map')
  const [panelsOpen, setPanelsOpen] = useState(true)
  const [stormOpen, setStormOpen] = useState(false)
  const storm = useStormSim()
  const stormRain = Number(storm.state?.rainMmH) || 0
  const stormActive = stormRain > 0 || Boolean(storm.state?.playing)
  const stormTier = resolveStormTier(stormRain)
  const applyStormTier = t => storm.setParams({ rainMmH: t.rainMmH, durationH: t.durationH, playing: t.rainMmH > 0 ? storm.state.playing : false })

  const filterCounts = useMemo(() => {
    let alertClean = 0, highEnergy = 0, fault = 0, offline = 0
    for (const p of all) {
      const t = tankMap.get(p.id)
      if (isAlertOrDueClean(p, t)) alertClean++
      if (isHighEnergyTank(t)) highEnergy++
      if (p.status === 'fault') fault++
      if (p.status === 'offline') offline++
    }
    return { all: all.length, alertClean, highEnergy, fault, offline }
  }, [all, tankMap])
  const list = useMemo(() => {
    const q = kw.trim().toLowerCase()
    return all.filter(p => {
      const t = tankMap.get(p.id)
      if (flt === 'alertClean' && !isAlertOrDueClean(p, t)) return false
      if (flt === 'highEnergy' && !isHighEnergyTank(t)) return false
      if ((flt === 'fault' || flt === 'offline') && p.status !== flt) return false
      if (q) {
        const hay = `${p.name || ''} ${p.code || ''} ${p.unit || ''}`.toLowerCase()
        if (!hay.includes(q)) return false
      }
      return true
    })
  }, [all, tankMap, flt, kw])
  const exportSecondaryCsv = () => {
    if (!list.length) {
      say('当前筛选条件下暂无可导出的二供泵房数据', true)
      return
    }
    const headers = ['泵房编码', '泵房名称', '所属单位', '运行状态', '进口压力(MPa)', '出口压力(MPa)', '目标压力(MPa)', 'Q-H工况健康状态', '水箱余氯(mg/L)', '水箱浊度(NTU)', '上次清洗日期', '清洗到期周期', '吨水电耗(kWh/m³)']
    const rows = list.map(p => {
      const t = tankMap.get(p.id)
      const isOff = p.status === 'offline'
      const inP = isOff ? null : t29supfScalar(p, 'inP')
      const outP = isOff ? null : t29supfScalar(p, 'outP')
      const cl = isOff ? null : (t29supfScalar(p, 'cl') ?? t29supfScalar(t, 'cl'))
      const turb = isOff ? null : (t29supfScalar(p, 'turb') ?? t29supfScalar(t, 'turb'))
      const kwh = t?.kwhPerM3 != null && t?.energyMeta?.source === 'measured' ? csvNum(t.kwhPerM3, 3) : '--'
      return [
        p.code || '--',
        p.name || '--',
        p.unit || '--',
        SUP_PH_ST[p.status]?.[1] || '--',
        csvNum(inP, 3),
        csvNum(outP, 3),
        csvNum(p.setP, 2),
        qhHealthText(p, t),
        csvNum(cl, 2),
        csvNum(turb, 2),
        p.lastClean || t?.lastClean || '--',
        cleanCycleText(p, t),
        kwh,
      ]
    })
    const day = new Date().toISOString().slice(0, 10)
    downloadCsv(`secondary_pumphouse_ledger_${day}.csv`, headers, rows)
    say(`已导出 ${rows.length} 条二供泵房运行与清洗台账 CSV`)
  }
  const cur = all.find(p => p.id === sel) || list[0] || all[0]
  const curTank = cur && tankMap.get(cur.id)
  const ser = useApi(() => cur ? supApi.phSeries(cur.id) : Promise.resolve(null), [cur?.id])

  const pick = id => { setSel(id); setPop(true) }
  const pickRef = useRef(pick); pickRef.current = pick
  const mapRef = useRef(null)

  const modeO = useMemo(() => d && supPie(d.modes || [], { colors: [SUP_C.aqua, SUP_C.primary, SUP_C.ai], center: ['30%', '52%'], radius: ['46%', '70%'] }), [d])
  const unitO = useMemo(() => d && {
    grid: { left: 76, right: 14, top: 28, bottom: 20 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supValAxis('', { scale: false, minInterval: 1 }),
    yAxis: { ...supCatAxis((d.byUnit || []).map(x => x.name)), inverse: true },
    series: ['running', 'standby', 'offline', 'fault'].map(s => supBar(SUP_PH_ST[s][1], (d.byUnit || []).map(x => x[s]), ST_COLOR[s], { stack: 'a', barMaxWidth: 12, itemStyle: { color: ST_COLOR[s] } })),
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const x = s.series || []
    const base = { grid: { left: 48, right: 46, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis() }
    if (metric === 'press') return { ...base,
      yAxis: supValAxis('MPa'),
      series: [
        supLine('出水压力', x.map(r => [r.ts, t29supfScalar(r, 'outP')]), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191', 0.25) }, markLine: supLimit(s.pumphouse.setP, '设定 ' + fmt(s.pumphouse.setP, 2), SUP_C.ok) }),
        supLine('进水压力', x.map(r => [r.ts, t29supfScalar(r, 'inP')]), SUP_C.primary, { lineStyle: { color: SUP_C.primary, width: 1.5, type: 'dashed' } }),
      ] }
    return { ...base,
      yAxis: [supValAxis('液位 %', { min: 0, max: 100, scale: false }), supValAxis('余氯 mg/L', { position: 'right', splitLine: { show: false } })],
      series: [
        supLine('水箱液位', x.map(r => [r.ts, t29supfScalar(r, 'tank')]), SUP_C.ai, { areaStyle: { color: supGrad('167,139,250', 0.25) } }),
        supLine('水箱余氯', x.map(r => [r.ts, t29supfScalar(r, 'cl')]), SUP_C.ok, { yAxisIndex: 1, markLine: supLimit(0.05, '≥0.05') }),
      ] }
  }, [ser.data, metric])

  const loading = (q, t = q.loading ? '加载中…' : '暂无带来源的历史') => <div className={q.error ? 'hud-empty' : 'loading'}>{q.error || t}</div>
  const items = d && list.map(p => {
    const t = tankMap.get(p.id)
    const kwhText = t?.kwhPerM3 != null && t?.energyMeta?.source === 'measured' ? `${fmt(t.kwhPerM3, 3)} kWh/m³` : '--'
    const cleanText = t?.remainDays != null ? `清洗${t.remainDays < 0 ? '逾期' + Math.abs(t.remainDays) : '余' + t.remainDays}天` : (p.unit || '--')
    return {
      id: p.id, lv: ST_LV[p.status] || (p.issues?.length ? 3 : t?.remainDays != null && t.remainDays < 0 ? 2 : t?.remainDays != null && t.remainDays <= 30 ? 3 : 4),
      tag: supStatusTag(SUP_PH_ST, p.status),
      title: `${p.name} · 泵${t ? `${t.pumpsRunning ?? '--'}/${t.pumpsTotal}` : '--'} · Cl ${t29supfReadingText(p.readings?.cl, 2, 'mg/L')} · ${kwhText}`,
      time: cleanText,
    }
  })

  const cleanItems = tanks.slice(0, 12).map(t => ({
    id: t.id, lv: t.remainDays == null ? 4 : t.remainDays < 0 ? 1 : t.remainDays <= 30 ? 2 : 4,
    tag: <HudTag c={t.remainDays == null ? 'gray' : t.remainDays < 0 ? 'red' : t.remainDays <= 30 ? 'yellow' : 'green'}>{t.cleanState}</HudTag>,
    title: `${t.name} · 容积 ${fmt(t.tankM3, 0)} m³ · Cl ${t29supfReadingText(t.readings?.cl, 2, 'mg/L')} · 浊 ${t29supfReadingText(t.readings?.turb, 2, 'NTU')}`,
    time: t.remainDays == null ? '缺测（未接入清洗日期）' : t.remainDays < 0 ? `超${Math.abs(t.remainDays)}天` : `余${t.remainDays}天`,
  }))
  const groupKwhAvg = tkKpi.avgKwhPerM3
  const kwhRank = tanks.filter(t => t.kwhPerM3 != null && t.energyMeta?.source === 'measured').sort((a, b) => b.kwhPerM3 - a.kwhPerM3).slice(0, 8).map(t => {
    const delta = groupKwhAvg == null ? null : t.kwhPerM3 - groupKwhAvg
    return { id: t.id, name: `${t.name}${delta == null ? '' : ` · ${delta >= 0 ? '+' : ''}${fmt(delta, 3)} 对均值`}`, v: t.kwhPerM3, c: t.kwhPerM3 > 0.24 ? 'warn' : 'ok' }
  })

  const grp = d?.groupBy || '下级单位'
  const oc = k.online != null ? supRateColor(k.online) : undefined
  const off = cur?.status === 'offline'

  const kpis = <HudKpis>
    <SupKpi k="二供泵房总数" icon="building" v={k.total} unit="座" sub={`运行 ${k.running ?? '--'} · 故障 ${k.fault ?? '--'} · ${k.households != null ? fmt(k.households / 1e4, 2) : '--'} 万户`} />
    <HudKpi kind="gauge" k="通讯在线率" icon="activity" v={k.online} unit="%" n={1} pct={k.online} ringColor={oc} color={oc} sub="SCADA/IoT 在线" />
    <HudKpi kind="gauge" k="水箱水质合格率(S07)" icon="drop" v={tkKpi.tankQualityPct} unit="%" n={1} pct={tkKpi.tankQualityPct}
      ringColor={supRateColor(tkKpi.tankQualityPct)} sub="余氯≥0.05 · 浊度≤1.0" />
    <HudKpi kind="dual" k="水箱清洗到期(S07)" icon="clock" n={0} glow={tkKpi.overdueCount ? 'warn' : undefined} sv={[
      { k: '已逾期', v: tkKpi.overdueCount, unit: '座', color: tkKpi.overdueCount ? SUP_C.danger : SUP_C.ok },
      { k: '30天临期', v: tkKpi.dueSoonCount, unit: '座', color: tkKpi.dueSoonCount ? SUP_C.warn : SUP_C.ok },
    ]} />
    <SupKpi k="二供平均吨水电耗(S14)" icon="zap" v={tkKpi.avgKwhPerM3 != null ? fmt(tkKpi.avgKwhPerM3, 3) : null} unit="kWh/m³" c={SUP_C.primary}
      sub={`门禁开启 ${k.door ?? '--'} · 清洗周期180天`} />
  </HudKpis>

  const left = <>
    <HudPanel title={ltab === 'clean' ? '水箱清洗到期与水质(S07)' : ltab === 'unit' ? `按${grp}运行状态` : '加压模式构成'} icon="drop"
      ext={<><SupSeg value={ltab} onChange={setLtab} options={[['clean', '水箱清洗'], ['unit', '运行分布'], ['mode', '模式']]} /><SupRole perm={perm} /></>} flex={1.25}>
      {ltab === 'clean' && <CleaningCountdown station={cur} tank={curTank} className="sup-pro-clean-panel num" />}
      {ltab === 'clean' && <HudAlertList items={cleanItems} empty="暂无水箱台账" onItem={a => pick(a.id)} style={{ fontVariantNumeric: 'tabular-nums' }} />}
      {ltab === 'unit' && (unitO ? <Chart option={unitO} /> : loading(ov))}
      {ltab === 'mode' && (modeO ? <Chart option={modeO} /> : loading(ov))}
    </HudPanel>
    <HudPanel title="二供同日计量吨水电耗排行(S14)" icon="zap" flex={0.9}>
      <HudRankBar items={kwhRank} unit="kWh/m³" n={3} avg={groupKwhAvg} onItem={x => pick(x.id)} empty="暂无电耗数据" />
    </HudPanel>
  </>

  const right = <>
    <HudPanel title="泵房运行与水箱清单" icon="list" flex={1.1}>
      <div style={{ flex: 'none', display: 'flex', flexDirection: 'column', gap: 6, marginBottom: 8 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
          <input className="sup-in" type="search" aria-label="搜索泵房名称" value={kw}
            onChange={e => setKw(e.target.value)} placeholder="搜索泵房名称/编码…"
            style={{ flex: '1 1 110px', height: 26, fontSize: 11.5 }} />
          <button type="button" className="hud-btn sm" disabled={!list.length} onClick={exportSecondaryCsv}
            style={{ height: 26, padding: '0 9px', fontSize: 11.5 }}>导出 CSV</button>
          <button type="button" className="hud-btn sm ghost"
            onClick={() => go(deepLink('/biz/equip', { id: cur?.id, kw: cur?.name }, pathname))}
            style={{ height: 26, padding: '0 9px', fontSize: 11.5 }}>维保设备档案</button>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }} role="group" aria-label="泵房快筛">
          {FILTERS.map(([key, label]) => <button key={key} type="button"
            className={'sup-8pill num' + (flt === key ? ' on' : '')}
            style={{ fontSize: 11, padding: '2px 7px' }}
            onClick={() => setFlt(key)}>{label}({filterCounts[key]})</button>)}
          {(flt !== 'all' || kw.trim()) && <button type="button" className="sup-8pill"
            style={{ fontSize: 11, padding: '2px 6px' }}
            onClick={() => { setFlt('all'); setKw('') }}>重置</button>}
        </div>
      </div>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : <HudAlertList items={items} style={{ fontVariantNumeric: 'tabular-nums' }}
          empty={flt === 'alertClean' ? '暂无异常或30天临期清洗泵房（缺测不评定）' : flt === 'highEnergy' ? '暂无高能耗泵房（>0.24 kWh/m³，缺表计不评定）' : '暂无匹配泵房'}
          onItem={a => { pick(a.id); const p = all.find(x => x.id === a.id); if (p?.lng && p?.lat) mapRef.current?.flyTo([p.lng, p.lat]) }}
          deep={{ to: '/biz/work/alarms', params: { kind: 'pumphouse' }, text: '去业务系统处置泵房预警' }} />}
    </HudPanel>
    <HudPanel title={cur ? cur.name + ' · 工程诊断' : '泵房工程诊断'} icon="activity" flex={1.4} bodyStyle={{ padding: '6px 8px', fontVariantNumeric: 'tabular-nums' }}
      ext={<SupSeg value={metric} onChange={setMetric} options={[['qh', 'Q-H诊断'], ['press', '压力'], ['tank', '液位/余氯']]} />}>
      <T29supfRowMeta row={cur} /><T29supfMeta data={ser.data} />{metric === 'qh' ? <PumpDiagnostics station={cur} tank={curTank} /> : !cur ? (d ? <div className="hud-empty">暂无泵房</div> : loading(ov)) : serO ? <Chart option={serO} /> : loading(ser)}
    </HudPanel>
  </>

  const switchBtn = <button className={'sup-8pill' + (viewMode === '3d' ? ' on' : '')} onClick={() => setViewMode(viewMode === 'map' ? '3d' : 'map')}>{viewMode === 'map' ? '🏗️ 泵房室内 3D 孪生' : '返回城市地图'}</button>
  const safeStageStyle = { position: 'fixed', top: 122, left: 16, right: 16, bottom: 'calc(var(--hud-copilot-safe-h, 60px) + 8px)', zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }
  return <><HudStage bg={viewMode === 'map' ? <SecondaryGisBg all={all} tankMap={tankMap} netData={net.data} showPipe={showPipe} cur={cur} pickRef={pickRef} mapRef={mapRef} panelsOpen={panelsOpen} /> : null}>
    {toast}
    {viewMode === 'map' && <>
    {kpis && <div className="sup-a-top">{kpis}</div>}
    <HudCols left={panelsOpen ? left : null} right={panelsOpen ? right : null} top={112} />
    <div className="sup-stage-mid sup-l02-stage" style={{ fontVariantNumeric: 'tabular-nums' }}>
      <EightMapsBar active="secondary" stage />
      {(stormActive || stormOpen) && <div className="sup-a-float" style={{ borderColor: 'rgba(56,189,248,.45)' }}>
        <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <HudTag c={stormTier.tag}>{stormTier.label}</HudTag>
            <b style={{ color: '#e0f2fe' }}>本地暴雨供水保障推演（非实测）</b>
            <span className="sup-mute">降雨 {Math.round(stormRain)} mm/h · 历时 {(storm.state?.durationH || 0).toFixed(1)}h · 原水浊度{stormTier.turb} · 滤池反冲洗{stormTier.flush} · {stormTier.peak} · 村镇{stormTier.rural}（不覆盖实时压力/水箱余氯/安防实测）</span>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 4, flexWrap: 'wrap' }}>
            {STORM_TIERS.map(t => <button key={t.key} type="button" className={'sup-8pill' + (stormTier.tier === t.tier ? ' on' : '')} onClick={() => applyStormTier(t)}>{t.tier}档</button>)}
            {!stormActive && <button type="button" className="sup-8pill" onClick={() => setStormOpen(false)}>收起</button>}
          </div>
        </div>
      </div>}
      <div className="sup-stage-mid-row">
        <SupFloat pos="tl" style={{ flex: '1 1 360px', maxWidth: panelsOpen ? (pop && cur ? 620 : 940) : 1120 }}>
          <div className="row" style={{ justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              {switchBtn}
              <T29supfMeta data={d} />
            </div>
            <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
              <P5BPanel domain="supply" topic="secondary" title="二供安防 · 门禁 / 水浸 / 烟感" compact />
              <button type="button" className={'sup-8pill' + (stormActive || stormOpen ? ' on' : '')} onClick={() => setStormOpen(v => !v)}>暴雨推演{stormActive ? `(${stormTier.tier}档)` : ''}</button>
              <button type="button" className={'sup-8pill' + (!panelsOpen ? ' on' : '')} onClick={() => setPanelsOpen(v => !v)}>{panelsOpen ? '收起两侧栏' : '展开两侧栏'}</button>
            </div>
          </div>
          <div className="row">
            <label><input type="checkbox" checked={showPipe} onChange={e => setShowPipe(e.target.checked)} />供水管网</label>
            {Object.keys(SUP_PH_ST).map(s => <span key={s} className="sup-lg num"><i style={{ background: ST_COLOR[s] }} />{SUP_PH_ST[s][1]} {k[s] ?? ''}</span>)}
          </div>
        </SupFloat>
        {pop && cur && <SupPop icon="pump" title={cur.name} sub={`${cur.code || ''} · ${cur.unit || ''}`} color={ST_COLOR[cur.status] || SUP_C.muted}
          style={{ flex: 'none' }}
          onClose={() => setPop(false)} rows={[
            ['状态 / 泵组运行', `${SUP_PH_ST[cur.status]?.[1] || cur.status || '缺测（未接入）'} · ${curTank ? `${curTank.pumpsRunning ?? '--'}/${curTank.pumpsTotal}台 (故障${curTank.pumpsFault ?? '--'})` : '--'}`, ST_COLOR[cur.status]],
            ['出水 / 设定压力', off ? '--' : `${fmt(cur.outP, 3)} / ${fmt(cur.setP, 2)} MPa`],
            ['水箱液位 / 容积', off ? '--' : `${fmt(cur.tank, 0)}% / ${curTank ? fmt(curTank.tankM3, 0) + ' m³' : '--'}`],
            ['水箱余氯 / 浊度', off ? '--' : `${fmt(cur.cl, 2)} mg/L · ${fmt(cur.turb, 2)} NTU`, cur.cl != null && !off && cur.cl < 0.05 ? SUP_C.danger : undefined],
            ['水箱清洗到期(S07)', curTank ? `${cur.lastClean}（${curTank.cleanState} · 剩${curTank.remainDays}天）` : `${cur.lastClean}`],
            ['二供吨水电耗(S14)', curTank ? `${fmt(curTank.kwhPerM3, 3)} kWh/m³` : '--'],
          ]}
          foot={<><button className="sup-8pill on" onClick={() => setViewMode('3d')}>🏗️ 泵房室内 3D 孪生</button><HudDeepLink to="/biz/equip/ledger" params={{ id: cur.id }}>去业务系统查看泵房台账</HudDeepLink></>} />}
      </div>
    </div>
    </>}
  </HudStage>
    {viewMode === '3d' && <div className="sup-l02-stage" role="dialog" aria-label="供水三维安全舞台" style={safeStageStyle}><Suspense fallback={<div className="loading">二供泵房三维孪生加载中…</div>}><Secondary3D pumphouse={cur} tank={curTank} dataMeta={d?.dataMeta} security={{ points: [
      { type: 'door', name: '门禁', status: cur?.door ?? null, online: cur?.door != null },
      { type: 'flood', name: '水浸', status: null, online: null },
      { type: 'smoke', name: '烟感', status: null, online: null },
    ] }} onClose={() => setViewMode('map')} /></Suspense></div>}
  </>
}
