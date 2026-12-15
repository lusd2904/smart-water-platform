// T22-3 工单任务组新增两页（业务系统浅色版），由 Order.jsx 按 sub 分发：
//   leak     漏损工单：驾驶舱「供水 › 管网漏损」AI 研判发起，业务端确认/驳回/抢修/修复（order.leak.handle）与核销（order.leak.verify，核销扣减分区漏失）
//   dispatch 调度指令台账：合并供水调度与排水一体化调度指令，业务端驳回（order.dispatch.edit）与下达/执行/完成（order.dispatch.exec）
// 指令起草、漏损研判仍在驾驶舱；接口走 /api/biz/order/*，数据按 PlantIDs 过滤。
import React, { useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Select, PlantSelect, Search,
  askText, toast, fmtN, fmtT, BizIcon } from './kit'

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

export function Leak() {
  const { can } = useBiz()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  // 缺省为「在办」；「全部」在 URL 里记为 status=all
  const st0 = qs('status') || 'open', kind = qs('kind'), kw = qs('kw'), plantId = qs('plantId'), id = qs('id')
  const [page, setPage] = useState(1)
  const list = useLoad(() => biz.get('/order/leaks', { status: st0 === 'all' ? '' : st0, kind, kw, plantId, page, size: SIZE }), [st0, kind, kw, plantId, page])
  const [run, busy] = useAct()
  const d = list.data
  const cnt = {}; (d?.status || []).forEach(x => { cnt[x.k] = x.n })
  const open = ['pending', 'confirmed', 'repairing', 'done'].reduce((a, k) => a + (cnt[k] || 0), 0)
  const pick = p => { setPage(1); setQs(p) }
  const sel = d?.list?.find(o => o.id === Number(id))

  const move = async (o, to, name) => {
    let remark = ''
    if (to === 'rejected' || to === 'closed' || to === 'done') {
      const v = await askText(`${name} · ${o.code}`, {
        required: to === 'rejected', okText: name, danger: to === 'rejected',
        placeholder: to === 'rejected' ? '驳回原因（必填，≤200 字）' : to === 'closed' ? '核销说明，可空（核销后扣减分区漏失流量）' : '修复情况，可空（≤200 字）',
      })
      if (v == null) return
      if ([...v].length > 200) return toast.err('说明不超过 200 字')
      remark = v.trim()
    }
    run(() => biz.post(`/order/leaks/${o.id}/status`, { status: to, remark }), `${o.code} → ${LEAK_ST[to][1]}${to === 'closed' ? '，分区漏失流量已扣减' : ''}`)
      .then(x => x && list.reload())
  }
  const ops = o => (LEAK_NEXT[o.status] || []).filter(x => can(x[2]))

  return <>
    <div className="biz-stats">
      <Stat k="在办工单" v={d ? open : null} unit="单" color={open ? '#d97706' : undefined} onClick={() => pick({ status: 'open' })} />
      <Stat k="待确认" v={d ? cnt.pending || 0 : null} unit="单" onClick={() => pick({ status: 'pending' })} />
      <Stat k="抢修中" v={d ? cnt.repairing || 0 : null} unit="单" onClick={() => pick({ status: 'repairing' })} />
      <Stat k="已修复待核销" v={d ? cnt.done || 0 : null} unit="单" color="#16a34a" onClick={() => pick({ status: 'done' })} />
      <Stat k="已核销" v={d ? cnt.closed || 0 : null} unit="单" onClick={() => pick({ status: 'closed' })} />
    </div>
    <Tabs value={st0} onChange={v => pick({ status: v })} items={LEAK_TABS.map(([k, n]) => ({ k, n, c: k === 'open' ? open : k && k !== 'closed' && k !== 'rejected' ? cnt[k] : undefined }))} />
    <Card flush title="漏损工单" ext={<>
      <PlantSelect plants={plants} value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={kind} onChange={v => pick({ kind: v })} all="全部类型" options={LEAK_KINDS} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="工单号/分区/位置" />
      <Btn sm onClick={list.reload}>刷新</Btn>
    </>}>
      {!d ? <Loading st={list} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={o => setQs({ id: o.id })} columns={[
          { k: 'code', t: '工单号', w: 140 }, { k: 'plantName', t: '厂站', w: 130 },
          { k: 'dmaName', t: '分区 / 位置', r: o => <>{o.dmaName}<div className="biz-muted" style={{ fontSize: 12 }}>{o.location || '--'}</div></> },
          { k: 'kind', t: '类型', w: 80, r: o => <Tag c={KIND_C[o.kind] || 'gray'}>{o.kind}</Tag> },
          { k: 'loss', t: '估算漏失 m³/h', w: 110, num: true, r: o => fmtN(o.loss, 1) },
          { k: 'source', t: '发现方式', w: 100 },
          { k: 'status', t: '状态', w: 110, r: o => <STag map={LEAK_ST} s={o.status} /> },
          { k: 'lastAt', t: '最近处理', w: 150, r: o => o.lastBy ? <>{o.lastBy}<div className="biz-muted" style={{ fontSize: 12 }}>{ts(o.lastAt)}</div></> : <span className="biz-muted">{ts(o.createdAt)}</span> },
          { k: 'op', t: '操作', w: 150, r: o => <span style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
            {ops(o).map(([to, n, , kd]) => <Btn key={to} sm kind={kd} disabled={busy} onClick={() => move(o, to, n)}>{n}</Btn>)}</span> },
        ]} />
        <Pager page={page} size={SIZE} total={d.total} onChange={setPage} />
      </>}
    </Card>
    <div className="biz-muted">漏损研判与发起工单在驾驶舱「供水 › 管网漏损」进行（夜间最小流量 AI 研判） <a href="/supply/leak">进入驾驶舱<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a></div>
    {sel && <Drawer title={`漏损工单 ${sel.code}`} onClose={() => setQs({ id: '' })} width={600}
      footer={ops(sel).length ? ops(sel).map(([to, n, , kd]) => <Btn key={to} kind={kd} disabled={busy} onClick={() => move(sel, to, n)}>{n}</Btn>) : null}>
      <dl className="biz-desc">
        <div><dt>状态</dt><dd><STag map={LEAK_ST} s={sel.status} /></dd></div><div><dt>类型</dt><dd><Tag c={KIND_C[sel.kind] || 'gray'}>{sel.kind}</Tag></dd></div>
        <div><dt>厂站</dt><dd>{sel.plantName || '--'}</dd></div><div><dt>DMA 分区</dt><dd>{sel.dmaName}</dd></div>
        <div><dt>估算漏失</dt><dd>{fmtN(sel.loss, 1)} m³/h</dd></div><div><dt>发现方式</dt><dd>{sel.source || '--'}</dd></div>
        <div><dt>发现人</dt><dd>{sel.finder || '--'}</dd></div><div><dt>处理人</dt><dd>{sel.handler || '--'}</dd></div>
        <div><dt>发起时间</dt><dd>{ts(sel.createdAt)}</dd></div><div><dt>最近处理</dt><dd>{sel.lastBy ? `${sel.lastBy} · ${ts(sel.lastAt)}` : '--'}</dd></div>
        <div className="biz-full"><dt>位置</dt><dd>{sel.location || '--'}</dd></div>
        <div className="biz-full"><dt>备注</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{sel.remark || '--'}</dd></div>
      </dl>
      {!ops(sel).length && !['closed', 'rejected'].includes(sel.status) && <div className="biz-alert">当前状态下你没有可执行的操作。</div>}
    </Drawer>}
  </>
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
  const move = async (o, to, name) => {
    if (to === 'issued') {
      let mode
      try { mode = await biz.get('/order/dispatch/command-channel') }
      catch (e) { toast.err(e.message || '无法读取命令通道状态'); return }
      if (mode?.available !== true) return toast.err('命令通道未启用或尚未连接，当前不能下发')
      const simulated = mode?.simulated === true
      let pointCode = 'dispatch'
      if (!simulated) {
        pointCode = await askText(`设备控制点 · ${o.targetName}`, { required: true, okText: '继续确认', placeholder: '输入设备端配置的控制点代码' })
        if (pointCode == null) return
        pointCode = pointCode.trim()
        if (!/^[A-Za-z0-9_.:-]{1,64}$/.test(pointCode)) return toast.err('控制点代码格式无效')
      }
      const remark = await askText('下达备注 · ' + o.code, { required: false, okText: '继续确认', placeholder: '选填，≤500 字；将与命令一起保存' })
      if (remark == null) return
      if ([...remark].length > 500) return toast.err('下达备注不超过 500 字')
      const modeText = simulated ? '当前为演示模式，将生成模拟回执，不会连接真实设备。' : '命令将经 MQTT 发布到目标设备，并等待设备回执。'
      if (!window.confirm(`确认下发调度指令？\n${o.code} · ${o.targetName}\n${o.command}\n控制点：${pointCode}\n${modeText}`)) return
      run(() => biz.post(`/order/dispatch/${o.source}/${o.id}/command`, { pointCode, action: 'dispatch', parameters: { commandText: o.command }, remark: remark.trim() }), `${o.code} → ${simulated ? '模拟命令' : '设备命令'}已提交`)
        .then(x => { list.reload(); commandLog.reload(); review.reload(); reviews.reload(); if (x && simulated) window.setTimeout(commandLog.reload, 1500) })
      return
    }
    const feedback = {}
    if (to === 'rejected' || to === 'executing' || to === 'done') {
      const rejected = to === 'rejected'
      const v = await askText(`${name} · ${o.code}：${o.targetName} — ${o.command}`, {
        required: rejected, okText: name, danger: rejected,
        placeholder: rejected ? '驳回原因（必填，≤200 字）' : '执行反馈或备注（选填，≤500 字）',
      })
      if (v == null) return
      if ([...v].length > (rejected ? 200 : 500)) return toast.err(rejected ? '驳回原因不超过 200 字' : '反馈不超过 500 字')
      if (rejected) { feedback.reason = v.trim(); feedback.remark = v.trim() }
      else feedback.note = v.trim()
    }
    run(() => biz.post(`/order/dispatch/${o.source}/${o.id}/status`, { status: to, ...feedback }), `${o.code} → ${DISP_ST[to][1]}`).then(x => { if (x) { list.reload(); commandLog.reload(); review.reload(); reviews.reload() } })
  }

  const refresh = () => { list.reload(); commandChannel.reload(); commandLog.reload(); review.reload(); reviews.reload() }
  const archive = () => run(() => biz.post('/order/dispatch/' + sel.source + '/' + sel.id + '/archive', {}), '复盘已归档').then(x => { if (x) { review.reload(); reviews.reload() } })
  return <>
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
      {!reviews.data ? <Loading st={reviews} /> : <>
        <Table rows={reviewRows} rowKey="_k" onRow={o => setQs({ id: o._k })} columns={[
          { k: 'code', t: '指令号' }, { k: 'plantName', t: '厂站' }, { k: 'targetName', t: '对象' },
          { k: 'status', t: '状态', r: o => <STag map={DISP_ST} s={o.status} /> },
          { k: 'commandStatus', t: '命令状态', r: o => o.commandStatus || '--' },
          { k: 'executionAt', t: '开始执行', r: o => ts(o.executionAt) },
          { k: 'archivedAt', t: '归档时间', r: o => o.archivedAt ? ts(o.archivedAt) : '待归档' },
        ]} />
        <Pager page={reviewPage} size={SIZE} total={reviews.data.total} onChange={setReviewPage} />
      </>}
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
    <Tabs value={status} onChange={v => pick({ status: v })} items={DISP_TABS.map(([k, n]) => ({ k, n, c: k === 'draft' ? cnt.draft : undefined }))} />
    <Card flush title="调度指令台账" ext={<>
      <Select value={source} onChange={v => pick({ source: v })} all="供水 + 排水" options={[{ v: 'supply', n: '供水调度' }, { v: 'drainage', n: '排水调度' }]} />
      <PlantSelect plants={plants} value={plantId} onChange={v => pick({ plantId: v })} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="指令号/对象/指令内容" />
      <Btn sm onClick={refresh}>刷新</Btn>
    </>}>
      {!d ? <Loading st={list} /> : <>
        <Table rows={rows} rowKey="_k" selected={key} onRow={o => setQs({ id: o._k })} columns={[
          { k: 'code', t: '指令号', w: 140 }, { k: 'source', t: '来源', w: 90, r: o => <STag map={SRC} s={o.source} /> },
          { k: 'plantName', t: '厂站', w: 130 },
          { k: 'targetName', t: '调度对象', w: 150, r: o => <>{o.targetName}<div className="biz-muted" style={{ fontSize: 12 }}>{o.targetType}</div></> },
          { k: 'command', t: '指令内容', r: o => <>{o.fromAi && <Tag c="purple">AI</Tag>} {o.command}</> },
          { k: 'status', t: '状态', w: 110, r: o => <STag map={DISP_ST} s={o.status} /> },
          { k: 'createdAt', t: '起草时间', w: 150, r: o => ts(o.createdAt) },
          { k: 'op', t: '操作', w: 150, r: o => <span style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
            {ops(o).map(([to, n, , kd]) => <Btn key={to} sm kind={kd} disabled={busy || (to === 'issued' && commandChannel.data?.available !== true)} title={to === 'issued' && commandChannel.data?.available !== true ? '命令通道未启用或尚未连接' : undefined} onClick={() => move(o, to, n)}>{n}</Btn>)}</span> },
        ]} />
        <Pager page={page} size={SIZE} total={Math.min(d.total, 2000)} onChange={setPage} />
      </>}
    </Card>
    <div className="biz-muted">命令通道：{commandChannel.loading ? '读取中' : commandChannel.data?.simulated ? '显式模拟模式' : commandChannel.data?.available ? '设备通道已连接' : '未启用或未连接'}；未启用时无法下发。指令由驾驶舱 AI 调度建议生成草稿：<a href="/supply/dispatch">供水调度<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a> <a href="/drainage/dispatch">排水一体化调度<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a>；台账最多翻到第 2000 条，更早的请按条件筛选。</div>
    </>}
    {sel && <Drawer title={`调度指令 ${sel.code}`} onClose={() => setQs({ id: '' })} width={600}
      footer={ops(sel).length ? ops(sel).map(([to, n, , kd]) => <Btn key={to} kind={kd} disabled={busy || (to === 'issued' && commandChannel.data?.available !== true)} title={to === 'issued' && commandChannel.data?.available !== true ? '命令通道未启用或尚未连接' : undefined} onClick={() => move(sel, to, n)}>{n}</Btn>) : null}>
      <dl className="biz-desc">
        <div><dt>状态</dt><dd><STag map={DISP_ST} s={sel.status} /></dd></div><div><dt>来源</dt><dd><STag map={SRC} s={sel.source} /> {sel.fromAi && <Tag c="purple">AI 建议</Tag>}</dd></div>
        <div><dt>厂站</dt><dd>{sel.plantName || '--'}</dd></div><div><dt>调度对象</dt><dd>{sel.targetName}（{sel.targetType || '--'}）</dd></div>
        <div><dt>起草人</dt><dd>{sel.issuer || '--'}</dd></div><div><dt>审核人</dt><dd>{sel.approver || '--'}</dd></div>
        <div><dt>执行人</dt><dd>{sel.executor || '--'}</dd></div><div><dt>更新时间</dt><dd>{ts(sel.updatedAt)}</dd></div>
        <div className="biz-full"><dt>指令内容</dt><dd>{sel.command}</dd></div>
        <div className="biz-full"><dt>调度依据</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{sel.reason || '--'}</dd></div>
      </dl>
      <div className="biz-desc" style={{ marginTop: 16 }}>
        <div className="biz-full"><dt>命令状态时间线</dt><dd>
          <Btn sm onClick={commandLog.reload}>刷新时间线</Btn>
          {commandLog.loading && !commandLog.data ? <span className="biz-muted">读取命令记录…</span> : (commandLog.data?.events || []).length ? (
            <div style={{ display: 'grid', gap: 9 }}>
              {(commandLog.data.events || []).map((event, i) => <div key={`${event.commandId || 'manual'}-${event.event}-${i}`} style={{ borderLeft: '2px solid #bfdbfe', paddingLeft: 10 }}>
                <strong>{event.label || CMD_SOURCE[event.source] || '调度事件'}</strong> · {event.status || '--'} <span className="biz-muted">{ts(event.at)}</span>
                {event.note && <div className="biz-muted" style={{ fontSize: 12 }}>{event.note}</div>}
              </div>)}
            </div>
          ) : <span className="biz-muted">暂无状态事件</span>}
          {commandLog.data?.command && <div className="biz-muted" style={{ marginTop: 10, fontSize: 12 }}>
            命令状态：{commandLog.data.command.status} · 命令 ID：{commandLog.data.command.commandId} · 控制点：{commandLog.data.command.pointCode || '--'}
          </div>}
          {commandLog.error && <div className="biz-alert">命令时间线读取失败：{commandLog.error}</div>}
        </dd></div>
      </div>
      <Card title="场次反馈与效果复盘" ext={<Btn sm onClick={review.reload}>刷新复盘</Btn>}>
        {!review.data ? <Loading st={review} /> : <>
          <div className="biz-muted">锚点：{ts(review.data.effects?.anchor)} · {({ executionAt: '开始执行', completedAt: '完成回执代替开始时刻', createdAt: '无执行记录，使用创建时刻对照' })[review.data.effects?.anchorSource]} · 前后各 6 小时</div>
          <div style={{ display: 'grid', gap: 8, margin: '12px 0' }}>
            {(review.data.events || []).map(event => <div key={event.id} style={{ borderLeft: '2px solid #bfdbfe', paddingLeft: 10 }}>
              <strong>{CMD_SOURCE[event.eventSource] || event.eventSource} · {DISP_ST[event.status]?.[1] || event.status}</strong> · {event.actorName || '--'} · {ts(event.occurredAt)}
              {event.remark && <div>备注：{event.remark}</div>}
              {event.reason && <div>驳回原因：{event.reason}</div>}
              {event.note && event.note !== event.remark && <div>反馈：{event.note}</div>}
            </div>)}
          </div>
          <div><strong>COD 负荷（kg/h）</strong></div>
          <div className="biz-muted">{review.data.effects?.codLoad?.note}</div>
          <Table rows={['before', 'after'].map(phase => ({ phase, ...(review.data.effects?.codLoad?.[phase] || {}) }))} rowKey="phase" columns={[
            { k: 'phase', t: '窗口', r: o => o.phase === 'before' ? '执行前 6h' : '执行后 6h' },
            { k: 'inKgH', t: '进水负荷', r: o => <T29cmdNumber value={o.inKgH} /> },
            { k: 'outKgH', t: '出水负荷估算', r: o => <T29cmdNumber value={o.outKgH} /> },
            { k: 'removedKgH', t: '削减负荷估算', r: o => <T29cmdNumber value={o.removedKgH} /> },
            { k: 'coverageHours', t: '覆盖小时' },
          ]} />
          <div style={{ marginTop: 12 }}><strong>易涝点平均水深（cm）</strong></div>
          <div className="biz-muted">{review.data.effects?.waterDepth?.note}</div>
          <Table rows={review.data.effects?.waterDepth?.points || []} rowKey="pointId" columns={[
            { k: 'name', t: '点位' }, { k: 'before', t: '前 6h', r: o => <T29cmdNumber value={o.before} /> },
            { k: 'after', t: '后 6h', r: o => <T29cmdNumber value={o.after} /> },
            { k: 'changeCm', t: '后减前', r: o => <T29cmdNumber value={o.changeCm} /> },
            { k: 'current', t: '当前观测', r: o => <T29cmdNumber value={o.current} /> },
          ]} />
          <div className="biz-muted">估算、演示种子和缺测不作为实测告警或考核；归档会固定当前效果快照，完成场次须等待后 6 小时窗口结束。</div>
          {review.data.archivedAt ? <div>已归档：{ts(review.data.archivedAt)}</div> : can('order.dispatch.exec') && ['done', 'rejected'].includes(sel.status) && <Btn disabled={busy} onClick={archive}>归档复盘</Btn>}
        </>}
        {review.error && <div className="biz-alert">复盘读取失败：{review.error}</div>}
      </Card>
      {!ops(sel).length && !['done', 'rejected'].includes(sel.status) && <div className="biz-alert">当前状态下你没有可执行的操作。</div>}
    </Drawer>}
  </>
}

function T29cmdNumber({ value }) {
  const source = ({ measured: '实测', estimated: '估算', seed: '演示种子', missing: '缺测' })[value?.source] || '缺测'
  return <span title={value?.asOf ? ts(value.asOf) : undefined}>{value?.value == null ? '--' : fmtN(value.value, 2)} <small className="biz-muted">{source}{value?.isDemo ? ' · 示意' : ''}</small></span>
}
