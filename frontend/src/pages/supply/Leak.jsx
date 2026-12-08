// 管网漏损：DMA 产销差排名、入口流量/压力与夜间最小流量研判、AI 疑似暗漏 → 漏损工单（待确认 → 已确认 → 抢修中 → 已修复 → 核销，核销扣减分区漏失）
import React, { useMemo, useState } from 'react'
import { Panel, Chart, DataTable, Pager, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupKpi, SupSeg, SupAi, SupRole, SupOps, usePerm, useSupToast, supStatusTag, supNrwColor, SUP_LEGEND, supGrad,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit, supPie, supTs,
} from './common'

export const SUP_LEAK_ST = { pending: ['yellow', '待确认'], confirmed: ['blue', '已确认'], repairing: ['orange', '抢修中'], done: ['green', '已修复·待核销'], closed: ['gray', '已核销'], rejected: ['red', '已驳回'] }
const NEXT = {
  pending: [['confirmed', '确认', 'leakConfirm'], ['rejected', '驳回', 'leakConfirm']],
  confirmed: [['repairing', '开始抢修', 'leakRepair']],
  repairing: [['done', '修复完成', 'leakRepair']],
  done: [['closed', '核销', 'leakVerify']],
}
const ST_COLOR = { pending: '#ffc53d', confirmed: '#2fb4ff', repairing: '#ff8a3d', done: '#2ee6a6', closed: '#7a9ab8', rejected: '#ff4d4f' }

