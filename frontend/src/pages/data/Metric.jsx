// 指标语义：复用 metric_defs 的指标目录、分类与调度模式统计、语义维度、指标详情，选中指标后调用 /api/metrics/query 试算近 7 天趋势
import React, { useEffect, useMemo, useState } from 'react'
import { Panel, Chart, DataTable, Pager, fmt } from '../../components/ui'
import { dataApi, api } from './api'
import { useData, Kpi, Kpis, Sel, Box, JOB_STATUS, stTag, pieOpt, barOpt, lineOpt, grad, tsLabel } from './common'
import './data.css'

const SIZE = 10
const AGG = { sum: '求和', avg: '平均', max: '最大', min: '最小' }

// 从 metricQuery 结果中取维度列与值列
function dataTrend(res, code) {
  if (!res || !res.columns?.length) return null
  const val = res.columns.find(c => c.key === code) || res.columns[res.columns.length - 1]
  const dim = res.columns.find(c => c !== val) || res.columns[0]
  const rows = res.rows || []
  return { unit: val.unit, name: val.name, cats: rows.map(r => String(r[dim.key] ?? '').slice(5, 10) || String(r[dim.key] ?? '')), vals: rows.map(r => r[val.key] == null ? null : +(+r[val.key]).toFixed(2)) }
}

