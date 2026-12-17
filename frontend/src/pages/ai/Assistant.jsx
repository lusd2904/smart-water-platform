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
const CROSS_COMMANDS = [
  { tag: '交接', q: '帮我生成今日交接班简报' },
  { tag: '水利', q: '当前超汛限水库有哪些' },
  { tag: '供水', q: '供水CJJ92漏损和MNF情况' },
  { tag: '预警', q: '今天有哪些未处理的预警' },
]
const EXAMPLES = [
  ...CROSS_COMMANDS.map(c => c.q),
  '金湖厂2号鼓风机状态',
  '上周各厂处理水量排名',
  '给金湖厂2#鼓风机生成维修工单',
  '出水总氮超标怎么处理',
  '我的待办工单',
  '打开视觉算法',
  '你能做什么',
]
const THINK = ['识别意图', '权限校验并调用工具', '组织回答']
let seq = 0

const CARD_LABEL = { ask: '问数结果', devices: '设备台账', alarms: '预警列表', workorders: '工单列表', docs: '知识库', nav: '页面导航', draft: '工单草稿' }

const csvCell = v => {
  const s = v == null || v === '' || (typeof v === 'number' && !Number.isFinite(v)) ? '--' : String(v)
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

function downloadBlob(content, filename, mime) {
  const blob = new Blob([content], { type: mime })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = filename
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

function cardSummaryText(cards = []) {
  if (!cards?.length) return '--'
  return cards.map(c => {
    const label = CARD_LABEL[c.type] || c.type || '卡片'
    if (c.type === 'ask') return `${label}(${c.result?.rows?.length ?? 0}行)`
    if (c.total != null) return `${label}(${c.total}条)`
    if (c.list) return `${label}(${c.list.length}条)`
    if (c.type === 'draft') return `${label}(${c.draft?.title || '草稿'})`
    if (c.type === 'nav') return `${label}(${c.name || c.path || '--'})`
    return label
  }).join('；')
}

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
    if (workspace !== 'chat') setWorkspace('chat')
    const at = new Date().toISOString()
    setInput(''); setMsgs(m => [...m, { id: ++seq, me: true, text: q, at }]); setBusy(true)
    const t0 = Date.now()
    try {
      const r = await aiApi.assistant(q, '/ai/assistant')
      await new Promise(ok => setTimeout(ok, Math.max(0, 700 - (Date.now() - t0))))
      const m = { id: ++seq, q, at: new Date().toISOString(), ...r }
      setMsgs(x => [...x, m]); setSel(m)
    } catch (e) { setMsgs(x => [...x, { id: ++seq, q, at: new Date().toISOString(), reply: '请求失败：' + e.message, cards: [], trace: [] }]) } finally { setBusy(false) }
  }

  const asked = msgs.filter(m => m.me).length
  const denied = msgs.filter(m => m.trace?.some(t => t.kind === 'guard')).length
  const drafts = msgs.filter(m => !m.me).reduce((n,m)=>n+(m.cards||[]).filter(c=>c.type==='draft').length,0)

  const qaPairs = useMemo(() => {
    const pairs = []
    for (let i = 0; i < msgs.length; i++) {
      const m = msgs[i]
      if (!m.me) continue
      const next = msgs[i + 1] && !msgs[i + 1].me ? msgs[i + 1] : null
      pairs.push({ idx: pairs.length + 1, qMsg: m, aMsg: next })
    }
    return pairs
  }, [msgs])

  const chatSummary = useMemo(() => {
    const answers = msgs.filter(m => !m.me)
    const intents = [...new Set(answers.map(a => a.intentName).filter(Boolean))]
    const advices = [...new Set(answers.flatMap(a => a.advice || []).filter(Boolean))]
    const latest = answers[answers.length - 1] || null
    const cardTotal = answers.reduce((n, a) => n + (a.cards?.length || 0), 0)
    return {
      rounds: qaPairs.length,
      answered: answers.length,
      intents,
      advices,
      latestReply: latest?.reply || '',
      cardTotal,
      drafts,
      denied,
    }
  }, [msgs, qaPairs.length, drafts, denied])

  const canExport = qaPairs.length > 0
  const exportTip = canExport ? '导出当前会话问答记录' : '暂无问答记录，请先发送提问'

  const exportChatCsv = () => {
    if (!canExport) return
    const headers = ['轮次', '提问时间', '提问内容', '识别意图', '意图置信度(%)', '耗时(ms)', '工具步数', '助手回复', '建议措施', '关联卡片', '是否越权拦截']
    const rows = qaPairs.map(({ idx, qMsg, aMsg }) => {
      const guarded = aMsg?.trace?.some(t => t.kind === 'guard')
      return [
        idx,
        tm(qMsg.at),
        qMsg.text,
        aMsg?.intentName,
        aMsg?.confidence != null && Number.isFinite(aMsg.confidence) ? Math.round(aMsg.confidence * 100) : null,
        aMsg?.elapsedMs,
        aMsg ? (aMsg.trace?.length ?? 0) : null,
        aMsg?.reply,
        aMsg?.advice?.length ? aMsg.advice.join('；') : null,
        aMsg ? cardSummaryText(aMsg.cards) : null,
        aMsg ? (guarded ? '是' : '否') : null,
      ]
    })
    const lines = [headers.map(csvCell).join(','), ...rows.map(r => r.map(csvCell).join(','))]
    downloadBlob('\uFEFF' + lines.join('\n'), `值班AI助手问答记录_${new Date().toISOString().slice(0, 10)}.csv`, 'text/csv;charset=utf-8')
  }

  const exportChatMarkdown = () => {
    if (!canExport) return
    const nowStr = new Date().toISOString().slice(0, 19).replace('T', ' ')
    const lines = [
      '# 值班 AI 助手交接与问答纪要',
      '',
      `- 导出时间：${nowStr}`,
      `- 值班人员：${me?.user?.name || '--'}`,
      `- 组织视角：${org?.name || '--'}（覆盖 ${plants.length} 座厂站）`,
      `- 智能引擎：${engine.name}`,
      '',
      '## 对话结构化摘要',
      `- 提问轮次：${chatSummary.rounds} 次（已回复 ${chatSummary.answered} 条）`,
      `- 涉及意图：${chatSummary.intents.length ? chatSummary.intents.join('、') : '--'}`,
      `- 关联卡片：${chatSummary.cardTotal} 项 · 工单草稿：${chatSummary.drafts} 份 · 越权拦截：${chatSummary.denied} 次`,
      `- 关键建议：${chatSummary.advices.length ? chatSummary.advices.join('；') : '--'}`,
      '',
      '## 问答记录明细',
      '',
      ...qaPairs.flatMap(({ idx, qMsg, aMsg }) => {
        const block = [
          `### Q${idx}（${tm(qMsg.at)}）：${qMsg.text}`,
          aMsg
            ? [
                `- **识别意图**：${aMsg.intentName || '--'}（置信度 ${aMsg.confidence != null ? Math.round(aMsg.confidence * 100) + '%' : '--'}，耗时 ${aMsg.elapsedMs ?? '--'} ms）`,
                `- **助手回复**：${aMsg.reply || '--'}`,
                `- **关联卡片**：${cardSummaryText(aMsg.cards)}`,
                `- **处理建议**：${aMsg.advice?.length ? aMsg.advice.join('；') : '--'}`,
                aMsg.trace?.length ? `- **工具轨迹**：${aMsg.trace.map(t => `${t.name}(${t.ms ?? 0}ms)`).join(' → ')}` : '- **工具轨迹**：--',
              ].join('\n')
            : '- **状态**：处理中或未返回回复（--）',
          '',
        ]
        return block
      }),
    ]
    downloadBlob(lines.join('\n'), `值班AI助手问答纪要_${new Date().toISOString().slice(0, 10)}.md`, 'text/markdown;charset=utf-8')
  }

  return <div className="grid ai-stage" style={{ gridTemplateRows: 'auto auto minmax(0,1fr)' }}>
    <HudKpis>
      <HudKpi k="可调用能力" icon="cpu" v={TOOLS.length} n={0} unit="项" sub="查询类直接执行，写操作只出草稿" />
      <HudKpi k="数据范围" icon="factory" v={plants.length} n={0} unit="座厂" sub={org?.name || '当前组织视角'} />
      <HudKpi k="本次会话" icon="search" kind="dual" sv={[{ k: '提问', v: asked, unit: '次', n: 0 }, { k: '越权拦截', v: denied, unit: '次', n: 0 }]} />
      <HudKpi k="意图置信度" icon="spark" kind="gauge" v={sel?.confidence != null ? Math.round(sel.confidence * 100) : null} n={0} unit="%"
        pct={sel?.confidence != null ? sel.confidence * 100 : 0} ringColor="var(--hud-ai)" sub={sel?.intentName || '提问后显示'} />
      <HudKpi k="工具调用" icon="bot" kind="dual" sv={[{ k: '步数', v: sel ? sel.trace?.length || 0 : null, unit: '步', n: 0 }, { k: '耗时', v: sel?.elapsedMs, unit: 'ms', n: 0 }]} />
    </HudKpis>

    <div className="subp-workspace-tabs" role="group" aria-label="助手工作区与跨域快捷指令">
      <button type="button" aria-pressed={workspace === 'duty'} onClick={() => setWorkspace('duty')}>全水循环异常排查向导</button>
      <button type="button" aria-pressed={workspace === 'chat'} onClick={() => setWorkspace('chat')}>智能问答 · {asked} 次提问</button>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6, marginLeft: 8 }} role="group" aria-label="顶部跨域快捷指令">
        <span style={{ fontSize: 11, color: 'var(--hud-t3)' }}>快捷指令：</span>
        {CROSS_COMMANDS.map(cmd => (
          <button key={cmd.q} type="button" disabled={busy}
            style={{ padding: '4px 9px', fontSize: 11.5 }}
            onClick={() => send(cmd.q)} title={`点击即问：${cmd.q}`}>
            <b style={{ color: 'var(--hud-primary)', marginRight: 4 }}>{cmd.tag}</b>{cmd.q}
          </button>
        ))}
      </div>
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
        <HudPanel title="跨域快捷追问" icon="compass" ext="点击即问" style={{ flex: 'none' }}>
          <div className="ai-sugg">
            {CROSS_COMMANDS.map(cmd => (
              <div key={cmd.q} className="it" onClick={() => !busy && send(cmd.q)} title={cmd.q}>
                <HudTag c="cyan">{cmd.tag}</HudTag><span className="t">{cmd.q}</span><Icon n="chevRight" s={14} />
              </div>
            ))}
          </div>
        </HudPanel>
        <HudPanel title="可调用能力" icon="layers" ext={<span><b className="num">{TOOLS.length}</b> 项</span>} flex={1}>
          <div className="ai-tools">{TOOLS.map(([ic, n, d, w]) => <div key={n} className={'ai-tool' + (w ? ' w' : '')}>
            <span className="ic"><Icon n={ic} s={15} /></span><div><b>{n}</b><span>{d}</span></div></div>)}</div>
        </HudPanel>
      </div>

      <HudPanel ai title={<>AI 助手<EngineBadge /></>} ext={<div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
        <PageAbility nav2="AI助手" />
        <button type="button" className="hud-btn ghost sm" disabled={!canExport} title={canExport ? '导出当前问答记录（UTF-8 CSV）' : exportTip}
          onClick={exportChatCsv}><Icon n="file" s={12} />导出 CSV</button>
        <button type="button" className="hud-btn ghost sm" disabled={!canExport} title={canExport ? '导出当前问答纪要（Markdown）' : exportTip}
          onClick={exportChatMarkdown}><Icon n="book" s={12} />导出 Markdown</button>
      </div>} noPad bodyStyle={{ overflow: 'hidden' }}>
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
          <input className="ipt" value={input} disabled={busy} placeholder="说点什么，例如：帮我生成今日交接班简报 / 当前超汛限水库有哪些" onChange={e => setInput(e.target.value)} onKeyDown={e => e.key === 'Enter' && send()} />
          <button className="hud-btn" disabled={busy || !input.trim()} onClick={() => send()}><Icon n="send" s={14} />{busy ? '处理中…' : '发送'}</button>
        </div>
      </HudPanel>

      <div className="ai-col">
        <HudPanel ai title="对话结构化摘要" icon="list" style={{ flex: 'none', maxHeight: 230 }}
          ext={<div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <button type="button" className="hud-btn ghost sm" disabled={!canExport} title={canExport ? '导出 CSV' : exportTip} onClick={exportChatCsv}><Icon n="file" s={12} />CSV</button>
            <button type="button" className="hud-btn ghost sm" disabled={!canExport} title={canExport ? '导出 Markdown' : exportTip} onClick={exportChatMarkdown}><Icon n="book" s={12} />MD</button>
          </div>}>
          {!canExport ? <div className="hud-empty" style={{ padding: '10px 0' }}>提问后自动提炼对话意图、关键结论与建议摘要</div> : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6, fontSize: 12 }}>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                <HudTag c="cyan">问答 {chatSummary.rounds} 轮</HudTag>
                <HudTag c="ai">卡片 {chatSummary.cardTotal} 项</HudTag>
                <HudTag c={chatSummary.drafts ? 'amber' : 'gray'}>草稿 {chatSummary.drafts}</HudTag>
                {chatSummary.denied > 0 && <HudTag c="red">拦截 {chatSummary.denied}</HudTag>}
              </div>
              {chatSummary.intents.length > 0 && (
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4, alignItems: 'center' }}>
                  <span style={{ color: 'var(--hud-t3)' }}>涉及意图：</span>
                  {chatSummary.intents.map(it => <HudTag key={it} c="cyan">{it}</HudTag>)}
                </div>
              )}
              {chatSummary.latestReply && (
                <div style={{ color: 'var(--hud-t1)', lineHeight: 1.5, borderLeft: '2px solid var(--hud-primary)', paddingLeft: 8 }}>
                  <span style={{ color: 'var(--hud-t3)' }}>最新回复：</span>{chatSummary.latestReply}
                </div>
              )}
              {chatSummary.advices.length > 0 && (
                <div className="ai-adv" style={{ marginTop: 2 }}>
                  {chatSummary.advices.slice(0, 3).map((adv, idx) => <div key={idx}>{adv}</div>)}
                </div>
              )}
            </div>
          )}
        </HudPanel>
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
