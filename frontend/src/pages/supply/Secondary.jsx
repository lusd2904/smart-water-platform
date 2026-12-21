import { t29supfScalar, t29supfReadingText, t29supfNumber } from './t29supf'
import { T29supfMeta, T29supfRowMeta } from './t29supf-ui'
import { T29supfChart as Chart, T29supfKpi as HudKpi } from './t29supf-ui'
import P5BPanel from '../drainage/P5BPanel'
// 二次供水（T25）：Map3D 叠加连贯供水支管网 + 二供泵房水箱水质（余氯/浊度/液位）+
// 清洗到期天数台账(S07) + 泵运行故障数 + 二供吨水电耗排行(S14/X02) + 八张图导览条(X47)
import React, { Suspense, lazy, useEffect, useMemo, useRef, useState } from 'react'
import { fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudAlertList, HudRankBar, HudTag } from '../../components/hud'
import { addLineLayer, addPointLayer, bindInteraction, setData, setVisible, startFlow, fc, pointFeature, escapeHtml, EMPTY_FC } from '../../components/map3d/layers'
import { http, useApi } from '../../api'
import { supApi } from './api'
import { useStormSim } from '../../components/twin3d/stormSim'
import {
  SupFloat, SupPop, SupKpi, SupSeg, SupRole, usePerm, supStatusTag, supRateColor, SUP_C,
  SUP_LEGEND, supGrad, supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit, supPie,
} from './common'
import { useSupMap3D, useSupFit3D, SUP_FIT_PAD } from './stage3d'
import { HudStage, HudCols } from '../../components/hud'
import Map3D from '../../components/map3d/Map3D'
import { applyCity3DStyle, addThreeLandmarkLayer } from '../../components/map3d/scene3d'
import PumpDiagnostics, { CleaningCountdown } from './pro/PumpDiagnostics'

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
const FILTERS = [['all', '全部'], ['issue', '有异常'], ['fault', '故障'], ['offline', '离线']]
const ST_LV = { fault: 1, offline: 2 }

function safeFly(mObj, lngLat, zoom, panelsOpen = true) {
  const mapInst = mObj?.map
  if (!mapInst || !Array.isArray(lngLat) || lngLat[0] == null || lngLat[1] == null) return
  const side = panelsOpen ? (typeof window !== 'undefined' && window.innerWidth <= 1600 ? 360 : 430) : 40
  const padding = { top: 185, right: side, bottom: 240, left: side }
  const targetZoom = zoom ?? Math.max(mapInst.getZoom?.() || 10, 12.6)
  if (typeof mapInst.easeTo === 'function') {
    if (mObj.lowEnd) mapInst.jumpTo({ center: lngLat, zoom: targetZoom, padding })
    else mapInst.easeTo({ center: lngLat, zoom: targetZoom, padding, duration: 700 })
  } else {
    mObj.flyTo?.(lngLat, targetZoom)
  }
}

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

