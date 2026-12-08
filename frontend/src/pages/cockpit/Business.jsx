import React, { useMemo, useState } from 'react'
import { api, useApi } from '../../api'
import { useApp } from '../../ctx'
import { Panel, Chart, Stat, fmt, DataTable } from '../../components/ui'
import { PRICE_TEXT, RANGES, TARIFF, COST_ITEMS, fullCost, budgetOf, byPlantMap, todayStr } from './common'
import { ck } from './api'
import { Seg, Load } from './widgets'
import './cockpit.css'

// 经营管理（详细设计 2.4）
// 吨水全成本 = (电费 + 药剂 + 污泥处置 + 人工 + 维修) / 处理水量
//   电/药/泥：/metrics/query 运行量 × common.js 单价；人工、维修：/cockpit/cost 汇总 maint_records.cost（按厂、按月）
// 水费收入 = 处理量 × TARIFF（common.js）；预算执行率 = 实际 / 预算（BUDGET 单价 × 设计规模 × 区间天数）
const METRICS = ['inflow', 'power', 'pac', 'carbon', 'sludge']
const w = v => v / 1e4 // 元 → 万元
const rateC = r => r == null ? undefined : r > 105 ? '#ff4d4f' : r > 100 ? '#ffc53d' : '#2ee6a6'

