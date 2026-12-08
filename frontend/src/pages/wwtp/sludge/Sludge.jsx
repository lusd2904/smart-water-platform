import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { Panel, Stat, Chart, DataTable, fmt } from '../../../components/ui'
import { RangeTabs, toSeries, LEG } from '../shared/common'
import { shortDim } from '../shared/wapi'
import '../shared/wwtp.css'

const RANGES = [{ k: '7d', t: '近7天', preset: 'last_7d' }, { k: '30d', t: '近30天', preset: 'last_30d' }, { k: 'tm', t: '本月', preset: 'this_month' }]
const EF = 0.5703 // 全国电网平均排放因子 tCO2/MWh（生态环境部 2022 年度），用于电耗间接碳排估算
const M = ['inflow', 'sludge', 'power', 'carbon', 'pac', 'pv_gen']
// 光伏：自发自用率 = 光伏发电量 / 用电量（%），光伏减排 = 光伏发电量 / 1000 × EF（tCO₂e）
const pvOf = r => r && r.pv_gen != null ? { pvr: r.power ? r.pv_gen / r.power * 100 : null, pvco2: r.pv_gen / 1000 * EF } : {}
// 吨水指标：泥量 t/万m³，电耗 kWh/m³，药耗 g/m³
const per = r => r && r.inflow ? {
  sl: r.sludge / (r.inflow / 1e4), kwh: r.power / r.inflow, c: r.carbon * 1000 / r.inflow, p: r.pac * 1000 / r.inflow, ...pvOf(r),
} : pvOf(r)
const CMP = [
  ['kwh', '吨水电耗', 'kWh/m³', 3], ['c', '吨水碳源', 'g/m³', 1], ['p', '吨水PAC', 'g/m³', 1], ['sl', '吨水泥量', 't/万m³', 2], ['sludge', '污泥产量', 't', 1], ['pvr', '自发自用率', '%', 1],
]