const T58_METRIC_LABELS = {
  avg_ct_value: 'CT均值', avg_ct_required: 'CT要求值', passed_ct_pass: 'CT达标数',
  avg_pass_rate_pct: '合格率均值(%)', avg_report_type: '报告类别数',
  avg_svi_ml_g: 'SVI均值(mL/g)', avg_current_tmp_kpa: '跨膜压差均值(kPa)', avg_decay_rate_pct: '膜衰减率均值(%)',
  avg_recovery_rate_pct: 'CIP恢复率均值(%)', avg_total_fee_yuan: '加价金额均值(元)', avg_supplied_wan_m3: '再生水供水量均值(万m³)', avg_dry_solids_out_t: '干基出泥(t)',
  avg_water_test_passed: '水质复核通过数', passed_water_test_passed: '水质复核通过数', avg_overflow_vol_m3: '溢流量均值(m³)', avg_actual_length_m: '清疏长度均值(m)', avg_sludge_m3: '清淤量均值(m³)',
  avg_return_period_yr: '设计重现期(年)', avg_storage_fill_pct: '调蓄池充满率(%)', avg_est_overflow_wan_m3: '预计溢流量(万m³)',
  avg_latest_value: '最新监测值', avg_measured_val: '实测值', avg_actual_flow_m3s: '实测生态流量(m³/s)', avg_min_eco_flow_m3s: '生态流量下限(m³/s)', avg_guarantee_rate_pct: '生态流量达标率(%)',
  passed_qualified: '强检合格数', statusCounts: '检定状态', clean_statusCounts: '洗消状态', report_typeCounts: '报告类别',
  diag_statusCounts: '诊断状态', health_statusCounts: '膜健康状态', clean_modeCounts: 'CIP方式', contract_statusCounts: '合同状态', bill_statusCounts: '账单状态', customer_statusCounts: '用户状态', batch_statusCounts: '处置状态',
  rec_statusCounts: '整治状态', record_typeCounts: '事件类型', response_statusCounts: '控排状态', sim_statusCounts: '推演状态', sensor_typeCounts: '测点类型', safety_statusCounts: '安全状态', reading_gradeCounts: '读数等级', severity_gradeCounts: '险情等级', incident_statusCounts: '处置状态', cmd_statusCounts: '调度状态', eco_statusCounts: '生态状态', plan_stageCounts: '配水阶段',
}
const T58_STATUS_LABELS = {
  planned: '计划中', irrigating: '灌溉中', settled: '已结算', mild: '轻旱', moderate: '中旱', severe: '重旱', normal: '正常', warning: '预警', alert: '告警', critical: '严重', safe: '安全', unsafe: '不安全',
  open: '待处理', pending: '待处理', processing: '处理中', rectifying: '整治中', rectified: '已整治', completed: '已完成', closed: '已闭环', qualified: '合格', unqualified: '不合格', pass: '通过', passed: '通过', fail: '未通过', failed: '未通过',
  running: '运行中', operating: '运行中', stopped: '已停止', active: '有效', signed: '已签约', effective: '生效', expired: '已到期', unpaid: '未缴费', paid: '已缴费', controlled: '已控排', control: '控排中', uncontrolled: '未控排',
  filtration: '过滤', backwash: '反冲洗', chemical: '化学清洗', physical: '物理清洗', finished: '已完成', issued: '已下达', executed: '已执行', cancelled: '已取消',
}
const t58MetricText = (metric, value) => {
  const label = T58_METRIC_LABELS[metric]
  if (!label) return null
  if (metric.endsWith('Counts') && value && typeof value === 'object') {
    const entries = Object.entries(value).map(([name, count]) => [T58_STATUS_LABELS[name] || (/^[a-z0-9_ -]+$/i.test(name) ? '其他' : name), count])
    return label + '：' + entries.map(([name, count]) => name + ' ' + count).join(' / ')
  }
  return label + '：' + (value == null ? '--' : value)
}

