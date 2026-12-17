import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../../api'
import { useApp } from '../../ctx'
import { statusTag } from '../../components/ui'
import { HudChart, HudDeepLink, HudKpi, HudKpis, HudKv, HudPanel, HudTag, Icon } from '../../components/hud'
import { aiApi } from './api'
import { chartOption, ChatRow, ConfBar, EngineBadge, PageAbility, ThinkSteps, limitMap, lvTag, tm, Trace, useEngine } from './common'
import DutyWorkbench from './subpro/DutyWorkbench'
import './ai.css'

// T23 · D AI 研判范式：顶部 KPI + 左栏上下文 / 可调用能力 + 中央对话 + 右栏工具调用轨迹 / 安全与权限
// 写操作（均为原页面已有调用）：工单草稿 workorderCreate(draft) → 人工确认派发 workorderUpdate(pending)；预警 / 工单办理深链业务系统具体子页
const TOOLS = [
  ['chart', '智能问数', '指标语义层 + DSL 取数，自动出图'],
  ['cpu', '设备查询', '设备台账、状态、健康度'],
  ['alert', '预警查询', '按厂站 / 类别 / 状态查预警'],
  ['clipboard', '工单查询', '待办、草稿、处理中工单'],
  ['book', '知识检索', '规程、预案、标准、案例，答案带出处'],
  ['compass', '页面导航', '一句话打开平台页面'],
  ['file', '工单草稿', '写操作只生成草稿，必须人工确认', 'w'],
]
const EXAMPLES = ['金湖厂2号鼓风机状态', '有哪些未处理的预警', '上周各厂处理水量排名', '给金湖厂2#鼓风机生成维修工单', '出水总氮超标怎么处理', '我的待办工单', '打开视觉算法', '你能做什么']
const THINK = ['识别意图', '权限校验并调用工具', '组织回答']
let seq = 0

