// 数据共享：API 服务目录（调用量 / 错误率 / 时延）、近 14 天调用趋势、共享申请审批（pending → approved|rejected）、监管上报任务
import React, { useState } from 'react'
import { Panel, Chart, DataTable, Pager, fmt } from '../../components/ui'
import { useApp } from '../../ctx'
import { dataApi } from './api'
import { useData, Kpi, Kpis, Seg, Box, Msg, APPLY_STATUS, REPORT_STATUS, stTag, pieOpt, barOpt, grad, hgrad, big, tsLabel, canDo } from './common'
import './data.css'

const SIZE = 8
const axisLabel = { color: '#7fb0dd', fontSize: 11 }

function callTrendOpt(trend) {
  return {
    grid: { left: 50, right: 40, top: 32, bottom: 26 },
    tooltip: { trigger: 'axis' },
    legend: { textStyle: { color: '#9cc9f0' }, top: 0, right: 10, itemWidth: 12, itemHeight: 8 },
    xAxis: { type: 'category', data: trend.map(x => x.k), axisLabel },
    yAxis: [
      { type: 'value', axisLabel: { ...axisLabel, formatter: v => v >= 1e4 ? (v / 1e4).toFixed(0) + '万' : v } },
      { type: 'value', axisLabel, splitLine: { show: false } },
    ],
    series: [
      { name: '调用量', type: 'bar', barMaxWidth: 14, data: trend.map(x => x.n), itemStyle: { color: grad('rgba(47,180,255,.9)', 'rgba(47,180,255,.15)') } },
      { name: '错误数', type: 'line', yAxisIndex: 1, smooth: true, symbolSize: 5, data: trend.map(x => x.v), lineStyle: { color: '#ff8a3d' }, itemStyle: { color: '#ff8a3d' } },
    ],
  }
}

