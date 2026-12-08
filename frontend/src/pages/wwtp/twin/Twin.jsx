import React, { Suspense, lazy, useEffect, useMemo, useState } from 'react'
import { api } from '../../../api'
import { Panel, Stat, Chart, DataTable, Drawer, Tag, statusTag, fmt } from '../../../components/ui'
import { usePlants, PlantPicker, NoPlant, LEG } from '../shared/common'
import { wapi } from '../shared/wapi'
import TwinStage from './TwinStage'
import '../shared/wwtp.css'

// three 只在进入三维模式时按需加载，不进入首屏依赖
const Twin3D = lazy(() => import('../twin3d/Twin3D'))

const DEV_ST = [['running', '运行', '#2ee6a6'], ['stopped', '备用/停机', '#6f8fae'], ['maintain', '检修', '#ffc53d'], ['fault', '故障', '#ff4d4f']]
const OUT = [['cod_out', 'COD', 1], ['nh3_out', '氨氮', 2], ['tn_out', '总氮', 2], ['tp_out', '总磷', 3]]
const healthColor = h => h >= 85 ? '#2ee6a6' : h >= 78 ? '#ffc53d' : '#ff8a3d'
const ago = t => {
  const m = Math.round((Date.now() - new Date(t)) / 60000)
  return m < 60 ? `${m}分钟前` : m < 1440 ? `${Math.floor(m / 60)}小时前` : `${Math.floor(m / 1440)}天前`
}

