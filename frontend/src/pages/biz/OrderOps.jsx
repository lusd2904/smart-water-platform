// T22-3 工单任务组新增两页（业务系统浅色版），由 Order.jsx 按 sub 分发：
//   leak     漏损工单：驾驶舱「供水 › 管网漏损」AI 研判发起，业务端确认/驳回/抢修/修复（order.leak.handle）与核销（order.leak.verify，核销扣减分区漏失）
//   dispatch 调度指令台账：合并供水调度与排水一体化调度指令，业务端驳回（order.dispatch.edit）与下达/执行/完成（order.dispatch.exec）
// 指令起草、漏损研判仍在驾驶舱；接口走 /api/biz/order/*，数据按 PlantIDs 过滤。
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field, Input, Area, Select, PlantSelect, Search, Steps, BizChart,
  toast, fmtN, fmtT, BizIcon } from './kit'
import { OrderScopedStyles, OrderTimeline, buildBarDistOption } from './OrderProHelper'

const SIZE = 20
const ts = t => { if (!t) return '--'; const d = new Date(t); return isNaN(d) || d.getFullYear() < 1971 ? '--' : fmtT(t) }
const STag = ({ map, s }) => <Tag c={map[s]?.[0] || 'gray'}>{map[s]?.[1] || s || '--'}</Tag>

// ================================================================ 漏损工单
const LEAK_ST = { pending: ['orange', '待确认'], confirmed: ['blue', '已确认'], repairing: ['purple', '抢修中'], done: ['green', '已修复·待核销'], closed: ['gray', '已核销'], rejected: ['red', '已驳回'] }
const LEAK_NEXT = {
  pending: [['confirmed', '确认', 'order.leak.handle', 'pri'], ['rejected', '驳回', 'order.leak.handle', 'danger']],
  confirmed: [['repairing', '开始抢修', 'order.leak.handle', 'pri']],
  repairing: [['done', '修复完成', 'order.leak.handle', 'ok']],
  done: [['closed', '核销', 'order.leak.verify', 'ok']],
}
const LEAK_KINDS = ['明漏', '暗漏', '爆管', '表计异常']
const KIND_C = { 爆管: 'red', 明漏: 'orange', 暗漏: 'blue', 表计异常: 'purple' }
const LEAK_TABS = [['open', '在办'], ['pending', '待确认'], ['confirmed', '已确认'], ['repairing', '抢修中'], ['done', '待核销'], ['closed', '已核销'], ['rejected', '已驳回'], ['all', '全部']]
const LEAK_STEP_IDX = { pending: 0, confirmed: 1, repairing: 2, done: 3, closed: 4, rejected: 0 }

function buildLeakTimeline(o) {
  const items = [{
    key: 'create',
    title: 'AI 研判 / 发起漏损抢修单',
    transition: '待确认',
    actor: o.finder || '系统研判',
    meta: [o.source, o.dmaName, o.loss != null ? `估算漏失 ${fmtN(o.loss, 1)} m³/h` : ''].filter(Boolean).join(' · '),
    at: o.createdAt,
    tone: 'info',
  }]
  const stageIdx = LEAK_STEP_IDX[o.status] ?? 0
  if (o.status === 'rejected') {
    items.push({
      key: 'rejected',
      title: '工单驳回',
      transition: '已驳回',
      actor: o.lastBy || o.handler || '--',
      opinion: o.remark || '',
      at: o.lastAt || o.updatedAt,
      tone: 'danger',
      highlight: true,
    })
    return items
  }
  if (stageIdx >= 1) {
    items.push({
      key: 'confirmed',
      title: '现场核实确认',
      transition: '待确认 → 已确认',
      actor: o.handler || o.lastBy || '--',
      at: o.confirmedAt || (stageIdx === 1 ? o.lastAt : undefined),
      tone: 'info',
    })
  }
  if (stageIdx >= 2) {
    items.push({
      key: 'repairing',
      title: '进场开挖抢修',
      transition: '已确认 → 抢修中',
      actor: o.handler || o.lastBy || '--',
      at: o.repairingAt || (stageIdx === 2 ? o.lastAt : undefined),
      tone: 'warn',
    })
  }
  if (stageIdx >= 3) {
    items.push({
      key: 'done',
      title: '抢修修复完成',
      transition: '抢修中 → 待核销',
      actor: o.lastBy || o.handler || '--',
      opinion: stageIdx === 3 ? o.remark : '',
      at: o.repairedAt || (stageIdx === 3 ? o.lastAt : undefined),
      tone: 'success',
    })
  }
  if (stageIdx >= 4) {
    items.push({
      key: 'closed',
      title: '复测核销 · 扣减分区漏失',
      transition: '待核销 → 已核销',
      actor: o.lastBy || '--',
      opinion: o.remark || '',
      at: o.closedAt || o.lastAt,
      tone: 'success',
    })
  }
  return items
}