export default function Share() {
  const { me } = useApp() || {}
  const [tick, setTick] = useState(0)
  const ov = useData(() => dataApi.share(), [tick])
  const [st, setSt] = useState('pending')
  const [page, setPage] = useState(1)
  const list = useData(() => dataApi.applies({ status: st, page, size: SIZE }), [st, page, tick])
  const [msg, setMsg] = useState(null)
  const [busy, setBusy] = useState(0)
  const can = canDo(me, 'workorder.approve')
  const d = ov.data

  const act = (r, status) => {
    setBusy(r.id)
    dataApi.applyUpdate(r.id, { status, opinion: status === 'approved' ? '同意' : '不符合共享范围' })
      .then(() => { setMsg({ ok: true, text: `${r.code} ${status === 'approved' ? '已通过' : '已驳回'}` }); setTick(t => t + 1) })
      .catch(e => setMsg({ ok: false, text: e.message }))
      .finally(() => { setBusy(0); setTimeout(() => setMsg(null), 3000) })
  }

  const apiCols = [
    { k: 'path', t: '接口', w: '30%', r: r => <span title={`${r.method} ${r.path}`}><span className={'dp-method ' + r.method}>{r.method}</span><span className="dp-code">{r.path}</span></span> },
    { k: 'name', t: '服务名称', w: '19%', r: r => <span title={r.name}>{r.name}</span> },
    { k: 'topic', t: '主题', w: '8%' },
    { k: 'auth', t: '鉴权', w: '9%' },
    { k: 'calls', t: '调用量', w: '10%', r: r => <span className="num">{big(r.calls)}</span> },
    { k: 'errPct', t: '错误率', w: '8%', r: r => <span className="num" style={{ color: r.errPct >= 1 ? '#ff8a3d' : '#2ee6a6' }}>{fmt(r.errPct, 2)}%</span> },
    { k: 'avgMs', t: '时延', w: '8%', r: r => <span className="num">{fmt(r.avgMs, 0)}ms</span> },
    { k: 'status', t: '状态', w: '8%', r: r => r.status === 'online' ? <span style={{ color: '#2ee6a6' }}>在线</span> : <span style={{ color: '#ff4d4f' }}>下线</span> },
  ]

  const applyCols = [
    { k: 'code', t: '申请单', w: '13%', r: r => <span className="dp-code" title={r.code}>{r.code}</span> },
    { k: 'apiName', t: '申请服务', w: '17%', r: r => <span title={r.apiName}>{r.apiName || '--'}</span> },
    { k: 'applicant', t: '申请方', w: '12%', r: r => <span title={`${r.plantName || ''} · ${r.applicant}`}>{r.applicant}</span> },
    { k: 'purpose', t: '用途', w: '20%', r: r => <span title={r.purpose}>{r.purpose}</span> },
    { k: 'days', t: '期限', w: '7%', r: r => <span className="num">{r.days}天</span> },
    { k: 'createdAt', t: '申请时间', w: '11%', r: r => <span className="num">{tsLabel(r.createdAt)}</span> },
    { k: 'status', t: '状态', w: '9%', r: r => stTag(APPLY_STATUS, r.status) },
    {
      k: 'op', t: '审批', w: '11%', r: r => r.status !== 'pending' ? <span className="dp-tip" title={r.opinion}>{r.approver || '--'}</span>
        : !can ? <span className="dp-tip">无权限</span>
          : <div className="dp-ops">
            <button className="btn ghost" disabled={busy === r.id} onClick={e => { e.stopPropagation(); act(r, 'approved') }}>通过</button>
            <button className="btn danger" disabled={busy === r.id} onClick={e => { e.stopPropagation(); act(r, 'rejected') }}>驳回</button>
          </div>,
    },
  ]

  return <div className="dp-grid" style={{ gridTemplateColumns: '1fr 1.6fr 0.95fr' }}>
    <div className="dp-col">
      <Panel title="共享概况" style={{ height: 232, flex: 'none' }} className="dp-nos">
        {d ? <Kpis cols={3}>
          <Kpi k="API 服务" v={d.kpi.apis} unit="个" sub={`在线 ${d.kpi.online}`} />
          <Kpi k="累计调用" v={big(d.kpi.calls)} unit="次" />
          <Kpi k="调用错误率" v={fmt(d.kpi.errPct, 2)} unit="%" c={d.kpi.errPct >= 1 ? '#ff8a3d' : '#2ee6a6'} />
          <Kpi k="共享申请" v={d.kpi.applies} unit="单" sub={`通过 ${d.kpi.approved} · 驳回 ${d.kpi.rejected}`} />
          <Kpi k="待审批" v={d.kpi.pending} unit="单" c={d.kpi.pending ? '#ffc53d' : undefined} />
          <Kpi k="上报任务" v={d.kpi.reports} unit="个" c={d.kpi.reportFailed ? '#ff4d4f' : undefined} sub={`失败 ${d.kpi.reportFailed}`} />
        </Kpis> : <div className="loading">加载中…</div>}
      </Panel>
      <Panel title="近 14 天调用趋势" style={{ height: 330, flex: 'none' }}>
        <Box s={ov}>{d => d.trend.length ? <Chart option={callTrendOpt(d.trend)} /> : <div className="empty">暂无调用</div>}</Box>
      </Panel>
      <Panel title="申请状态" style={{ flex: 1 }}>
        <Box s={ov}>{d => <Chart option={pieOpt(d.applyStatus.map(x => ({ name: APPLY_STATUS[x.k]?.[0] || x.k, value: x.n })), { unit: ' 单', colors: ['#ffc53d', '#2ee6a6', '#ff4d4f'] })} />}</Box>
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="API 服务目录" ext={d && <span>{d.kpi.online}/{d.kpi.apis} 在线</span>} style={{ flex: 1 }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
        <div className="dp-tb"><DataTable columns={apiCols} rows={d ? d.apis : (ov.error ? [] : null)} /></div>
      </Panel>
      <Panel title="共享申请审批" style={{ height: 440, flex: 'none' }} bodyStyle={{ display: 'flex', flexDirection: 'column', overflow: 'hidden', position: 'relative' }}>
        <div className="dp-bar-tools">
          <Seg value={st} onChange={v => { setSt(v); setPage(1) }} options={[['pending', '待审批'], ['approved', '已通过'], ['rejected', '已驳回'], ['', '全部']]} />
          <span className="sp" />{!can && <span className="dp-tip">当前角色无审批权限</span>}
        </div>
        <div className="dp-tb"><DataTable columns={applyCols} rows={list.data?.list || (list.error ? [] : null)} /></div>
        <Pager page={page} size={SIZE} total={list.data?.total || 0} onChange={setPage} />
        <Msg msg={msg} />
      </Panel>
    </div>

    <div className="dp-col">
      <Panel title="服务调用量 TOP" style={{ height: 330, flex: 'none' }}>
        <Box s={ov}>{d => { const top = [...d.apis].sort((a, b) => b.calls - a.calls).slice(0, 8); return <Chart option={barOpt(top.map(x => x.name), [
          { name: '调用量', data: top.map(x => x.calls), itemStyle: { color: hgrad('rgba(47,180,255,.25)', '#3ff2ff') }, label: { show: true, position: 'right', color: '#cfe8ff', fontSize: 11, formatter: p => big(p.value) } },
        ], { horizontal: true, grid: { left: 104, right: 52, top: 6, bottom: 16 } })} /> }}</Box>
      </Panel>
      <Panel title="监管上报任务" ext={d && <span>失败 {d.kpi.reportFailed} · 成功 {d.kpi.reportOk}</span>} style={{ flex: 1 }}>
        <Box s={ov}>{d => d.reports.length ? <div className="dp-list">{d.reports.map(r => <div key={r.id} className="dp-li">
          <div className="m"><b title={r.name}>{r.name}</b><span title={`${r.plantName} → ${r.target}`}>{r.plantName} → {r.target} · {r.cycle}报 · 下次 {tsLabel(r.nextAt)}</span></div>
          <div className="r">{stTag(REPORT_STATUS, r.status)}<small>{big(r.records)} 条</small></div>
        </div>)}</div> : <div className="empty">暂无上报任务</div>}</Box>
      </Panel>
    </div>
  </div>
}
