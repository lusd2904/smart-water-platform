import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { Panel, Stat, Chart, DataTable, fmt } from '../../../components/ui'
import { usePlants, PlantPicker, RangeTabs, NoPlant, toSeries, LEG } from '../shared/common'
import { wapi, rangeOf, shortDim } from '../shared/wapi'
import '../shared/wwtp.css'

const line = (name, data, extra = {}) => ({ name, type: 'line', smooth: true, symbol: 'none', data, ...extra })
const area = c => ({ color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: c.replace(')', ',.45)').replace('rgb', 'rgba') }, { offset: 1, color: 'rgba(0,0,0,0)' }] } })

// 工艺单元关联的在线指标（按单元名称语义挂接）
function unitParam(u, L, sum) {
  const n = u.name
  if (n.includes('泵房')) return ['进水流量', fmt(L.inflow, 0), 'm³/h']
  if (n.includes('沉砂') || n.includes('初沉') || n.includes('膜格栅')) return ['进水COD', fmt(L.cod_in, 1), 'mg/L']
  if (u.stage === '生物处理' && !n.includes('二沉')) return ['DO / MLSS', `${fmt(L.do_avg, 2)} / ${fmt(L.mlss, 0)}`, 'mg/L']
  if (n.includes('二沉')) return ['出水COD', fmt(L.cod_out, 1), 'mg/L']
  if (n.includes('沉淀')) return ['出水总磷', fmt(L.tp_out, 3), 'mg/L']
  if (n.includes('滤池')) return ['出水总氮', fmt(L.tn_out, 2), 'mg/L']
  if (n.includes('消毒')) return ['出水氨氮', fmt(L.nh3_out, 2), 'mg/L']
  if (n.includes('污泥')) return ['期间泥量', fmt(sum?.sludge, 1), 't']
  return ['—', '', '']
}