export function Leak() {
  const { can } = useBiz()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  // 缺省为「在办」；「全部」在 URL 里记为 status=all
  const st0 = qs('status') || 'open', kind = qs('kind'), kw = qs('kw'), plantId = qs('plantId'), id = qs('id')
  const [page, setPage] = useState(1)
  const [modalAction, setModalAction] = useState(null)
  const list = useLoad(() => biz.get('/order/leaks', { status: st0 === 'all' ? '' : st0, kind, kw, plantId, page, size: SIZE }), [st0, kind, kw, plantId, page])
  const [run, busy] = useAct()
  const d = list.data
  const cnt = {}; (d?.status || []).forEach(x => { cnt[x.k] = x.n })
  const open = ['pending', 'confirmed', 'repairing', 'done'].reduce((a, k) => a + (cnt[k] || 0), 0)
  const pick = p => { setPage(1); setQs(p) }
  const sel = d?.list?.find(o => o.id === Number(id))

  const statusChartOpt = useMemo(() => {
    if (!d) return null
    return buildBarDistOption({
      items: [
        { name: '待确认', value: cnt.pending || 0, color: '#f59e0b' },
        { name: '已确认', value: cnt.confirmed || 0, color: '#1677ff' },
        { name: '抢修中', value: cnt.repairing || 0, color: '#8b5cf6' },
        { name: '待核销', value: cnt.done || 0, color: '#10b981' },
        { name: '已核销', value: cnt.closed || 0, color: '#64748b' },
        { name: '已驳回', value: cnt.rejected || 0, color: '#ef4444' },
      ],
    })
  }, [d, cnt.pending, cnt.confirmed, cnt.repairing, cnt.done, cnt.closed, cnt.rejected])

  const kindChartOpt = useMemo(() => {
    const rows = d?.list || []
    if (!rows.length) return null
    const map = {}
    LEAK_KINDS.forEach(k => { map[k] = 0 })
    rows.forEach(r => { map[r.kind] = (map[r.kind] || 0) + 1 })
    const palette = { 爆管: '#ef4444', 明漏: '#f59e0b', 暗漏: '#1677ff', 表计异常: '#8b5cf6' }
    return buildBarDistOption({
      horizontal: true,
      items: Object.entries(map).map(([name, value]) => ({ name, value, color: palette[name] || '#0ea5e9' })),
    })
  }, [d?.list])

  const submitMove = (o, to, remark) => {
    run(() => biz.post(`/order/leaks/${o.id}/status`, { status: to, remark }), `${o.code} → ${LEAK_ST[to][1]}${to === 'closed' ? '，分区漏失流量已扣减' : ''}`)
      .then(x => { if (x) { setModalAction(null); list.reload() } })
  }

  const move = (o, to, name) => {
    if (to === 'rejected' || to === 'closed' || to === 'done') {
      setModalAction({ o, to, name })
      return
    }
    submitMove(o, to, '')
  }
  const ops = o => (LEAK_NEXT[o.status] || []).filter(x => can(x[2]))

  return <>
    <OrderScopedStyles />
    <div className="biz-stats">
      <Stat k="在办工单" v={d ? open : null} unit="单" color={open ? '#d97706' : undefined} onClick={() => pick({ status: 'open' })} />
      <Stat k="待确认" v={d ? cnt.pending || 0 : null} unit="单" onClick={() => pick({ status: 'pending' })} />
      <Stat k="抢修中" v={d ? cnt.repairing || 0 : null} unit="单" onClick={() => pick({ status: 'repairing' })} />
      <Stat k="已修复待核销" v={d ? cnt.done || 0 : null} unit="单" color="#16a34a" onClick={() => pick({ status: 'done' })} />
      <Stat k="已核销" v={d ? cnt.closed || 0 : null} unit="单" onClick={() => pick({ status: 'closed' })} />
    </div>
    {d && (
      <div className="bo-charts">
        <div className="bo-chart-box">
          <div className="bo-chart-hd"><span>漏损抢修闭环分布</span><span className="bo-chart-sub">待确认 → 抢修 → 修复 → 核销</span></div>
          <BizChart option={statusChartOpt} height={150} />
        </div>
        <div className="bo-chart-box">
          <div className="bo-chart-hd"><span>当前页漏损类型构成</span><span className="bo-chart-sub">按明漏 / 暗漏 / 爆管 / 表计</span></div>
          <BizChart option={kindChartOpt} height={150} />
        </div>
      </div>
    )}
    <Tabs value={st0} onChange={v => pick({ status: v })} items={LEAK_TABS.map(([k, n]) => ({ k, n, c: k === 'open' ? open : k && k !== 'closed' && k !== 'rejected' ? cnt[k] : undefined }))} />
    <Card flush title="漏损工单" ext={<>
      <PlantSelect plants={plants} value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={kind} onChange={v => pick({ kind: v })} all="全部类型" options={LEAK_KINDS} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="工单号/分区/位置" />
      <Btn sm onClick={list.reload}>刷新</Btn>
    </>}>
      {!d ? <Loading st={list} /> : <div className="bo-table-fit">
        <Table rows={d.list} selected={Number(id)} onRow={o => setQs({ id: o.id })} columns={[
          { k: 'code', t: '工单号', w: 126 },
          { k: 'plantName', t: '厂站', w: 110 },
          { k: 'dmaName', t: '分区 / 位置', r: o => <><div className="bo-ell" title={o.dmaName}><b>{o.dmaName}</b></div><div className="biz-muted bo-ell" style={{ fontSize: 12 }} title={o.location || ''}>{o.location || '--'}</div></> },
          { k: 'kind', t: '类型', w: 82, r: o => <Tag c={KIND_C[o.kind] || 'gray'}>{o.kind}</Tag> },
          { k: 'loss', t: '漏失 m³/h', w: 94, num: true, r: o => fmtN(o.loss, 1) },
          { k: 'source', t: '发现方式', w: 92 },
          { k: 'status', t: '状态', w: 118, r: o => <STag map={LEAK_ST} s={o.status} /> },
          { k: 'lastAt', t: '最近处理', w: 132, r: o => o.lastBy ? <>{o.lastBy}<div className="biz-muted" style={{ fontSize: 12 }}>{ts(o.lastAt)}</div></> : <span className="biz-muted">{ts(o.createdAt)}</span> },
          { k: 'op', t: '操作', w: 136, r: o => <span style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }} onClick={e => e.stopPropagation()}>
            {ops(o).map(([to, n, , kd]) => <Btn key={to} sm kind={kd} disabled={busy} onClick={() => move(o, to, n)}>{n}</Btn>)}</span> },
        ]} />
        <Pager page={page} size={SIZE} total={d.total} onChange={setPage} />
      </div>}
    </Card>
    <div className="biz-muted">漏损研判与发起工单在驾驶舱「供水 › 管网漏损」进行（夜间最小流量 AI 研判） <a href="/supply/leak">进入驾驶舱<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a></div>
    {sel && <Drawer title={`漏损工单 ${sel.code}`} sub={`${sel.plantName || '--'} · ${sel.dmaName}`} onClose={() => setQs({ id: '' })} width={640}
      footer={ops(sel).length ? ops(sel).map(([to, n, , kd]) => <Btn key={to} kind={kd} disabled={busy} onClick={() => move(sel, to, n)}>{n}</Btn>) : null}>
      {sel.status === 'rejected'
        ? <div className="biz-alert biz-err">该漏损工单已驳回{sel.remark ? `：${sel.remark}` : ''}</div>
        : <Steps
            cur={LEAK_STEP_IDX[sel.status] ?? 0}
            finished={sel.status === 'closed'}
            items={[
              { n: 'AI 研判发起', sub: ts(sel.createdAt) },
              { n: '人工确认', sub: sel.handler || '待确认' },
              { n: '现场抢修', sub: sel.status === 'repairing' ? '进行中' : (LEAK_STEP_IDX[sel.status] > 2 ? '已完成' : '待开展') },
              { n: '修复待核销', sub: LEAK_STEP_IDX[sel.status] >= 3 ? '已修复' : '待修复' },
              { n: '核销扣减', sub: sel.status === 'closed' ? '已扣减漏失' : '待核销' },
            ]}
          />}
      <dl className="biz-desc">
        <div><dt>状态</dt><dd><STag map={LEAK_ST} s={sel.status} /></dd></div><div><dt>类型</dt><dd><Tag c={KIND_C[sel.kind] || 'gray'}>{sel.kind}</Tag></dd></div>
        <div><dt>厂站</dt><dd>{sel.plantName || '--'}</dd></div><div><dt>DMA 分区</dt><dd>{sel.dmaName}</dd></div>
        <div><dt>估算漏失</dt><dd>{fmtN(sel.loss, 1)} m³/h</dd></div><div><dt>发现方式</dt><dd>{sel.source || '--'}</dd></div>
        <div><dt>发现人</dt><dd>{sel.finder || '--'}</dd></div><div><dt>处理人</dt><dd>{sel.handler || '--'}</dd></div>
        <div><dt>发起时间</dt><dd>{ts(sel.createdAt)}</dd></div><div><dt>最近处理</dt><dd>{sel.lastBy ? `${sel.lastBy} · ${ts(sel.lastAt)}` : '--'}</dd></div>
        <div className="biz-full"><dt>位置</dt><dd>{sel.location || '--'}</dd></div>
        <div className="biz-full"><dt>备注</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{sel.remark || '--'}</dd></div>
      </dl>
      <h4 style={{ margin: '12px 0 10px' }}>状态流转时间线</h4>
      <OrderTimeline items={buildLeakTimeline(sel)} />
      {!ops(sel).length && !['closed', 'rejected'].includes(sel.status) && <div className="biz-alert" style={{ marginTop: 12 }}>当前状态下你没有可执行的操作。</div>}
    </Drawer>}
    {modalAction && (
      <LeakActionModal
        info={modalAction}
        busy={busy}
        onClose={() => setModalAction(null)}
        onSubmit={remark => submitMove(modalAction.o, modalAction.to, remark)}
      />
    )}
  </>
}

