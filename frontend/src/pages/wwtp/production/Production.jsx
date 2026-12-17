import { PlantDetail } from '../shared/P5Plant'
import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { DataTable, fmt } from '../../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudChart, HudSeg, HudDeepLink } from '../../../components/hud'
import { usePlants, NoPlant, toSeries, LEG } from '../shared/common'
import { wapi, rangeOf, shortDim } from '../shared/wapi'
import { w2api, tfmt, dfmt } from '../control/api'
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
const cell = (v, n = 3) => v == null || v === '' || !Number.isFinite(Number(v)) ? '--' : Number(v).toFixed(n)
// 生产日报 CSV：UTF-8 BOM 便于 Excel 直接识别中文；缺值严格输出 --，不补零
function downloadCsv(name, rows) {
  const esc = v => { const t = v == null ? '' : String(v); return /[",\r\n]/.test(t) ? '"' + t.replace(/"/g, '""') + '"' : t }
  const text = '\uFEFF' + rows.map(r => r.map(esc).join(',')).join('\r\n')
  const url = URL.createObjectURL(new Blob([text], { type: 'text/csv;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url; a.download = name; document.body.appendChild(a); a.click(); a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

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
    ]).then(([a, b, c, e, s]) => { if (active) setD({ a: toSeries(a), b: toSeries(b), c: toSeries(c), e: toSeries(e), sum: s.rows?.[0] || {} }) }).catch(() => { if (active) { setD(null); setFail(true) } })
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
    return { cod: calc('cod_in', 'cod_out'), nh3: calc('nh3_in', 'nh3_out'), tn: calc('tn_in', 'tn_out'), tp: calc('tp_in', 'tp_out') }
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
  const exportCsv = () => {
    if (!d) return
    const idx = (ser, k) => new Map(ser.dims.map((dim, i) => [dim, ser.col(k)[i]]))
    const m = { inflow: idx(d.a, 'inflow'), power: idx(d.a, 'power'), kwh: idx(d.a, 'kwh_t'), pac: idx(d.a, 'pac'), carbon: idx(d.a, 'carbon'), sludge: idx(d.a, 'sludge'),
      codIn: idx(d.b, 'cod_in'), nh3In: idx(d.b, 'nh3_in'), tnIn: idx(d.b, 'tn_in'), tpIn: idx(d.b, 'tp_in'),
      codOut: idx(d.c, 'cod_out'), nh3Out: idx(d.c, 'nh3_out'), tnOut: idx(d.c, 'tn_out'), tpOut: idx(d.c, 'tp_out'), doAvg: idx(d.e, 'do_avg'), mlss: idx(d.e, 'mlss') }
    const cap = Number(plant?.capacity) * 10000 / (per === 'h' ? 24 : 1)
    const head = ['厂站', '时间', `处理水量(m³/${per})`, '负荷率(%)', '负荷区间', '用电量(kWh)', '吨水电耗(kWh/m³)', '电耗基准(kWh/m³)', '电耗偏差(%)', 'PAC(kg)', '碳源(kg)', '污泥量(t)',
      '进水COD(mg/L)', '进水氨氮(mg/L)', '进水总氮(mg/L)', '进水总磷(mg/L)', '出水COD(mg/L)', '出水氨氮(mg/L)', '出水总氮(mg/L)', '出水总磷(mg/L)', '平均DO(mg/L)', 'MLSS(mg/L)']
    const dims = [...new Set([...d.a.dims, ...d.b.dims, ...d.c.dims, ...d.e.dims])].sort()
    const body = dims.map(t => {
      const inflow = m.inflow.get(t) ?? null, power = m.power.get(t) ?? null
      const load = inflow != null && cap > 0 ? inflow / cap * 100 : null
      const kwh = m.kwh.get(t) ?? (power != null && inflow > 0 ? power / inflow : null)
      const dv = bench ? benchDeviation(kwh, bench.value) : null
      return [plant?.name || '--', t, cell(inflow, 0), cell(load, 1), loadBand(load)?.t || '--', cell(power, 0), cell(kwh, 3), bench ? cell(bench.value, 3) : '--', cell(dv, 1),
        cell(m.pac.get(t), 1), cell(m.carbon.get(t), 1), cell(m.sludge.get(t), 2),
        cell(m.codIn.get(t), 1), cell(m.nh3In.get(t), 2), cell(m.tnIn.get(t), 2), cell(m.tpIn.get(t), 3),
        cell(m.codOut.get(t), 1), cell(m.nh3Out.get(t), 2), cell(m.tnOut.get(t), 2), cell(m.tpOut.get(t), 3), cell(m.doAvg.get(t), 2), cell(m.mlss.get(t), 0)]
    })
    const total = [plant?.name || '--', `期间合计/均值(${r.t})`, cell(s.inflow, 0), cell(loadAvg, 1), band?.t || '--', cell(s.power, 0), cell(kwhMeasured, 3), bench ? cell(bench.value, 3) : '--', cell(benchDev, 1),
      cell(s.pac, 1), cell(s.carbon, 1), cell(s.sludge, 2), '--', '--', '--', '--', '--', '--', '--', '--', cell(s.do_avg, 2), '--']
    const note = [`工艺 ${plant?.process || '--'}；${bench ? `对标 ${bench.label} ${bench.value.toFixed(3)} kWh/m³` : '当前工艺暂无电耗行业基准'}；行业基准：${BENCH_TEXT}；负荷率高效区 80%~95%，>100% 为超负荷`]
    const stamp = new Date().toISOString().slice(0, 10).replace(/-/g, '')
    downloadCsv(`生产日报_${plant?.shortName || plant?.name || pid}_${rk}_${stamp}.csv`, [head, ...body, total, [], note])
  }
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
      <button className="hud-btn ghost sm" disabled={!d} onClick={exportCsv} title="导出当前厂站、当前周期的生产日报（UTF-8 BOM，缺值显示 --）">导出生产日报 CSV</button>
    </>} />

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
      <HudKpi k="药耗" icon="flask" kind="dual" sv={[
        { k: 'PAC 投加', v: s.pac != null ? s.pac / 1000 : null, n: 2, unit: 't' },
        { k: '碳源投加', v: s.carbon != null ? s.carbon / 1000 : null, n: 2, unit: 't' },
      ]} />
      <HudKpi k="平均 DO" icon="wind" v={s.do_avg} n={2} unit="mg/L" color="var(--hud-ok)" sub="好氧段溶解氧均值" />
    </HudKpis>
    <ProductionBalance latest={L} summary={s} period={r.t} plantName={plant?.shortName || plant?.name} />

    <HudPanel title={`处理水量与负荷率 · ${r.t}`} icon="chart" ext={band && <span title="负荷率健康区间：80%~95% 为高效区；>100% 为超负荷警示" style={{ color: band.c }}>平均 {fmt(loadAvg, 1)}% · {band.t}</span>}>{chart('flow', 'a')}</HudPanel>
    <HudPanel title={`进水水质 · ${r.t}`} icon="drop"
      ext={<span>mg/L · 去除率 COD {removalAvg.cod ?? '--'}% / NH₃ {removalAvg.nh3 ?? '--'}% / TN {removalAvg.tn ?? '--'}% / TP {removalAvg.tp ?? '--'}%</span>}>
      {chart('inq', 'b')}
    </HudPanel>
    <HudPanel title={`出水水质（限值占比）· ${r.t}`} icon="checkSq" ext={<span style={{ color: '#fbbf24' }}>{stdLabel}</span>}>{chart('outq', 'c')}</HudPanel>
    <HudPanel title={`生物池 DO / MLSS · ${r.t}`} icon="activity">{chart('bio', 'e')}</HudPanel>
    <HudPanel title={`电耗药耗 · ${r.t}`} icon="zap" ext={<span title={`行业基准：${BENCH_TEXT}；药耗 PAC ${fmt(gPerM3(s.pac), 1)} / 碳源 ${fmt(gPerM3(s.carbon), 1)} g/m³（暂无行业基准）`} style={{ color: benchColor }}>
      {bench ? `${bench.label} ${bench.value.toFixed(3)} · 实测 ${kwhMeasured == null ? '--' : kwhMeasured.toFixed(3)} · ${signed(benchDev)}` : '暂无电耗基准'}</span>}>{chart('energy', 'a')}</HudPanel>
    <HudPanel title="工艺单元运行参数" icon="layers" className="ww-nowrap" bodyStyle={{ display: 'flex', flexDirection: 'column', padding: '6px 10px' }}
      ext={<HudDeepLink inline to="/biz/equip/ledger" params={{ plantId: pid }}>设备台账</HudDeepLink>}>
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
