import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../api'
import { useApp } from '../../ctx'
import { Panel, Tag, statusTag } from '../../components/ui'
import { aiApi } from './api'
import { AutoChart, ConfBar, EngineBadge, limitMap, lvTag, tm, Trace, useEngine } from './common'
import './ai.css'

const TOOLS = [
  ['数', '智能问数', '指标语义层 + DSL 取数，自动出图'],
  ['设', '设备查询', '设备台账、状态、健康度'],
  ['警', '预警查询', '按厂站 / 类别 / 状态查预警'],
  ['单', '工单查询', '待办、草稿、处理中工单'],
  ['知', '知识检索', '规程、预案、标准、案例，答案带出处'],
  ['导', '页面导航', '一句话打开平台页面'],
  ['草', '工单草稿', '写操作只生成草稿，必须人工确认', 'w'],
]
const EXAMPLES = ['金湖厂2号鼓风机状态', '有哪些未处理的预警', '上周各厂处理水量排名', '给金湖厂2#鼓风机生成维修工单', '出水总氮超标怎么处理', '我的待办工单', '打开视觉算法', '你能做什么']
let seq = 0

export default function Assistant() {
  const { me, org } = useApp()
  const engine = useEngine()
  const go = useNavigate()
  const [msgs, setMsgs] = useState([])
  const [input, setInput] = useState('')
  const [busy, setBusy] = useState(false)
  const [sel, setSel] = useState(null)
  const [plants, setPlants] = useState([])
  const [defs, setDefs] = useState([])
  const limits = useMemo(() => limitMap(defs), [defs])
  const ref = useRef()
  useEffect(() => { api.plants().then(setPlants).catch(() => {}); api.metricDefs().then(setDefs).catch(() => {}) }, [])
  useEffect(() => { ref.current?.scrollTo({ top: ref.current.scrollHeight, behavior: 'smooth' }) }, [msgs, busy])

  const send = async t => {
    const q = (t ?? input).trim()
    if (!q || busy) return
    setInput(''); setMsgs(m => [...m, { id: ++seq, me: true, text: q }]); setBusy(true)
    const t0 = Date.now()
    try {
      const r = await aiApi.assistant(q, '/ai/assistant')
      await new Promise(ok => setTimeout(ok, Math.max(0, 700 - (Date.now() - t0))))
      const m = { id: ++seq, q, ...r }
      setMsgs(x => [...x, m]); setSel(m)
    } catch (e) { setMsgs(x => [...x, { id: ++seq, q, reply: '请求失败：' + e.message, cards: [], trace: [] }]) } finally { setBusy(false) }
  }

  return <div className="grid" style={{ gridTemplateColumns: '320px minmax(0,1fr) 420px' }}>
    <div className="grid" style={{ gridTemplateRows: 'auto 1fr', minHeight: 0 }}>
      <Panel title="当前上下文">
        <div className="ai-ctx"><span>用户</span><b>{me?.user?.name}</b><span>组织视角</span><b>{org?.name}</b>
          <span>数据范围</span><b>{plants.length} 座厂{plants.length <= 3 ? `（${plants.map(p => p.shortName).join('、')}）` : ''}</b>
          <span>模型</span><b>{engine.name}</b></div>
      </Panel>
      <Panel title="可调用能力" ext={<span>{TOOLS.length} 项</span>}>
        <div className="ai-tools">{TOOLS.map(([ic, n, d, w]) => <div key={n} className={'ai-tool' + (w ? ' w' : '')}><span className="ic">{ic}</span><div><b>{n}</b><span>{d}</span></div></div>)}</div>
      </Panel>
    </div>

    <Panel title={<>AI 助手<EngineBadge /></>} ext={<span>问数 · 查设备 · 查预警 · 起草工单 · 查规程</span>} bodyStyle={{ display: 'flex', flexDirection: 'column', padding: 0 }}>
      <div className="ai-msgs" ref={ref}>
        <div className="ai-msg"><div className="av ai">智</div><div className="bub ai">
          <div className="ai-ans">你好{me?.user?.name ? `，${me.user.name}` : ''}。我是 <b className="hl">{engine.name}</b>，可以在你的数据权限范围内帮你查数据、查设备、查预警，或起草工单（只生成草稿，需你确认）。</div>
          <div className="ai-follow"><span>试试：</span>{EXAMPLES.map(x => <span key={x} className="chip" onClick={() => send(x)}>{x}</span>)}</div>
        </div></div>
        {msgs.map(m => m.me
          ? <div key={m.id} className="ai-msg me"><div className="av me">我</div><div className="bub me">{m.text}</div></div>
          : <div key={m.id} className="ai-msg"><div className="av ai">智</div>
            <div className={'bub ai ans' + (sel?.id === m.id ? ' act' : '') + (m.trace?.some(t => t.kind === 'guard') ? ' deny' : '')} onClick={() => setSel(m)}>
              <div className="ai-meta">{m.intentName && <Tag c="blue">{m.intentName}</Tag>}{m.confidence != null && <ConfBar v={m.confidence} />}{m.elapsedMs != null && <span>{m.trace?.length} 步 · {m.elapsedMs} ms</span>}</div>
              <div className="ai-ans">{m.reply}</div>
              {(m.cards || []).map((c, i) => <Card key={i} c={c} limits={limits} go={go} />)}
              {m.advice?.length > 0 && <div className="ai-adv">{m.advice.map((a, i) => <div key={i}>{a}</div>)}</div>}
              {m.suggestions?.length > 0 && <div className="ai-follow" onClick={e => e.stopPropagation()}><span>接着问：</span>{m.suggestions.map(s => <span key={s} className="chip" onClick={() => send(s)}>{s}</span>)}</div>}
            </div></div>)}
        {busy && <div className="ai-msg"><div className="av ai spin">智</div><div className="bub ai think"><div className="st on">◌ 识别意图并调用工具…</div></div></div>}
      </div>
      <div className="ai-input">
        <input className="ipt" value={input} disabled={busy} placeholder="说点什么，例如：金湖厂2号鼓风机状态 / 给金湖厂2#鼓风机生成维修工单" onChange={e => setInput(e.target.value)} onKeyDown={e => e.key === 'Enter' && send()} />
        <button className="btn" disabled={busy || !input.trim()} onClick={() => send()}>{busy ? '处理中…' : '发送'}</button>
      </div>
    </Panel>

    <div className="grid" style={{ gridTemplateRows: '1fr auto', minHeight: 0 }}>
      <Panel title="工具调用轨迹" ext={sel && <span>“{sel.q?.slice(0, 14)}”</span>}>
        {!sel ? <div className="empty">发送消息后，这里展示助手的意图识别与工具调用过程（含耗时）</div> : <Trace steps={sel.trace || []} total={sel.elapsedMs} />}
      </Panel>
      <Panel title="安全与权限">
        <div style={{ fontSize: 12, lineHeight: 1.8, color: '#9cc9f0' }}>
          <div>· 所有工具按当前组织视角的数据权限取数，越权厂站直接拦截</div>
          <div>· 大模型只输出意图与查询口径（DSL），不生成 SQL</div>
          <div>· 建单、控制等写操作只生成草稿，<b className="hl">必须人工确认</b></div>
        </div>
      </Panel>
    </div>
  </div>
}