function LeakActionModal({ info, busy, onClose, onSubmit }) {
  const { o, to, name } = info
  const required = to === 'rejected'
  const [remark, setRemark] = useState('')
  const [err, setErr] = useState('')
  const len = [...remark.trim()].length
  const placeholder = to === 'rejected'
    ? '请输入驳回原因（必填，≤200 字）'
    : to === 'closed'
      ? '核销说明，可空（核销后扣减分区漏失流量，≤200 字）'
      : '修复情况与止水复压结果，可空（≤200 字）'
  const validate = val => {
    const t = val.trim()
    if (required && !t) return '驳回原因不能为空'
    if ([...t].length > 200) return '说明不能超过 200 字'
    return ''
  }
  const submit = () => {
    const msg = validate(remark)
    setErr(msg)
    if (msg) return
    onSubmit(remark.trim())
  }
  return (
    <Modal title={`${name} · ${o.code}`} width={500} onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind={required ? 'danger' : 'pri'} disabled={busy} onClick={submit}>{name}</Btn>
    </>}>
      {to === 'closed' && <div className="biz-alert" style={{ marginBottom: 10 }}>核销后系统将扣减对应 DMA 分区的估算漏失流量并完结本抢修单。</div>}
      {err && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>{err}</div>}
      <div className="biz-form biz-one">
        <Field label={required ? '驳回原因' : '处理说明'} req={required} hint={err ? <span className="bo-field-err">{err}</span> : undefined}>
          <Area rows={4} value={remark} onChange={v => { setRemark(v); if (err) setErr(validate(v)) }} placeholder={placeholder} />
          <div className={'bo-count' + (len > 200 ? ' over' : '')}>{len} / 200</div>
        </Field>
      </div>
    </Modal>
  )
}