export default function Leak() {
  const [ver, setVer] = useState(0)
  const ov = useApi(() => supApi.leak(), [ver])
  const perm = usePerm(supApi.perm)
  const caps = perm.caps || {}
  const d = ov.data
  const k = d?.kpi || {}
  const dmas = d?.dmas || []
  const [sel, setSel] = useState(null)
  const cur = dmas.find(x => x.id === sel) || dmas[0]
  const det = useApi(() => cur ? supApi.dma(cur.id) : Promise.resolve(null), [cur?.id, ver])
  const [st, setSt] = useState('open')
  const [page, setPage] = useState(1)
  const orders = useApi(() => supApi.leakOrders({ page, size: 8, status: st }), [page, st, ver])
  const [busy, setBusy] = useState(false)
  const [toast, say] = useSupToast()
  const dt = det.data
  const open = (d?.orderStatus || []).filter(x => ['pending', 'confirmed', 'repairing'].includes(x.k)).reduce((a, b) => a + b.n, 0)

  const create = () => {
    const s = dt?.ai?.suggest
    if (!s) return
    setBusy(true)
    supApi.leakCreate({ dmaId: dt.dma.id, kind: s.kind, loss: s.loss, source: s.source, remark: 'AI 夜间流量研判生成' })
      .then(o => { say(`已发起漏损工单 ${o.code}，待确认`); setSt('open'); setPage(1); setVer(v => v + 1) })
      .catch(e => say('发起失败：' + e.message, true)).finally(() => setBusy(false))
  }
  const move = (o, s) => {
    setBusy(true)
    supApi.leakUpdate(o.id, s).then(r => { say(`${r.code} → ${SUP_LEAK_ST[r.status]?.[1]}${s === 'closed' ? '，分区漏失流量已扣减' : ''}`); setVer(v => v + 1) })
      .catch(e => say(e.message, true)).finally(() => setBusy(false))
  }

  const flowO = useMemo(() => dt && {
    grid: { left: 52, right: 52, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supTimeAxis('{dd}日{HH}时'),
    yAxis: [supValAxis('m³/h', { scale: false }), supValAxis('MPa', { position: 'right', splitLine: { show: false } })],
    series: [
      supLine('入口流量', dt.flow.map(r => [r.ts, r.flow]), '#3ff2ff', { areaStyle: { color: supGrad('63,242,255', 0.3) },
        markLine: supLimit(dt.nightLegit, '合法夜间用水 ' + fmt(dt.nightLegit, 1), '#2ee6a6') }),
      supLine('平均压力', dt.flow.map(r => [r.ts, r.press]), '#b37feb', { yAxisIndex: 1, lineStyle: { color: '#b37feb', width: 1.5 } }),
    ],
  }, [dt])

  const dayO = useMemo(() => dt && {
    grid: { left: 44, right: 50, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' },
    xAxis: supCatAxis(dt.days.map(x => x.date)),
    yAxis: [supValAxis('%'), supValAxis('MNF m³/h', { position: 'right', splitLine: { show: false } })],
    series: [
      supBar('产销差率', dt.days.map(x => ({ value: x.nrw, itemStyle: { color: supNrwColor(x.nrw) } })), '#2fb4ff', { barMaxWidth: 9 }),
      supLine('夜间最小流量', dt.days.map(x => x.mnf), '#ff8a3d', { yAxisIndex: 1 }),
    ],
  }, [dt])

  const pieO = useMemo(() => d && supPie((d.orderStatus || []).map(x => ({ name: SUP_LEAK_ST[x.k]?.[1] || x.k, value: x.n, itemStyle: { color: ST_COLOR[x.k] } })),
    { center: ['30%', '52%'], radius: ['46%', '70%'] }), [d])

  const trendO = useMemo(() => d && {
    grid: { left: 40, right: 12, top: 26, bottom: 22 }, tooltip: { trigger: 'axis' }, legend: { show: false },
    xAxis: supCatAxis(d.trend.map(x => x.date)), yAxis: supValAxis('%'),
    series: [supLine('产销差率', d.trend.map(x => x.nrw), '#ffc53d', { areaStyle: { color: supGrad('255,197,61', 0.25) } })],
  }, [d])

  const cols = [
    { k: 'code', t: '工单号', w: 128, r: r => <span className="num" title={supTs(r.createdAt)}>{r.code}</span> },
    { k: 'dmaName', t: '分区 / 位置', r: r => <span className="sup-ell" style={{ maxWidth: 130 }} title={r.location}>{r.dmaName}</span> },
    { k: 'kind', t: '类型', w: 54, r: r => <Tag c={r.kind === '爆管' ? 'red' : r.kind === '明漏' ? 'orange' : 'blue'}>{r.kind}</Tag> },
    { k: 'loss', t: '漏失', w: 64, r: r => <span className="num">{fmt(r.loss, 1)}</span> },
    { k: 'status', t: '状态', w: 96, r: r => <span title={r.lastBy ? `${r.lastBy} ${supTs(r.lastAt)}` : ''}>{supStatusTag(SUP_LEAK_ST, r.status)}</span> },
    { k: 'op', t: '操作', w: 116, r: r => <SupOps row={r} next={NEXT} caps={caps} onMove={move} busy={busy} /> },
  ]

  return <div className="sup-grid" style={{ gridTemplateColumns: '420px 1fr 600px' }}>
    {toast}
    <div className="sup-col">
      <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
        <SupKpi k="综合产销差" v={fmt(k.nrw, 2)} unit="%" c={supNrwColor(k.nrw)} sub="昨日" />
        <SupKpi k="DMA 分区" v={k.dmas} unit="个" sub={`高漏损(>15%) ${k.high ?? '--'} 个`} />
        <SupKpi k="日漏失水量" v={fmt(k.leakDay, 0)} unit="m³" c="#ff8a3d" />
        <SupKpi k="昨日供水" v={fmt(k.supplyY, 2)} unit="万m³" />
        <SupKpi k="在办工单" v={open} unit="单" c={open ? '#ffc53d' : '#2ee6a6'} />
        <SupKpi k="当前角色" v={perm.levelName || '--'} sub={perm.org} />
      </div>
      <Panel title="DMA 产销差排名" ext={<span className="sup-ext">产销差 · MNF m³/h</span>} style={{ flex: 1 }}>
        {!d && <div className={ov.error ? 'empty' : 'loading'}>{ov.error || '加载中…'}</div>}
        {dmas.map((x, i) => <div key={x.id} className={'sup-li' + (cur?.id === x.id ? ' on' : '')} style={{ gridTemplateColumns: '22px 1fr 60px 52px' }} onClick={() => setSel(x.id)}>
          <span className={'sup-no' + (i < 3 ? ' top' : '')}>{i + 1}</span>
          <div className="m"><b title={x.code}>{x.name}</b><span>{x.unit} · {fmt(x.users, 0)} 户 · {fmt(x.pipeKm, 1)} km</span></div>
          <span className="v" style={{ color: supNrwColor(x.nrw), fontSize: 15 }}>{fmt(x.nrw, 1)}%</span>
          <span className="v" style={{ color: '#9cc9f0' }}>{fmt(x.mnf, 0)}</span>
        </div>)}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title={cur ? `${cur.name} · 入口流量与压力（48h）` : '入口流量与压力'} style={{ flex: 1.1 }} bodyStyle={{ padding: '6px 8px' }}
        ext={cur && <span className="sup-ext">昨日供水 {fmt(cur.supply, 0)} m³ · 售水 {fmt(cur.sales, 0)} m³</span>}>
        {flowO ? <Chart option={flowO} /> : <div className={det.error ? 'empty' : 'loading'}>{det.error || '加载中…'}</div>}
      </Panel>
      <Panel title="近 30 日产销差 / 夜间最小流量" style={{ flex: 0.85 }} bodyStyle={{ padding: '6px 8px' }}>
        {dayO ? <Chart option={dayO} /> : <div className="loading">加载中…</div>}
      </Panel>
      <Panel title="夜间流量研判" style={{ flex: 'none' }} bodyStyle={{ padding: '8px 12px', overflow: 'hidden' }}>
        {!dt ? <div className="loading" style={{ height: 96 }}>研判中…</div> : <SupAi ai={dt.ai}>
          {dt.ai.suggest && <div className="ops">
            {caps.leakCreate
              ? <button className="btn sup-sm" disabled={busy} onClick={create}>发起听漏工单（估算 {fmt(dt.ai.suggest.loss, 1)} m³/h）</button>
              : <span className="sup-hint">当前角色（{perm.levelName}）无发起工单权限</span>}
            <span className="sup-mute">工单写入后需人工确认</span></div>}
        </SupAi>}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="漏损工单" style={{ flex: 1.45 }}
        ext={<><SupRole perm={perm} /><SupSeg value={st} onChange={v => { setSt(v); setPage(1) }} options={[['open', '在办'], ['pending', '待确认'], ['repairing', '抢修中'], ['closed', '已核销'], ['', '全部']]} /></>}>
        {orders.error && <div className="empty">{orders.error}</div>}
        <div className="sup-tb"><DataTable columns={cols} rows={orders.data?.list} /></div>
        {orders.data && <Pager page={page} size={8} total={orders.data.total} onChange={setPage} />}
      </Panel>
      <div className="sup-row" style={{ gridTemplateColumns: '1fr 1fr', flex: 0.75 }}>
        <Panel title="工单状态" bodyStyle={{ padding: 4 }}>{pieO ? <Chart option={pieO} /> : <div className="loading">加载中…</div>}</Panel>
        <Panel title="全域产销差（30 日）" bodyStyle={{ padding: 4 }}>{trendO ? <Chart option={trendO} /> : <div className="loading">加载中…</div>}</Panel>
      </div>
    </div>
  </div>
}