function Card({ c, limits, go }) {
  const stop = e => e.stopPropagation()
  if (c.type === 'ask') return <div className="ai-card" onClick={stop}><div className="ct"><span>问数结果</span><span>{c.result?.rows?.length} 行</span></div>
    <AutoChart result={c.result} limits={limits} height={220} /></div>
  if (c.type === 'devices') return <div className="ai-card" onClick={stop}><div className="ct"><span>设备台账</span><span>共 {c.total} 台{c.total > c.list.length ? `，显示健康度最低 ${c.list.length} 台` : ''}</span></div>
    {c.list.map(d => <div key={d.id} className="ai-dev"><b title={d.name}>{d.plant} · {d.name}</b><span>{statusTag(d.status)}</span>
      <div><div className="hb"><i style={{ width: d.health + '%', background: d.health < 60 ? 'var(--red)' : d.health < 75 ? 'var(--yellow)' : 'var(--green)' }} /></div></div>
      <span className="num" style={{ textAlign: 'right' }}>健康 {d.health.toFixed(1)}</span></div>)}</div>
  if (c.type === 'alarms') return <div className="ai-card" onClick={stop}><div className="ct"><span>预警</span><span>共 {c.total} 条</span></div>
    {c.list.map(a => <div key={a.id} className="ai-li">{lvTag(a.level)}<b title={a.content}>{a.plantName} · {a.title}</b>{statusTag(a.status)}<span>{tm(a.createdAt)}</span></div>)}
    <div className="flex" style={{ justifyContent: 'flex-end', marginTop: 6 }}><button className="btn ghost" onClick={() => go('/biz/work/home')}>去业务系统</button></div></div>
  if (c.type === 'workorders') return <div className="ai-card" onClick={stop}><div className="ct"><span>工单</span><span>共 {c.total} 条</span></div>
    {c.list.map(w => <div key={w.id} className="ai-li"><span className="num">{w.code}</span><b title={w.title}>{w.plantName} · {w.title}</b>{statusTag(w.status)}</div>)}
    <div className="flex" style={{ justifyContent: 'flex-end', marginTop: 6 }}><button className="btn ghost" onClick={() => go('/biz/work/home')}>去业务系统</button></div></div>
  if (c.type === 'docs') return <div className="ai-card" onClick={stop}><div className="ct"><span>知识库</span><span>{c.list.length} 篇</span></div>
    {c.list.map(k => <div key={k.code} className="ai-doc"><div className="h"><Tag c="yellow">{k.category}</Tag><b>{k.title}</b></div><div className="c">{k.content}</div><div className="s">出处：{k.source} · {k.version}</div></div>)}</div>
  if (c.type === 'nav') return <div className="ai-card" onClick={stop}><div className="flex"><b style={{ color: '#fff' }}>{c.name}</b><span className="muted" style={{ flex: 1 }}>{c.desc}</span>
    <button className="btn" onClick={() => go(c.path)}>打开页面 ›</button></div></div>
  if (c.type === 'draft') return <DraftCard c={c} />
  return null
}

