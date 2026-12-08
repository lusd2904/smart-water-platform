// 数据质量：综合得分、五维度雷达、近 30 天得分趋势、厂站得分排名、质量规则、问题清单与整改流转（open → fixing → closed）
import React, { useState } from 'react'
import { Panel, Chart, DataTable, Pager, fmt } from '../../components/ui'
import { useApp } from '../../ctx'
import { dataApi } from './api'
import { useData, Kpi, Kpis, Sel, Seg, Box, Msg, RateRow, ISSUE_STATUS, LEVEL, stTag, scoreColor, lineOpt, barOpt, grad, hgrad, tsLabel, canDo } from './common'
import './data.css'

const SIZE = 8
const DIMS = ['完整性', '准确性', '及时性', '一致性', '唯一性']

function radarOpt(dims) {
  return {
    tooltip: { trigger: 'item' },
    radar: {
      center: ['50%', '54%'], radius: '68%', indicator: dims.map(d => ({ name: d.k, max: 100, min: 50 })),
      axisName: { color: '#9cc9f0', fontSize: 12 }, splitNumber: 5,
      splitLine: { lineStyle: { color: 'rgba(0,170,255,.25)' } }, splitArea: { areaStyle: { color: ['rgba(0,60,140,.08)', 'rgba(0,60,140,.18)'] } },
      axisLine: { lineStyle: { color: 'rgba(0,170,255,.3)' } },
    },
    series: [{ type: 'radar', symbolSize: 5, data: [{ name: '维度得分', value: dims.map(d => d.v) }],
      lineStyle: { color: '#3ff2ff' }, itemStyle: { color: '#3ff2ff' }, areaStyle: { color: 'rgba(63,242,255,.25)' },
      label: { show: true, color: '#e3f3ff', fontSize: 11 } }],
  }
}

