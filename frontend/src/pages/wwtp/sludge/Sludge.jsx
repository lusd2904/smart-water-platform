import { PlantDetail } from '../shared/P5Plant'
import React, { useEffect, useMemo, useState } from 'react'
import { api, http, useApi } from '../../../api'
import { DataTable, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudTag } from '../../../components/hud'
import { toSeries, LEG } from '../shared/common'
import { shortDim } from '../shared/wapi'
import { HudRange, WwTop, WwCap, Loading, Empty } from '../shared/hud'
import '../shared/wwtp.css'
import SludgeBalance from './SludgeBalance'

const RANGES = [{ k: '7d', t: '近7天', preset: 'last_7d' }, { k: '30d', t: '近30天', preset: 'last_30d' }, { k: 'tm', t: '本月', preset: 'this_month' }]
const EF = 0.5703 // 全国电网平均排放因子 tCO2/MWh（生态环境部 2022 年度）
const M = ['inflow', 'sludge', 'power', 'carbon', 'pac', 'pv_gen']
const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }
const nz = v => v === null || v === undefined || v === '' || !Number.isFinite(Number(v)) ? null : Number(v)
const divN = (v, k = 1) => { const x = nz(v); return x == null ? null : x / k }

// 含水率达标判定：≤60% 深度脱水资源化达标；60%~80% 常规外运达标；>80% 超红线；null 缺测
const moistureMeta = m => {
  const v = nz(m)
  if (v == null) return { c: 'gray', t: '待化验' }
  if (v <= 60) return { c: 'green', t: '深度≤60%' }
  if (v <= 80) return { c: 'cyan', t: '达标≤80%' }
  return { c: 'red', t: '超80%红线' }
}

// 光伏与实测沼气绿电核算（缺测不补零，严格区分布局口径）
const energyOf = (r, p5) => {
  const pw = nz(r?.power), pv = nz(r?.pv_gen), bioGen = nz(p5?.gen), bioGas = nz(p5?.gas)
  const pvr = pv != null && pw != null && pw > 0 ? pv / pw * 100 : null
  const pvco2 = pv != null ? pv / 1000 * EF : null
  const bioCo2 = nz(p5?.avoidedKg) != null ? nz(p5.avoidedKg) / 1000 : (bioGen != null ? bioGen / 1000 * EF : null)
  const hasGreen = pv != null || bioGen != null
  const greenKwh = hasGreen ? (pv ?? 0) + (bioGen ?? 0) : null
  const greenRate = greenKwh != null && pw != null && pw > 0 ? greenKwh / pw * 100 : null
  const greenCo2 = hasGreen ? (pvco2 ?? 0) + (bioCo2 ?? 0) : null
  return { pvr, pvco2, bioGen, bioGas, bioCo2, greenKwh, greenRate, greenCo2 }
}

// 吨水指标：泥量 t/万m³，电耗 kWh/m³，药耗 g/m³
const per = (r, p5) => {
  const inf = nz(r?.inflow)
  const en = energyOf(r, p5)
  if (!r || inf == null || inf <= 0) return en
  const sl = nz(r.sludge), pw = nz(r.power), cb = nz(r.carbon), pc = nz(r.pac)
  return {
    sl: sl != null ? sl / (inf / 1e4) : null,
    kwh: pw != null ? pw / inf : null,
    c: cb != null ? cb * 1000 / inf : null,
    p: pc != null ? pc * 1000 / inf : null,
    ...en,
  }
}

const CMP = [
  ['kwh', '吨水电耗', 'kWh/m³', 3],
  ['sl', '吨水泥量', 't/万m³', 2],
  ['moisture', '含水率', '%', 1],
  ['closed', '联单闭环', '%', 1],
  ['greenRate', '绿电替代', '%', 1],
  ['pvr', '光伏自用', '%', 1],
]