// ================================================================ 调度指令台账
const DISP_ST = { draft: ['gray', '草稿·待下达'], issued: ['blue', '已下达'], executing: ['orange', '执行中'], done: ['green', '已完成'], rejected: ['red', '已驳回'] }
const DISP_NEXT = {
  draft: [['issued', '下发设备', 'order.dispatch.exec', 'pri'], ['rejected', '驳回', 'order.dispatch.edit', 'danger']],
  issued: [['executing', '开始执行', 'order.dispatch.exec', 'pri']],
  executing: [['done', '执行完成', 'order.dispatch.exec', 'ok']],
}
const SRC = { supply: ['blue', '供水调度'], drainage: ['purple', '排水调度'] }
const CMD_SOURCE = { manual: '人工确认', device: '设备回执', simulated: '模拟回执', system: '超时判定' }
const DISP_TABS = [['', '全部'], ['draft', '待下达'], ['issued', '已下达'], ['executing', '执行中'], ['done', '已完成'], ['rejected', '已驳回']]
const DISP_STEP_IDX = { draft: 0, issued: 1, executing: 2, done: 3, rejected: 0 }

export function Dispatch() {
  const { can } = useBiz()
  const plants = usePlants()
  const commandChannel = useLoad(() => biz.get('/order/dispatch/command-channel'), [])
  const [qs, setQs] = useQS()
  const status = qs('status'), source = qs('source'), kw = qs('kw'), plantId = qs('plantId'), key = qs('id')
  const [page, setPage] = useState(1)
  const [showReviews, setShowReviews] = useState(false)
  const [reviewPage, setReviewPage] = useState(1)
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [issueDlg, setIssueDlg] = useState(null)
  const [statusDlg, setStatusDlg] = useState(null)
  const reviews = useLoad(() => biz.get('/order/dispatch/reviews', { source, plantId, from, to, page: reviewPage, size: SIZE }), [source, plantId, from, to, reviewPage])
  const list = useLoad(() => biz.get('/order/dispatch', { status, source, kw, plantId, page, size: SIZE }), [status, source, kw, plantId, page])
  const [run, busy] = useAct()
  const d = list.data, cnt = d?.status || {}
  const all = Object.values(cnt).reduce((a, b) => a + b, 0)
  const pick = p => { setPage(1); setQs(p) }
  const rk = o => `${o.source}-${o.id}`
  // 供水与排水两表 id 可能重复，行主键用 source-id
  const rows = (d?.list || []).map(o => ({ ...o, _k: rk(o) }))
  const reviewRows = (reviews.data?.list || []).map(o => ({ ...o, _k: rk(o) }))
  const sel = rows.find(o => o._k === key) || reviewRows.find(o => o._k === key)
  const review = useLoad(() => sel ? biz.get('/order/dispatch/' + sel.source + '/' + sel.id + '/review') : Promise.resolve(null), [sel?._k])
  const commandLog = useLoad(() => sel ? biz.get(`/order/dispatch/${sel.source}/${sel.id}/commands`) : Promise.resolve({ events: [] }), [sel?._k])
  const ops = o => (DISP_NEXT[o.status] || []).filter(x => can(x[2]))
  const dateRangeInvalid = Boolean(from && to && from > to)

  const dispStatusOpt = useMemo(() => {
    if (!d) return null
    return buildBarDistOption({
      items: [
        { name: '待下达', value: cnt.draft || 0, color: '#64748b' },
        { name: '已下达', value: cnt.issued || 0, color: '#1677ff' },
        { name: '执行中', value: cnt.executing || 0, color: '#f59e0b' },
        { name: '已完成', value: cnt.done || 0, color: '#10b981' },
        { name: '已驳回', value: cnt.rejected || 0, color: '#ef4444' },
      ],
    })
  }, [d, cnt.draft, cnt.issued, cnt.executing, cnt.done, cnt.rejected])

  const dispSourceOpt = useMemo(() => {
    if (!rows.length) return null
    const supN = rows.filter(r => r.source === 'supply').length
    const drnN = rows.filter(r => r.source === 'drainage').length
    return buildBarDistOption({
      horizontal: true,
      items: [
        { name: '供水调度', value: supN, color: '#1677ff' },
        { name: '排水调度', value: drnN, color: '#8b5cf6' },
      ],
    })
  }, [rows])

  const move = async (o, toStatus, name) => {
    if (toStatus === 'issued') {
      let mode
      try { mode = await biz.get('/order/dispatch/command-channel') }
      catch (e) { toast.err(e.message || '无法读取命令通道状态'); return }
      if (mode?.available !== true) return toast.err('命令通道未启用或尚未连接，当前不能下发')
      setIssueDlg({ o, simulated: mode?.simulated === true })
      return
    }
    if (toStatus === 'rejected' || toStatus === 'executing' || toStatus === 'done') {
      setStatusDlg({ o, to: toStatus, name })
      return
    }
    run(() => biz.post(`/order/dispatch/${o.source}/${o.id}/status`, { status: toStatus }), `${o.code} → ${DISP_ST[toStatus][1]}`)
      .then(x => { if (x) { list.reload(); commandLog.reload(); review.reload(); reviews.reload() } })
  }

  const submitIssue = ({ o, simulated, pointCode, remark }) => {
    const modeText = simulated ? '当前为演示模式，将生成模拟回执，不会连接真实设备。' : '命令将经 MQTT 发布到目标设备，并等待设备回执。'
    if (!window.confirm(`确认下发调度指令？\n${o.code} · ${o.targetName}\n${o.command}\n控制点：${pointCode}\n${modeText}`)) return
    run(() => biz.post(`/order/dispatch/${o.source}/${o.id}/command`, { pointCode, action: 'dispatch', parameters: { commandText: o.command }, remark }), `${o.code} → ${simulated ? '模拟命令' : '设备命令'}已提交`)
      .then(x => {
        if (x) {
          setIssueDlg(null)
          list.reload(); commandLog.reload(); review.reload(); reviews.reload()
          if (simulated) window.setTimeout(commandLog.reload, 1500)
        }
      })
  }

  const submitStatus = ({ o, to: toStatus, text }) => {
    const feedback = toStatus === 'rejected' ? { reason: text, remark: text } : { note: text }
    run(() => biz.post(`/order/dispatch/${o.source}/${o.id}/status`, { status: toStatus, ...feedback }), `${o.code} → ${DISP_ST[toStatus][1]}`)
      .then(x => { if (x) { setStatusDlg(null); list.reload(); commandLog.reload(); review.reload(); reviews.reload() } })
  }

  const refresh = () => { list.reload(); commandChannel.reload(); commandLog.reload(); review.reload(); reviews.reload() }
  const archive = () => run(() => biz.post('/order/dispatch/' + sel.source + '/' + sel.id + '/archive', {}), '复盘已归档').then(x => { if (x) { review.reload(); reviews.reload() } })

  const commandTimelineItems = useMemo(() => (commandLog.data?.events || []).map((event, i) => ({
    key: `${event.commandId || 'manual'}-${event.event}-${i}`,
    title: event.label || CMD_SOURCE[event.source] || '调度事件',
    transition: event.status || '--',
    badge: CMD_SOURCE[event.source],
    badgeColor: event.source === 'device' ? 'green' : event.source === 'simulated' ? 'blue' : event.source === 'system' ? 'red' : 'gray',
    at: event.at,
    opinion: event.note || '',
    tone: event.source === 'system' || event.status === 'rejected' || event.status === 'failed' ? 'danger'
      : event.status === 'done' || event.status === 'acked' ? 'success' : 'info',
  })), [commandLog.data])

  const reviewTimelineItems = useMemo(() => (review.data?.events || []).map(event => ({
    key: event.id,
    title: `${CMD_SOURCE[event.eventSource] || event.eventSource}`,
    transition: DISP_ST[event.status]?.[1] || event.status,
    actor: event.actorName || '--',
    at: event.occurredAt,
    opinion: [event.remark && `备注：${event.remark}`, event.reason && `驳回原因：${event.reason}`, event.note && event.note !== event.remark && `反馈：${event.note}`].filter(Boolean).join('\n'),
    tone: event.status === 'rejected' ? 'danger' : event.status === 'done' ? 'success' : event.status === 'executing' ? 'warn' : 'info',
    highlight: event.status === 'rejected',
  })), [review.data])

  return <>
    <OrderScopedStyles />
    <div style={{ display: 'flex', gap: 8, marginBottom: 12 }}>
      <Btn kind={showReviews ? '' : 'pri'} onClick={() => setShowReviews(false)}>指令台账</Btn>
      <Btn kind={showReviews ? 'pri' : ''} onClick={() => { setShowReviews(true); reviews.reload() }}>场次复盘</Btn>
      <Btn onClick={refresh}>刷新通道与记录</Btn>
    </div>
    {showReviews && <Card flush title="场次复盘 · 已保存的调度事件" ext={<>
      <Select value={source} onChange={v => { setReviewPage(1); pick({ source: v }) }} all="供水 + 排水" options={[{ v: 'supply', n: '供水调度' }, { v: 'drainage', n: '排水调度' }]} />
      <PlantSelect plants={plants} value={plantId} onChange={v => { setReviewPage(1); pick({ plantId: v }) }} />
      <label>起始 <input aria-label="复盘起始日期" type="date" value={from} onChange={e => { setFrom(e.target.value); setReviewPage(1) }} /></label>
      <label>截至 <input aria-label="复盘截至日期" type="date" value={to} onChange={e => { setTo(e.target.value); setReviewPage(1) }} /></label>
    </>}>
      {dateRangeInvalid && <div className="biz-alert biz-err" style={{ margin: '10px 16px 0' }}>起始日期不能晚于截至日期，请调整复盘筛选区间。</div>}
      {!reviews.data ? <Loading st={reviews} /> : <div className="bo-table-fit">
        <Table rows={reviewRows} rowKey="_k" onRow={o => setQs({ id: o._k })} columns={[
          { k: 'code', t: '指令号', w: 136 }, { k: 'plantName', t: '厂站', w: 120 }, { k: 'targetName', t: '对象' },
          { k: 'status', t: '状态', w: 108, r: o => <STag map={DISP_ST} s={o.status} /> },
          { k: 'commandStatus', t: '命令状态', w: 110, r: o => o.commandStatus || '--' },
          { k: 'executionAt', t: '开始执行', w: 142, r: o => ts(o.executionAt) },
          { k: 'archivedAt', t: '归档时间', w: 142, r: o => o.archivedAt ? ts(o.archivedAt) : '待归档' },
        ]} />
        <Pager page={reviewPage} size={SIZE} total={reviews.data.total} onChange={setReviewPage} />
      </div>}
      {reviews.error && <div className="biz-alert">复盘读取失败：{reviews.error}</div>}
    </Card>}
    {!showReviews && <>
    <div className="biz-stats">
      <Stat k="指令总数" v={d ? all : null} unit="条" onClick={() => pick({ status: '' })} />
      <Stat k="待下达" v={d ? cnt.draft || 0 : null} unit="条" color={cnt.draft ? '#d97706' : undefined} onClick={() => pick({ status: 'draft' })} />
      <Stat k="已下达" v={d ? cnt.issued || 0 : null} unit="条" onClick={() => pick({ status: 'issued' })} />
      <Stat k="执行中" v={d ? cnt.executing || 0 : null} unit="条" onClick={() => pick({ status: 'executing' })} />
      <Stat k="已完成" v={d ? cnt.done || 0 : null} unit="条" color="#16a34a" onClick={() => pick({ status: 'done' })} />
    </div>
    {d && (
      <div className="bo-charts">
        <div className="bo-chart-box">
          <div className="bo-chart-hd"><span>调度指令状态分布</span><span className="bo-chart-sub">草稿 → 下达 → 执行 → 完成</span></div>
          <BizChart option={dispStatusOpt} height={150} />
        </div>
        <div className="bo-chart-box">
          <div className="bo-chart-hd"><span>当前页调度来源占比</span><span className="bo-chart-sub">供水调度 vs 排水一体化调度</span></div>
          <BizChart option={dispSourceOpt} height={150} />
        </div>
      </div>
    )}
    <Tabs value={status} onChange={v => pick({ status: v })} items={DISP_TABS.map(([k, n]) => ({ k, n, c: k === 'draft' ? cnt.draft : undefined }))} />
    <Card flush title="调度指令台账" ext={<>
      <Select value={source} onChange={v => pick({ source: v })} all="供水 + 排水" options={[{ v: 'supply', n: '供水调度' }, { v: 'drainage', n: '排水调度' }]} />
      <PlantSelect plants={plants} value={plantId} onChange={v => pick({ plantId: v })} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="指令号/对象/指令内容" />
      <Btn sm onClick={refresh}>刷新</Btn>
    </>}>
      {!d ? <Loading st={list} /> : <div className="bo-table-fit">
        <Table rows={rows} rowKey="_k" selected={key} onRow={o => setQs({ id: o._k })} columns={[
          { k: 'code', t: '指令号', w: 128 },
          { k: 'source', t: '来源', w: 90, r: o => <STag map={SRC} s={o.source} /> },
          { k: 'plantName', t: '厂站', w: 110 },
          { k: 'targetName', t: '调度对象', w: 132, r: o => <><div className="bo-ell" title={o.targetName}><b>{o.targetName}</b></div><div className="biz-muted bo-ell" style={{ fontSize: 12 }}>{o.targetType}</div></> },
          { k: 'command', t: '指令内容', r: o => <>{o.fromAi && <Tag c="purple">AI</Tag>} {o.command}</> },
          { k: 'status', t: '状态', w: 102, r: o => <STag map={DISP_ST} s={o.status} /> },
          { k: 'createdAt', t: '起草时间', w: 132, r: o => ts(o.createdAt) },
          { k: 'op', t: '操作', w: 136, r: o => <span style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }} onClick={e => e.stopPropagation()}>
            {ops(o).map(([toStatus, n, , kd]) => <Btn key={toStatus} sm kind={kd} disabled={busy || (toStatus === 'issued' && commandChannel.data?.available !== true)} title={toStatus === 'issued' && commandChannel.data?.available !== true ? '命令通道未启用或尚未连接' : undefined} onClick={() => move(o, toStatus, n)}>{n}</Btn>)}</span> },
        ]} />
        <Pager page={page} size={SIZE} total={Math.min(d.total, 2000)} onChange={setPage} />
      </div>}
    </Card>
    <div className="biz-muted">命令通道：{commandChannel.loading ? '读取中' : commandChannel.data?.simulated ? '显式模拟模式' : commandChannel.data?.available ? '设备通道已连接' : '未启用或未连接'}；未启用时无法下发。指令由驾驶舱 AI 调度建议生成草稿：<a href="/supply/dispatch">供水调度<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a> <a href="/drainage/dispatch">排水一体化调度<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a>；台账最多翻到第 2000 条，更早的请按条件筛选。</div>
    </>}
    {sel && <Drawer title={`调度指令 ${sel.code}`} sub={`${sel.plantName || '--'} · ${sel.targetName}`} onClose={() => setQs({ id: '' })} width={640}
      footer={ops(sel).length ? ops(sel).map(([toStatus, n, , kd]) => <Btn key={toStatus} kind={kd} disabled={busy || (toStatus === 'issued' && commandChannel.data?.available !== true)} title={toStatus === 'issued' && commandChannel.data?.available !== true ? '命令通道未启用或尚未连接' : undefined} onClick={() => move(sel, toStatus, n)}>{n}</Btn>) : null}>
      {sel.status === 'rejected'
        ? <div className="biz-alert biz-err">该调度指令已被驳回</div>
        : <Steps
            cur={DISP_STEP_IDX[sel.status] ?? 0}
            finished={sel.status === 'done'}
            items={[
              { n: '草稿·待下达', sub: ts(sel.createdAt) },
              { n: '已下达设备', sub: commandLog.data?.command?.status || (DISP_STEP_IDX[sel.status] >= 1 ? '已发送' : '待下发') },
              { n: '执行中', sub: sel.executor || '待执行' },
              { n: '已完成', sub: sel.status === 'done' ? ts(sel.updatedAt) : '待完成' },
            ]}
          />}
      <dl className="biz-desc">
        <div><dt>状态</dt><dd><STag map={DISP_ST} s={sel.status} /></dd></div><div><dt>来源</dt><dd><STag map={SRC} s={sel.source} /> {sel.fromAi && <Tag c="purple">AI 建议</Tag>}</dd></div>
        <div><dt>厂站</dt><dd>{sel.plantName || '--'}</dd></div><div><dt>调度对象</dt><dd>{sel.targetName}（{sel.targetType || '--'}）</dd></div>
        <div><dt>起草人</dt><dd>{sel.issuer || '--'}</dd></div><div><dt>审核人</dt><dd>{sel.approver || '--'}</dd></div>
        <div><dt>执行人</dt><dd>{sel.executor || '--'}</dd></div><div><dt>更新时间</dt><dd>{ts(sel.updatedAt)}</dd></div>
        <div className="biz-full"><dt>指令内容</dt><dd>{sel.command}</dd></div>
        <div className="biz-full"><dt>调度依据</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{sel.reason || '--'}</dd></div>
      </dl>
      <Card title="命令状态时间线" ext={<Btn sm onClick={commandLog.reload}>刷新时间线</Btn>}>
        {commandLog.loading && !commandLog.data
          ? <span className="biz-muted">读取命令记录…</span>
          : <OrderTimeline items={commandTimelineItems} emptyText="暂无状态事件" />}
        {commandLog.data?.command && <div className="biz-muted" style={{ marginTop: 10, fontSize: 12 }}>
          命令状态：{commandLog.data.command.status} · 命令 ID：{commandLog.data.command.commandId} · 控制点：{commandLog.data.command.pointCode || '--'}
        </div>}
        {commandLog.error && <div className="biz-alert" style={{ marginTop: 8 }}>命令时间线读取失败：{commandLog.error}</div>}
      </Card>
      <Card title="场次反馈与效果复盘" ext={<Btn sm onClick={review.reload}>刷新复盘</Btn>}>
        {!review.data ? <Loading st={review} /> : <>
          <div className="biz-muted" style={{ marginBottom: 10 }}>锚点：{ts(review.data.effects?.anchor)} · {({ executionAt: '开始执行', completedAt: '完成回执代替开始时刻', createdAt: '无执行记录，使用创建时刻对照' })[review.data.effects?.anchorSource]} · 前后各 6 小时</div>
          {reviewTimelineItems.length > 0 && <div style={{ marginBottom: 12 }}><OrderTimeline items={reviewTimelineItems} /></div>}
          <div><strong>COD 负荷（kg/h）</strong></div>
          <div className="biz-muted" style={{ marginBottom: 6 }}>{review.data.effects?.codLoad?.note}</div>
          <div className="bo-table-fit">
            <Table rows={['before', 'after'].map(phase => ({ phase, ...(review.data.effects?.codLoad?.[phase] || {}) }))} rowKey="phase" columns={[
              { k: 'phase', t: '窗口', w: 92, r: o => o.phase === 'before' ? '执行前 6h' : '执行后 6h' },
              { k: 'inKgH', t: '进水负荷', r: o => <T29cmdNumber value={o.inKgH} /> },
              { k: 'outKgH', t: '出水负荷估算', r: o => <T29cmdNumber value={o.outKgH} /> },
              { k: 'removedKgH', t: '削减负荷估算', r: o => <T29cmdNumber value={o.removedKgH} /> },
              { k: 'coverageHours', t: '覆盖小时', w: 78 },
            ]} />
          </div>
          <div style={{ marginTop: 12 }}><strong>易涝点平均水深（cm）</strong></div>
          <div className="biz-muted" style={{ marginBottom: 6 }}>{review.data.effects?.waterDepth?.note}</div>
          <div className="bo-table-fit">
            <Table rows={review.data.effects?.waterDepth?.points || []} rowKey="pointId" columns={[
              { k: 'name', t: '点位' }, { k: 'before', t: '前 6h', r: o => <T29cmdNumber value={o.before} /> },
              { k: 'after', t: '后 6h', r: o => <T29cmdNumber value={o.after} /> },
              { k: 'changeCm', t: '后减前', r: o => <T29cmdNumber value={o.changeCm} /> },
              { k: 'current', t: '当前观测', r: o => <T29cmdNumber value={o.current} /> },
            ]} />
          </div>
          <div className="biz-muted" style={{ marginTop: 8 }}>估算、演示种子和缺测不作为实测告警或考核；归档会固定当前效果快照，完成场次须等待后 6 小时窗口结束。</div>
          {review.data.archivedAt ? <div style={{ marginTop: 6 }}>已归档：{ts(review.data.archivedAt)}</div> : can('order.dispatch.exec') && ['done', 'rejected'].includes(sel.status) && <Btn disabled={busy} style={{ marginTop: 8 }} onClick={archive}>归档复盘</Btn>}
        </>}
        {review.error && <div className="biz-alert">复盘读取失败：{review.error}</div>}
      </Card>
      {!ops(sel).length && !['done', 'rejected'].includes(sel.status) && <div className="biz-alert">当前状态下你没有可执行的操作。</div>}
    </Drawer>}
    {issueDlg && (
      <DispatchIssueModal
        info={issueDlg}
        busy={busy}
        onClose={() => setIssueDlg(null)}
        onSubmit={submitIssue}
      />
    )}
    {statusDlg && (
      <DispatchStatusModal
        info={statusDlg}
        busy={busy}
        onClose={() => setStatusDlg(null)}
        onSubmit={submitStatus}
      />
    )}
  </>
}

