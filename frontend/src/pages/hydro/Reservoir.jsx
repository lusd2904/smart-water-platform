// 水库闸泵：水库水位/库容与汛限对比、闸站泵站运行一张图、合计入/出库流量推演、单库水位-流量过程、闸站泵站开机与抽排
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, DataTable, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { hydApi } from './api'
import {
  useSupMap, SupMap, supIcon, supTip, useSupLayer, useSupFit, SupKpi, SupRole, usePerm, SUP_LEGEND, supGrad,
  supTimeAxis, supValAxis, supLine, supPie,
} from '../supply/common'
import { HYD_STATE_C, hydStateTag, hydStateCls, hydMarks, hydNowMark, hydNow, hydLoading } from './common'

export default function Reservoir() {
  const ov = useApi(() => hydApi.reservoir(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const res = d?.reservoirs || []
  const gates = d?.gates || []
  const [sel, setSel] = useState(null)
  const [on, setOn] = useState({ res: true, gate: true })
  const cur = res.find(r => r.id === sel) || res[0]
  const ser = useApi(() => cur ? hydApi.resSeries(cur.id) : Promise.resolve(null), [cur?.id])

  const [ref, map] = useSupMap({ zoom: 10 })
  useSupLayer(map, g => {
    if (on.res) res.forEach(r => {
      const m = L.marker([r.lat, r.lng], { icon: supIcon('hyd-res ' + hydStateCls(r.state) + (r.id === cur?.id ? ' sel' : ''), 15), zIndexOffset: 300 })
      supTip(m, `<b>${r.name}</b>（${r.scale}）· ${r.state}<br/>水位 ${fmt(r.level, 2)} m · 汛限 ${fmt(r.floodLimit, 2)} m<br/>蓄水 ${fmt(r.storage, 0)} / ${fmt(r.capacity, 0)} 万m³<br/>入库 ${fmt(r.inflow, 1)} · 出库 ${fmt(r.outflow, 1)} m³/s`)
      m.on('click', () => setSel(r.id)).addTo(g)
    })
    if (on.gate) gates.forEach(x => {
      supTip(L.marker([x.lat, x.lng], { icon: supIcon('hyd-gate ' + hydStateCls(x.state), 11) }),
        `<b>${x.name}</b> · ${x.state}<br/>${x.river} · 开${x.kind === '节制闸' ? '孔' : '机'} ${x.on}/${x.units}<br/>内河 ${fmt(x.inner, 2)} m（控制 ${fmt(x.target, 2)}）· 外河 ${fmt(x.outer, 2)} m<br/>流量 ${fmt(x.flow, 1)} m³/s`).addTo(g)
    })
  }, [d, on, cur?.id])
  useSupFit(map, [...res, ...gates].map(p => [p.lat, p.lng]), d && 'ok')

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const r = s.reservoir
    return {
      grid: { left: 48, right: 52, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
      xAxis: supTimeAxis('{dd}日{HH}时'),
      yAxis: [supValAxis('水位 m', { min: v => Math.floor(Math.min(v.min, r.floodLimit) - 0.3), max: v => Math.ceil(Math.max(v.max, r.design) + 0.2) }),
        supValAxis('m³/s', { position: 'right', splitLine: { show: false }, scale: false })],
      series: [
        supLine('库水位', s.series.map(x => [x.ts, x.level]), '#3ff2ff', {
          areaStyle: { color: supGrad('63,242,255', 0.2), origin: 'start' },
          markLine: hydMarks([['yAxis', r.floodLimit, '汛限 ' + fmt(r.floodLimit, 2), '#ffc53d'], ['yAxis', r.design, '设计 ' + fmt(r.design, 2), '#ff4d4f'], hydNowMark(hydNow(s.series))]),
        }),
        supLine('入库流量', s.series.map(x => [x.ts, x.inflow]), '#2ee6a6', { yAxisIndex: 1, lineStyle: { color: '#2ee6a6', width: 1.5 } }),
        supLine('出库流量', s.series.map(x => [x.ts, x.outflow]), '#ff8a3d', { yAxisIndex: 1, lineStyle: { color: '#ff8a3d', width: 1.5, type: 'dashed' } }),
      ],
    }
  }, [ser.data])

  const trendO = useMemo(() => d && {
    grid: { left: 48, right: 56, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('m³/s', { scale: false }), supValAxis('蓄水 亿m³', { position: 'right', splitLine: { show: false } })],
    series: [
      supLine('合计入库', d.trend.map(x => [x.ts, x.inflow]), '#2ee6a6', { areaStyle: { color: supGrad('46,230,166', 0.22) }, markLine: hydMarks([hydNowMark(hydNow(d.trend))]) }),
      supLine('合计出库', d.trend.map(x => [x.ts, x.outflow]), '#ff8a3d'),
      supLine('总蓄水', d.trend.map(x => [x.ts, x.storage]), '#b37feb', { yAxisIndex: 1, lineStyle: { color: '#b37feb', width: 1.5, type: 'dashed' } }),
    ],
  }, [d])

  const scaleO = useMemo(() => d && supPie(d.scales.filter(x => x.n).map(x => ({ name: x.k, value: x.n })),
    { center: ['30%', '52%'], radius: ['44%', '70%'], colors: ['#3ff2ff', '#2fb4ff', '#5b8ff9'] }), [d])

  const gateCols = [
    { k: 'name', t: '闸站 / 泵站', r: r => <span className="sup-ell" style={{ maxWidth: 118 }} title={`${r.code} · ${r.unit}`}>{r.name}</span> },
    { k: 'river', t: '河道', w: 64, r: r => <span className="sup-ell" style={{ maxWidth: 60 }}>{r.river}</span> },
    { k: 'on', t: '开机/孔', w: 54, r: r => <span className="num">{r.on}/{r.units}</span> },
    { k: 'flow', t: '流量', w: 52, r: r => <span className="num" style={{ color: r.flow > 0 ? '#3ff2ff' : undefined }}>{fmt(r.flow, 1)}</span> },
    { k: 'inner', t: '内河/控制', w: 84, r: r => <span className="num" style={{ color: r.inner > r.target ? '#ff8a3d' : undefined }}>{fmt(r.inner, 2)}/{fmt(r.target, 2)}</span> },
    { k: 'state', t: '状态', w: 50, r: r => hydStateTag(r.state) },
  ]

  return <div className="sup-grid" style={{ gridTemplateColumns: '410px 1fr 560px' }}>
    <div className="sup-col">
      <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
        <SupKpi k="水库" v={k.reservoirs} unit="座" sub={`超汛限 ${k.overLimit ?? '--'} 座`} />
        <SupKpi k="当前蓄水" v={fmt(k.storage, 0)} unit="万m³" sub={`总库容 ${fmt(k.capacity, 0)} 万m³`} />
        <SupKpi k="蓄水率" v={fmt(k.rate, 1)} unit="%" c={k.rate > 100 ? '#ff8a3d' : '#3ff2ff'} />
        <SupKpi k="合计入库" v={fmt(k.inflow, 1)} unit="m³/s" c="#2ee6a6" />
        <SupKpi k="合计出库" v={fmt(k.outflow, 1)} unit="m³/s" c="#ff8a3d" />
        <SupKpi k="当前角色" v={perm.levelName || '--'} sub={perm.org} />
      </div>
      <Panel title="水库水位与汛限" ext={<span className="sup-ext">水位 m · 距汛限</span>} style={{ flex: 1 }}>
        {!d && hydLoading(ov)}
        {res.map(r => <div key={r.id} className={'sup-li' + (cur?.id === r.id ? ' on' : '')} style={{ gridTemplateColumns: '1fr 58px 54px 56px' }} onClick={() => setSel(r.id)}>
          <div className="m"><b title={r.code}>{r.name}</b><span>{r.scale} · {r.unit} · 蓄水率 {fmt(r.rate, 1)}%</span></div>
          <span className="v" style={{ color: HYD_STATE_C[r.state], fontSize: 14 }}>{fmt(r.level, 2)}</span>
          <span className="v" style={{ color: r.gap > 0 ? '#ff8a3d' : '#7fa9d0' }}>{r.gap > 0 ? '+' : ''}{fmt(r.gap, 2)}</span>
          <span style={{ textAlign: 'right' }}>{hydStateTag(r.state)}</span>
        </div>)}
      </Panel>
      <Panel title="水库规模构成" style={{ flex: 'none', height: 150 }} bodyStyle={{ padding: 4 }}>{scaleO ? <Chart option={scaleO} /> : hydLoading(ov)}</Panel>
    </div>

    <div className="sup-col">
      <Panel title="水库闸泵一张图" style={{ flex: 1.4 }} bodyStyle={{ padding: 0 }} ext={<SupRole perm={perm} />}>
        <SupMap mref={ref}>
          <div className="sup-ovl tl"><div className="row">
            <label><input type="checkbox" checked={on.res} onChange={e => setOn(x => ({ ...x, res: e.target.checked }))} /><span className="sup-lg"><i className="sq" style={{ background: '#3ff2ff' }} />水库</span></label>
            <label><input type="checkbox" checked={on.gate} onChange={e => setOn(x => ({ ...x, gate: e.target.checked }))} /><span className="sup-lg"><i className="sq" style={{ background: '#2fb4ff' }} />闸站泵站</span></label>
          </div></div>
          <div className="sup-ovl bl"><div className="row">
            <span className="sup-lg"><i style={{ background: '#2ee6a6' }} />正常/运行</span>
            <span className="sup-lg"><i style={{ background: '#ffc53d' }} />临近汛限/检修/超汛限</span>
            <span className="sup-lg"><i style={{ background: '#ff4d4f' }} />超设计/故障</span>
            <span className="sup-lg"><i style={{ background: '#7a9ab8' }} />备用</span></div></div>
          <div className="sup-ovl tr"><div className="row">闸站泵站 <b className="num" style={{ color: '#3ff2ff' }}>{k.running ?? '--'}</b>/{k.gates ?? '--'} 运行 · 机组 {k.unitsOn ?? '--'}/{k.units ?? '--'} · 抽排 <b className="num" style={{ color: '#3ff2ff' }}>{fmt(k.pump, 1)}</b> m³/s{k.fault ? <Tag c="red">故障 {k.fault}</Tag> : null}</div></div>
        </SupMap>
      </Panel>
      <Panel title="合计入库 / 出库流量（过去 48h + 推演 24h）" style={{ flex: 0.8 }} bodyStyle={{ padding: '6px 8px' }}>
        {trendO ? <Chart option={trendO} /> : hydLoading(ov)}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title={cur ? `${cur.name} · 水位与出入库过程` : '水位与出入库过程'} style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }}
        ext={ser.data && <span className="sup-ext">雨量站 {ser.data.station || '--'} · 正常蓄水位 {fmt(ser.data.reservoir.normal, 2)} m</span>}>
        {serO ? <Chart option={serO} /> : hydLoading(ser)}
      </Panel>
      <Panel title="闸站泵站运行" ext={<span className="sup-ext">内河超控制水位自动开机/开闸 · m³/s · m</span>} style={{ flex: 1.15 }}>
        <div className="sup-tb"><DataTable columns={gateCols} rows={d ? gates : null} /></div>
      </Panel>
    </div>
  </div>
}
