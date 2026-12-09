// 我的工作：工作台（待办 / 已办 / 我发起 + 预警与工单概览 + 消息摘要）、预警处置、工单看板、消息中心
// T22-1：原驾驶舱「统一工作台」的预警研判处置、工单看板并入本组（biz/work/Alarms.jsx、biz/work/Board.jsx）
import React, { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { biz, useLoad, useQS, useAct, useBiz, Card, Stat, Tag, Btn, Tabs, Loading, Empty, Pager, Select, fmtT } from './kit'
import Alarms from './work/Alarms'
import Board from './work/Board'

// 预警待办：确认（work.alarm）、研判处置（到预警处置页看证据链、生成并派发工单），后端同样校验
function AlarmActs({ a, onDone }) {
  const go = useNavigate()
  const { can } = useBiz()
  const [run, busy] = useAct()
  return <span style={{ display: 'flex', gap: 6 }}>
    {can('work.alarm') && <Btn sm disabled={busy} onClick={() => run(() => biz.post(`/work/alarms/${a.id}/ack`), '预警已确认').then(r => r && onDone())}>确认</Btn>}
    <Btn sm kind="pri" onClick={() => go(`/biz/work/alarms?status=all&id=${a.id}`)}>研判处置</Btn>
  </span>
}

export const kindName = { workorder: '工单', alarm: '预警', purchase: '采购', daily: '日报', report: '填报', task: '任务', assess: '考核', system: '系统', material: '物资' }
const kindColor = { workorder: 'blue', alarm: 'red', purchase: 'orange', daily: 'purple', report: 'purple', task: 'green', assess: 'orange', system: 'gray' }
const KindTag = ({ k }) => <Tag c={kindColor[k] || 'gray'}>{kindName[k] || k}</Tag>

export default function Work({ sub }) {
  if (sub === 'messages') return <Messages />
  if (sub === 'alarms') return <Alarms />
  if (sub === 'board') return <Board />
  return <Home />
}

// todoByKind 兼容 map 与 [{k,n}] 两种形式
const kv = x => Array.isArray(x) ? x.map(i => [i.k ?? i.kind, i.n ?? i.count]) : Object.entries(x || {})
const cnt = (arr, k) => (arr || []).find(x => x.k === String(k))?.n || 0

// 预警与工单概览（/work/stats）：点进预警处置、工单看板
function Overview() {
  const go = useNavigate()
  const st = useLoad(() => biz.get('/work/stats'), [])
  const d = st.data
  return <div className="biz-stats">
    <Stat k="未处理预警" v={d ? cnt(d.alarmByStatus, 'open') : null} unit="条" color="#dc2626" onClick={() => go('/biz/work/alarms?status=open')} />
    <Stat k="AI 研判预警（未关闭）" v={d ? cnt(d.activeBySource, 'ai') : null} unit="条" color="#722ed1" onClick={() => go('/biz/work/alarms?status=active&source=ai')} />
    <Stat k="工单 待确认 / 待接单" v={d ? `${cnt(d.woByStatus, 'draft')} / ${cnt(d.woByStatus, 'pending')}` : null} onClick={() => go('/biz/work/board')} />
    <Stat k="工单 处理中 / 待审核" v={d ? `${cnt(d.woByStatus, 'processing')} / ${cnt(d.woByStatus, 'review')}` : null} onClick={() => go('/biz/work/board')} />
    <Stat k="超时工单" v={d ? d.woOverdue : null} unit="单" color={d?.woOverdue ? '#dc2626' : undefined} onClick={() => go('/biz/order/workorders?overdue=1')} />
  </div>
}

function Home() {
  const go = useNavigate()
  const [qs, setQs] = useQS()
  const tab = qs('tab') || 'todo'
  const st = useLoad(() => biz.get('/work/home'), [])
  const d = st.data
  if (!d) return <Loading st={st} />
  const c = d.counts || {}
  const list = d[tab] || []
  const read = async m => {
    if (!m.readAt) { await biz.post(`/work/messages/${m.id}/read`).catch(() => {}); window.dispatchEvent(new Event('biz-msg-changed')) }
    if (m.link) go(m.link); else st.reload()
  }
  return <>
    <div className="biz-stats">
      <Stat k="我的待办" v={c.todo} color="#1677ff" onClick={() => setQs({ tab: 'todo' })} />
      <Stat k="我的已办（近 30 天）" v={c.done} onClick={() => setQs({ tab: 'done' })} />
      <Stat k="我发起的" v={c.mine} onClick={() => setQs({ tab: 'mine' })} />
      <Stat k="未读消息" v={c.unread} color={c.unread ? '#dc2626' : undefined} onClick={() => go('/biz/work/messages?unread=1')} />
    </div>
    <Overview />
    <div className="biz-grid3">
      <Card flush title="事项" ext={<>{kv(d.todoByKind).filter(([, n]) => n).map(([k, n]) => <span key={k}><KindTag k={k} /> {n}</span>)}
        <Btn sm onClick={st.reload}>刷新</Btn></>}>
        <div style={{ padding: '0 16px' }}>
          <Tabs value={tab} onChange={t => setQs({ tab: t })} items={[{ k: 'todo', n: '待办', c: c.todo }, { k: 'done', n: '已办' }, { k: 'mine', n: '我发起' }]} />
        </div>
        {!list.length && <Empty text={tab === 'todo' ? '暂无待办，干得漂亮' : '暂无记录'} />}
        {list.map(it => <div className="biz-list-item" key={it.kind + it.id}>
          <KindTag k={it.kind} />
          <div className="biz-li-main">
            <div className="biz-li-title" onClick={() => it.link && go(it.link)}>
              {it.overdue && <Tag c="red">超时</Tag>} {it.level === 1 && <Tag c="red">紧急</Tag>} {it.title}</div>
            <div className="biz-li-sub">{it.sub}</div>
          </div>
          <div className="biz-li-side">
            <span>{it.status}</span><span>{fmtT(it.time)}</span>
            {it.kind === 'alarm' && tab === 'todo' ? <AlarmActs a={it} onDone={st.reload} />
              : it.link && <Btn sm kind={tab === 'todo' ? 'pri' : undefined} onClick={() => go(it.link)}>{tab === 'todo' ? (it.action || '去办理') : '查看'}</Btn>}
          </div>
        </div>)}
      </Card>
      <Card flush title="最新消息" ext={<a onClick={() => go('/biz/work/messages')}>全部 ›</a>}>
        {!(d.messages || []).length && <Empty text="暂无消息" />}
        {(d.messages || []).map(m => <div className="biz-list-item" key={m.id}>
          <div className="biz-li-main">
            <div className="biz-li-title" onClick={() => read(m)}>{!m.readAt && <span className="biz-dot" />}{m.title}</div>
            <div className="biz-li-sub">{m.sender} · {fmtT(m.createdAt)}</div>
          </div>
        </div>)}
      </Card>
    </div>
  </>
}

function Messages() {
  const go = useNavigate()
  const [qs, setQs] = useQS()
  const kind = qs('kind'), unread = qs('unread') === '1'
  const [page, setPage] = useState(1)
  const size = 20
  const st = useLoad(() => biz.get('/work/messages', { kind, unread, page, size }), [kind, unread, page])
  const [run, busy] = useAct()
  const d = st.data
  const changed = () => { window.dispatchEvent(new Event('biz-msg-changed')); st.reload() }
  const open = async m => {
    if (!m.readAt) { await biz.post(`/work/messages/${m.id}/read`).catch(() => {}); changed() }
    if (m.link) go(m.link)
  }
  const kinds = d?.unreadByKind || []
  return <Card flush title={<>消息中心 {d?.unread ? <span className="biz-muted" style={{ fontWeight: 400, fontSize: 13 }}>未读 {d.unread}</span> : null}</>}
    ext={<>
      <Select value={kind} onChange={v => { setPage(1); setQs({ kind: v }) }} all="全部类型"
        options={Object.keys(kindName).map(k => ({ v: k, n: kindName[k] + (kinds.find(x => x.k === k)?.n ? `（未读 ${kinds.find(x => x.k === k).n}）` : '') }))} />
      <Btn kind={unread ? 'pri' : undefined} onClick={() => { setPage(1); setQs({ unread: unread ? '' : '1' }) }}>只看未读</Btn>
      <Btn disabled={busy || !d?.unread} onClick={() => run(() => biz.post('/work/messages/read-all'), '已全部标记为已读').then(r => r && changed())}>全部已读</Btn>
    </>}>
    {!d ? <Loading st={st} /> : <>
      {!d.list?.length && <Empty text="暂无消息" />}
      {(d.list || []).map(m => <div className="biz-list-item" key={m.id}>
        <KindTag k={m.kind} />
        <div className="biz-li-main">
          <div className="biz-li-title" onClick={() => open(m)}>{!m.readAt && <span className="biz-dot" />}{m.title}</div>
          <div className="biz-li-sub" style={{ whiteSpace: 'pre-wrap' }}>{m.content}</div>
        </div>
        <div className="biz-li-side">
          <span>{m.sender}</span><span>{fmtT(m.createdAt)}</span>
          <span>{m.readAt ? '已读' : <a onClick={() => run(() => biz.post(`/work/messages/${m.id}/read`)).then(r => r && changed())}>标为已读</a>}</span>
        </div>
      </div>)}
      <Pager page={page} size={size} total={d.total} onChange={setPage} />
    </>}
  </Card>
}