// 污泥能源：污泥产量、电耗、药耗趋势与吨水指标，按厂对比
export default function Sludge() {
  const [rk, setRk] = useState('30d')
  const [ck, setCk] = useState('kwh')
  const [d, setD] = useState(null)
  const [plants, setPlants] = useState([])
  const r = RANGES.find(x => x.k === rk)
  useEffect(() => { api.plants().then(setPlants).catch(() => {}) }, [])
  useEffect(() => {
    setD(null)
    const tr = { preset: r.preset }
    Promise.all([
      api.metricQuery({ metrics: M, groupBy: 'time', granularity: 'day', timeRange: tr }),
      api.metricQuery({ metrics: M, groupBy: 'plant', timeRange: tr }),
      api.metricQuery({ metrics: M, groupBy: 'none', timeRange: tr }),
    ]).then(([t, p, s]) => setD({ t: toSeries(t), p: p.rows || [], s: s.rows?.[0] || {} })).catch(() => setD({ t: toSeries(null), p: [], s: {} }))
  }, [rk])

  const opts = useMemo(() => {
    if (!d) return {}
    const t = d.t, x = { type: 'category', data: t.dims.map(shortDim), axisLabel: { color: '#7fb0dd', hideOverlap: true } }
    const pr = t.rows.map(per)
    const g = { grid: { left: 54, right: 54, top: 44, bottom: 26 }, legend: { ...LEG, top: 0, left: 'center' }, xAxis: x }
    const grad = (a, b) => ({ type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: a }, { offset: 1, color: b }] })
    return {
      sludge: { ...g, yAxis: [{ type: 'value', name: 't' }, { type: 'value', name: 't/万m³', splitLine: { show: false } }],
        series: [{ name: '污泥产量', type: 'bar', barMaxWidth: 14, data: t.col('sludge'), itemStyle: { color: grad('#ffb35c', 'rgba(255,138,61,.15)') } },
          { name: '吨水泥量', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: pr.map(v => v.sl && +v.sl.toFixed(3)), lineStyle: { color: '#3ff2ff' }, itemStyle: { color: '#3ff2ff' } }] },
      power: { ...g, yAxis: [{ type: 'value', name: 'MWh' }, { type: 'value', name: 'kWh/m³', splitLine: { show: false }, min: v => +(v.min * .95).toFixed(2) }],
        series: [{ name: '用电量', type: 'bar', barMaxWidth: 14, data: t.col('power').map(v => v == null ? null : +(v / 1000).toFixed(1)), itemStyle: { color: grad('#2fb4ff', 'rgba(47,123,255,.15)') } },
          { name: '光伏发电', type: 'line', smooth: true, symbol: 'circle', symbolSize: 4, data: t.col('pv_gen').map(v => v == null ? null : +(v / 1000).toFixed(2)), lineStyle: { color: '#2ee6a6' }, itemStyle: { color: '#2ee6a6' }, areaStyle: { color: grad('rgba(46,230,166,.35)', 'rgba(46,230,166,0)') } },
          { name: '吨水电耗', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: pr.map(v => v.kwh && +v.kwh.toFixed(3)), lineStyle: { color: '#ffc53d' }, itemStyle: { color: '#ffc53d' } }] },
      chem: { ...g, yAxis: [{ type: 'value', name: 't' }, { type: 'value', name: 'g/m³', splitLine: { show: false } }],
        series: [{ name: '碳源', type: 'bar', stack: 'c', barMaxWidth: 14, data: t.col('carbon').map(v => v && +(v / 1000).toFixed(2)), itemStyle: { color: '#ff8a3d' } },
          { name: 'PAC', type: 'bar', stack: 'c', barMaxWidth: 14, data: t.col('pac').map(v => v && +(v / 1000).toFixed(2)), itemStyle: { color: '#b37feb' } },
          { name: '吨水药耗', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: pr.map(v => v.c != null ? +(v.c + v.p).toFixed(1) : null), lineStyle: { color: '#2ee6a6' }, itemStyle: { color: '#2ee6a6' } }] },
    }
  }, [d])

  const rows = useMemo(() => (d?.p || []).map(x => ({ ...x, ...per(x), route: plants.find(p => p.id === x.plantId)?.sludgeRoute })), [d, plants])
  const cmpOpt = useMemo(() => {
    if (!rows.length) return null
    const [k, n, u, dg] = CMP.find(c => c[0] === ck)
    const sorted = [...rows].sort((a, b) => (b[k] || 0) - (a[k] || 0))
    return {
      grid: { left: 64, right: 50, top: 26, bottom: 22 }, legend: { show: false },
      tooltip: { trigger: 'axis', valueFormatter: v => `${v} ${u}` },
      xAxis: { type: 'value' }, yAxis: { type: 'category', inverse: true, data: sorted.map(x => x.dim) },
      series: [{ name: n, type: 'bar', barMaxWidth: 16, data: sorted.map(x => x[k] == null ? null : +x[k].toFixed(dg)),
        label: { show: true, position: 'right', color: '#cfe8ff', fontFamily: 'var(--font-num)' },
        itemStyle: { color: { type: 'linear', x: 0, y: 0, x2: 1, y2: 0, colorStops: [{ offset: 0, color: 'rgba(47,180,255,.25)' }, { offset: 1, color: '#3ff2ff' }] } },
        markLine: sorted.length > 1 ? { silent: true, symbol: 'none', data: [{ type: 'average', name: '均值' }], lineStyle: { color: '#ffc53d', type: 'dashed' }, label: { color: '#ffc53d', position: 'start', formatter: p => `均值 ${p.value} ${u}` } } : undefined }],
    }
  }, [rows, ck])

  const s = d?.s || {}, ps = per(s)
  return <div className="grid" style={{ gridTemplateColumns: '1fr 1fr 1fr', gridTemplateRows: '50px 100px 1fr 1fr' }}>
    <div className="ww-top" style={{ gridColumn: '1/4' }}>
      <span className="lbl">统计范围</span><b style={{ color: '#fff' }}>当前组织下 {rows.length || '--'} 座污水厂</b>
      <span className="muted" style={{ fontSize: 12 }}>吨水指标 = 期间累计量 / 期间处理水量</span>
      <span style={{ marginLeft: 'auto' }} /><RangeTabs value={rk} onChange={setRk} ranges={RANGES} />
    </div>
    <div className="ww-kpis" style={{ gridColumn: '1/4', gridTemplateColumns: 'repeat(11,1fr)' }}>
      <Stat k="处理水量" v={fmt(s.inflow / 1e4, 1)} unit="万m³" />
      <Stat k="污泥产量" v={fmt(s.sludge, 1)} unit="t" color="#ffb35c" />
      <Stat k="吨水泥量" v={fmt(ps.sl, 2)} unit="t/万m³" />
      <Stat k="用电量" v={fmt(s.power / 1e4, 1)} unit="万kWh" />
      <Stat k="吨水电耗" v={fmt(ps.kwh, 3)} unit="kWh/m³" color="#3ff2ff" />
      <Stat k="碳源 / 吨水" v={fmt(s.carbon / 1000, 1)} unit={`t · ${fmt(ps.c, 1)}g/m³`} />
      <Stat k="PAC / 吨水" v={fmt(s.pac / 1000, 1)} unit={`t · ${fmt(ps.p, 1)}g/m³`} />
      <Stat k="电耗间接碳排" v={fmt(s.power / 1000 * EF, 0)} unit="tCO₂e" color="#ff8a3d" d={<span className="muted">因子 {EF} t/MWh</span>} />
      <Stat k="光伏发电量" v={fmt(s.pv_gen / 1e4, 1)} unit="万kWh" color="#2ee6a6" />
      <Stat k="自发自用率" v={fmt(ps.pvr, 1)} unit="%" color="#2ee6a6" d={<span className="muted">光伏 / 用电量</span>} />
      <Stat k="光伏减排" v={fmt(ps.pvco2, 0)} unit="tCO₂e" color="#2ee6a6" d={<span className="muted">因子 {EF} t/MWh</span>} />
    </div>
    <Panel title={`污泥产量趋势 · ${r.t}`}><Chart option={opts.sludge} /></Panel>
    <Panel title={`电耗 / 光伏趋势 · ${r.t}`}><Chart option={opts.power} /></Panel>
    <Panel title={`碳源 / PAC 药耗趋势 · ${r.t}`}><Chart option={opts.chem} /></Panel>
    <Panel title="按厂对比" ext={<div className="ww-seg sm">{CMP.map(([k, n]) => <button key={k} className={ck === k ? 'on' : ''} onClick={() => setCk(k)}>{n}</button>)}</div>}>
      {cmpOpt ? <Chart option={cmpOpt} /> : <div className="loading">加载中…</div>}
    </Panel>
    <Panel title="各厂污泥能源指标" style={{ gridColumn: '2/4' }} bodyStyle={{ padding: '6px 10px' }}>
      <DataTable rows={d ? rows : null} rowKey="plantId" columns={[
        { k: 'dim', t: '厂站', r: x => <span style={{ color: '#fff' }}>{x.dim}</span> },
        { k: 'inflow', t: '水量 万m³', r: x => <span className="num">{fmt(x.inflow / 1e4, 1)}</span> },
        { k: 'sludge', t: '污泥 t', r: x => <span className="num" style={{ color: '#ffb35c' }}>{fmt(x.sludge, 1)}</span> },
        { k: 'sl', t: '泥量 t/万m³', r: x => <span className="num">{fmt(x.sl, 2)}</span> },
        { k: 'power', t: '电耗 万kWh', r: x => <span className="num">{fmt(x.power / 1e4, 1)}</span> },
        { k: 'kwh', t: 'kWh/m³', r: x => <b className="num" style={{ color: '#3ff2ff' }}>{fmt(x.kwh, 3)}</b> },
        { k: 'c', t: '碳源 g/m³', r: x => <span className="num">{fmt(x.c, 1)}</span> },
        { k: 'p', t: 'PAC g/m³', r: x => <span className="num">{fmt(x.p, 1)}</span> },
        { k: 'co2', t: '碳排 tCO₂e', r: x => <span className="num" style={{ color: '#ff8a3d' }}>{fmt(x.power / 1000 * EF, 0)}</span> },
        { k: 'pv_gen', t: '光伏 万kWh', r: x => <span className="num" style={{ color: '#2ee6a6' }}>{fmt(x.pv_gen / 1e4, 1)}</span> },
        { k: 'pvr', t: '自发自用率 %', r: x => <b className="num" style={{ color: '#2ee6a6' }}>{fmt(x.pvr, 1)}</b> },
        { k: 'pvco2', t: '光伏减排 tCO₂e', r: x => <span className="num" style={{ color: '#2ee6a6' }}>{fmt(x.pvco2, 0)}</span> },
        { k: 'route', t: '污泥处置路线', r: x => <span className="muted">{x.route || '--'}</span> },
      ]} />
    </Panel>
  </div>
}