export default function Production() {
  const { plants, pid, plant, setPid } = usePlants()
  const [rk, setRk] = useState('24h')
  const [d, setD] = useState(null)
  const [ov, setOv] = useState(null)
  const [units, setUnits] = useState(null)
  const [ust, setUst] = useState([])

  useEffect(() => {
    if (!pid) return
    setOv(null); setUnits(null)
    Promise.all([api.plantOverview(pid), api.plantUnits(pid), wapi.unitStats(pid)])
      .then(([o, u, s]) => { setOv(o); setUnits(u); setUst(s) }).catch(() => {})
  }, [pid])

  useEffect(() => {
    if (!pid) return
    setD(null)
    const r = rangeOf(rk)
    const base = { plantIds: [pid], groupBy: 'time', granularity: r.gran, timeRange: { preset: r.preset } }
    Promise.all([
      api.metricQuery({ ...base, metrics: ['inflow', 'power', 'pac', 'carbon', 'sludge'] }),
      api.metricQuery({ ...base, metrics: ['cod_in', 'nh3_in', 'tn_in', 'tp_in'] }),
      api.metricQuery({ ...base, metrics: ['cod_out', 'nh3_out', 'tn_out', 'tp_out'] }),
      api.metricQuery({ ...base, metrics: ['do_avg', 'mlss'] }),
      api.metricQuery({ plantIds: [pid], groupBy: 'none', timeRange: { preset: r.preset }, metrics: ['inflow', 'power', 'pac', 'carbon', 'sludge', 'do_avg'] }),
    ]).then(([a, b, c, e, s]) => setD({ a: toSeries(a), b: toSeries(b), c: toSeries(c), e: toSeries(e), sum: s.rows?.[0] || {} })).catch(() => setD(null))
  }, [pid, rk])

  const r = rangeOf(rk)
  const per = r.gran === 'hour' ? 'h' : 'd'
  const limits = useMemo(() => Object.fromEntries((ov?.metricDefs || []).map(x => [x.code, x.limit])), [ov])
  const x = s => ({ type: 'category', data: s.dims.map(shortDim), axisLabel: { color: '#7fb0dd', hideOverlap: true } })
  const dz = rk === '7d' ? { dataZoom: [{ type: 'inside' }] } : {}

  const opts = useMemo(() => {
    if (!d) return {}
    const { a, b, c, e } = d
    return {
      flow: {
        ...dz, grid: { left: 60, right: 50, top: 44, bottom: 26 }, legend: { ...LEG, top: 0, left: 'center' }, xAxis: x(a),
        yAxis: [{ type: 'value', name: `m³/${per}` }, { type: 'value', name: '负荷率%', splitLine: { show: false } }],
        series: [
          { name: '处理水量', type: 'bar', data: a.col('inflow'), barMaxWidth: 14, itemStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: '#3ff2ff' }, { offset: 1, color: 'rgba(47,180,255,.15)' }] } } },
          line('负荷率', a.col('inflow').map(v => v == null ? null : +(v / ((plant?.capacity || 1) * 10000 / (per === 'h' ? 24 : 1)) * 100).toFixed(1)), { yAxisIndex: 1, lineStyle: { color: '#ffc53d' }, itemStyle: { color: '#ffc53d' } }),
        ],
      },
      inq: {
        ...dz, grid: { left: 46, right: 46, top: 44, bottom: 26 }, legend: { ...LEG, top: 0, left: 'center' }, xAxis: x(b),
        yAxis: [{ type: 'value', name: 'COD' }, { type: 'value', name: '氮磷', splitLine: { show: false } }],
        series: [line('COD', b.col('cod_in'), { areaStyle: area('rgb(47,180,255)') }), line('氨氮', b.col('nh3_in'), { yAxisIndex: 1 }), line('总氮', b.col('tn_in'), { yAxisIndex: 1 }), line('总磷', b.col('tp_in'), { yAxisIndex: 1 })],
      },
      outq: {
        ...dz, grid: { left: 46, right: 16, top: 44, bottom: 26 }, legend: { ...LEG, top: 0, left: 'center' }, xAxis: x(c),
        tooltip: { trigger: 'axis', formatter: ps => ps[0].axisValue + '<br/>' + ps.map(p => `${p.marker}${p.seriesName} ${p.data?.raw ?? '--'} mg/L（${p.value}%）`).join('<br/>') },
        yAxis: { type: 'value', name: '占限值%', max: v => Math.max(100, Math.ceil(v.max / 10) * 10) },
        series: [['cod_out', 'COD'], ['nh3_out', '氨氮'], ['tn_out', '总氮'], ['tp_out', '总磷']].map(([k, n], i) =>
          line(n, c.col(k).map(v => ({ value: v == null || !limits[k] ? null : +(v / limits[k] * 100).toFixed(1), raw: v })),
            i ? {} : { markLine: { silent: true, symbol: 'none', data: [{ yAxis: 100 }, { yAxis: 80 }], lineStyle: { type: 'dashed', color: '#ff8a3d' }, label: { color: '#ffc53d', position: 'insideEndTop', formatter: p => p.value == 100 ? '限值' : '预警80%' } } })),
      },
      bio: {
        ...dz, grid: { left: 46, right: 56, top: 44, bottom: 26 }, legend: { ...LEG, top: 0, left: 'center' }, xAxis: x(e),
        yAxis: [{ type: 'value', name: 'DO mg/L' }, { type: 'value', name: 'MLSS mg/L', splitLine: { show: false }, min: v => Math.floor(v.min / 500) * 500 }],
        series: [line('平均DO', e.col('do_avg'), { lineStyle: { color: '#2ee6a6' }, itemStyle: { color: '#2ee6a6' }, areaStyle: area('rgb(46,230,166)') }),
          line('MLSS', e.col('mlss'), { yAxisIndex: 1, lineStyle: { color: '#b37feb' }, itemStyle: { color: '#b37feb' } })],
      },
      energy: {
        ...dz, grid: { left: 60, right: 96, top: 44, bottom: 26 }, legend: { ...LEG, top: 0, left: 'center' }, xAxis: x(a),
        yAxis: [{ type: 'value', name: 'kWh' }, { type: 'value', name: '药剂kg', splitLine: { show: false } }, { type: 'value', name: 'kWh/m³', offset: 46, splitLine: { show: false } }],
        series: [
          { name: '用电量', type: 'bar', stack: 'e', data: a.col('power'), barMaxWidth: 14, itemStyle: { color: '#2f7bff' } },
          line('PAC', a.col('pac'), { yAxisIndex: 1, lineStyle: { color: '#ffc53d' }, itemStyle: { color: '#ffc53d' } }),
          line('碳源', a.col('carbon'), { yAxisIndex: 1, lineStyle: { color: '#ff8a3d' }, itemStyle: { color: '#ff8a3d' } }),
          line('吨水电耗', a.col('kwh_t'), { yAxisIndex: 2, lineStyle: { color: '#3ff2ff', width: 2 }, itemStyle: { color: '#3ff2ff' } }),
        ],
      },
    }
  }, [d, limits, plant])

  if (plants && !plants.length) return <NoPlant />
  const s = d?.sum || {}
  const L = ov?.latest || {}
  const days = { '24h': 1, '7d': 7, '30d': 30 }[rk]
  const rows = units?.map(u => {
    const st = ust.find(x => x.unitId === u.id) || { total: 0, status: {} }
    const [pn, pv, pu] = unitParam(u, L, s)
    return { ...u, st, pn, pv, pu }
  })
  return <div className="grid" style={{ gridTemplateColumns: '1fr 1fr 1fr', gridTemplateRows: '50px 96px 1fr 1fr' }}>
    <div className="ww-top" style={{ gridColumn: '1/4' }}>
      <span className="lbl">厂站</span><PlantPicker plants={plants} pid={pid} setPid={setPid} />
      <span className="lbl" style={{ marginLeft: 'auto' }}>时间范围</span><RangeTabs value={rk} onChange={setRk} />
      <span className="muted" style={{ fontSize: 12 }}>{r.gran === 'hour' ? '小时粒度' : '日粒度'}</span>
    </div>
    <div className="ww-kpis" style={{ gridColumn: '1/4', gridTemplateColumns: 'repeat(8,1fr)' }}>
      <Stat k="期间处理水量" v={fmt(s.inflow / 10000, 2)} unit="万m³" color="#3ff2ff" />
      <Stat k="日均水量" v={fmt(s.inflow / 10000 / days, 2)} unit="万m³/d" />
      <Stat k="平均负荷率" v={plant && s.inflow ? fmt(s.inflow / days / (plant.capacity * 10000) * 100, 1) : '--'} unit="%" />
      <Stat k="用电量" v={fmt(s.power / 10000, 2)} unit="万kWh" />
      <Stat k="吨水电耗" v={fmt(s.kwh_t, 3)} unit="kWh/m³" color="#3ff2ff" />
      <Stat k="PAC投加" v={fmt(s.pac / 1000, 2)} unit="t" />
      <Stat k="碳源投加" v={fmt(s.carbon / 1000, 2)} unit="t" />
      <Stat k="平均DO" v={fmt(s.do_avg, 2)} unit="mg/L" color="#2ee6a6" />
    </div>
    <Panel title={`处理水量与负荷率 · ${r.t}`}><Chart option={opts.flow} /></Panel>
    <Panel title={`进水水质 · ${r.t}`} ext={<span>mg/L</span>}><Chart option={opts.inq} /></Panel>
    <Panel title={`出水水质（限值占比）· ${r.t}`}><Chart option={opts.outq} /></Panel>
    <Panel title={`生物池 DO / MLSS · ${r.t}`}><Chart option={opts.bio} /></Panel>
    <Panel title={`电耗药耗 · ${r.t}`}><Chart option={opts.energy} /></Panel>
    <Panel title="工艺单元运行参数" className="ww-nowrap" ext={<span>在线指标为最新小时值</span>} bodyStyle={{ padding: '6px 10px' }}>
      <DataTable rows={rows} columns={[
        { k: 'name', t: '工艺单元', r: u => <span style={{ color: '#fff' }}>{u.name}</span> },
        { k: 'stage', t: '工艺段', w: 70, r: u => <span className="muted">{u.stage}</span> },
        { k: 'pn', t: '关键参数', r: u => u.pv ? <span><span className="muted">{u.pn} </span><b className="num" style={{ color: '#3ff2ff' }}>{u.pv}</b> <small className="muted">{u.pu}</small></span> : <span className="muted">—</span> },
        { k: 'run', t: '运行/总数', w: 76, r: u => <span className="num">{u.st.status.running || 0}/{u.st.total}</span> },
        { k: 'fault', t: '故障/检修', w: 76, r: u => <span className="num"><b style={{ color: '#ff4d4f' }}>{u.st.status.fault || 0}</b> / <b style={{ color: '#ffc53d' }}>{u.st.status.maintain || 0}</b></span> },
        { k: 'h', t: '健康度', w: 56, r: u => <span className="num" style={{ color: u.st.avgHealth >= 85 ? '#2ee6a6' : u.st.avgHealth >= 78 ? '#ffc53d' : '#ff8a3d' }}>{fmt(u.st.avgHealth, 1)}</span> },
      ]} />
    </Panel>
  </div>
}