// 孪生总览：厂站选择 + 工艺孪生 + 进水/出水/能耗药耗/设备/预警
export default function Twin() {
  const { plants, pid, plant, setPid } = usePlants()
  const [ov, setOv] = useState(null)
  const [units, setUnits] = useState([])
  const [ustats, setUstats] = useState([])
  const [series, setSeries] = useState(null)
  const [unit, setUnit] = useState(null)
  const [devs, setDevs] = useState(null)
  const [mode, setMode] = useState('3d')   // 3d 三维孪生 | 2d 二维流程

  useEffect(() => {
    if (!pid) return
    setOv(null); setUnits([]); setUstats([]); setSeries(null); setUnit(null)
    let alive = true
    const load = () => Promise.all([api.plantOverview(pid), api.plantUnits(pid), wapi.unitStats(pid),
      api.plantSeries(pid, ['inflow', 'cod_in', 'nh3_in', 'tn_in', 'tp_in', 'cod_out', 'nh3_out', 'tn_out', 'tp_out'], 24)])
      .then(([o, u, s, se]) => { if (!alive) return; setOv(o); setUnits(u); setUstats(s); setSeries(se) }).catch(() => {})
    load()
    const t = setInterval(load, 60000) // 每分钟刷新实时值
    return () => { alive = false; clearInterval(t) }
  }, [pid])

  useEffect(() => {
    if (!unit || mode === '3d') return
    setDevs(null)
    api.plantDevices(pid, unit.id).then(setDevs).catch(() => setDevs([]))
  }, [unit])

  const L = ov?.latest || {}
  const limits = useMemo(() => Object.fromEntries((ov?.metricDefs || []).map(d => [d.code, d.limit])), [ov])
  const today = ov?.today?.rows?.[0] || {}
  // 设备状态按厂内工艺单元设备统计（与孪生单元口径一致，不含所辖泵站/农污站设备）
  const devMap = {}
  ustats.forEach(u => Object.entries(u.status).forEach(([k, n]) => { devMap[k] = (devMap[k] || 0) + n }))
  const devTotal = ustats.reduce((a, u) => a + u.total, 0)
  const loadRate = plant && L.inflow ? L.inflow * 24 / (plant.capacity * 10000) * 100 : null

  const inOpt = useMemo(() => series && {
    grid: { left: 50, right: 46, top: 42, bottom: 24 },
    legend: { ...LEG, data: ['进水流量', 'COD'], top: 0, left: 'center' },
    xAxis: { type: 'category', data: series.inflow.map(p => p[0].slice(6)), axisLabel: { color: '#7fb0dd', interval: 5 } },
    yAxis: [{ type: 'value', name: 'm³/h', splitNumber: 3, nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: 'mg/L', splitNumber: 3, splitLine: { show: false }, nameTextStyle: { color: '#7fb0dd' } }],
    series: [
      { name: '进水流量', type: 'line', smooth: true, symbol: 'none', data: series.inflow.map(p => p[1]), areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(47,180,255,.5)' }, { offset: 1, color: 'rgba(47,180,255,0)' }] } } },
      { name: 'COD', type: 'line', smooth: true, symbol: 'none', yAxisIndex: 1, data: series.cod_in.map(p => p[1]), lineStyle: { color: '#ffc53d' }, itemStyle: { color: '#ffc53d' } },
    ],
  }, [series])
  const nOpt = useMemo(() => series && {
    grid: { left: 40, right: 16, top: 42, bottom: 24 },
    legend: { ...LEG, data: ['氨氮', '总氮', '总磷×10'], top: 0, left: 'center' },
    xAxis: { type: 'category', data: series.nh3_in.map(p => p[0].slice(6)), axisLabel: { color: '#7fb0dd', interval: 5 } },
    yAxis: { type: 'value', name: 'mg/L', splitNumber: 3, nameTextStyle: { color: '#7fb0dd' } },
    series: [
      { name: '氨氮', type: 'line', smooth: true, symbol: 'none', data: series.nh3_in.map(p => p[1]), lineStyle: { color: '#3ff2ff' }, itemStyle: { color: '#3ff2ff' } },
      { name: '总氮', type: 'line', smooth: true, symbol: 'none', data: series.tn_in.map(p => p[1]), lineStyle: { color: '#2ee6a6' }, itemStyle: { color: '#2ee6a6' } },
      { name: '总磷×10', type: 'line', smooth: true, symbol: 'none', data: series.tp_in.map(p => +(p[1] * 10).toFixed(2)), lineStyle: { color: '#b37feb' }, itemStyle: { color: '#b37feb' } },
    ],
  }, [series])
  // 出水四项 24h 限值占比
  const outOpt = useMemo(() => series && Object.keys(limits).length && {
    grid: { left: 42, right: 12, top: 42, bottom: 24 },
    legend: { ...LEG, top: 0, left: 'center' },
    tooltip: { trigger: 'axis', valueFormatter: v => v + '%' },
    xAxis: { type: 'category', data: series.cod_out.map(p => p[0].slice(6)), axisLabel: { color: '#7fb0dd', interval: 5 } },
    yAxis: { type: 'value', min: 0, max: 100, interval: 50, name: '占限值%', nameTextStyle: { color: '#7fb0dd' } },
    series: OUT.map(([c, n], i) => ({
      name: n, type: 'line', smooth: true, symbol: 'none', data: series[c].map(p => +(p[1] / limits[c] * 100).toFixed(1)),
      ...(i === 0 ? { markLine: { silent: true, symbol: 'none', label: { color: '#ffc53d', formatter: '预警线80%', position: 'insideEndTop' }, lineStyle: { color: '#ffc53d', type: 'dashed' }, data: [{ yAxis: 80 }] } } : {}),
    })),
  }, [series, limits])
  const devOpt = useMemo(() => ustats.length > 0 && {
    tooltip: { trigger: 'item' }, legend: { show: false },
    series: [{
      type: 'pie', radius: ['58%', '82%'], center: ['50%', '50%'], label: { show: false },
      itemStyle: { borderColor: '#031533', borderWidth: 2 },
      data: DEV_ST.map(([k, n, c]) => ({ name: n, value: devMap[k] || 0, itemStyle: { color: c } })),
    }],
  }, [ustats])

  if (plants && !plants.length) return <NoPlant />
  const ust = ustats.find(s => s.unitId === unit?.id)
  const devPanel = <Panel title="设备状态统计" ext={<span>厂内工艺设备 {fmt(devTotal, 0)} 台</span>}>
    <div style={{ display: 'flex', height: '100%', alignItems: 'center' }}>
      <div style={{ width: 136, height: 136, position: 'relative', flex: 'none' }}>
        <Chart option={devOpt} />
        <div style={{ position: 'absolute', inset: 0, display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', pointerEvents: 'none' }}>
          <div className="num" style={{ fontSize: 22, color: '#fff' }}>{devTotal ? fmt((devMap.running || 0) / devTotal * 100, 1) : '--'}%</div>
          <div className="muted" style={{ fontSize: 12 }}>运行率</div>
        </div>
      </div>
      <div style={{ flex: 1, paddingLeft: 12 }}>
        {DEV_ST.map(([k, n, c]) => <div key={k} className="flex" style={{ justifyContent: 'space-between', padding: '4px 0', borderBottom: '1px dashed rgba(0,170,255,.15)' }}>
          <span><i style={{ display: 'inline-block', width: 8, height: 8, background: c, marginRight: 8, boxShadow: `0 0 6px ${c}` }} />{n}</span>
          <b className="num" style={{ fontSize: 17, color: c }}>{fmt(devMap[k] || 0, 0)}</b></div>)}
      </div>
    </div>
  </Panel>
  const alarmPanel = <Panel title="当前预警" ext={<span>未关闭 {ov?.alarms?.length ?? '--'} 条</span>}>
    {!ov ? <div className="loading">加载中…</div> : !ov.alarms.length ? <div className="empty">暂无预警</div> :
      <div className="ww-alarm-list">{ov.alarms.map(a => <div key={a.id} className="ww-alarm">
        <Tag c={a.level === 1 ? 'red' : a.level === 2 ? 'orange' : 'yellow'}>{['', '紧急', '重要', '一般'][a.level]}</Tag>
        <div className="t"><div>{a.source === 'ai' && <Tag c="blue">AI</Tag>} {a.title}</div><div className="c">{a.category} · {a.content}</div></div>
        <span className="tm">{ago(a.createdAt)}</span>
      </div>)}</div>}
  </Panel>
  return <div className="grid" style={{ gridTemplateColumns: '372px 1fr 392px', gridTemplateRows: '50px 1fr' }}>
    <div className="ww-top" style={{ gridColumn: '1/4' }}>
      <span className="lbl">厂站</span>
      <PlantPicker plants={plants} pid={pid} setPid={setPid} />
      {plant && <div className="ww-chips">
        <div className="ww-chip">工艺<b>{plant.process}</b></div>
        <div className="ww-chip">设计规模<b>{plant.capacity} 万m³/d</b></div>
        <div className="ww-chip">排放标准<b>{plant.standard}</b></div>
        <div className="ww-chip">污泥处置<b>{plant.sludgeRoute}</b></div>
        <div className="ww-chip">投运<b>{plant.builtYear}</b></div>
      </div>}
    </div>

    {/* 左：进水 + 设备 */}
    <div className="grid" style={{ gridTemplateRows: '250px 1fr 1fr 190px', minHeight: 0 }}>
      <Panel title="进水实时" ext={<span>小时值 · {plant?.shortName}</span>}>
        <div className="ww-stats" style={{ gridTemplateColumns: '1fr 1fr' }}>
          <Stat k="进水流量" v={fmt(L.inflow, 0)} unit="m³/h" color="#3ff2ff" />
          <Stat k="负荷率" v={fmt(loadRate, 1)} unit="%" color={loadRate > 100 ? '#ff8a3d' : undefined} />
          <Stat k="COD" v={fmt(L.cod_in, 1)} unit="mg/L" />
          <Stat k="氨氮" v={fmt(L.nh3_in, 2)} unit="mg/L" />
          <Stat k="总氮" v={fmt(L.tn_in, 2)} unit="mg/L" />
          <Stat k="总磷" v={fmt(L.tp_in, 2)} unit="mg/L" />
        </div>
      </Panel>
      <Panel title="进水水量 / COD · 24h"><Chart option={inOpt} /></Panel>
      <Panel title="进水氮磷 · 24h"><Chart option={nOpt} /></Panel>
      {devPanel}
    </div>

    {/* 中：孪生舞台 */}
    <Panel title={`${mode === '3d' ? '三维孪生' : '工艺流程孪生'}${plant ? ' · ' + plant.name + ' · ' + plant.process : ''}`} bodyStyle={{ padding: 0, overflow: 'hidden' }}
      ext={<>{mode === '2d' && <div className="ww-legend"><span><i style={{ background: '#3ff2ff' }} />水线</span><span><i style={{ background: '#ff9a3d' }} />污泥线</span>
        <span><i style={{ background: '#2ee6a6' }} />臭气线</span><span>点击单元查看设备</span></div>}
        <div className="t3-mode"><button className={mode === '3d' ? 'on' : ''} onClick={() => setMode('3d')}>三维孪生</button><button className={mode === '2d' ? 'on' : ''} onClick={() => { setMode('2d'); setUnit(null) }}>二维流程</button></div></>}>
      {!units.length ? <div className="loading">孪生模型加载中…</div>
        : mode === '3d' ? <Suspense fallback={<div className="loading">三维引擎加载中…</div>}><Twin3D plant={plant} units={units} stats={ustats} latest={L} /></Suspense>
        : <TwinStage units={units} stats={ustats} latest={L} limits={limits} selected={unit?.id} onSelect={setUnit} />}
    </Panel>

    {/* 右：出水、能耗、预警 */}
    <div className="grid" style={{ gridTemplateRows: '262px 200px 1fr 1fr', minHeight: 0 }}>
      <Panel title="出水四项 · 对比限值" ext={<span>黄线=80%预警线</span>}>
        {OUT.map(([c, n, dg]) => {
          const v = L[c], lim = limits[c], r = v != null && lim ? v / lim * 100 : 0
          return <div key={c} className="ww-lim">
            <span className="n">{n}</span>
            <div className="ww-bar"><i className={r > 100 ? 'over' : r >= 80 ? 'warn' : ''} style={{ width: Math.min(100, r) + '%' }} /><em /></div>
            <span className="v">{fmt(v, dg)}<small>mg/L</small></span>
            <span className="sub">限值 {lim ?? '--'} mg/L · 占比 <b style={{ color: r > 100 ? '#ff4d4f' : r >= 80 ? '#ffc53d' : '#2ee6a6' }}>{fmt(r, 1)}%</b> · {r > 100 ? '超标' : r >= 80 ? '接近限值' : '达标'}</span>
          </div>
        })}
      </Panel>
      <Panel title="今日电耗药耗" ext={<span>今日0点至今</span>}>
        <div className="ww-stats" style={{ gridTemplateColumns: '1fr 1fr 1fr' }}>
          <Stat k="处理水量" v={fmt(today.inflow / 10000, 2)} unit="万m³" />
          <Stat k="用电量" v={fmt(today.power, 0)} unit="kWh" />
          <Stat k="吨水电耗" v={fmt(today.kwh_t, 3)} unit="kWh/m³" color="#3ff2ff" />
          <Stat k="除磷剂PAC" v={fmt(today.pac, 0)} unit="kg" />
          <Stat k="碳源" v={fmt(today.carbon, 0)} unit="kg" />
          <Stat k="吨水药耗" v={today.inflow ? fmt(((today.pac || 0) + (today.carbon || 0)) / today.inflow * 1000, 1) : '--'} unit="g/m³" />
        </div>
      </Panel>
      <Panel title="出水限值占比 · 24h"><Chart option={outOpt || null} /></Panel>
      {alarmPanel}
    </div>

    {unit && mode === '2d' && <Drawer title={`${unit.name} · 设备清单`} width={640} onClose={() => setUnit(null)}>
      <div className="ww-kv">
        <div><div className="k">工艺段</div><div className="v" style={{ fontSize: 16, paddingTop: 4 }}>{unit.stage}</div></div>
        <div><div className="k">设备总数</div><div className="v">{ust?.total ?? 0}</div></div>
        <div><div className="k">运行</div><div className="v" style={{ color: '#2ee6a6' }}>{ust?.status?.running ?? 0}</div></div>
        <div><div className="k">故障</div><div className="v" style={{ color: '#ff4d4f' }}>{ust?.status?.fault ?? 0}</div></div>
        <div><div className="k">检修</div><div className="v" style={{ color: '#ffc53d' }}>{ust?.status?.maintain ?? 0}</div></div>
        <div><div className="k">平均健康度</div><div className="v" style={{ color: healthColor(ust?.avgHealth ?? 100) }}>{fmt(ust?.avgHealth, 1)}</div></div>
      </div>
      <DataTable rows={devs} columns={[
        { k: 'code', t: '编号', w: 130 },
        { k: 'name', t: '设备名称' },
        { k: 'category', t: '类别', w: 70 },
        { k: 'status', t: '状态', w: 80, r: d => statusTag(d.status) },
        { k: 'health', t: '健康度', w: 120, r: d => <span><span className="ww-hbar"><i style={{ width: d.health + '%', background: healthColor(d.health) }} /></span><span className="num">{fmt(d.health, 1)}</span></span> },
        { k: 'critical', t: '关键', w: 44, r: d => d.critical ? <Tag c="orange">是</Tag> : '' },
      ]} />
    </Drawer>}
  </div>
}