function DispatchIssueModal({ info, busy, onClose, onSubmit }) {
  const { o, simulated } = info
  const [pointCode, setPointCode] = useState(simulated ? 'dispatch' : '')
  const [remark, setRemark] = useState('')
  const [errors, setErrors] = useState({})
  const remarkLen = [...remark.trim()].length
  const validate = (nextPoint = pointCode, nextRemark = remark) => {
    const e = {}
    if (!simulated) {
      const p = nextPoint.trim()
      if (!p) e.pointCode = '请输入设备控制点代码'
      else if (!/^[A-Za-z0-9_.:-]{1,64}$/.test(p)) e.pointCode = '控制点代码仅支持 1~64 位字母、数字及 _ . : -'
    }
    if ([...nextRemark.trim()].length > 500) e.remark = '下达备注不能超过 500 字'
    return e
  }
  const submit = () => {
    const e = validate()
    setErrors(e)
    if (Object.keys(e).length) return
    onSubmit({ o, simulated, pointCode: simulated ? 'dispatch' : pointCode.trim(), remark: remark.trim() })
  }
  return (
    <Modal title={`下发调度指令 · ${o.code}`} width={540} onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind="pri" disabled={busy} onClick={submit}>继续确认</Btn>
    </>}>
      <div className="biz-alert" style={{ marginBottom: 10 }}>
        目标对象：<b>{o.targetName}</b> · 指令：<b>{o.command}</b>
        <div className="biz-muted" style={{ marginTop: 4 }}>{simulated ? '当前为演示模式，提交后将生成模拟回执。' : '命令将经 MQTT 发布到设备控制点并等待设备回执。'}</div>
      </div>
      {Object.values(errors).some(Boolean) && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>请先修正标注的校验错误。</div>}
      <div className="biz-form biz-one">
        {!simulated && (
          <Field label="设备控制点代码" req hint={errors.pointCode ? <span className="bo-field-err">{errors.pointCode}</span> : '示例：pump_01.freq_set 或 valve:open'}>
            <Input bad={!!errors.pointCode} value={pointCode} onChange={v => { setPointCode(v); if (errors.pointCode) setErrors(validate(v, remark)) }} placeholder="输入设备端配置的控制点代码" />
          </Field>
        )}
        <Field label="下达备注" hint={errors.remark ? <span className="bo-field-err">{errors.remark}</span> : '选填，≤500 字，将与命令一起保存'}>
          <Area rows={3} value={remark} onChange={v => { setRemark(v); if (errors.remark) setErrors(validate(pointCode, v)) }} placeholder="调度下达说明或现场注意事项" />
          <div className={'bo-count' + (remarkLen > 500 ? ' over' : '')}>{remarkLen} / 500</div>
        </Field>
      </div>
    </Modal>
  )
}