// 污泥能源 /wwtp/sludge（E 范式）：顶部范围条 + 5 张 KPI + 物料平衡 + 趋势/对比/资源化闭环表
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
export default function Sludge() {
  const [rk, setRk] = useState('30d')
  const [ck, setCk] = useState('kwh')
  const [d, setD] = useState(null)
  const [p5Rows, setP5Rows] = useState([])
  const [plants, setPlants] = useState([])
  const r = RANGES.find(x => x.k === rk)

  useEffect(() => { api.plants().then(setPlants).catch(() => {}) }, [])
  useEffect(() => {
    let active = true
    setD(null)
    setP5Rows([])
    const tr = { preset: r.preset }
    Promise.all([
      api.metricQuery({ metrics: M, groupBy: 'time', granularity: 'day', timeRange: tr }),
      api.metricQuery({ metrics: M, groupBy: 'plant', timeRange: tr }),
      api.metricQuery({ metrics: M, groupBy: 'none', timeRange: tr }),
      http.get('/p5/wwtp/sludge', { params: { preset: r.preset } }).catch(() => ({ rows: [] })),
    ]).then(([t, p, s, p5]) => {
      if (!active) return
      setD({ t: toSeries(t), p: p.rows || [], s: s.rows?.[0] || {} })
      setP5Rows(p5?.rows || [])
    }).catch(() => { if (active) setD({ t: toSeries(null), p: [], s: {} }) })
    return () => { active = false }
  }, [rk])

  const p5Map = useMemo(() => new Map(p5Rows.map(x => [String(x.plantId), x])), [p5Rows])
  const rows = useMemo(() => (d?.p || []).map(x => {
    const pl = plants.find(p => p.id === x.plantId)
    const p5 = p5Map.get(String(x.plantId))
    const route = pl?.sludgeRoute || p5?.sludgeRoute || ''
    const trips = Array.isArray(p5?.trips) ? p5.trips : []
    const destMap = new Map()
    trips.forEach(t => {
      const dest = t.destination || '未注明去向'
      const w = nz(t.weight)
      const prev = destMap.get(dest) || { count: 0, weight: 0, hasWeight: false }
      destMap.set(dest, { count: prev.count + 1, weight: prev.weight + (w ?? 0), hasWeight: prev.hasWeight || w != null })
    })
    const destSummary = [...destMap.entries()].map(([dest, info]) =>
      info.hasWeight ? `${dest} (${fmt(info.weight, 1)}t/${info.count}批)` : `${dest} (${info.count}批)`
    ).join('；')
    return {
      ...x,
      ...per(x, p5),
      route,
      digestion: Boolean(p5?.digestion),
      weighWet: nz(p5?.weighWet),
      scada: nz(p5?.scada),
      moisture: nz(p5?.moisture),
      dry: nz(p5?.dry),
      yieldKg: nz(p5?.yield),
      trips,
      closed: nz(p5?.closed),
      destSummary,
    }
  }), [d, plants, p5Map])

  // 全网汇总实测工程闭环指标
  const summaryStats = useMemo(() => {
    const moistRows = rows.filter(x => x.moisture != null)
    const avgMoisture = moistRows.length ? moistRows.reduce((a, x) => a + x.moisture, 0) / moistRows.length : null
    const pass80 = moistRows.filter(x => x.moisture <= 80).length
    const pass60 = moistRows.filter(x => x.moisture <= 60).length
    const weighSum = rows.some(x => x.weighWet != null) ? rows.reduce((a, x) => a + (x.weighWet ?? 0), 0) : null
    const drySum = rows.some(x => x.dry != null) ? rows.reduce((a, x) => a + (x.dry ?? 0), 0) : null
    const allTrips = rows.flatMap(x => x.trips)
    const signedTrips = allTrips.filter(t => t.signed).length
    const closedRate = allTrips.length ? signedTrips / allTrips.length * 100 : null
    const destSet = [...new Set(allTrips.map(t => t.destination).filter(Boolean))]
    const gasSum = rows.some(x => x.bioGas != null) ? rows.reduce((a, x) => a + (x.bioGas ?? 0), 0) : null
    const genSum = rows.some(x => x.bioGen != null) ? rows.reduce((a, x) => a + (x.bioGen ?? 0), 0) : null
    return { moistMeasured: moistRows.length, avgMoisture, pass80, pass60, weighSum, drySum, tripCount: allTrips.length, signedTrips, closedRate, destSet, gasSum, genSum }
  }, [rows])

  const trendSeries = d?.t
  const opts = useMemo(() => {
    if (!trendSeries) return {}
    const t = trendSeries, x = { type: 'category', data: t.dims.map(shortDim), axisLabel: { color: '#7f9bb8', hideOverlap: true } }
    const pr = t.rows.map(row => per(row))
    const g = { animation: false, grid: { left: 54, right: 54, top: 40, bottom: 26 }, legend: { ...LEG, top: 0, left: 'center' }, tooltip: { trigger: 'axis' }, xAxis: x }
    const grad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })
    return {
      sludge: { ...g, yAxis: [{ type: 'value', name: 't' }, { type: 'value', name: 't/万m³', splitLine: { show: false } }],
        series: [{ name: '湿泥产量', type: 'bar', barMaxWidth: 14, data: t.col('sludge'), itemStyle: { borderRadius: [3, 3, 0, 0], color: grad('#fb923c', 'rgba(251,146,60,.15)') } },
          { name: '吨水泥量', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: pr.map(v => v.sl != null ? +v.sl.toFixed(3) : null), lineStyle: { color: '#38bdf8' }, itemStyle: { color: '#38bdf8' } }] },
      power: { ...g, yAxis: [{ type: 'value', name: 'MWh' }, { type: 'value', name: 'kWh/m³', splitLine: { show: false }, min: v => +(v.min * .95).toFixed(2) }],
        series: [{ name: '用电量', type: 'bar', barMaxWidth: 14, data: t.col('power').map(v => v == null ? null : +(v / 1000).toFixed(1)), itemStyle: { borderRadius: [3, 3, 0, 0], color: grad('#38bdf8', 'rgba(56,189,248,.15)') } },
          { name: '光伏发电', type: 'line', smooth: true, symbol: 'circle', symbolSize: 4, data: t.col('pv_gen').map(v => v == null ? null : +(v / 1000).toFixed(2)), lineStyle: { color: '#34d399' }, itemStyle: { color: '#34d399' }, areaStyle: { color: grad('rgba(52,211,153,.35)', 'rgba(52,211,153,0)') } },
          { name: '吨水电耗', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: pr.map(v => v.kwh != null ? +v.kwh.toFixed(3) : null), lineStyle: { color: '#fbbf24' }, itemStyle: { color: '#fbbf24' } }] },
      chem: { ...g, yAxis: [{ type: 'value', name: 't' }, { type: 'value', name: 'g/m³', splitLine: { show: false } }],
        series: [{ name: '碳源', type: 'bar', stack: 'c', barMaxWidth: 14, data: t.col('carbon').map(v => v != null ? +(v / 1000).toFixed(2) : null), itemStyle: { color: '#fb923c' } },
          { name: 'PAC', type: 'bar', stack: 'c', barMaxWidth: 14, data: t.col('pac').map(v => v != null ? +(v / 1000).toFixed(2) : null), itemStyle: { color: '#a78bfa' } },
          { name: '吨水药耗', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: pr.map(v => v.c != null && v.p != null ? +(v.c + v.p).toFixed(1) : null), lineStyle: { color: '#34d399' }, itemStyle: { color: '#34d399' } }] },
    }
  }, [trendSeries])

  const cmpOpt = useMemo(() => {
    if (!rows.length) return null
    const [k, n, u, dg] = CMP.find(c => c[0] === ck)
    const valid = rows.filter(x => x[k] != null)
    if (!valid.length) return null
    const sorted = [...rows].sort((a, b) => (b[k] == null ? -Infinity : b[k]) - (a[k] == null ? -Infinity : a[k]))
    const markLines = []
    if (ck === 'moisture') {
      markLines.push({ yAxis: undefined, xAxis: 80, lineStyle: { color: '#f87171', type: 'solid' }, label: { color: '#fca5a5', formatter: '常规上限80%' } })
      markLines.push({ xAxis: 60, lineStyle: { color: '#34d399', type: 'dashed' }, label: { color: '#6ee7b7', formatter: '深度60%' } })
    } else if (valid.length > 1) {
      markLines.push({ type: 'average', name: '均值', lineStyle: { color: '#fbbf24', type: 'dashed' }, label: { color: '#fbbf24', position: 'end', distance: 4, formatter: p => `均值 ${fmt(p.value, dg)} ${u}` } })
    }
    return {
      animation: false,
      grid: { left: 16, right: 64, top: 28, bottom: 10, containLabel: true }, legend: { show: false },
      tooltip: { trigger: 'axis', valueFormatter: v => v == null ? '未实测' : `${fmt(v, dg)} ${u}` },
      xAxis: { type: 'value', splitNumber: 4, max: v => ck === 'moisture' ? Math.max(90, Math.ceil((v.max || 80) * 1.05)) : v.max > 0 ? +(v.max * 1.12).toPrecision(3) : undefined },
      yAxis: { type: 'category', inverse: true, data: sorted.map(x => x.dim), axisLabel: { color: '#cbd5e1', margin: 10 } },
      series: [{ name: n, type: 'bar', barMaxWidth: 16, data: sorted.map(x => x[k] == null ? null : +x[k].toFixed(dg)),
        label: { show: true, position: 'right', distance: 6, color: '#cbd5e1', fontFamily: 'var(--font-num)', formatter: p => p.value == null ? '--' : fmt(p.value, dg) },
        itemStyle: { borderRadius: [0, 3, 3, 0], color: p => {
          if (ck === 'moisture' && p.value != null) return p.value > 80 ? '#f87171' : p.value <= 60 ? '#34d399' : '#38bdf8'
          return { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: 'rgba(56,189,248,.25)' }, { offset: 1, color: '#38bdf8' }] }
        } },
        markLine: markLines.length ? { silent: true, symbol: 'none', data: markLines } : undefined }],
    }
  }, [rows, ck])

  const s = d?.s || {}
  const ps = per(s, { gen: summaryStats.genSum, gas: summaryStats.gasSum })
  const totalChemPerM3 = ps.c != null && ps.p != null ? ps.c + ps.p : null
  const noTrend = trendSeries && !trendSeries.dims.length
  const trend = key => !trendSeries ? <div className="hud-skel" style={{ flex: 1 }} /> : noTrend ? <Empty text="所选周期暂无数据" /> : <HudChart key={key + rk} option={opts[key]} />

  return <div className="ww-e ww-pro-page" style={{ gap: 12, gridTemplateColumns: 'repeat(3,minmax(0,1fr))', gridTemplateRows: '40px minmax(96px,auto) minmax(0,1.08fr) minmax(0,1fr) minmax(0,1fr)' }}>
    <WwTop style={{ gridColumn: '1/-1' }} left={<>
      <WwCap k="统计范围" v={d ? rows.length : '--'} unit="座污水厂" />
      <WwCap k="处理水量" v={nz(s.inflow) != null ? fmt(nz(s.inflow) / 1e4, 1) : null} unit="万m³" />
      <WwCap k="含水率实测达标" v={summaryStats.moistMeasured ? `${summaryStats.pass80}/${summaryStats.moistMeasured}` : '待接入'} unit={summaryStats.moistMeasured ? '厂≤80%' : ''} color={summaryStats.moistMeasured ? 'var(--hud-ok)' : undefined} />
      <WwCap k="网电碳排因子" v={EF} unit="tCO₂/MWh" />
    </>} right={<><PlantDetail kind="sludge" preset={r.preset} /><HudRange value={rk} onChange={setRk} ranges={RANGES} /></>} />
    <T58Posture path="/cockpit/sector/wwtp-deep" title="污泥与再生水协同态势" items={[["sludgeDisposals","污泥干基处置"],["reclaimedCustomers","再生水签约用户"],["reclaimedSupply","再生水供给记录"]]} />

    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="湿泥产量 / 绝干泥量 / 含水率" icon="box" kind="dual" sv={[
        { k: `吨水泥量 ${ps.sl != null ? fmt(ps.sl, 2) : '--'} t/万m³`, v: nz(s.sludge), n: 1, unit: 't', color: 'var(--hud-orange)' },
        { k: summaryStats.moistMeasured ? `≤80% ${summaryStats.pass80}厂 · ≤60% ${summaryStats.pass60}厂` : '化验含水率待接入', v: summaryStats.avgMoisture, n: 1, unit: '%', color: summaryStats.avgMoisture != null && summaryStats.avgMoisture <= 80 ? 'var(--hud-ok)' : undefined },
      ]} />
      <HudKpi k="污泥五联单闭环态势" icon="clipboard" kind="dual" sv={[
        { k: summaryStats.destSet.length ? summaryStats.destSet.slice(0, 2).join(' / ') : '联单发运未接入', v: summaryStats.tripCount > 0 ? summaryStats.tripCount : null, n: 0, unit: '批' },
        { k: summaryStats.tripCount ? `已签收 ${summaryStats.signedTrips}/${summaryStats.tripCount} 批` : '处置去向依厂站台账', v: summaryStats.closedRate, n: 1, unit: '%', color: summaryStats.closedRate != null && summaryStats.closedRate >= 90 ? 'var(--hud-ok)' : 'var(--hud-warn)' },
      ]} />
      <HudKpi k="电耗与药耗强度" icon="flask" kind="dual" sv={[
        { k: `用电 ${nz(s.power) != null ? fmt(nz(s.power) / 1e4, 1) : '--'} 万kWh`, v: nz(ps.kwh), n: 3, unit: 'kWh/m³', color: 'var(--hud-primary)' },
        { k: `PAC ${fmt(ps.p, 1)} · 碳源 ${fmt(ps.c, 1)}`, v: totalChemPerM3, n: 1, unit: 'g/m³' },
      ]} />
      <HudKpi k="光伏发电与沼气发电" icon="zap" kind="dual" sv={[
        { k: `光伏减排 ${ps.pvco2 != null ? fmt(ps.pvco2, 0) : '--'} tCO₂e`, v: divN(s.pv_gen, 1e4), n: 1, unit: '万kWh', color: 'var(--hud-ok)' },
        { k: summaryStats.gasSum != null ? `产沼气 ${fmt(summaryStats.gasSum, 0)} Nm³` : '沼气实测未接入', v: summaryStats.genSum, n: 0, unit: 'kWh', color: 'var(--hud-aqua)' },
      ]} />
      <HudKpi k="绿电自发自用替代率" icon="leaf" kind="gauge" v={nz(ps.greenRate)} pct={nz(ps.greenRate) != null ? Math.min(nz(ps.greenRate), 100) : 0} n={1} unit="%" ringColor="var(--hud-ok)" color="var(--hud-ok)"
        sub={<>电耗碳排 <span className="num" style={NUM_STYLE}>{nz(s.power) != null ? fmt(nz(s.power) / 1000 * EF, 0) : '--'}</span> tCO₂e{summaryStats.genSum != null ? ' · 光伏+沼气' : ' · 光伏实测'}</>} />
    </HudKpis>
    <SludgeBalance summary={s} period={r.t} />

    <HudPanel title={`湿泥产量趋势 · ${r.t}`} icon="box">{trend('sludge')}</HudPanel>
    <HudPanel title={`用电 / 光伏发电趋势 · ${r.t}`} icon="zap">{trend('power')}</HudPanel>
    <HudPanel title={`碳源 / PAC 药耗趋势 · ${r.t}`} icon="flask">{trend('chem')}</HudPanel>
    <HudPanel title="按厂工程指标对比" icon="chart" ext={<HudSeg items={CMP.map(([k, n]) => ({ k, t: n }))} value={ck} onChange={setCk} />}>
      {!d ? <div className="hud-skel" style={{ flex: 1 }} /> : cmpOpt ? <HudChart key={ck + rk} option={cmpOpt} /> : <Empty text="所选指标暂无实测厂站数据" />}
    </HudPanel>
    <HudPanel title="全流程污泥处置与绿电资源化台账" icon="list" style={{ gridColumn: '2/4' }} bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}>
      {!d ? <Loading /> : !rows.length ? <Empty text="暂无厂站数据" /> : <div className="ww-scroll"><DataTable rows={rows} rowKey="plantId" columns={[
        { k: 'dim', t: '厂站', r: x => <span style={{ color: '#f1f5f9', fontWeight: 500 }}>{x.dim}</span> },
        { k: 'sludge', t: '湿泥(磅单)', r: x => <span className="num" style={NUM_STYLE}><b style={{ color: 'var(--hud-orange)' }}>{fmt(x.sludge, 1)}</b><small className="t-muted">t{x.weighWet != null ? ` (${fmt(x.weighWet, 1)})` : ''}</small></span> },
        { k: 'sl', t: 't/万m³', r: x => <span className="num" style={NUM_STYLE}>{fmt(x.sl, 2)}</span> },
        { k: 'moisture', t: '含水率 · 达标', r: x => { const mt = moistureMeta(x.moisture); return <span className="num" style={NUM_STYLE}>{x.moisture != null ? `${fmt(x.moisture, 1)}% ` : '-- '}<HudTag c={mt.c}>{mt.t}</HudTag></span> } },
        { k: 'dry', t: '干泥 / 产泥率', r: x => <span className="num" style={NUM_STYLE}>{x.dry != null ? `${fmt(x.dry, 1)}t` : '--'} <small className="t-muted">/ {x.yieldKg != null ? fmt(x.yieldKg, 3) : '--'}</small></span> },
        { k: 'route', t: '外运去向与联单闭环', r: x => x.trips.length ? <span title={x.destSummary}><b className="num" style={{ ...NUM_STYLE, color: x.closed >= 90 ? 'var(--hud-ok)' : 'var(--hud-warn)' }}>{fmt(x.closed, 0)}%</b> <small className="t-muted">{x.destSummary}</small></span>
          : <span title="未接入电子联单实测" className="t-muted">{x.route || '--'} · <small>未接联单</small></span> },
        { k: 'kwh', t: '吨水电耗', r: x => <b className="num" style={{ ...NUM_STYLE, color: 'var(--hud-primary)' }}>{fmt(x.kwh, 3)}</b> },
        { k: 'chem', t: '碳源/PAC g/m³', r: x => <span className="num" style={NUM_STYLE}>{fmt(x.c, 1)} / {fmt(x.p, 1)}</span> },
        { k: 'bioGen', t: '沼气发电 kWh', r: x => x.digestion ? <span className="num" style={{ ...NUM_STYLE, color: x.bioGen != null ? 'var(--hud-aqua)' : undefined }}>{x.bioGen != null ? fmt(x.bioGen, 0) : '--'}</span> : <span className="t-muted">无消化</span> },
        { k: 'pv_gen', t: '光伏 万kWh', r: x => <span className="num" style={{ ...NUM_STYLE, color: 'var(--hud-ok)' }}>{fmt(divN(x.pv_gen, 1e4), 1)}</span> },
        { k: 'greenRate', t: '绿电替代 %', r: x => <b className="num" style={{ ...NUM_STYLE, color: x.greenRate != null ? 'var(--hud-ok)' : undefined }}>{fmt(x.greenRate, 1)}{x.greenRate != null ? '%' : ''}</b> },
      ]} /></div>}
    </HudPanel>
  </div>
}