export default function Metric() {
  const ov = useData(() => dataApi.metric())
  const [f, setF] = useState({ category: '', keyword: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const d = ov.data
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }

  const all = useMemo(() => {
    const kw = f.keyword.trim().toLowerCase()
    return (d?.items || []).filter(m => (!f.category || m.category === f.category) &&
      (!kw || [m.code, m.name, m.synonyms].some(s => (s || '').toLowerCase().includes(kw))))
  }, [d, f.category, f.keyword])
  const rows = all.slice((page - 1) * SIZE, page * SIZE)
  useEffect(() => { if (d?.items?.length && !sel) setSel(d.items.find(m => m.job?.published) || d.items[0]) }, [d])

  const q = useData(() => sel ? api.metricQuery({ metrics: [sel.code], groupBy: 'time', granularity: 'day', timeRange: { preset: 'last_7d' } }) : Promise.resolve(null), [sel?.code])
  const tr = useMemo(() => dataTrend(q.data, sel?.code), [q.data, sel?.code])

  const cols = [
    { k: 'code', t: '指标编码', w: '20%', r: r => <span className="dp-code" title={r.code}>{r.code}</span> },
    { k: 'name', t: '指标名称', w: '19%', r: r => <span title={r.name}>{r.name}</span> },
    { k: 'category', t: '分类', w: '10%' },
    { k: 'unit', t: '单位', w: '9%', r: r => r.unit || '--' },
    { k: 'agg', t: '聚合', w: '8%', r: r => AGG[r.agg] || r.agg || '--' },
    { k: 'mode', t: '调度', w: '8%', r: r => r.job?.mode || '--' },
    { k: 'version', t: '版本', w: '8%', r: r => <span className="num">{r.job?.version || '--'}</span> },
    { k: 'pub', t: '发布', w: '8%', r: r => r.job?.published ? <span style={{ color: '#2ee6a6' }}>已发布</span> : <span className="dp-tip">草稿</span> },
    { k: 'status', t: '计算', w: '10%', r: r => r.job ? stTag(JOB_STATUS, r.job.status) : <span className="dp-tip">未调度</span> },
  ]

  const j = sel?.job
  const fields = sel ? [
    ['指标编码', sel.code], ['指标名称', sel.name], ['单位', sel.unit || '--'], ['分类', sel.category || '--'],
    ['默认聚合', AGG[sel.agg] || sel.agg || '--'], ['同义词', sel.synonyms || '--'], ['标准限值', sel.limit ? `${sel.limit} ${sel.unit || ''}` : '无'],
    ['调度模式', j ? `${j.mode} · ${j.cron}` : '未调度'], ['版本', j?.version || '--'], ['发布状态', j ? (j.published ? '已发布' : '草稿') : '--'],
    ['最近计算', j ? tsLabel(j.lastRun) : '--'], ['计算耗时', j ? `${fmt(j.costMs, 0)} ms` : '--'],
  ] : []

  return <div className="dp-grid" style={{ gridTemplateColumns: '1fr 1.55fr 0.95fr' }}>
    <div className="dp-col">
      <Panel title="指标概况" style={{ height: 232, flex: 'none' }} className="dp-nos">
        {d ? <Kpis cols={3}>
          <Kpi k="指标总数" v={d.kpi.metrics} unit="个" />
          <Kpi k="已发布" v={d.kpi.published} unit="个" c="#2ee6a6" />
          <Kpi k="指标分类" v={d.kpi.categories} unit="类" />
          <Kpi k="计算成功" v={d.kpi.jobsOk} unit="个" c="#3ff2ff" />
          <Kpi k="计算失败" v={d.kpi.jobsFailed} unit="个" c={d.kpi.jobsFailed ? '#ff4d4f' : undefined} />
          <Kpi k="语义维度" v={d.kpi.dims} unit="个" />
        </Kpis> : <div className="loading">加载中…</div>}
      </Panel>
      <Panel title="指标分类" style={{ height: 330, flex: 'none' }}>
        <Box s={ov}>{d => d.byCategory.length ? <Chart option={barOpt(d.byCategory.map(x => x.k), [
          { name: '指标数', data: d.byCategory.map(x => x.n), itemStyle: { color: grad('#2fb4ff', 'rgba(47,180,255,.15)') } },
          { name: '已发布', data: d.byCategory.map(x => x.v), itemStyle: { color: grad('#2ee6a6', 'rgba(46,230,166,.15)') } },
        ], { rotate: d.byCategory.length > 5 ? 30 : 0, grid: { left: 36, right: 14, top: 30, bottom: d.byCategory.length > 5 ? 46 : 26 } })} /> : <div className="empty">暂无指标</div>}</Box>
      </Panel>
      <Panel title="调度模式" style={{ flex: 1 }}>
        <Box s={ov}>{d => <Chart option={pieOpt(d.byMode.map(x => ({ name: x.k, value: x.n })), { unit: ' 个', colors: ['#3ff2ff', '#2fb4ff', '#2ee6a6', '#ffc53d'] })} />}</Box>
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="指标目录" ext={<span>来源 metric_defs</span>} style={{ flex: 1 }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
        <div className="dp-bar-tools">
          <span className="lb">分类</span><Sel value={f.category} onChange={v => set('category', v)} options={(d?.byCategory || []).map(x => x.k)} />
          <input className="dp-inp" placeholder="编码 / 名称 / 同义词" value={f.keyword} onChange={e => set('keyword', e.target.value)} />
          <span className="sp" /><span className="dp-tip">点击行试算</span>
        </div>
        <div className="dp-tb"><DataTable columns={cols} rows={d ? rows : (ov.error ? [] : null)} onRow={setSel} selected={sel?.id} /></div>
        <Pager page={page} size={SIZE} total={all.length} onChange={setPage} />
      </Panel>
      <Panel title={sel ? `指标试算 · ${sel.name}（近 7 天 / 日）` : '指标试算'} ext={tr?.unit && <span>单位 {tr.unit}</span>} style={{ height: 320, flex: 'none' }} className="dp-nos">
        {!sel ? <div className="empty">选择指标试算</div> : q.error ? <div className="empty">{q.error}</div> : !q.data ? <div className="loading">试算中…</div>
          : !tr || !tr.vals.length ? <div className="empty">该指标近 7 天无数据</div>
            : <Chart option={{
              ...lineOpt(tr.cats, [{ name: tr.name || sel.name, data: tr.vals, showSymbol: true, symbolSize: 6, lineStyle: { color: '#3ff2ff' }, itemStyle: { color: '#3ff2ff' }, areaStyle: { color: grad('rgba(63,242,255,.3)', 'rgba(63,242,255,0)') },
                ...(sel.limit ? { markLine: { symbol: 'none', data: [{ yAxis: sel.limit, name: '限值' }], lineStyle: { color: '#ff4d4f', type: 'dashed' }, label: { color: '#ff8a8a', formatter: `限值 ${sel.limit}` } } } : {}) }], { unit: tr.unit }),
            }} />}
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="语义维度" style={{ height: 330, flex: 'none' }} className="dp-nos">
        <Box s={ov}>{d => <div className="dp-cards" style={{ gridTemplateColumns: '1fr' }}>{d.dims.map(x => <div key={x.k} className="dp-card" style={{ padding: '5px 10px' }}>
          <div className="t" style={{ marginBottom: 0 }}><span>{x.k}</span><b>{fmt(x.n, 0)}</b></div>
          <div className="d">{x.desc}</div>
        </div>)}</div>}</Box>
      </Panel>
      <Panel title="指标详情" style={{ flex: 1 }}>
        {!sel ? <div className="empty">选择指标查看详情</div> : fields.map(([k, v]) => <div key={k} className="dp-field"><span>{k}</span><b title={String(v)}>{v}</b></div>)}
      </Panel>
    </div>
  </div>
}
