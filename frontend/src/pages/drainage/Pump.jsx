// 泵站调蓄：泵站列表（类型/状态筛选、分页）→ 泵组设备、前池液位曲线、H2S
import React, { useEffect, useMemo, useState } from 'react'
import { Panel, Chart, DataTable, Pager, Tag, fmt, statusTag } from '../../components/ui'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { PUMP_KIND, PUMP_STATUS, pumpTag, pieOpt, Kpi, Field, PointSeries, AiCard, grad, tsLabel } from './common'
import './drainage.css'

const SIZE = 14

export default function Pump() {
  const [f, setF] = useState({ kind: '', status: '', keyword: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const stats = useApi(() => dapi.pumpStats(), [])
  const list = useApi(() => api.pumpStations({ ...f, page, size: SIZE }), [f.kind, f.status, f.keyword, page])
  useEffect(() => { if (!sel && list.data?.list?.length) setSel(list.data.list[0]) }, [list.data])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }

  const devs = useApi(() => sel ? api.devices({ station_type: 'pump', station_id: sel.id, size: 50 }) : Promise.resolve(null), [sel?.id])
  const pts = useApi(() => sel ? dapi.pointsByTarget('pump', sel.id) : Promise.resolve([]), [sel?.id])
  const levelPts = (pts.data || []).filter(p => p.kind === 'level')
  const gasPts = (pts.data || []).filter(p => p.kind === 'gas')
  const [tab, setTab] = useState('ops')
  const ops = useApi(() => sel ? dapi.pumpOps(sel.id) : Promise.resolve(null), [sel?.id])
  const rank = useApi(() => dapi.pumpEnergyRank(), [])
  const od = ops.data
  const opsO = useMemo(() => od && od.series.length ? {
    grid: { left: 44, right: 46, top: 30, bottom: 24 }, tooltip: { trigger: 'axis' },
    legend: { textStyle: { color: '#9cc9f0' }, top: 0, left: 'center', itemWidth: 12, itemHeight: 8 },
    xAxis: { type: 'category', data: od.series.map(x => tsLabel(x.ts)), axisLabel: { color: '#7fb0dd', fontSize: 10, interval: 11 } },
    yAxis: [{ type: 'value', name: od.station.kind === 'storage' ? '蓄水%' : 'kWh', nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: 'm', splitLine: { show: false }, nameTextStyle: { color: '#7fb0dd' } }],
    series: [
      od.station.kind === 'storage'
        ? { name: '蓄水率', type: 'line', smooth: true, showSymbol: false, data: od.series.map(x => x.fill), lineStyle: { color: '#b37feb' }, areaStyle: { color: grad('rgba(179,127,235,.4)', 'rgba(179,127,235,0)') } }
        : { name: '逐时电耗', type: 'bar', barMaxWidth: 5, data: od.series.map(x => ({ value: x.kwh, itemStyle: { color: x.tariff === '峰' ? '#ff8a3d' : x.tariff === '谷' ? '#2ee6a6' : '#2fb4ff' } })) },
      { name: '前池液位', type: 'line', yAxisIndex: 1, smooth: true, showSymbol: false, data: od.series.map(x => x.level), lineStyle: { color: '#3ff2ff', width: 1.5 } },
    ],
  } : null, [od])

  const s = stats.data
  const n = k => s?.status?.find(x => x.k === k)?.n || 0
  const total = (s?.status || []).reduce((a, b) => a + b.n, 0)
  const kindO = useMemo(() => s && pieOpt(s.kind.map(x => ({ name: PUMP_KIND[x.k] || x.k, value: x.n })), { center: ['30%', '52%'] }), [s])
  const devO = useMemo(() => s && pieOpt(s.devices.map(x => ({ name: ({ running: '运行', stopped: '备用/停机', fault: '故障', maintain: '检修' })[x.k] || x.k, value: x.n })),
    { center: ['30%', '52%'], colors: s.devices.map(x => ({ running: '#2ee6a6', stopped: '#5b8ff9', fault: '#ff4d4f', maintain: '#ffc53d' })[x.k] || '#8aa') }), [s])

  const cols = [
    { k: 'code', t: '编号', w: 110 },
    { k: 'name', t: '泵站名称' },
    { k: 'kind', t: '类型', r: r => PUMP_KIND[r.kind] || r.kind },
    { k: 'capacity', t: '能力', r: r => <span className="num">{fmt(r.capacity, 0)}<span className="muted"> {r.kind === 'storage' ? 'm³' : 'm³/h'}</span></span> },
    { k: 'pumpCount', t: '泵组', r: r => r.pumpCount + ' 台' },
    { k: 'level', t: '前池液位', r: r => <span className="num" style={{ color: r.level >= 3.5 ? '#ff8a3d' : '#cfe8ff' }}>{r.level} m</span> },
    { k: 'unmanned', t: '值守', r: r => r.unmanned ? <Tag c="blue">无人</Tag> : <Tag c="gray">有人</Tag> },
    { k: 'status', t: '状态', r: r => pumpTag(r.status) },
  ]
  const dcols = [
    { k: 'name', t: '设备' }, { k: 'category', t: '类别' },
    { k: 'powerKw', t: '功率', r: r => r.powerKw + ' kW' },
    { k: 'runHours', t: '累计运行', r: r => fmt(r.runHours, 0) + ' h' },
    { k: 'health', t: '健康度', r: r => <span className="num" style={{ color: r.health < 75 ? '#ff4d4f' : r.health < 85 ? '#ffc53d' : '#2ee6a6' }}>{fmt(r.health, 1)}</span> },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
  ]

  return <div className="dr-grid" style={{ gridTemplateColumns: '1.08fr 1fr' }}>
    <div className="dr-col">
      <Panel title="泵站运行概况" style={{ height: 236, flex: 'none' }} bodyStyle={{ display: 'grid', gridTemplateColumns: '300px 1fr 1fr', gap: 12 }}>
        <div className="dr-kpis" style={{ gridTemplateColumns: '1fr 1fr' }}>
          <Kpi k="泵站总数" v={total} unit="座" />
          <Kpi k="运行" v={n('running')} unit="座" c="#2ee6a6" />
          <Kpi k="待机" v={n('standby')} unit="座" c="#9cc9f0" />
          <Kpi k="故障" v={n('fault')} unit="座" c="#ff4d4f" />
        </div>
        <div><div className="dr-tip">泵站类型</div><div style={{ height: 160 }}><Chart option={kindO} /></div></div>
        <div><div className="dr-tip">泵组设备状态（无人值守 {s?.unmanned ?? '--'} 座）</div><div style={{ height: 160 }}><Chart option={devO} /></div></div>
      </Panel>
      <Panel title="泵站列表" style={{ flex: 1 }}>
        <div className="toolbar">
          <select className="dr-sel" value={f.kind} onChange={e => set('kind', e.target.value)}><option value="">全部类型</option>{Object.entries(PUMP_KIND).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
          <select className="dr-sel" value={f.status} onChange={e => set('status', e.target.value)}><option value="">全部状态</option>{['running', 'standby', 'fault'].map(k => <option key={k} value={k}>{PUMP_STATUS[k]}</option>)}</select>
          <input className="ipt" style={{ width: 180, padding: '4px 8px' }} placeholder="按编号搜索，如 P03" onKeyDown={e => e.key === 'Enter' && set('keyword', e.target.value.trim())} />
          <span className="dr-tip">回车搜索 · 点击行查看泵组与液位</span>
        </div>
        <DataTable columns={cols} rows={list.data?.list} onRow={setSel} selected={sel?.id} />
        {list.data && <Pager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
      </Panel>
    </div>
    <div className="dr-col">
      <Panel title={sel ? `${sel.name}` : '泵站详情'} ext={sel && <>{pumpTag(sel.status)}<span>{sel.code}</span></>} style={{ flex: 'none' }}>
        {sel ? <div className="dr-fields" style={{ gridTemplateColumns: '1fr 1fr 1fr' }}>
          <Field label="类型">{PUMP_KIND[sel.kind]}</Field><Field label="设计能力">{fmt(sel.capacity, 0)} {sel.kind === 'storage' ? 'm³' : 'm³/h'}</Field>
          <Field label="泵组">{sel.pumpCount} 台</Field><Field label="前池液位">{sel.level} m</Field>
          <Field label="值守方式">{sel.unmanned ? '无人值守' : '有人值守'}</Field><Field label="坐标">{sel.lng.toFixed(4)}, {sel.lat.toFixed(4)}</Field>
        </div> : <div className="empty">请选择泵站</div>}
      </Panel>
      <Panel title="前池液位曲线（近72小时）" ext={levelPts[0] && <span>警戒 {levelPts[0].limit} m · 当前 {levelPts[0].last} m</span>} style={{ flex: 0.85 }}>
        <PointSeries points={levelPts} empty="该泵站未接入液位监测" />
      </Panel>
      <Panel title={{ ops: od?.station?.kind === 'storage' ? '调蓄池蓄放过程与建议' : '能效与启停建议', gas: 'H₂S 有毒气体', rank: '单位电耗排行（估算）' }[tab]}
        ext={<div className="dr-tabs">{[['ops', sel?.kind === 'storage' ? '蓄放' : '能效'], ['rank', '电耗排行'], ['gas', 'H₂S']].map(([k, n]) => <button key={k} className={tab === k ? 'on' : ''} onClick={() => setTab(k)}>{n}</button>)}</div>} style={{ flex: 1.35 }}>
        {tab === 'gas' && <>{gasPts[0] && <div className="dr-tip">限值 {gasPts[0].limit} ppm · 当前 <b style={{ color: gasPts[0].last > gasPts[0].limit ? '#ff4d4f' : '#2ee6a6' }}>{gasPts[0].last}</b> ppm</div>}
          <div style={{ height: 'calc(100% - 20px)' }}><PointSeries points={gasPts} empty="该泵站未接入气体监测" /></div></>}
        {tab === 'ops' && <>
          {ops.loading && !od && <div className="loading">计算中…</div>}
          {ops.error && <div className="empty">{ops.error}</div>}
          {od && <>
            <AiCard ai={od.ai} compact level={od.ai.conclusion.includes('正常') ? 'blue' : 'yellow'} />
            <div className="dr-sum" style={{ margin: '6px 0 0' }}>
              {od.station.kind === 'storage' ? <><span>库容<b>{fmt(od.station.capacity, 0)}</b>m³</span><span>当前蓄水<b>{fmt(Math.min(100, od.station.level / 4.5 * 100), 0)}</b>%</span></>
                : <><span>单位电耗<b style={{ color: od.intensity > od.bench * 1.15 ? '#ff8a3d' : '#2ee6a6' }}>{fmt(od.intensity, 1)}</b>kWh/千m³</span><span>基准<b>{od.bench}</b></span><span>泵组效率<b>{fmt(od.eta, 0)}</b>%</span><span>峰时电量<b>{fmt(od.peakShare, 0)}</b>%</span><span>72h电费<b>{fmt(od.cost, 0)}</b>元</span></>}
            </div>
            <div style={{ height: 150 }}>{opsO ? <Chart option={opsO} /> : <div className="empty">无液位数据</div>}</div>
            {od.station.kind !== 'storage' && <div className="dr-tip">柱色：<span style={{ color: '#ff8a3d' }}>峰</span> / <span style={{ color: '#2fb4ff' }}>平</span> / <span style={{ color: '#2ee6a6' }}>谷</span> 电价时段</div>}
          </>}
        </>}
        {tab === 'rank' && <>
          {rank.loading && !rank.data && <div className="loading">加载中…</div>}
          {(rank.data || []).map((x, i) => <div key={x.id} className="dr-li" style={{ marginBottom: 5 }} onClick={() => list.data && setSel(list.data.list.find(s => s.id === x.id) || sel)}>
            <span className={'no' + (i < 3 ? ' top' : '')}>{i + 1}</span>
            <div className="m"><b>{x.name}</b><span>{PUMP_KIND[x.kind]} · 扬程 {x.head}m · 效率 {x.eta}% · 运行 {x.running}/{x.pumps}</span></div>
            <b className="num" style={{ color: x.over > 15 ? '#ff8a3d' : '#2ee6a6' }}>{fmt(x.intensity, 1)}<small className="muted"> kWh/千m³</small></b></div>)}
          <div className="dr-tip">单位电耗 = 2.725 × 扬程 / 效率（效率按泵组健康度折算），对比同类基准排序</div>
        </>}
      </Panel>
      <Panel title="泵组设备" ext={devs.data && <span>{devs.data.total} 台</span>} style={{ flex: 0.8 }}>
        <DataTable columns={dcols} rows={devs.data?.list} />
      </Panel>
    </div>
  </div>
}