function DispatchStatusModal({ info, busy, onClose, onSubmit }) {
  const { o, to, name } = info
  const rejected = to === 'rejected'
  const limit = rejected ? 200 : 500
  const [text, setText] = useState('')
  const [err, setErr] = useState('')
  const len = [...text.trim()].length
  const validate = val => {
    const t = val.trim()
    if (rejected && !t) return '请填写驳回原因'
    if ([...t].length > limit) return `${rejected ? '驳回原因' : '执行反馈'}不能超过 ${limit} 字`
    return ''
  }
  const submit = () => {
    const msg = validate(text)
    setErr(msg)
    if (msg) return
    onSubmit({ o, to, text: text.trim() })
  }
  return (
    <Modal title={`${name} · ${o.code}`} width={520} onClose={onClose} footer={<>
      <Btn onClick={onClose}>取消</Btn>
      <Btn kind={rejected ? 'danger' : 'pri'} disabled={busy} onClick={submit}>{name}</Btn>
    </>}>
      <div className="biz-muted" style={{ marginBottom: 10 }}>{o.targetName} — {o.command}</div>
      {err && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>{err}</div>}
      <div className="biz-form biz-one">
        <Field label={rejected ? '驳回原因' : '执行反馈 / 备注'} req={rejected} hint={err ? <span className="bo-field-err">{err}</span> : undefined}>
          <Area rows={4} value={text} onChange={v => { setText(v); if (err) setErr(validate(v)) }} placeholder={rejected ? '驳回原因（必填，≤200 字）' : '执行反馈或备注（选填，≤500 字）'} />
          <div className={'bo-count' + (len > limit ? ' over' : '')}>{len} / {limit}</div>
        </Field>
      </div>
    </Modal>
  )
}

function T29cmdNumber({ value }) {
  const source = ({ measured: '实测', estimated: '估算', seed: '演示种子', missing: '缺测' })[value?.source] || '缺测'
  return <span title={value?.asOf ? ts(value.asOf) : undefined}>{value?.value == null ? '--' : fmtN(value.value, 2)} <small className="biz-muted">{source}{value?.isDemo ? ' · 示意' : ''}</small></span>
}
