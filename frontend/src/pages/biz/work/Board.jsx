// T22-1 我的工作 › 工单看板：按状态 5 列（待确认 → 待接单 → 处理中 → 待审核 → 已结案，已结案只列近 30 天）。
// 卡片动作取自后端 actions（b.woActions），流转/指派走 /api/biz/work/board/:id/action（复用工单中心 bizWoAction 与 woFlow 校验）。
// 深链：?plantId= &kw= &mine=1
import React, { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { biz, useLoad, useQS, useAct, Card, Tag, Btn, Loading, Empty, Modal, Field, Select, Area, PlantSelect, Search, Check,
  askText, fmtT, prioTag, woStatusColor, BizIcon } from '../kit'
import './work.css'

const COLS = [['draft', '待确认'], ['pending', '待接单'], ['processing', '处理中'], ['review', '待审核'], ['done', '已结案']]
// 与工单中心（Order.jsx）一致
const actName = { confirm: '确认派发', accept: '接单', submit: '提交审核', approve: '审核结案', reject: '退回重办', assign: '改派', supervise: '督办', comment: '处理意见' }
const actKind = { approve: 'ok', reject: 'danger', supervise: 'danger', accept: 'pri', submit: 'pri', confirm: 'pri' }

export default function Board() {
  const go = useNavigate()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kw = qs('kw'), mine = qs('mine') === '1'
  const st = useLoad(() => biz.get('/work/board', { plantId, kw, mine }), [plantId, kw, mine])
  const [run, busy] = useAct()
  const [asg, setAsg] = useState(null)
  const d = st.data
  const open = w => go(`/biz/order/workorders?id=${w.id}`)
  const act = async (w, a) => {
    if (a === 'assign') return setAsg(w)
    const need = a === 'reject' || a === 'supervise' || a === 'comment' || a === 'submit'
    const op = await askText(`${actName[a] || a}：${w.code}`, { required: need, placeholder: a === 'submit' ? '处理结果（必填）' : need ? '请填写意见' : '意见（选填）',
      danger: a === 'reject' || a === 'supervise' })
    if (op === null) return
    run(() => biz.post(`/work/board/${w.id}/action`, { action: a, opinion: op }), `${w.code} ${actName[a] || a}成功`).then(r => r && st.reload())
  }
  return <Card flush title={<>工单看板 <span className="biz-muted" style={{ fontWeight: 400, fontSize: 13 }}>已结案只列近 {d?.doneDays || 30} 天</span></>} ext={<>
    <PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />
    <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="编号/标题/处理人" />
    <Check checked={mine} onChange={v => setQs({ mine: v ? '1' : '' })}>只看我的</Check>
    <Btn sm onClick={st.reload}>刷新</Btn>
  </>}>
    {!d ? <Loading st={st} /> : <div className="bw-kb">{COLS.map(([k, n]) => {
      const cards = d.cols?.[k] || [], cnt = d.counts?.[k] ?? cards.length
      return <div key={k} className="bw-kb-col">
        <div className={'bw-kb-hd bw-c-' + (woStatusColor[k] || 'gray')}><span>{n}</span><span className="biz-badge">{cnt}</span></div>
        <div className="bw-kb-bd">
          {!cards.length ? <Empty text="无" /> : cards.map(w => <WoCard key={w.id} w={w} busy={busy} onAct={a => act(w, a)} onOpen={() => open(w)} />)}
          {cnt > cards.length && <div className="biz-muted bw-more">仅显示 {cards.length} / {cnt} 条，<a onClick={() => go(`/biz/order/workorders?status=${k}`)}>到工单中心查看<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a></div>}
        </div>
      </div>
    })}</div>}
    {asg && <AssignDlg w={asg} onClose={() => setAsg(null)} onDone={() => { setAsg(null); st.reload() }} />}
  </Card>
}

function WoCard({ w, busy, onAct, onOpen }) {
  return <div className={'bw-wo' + (w.overdue ? ' bw-over' : '')}>
    <div className="bw-wo-l1"><a className="bw-wo-cd" onClick={onOpen}>{w.code}</a>{prioTag(w.priority)}<Tag c="gray">{w.type}</Tag>
      {w.fromAi && <Tag c="blue">AI</Tag>}{w.overdue && <Tag c="red">超时</Tag>}{w.supervise > 0 && <Tag c="red">督办 {w.supervise}</Tag>}</div>
    <div className="bw-wo-tt" title={w.content} onClick={onOpen}>{w.title}</div>
    <div className="bw-wo-sub">{w.plantName} · {w.assignee ? `处理人 ${w.assignee}` : <span className="biz-over">未指派</span>}</div>
    <div className="bw-wo-sub">{w.status === 'done' ? `结案 ${fmtT(w.updatedAt)}` : w.dueAt ? `时限 ${fmtT(w.dueAt)}` : `创建 ${fmtT(w.createdAt)}`}</div>
    {w.actions?.length > 0 && <div className="bw-wo-ops">{w.actions.map(a => <Btn key={a} sm kind={actKind[a]} disabled={busy} onClick={() => onAct(a)}>
      {a === 'assign' && !w.assignee ? '指派' : actName[a] || a}</Btn>)}</div>}
  </div>
}

function AssignDlg({ w, onClose, onDone }) {
  const ns = useLoad(() => biz.get('/work/assignees', { plantId: w.plantId }), [w.plantId])
  const [who, setWho] = useState(w.assignee || '')
  const [op, setOp] = useState('')
  const [run, busy] = useAct()
  const names = (ns.data || []).map(x => typeof x === 'string' ? x : x.name)
  const verb = w.assignee ? '改派' : '指派'
  return <Modal title={`${verb}处理人 · ${w.code}`} width={440} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn>
    <Btn kind="pri" disabled={busy || !who || who === w.assignee} onClick={() => run(() => biz.post(`/work/board/${w.id}/action`, { action: 'assign', assignee: who, opinion: op }),
      `已${verb}给 ${who}`).then(r => r && onDone())}>确定</Btn></>}>
    <div className="biz-form biz-one">
      <Field label="处理人" req><Select value={who} onChange={setWho} all="请选择" options={names} /></Field>
      <Field label="说明"><Area value={op} onChange={setOp} placeholder="选填" /></Field>
    </div>
  </Modal>
}
