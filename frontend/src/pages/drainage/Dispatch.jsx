// 一体化调度：厂—站—网拓扑、各厂进水负荷率（实测 + 6h 预测）、AI 调度建议 → 调度指令（草稿 → 下发 → 执行 → 完成）
import React, { useMemo, useState } from 'react'
import { Panel, Chart, DataTable, Pager, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { dapi } from './api'
import { AiCard, Kpi, Seg, useToast, tsLabel, PUMP_KIND } from './common'
import './drainage.css'

const ST = { draft: ['gray', '草稿·待确认'], issued: ['blue', '已下发'], executing: ['yellow', '执行中'], done: ['green', '已完成'], rejected: ['red', '已驳回'] }
const NEXT = { draft: [['issued', '确认下发'], ['rejected', '驳回']], issued: [['executing', '开始执行']], executing: [['done', '执行完成']] }
const NODE_C = { plant: '#3ff2ff', sewage: '#2ee6a6', integrated: '#2fb4ff', storage: '#b37feb', group: '#5a7fa8' }
const loadColor = v => v > 100 ? '#ff4d4f' : v > 90 ? '#ff8a3d' : v > 75 ? '#ffc53d' : '#2ee6a6'

export default function Dispatch() {
  const ov = useApi(() => dapi.dispatchOverview(), [])
  const [page, setPage] = useState(1)
  const [st, setSt] = useState('')
  const [ver, setVer] = useState(0)
  const orders = useApi(() => dapi.dispatchOrders({ page, size: 8, status: st }), [page, st, ver])
  const [done, setDone] = useState({})
  const [plantSel, setPlantSel] = useState(null)
  const [toast, say] = useToast()
  const d = ov.data

  const graphO = useMemo(() => {
    if (!d) return null
    const maxV = Math.max(1, ...d.links.map(l => l.value))
    // 固定布局：厂站均布在椭圆上，泵站/调蓄池环绕所属厂站（避免力导向随机飘出画布）
    const plants = d.nodes.filter(n => n.type === 'plant')
    const pos = {}, np = plants.length
    plants.forEach((p, i) => {
      const a = np === 1 ? 0 : -Math.PI / 2 + i * 2 * Math.PI / np
      pos[p.id] = np === 1 ? [500, 300] : [500 + 360 * Math.cos(a), 300 + 200 * Math.sin(a)]
    })
    const kids = {}
    d.nodes.filter(n => n.type !== 'plant').forEach(n => { (kids[n.plant] = kids[n.plant] || []).push(n) })
    Object.entries(kids).forEach(([pid, arr]) => {
      const c = pos['p' + pid] || [500, 300], R = np === 1 ? 210 : np <= 3 ? 130 : 88
      arr.forEach((n, j) => { const a = j * 2 * Math.PI / arr.length + 0.3; pos[n.id] = [c[0] + R * Math.cos(a), c[1] + R * 0.8 * Math.sin(a)] })
    })
    return {
      tooltip: { trigger: 'item', formatter: p => p.dataType === 'edge' ? `${p.data.sname} → ${p.data.tname}<br/>估算流量 ${fmt(p.data.value, 0)} m³/h`
        : p.data.type === 'plant' ? `<b>${p.data.name}</b><br/>进水 ${fmt(p.data.value, 0)} m³/h · 负荷率 ${fmt(p.data.load, 1)}%`
          : `<b>${p.data.name}</b><br/>${PUMP_KIND[p.data.type] || '泵站汇总'}${p.data.level != null ? ` · 前池 ${p.data.level}m` : ''}<br/>规模 ${fmt(p.data.value, 0)} m³/h` },
      legend: { data: ['污水厂', '污水提升泵站', '调蓄池', '一体化泵站', '其余泵站'], textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 10, itemHeight: 10 },
      series: [{
        type: 'graph', layout: 'none', roam: true, top: 40, bottom: 20, left: 30, right: 30,
        categories: [{ name: '污水厂' }, { name: '污水提升泵站' }, { name: '调蓄池' }, { name: '一体化泵站' }, { name: '其余泵站' }].map((c, i) => ({ ...c, itemStyle: { color: ['#3ff2ff', '#2ee6a6', '#b37feb', '#2fb4ff', '#5a7fa8'][i] } })),
        label: { show: true, color: '#cfe8ff', fontSize: 11, formatter: p => p.data.type === 'plant' ? `${p.data.name}\n${fmt(p.data.load, 0)}%` : '' },
        lineStyle: { color: 'source', curveness: 0.15, opacity: 0.75 },
        emphasis: { focus: 'adjacency', label: { show: true, formatter: '{b}' } },
        data: d.nodes.map(n => ({ ...n, x: pos[n.id]?.[0], y: pos[n.id]?.[1], category: { plant: 0, sewage: 1, storage: 2, integrated: 3, group: 4 }[n.type] ?? 4,
          symbolSize: n.type === 'plant' ? 46 : n.type === 'group' ? 16 : 9 + Math.min(10, n.value / 600),
          itemStyle: n.type === 'plant' ? { color: loadColor(n.load), shadowBlur: 18, shadowColor: loadColor(n.load), borderColor: '#fff', borderWidth: 1 }
            : n.status === 'fault' ? { color: '#ff4d4f' } : n.status && n.status !== 'running' ? { color: '#5a7fa8' } : undefined,
          label: n.type === 'plant' ? { show: true, position: 'inside', fontSize: 11, color: '#021028', fontWeight: 700 } : undefined })),
        links: d.links.map(l => ({ ...l, sname: d.nodes.find(n => n.id === l.source)?.name, tname: d.nodes.find(n => n.id === l.target)?.name,
          lineStyle: { width: 0.6 + 6 * l.value / maxV } })),
      }],
    }
  }, [d])

  const plants = d?.plants || []
  const cur = plants.find(p => p.id === plantSel) || plants[0]
  const loadO = useMemo(() => cur && {
    grid: { left: 40, right: 16, top: 30, bottom: 24 }, tooltip: { trigger: 'axis', valueFormatter: v => fmt(v, 1) + '%' },
    legend: { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8 },
    xAxis: { type: 'time', axisLabel: { color: '#7fb0dd', fontSize: 10, formatter: '{HH}:00' } },
    yAxis: { type: 'value', name: '%', min: v => Math.floor(Math.min(50, v.min) / 10) * 10, nameTextStyle: { color: '#7fb0dd' } },
    series: [
      { name: '实测负荷率', type: 'line', showSymbol: false, smooth: true, data: cur.series.map(x => [x.ts, x.v]), lineStyle: { color: '#3ff2ff' }, areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(63,242,255,.3)' }, { offset: 1, color: 'rgba(63,242,255,0)' }] } },
        markLine: { silent: true, symbol: 'none', lineStyle: { color: '#ff4d4f', type: 'dashed' }, label: { color: '#ff4d4f', formatter: '设计 100%', position: 'insideEndTop' }, data: [{ yAxis: 100 }] } },
      { name: '预测（6h）', type: 'line', showSymbol: true, symbolSize: 4, smooth: true, data: [cur.series.length ? [cur.series[cur.series.length - 1].ts, cur.series[cur.series.length - 1].v] : null, ...cur.forecast.map(x => [x.ts, x.v])].filter(Boolean), lineStyle: { color: '#ff8a3d', type: 'dashed' }, itemStyle: { color: '#ff8a3d' } },
    ],
  }, [cur])

  const issue = (s, i) => {
    if (!s.targets?.length) return
    dapi.dispatchCreate({ reason: s.conclusion, fromAi: true, targets: s.targets.map(t => ({ type: t.type, id: t.id, command: t.command })) })
      .then(r => { say(`已生成 ${r.length} 条调度指令草稿，请在下方“调度指令”中确认下发`); setDone(x => ({ ...x, [i]: true })); setVer(v => v + 1); setSt(''); setPage(1) })
      .catch(e => say('生成失败：' + e.message, true))
  }
  const move = (o, s) => dapi.dispatchUpdate(o.id, s).then(() => setVer(v => v + 1)).catch(e => say(e.message, true))

  const sugg = d?.suggestions || []
  const over = plants.filter(p => p.peak > 100).length
  const cols = [
    { k: 'code', t: '指令号', w: 128, r: r => <span className="num">{r.code}</span> },
    { k: 'targetName', t: '调度对象', r: r => <span title={r.plantName}>{r.targetName}</span> },
    { k: 'command', t: '指令', r: r => <span style={{ display: 'inline-block', maxWidth: 190, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', verticalAlign: 'middle' }} title={r.reason}>{r.command}</span> },
    { k: 'issuer', t: '下达人', r: r => <>{r.issuer}{r.fromAi && <Tag c="blue">AI</Tag>}</> },
    { k: 'status', t: '状态', r: r => <Tag c={ST[r.status]?.[0]}>{ST[r.status]?.[1] || r.status}</Tag> },
    { k: 'op', t: '操作', w: 132, r: r => <span className="flex" style={{ gap: 4 }}>{(NEXT[r.status] || []).map(([s, n]) => <button key={s} className={'btn sm' + (s === 'rejected' ? ' ghost' : '')} onClick={e => { e.stopPropagation(); move(r, s) }}>{n}</button>)}</span> },
  ]

  return <div className="dr-grid" style={{ gridTemplateColumns: '1fr 700px' }}>
    {toast}
    <div className="dr-col">
      <div className="dr-kpis" style={{ gridTemplateColumns: 'repeat(5,1fr)', flex: 'none' }}>
        <Kpi k="调度厂站" v={plants.length || '--'} unit="座" sub={`中途泵站/调蓄池 ${plants.reduce((a, b) => a + b.stations, 0)} 座`} />
        <Kpi k="运行中泵站" v={fmt(plants.reduce((a, b) => a + b.running, 0), 0)} unit="座" c="#2ee6a6" />
        <Kpi k="总进水" v={fmt(plants.reduce((a, b) => a + b.inflow, 0) * 24 / 10000, 1)} unit="万m³/d" sub="按当前小时折算" />
        <Kpi k="预计超负荷厂站" v={over} unit="座" c={over ? '#ff4d4f' : '#2ee6a6'} sub="未来 6h 峰值 >100%" />
        <Kpi k="近 6h 面雨量" v={fmt(d?.recentRain, 1)} unit="mm" c="#3ff2ff" />
      </div>
      <Panel title="厂—站—网调度拓扑" ext={<span>节点颜色：厂=负荷率，站=类型/状态 · 连线粗细=估算流量 · 可拖拽缩放</span>} style={{ flex: 1 }} bodyStyle={{ padding: 4 }}>
        {ov.loading && !d && <div className="loading">加载中…</div>}
        {ov.error && <div className="empty">{ov.error}</div>}
        {graphO && <Chart option={graphO} onClick={p => p.data?.type === 'plant' && setPlantSel(+p.data.id.slice(1))} />}
      </Panel>
      <div className="dr-grid" style={{ gridTemplateColumns: '1fr 1fr', height: 300, flex: 'none' }}>
        <Panel title="各厂进水负荷率" ext={<span>条=当前 · 橙线=6h 预测峰值</span>}>
          {plants.map(p => <div key={p.id} className="dr-load" style={{ cursor: 'pointer', opacity: cur?.id === p.id ? 1 : 0.8 }} onClick={() => setPlantSel(p.id)}>
            <span style={{ color: cur?.id === p.id ? '#3ff2ff' : '#9cc9f0' }}>{p.short}</span>
            <div className="bar"><i style={{ width: Math.min(100, p.load / 1.2) + '%', background: `linear-gradient(90deg,#2fb4ff,${loadColor(p.load)})` }} /><s style={{ left: Math.min(99.5, p.peak / 1.2) + '%' }} /><u /></div>
            <span className="v"><b style={{ color: loadColor(p.load) }}>{fmt(p.load, 0)}%</b> → <b style={{ color: loadColor(p.peak) }}>{fmt(p.peak, 0)}%</b></span></div>)}
        </Panel>
        <Panel title={cur ? `${cur.name} 负荷率趋势` : '负荷率趋势'} ext={cur && <span>设计 {cur.capacity} 万m³/d</span>}>
          {loadO ? <Chart option={loadO} /> : <div className="loading">加载中…</div>}
        </Panel>
      </div>
    </div>
    <div className="dr-col">
      <Panel title="AI 调度建议" ext={<span>{sugg.length} 条 · 生成指令为草稿，需人工确认下发</span>} style={{ flex: 1.05 }}>
        {ov.loading && !d && <div className="loading">研判中…</div>}
        {d && !sugg.length && <div className="empty">各厂负荷均衡，暂无调度建议</div>}
        {sugg.map((s, i) => <div key={i} className="dr-sg"><AiCard ai={s} level={s.level === 'orange' ? 'orange' : s.level === 'yellow' ? 'yellow' : 'blue'} compact>
          {s.targets?.length > 0 && <div className="ops">
            <button className="btn sm" disabled={done[i]} onClick={() => issue(s, i)}>{done[i] ? '已生成草稿' : `生成调度指令（${s.targets.length}）`}</button>
            <span className="hint">需人工确认</span></div>}
        </AiCard></div>)}
      </Panel>
      <Panel title="调度指令" ext={<Seg value={st} onChange={v => { setSt(v); setPage(1) }} options={[['', '全部'], ['draft', '待确认'], ['issued', '已下发'], ['executing', '执行中'], ['done', '已完成']]} />} style={{ flex: 1 }}>
        {orders.error && <div className="empty">{orders.error}</div>}
        <div className="dr-wo"><DataTable columns={cols} rows={orders.data?.list} /></div>
        {orders.data && <Pager page={page} size={8} total={orders.data.total} onChange={setPage} />}
      </Panel>
    </div>
  </div>
}