function DraftCard({ c }) {
  const [d, setD] = useState({ ...c.draft })
  const [wo, setWo] = useState(null)
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)
  const set = (k, v) => setD(x => ({ ...x, [k]: v }))
  const create = async () => {
    if (!d.plantId) { setMsg('请先选择厂站'); return }
    setBusy(true); setMsg('')
    try { setWo(await api.workorderCreate({ ...d, plantId: Number(d.plantId), priority: Number(d.priority), status: 'draft' })) } catch (e) { setMsg(e.message) } finally { setBusy(false) }
  }
  const dispatch = async () => {
    setBusy(true)
    try { setWo(await api.workorderUpdate(wo.id, { status: 'pending', assignee: d.assignee })) } catch (e) { setMsg(e.message) } finally { setBusy(false) }
  }
  return <div className="ai-card" onClick={e => e.stopPropagation()}>
    <div className="ct"><span>工单草稿 · 需人工确认</span><Tag c="yellow">AI 起草</Tag></div>
    <div className="ai-form">
      {c.plants?.length > 0 && <><label>厂站</label><select className="ipt" value={d.plantId || ''} disabled={!!wo} onChange={e => set('plantId', e.target.value)}>
        <option value="">请选择</option>{c.plants.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></>}
      <label>标题</label><input className="ipt" value={d.title} disabled={!!wo} onChange={e => set('title', e.target.value)} />
      <label>类型/优先级</label><div className="flex" style={{ gap: 8 }}>
        <select className="ipt" value={d.type} disabled={!!wo} onChange={e => set('type', e.target.value)}>{['维修', '巡检', '保养', '工艺调整', '安全'].map(t => <option key={t}>{t}</option>)}</select>
        <select className="ipt" value={d.priority} disabled={!!wo} onChange={e => set('priority', e.target.value)}><option value={1}>紧急（4h）</option><option value={2}>重要（24h）</option><option value={3}>一般（72h）</option></select>
        <input className="ipt" value={d.assignee} disabled={wo?.status === 'pending'} onChange={e => set('assignee', e.target.value)} placeholder="处理人" /></div>
      <label>内容</label><textarea className="ipt" rows={4} value={d.content} disabled={!!wo} onChange={e => set('content', e.target.value)} />
    </div>
    <div className="flex" style={{ justifyContent: 'flex-end', marginTop: 8 }}>
      {wo && <span style={{ marginRight: 'auto', fontSize: 13 }}>{wo.status === 'draft' ? '📝 已写入草稿' : '✓ 已确认派发'} <b className="num">{wo.code}</b> {statusTag(wo.status)}</span>}
      {msg && <span className="no" style={{ fontSize: 12 }}>{msg}</span>}
      {!wo && <button className="btn" disabled={busy} onClick={create}>确认生成草稿</button>}
      {wo?.status === 'draft' && <button className="btn" disabled={busy} onClick={dispatch}>人工确认并派发</button>}
    </div>
  </div>
}