export default function Business() {
  const { ver } = useApp()
  const [preset, setPreset] = useState('this_month')
  const totSt = useApi(() => api.metricQuery({ metrics: METRICS, timeRange: { preset } }), [ver, preset])
  const bpSt = useApi(() => api.metricQuery({ metrics: METRICS, groupBy: 'plant', timeRange: { preset } }), [ver, preset])
  const costSt = useApi(() => ck.cost(preset), [ver, preset])
  const trendSt = useApi(() => api.metricQuery({ metrics: METRICS, groupBy: 'time', granularity: 'day', timeRange: { preset: 'last_30d' } }), [ver])
  const plants = useApi(() => api.plants(), [ver]).data
  const mc = costSt.data, tot = totSt.data, bp = bpSt.data, trend = trendSt.data
  const ready = tot && bp && mc && plants

  // 分厂经营
  const rows = useMemo(() => {
    if (!ready) return null
    const m = byPlantMap(bp.rows), mt = byPlantMap(mc.byPlant)
    return plants.map(p => {
      const c = fullCost(m[p.id], mt[p.id]), b = budgetOf(p.capacity, mc.days), bt = Object.values(b).reduce((s, v) => s + v, 0)
      return { id: p.id, name: p.shortName, capacity: p.capacity, ...c, budget: b, budgetTotal: bt, exec: bt ? c.total / bt * 100 : null }
    }).filter(r => r.inflow > 0).sort((a, b) => a.ton - b.ton)
  }, [ready, bp, mc, plants])

  // 集团汇总
  const g = useMemo(() => {
    if (!ready) return null
    const mt = mc.byPlant.reduce((s, x) => ({ upkeep: s.upkeep + x.upkeep, repair: s.repair + x.repair }), { upkeep: 0, repair: 0 })
    const c = fullCost(tot.rows?.[0], mt), cap = plants.reduce((s, p) => s + p.capacity, 0), b = budgetOf(cap, mc.days)
    const bt = Object.values(b).reduce((s, v) => s + v, 0)
    return { ...c, budget: b, budgetTotal: bt, exec: bt ? c.total / bt * 100 : null }
  }, [ready, tot, mc, plants])

  const trendOpt = useMemo(() => {
    if (!trend) return null
    const rs = (trend.rows || []).filter(r => r.dim !== todayStr()), cs = rs.map(r => fullCost(r))
    return {
      grid: { left: 56, right: 56, top: 40, bottom: 26 }, legend: { top: 0, left: 'center', textStyle: { color: '#9cc9f0' } },
      xAxis: { type: 'category', data: rs.map(r => r.dim.slice(5)) },
      yAxis: [{ type: 'value', name: '万元', nameTextStyle: { color: '#7fb0dd' } }, { type: 'value', name: '元/m³', nameTextStyle: { color: '#7fb0dd' }, splitLine: { show: false } }],
      series: [
        ...COST_ITEMS.slice(0, 3).map(it => ({ name: it.n, type: 'bar', stack: 'c', barWidth: '55%', itemStyle: { color: it.c }, data: cs.map(x => +w(x[it.k]).toFixed(2)) })),
        { name: '水费收入(估算)', type: 'line', smooth: true, symbol: 'none', lineStyle: { color: '#3ff2ff', width: 2 }, itemStyle: { color: '#3ff2ff' }, data: cs.map(x => +w(x.revenue).toFixed(2)) },
        { name: '吨水直接成本', type: 'line', yAxisIndex: 1, smooth: true, symbol: 'none', lineStyle: { color: '#ffc53d', width: 2, type: 'dashed' }, itemStyle: { color: '#ffc53d' }, data: cs.map(x => +(x.ton || 0).toFixed(3)) },
      ],
    }
  }, [trend])

  const monthOpt = useMemo(() => mc && {
    grid: { left: 50, right: 16, top: 34, bottom: 24 }, legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 12 } },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: v => v + ' 万元' },
    xAxis: { type: 'category', data: mc.monthly.map(m => m.month.slice(2)) }, yAxis: { type: 'value', name: '万元', nameTextStyle: { color: '#7fb0dd' } },
    series: [
      { name: '日常维修', type: 'bar', stack: 'm', barWidth: 16, itemStyle: { color: '#ff8a3d' }, data: mc.monthly.map(m => +w(m.repair - m.overhaul).toFixed(1)) },
      { name: '大修', type: 'bar', stack: 'm', itemStyle: { color: '#ff4d4f' }, data: mc.monthly.map(m => +w(m.overhaul).toFixed(1)) },
      { name: '人工(运维保养)', type: 'bar', stack: 'm', itemStyle: { color: '#ffc53d' }, data: mc.monthly.map(m => +w(m.upkeep).toFixed(1)) },
    ],
  }, [mc])

  const pieOpt = useMemo(() => g && {
    tooltip: { trigger: 'item', formatter: '{b}: {c} 万元 ({d}%)' },
    legend: { orient: 'vertical', right: 4, top: 'middle', textStyle: { color: '#9cc9f0', fontSize: 12 }, itemWidth: 10, itemHeight: 8, itemGap: 12,
      formatter: n => { const it = COST_ITEMS.find(i => i.n === n); return `${n}  ${fmt(w(g[it.k]), 1)}万  ${fmt(g[it.k] / g.total * 100, 1)}%` } },
    series: [{ type: 'pie', radius: ['48%', '72%'], center: ['28%', '50%'], label: { show: false },
      itemStyle: { borderColor: '#021028', borderWidth: 2 },
      data: COST_ITEMS.map(it => ({ name: it.n, value: +w(g[it.k]).toFixed(1), itemStyle: { color: it.c } })) }],
  }, [g])

  const budgetOpt = useMemo(() => g && {
    grid: { left: 96, right: 60, top: 26, bottom: 10 }, legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: v => v + ' 万元' },
    xAxis: { type: 'value', show: false }, yAxis: { type: 'category', inverse: true, data: COST_ITEMS.map(i => i.n), axisTick: { show: false }, axisLabel: { color: '#cfe8ff', fontSize: 12 } },
    series: [
      { name: '预算', type: 'bar', barWidth: 12, barGap: '-100%', itemStyle: { color: 'rgba(47,180,255,.2)', borderColor: 'rgba(47,180,255,.6)' }, data: COST_ITEMS.map(i => +w(g.budget[i.k]).toFixed(1)) },
      { name: '实际', type: 'bar', barWidth: 12, data: COST_ITEMS.map(i => { const r = g[i.k] / g.budget[i.k] * 100; return { value: +w(g[i.k]).toFixed(1), itemStyle: { color: rateC(r) } } }),
        label: { show: true, position: 'right', color: '#fff', fontSize: 11, formatter: p => fmt(g[COST_ITEMS[p.dataIndex].k] / g.budget[COST_ITEMS[p.dataIndex].k] * 100, 1) + '%' } },
    ],
  }, [g])

  const cols = [
    { k: 'name', t: '厂站' },
    { k: 'inflow', t: '水量(万m³)', r: r => <span className="num">{fmt(r.inflow / 1e4, 1)}</span> },
    { k: 'revenue', t: '收入(万元)', r: r => <span className="num">{fmt(w(r.revenue), 1)}</span> },
    { k: 'direct', t: '电药泥(万元)', r: r => <span className="num">{fmt(w(r.power + r.drug + r.sludge), 1)}</span> },
    { k: 'mt', t: '人工维修(万元)', r: r => <span className="num">{fmt(w(r.labor + r.repair), 1)}</span> },
    { k: 'total', t: '总成本(万元)', r: r => <span className="num">{fmt(w(r.total), 1)}</span> },
    { k: 'ton', t: '吨水成本', r: r => <span className="num" style={{ color: '#3ff2ff' }}>{fmt(r.ton, 3)}</span> },
    { k: 'margin', t: '毛利率', r: r => <span className="num" style={{ color: r.margin < 0 ? '#ff4d4f' : '#2ee6a6' }}>{fmt(r.margin, 1)}%</span> },
    { k: 'exec', t: '预算执行', r: r => <div className="ck-cell"><div className="ck-bar"><i style={{ width: Math.min(100, r.exec) + '%', background: rateC(r.exec) }} /></div><span className="num" style={{ color: rateC(r.exec), width: 46, textAlign: 'right' }}>{fmt(r.exec, 1)}%</span></div> },
  ]
  const rn = RANGES.find(r => r.v === preset)?.n
  const err = totSt.error || bpSt.error || costSt.error

  return <div className="grid" style={{ gridTemplateRows: '100px 1fr 1fr' }}>
    <div className="stats" style={{ gridTemplateColumns: 'repeat(8,1fr)' }}>
      <Stat k="处理水量" v={fmt(g?.inflow / 1e4, 1)} unit="万m³" d={rn} />
      <Stat k="水费收入（估算）" v={fmt(w(g?.revenue), 1)} unit="万元" d={`结算单价 ${TARIFF} 元/m³`} />
      <Stat k="总成本" v={fmt(w(g?.total), 1)} unit="万元" color="#ffc53d" d={g ? `人工维修 ${fmt(w(g.labor + g.repair), 1)} 万元` : ''} />
      <Stat k="吨水全成本" v={fmt(g?.ton, 3)} unit="元/m³" color="#3ff2ff" d={g ? `直接 ${fmt((g.power + g.drug + g.sludge) / g.inflow, 3)} · 人工维修 ${fmt((g.labor + g.repair) / g.inflow, 3)}` : ''} />
      <Stat k="毛利" v={fmt(w(g?.profit), 1)} unit="万元" color={g?.profit < 0 ? '#ff4d4f' : '#2ee6a6'} d="收入 − 总成本" />
      <Stat k="毛利率" v={fmt(g?.margin, 1)} unit="%" color={g?.margin < 0 ? '#ff4d4f' : '#2ee6a6'} />
      <Stat k="预算执行率" v={fmt(g?.exec, 1)} unit="%" color={rateC(g?.exec)} d={g ? `预算 ${fmt(w(g.budgetTotal), 1)} 万元` : ''} />
      <Stat k="维保记录" v={fmt(mc?.byPlant?.reduce((s, x) => s + x.records, 0), 0)} unit="条" d="人工/维修费用来源" />
    </div>
    <div className="grid" style={{ gridTemplateColumns: '1fr 640px', minHeight: 0 }}>
      <Panel title="近30天直接成本与水费收入（日）" ext={<span>{PRICE_TEXT}</span>} bodyStyle={{ overflow: 'hidden' }}>
        <Load st={trendSt} data={trend && trendOpt}><Chart option={trendOpt} /></Load>
      </Panel>
      <Panel title="近12个月人工与维修费用" ext={<span>来源：维保记录 maint_records.cost</span>} bodyStyle={{ overflow: 'hidden' }}>
        <Load st={costSt} data={mc && monthOpt}><Chart option={monthOpt} /></Load>
      </Panel>
    </div>
    <div className="grid" style={{ gridTemplateColumns: '400px 500px 1fr', minHeight: 0 }}>
      <Panel title="成本构成" bodyStyle={{ overflow: 'hidden' }}>{err ? <div className="ck-err">加载失败：{err}</div> : pieOpt ? <Chart option={pieOpt} /> : <div className="loading">加载中…</div>}</Panel>
      <Panel title="预算执行" ext={<span>预算单价见 common.js</span>} bodyStyle={{ overflow: 'hidden' }}>{err ? <div className="ck-err">加载失败：{err}</div> : budgetOpt ? <Chart option={budgetOpt} /> : <div className="loading">加载中…</div>}</Panel>
      <Panel title="各厂经营对比（按吨水全成本排序）" ext={<Seg value={preset} onChange={setPreset} options={RANGES.map(r => [r.v, r.n])} />}>
        {err ? <div className="ck-err">加载失败：{err}</div> : <DataTable columns={cols} rows={rows} />}
      </Panel>
    </div>
  </div>
}