export default function Assistant() {
  const { me, org } = useApp()
  const engine = useEngine()
  const go = useNavigate()
  const [msgs, setMsgs] = useState([])
  const [input, setInput] = useState('')
  const [busy, setBusy] = useState(false)
  const [think, setThink] = useState(0)
  const [sel, setSel] = useState(null)
  const [plants, setPlants] = useState([])
  const [defs, setDefs] = useState([])
  const [workspace, setWorkspace] = useState('duty')
  const limits = useMemo(() => limitMap(defs), [defs])
  const ref = useRef()
  useEffect(() => { api.plants().then(setPlants).catch(() => {}); api.metricDefs().then(setDefs).catch(() => {}) }, [])
  useEffect(() => { ref.current?.scrollTo({ top: ref.current.scrollHeight, behavior: 'smooth' }) }, [msgs, busy])
  useEffect(() => {
    if (!busy) return
    setThink(0)
    const t = setInterval(() => setThink(x => Math.min(x + 1, THINK.length - 1)), 260)
    return () => clearInterval(t)
  }, [busy])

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

  const asked = msgs.filter(m => m.me).length
  const denied = msgs.filter(m => m.trace?.some(t => t.kind === 'guard')).length
  const drafts = msgs.filter(m => !m.me).reduce((n,m)=>n+(m.cards||[]).filter(c=>c.type==='draft').length,0)
  return <div className="grid ai-stage" style={{ gridTemplateRows: 'auto auto minmax(0,1fr)' }}>
    <HudKpis>
      <HudKpi k="可调用能力" icon="cpu" v={TOOLS.length} n={0} unit="项" sub="查询类直接执行，写操作只出草稿" />
      <HudKpi k="数据范围" icon="factory" v={plants.length} n={0} unit="座厂" sub={org?.name || '当前组织视角'} />
      <HudKpi k="本次会话" icon="search" kind="dual" sv={[{ k: '提问', v: asked, unit: '次', n: 0 }, { k: '越权拦截', v: denied, unit: '次', n: 0 }]} />
      <HudKpi k="意图置信度" icon="spark" kind="gauge" v={sel?.confidence != null ? Math.round(sel.confidence * 100) : null} n={0} unit="%"
        pct={sel?.confidence != null ? sel.confidence * 100 : 0} ringColor="var(--hud-ai)" sub={sel?.intentName || '提问后显示'} />
      <HudKpi k="工具调用" icon="bot" kind="dual" sv={[{ k: '步数', v: sel ? sel.trace?.length || 0 : null, unit: '步', n: 0 }, { k: '耗时', v: sel?.elapsedMs, unit: 'ms', n: 0 }]} />
    </HudKpis>

    <div className="subp-workspace-tabs" role="group" aria-label="助手工作区">
      <button type="button" aria-pressed={workspace === 'duty'} onClick={() => setWorkspace('duty')}>全水循环异常排查向导</button>
      <button type="button" aria-pressed={workspace === 'chat'} onClick={() => setWorkspace('chat')}>智能问答 · {asked} 次提问</button>
      <span>排查记录 → 人工复核 → 跨班次交接</span>
    </div>
    <div className="subp-workspace" hidden={workspace !== 'duty'}>
      {me?.user?.id != null && org?.id != null ? <DutyWorkbench key={JSON.stringify([me.user.id, org.id])} scope={JSON.stringify([me.user.id, org.id])} operator={me.user.name || ''} organization={org.name || '当前组织'} /> : <div className="hud-empty">正在载入当前账户与组织…</div>}
    </div>
    <div className="grid ai-chat-grid" hidden={workspace !== 'chat'} style={{ gridTemplateColumns: '300px minmax(0,1fr) 400px' }}>
      <div className="ai-col">
        <HudPanel title="当前上下文" icon="user" style={{ flex: 'none' }}>
          <div className="ai-ctx"><span>用户</span><b>{me?.user?.name || '--'}</b><span>组织视角</span><b>{org?.name || '--'}</b>
            <span>数据范围</span><b>{plants.length} 座厂{plants.length > 0 && plants.length <= 3 ? `（${plants.map(p => p.shortName).join('、')}）` : ''}</b>
            <span>模型</span><b>{engine.name}</b><span>本会话草稿</span><b>{drafts} · persisted: false</b><span>写操作保护</span><b>仅出草稿，须人工确认</b></div>
        </HudPanel>
        <HudPanel title="可调用能力" icon="layers" ext={<span><b className="num">{TOOLS.length}</b> 项</span>} flex={1}>
          <div className="ai-tools">{TOOLS.map(([ic, n, d, w]) => <div key={n} className={'ai-tool' + (w ? ' w' : '')}>
            <span className="ic"><Icon n={ic} s={15} /></span><div><b>{n}</b><span>{d}</span></div></div>)}</div>
        </HudPanel>
      </div>

      <HudPanel ai title={<>AI 助手<EngineBadge /></>} ext={<PageAbility nav2="AI助手" />} noPad bodyStyle={{ overflow: 'hidden' }}>
        <div className="ai-chat" ref={ref}>
          <ChatRow>
            <div>你好{me?.user?.name ? `，${me.user.name}` : ''}。我是 <b className="t-ai">{engine.name}</b>，可以在你的数据权限范围内帮你查数据、查设备、查预警，或起草工单（只生成草稿，需你确认）。</div>
            <div className="ai-sub">试试：</div>
            <div className="hud-chips">{EXAMPLES.map(x => <span key={x} className="hud-chip" onClick={() => send(x)}>{x}</span>)}</div>
          </ChatRow>
          {msgs.map(m => m.me ? <ChatRow key={m.id} me>{m.text}</ChatRow>
            : <ChatRow key={m.id} wide className={'click' + (sel?.id === m.id ? ' act' : '') + (m.trace?.some(t => t.kind === 'guard') ? ' deny' : '')} onClick={() => setSel(m)}>
              <div className="ai-meta">{m.intentName && <HudTag c="cyan">{m.intentName}</HudTag>}{m.confidence != null && <ConfBar v={m.confidence} w={160} />}
                {m.elapsedMs != null && <span className="t-muted"><span className="num">{m.trace?.length}</span> 步 · <span className="num">{m.elapsedMs}</span> ms</span>}</div>
              <div>{m.reply}</div>
              {(m.cards || []).map((c, i) => <Card key={i} c={c} limits={limits} go={go} />)}
              {m.advice?.length > 0 && <div className="ai-adv">{m.advice.map((a, i) => <div key={i}>{a}</div>)}</div>}
              {m.suggestions?.length > 0 && <div onClick={e => e.stopPropagation()}><div className="ai-sub">接着问：</div>
                <div className="hud-chips">{m.suggestions.map(s => <span key={s} className="hud-chip" onClick={() => send(s)}>{s}</span>)}</div></div>}
            </ChatRow>)}
          {busy && <ChatRow busy><ThinkSteps steps={THINK} cur={think} /></ChatRow>}
        </div>
        <div className="ai-input">
          <input className="ipt" value={input} disabled={busy} placeholder="说点什么，例如：金湖厂2号鼓风机状态 / 给金湖厂2#鼓风机生成维修工单" onChange={e => setInput(e.target.value)} onKeyDown={e => e.key === 'Enter' && send()} />
          <button className="hud-btn" disabled={busy || !input.trim()} onClick={() => send()}><Icon n="send" s={14} />{busy ? '处理中…' : '发送'}</button>
        </div>
      </HudPanel>

      <div className="ai-col">
        <HudPanel ai title="工具调用轨迹" icon="route" flex={1} ext={sel && <span title={sel.q}>“{sel.q?.slice(0, 14)}”</span>}>
          {!sel ? <div className="hud-empty">发送消息后，这里展示助手的意图识别与工具调用过程（含耗时）</div> : <Trace steps={sel.trace || []} total={sel.elapsedMs} />}
        </HudPanel>
        <HudPanel title="安全与权限" icon="shield" style={{ flex: 'none' }}>
          <div className="ai-rules">
            <div><Icon n="lock" s={13} c="var(--hud-primary)" />所有工具按当前组织视角的数据权限取数，越权厂站直接拦截</div>
            <div><Icon n="db" s={13} c="var(--hud-primary)" />大模型只输出意图与查询口径（DSL），不生成 SQL</div>
            <div><Icon n="checkSq" s={13} c="var(--hud-ai)" />建单、控制等写操作只生成草稿，<b className="t-ai">必须人工确认</b></div>
          </div>
        </HudPanel>
      </div>
    </div>
  </div>
}