export default function Quality() {
  const { me } = useApp() || {}
  const [tick, setTick] = useState(0)
  const ov = useData(() => dataApi.quality(), [tick])
  const [f, setF] = useState({ status: 'todo', dimension: '' })
  const [page, setPage] = useState(1)
  const list = useData(() => dataApi.issues({ ...f, page, size: SIZE }), [f.status, f.dimension, page, tick])
  const [msg, setMsg] = useState(null)
  const [busy, setBusy] = useState(0)
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const can = canDo(me, 'workorder.create')
  const d = ov.data

  const act = (r, status) => {
    setBusy(r.id)
    dataApi.issueUpdate(r.id, { status })
      .then(() => { setMsg({ ok: true, text: `${r.code} 已${status === 'closed' ? '闭环' : '转入整改'}` }); setTick(t => t + 1) })
      .catch(e => setMsg({ ok: false, text: e.message }))
      .finally(() => { setBusy(0); setTimeout(() => setMsg(null), 3000) })
  }

  const cols = [
    { k: 'level', t: '级别', w: '8%', r: r => stTag(LEVEL, r.level) },
    { k: 'title', t: '问题', w: '36%', r: r => <span title={r.title}>{r.title}</span> },
    { k: 'dimension', t: '维度', w: '9%' },
    { k: 'asset', t: '资产', w: '15%', r: r => <span className="dp-code" title={r.asset}>{r.asset}</span> },
    { k: 'foundAt', t: '发现时间', w: '11%', r: r => <span className="num">{tsLabel(r.foundAt)}</span> },
    { k: 'status', t: '状态', w: '9%', r: r => stTag(ISSUE_STATUS, r.status) },
    {
      k: 'op', t: '操作', w: '12%', r: r => r.status === 'closed' ? <span className="dp-tip">{r.assignee || '--'}</span>
        : !can ? <span className="dp-tip">无权限</span>
          : <div className="dp-ops">
            {r.status === 'open' && <button className="btn ghost" disabled={busy === r.id} onClick={e => { e.stopPropagation(); act(r, 'fixing') }}>整改</button>}
            <button className="btn ghost" disabled={busy === r.id} onClick={e => { e.stopPropagation(); act(r, 'closed') }}>闭环</button>
          </div>,
    },
  ]

  return <div className="dp-grid" style={{ gridTemplateColumns: '1fr 1.5fr 0.95fr' }}>
    <div className="dp-col">
      <Panel title="质量综合得分" ext={d && <span>评估日 {d.kpi.day || '--'}</span>} style={{ height: 232, flex: 'none' }} className="dp-nos">
        {d ? <div className="dp-score">
          <div className="ring" style={{ '--p': d.kpi.score, '--c': scoreColor(d.kpi.score) }}>
            <b>{fmt(d.kpi.score, 1)}</b><span>较前日 {d.kpi.delta >= 0 ? '+' : ''}{fmt(d.kpi.delta, 1)}</span>
          </div>
          <div className="side"><Kpis cols={2}>
            <Kpi k="质量规则" v={d.kpi.rules} unit="条" />
            <Kpi k="问题总数" v={d.kpi.issues} unit="个" />
            <Kpi k="待整改" v={d.kpi.open} unit="个" c="#ff4d4f" sub={`整改中 ${d.kpi.fixing}`} />
            <Kpi k="闭环率" v={fmt(d.kpi.fixRate, 1)} unit="%" c="#2ee6a6" />
          </Kpis></div>
        </div> : <div className="loading">加载中…</div>}
      </Panel>
      <Panel title="五维度得分" style={{ height: 330, flex: 'none' }}>
        <Box s={ov}>{d => <Chart option={radarOpt(d.dims)} />}</Box>
      </Panel>
      <Panel title="未闭环问题按维度" style={{ flex: 1 }}>
        <Box s={ov}>{d => <Chart option={barOpt(d.issueDims.map(x => x.k), [
          { name: '未闭环', data: d.issueDims.map(x => x.n), itemStyle: { color: grad('#ff8a3d', 'rgba(255,138,61,.15)') }, label: { show: true, position: 'top', color: '#cfe8ff', fontSize: 11 } },
        ], { grid: { left: 36, right: 14, top: 18, bottom: 24 } })} />}</Box>
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="近 30 天质量得分趋势" style={{ height: 280, flex: 'none' }}>
        <Box s={ov}>{d => d.trend.length ? <Chart option={lineOpt(d.trend.map(x => x.k), [
          { name: '综合得分', data: d.trend.map(x => x.v), lineStyle: { color: '#3ff2ff' }, itemStyle: { color: '#3ff2ff' }, areaStyle: { color: grad('rgba(63,242,255,.35)', 'rgba(63,242,255,0)') } },
        ], { unit: '分' })} /> : <div className="empty">暂无评分</div>}</Box>
      </Panel>
      <Panel title="问题清单与整改" style={{ flex: 1 }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden', position: 'relative' }}>
        <div className="dp-bar-tools">
          <Seg value={f.status} onChange={v => set('status', v)} options={[['todo', '未闭环'], ['open', '待整改'], ['fixing', '整改中'], ['closed', '已闭环'], ['', '全部']]} />
          <span className="lb">维度</span><Sel value={f.dimension} onChange={v => set('dimension', v)} options={DIMS} />
          <span className="sp" />{!can && <span className="dp-tip">当前角色只读</span>}
        </div>
        <div className="dp-tb"><DataTable columns={cols} rows={list.data?.list || (list.error ? [] : null)} /></div>
        <Pager page={page} size={SIZE} total={list.data?.total || 0} onChange={setPage} />
        <Msg msg={msg} />
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="厂站质量得分（高 → 低）" style={{ flex: 1 }}>
        <Box s={ov}>{d => d.plants.length ? d.plants.map(p => <RateRow key={p.k} name={p.k} rate={p.v} color={scoreColor(p.v)} />) : <div className="empty">暂无厂站</div>}</Box>
      </Panel>
      <Panel title="质量规则" ext={d && <span>{d.rules.filter(r => r.enabled).length} 条启用</span>} style={{ height: 420, flex: 'none' }}>
        <Box s={ov}>{d => <div className="dp-list">{d.rules.map(r => <div key={r.id} className="dp-li">
          <span className="dp-code" style={{ flex: 'none', width: 44 }}>{r.code}</span>
          <div className="m"><b title={r.name}>{r.name}{!r.enabled && <span style={{ display: 'inline', marginLeft: 6 }}>（停用）</span>}</b><span title={r.expr}>{r.dimension} · {r.expr}</span></div>
          <div className="r" style={{ color: r.open ? '#ff8a3d' : '#2ee6a6' }}>{r.open}<small>未闭环</small></div>
        </div>)}</div>}</Box>
      </Panel>
    </div>
  </div>
}
