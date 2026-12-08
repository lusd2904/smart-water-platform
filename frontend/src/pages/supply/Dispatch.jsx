// 供水调度：全域 24h 实际 + 未来 24h 需水预测、分水厂负荷/高峰/最不利压力、AI 调度建议 → 调度指令（起草 → 审核下发 → 执行 → 完成，真实写库，按角色控制）
import React, { useMemo, useState } from 'react'
import { Panel, Chart, DataTable, Pager, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupKpi, SupSeg, SupAi, SupRole, SupOps, usePerm, useSupToast, supStatusTag, supLoadColor,
  SUP_LEGEND, supGrad, supTimeAxis, supValAxis, supLine, supLimit, supTs,
} from './common'

export const SUP_DISP_ST = { draft: ['gray', '草稿·待审核'], issued: ['blue', '已下发'], executing: ['orange', '执行中'], done: ['green', '已完成'], rejected: ['red', '已驳回'] }
const NEXT = {
  draft: [['issued', '审核下发', 'dispIssue'], ['rejected', '驳回', 'dispIssue']],
  issued: [['executing', '开始执行', 'dispExec']],
  executing: [['done', '执行完成', 'dispExec']],
}

export default function Dispatch() {
  const [ver, setVer] = useState(0)
  const ov = useApi(() => supApi.dispatch(), [])
  const perm = usePerm(supApi.perm)
  const caps = perm.caps || {}
  const d = ov.data
  const plants = d?.plants || []
  const [sel, setSel] = useState(null)
  const cur = plants.find(p => p.id === sel) || plants[0]
  const [st, setSt] = useState('')
  const [page, setPage] = useState(1)
  const orders = useApi(() => supApi.dispOrders({ page, size: 6, status: st }), [page, st, ver])
  const [busy, setBusy] = useState(false)
  const [drafted, setDrafted] = useState({})
  const [toast, say] = useSupToast()

  const tsA = (d?.total || []).filter(x => x.actual != null).map(x => x.ts)
  const tsF = (d?.total || []).filter(x => x.forecast != null).map(x => x.ts)
  const sum = (arr, f) => arr.reduce((a, b) => a + (f(b) || 0), 0)
  const capH = sum(plants, p => p.capH)
  const fPeak = Math.max(0, ...(d?.total || []).map(x => x.forecast || 0))
  const pumps = sum(plants, p => p.pumps), pumpsOn = sum(plants, p => p.pumpsOn)
  const minP = plants.reduce((a, p) => (!a || p.minPress < a.minPress ? p : a), null)

  const draft = (s, i) => {
    setBusy(true)
    supApi.dispCreate({ reason: s.conclusion, fromAi: true, targets: s.targets.map(t => ({ type: t.type, id: t.id, command: t.command })) })
      .then(r => { say(`已起草调度指令 ${(r || []).map(o => o.code).join('、')}，待集团审核下发`); setDrafted(x => ({ ...x, [i]: true })); setSt(''); setPage(1); setVer(v => v + 1) })
      .catch(e => say('起草失败：' + e.message, true)).finally(() => setBusy(false))
  }
  const move = (o, s) => {
    setBusy(true)
    supApi.dispUpdate(o.id, s).then(r => { say(`${r.code} → ${SUP_DISP_ST[r.status]?.[1]}`); setVer(v => v + 1) })
      .catch(e => say(e.message, true)).finally(() => setBusy(false))
  }

  const totalO = useMemo(() => d && {
    grid: { left: 56, right: 20, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', valueFormatter: v => v == null ? '--' : fmt(v, 0) + ' m³/h' },
    xAxis: supTimeAxis('{dd}日{HH}时'), yAxis: supValAxis('m³/h'),
    series: [
      supLine('实际出水', d.total.filter(x => x.actual != null).map(x => [x.ts, x.actual]), '#3ff2ff', { areaStyle: { color: supGrad('63,242,255', 0.28) } }),
      supLine('需水预测', d.total.filter(x => x.forecast != null).map(x => [x.ts, x.forecast]), '#ffc53d', { lineStyle: { color: '#ffc53d', type: 'dashed', width: 2 },
        markLine: { ...supLimit(capH, '总设计能力 ' + fmt(capH, 0), '#ff8a3d'), data: [{ yAxis: capH }] } }),
    ],
  }, [d])

  const plantO = useMemo(() => cur && {
    grid: { left: 52, right: 20, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', valueFormatter: v => v == null ? '--' : fmt(v, 0) + ' m³/h' },
    xAxis: supTimeAxis('{dd}日{HH}时'), yAxis: supValAxis('m³/h'),
    series: [
      supLine('实际', cur.actual.map((v, i) => [tsA[i], v]), '#2fb4ff', { areaStyle: { color: supGrad('47,180,255', 0.25) } }),
      supLine('预测', cur.forecast.map((v, i) => [tsF[i], v]), '#ffc53d', { lineStyle: { color: '#ffc53d', type: 'dashed', width: 2 },
        markLine: supLimit(cur.capH, '设计能力 ' + fmt(cur.capH, 0), '#ff8a3d') }),
    ],
  }, [cur?.id, d])

  const cols = [
    { k: 'code', t: '指令号', w: 124, r: r => <span className="num" title={supTs(r.createdAt)}>{r.code}</span> },
    { k: 'targetName', t: '对象 / 指令', r: r => <div style={{ minWidth: 0 }}><b className="sup-ell" style={{ maxWidth: 170, display: 'block' }} title={r.reason}>{r.targetName}{r.fromAi && <span className="sup-mute"> · AI</span>}</b>
      <span className="sup-ell sup-mute" style={{ maxWidth: 170, display: 'block' }} title={r.command}>{r.command}</span></div> },
    { k: 'status', t: '状态', w: 92, r: r => <span title={[r.issuer && '起草 ' + r.issuer, r.approver && '审核 ' + r.approver, r.executor && '执行 ' + r.executor].filter(Boolean).join('\n')}>{supStatusTag(SUP_DISP_ST, r.status)}</span> },
    { k: 'op', t: '操作', w: 120, r: r => <SupOps row={r} next={NEXT} caps={caps} onMove={move} busy={busy} /> },
  ]

  return <div className="sup-grid" style={{ gridTemplateColumns: '420px 1fr 600px' }}>
    {toast}
    <div className="sup-col">
      <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(2,1fr)' }}>
        <SupKpi k="总设计能力" v={fmt(capH, 0)} unit="m³/h" sub={`${plants.length} 座水厂`} />
        <SupKpi k="未来 24h 高峰" v={fmt(fPeak, 0)} unit="m³/h" c={supLoadColor(capH ? fPeak / capH * 100 : 0)} sub={capH ? `负荷 ${fmt(fPeak / capH * 100, 1)}%` : ''} />
        <SupKpi k="送水泵运行" v={`${pumpsOn}/${pumps}`} unit="台" />
        <SupKpi k="最不利压力" v={minP ? fmt(minP.minPress, 3) : '--'} unit="MPa" c={minP && minP.minPress < 0.28 ? '#ff4d4f' : '#2ee6a6'} sub={minP ? `${minP.minPressDma} ${minP.minPressAt}` : ''} />
      </div>
      <Panel title="水厂负荷与高峰预测" ext={<SupRole perm={perm} />} style={{ flex: 1 }}>
        {!d && <div className={ov.error ? 'empty' : 'loading'}>{ov.error || '加载中…'}</div>}
        <div className="sup-cards" style={{ gridTemplateColumns: '1fr' }}>
          {plants.map(p => <div key={p.id} className={'sup-card' + (cur?.id === p.id ? ' on' : '')} onClick={() => setSel(p.id)}>
            <div className="t"><b title={p.name}>{p.name}</b><span className="sup-mute">设计 {fmt(p.capH, 0)} m³/h</span></div>
            <div className="sup-gauge"><i style={{ width: Math.min(100, p.peakRate) + '%', background: `linear-gradient(90deg,#2fb4ff,${supLoadColor(p.peakRate)})` }} /></div>
            <div className="d">高峰 <b className="num" style={{ color: supLoadColor(p.peakRate) }}>{fmt(p.peak, 0)}</b> @{p.peakAt}（{fmt(p.peakRate, 0)}%）· 泵 {p.pumpsOn}/{p.pumps} · 清水池 {fmt(p.tank, 0)}%</div>
            <div className="d">出厂 {fmt(p.press, 3)} MPa · 最不利 <span style={{ color: p.minPress < 0.28 ? '#ff4d4f' : undefined }}>{fmt(p.minPress, 3)}</span> {p.minPressDma} {p.minPressAt}</div>
          </div>)}
        </div>
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="全域出水：近 24h 实际 + 未来 24h 需水预测" style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }}>
        {totalO ? <Chart option={totalO} /> : <div className={ov.error ? 'empty' : 'loading'}>{ov.error || '加载中…'}</div>}
      </Panel>
      <Panel title={cur ? `${cur.name} · 实际与预测` : '水厂实际与预测'} style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }}
        ext={cur && <span className="sup-ext">预测高峰 {cur.peakAt} · {fmt(cur.peak, 0)} m³/h</span>}>
        {plantO ? <Chart option={plantO} /> : <div className="loading">加载中…</div>}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="AI 调度建议" style={{ flex: 1.05 }} ext={<span className="sup-ext">{d ? `${d.suggestions.length} 条 · 生成指令需人工审核` : ''}</span>}>
        {!d ? <div className="loading">研判中…</div> : !d.suggestions.length ? <div className="empty">供需平衡，暂无调度建议</div>
          : d.suggestions.map((s, i) => <div key={i} style={{ marginBottom: 8 }}><SupAi ai={s} level={s.level}>
            <div className="ops">
              {caps.dispCreate
                ? <button className="btn sup-sm" disabled={busy || drafted[i]} onClick={() => draft(s, i)}>{drafted[i] ? '已起草' : '生成调度指令草稿'}</button>
                : <span className="sup-hint">当前角色（{perm.levelName}）不可起草，需区域级及以上</span>}
              <span className="sup-mute">{s.targets.map(t => t.name).join('、')}</span>
            </div>
          </SupAi></div>)}
      </Panel>
      <Panel title="调度指令" style={{ flex: 1 }}
        ext={<SupSeg value={st} onChange={v => { setSt(v); setPage(1) }} options={[['', '全部'], ['draft', '待审核'], ['issued', '已下发'], ['executing', '执行中'], ['done', '已完成']]} />}>
        {orders.error && <div className="empty">{orders.error}</div>}
        <div className="sup-tb"><DataTable columns={cols} rows={orders.data?.list} /></div>
        {orders.data && <Pager page={page} size={6} total={orders.data.total} onChange={setPage} />}
      </Panel>
    </div>
  </div>
}