function Card({ c, limits, go }) {
  const stop = e => e.stopPropagation()
  if (c.type === 'ask') return <div className="ai-card" onClick={stop}><div className="ct"><span>问数结果</span><span>{c.result?.rows?.length} 行</span></div>
    <AssistantChart result={c.result} limits={limits} height={220} /></div>
  if (c.type === 'devices') return <div className="ai-card" onClick={stop}><div className="ct"><span>设备台账</span><span>共 {c.total} 台{c.total > c.list.length ? `，显示健康度最低 ${c.list.length} 台` : ''}</span></div>
    {c.list.map(d => <div key={d.id} className="ai-dev"><b title={d.name}>{d.plant} · {d.name}</b><span>{statusTag(d.status)}</span>
      <div><div className="hud-bar-track"><div className={'hud-bar-fill ' + (d.health < 60 ? 'danger' : d.health < 75 ? 'warn' : 'ok')} style={{ width: d.health + '%' }} /></div></div>
      <span className="num" style={{ textAlign: 'right' }}>健康 {d.health.toFixed(1)}</span></div>)}
    <div className="ai-cardf"><HudDeepLink inline to="/biz/equip/ledger" params={c.list.length === 1 ? { id: c.list[0].id, plantId: c.list[0].plantId } : undefined}>设备台账 · 去业务系统办理</HudDeepLink></div></div>
  if (c.type === 'alarms') return <div className="ai-card" onClick={stop}><div className="ct"><span>预警</span><span>共 {c.total} 条</span></div>
    {c.list.map(a => <div key={a.id} className="ai-li">{lvTag(a.level)}<b title={a.content}>{a.plantName} · {a.title}</b>{statusTag(a.status)}<span className="num">{tm(a.createdAt)}</span></div>)}
    <div className="ai-cardf"><HudDeepLink inline to="/biz/work/alarms" params={c.list.length === 1 ? { status: 'all', id: c.list[0].id, plantId: c.list[0].plantId } : undefined}>预警处置 · 去业务系统办理</HudDeepLink></div></div>
  if (c.type === 'workorders') return <div className="ai-card" onClick={stop}><div className="ct"><span>工单</span><span>共 {c.total} 条</span></div>
    {c.list.map(w => <div key={w.id} className="ai-li"><span className="num">{w.code}</span><b title={w.title}>{w.plantName} · {w.title}</b>{statusTag(w.status)}</div>)}
    <div className="ai-cardf"><HudDeepLink inline to="/biz/order/workorders" params={c.list.length === 1 ? { id: c.list[0].id, plantId: c.list[0].plantId } : undefined}>工单管理 · 去业务系统办理</HudDeepLink></div></div>
  if (c.type === 'docs') return <div className="ai-card" onClick={stop}><div className="ct"><span>知识库</span><span>{c.list.length} 篇</span></div>
    {c.list.map(k => <div key={k.code} className="ai-doc"><div className="h"><HudTag c="amber">{k.category}</HudTag><b>{k.title}</b></div><details><summary>展开原文切片 · {k.source} · {k.version}</summary><div className="c">{k.content}</div></details><div className="s">出处：{k.source} · 版本：{k.version}</div></div>)}</div>
  if (c.type === 'nav') return <div className="ai-card" onClick={stop}><div className="ai-form-row"><b style={{ color: 'var(--hud-t1)' }}>{c.name}</b><span className="t-muted" style={{ flex: 1 }}>{c.desc}</span>
    <button className="hud-btn sm" onClick={() => go(c.path)}>打开页面<Icon n="chevRight" s={13} /></button></div></div>
  if (c.type === 'draft') return <DraftCard c={c} />
  return null
}

