// T24-B 预警处置 › 研判报告复核签发（统一走 /api/biz/work/agent/* 代理，受 work.alarm 权限与 bizAudit 审计约束）
// 仅 AI 来源预警展示。接口：
//   研判结果  GET  /api/biz/work/agent/alarms/:id        → agent / conclusion / confidence
//   签发      POST /api/biz/work/agent/alarms/:id/sign   → { agent, conclusion, confidence, opinion, verdict, woCode }
//   历史记录  GET  /api/biz/work/agent/reports?alarmId=  → 该预警的历史签发（后端按 id 倒序，最多 50 条）
// 权限：后端 sign 接口校验 PlantIDs 与 work.alarm 按钮权限；前端按钮显隐由调用方沿用预警页现有判断（work.alarm 且预警未关闭）。
import React, { useState } from 'react'
import { biz, useLoad, useAct, Btn, Tag, Area, Tabs, Loading, Empty, fmtT } from '../kit'
import './agentSign.css'

const VERDICT = [['agree', '同意签发', 'green'], ['revise', '修改后签发', 'orange'], ['reject', '驳回', 'red']]
const vInfo = v => VERDICT.find(x => x[0] === v)

export default function AgentSign({ alarmId, woCode, canSign, onSigned }) {
  // 无签发权限时不触发研判，只读取历史记录
  const ana = useLoad(() => (canSign ? biz.get(`/work/agent/alarms/${alarmId}`) : Promise.resolve(null)), [alarmId, canSign])
  const rep = useLoad(() => biz.get('/work/agent/reports', { alarmId }), [alarmId])
  const [verdict, setVerdict] = useState('agree')
  const [opinion, setOpinion] = useState('')
  const [run, busy] = useAct()
  const a = ana.data
  const list = rep.data || []

  const submit = async () => {
    if (!a) return
    const r = await run(() => biz.post(`/work/agent/alarms/${alarmId}/sign`, {
      agent: a.agent, conclusion: a.conclusion, confidence: a.confidence,
      opinion, verdict, woCode: woCode || '',
    }), '研判报告已签发')
    if (!r) return
    setOpinion(''); setVerdict('agree'); rep.reload()
    if (onSigned) onSigned()
  }

  return <>
    <h4 className="bw-h4">研判报告复核签发 <span className="biz-muted">（AI 研判结论需人工复核后签发）</span></h4>
    {canSign && <div className="bw-sg">
      {a ? <div className="bw-sg-sum">
        <div><b>{a.agent}</b> · 置信度 <b>{Math.round((a.confidence || 0) * 100)}%</b></div>
        <div className="bw-sg-con">{a.conclusion}</div>
      </div> : <div className="biz-muted">{ana.error || '智能体研判中…'}</div>}
      <div className="bw-sg-row">
        <Tabs items={VERDICT.map(([k, n]) => ({ k, n }))} value={verdict} onChange={setVerdict} />
      </div>
      <Area rows={3} value={opinion} onChange={setOpinion} placeholder="复核意见（可选）" />
      <div className="bw-sg-foot">
        <span className="biz-muted">{woCode ? `将关联工单 ${woCode}` : '该预警暂无关联工单'}</span>
        <Btn kind="pri" disabled={busy || !a} onClick={submit}>签发</Btn>
      </div>
    </div>}

    <div className="bw-sg-hd">历史签发记录</div>
    {!rep.data ? <Loading st={rep} /> : !list.length ? <Empty text="暂无签发记录" /> :
      list.map(r => <div key={r.id} className="bw-sg-rec">
        <div className="bw-sg-rec-h">
          <Tag c={vInfo(r.verdict)?.[2] || 'gray'}>{vInfo(r.verdict)?.[1] || r.verdict}</Tag>
          <b>{r.reviewer || '--'}</b>
          {r.agent && <span className="biz-muted">{r.agent}</span>}
          {r.woCode && <span className="biz-muted">工单 {r.woCode}</span>}
          <span className="bw-sg-t">{fmtT(r.createdAt)}</span>
        </div>
        {r.opinion && <div className="bw-sg-op">{r.opinion}</div>}
      </div>)}
  </>
}
