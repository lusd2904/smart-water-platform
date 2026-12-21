import { PlantDetail } from '../shared/P5Plant'
import React, { useEffect, useMemo, useState } from 'react'
import { api, http, useApi } from '../../../api'
import { DataTable, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg } from '../../../components/hud'
import { usePlants, NoPlant, toSeries, LEG } from '../shared/common'
import { wapi, rangeOf, shortDim } from '../shared/wapi'
import { w2api } from '../control/api'
import { HudPlantPicker, HudRange, WwTop, WwCap, Loading, Empty } from '../shared/hud'
import T25Block, { energyBenchmark, benchDeviation, BENCH_TEXT } from './T25Block'
import ProductionBalance from '../pro/ProductionBalance'
import '../shared/wwtp.css'

const line = (name, data, extra = {}) => ({ name, type: 'line', smooth: true, symbol: 'none', data, ...extra })
const area = hex => ({ color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: hex + '73' }, { offset: 1, color: hex + '00' }] } })
const C = { primary: '#38bdf8', aqua: '#2dd4bf', ok: '#34d399', ai: '#a78bfa', warn: '#fbbf24', orange: '#fb923c', blue: '#3b82f6' }

// 负荷率健康区间：80%~95% 高效区；95%~100% 接近满载；>100% 超负荷警示；<80% 负荷偏低
const loadBand = v => v == null ? null : v > 100 ? { t: '超负荷警示', c: 'var(--hud-danger)' } : v >= 95 ? { t: '接近满载', c: 'var(--hud-warn)' }
  : v >= 80 ? { t: '高效区', c: 'var(--hud-ok)' } : { t: '负荷偏低', c: 'var(--hud-primary)' }
const signed = v => v == null ? '--' : (v > 0 ? '+' : '') + v.toFixed(1) + '%'

// 工艺单元关联的在线指标（按单元名称语义挂接）
function unitParam(u, L, sum, gas) {
  const n = u.name
  if (n.includes('泵房')) return ['进水流量', fmt(L.inflow, 0), 'm³/h']
  if (n.includes('沉砂') || n.includes('初沉') || n.includes('膜格栅')) return ['进水COD', fmt(L.cod_in, 1), 'mg/L']
  if (u.stage === '生物处理' && !n.includes('二沉')) return ['DO / MLSS', `${fmt(L.do_avg, 2)} / ${fmt(L.mlss, 0)}`, 'mg/L']
  if (n.includes('二沉')) return ['出水COD', fmt(L.cod_out, 1), 'mg/L']
  if (n.includes('沉淀')) return ['出水总磷', fmt(L.tp_out, 3), 'mg/L']
  if (n.includes('滤池')) return ['出水总氮', fmt(L.tn_out, 2), 'mg/L']
  if (n.includes('消毒')) return ['出水氨氮', fmt(L.nh3_out, 2), 'mg/L']
  if (n.includes('污泥')) return ['期间泥量', fmt(sum?.sludge, 1), 't']
  if (n.includes('除臭')) {
    const hs = (gas || []).filter(g => g.unit === n).flatMap(g => g.gases || []).filter(x => x.gas === 'h2s' && x.value != null)
    if (hs.length) return ['H₂S 最高', fmt(Math.max(...hs.map(x => x.value)), 2), hs[0].unit || 'ppm']
  }
  return ['--', '', '']
}