function T58Posture({ path, title, items }) {
  const q = useApi(() => http.get(path), [])
  return <section aria-label={title} style={{ display: 'grid', gridColumn: '1/-1', gap: 5, padding: '8px 10px', minWidth: 0, maxHeight: 152, overflowY: 'auto', overflowWrap: 'anywhere', border: '1px solid rgba(56,189,248,.2)', borderRadius: 8, background: 'rgba(5,16,34,.82)', color: '#dbeafe', fontSize: 11 }}>
    <b>{title}</b>
    {q.loading ? <span>读取中…</span> : q.error ? <span>态势暂不可用</span> : items.map(([key, label]) => {
      const row = q.data?.metrics?.[key]
      const details = row ? Object.entries(row).map(([metric, value]) => t58MetricText(metric, value)).filter(Boolean).join(' · ') : ''
      return <div key={key} style={{ display: 'grid', gridTemplateColumns: 'minmax(0,1fr) auto', gap: '2px 8px' }}><span>{label}</span><span>{row?.count == null ? '--' : row.count + ' 条'}</span>{row && <small style={{ gridColumn: '1/-1', color: '#94a3b8' }}>{details || '--'}</small>}</div>
    })}
  </section>
}
export default function Secondary() {
  const ov = useApi(() => supApi.secondary(), [])
  const tk = useApi(() => supApi.secondaryTanks(), [])
  const net = useApi(() => supApi.network(), [])
  const perm = usePerm(supApi.perm)

  const d = ov.data
  const td = tk.data
  const k = d?.kpi || {}
  const tkKpi = td?.kpi || {}
  const all = d?.list || []
  const tanks = td?.tanks || []
  const tankMap = useMemo(() => new Map(tanks.map(t => [t.id, t])), [tanks])

  const [flt, setFlt] = useState('all')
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

  const list = useMemo(() => all.filter(p => flt === 'all' || (flt === 'issue' ? p.issues?.length : p.status === flt)), [all, flt])
  const cur = all.find(p => p.id === sel) || list[0] || all[0]
  const curTank = cur && tankMap.get(cur.id)
  const ser = useApi(() => cur ? supApi.phSeries(cur.id) : Promise.resolve(null), [cur?.id])

  const mapRef = useRef(null)
  const pick = id => {
    setSel(id)
    setPop(true)
    const p = all.find(x => x.id === id)
    if (p?.lng && p?.lat) safeFly(mapRef.current, [p.lng, p.lat], 12.6, panelsOpen)
  }
  const pickRef = useRef(pick); pickRef.current = pick

  useEffect(() => {
    if (!pop) return
    const onKey = e => { if (e.key === 'Escape') setPop(false) }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [pop])

  const secDiag = useMemo(() => {
    const pts = ser.data?.series || []
    const clVals = pts.map(r => t29supfScalar(r, 'cl')).filter(v => v != null)
    const outVals = pts.map(r => t29supfScalar(r, 'outP')).filter(v => v != null)
    const setP = t29supfNumber(cur?.setP)
    const clMin = clVals.length ? Math.min(...clVals) : null
    const clMax = clVals.length ? Math.max(...clVals) : null
    const clDrop = clMin != null && clMax != null ? clMax - clMin : null
    const pAmp = outVals.length ? Math.max(...outVals) - Math.min(...outVals) : null
    const passPts = setP != null && outVals.length ? outVals.filter(v => v >= setP * 0.9 && v <= setP * 1.15).length : null
    const holdRate = passPts != null ? (passPts / outVals.length) * 100 : null
    return { clMin, clDrop, pAmp, holdRate }
  }, [ser.data, cur?.setP])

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
    <HudKpi kind="gauge" k="水箱水质合格率" icon="drop" v={tkKpi.tankQualityPct} unit="%" n={1} pct={tkKpi.tankQualityPct}
      ringColor={supRateColor(tkKpi.tankQualityPct)} sub="余氯≥0.05 · 浊度≤1.0" />
    <HudKpi kind="dual" k="水箱清洗消毒周期" icon="clock" n={0} glow={tkKpi.overdueCount ? 'warn' : undefined} sv={[
      { k: '已逾期', v: tkKpi.overdueCount, unit: '座', color: tkKpi.overdueCount ? SUP_C.danger : SUP_C.ok },
      { k: '30天临期', v: tkKpi.dueSoonCount, unit: '座', color: tkKpi.dueSoonCount ? SUP_C.warn : SUP_C.ok },
    ]} />
    <SupKpi k="二供平均吨水电耗" icon="zap" v={tkKpi.avgKwhPerM3 != null ? fmt(tkKpi.avgKwhPerM3, 3) : null} unit="kWh/m³" c={SUP_C.primary}
      sub={`门禁开启 ${k.door ?? '--'} · 清洗周期180天`} />
  </HudKpis>

  const left = <>
    <T58Posture path="/cockpit/sector/supply-deep" title="二供合规态势" items={[["secondaryCleaning","水箱洗消合格"],["meterVerification","大表强检"],["meterVerifyLogs","检定记录"]]} />
    <HudPanel title={ltab === 'clean' ? '水箱定期清洗消毒与水质' : ltab === 'unit' ? `按${grp}运行状态` : '加压模式构成'} icon="drop"
      ext={<><SupSeg value={ltab} onChange={setLtab} options={[['clean', '水箱清洗'], ['unit', '运行分布'], ['mode', '模式']]} /><SupRole perm={perm} /></>} flex={1.25}>
      {ltab === 'clean' && <CleaningCountdown station={cur} tank={curTank} className="sup-pro-clean-panel num" />}
      {ltab === 'clean' && <HudAlertList items={cleanItems} empty="暂无水箱台账" onItem={a => pick(a.id)} style={{ fontVariantNumeric: 'tabular-nums' }} />}
      {ltab === 'unit' && (unitO ? <Chart option={unitO} /> : loading(ov))}
      {ltab === 'mode' && (modeO ? <Chart option={modeO} /> : loading(ov))}
    </HudPanel>
    <HudPanel title="同日计量吨水电耗排行" icon="zap" flex={0.9}>
      <HudRankBar items={kwhRank} unit="kWh/m³" n={3} avg={groupKwhAvg} onItem={x => pick(x.id)} empty="暂无电耗数据" />
    </HudPanel>
  </>

  const right = <>
    <HudPanel title="泵房运行与水箱清单" icon="list" flex={1.1} ext={<SupSeg value={flt} onChange={setFlt} options={FILTERS} />}>
      {ov.error ? <div className="hud-empty">{ov.error}</div>
        : <HudAlertList items={items} style={{ fontVariantNumeric: 'tabular-nums' }}
          empty={flt === 'issue' ? '暂无已确认异常；缺测不评定' : '暂无泵房'}
          onItem={a => pick(a.id)} />}
    </HudPanel>
    <HudPanel title={cur ? cur.name + ' · 运行与保压诊断' : '泵房运行与保压诊断'} icon="activity" flex={1.4} bodyStyle={{ padding: '6px 8px', fontVariantNumeric: 'tabular-nums' }}
      ext={<SupSeg value={metric} onChange={setMetric} options={[['qh', 'Q-H诊断'], ['press', '压力'], ['tank', '液位/余氯']]} />}>
      <T29supfRowMeta row={cur} /><T29supfMeta data={ser.data} />
      <div className="sup-warn-grid" style={{ marginBottom: 6 }}>
        <div className={'sup-warn-pill ' + (secDiag.clMin == null ? 'muted' : secDiag.clMin < 0.05 ? 'danger' : 'ok')}>
          <span>水箱余氯衰减</span>
          <b>{secDiag.clDrop != null ? `降幅 ${fmt(secDiag.clDrop, 2)}` : '--'}{secDiag.clMin != null ? ` · 末 ${fmt(secDiag.clMin, 2)}mg/L` : ''}</b>
        </div>
        <div className={'sup-warn-pill ' + (secDiag.pAmp == null ? 'muted' : secDiag.pAmp > 0.12 ? 'warn' : 'ok')}>
          <span>高峰压力波动</span>
          <b>{secDiag.pAmp != null ? `Δ ${fmt(secDiag.pAmp, 3)} MPa` : '--'}</b>
        </div>
        <div className={'sup-warn-pill ' + (secDiag.holdRate == null ? 'muted' : secDiag.holdRate < 95 ? 'warn' : 'ok')}>
          <span>居民端保压达标</span>
          <b>{secDiag.holdRate != null ? `${fmt(secDiag.holdRate, 1)}%` : '--'}</b>
        </div>
      </div>
      {metric === 'qh' ? <PumpDiagnostics station={cur} tank={curTank} /> : !cur ? (d ? <div className="hud-empty">暂无泵房</div> : loading(ov)) : serO ? <Chart option={serO} /> : loading(ser)}
    </HudPanel>
  </>

  const switchBtn = <button className={'sup-8pill' + (viewMode === '3d' ? ' on' : '')} onClick={() => setViewMode(viewMode === 'map' ? '3d' : 'map')}>{viewMode === 'map' ? '泵房室内 3D 孪生' : '返回城市地图'}</button>
  const safeStageStyle = { position: 'fixed', top: 122, left: 16, right: 16, bottom: 'calc(var(--hud-copilot-safe-h, 60px) + 8px)', zIndex: 32, borderRadius: 12, overflow: 'hidden', background: '#040b16', border: '1px solid rgba(56,189,248,.32)', boxShadow: '0 14px 42px rgba(0,0,0,.55)' }
  return <><HudStage bg={viewMode === 'map' ? <SecondaryGisBg all={all} tankMap={tankMap} netData={net.data} showPipe={showPipe} cur={cur} pickRef={pickRef} mapRef={mapRef} panelsOpen={panelsOpen} /> : null}>
    {viewMode === 'map' && <>
    {kpis && <div className="sup-a-top">{kpis}</div>}
    <HudCols left={panelsOpen ? left : null} right={panelsOpen ? right : null} top={112} />
    <div className="sup-stage-mid sup-l02-stage" style={{ fontVariantNumeric: 'tabular-nums' }}>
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
        <SupFloat pos="tl" style={{ flex: '1 1 360px', maxWidth: panelsOpen ? 940 : 1120 }}>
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
      </div>
    </div>
    {pop && cur && <SupPop icon="pump" title={cur.name} sub={`${cur.unit || '二供泵房'} · ${cur.mode || '常规加压'}`} color={ST_COLOR[cur.status] || SUP_C.muted}
      onClose={() => setPop(false)} rows={[
        ['状态 / 泵组运行', `${SUP_PH_ST[cur.status]?.[1] || cur.status || '缺测（未接入）'} · ${curTank ? `${curTank.pumpsRunning ?? '--'}/${curTank.pumpsTotal}台 (故障${curTank.pumpsFault ?? '--'})` : '--'}`, ST_COLOR[cur.status]],
        ['出水 / 设定压力', off ? '--' : `${fmt(cur.outP, 3)} / ${fmt(cur.setP, 2)} MPa`],
        ['水箱液位 / 容积', off ? '--' : `${fmt(cur.tank, 0)}% / ${curTank ? fmt(curTank.tankM3, 0) + ' m³' : '--'}`],
        ['水箱余氯 / 浊度', off ? '--' : `${fmt(cur.cl, 2)} mg/L · ${fmt(cur.turb, 2)} NTU`, cur.cl != null && !off && cur.cl < 0.05 ? SUP_C.danger : undefined],
        ['水箱清洗消毒', curTank ? `${cur.lastClean || '--'}（${curTank.cleanState} · 剩${curTank.remainDays}天${curTank.cleanResult ? ' · ' + curTank.cleanResult : ''}）` : `${cur.lastClean || '--'}`],
        ['二供吨水电耗', curTank && curTank.kwhPerM3 != null ? `${fmt(curTank.kwhPerM3, 3)} kWh/m³` : '--'],
      ]}
      foot={<button type="button" className="sup-8pill on" onClick={() => setViewMode('3d')}>泵房室内 3D 孪生</button>} />}
    </>}
  </HudStage>
    {viewMode === '3d' && <div className="sup-l02-stage" role="dialog" aria-label="供水三维安全舞台" style={safeStageStyle}><Suspense fallback={<div className="loading">二供泵房三维孪生加载中…</div>}><Secondary3D pumphouse={cur} tank={curTank} dataMeta={d?.dataMeta} security={{ points: [
      { type: 'door', name: '门禁', status: cur?.door ?? null, online: cur?.door != null },
      { type: 'flood', name: '水浸', status: null, online: null },
      { type: 'smoke', name: '烟感', status: null, online: null },
    ] }} onClose={() => setViewMode('map')} /></Suspense></div>}
  </>
}