function AssistantChart({ result, limits, height }) {
  const option = useMemo(() => {
    const base = chartOption(result, limits)
    return base ? { ...base, animation: false, animationDuration: 0, animationDurationUpdate: 0 } : null
  }, [result, limits])
  if (!result?.rows?.length) return <div className="hud-empty">该时间范围内没有数据</div>
  if (result.query?.chart === 'kpi' || !option) return <HudKv cols={Math.min(3, result.columns.length)} items={result.columns.map(c => ({ k: c.name, v: result.rows[0]?.[c.key], unit: c.unit, n: 2 }))} />
  return <HudChart option={option} height={height} />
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
    setBusy(true); setMsg('')
    try { setWo(await api.workorderUpdate(wo.id, { status: 'pending', assignee: d.assignee })) } catch (e) { setMsg(e.message) } finally { setBusy(false) }
  }
  return <div className="ai-card ai-draftcard" onClick={e => e.stopPropagation()}>
    <div className="ct"><span>工单草稿 · 需人工确认</span><HudTag c="ai" icon="spark">AI 起草</HudTag></div>
    <div className="ai-form">
      {c.plants?.length > 0 && <><label>厂站</label><select className="ipt" value={d.plantId || ''} disabled={!!wo} onChange={e => set('plantId', e.target.value)}>
        <option value="">请选择</option>{c.plants.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></>}
      <label>标题</label><input className="ipt" value={d.title} disabled={!!wo} onChange={e => set('title', e.target.value)} />
      <label>类型/优先级</label><div className="ai-form-row">
        <select className="ipt" value={d.type} disabled={!!wo} onChange={e => set('type', e.target.value)}>{['维修', '巡检', '保养', '工艺调整', '安全'].map(t => <option key={t}>{t}</option>)}</select>
        <select className="ipt" value={d.priority} disabled={!!wo} onChange={e => set('priority', e.target.value)}><option value={1}>紧急（4h）</option><option value={2}>重要（24h）</option><option value={3}>一般（72h）</option></select>
        <input className="ipt" value={d.assignee} disabled={wo?.status === 'pending'} onChange={e => set('assignee', e.target.value)} placeholder="处理人" /></div>
      <label>内容</label><textarea className="ipt" rows={4} value={d.content} disabled={!!wo} onChange={e => set('content', e.target.value)} />
    </div>
    <div className="ai-cardf">
      {wo && <span className="st"><Icon n={wo.status === 'draft' ? 'file' : 'check'} s={14} c={wo.status === 'draft' ? 'var(--hud-warn)' : 'var(--hud-ok)'} />
        {wo.status === 'draft' ? '已写入草稿' : '已确认派发'} <b className="num">{wo.code}</b> {statusTag(wo.status)}</span>}
      {wo && <HudDeepLink inline to="/biz/order/workorders" params={{ id: wo.id, plantId: wo.plantId }}>查看工单流转</HudDeepLink>}
      {!wo && <button className="hud-btn sm" disabled={busy} onClick={create}><Icon n="clipboard" s={13} />确认生成草稿</button>}
      {wo?.status === 'draft' && <button className="hud-btn ai sm" disabled={busy} onClick={dispatch}><Icon n="dispatch" s={13} />人工确认并派发</button>}
    </div>
    {msg && <div className="ai-err"><Icon n="alert" s={13} />{msg}</div>}
  </div>
}