// 生产运行 /wwtp/production（E 范式）：顶部厂站 / 周期条 + 5 张 KPI + 2 行 × 3 列卡片（5 图 + 1 表）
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
export default function Production() {
  const { plants, pid, plant, setPid } = usePlants()
  const [view, setView] = useState('run')
  const [rk, setRk] = useState('24h')
  const [d, setD] = useState(null)
  const [fail, setFail] = useState(false)
  const [ov, setOv] = useState(null)
  const [units, setUnits] = useState(null)
  const [ust, setUst] = useState([])
  const [gas, setGas] = useState([])

  useEffect(() => {
    if (!pid) return
    let active = true
    setOv(null); setUnits(null); setUst([]); setGas([])
    Promise.all([api.plantOverview(pid), api.plantUnits(pid), wapi.unitStats(pid)])
      .then(([o, u, s]) => { if (active) { setOv(o); setUnits(u); setUst(s) } }).catch(() => { if (active) setUnits([]) })
    // 除臭系统关键参数：取本厂除臭单元气体检测仪 H2S 最新值中的最高值
    w2api.safety(pid).then(x => { if (active) setGas(x?.gas || []) }).catch(() => { if (active) setGas([]) })
    return () => { active = false }
  }, [pid])

  useEffect(() => {
    if (!pid) return
    let active = true
    setD(null); setFail(false)
    const r = rangeOf(rk)
    const base = { plantIds: [pid], groupBy: 'time', granularity: r.gran, timeRange: { preset: r.preset } }
    Promise.all([
      api.metricQuery({ ...base, metrics: ['inflow', 'power', 'pac', 'carbon', 'sludge'] }),
      api.metricQuery({ ...base, metrics: ['cod_in', 'nh3_in', 'tn_in', 'tp_in'] }),
      api.metricQuery({ ...base, metrics: ['cod_out', 'nh3_out', 'tn_out', 'tp_out'] }),
      api.metricQuery({ ...base, metrics: ['do_avg', 'mlss'] }),
      api.metricQuery({ plantIds: [pid], groupBy: 'none', timeRange: { preset: r.preset }, metrics: ['inflow', 'power', 'pac', 'carbon', 'sludge', 'do_avg'] }),
      api.metricQuery({ plantIds: [pid], groupBy: 'none', timeRange: { preset: r.preset }, metrics: ['pam', 'naclo'] }).catch(() => ({})),
    ]).then(([a, b, c, e, s, s2]) => {
      if (active) setD({ a: toSeries(a), b: toSeries(b), c: toSeries(c), e: toSeries(e), sum: { ...(s.rows?.[0] || {}), ...(s2?.rows?.[0] || {}) } })
    }).catch(() => { if (active) { setD(null); setFail(true) } })
    return () => { active = false }
  }, [pid, rk])

  const r = rangeOf(rk)
  const per = r.gran === 'hour' ? 'h' : 'd'
  const limits = useMemo(() => Object.fromEntries((ov?.metricDefs || []).map(x => [x.code, x.limit])), [ov])
  const stdLabel = plant?.standard?.includes('苏州') ? '苏州地标' : plant?.standard?.includes('一级') ? 'GB 18918 一级A' : (plant?.standard || '排放限值')
  const removalAvg = useMemo(() => {
    if (!d) return {}
    const calc = (inK, outK) => {
      const ins = d.b.col(inK), outs = d.c.col(outK)
      let sIn = 0, sOut = 0, n = 0
      for (let i = 0; i < ins.length; i++) {
        if (ins[i] != null && ins[i] > 0 && outs[i] != null && outs[i] >= 0) {
          sIn += ins[i]; sOut += outs[i]; n++
        }
      }
      return n ? +((1 - sOut / sIn) * 100).toFixed(1) : null
    }
    const weightedLag = (inK, outK) => {
      const flow = d.a.col('inflow'), ins = d.b.col(inK), outs = d.c.col(outK)
      const lag = d.a.dims?.length > 24 ? 12 : 1
      let weightedIn = 0, weightedOut = 0
      for (let i = 0; i < ins.length; i += 1) {
        const outIndex = i + lag
        const q = Number(flow[i])
        if (Number.isFinite(q) && q > 0 && ins[i] != null && outs[outIndex] != null) { weightedIn += Number(ins[i]) * q; weightedOut += Number(outs[outIndex]) * q }
      }
      return weightedIn > 0 ? +((1 - weightedOut / weightedIn) * 100).toFixed(1) : null
    }
    return { cod: weightedLag('cod_in', 'cod_out'), nh3: weightedLag('nh3_in', 'nh3_out'), tn: weightedLag('tn_in', 'tn_out'), tp: weightedLag('tp_in', 'tp_out') }
  }, [d])
  const x = s => ({ type: 'category', data: s.dims.map(shortDim), axisLabel: { color: '#7f9bb8', hideOverlap: true, margin: 8 } })
  const dz = rk === '7d' ? { dataZoom: [{ type: 'inside' }] } : {}
  const leg = { ...LEG, top: 0, left: 'center', type: 'scroll', itemGap: 10 }
  const axN = { color: '#7f9bb8', fontSize: 11 }

  const bench = useMemo(() => energyBenchmark(plant), [plant])
  const opts = useMemo(() => {
    if (!d) return {}
    const { a, b, c, e } = d
    const kwhSeries = a.col('kwh_t')
    const kwhPerM3 = kwhSeries.some(v => v != null) ? kwhSeries
      : a.col('power').map((p, i) => p != null && a.col('inflow')[i] > 0 ? +(p / a.col('inflow')[i]).toFixed(3) : null)
    return {
      flow: {
        animation: false, ...dz, grid: { left: 12, right: 14, top: 44, bottom: 10, containLabel: true }, legend: leg, tooltip: { trigger: 'axis', confine: true }, xAxis: x(a),
        yAxis: [
          { type: 'value', name: `m³/${per}`, nameTextStyle: axN, axisLabel: { color: '#7f9bb8', margin: 8 } },
          { type: 'value', name: '负荷率%', nameTextStyle: axN, splitLine: { show: false }, min: 0, max: v => Math.max(110, Math.ceil((v.max || 100) / 10) * 10), axisLabel: { color: '#7f9bb8', margin: 8 } },
        ],
        series: [
          { name: '处理水量', type: 'bar', data: a.col('inflow'), barMaxWidth: 14, itemStyle: { borderRadius: [3, 3, 0, 0], color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: C.primary }, { offset: 1, color: C.primary + '26' }] } } },
          line('负荷率', a.col('inflow').map(v => v == null ? null : +(v / ((plant?.capacity || 1) * 10000 / (per === 'h' ? 24 : 1)) * 100).toFixed(1)), {
            yAxisIndex: 1, lineStyle: { color: C.warn }, itemStyle: { color: C.warn },
            markArea: { silent: true, itemStyle: { color: 'rgba(52,211,153,.10)' }, label: { color: C.ok, fontSize: 11, position: 'insideTopLeft' }, data: [[{ yAxis: 80, name: '高效区 80~95%' }, { yAxis: 95 }]] },
            markLine: { silent: true, symbol: 'none', data: [{ yAxis: 100, lineStyle: { type: 'solid', width: 1.5, color: '#f87171' }, label: { color: '#fca5a5', position: 'insideEndTop', formatter: '满载 100%' } }] },
          }),
        ],
      },
      inq: {
        animation: false, ...dz, grid: { left: 12, right: 14, top: 44, bottom: 10, containLabel: true }, legend: leg, tooltip: { trigger: 'axis', confine: true }, xAxis: x(b),
        yAxis: [
          { type: 'value', name: 'COD', nameTextStyle: axN, axisLabel: { color: '#7f9bb8', margin: 8 } },
          { type: 'value', name: '氮磷', nameTextStyle: axN, splitLine: { show: false }, axisLabel: { color: '#7f9bb8', margin: 8 } },
        ],
        series: [
          line('COD', b.col('cod_in'), { lineStyle: { color: C.primary }, itemStyle: { color: C.primary }, areaStyle: area(C.primary) }),
          line('氨氮', b.col('nh3_in'), { yAxisIndex: 1, lineStyle: { color: C.aqua }, itemStyle: { color: C.aqua } }),
          line('总氮', b.col('tn_in'), { yAxisIndex: 1, lineStyle: { color: C.ok }, itemStyle: { color: C.ok } }),
          line('总磷', b.col('tp_in'), { yAxisIndex: 1, lineStyle: { color: C.ai }, itemStyle: { color: C.ai } }),
        ],
      },
      outq: {
        animation: false, ...dz, grid: { left: 12, right: 18, top: 44, bottom: 10, containLabel: true }, legend: leg, xAxis: x(c),
        tooltip: {
          trigger: 'axis', confine: true,
          formatter: ps => ps[0].axisValue + '<br/>' + ps.map(p => {
            const lim = p.data?.limit
            return `${p.marker}${p.seriesName} ${p.data?.raw ?? '--'} mg/L${lim ? ` / 限值 ${lim}` : ''}（${p.value ?? '--'}%）`
          }).join('<br/>'),
        },
        yAxis: { type: 'value', name: '占限值%', nameTextStyle: axN, max: v => Math.max(110, Math.ceil((v.max || 100) / 10) * 10), axisLabel: { color: '#7f9bb8', margin: 8 } },
        series: [['cod_out', 'COD', C.primary], ['nh3_out', '氨氮', C.aqua], ['tn_out', '总氮', C.ok], ['tp_out', '总磷', C.ai]].map(([k, n, col], i) =>
          line(n, c.col(k).map(v => ({ value: v == null || !limits[k] ? null : +(v / limits[k] * 100).toFixed(1), raw: v, limit: limits[k] })), {
            lineStyle: { color: col }, itemStyle: { color: col },
            ...(i ? {} : {
              markLine: {
                silent: true, symbol: 'none',
                data: [
                  { yAxis: 100, lineStyle: { type: 'solid', width: 1.5, color: '#f87171' }, label: { color: '#fca5a5', position: 'insideEndTop', fontWeight: 600, formatter: `${stdLabel} 100%` } },
                  { yAxis: 80, lineStyle: { type: 'dashed', width: 1, color: C.warn }, label: { color: C.warn, position: 'insideStartTop', formatter: '预警线 80%' } },
                ],
              },
            }),
          })),
      },
      bio: {
        animation: false, ...dz, grid: { left: 12, right: 14, top: 44, bottom: 10, containLabel: true }, legend: leg, tooltip: { trigger: 'axis', confine: true }, xAxis: x(e),
        yAxis: [
          { type: 'value', name: 'DO mg/L', nameTextStyle: axN, axisLabel: { color: '#7f9bb8', margin: 8 } },
          { type: 'value', name: 'MLSS mg/L', nameTextStyle: axN, splitLine: { show: false }, min: v => Math.floor(v.min / 500) * 500, axisLabel: { color: '#7f9bb8', margin: 8 } },
        ],
        series: [line('平均DO', e.col('do_avg'), { lineStyle: { color: C.ok }, itemStyle: { color: C.ok }, areaStyle: area(C.ok) }),
          line('MLSS', e.col('mlss'), { yAxisIndex: 1, lineStyle: { color: C.ai }, itemStyle: { color: C.ai } })],
      },
      energy: {
        animation: false, ...dz, grid: { left: 12, right: 62, top: 44, bottom: 10, containLabel: true }, legend: leg, tooltip: { trigger: 'axis', confine: true }, xAxis: x(a),
        yAxis: [
          { type: 'value', name: 'kWh', nameTextStyle: axN, axisLabel: { color: '#7f9bb8', margin: 8 } },
          { type: 'value', name: '药剂kg', nameTextStyle: axN, splitLine: { show: false }, axisLabel: { color: '#7f9bb8', margin: 8 } },
          { type: 'value', name: 'kWh/m³', nameTextStyle: { ...axN, align: 'right' }, offset: 48, splitLine: { show: false }, axisLabel: { color: '#7f9bb8', margin: 6 },
            ...(bench ? { scale: true, min: v => +(Math.min(v.min, bench.value) * 0.95).toFixed(3), max: v => +(Math.max(v.max, bench.value) * 1.05).toFixed(3) } : {}) },
        ],
        series: [
          { name: '用电量', type: 'bar', stack: 'e', data: a.col('power'), barMaxWidth: 14, itemStyle: { color: C.blue, borderRadius: [3, 3, 0, 0] } },
          line('PAC', a.col('pac'), { yAxisIndex: 1, lineStyle: { color: C.warn }, itemStyle: { color: C.warn } }),
          line('碳源', a.col('carbon'), { yAxisIndex: 1, lineStyle: { color: C.orange }, itemStyle: { color: C.orange } }),
          line('吨水电耗', kwhPerM3, { yAxisIndex: 2, lineStyle: { color: C.primary, width: 2 }, itemStyle: { color: C.primary },
            ...(bench ? { markLine: { silent: true, symbol: 'none', data: [{ yAxis: bench.value, lineStyle: { type: 'dashed', width: 1.2, color: C.ok }, label: { color: C.ok, position: 'insideStartTop', formatter: `${bench.label}基准 ${bench.value.toFixed(3)}` } }] } } : {}) }),
        ],
      },
    }
  }, [d, limits, plant, stdLabel, per, bench])

  if (plants && !plants.length) return <NoPlant />
  const s = d?.sum || {}
  const L = ov?.latest || {}
  const days = { '24h': 1, '7d': 7, '30d': 30 }[rk]
  const loadAvg = plant && s.inflow ? s.inflow / days / (plant.capacity * 10000) * 100 : null
  const band = loadBand(loadAvg)
  const kwhMeasured = s.kwh_t != null ? Number(s.kwh_t) : s.power > 0 && s.inflow > 0 ? s.power / s.inflow : null
  const benchDev = bench ? benchDeviation(kwhMeasured, bench.value) : null
  const benchColor = benchDev == null ? undefined : benchDev > 10 ? '#fbbf24' : '#34d399'
  const gPerM3 = v => v != null && s.inflow > 0 ? v * 1000 / s.inflow : null  // kg → g/m³
  const rows = units?.map(u => {
    const st = ust.find(x => x.unitId === u.id) || { total: 0, status: {} }
    const [pn, pv, pu] = unitParam(u, L, s, gas)
    return { ...u, st, pn, pv, pu }
  })

  // 图表卡：加载中骨架 / 失败与空数据空态
  const chart = (key, series) => fail ? <Empty text="数据加载失败" /> : !d ? <div className="hud-skel" style={{ flex: 1 }} />
    : !d[series]?.dims.length ? <Empty text="所选周期暂无数据" /> : <HudChart key={key + rk} option={opts[key]} />

  return <div className={'ww-e' + (view === 'run' ? ' ww-pro-page' : '')} style={{ gap: 12, gridTemplateColumns: 'repeat(3,minmax(0,1fr))',
    gridTemplateRows: view === 'run' ? '40px minmax(96px,auto) minmax(220px,1.08fr) minmax(0,1fr) minmax(0,1fr)' : '40px auto minmax(96px,auto) minmax(0,1fr) minmax(0,1fr)' }}>
    <WwTop className="ww-span" style={{ gridColumn: '1/-1' }} left={<>
      <HudPlantPicker plants={plants} pid={pid} setPid={setPid} />
      <HudSeg value={view} onChange={setView} items={[{ k: 'run', t: '生产运行' }, { k: 'matrix', t: '测点矩阵与能耗' }, { k: 'predict', t: '预测与问数' }]} />
      <PlantDetail kind="production" pid={pid} />
      {plant && <>
        <WwCap k="工艺" v={plant.process} />
        <WwCap k="设计规模" v={plant.capacity} unit="万m³/d" />
        <WwCap k="排放标准" v={plant.standard} />
      </>}
    </>} right={view !== 'run' ? <WwCap k="工艺态势" v="近 24 小时" /> : <>
      <span className="t-muted" style={{ fontSize: 12 }}>{r.gran === 'hour' ? '小时粒度' : '日粒度'}</span>
      <HudRange value={rk} onChange={setRk} />
    </>} />
    <T58Posture path="/cockpit/sector/wwtp-deep" title="污水工艺态势 · T48–T50" items={[["bioDiagnostics","生化镜检诊断"],["membraneTrains","膜组件 TMP / 衰减"],["membraneCipLogs","膜系统 CIP 清洗"],["surchargeBills","工业纳管加价"]]} />

    {view !== 'run' ? <T25Block key={pid} pid={pid} plant={plant} predict={view === 'predict'} /> : <>
    <HudKpis style={{ gridColumn: '1/-1' }}>
      <HudKpi k="期间处理水量" icon="drop" v={s.inflow != null ? s.inflow / 10000 : null} n={2} unit="万m³" color="var(--hud-primary)"
        sub={<>日均 <b className="num">{s.inflow != null ? fmt(s.inflow / 10000 / days, 2) : '--'}</b> 万m³/d</>} />
      <HudKpi k="平均负荷率" icon="gauge" kind="gauge" v={loadAvg} pct={Math.min(loadAvg || 0, 100)} n={1} unit="%"
        ringColor={loadAvg > 100 ? 'var(--hud-orange)' : band?.c || 'var(--hud-primary)'} sub={`设计 ${plant?.capacity ?? '--'} 万m³/d${band ? ' · ' + band.t : ''}`} />
      <HudKpi k="电耗" icon="zap" kind="dual" sv={[
        { k: '用电量', v: s.power != null ? s.power / 10000 : null, n: 2, unit: '万kWh' },
        { k: '吨水电耗', v: s.kwh_t, n: 3, unit: 'kWh/m³', color: 'var(--hud-primary)' },
      ]} />
      <HudKpi k="药耗（折纯/投加量）" icon="flask" kind="dual" sv={[
        { k: 'PAC 絮凝剂', v: s.pac != null ? s.pac / 1000 : null, n: 2, unit: 't' },
        { k: '碳源（乙酸钠等）', v: s.carbon != null ? s.carbon / 1000 : null, n: 2, unit: 't' },
      ]} sub={<>PAC {s.pac != null ? fmt(s.pac / 1000, 2) : '--'}t · 碳源 {s.carbon != null ? fmt(s.carbon / 1000, 2) : '--'}t · PAM {s.pam != null ? fmt(s.pam / 1000, 2) : '--'}t · 次氯酸钠 {s.naclo != null ? fmt(s.naclo / 1000, 2) : '--'}t</>} />
      <HudKpi k="平均 DO" icon="wind" v={s.do_avg} n={2} unit="mg/L" color="var(--hud-ok)" sub="好氧段溶解氧均值" />
    </HudKpis>
    <ProductionBalance latest={L} summary={s} period={r.t} plantName={plant?.shortName || plant?.name} />

    <HudPanel title={`处理水量与负荷率 · ${r.t}`} icon="chart" ext={band && <span title="负荷率健康区间：80%~95% 为高效区；>100% 为超负荷警示" style={{ color: band.c }}>平均 {fmt(loadAvg, 1)}% · {band.t}</span>}>{chart('flow', 'a')}</HudPanel>
      <HudPanel title={`进水水质 · ${r.t}`} icon="drop"
      ext={<span style={{ fontSize: 11.5 }}>24h加权(HRT 10–18h)去除率 COD {removalAvg.cod ?? '--'}% / NH₃ {removalAvg.nh3 ?? '--'}% / TN {removalAvg.tn ?? '--'}% / TP {removalAvg.tp ?? '--'}%</span>}>
      {chart('inq', 'b')}
    </HudPanel>
    <HudPanel title={`出水水质（限值占比）· ${r.t}`} icon="checkSq" ext={<span style={{ color: '#fbbf24' }}>{stdLabel}</span>}>{chart('outq', 'c')}</HudPanel>
    <HudPanel title={`生物池 DO / MLSS · ${r.t}`} icon="activity">{chart('bio', 'e')}</HudPanel>
    <HudPanel title={`电耗药耗 · ${r.t}`} icon="zap" ext={<span title={`行业基准：${BENCH_TEXT}；药耗 PAC ${fmt(gPerM3(s.pac), 1)} / 碳源 ${fmt(gPerM3(s.carbon), 1)} g/m³（暂无行业基准）`} style={{ color: benchColor }}>
      {bench ? `${bench.label} ${bench.value.toFixed(3)} · 实测 ${kwhMeasured == null ? '--' : kwhMeasured.toFixed(3)} · ${signed(benchDev)}` : '暂无电耗基准'}</span>}>{chart('energy', 'a')}</HudPanel>
    <HudPanel title="工艺单元运行参数" icon="layers" className="ww-nowrap" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
      ext={rows ? <span>共 <b className="num">{rows.length}</b> 个工艺单元</span> : null}>
      {!rows ? <Loading /> : !rows.length ? <Empty text="暂无工艺单元" /> : <div className="ww-scroll"><DataTable rows={rows} columns={[
        { k: 'name', t: '工艺单元', r: u => <span style={{ color: '#f1f5f9' }}>{u.name}</span> },
        { k: 'stage', t: '工艺段', w: 70, r: u => <span className="t-muted">{u.stage}</span> },
        { k: 'pn', t: '关键参数', r: u => u.pv ? <span><span className="t-muted">{u.pn} </span><b className="num" style={{ color: 'var(--hud-primary)' }}>{u.pv}</b> <small className="t-muted">{u.pu}</small></span> : <span className="t-muted">--</span> },
        { k: 'run', t: '运行/总数', w: 76, r: u => <span className="num">{u.st.status.running || 0}/{u.st.total}</span> },
        { k: 'fault', t: '故障/检修', w: 76, r: u => <span className="num"><b style={{ color: 'var(--hud-danger)' }}>{u.st.status.fault || 0}</b> / <b style={{ color: 'var(--hud-warn)' }}>{u.st.status.maintain || 0}</b></span> },
        { k: 'h', t: '健康度', w: 56, r: u => <span className="num" style={{ color: u.st.avgHealth >= 85 ? 'var(--hud-ok)' : u.st.avgHealth >= 78 ? 'var(--hud-warn)' : 'var(--hud-orange)' }}>{fmt(u.st.avgHealth, 1)}</span> },
      ]} /></div>}
    </HudPanel>
    </>}
  </div>
}
