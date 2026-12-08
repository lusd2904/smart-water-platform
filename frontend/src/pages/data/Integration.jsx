// 数据集成：接入源（SCADA/IoT/视频/化验/外部）、协议分布、到报率趋势、厂站到报率排名、异常接入源
import React, { useState } from 'react'
import { Panel, Chart, DataTable, Pager, fmt } from '../../components/ui'
import { dataApi } from './api'
import { useData, Kpi, Kpis, Sel, RateRow, Box, SRC_STATUS, stTag, rateColor, barOpt, rateTrendOpt, grad, hgrad, big, secLabel, tsLabel } from './common'
import './data.css'

const SIZE = 10
const KINDS = ['SCADA', 'IoT', '视频', '化验', '外部']

export default function Integration() {
  const ov = useData(() => dataApi.integration())
  const [f, setF] = useState({ kind: '', status: '', keyword: '' })
  const [page, setPage] = useState(1)
  const list = useData(() => dataApi.sources({ ...f, page, size: SIZE }), [f.kind, f.status, f.keyword, page])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const d = ov.data

  const cols = [
    { k: 'name', t: '接入源', w: '30%', r: r => <span title={`${r.plantName} · ${r.name}`}>{r.name}</span> },
    { k: 'kind', t: '类型', w: '10%' },
    { k: 'protocol', t: '协议', w: '15%' },
    { k: 'points', t: '点位', w: '9%', r: r => <span className="num">{fmt(r.points, 0)}</span> },
    { k: 'rate', t: '到报率', w: '12%', r: r => { const v = r.expected ? r.received / r.expected * 100 : 0; return <span className="num" style={{ color: rateColor(v) }}>{fmt(v, 2)}%</span> } },
    { k: 'delay', t: '时延', w: '11%', r: r => <span className="num">{secLabel(r.delay)}</span> },
    { k: 'status', t: '状态', w: '13%', r: r => stTag(SRC_STATUS, r.status) },
  ]

  return <div className="dp-grid" style={{ gridTemplateColumns: '1fr 1.35fr 1fr' }}>
    <div className="dp-col">
      <Panel title="接入概况" style={{ height: 232, flex: 'none' }} className="dp-nos">
        {d ? <Kpis cols={3}>
          <Kpi k="接入源" v={fmt(d.kpi.sources, 0)} unit="个" sub={`覆盖厂站 ${d.plants.length} 座`} />
          <Kpi k="在线" v={fmt(d.kpi.online, 0)} unit="个" c="#2ee6a6" sub={`延迟 ${d.kpi.delay} · 离线 ${d.kpi.offline}`} />
          <Kpi k="接入点位" v={big(d.kpi.points)} unit="个" />
          <Kpi k="今日应到" v={big(d.kpi.expected)} unit="条" />
          <Kpi k="今日到报率" v={fmt(d.kpi.rate, 2)} unit="%" c={rateColor(d.kpi.rate)} />
          <Kpi k="平均时延" v={secLabel(d.kpi.avgDelay)} />
        </Kpis> : <div className="loading">加载中…</div>}
      </Panel>
      <Panel title="接入类型与到报率" style={{ height: 330, flex: 'none' }}>
        <Box s={ov}>{d => <Chart option={{
          ...barOpt(d.byKind.map(x => x.k), [
            { name: '接入源数', data: d.byKind.map(x => x.n), itemStyle: { color: grad('#3ff2ff', 'rgba(47,180,255,.2)') } },
          ], { yName: '个' }),
          yAxis: [{ type: 'value', name: '个', nameTextStyle: { color: '#7fb0dd' } },
            { type: 'value', max: 100, min: v => Math.max(0, Math.floor(v.min - 3)), axisLabel: { formatter: '{value}%' }, splitLine: { show: false } }],
          legend: { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8 },
          grid: { left: 40, right: 44, top: 32, bottom: 26 },
          series: [
            { name: '接入源数', type: 'bar', barMaxWidth: 18, data: d.byKind.map(x => x.n), itemStyle: { color: grad('#3ff2ff', 'rgba(47,180,255,.2)') } },
            { name: '今日到报率', type: 'line', yAxisIndex: 1, data: d.byKind.map(x => x.rate), symbolSize: 6, lineStyle: { color: '#2ee6a6' }, itemStyle: { color: '#2ee6a6' } },
          ],
        }} />}</Box>
      </Panel>
      <Panel title="接入协议分布" style={{ flex: 1 }}>
        <Box s={ov}>{d => <Chart option={barOpt(d.byProtocol.map(x => x.k), [
          { name: '接入源', data: d.byProtocol.map(x => x.n), itemStyle: { color: hgrad('rgba(47,180,255,.25)', '#2fb4ff') }, label: { show: true, position: 'right', color: '#cfe8ff', fontSize: 11 } },
        ], { horizontal: true, grid: { left: 92, right: 30, top: 6, bottom: 16 } })} />}</Box>
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="近 14 天到报情况" style={{ height: 300, flex: 'none' }}>
        <Box s={ov}>{d => d.trend.length ? <Chart option={rateTrendOpt(d.trend.map(x => x.k), d.trend.map(x => x.received), d.trend.map(x => x.rate),
          { barName: '实到条数', rateName: '到报率' })} /> : <div className="empty">暂无到报记录</div>}</Box>
      </Panel>
      <Panel title="接入源清单" style={{ flex: 1 }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
        <div className="dp-bar-tools">
          <span className="lb">类型</span><Sel value={f.kind} onChange={v => set('kind', v)} options={KINDS} />
          <span className="lb">状态</span><Sel value={f.status} onChange={v => set('status', v)} options={Object.entries(SRC_STATUS).map(([k, [t]]) => [k, t])} />
          <input className="dp-inp" placeholder="搜索接入源" value={f.keyword} onChange={e => set('keyword', e.target.value)} />
          <span className="sp" />
        </div>
        <div className="dp-tb"><DataTable columns={cols} rows={list.data?.list || (list.error ? [] : null)} /></div>
        <Pager page={page} size={SIZE} total={list.data?.total || 0} onChange={setPage} />
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="厂站到报率（低 → 高）" style={{ flex: 1 }}>
        <Box s={ov}>{d => d.plants.length ? d.plants.map(p => <RateRow key={p.k} name={p.k} rate={p.rate} extra={`${p.n}源`} />) : <div className="empty">暂无厂站</div>}</Box>
      </Panel>
      <Panel title="异常接入源" ext={d && <span>{d.kpi.delay + d.kpi.offline} 个</span>} style={{ height: 360, flex: 'none' }}>
        <Box s={ov}>{d => d.abnormal.length ? <div className="dp-list">{d.abnormal.map(s => <div key={s.id} className="dp-li">
          <div className="m"><b title={s.name}>{s.name}</b><span>{s.kind} · {s.protocol} · 最后到报 {tsLabel(s.lastAt)}</span></div>
          <div className="r">{stTag(SRC_STATUS, s.status)}<small>时延 {secLabel(s.delay)}</small></div>
        </div>)}</div> : <div className="empty">全部接入源在线</div>}</Box>
      </Panel>
    </div>
  </div>
}
