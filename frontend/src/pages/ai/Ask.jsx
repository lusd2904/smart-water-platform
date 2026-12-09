import React, { useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../../api'
import { useApp } from '../../ctx'
import { Panel, Stat, fmt } from '../../components/ui'
import { aiApi } from './api'
import { AutoChart, ConfBar, DslView, EngineBadge, PageAbility, ResultTable, exportCSV, focusKey, isAdmin, limitMap, rangeText, useEngine } from './common'
import './ai.css'

const SUGGEST = [
  { tag: '排名', q: '上周各厂处理水量排名' },
  { tag: '趋势', q: '金湖厂近7天出水总氮趋势' },
  { tag: '能耗', q: '本月吨水电耗最高的厂' },
  { tag: '水质', q: '昨天各厂出水COD平均值' },
  { tag: '药耗', q: '近30天哪个厂PAC用量最多' },
  { tag: '实时', q: '今天平江厂进水氨氮变化' },
  { tag: '对比', q: '近14天各厂药耗对比' },
  { tag: '汇总', q: '东湖厂昨天出水氨氮' },
]
const THINK = ['理解问题语义', '匹配指标语义层与厂站', '生成查询口径并做权限校验', '取数计算', '生成结论与图表']

let seq = 0

export default function Ask() {
  const { me } = useApp()
  const [msgs, setMsgs] = useState([{ id: ++seq, role: 'ai', welcome: true }])
  const [input, setInput] = useState('')
  const [busy, setBusy] = useState(false)
  const [think, setThink] = useState(0)
  const [sel, setSel] = useState(null)
  const [defs, setDefs] = useState([])
  const [plants, setPlants] = useState([])
  const engine = useEngine().name
  const listRef = useRef()
  const limits = useMemo(() => limitMap(defs), [defs])

  useEffect(() => {
    api.metricDefs().then(setDefs).catch(() => {})
    api.plants().then(setPlants).catch(() => {})
  }, [])
  useEffect(() => { listRef.current?.scrollTo({ top: listRef.current.scrollHeight, behavior: 'smooth' }) }, [msgs, busy])
  useEffect(() => {
    if (!busy) return
    setThink(0); const t = setInterval(() => setThink(x => Math.min(x + 1, THINK.length - 1)), 380)
    return () => clearInterval(t)
  }, [busy])

  const ask = async q => {
    q = (q ?? input).trim()
    if (!q || busy) return
    setInput('')
    setMsgs(m => [...m, { id: ++seq, role: 'user', text: q }])
    setBusy(true)
    const t0 = Date.now()
    try {
      const r = await aiApi.query(q)
      await new Promise(ok => setTimeout(ok, Math.max(0, 1300 - (Date.now() - t0))))
      const m = { id: ++seq, role: 'ai', q, answer: r.answer, dsl: r.dsl, result: r.result, ms: Date.now() - t0, denied: r.denied, confidence: r.confidence, followUps: r.followUps, advice: r.advice }
      setMsgs(x => [...x, m]); if (r.result) setSel(m)
    } catch (e) {
      setMsgs(x => [...x, { id: ++seq, role: 'ai', q, answer: '查询失败：' + e.message }])
    } finally { setBusy(false) }
  }

  const history = msgs.filter(m => m.role === 'user').slice(-6).reverse()
  return <div className="grid ai-ask" style={{ gridTemplateColumns: '340px 1fr 480px' }}>
    <div className="grid" style={{ gridTemplateRows: '1fr 300px', minHeight: 0 }}>
      <Panel title="推荐问题" ext={<span>点击即问</span>}>
        <div className="ai-sugg">{SUGGEST.map(s => <div key={s.q} className="it" onClick={() => ask(s.q)}>
          <span className="tg">{s.tag}</span><span>{s.q}</span><i>›</i></div>)}</div>
      </Panel>
      <Panel title="可问指标" ext={<span>语义层 {defs.length} 项</span>}>
        <div className="ai-chips">{defs.map(d => <span key={d.code} className="chip" title={d.synonyms ? '也可说：' + d.synonyms : ''}
          onClick={() => setInput(v => v + d.name)}>{d.name}</span>)}</div>
        {history.length > 0 && <><div className="ai-sub">最近提问</div>
          {history.map(h => <div key={h.id} className="ai-hist" onClick={() => ask(h.text)}>↻ {h.text}</div>)}</>}
      </Panel>
    </div>

    <Panel title={<>智能问数<EngineBadge /></>} ext={<PageAbility nav2="智能问数" />} bodyStyle={{ display: 'flex', flexDirection: 'column', padding: 0 }}>
      <div className="ai-msgs" ref={listRef}>
        {msgs.map(m => m.role === 'user'
          ? <div key={m.id} className="ai-msg me"><div className="av me">我</div><div className="bub me">{m.text}</div></div>
          : <div key={m.id} className="ai-msg"><div className="av ai">智</div>
            {m.welcome ? <Welcome name={engine} onAsk={ask} /> :
              <Answer m={m} active={sel?.id === m.id} onSelect={() => setSel(m)} defs={defs} plants={plants} limits={limits} admin={isAdmin(me)} onAsk={ask} />}
          </div>)}
        {busy && <div className="ai-msg"><div className="av ai spin">智</div><div className="bub ai think">
          {THINK.map((t, i) => <div key={t} className={'st ' + (i < think ? 'ok' : i === think ? 'on' : '')}>{i < think ? '✓' : i === think ? '◌' : '·'} {t}</div>)}
        </div></div>}
      </div>
      <div className="ai-input">
        <input className="ipt" value={input} placeholder="输入你的问题，例如：上周各厂处理水量排名" disabled={busy}
          onChange={e => setInput(e.target.value)} onKeyDown={e => e.key === 'Enter' && ask()} />
        <button className="btn" disabled={busy || !input.trim()} onClick={() => ask()}>{busy ? '分析中…' : '发送'}</button>
      </div>
    </Panel>

    <Detail m={sel} limits={limits} />
  </div>
}

function Welcome({ name, onAsk }) {
  return <div className="bub ai">
    <div className="ai-ans">你好，我是 <b className="hl">{name}</b>。用一句话描述你想看的指标，我会自动理解问题、生成查询口径、在你的数据权限范围内取数，并给出结论和图表。</div>
    <div className="muted" style={{ margin: '8px 0 6px' }}>可以这样问：</div>
    <div className="flex" style={{ flexWrap: 'wrap', gap: 8 }}>
      {SUGGEST.slice(0, 3).map(s => <button key={s.q} className="btn ghost" onClick={() => onAsk(s.q)}>{s.q}</button>)}
    </div>
  </div>
}

function Answer({ m, active, onSelect, defs, plants, limits, admin, onAsk }) {
  const [open, setOpen] = useState(false)
  const [raw, setRaw] = useState(false)
  const [saving, setSaving] = useState(false)
  const [name, setName] = useState(m.q)
  const [saved, setSaved] = useState(null)
  const save = async () => {
    const q = { ...m.dsl }
    if (q.timeRange?.preset) q.timeRange = { preset: q.timeRange.preset } // 相对时间，运行时重算
    if (!q.plantIds || q.plantIds.length >= plants.length) delete q.plantIds // 未指定厂站则按运行时视角
    try {
      const t = await api.reportSave({ name, prompt: m.q, dsl: JSON.stringify(q) })
      setSaved({ ok: true, text: `已保存为报表模板「${t.name}」，可在「业务系统 › 基础配置 › AI 智能报表」中运行` }); setSaving(false)
    } catch (e) { setSaved({ ok: false, text: '保存失败：' + e.message }) }
  }
  return <div className={'bub ai ans' + (active ? ' act' : '') + (m.denied ? ' deny' : '')} onClick={onSelect}>
    <div className="ai-ans">{m.denied && <b className="no">⛔ 数据权限拦截　</b>}{m.answer}</div>
    {m.result && <>
      <div className="ai-meta"><span>{rangeText(m.dsl?.timeRange)}</span><span>{m.result.rows.length} 条结果</span><span>耗时 {(m.ms / 1000).toFixed(1)}s</span>
        {m.confidence != null && <ConfBar v={m.confidence} label="口径置信度" />}</div>
      <div className="ai-chart"><AutoChart result={m.result} limits={limits} height={250} /></div>
      <div className="ai-acts" onClick={e => e.stopPropagation()}>
        <button className={'btn ghost' + (open ? ' on' : '')} onClick={() => setOpen(!open)}>{open ? '▾' : '▸'} 查询口径</button>
        {admin && open && <button className="btn ghost" onClick={() => setRaw(!raw)}>{raw ? '隐藏' : '查看'} DSL 原文</button>}
        <span style={{ flex: 1 }} />
        {saved?.ok ? <span className="ok">✓ {saved.text}</span> : <button className="btn" onClick={() => setSaving(!saving)}>☆ 保存为报表</button>}
      </div>
      {m.advice?.length > 0 && <div className="ai-adv">{m.advice.map((a, i) => <div key={i}>{a}</div>)}</div>}
      {m.followUps?.length > 0 && <div className="ai-follow" onClick={e => e.stopPropagation()}><span>继续追问：</span>
        {m.followUps.map(f => <span key={f} className="chip" onClick={() => onAsk(f)}>{f}</span>)}</div>}
      {saving && !saved?.ok && <div className="ai-save" onClick={e => e.stopPropagation()}>
        <span className="muted">报表名称</span><input className="ipt" value={name} onChange={e => setName(e.target.value)} />
        <button className="btn" disabled={!name.trim()} onClick={save}>确认保存</button><button className="btn ghost" onClick={() => setSaving(false)}>取消</button>
        {saved && !saved.ok && <span style={{ color: 'var(--red)' }}>{saved.text}</span>}
      </div>}
      {open && <div onClick={e => e.stopPropagation()}><DslView q={m.dsl} defs={defs} plants={plants} scopeCount={plants.length} />
        {raw && <pre className="ai-raw">{JSON.stringify(m.dsl, null, 2)}</pre>}
        <div className="muted" style={{ fontSize: 12, marginTop: 4 }}>依据说明：模型只生成结构化查询口径，指标须在语义层登记、厂站经数据权限校验后才执行取数，不直接生成 SQL。</div></div>}
    </>}
    {!m.result && m.dsl && <div className="muted" style={{ marginTop: 6 }}>（已识别口径，但未通过校验）</div>}
  </div>
}

function Detail({ m, limits }) {
  const r = m?.result
  const fk = focusKey(r)
  const vals = (r?.rows || []).map(x => x[fk]).filter(v => v != null)
  const col = r?.columns.find(c => c.key === fk)
  return <div className="grid" style={{ gridTemplateRows: '136px 1fr', minHeight: 0 }}>
    <Panel title="结果概览">
      <div className="stats" style={{ gridTemplateColumns: '96px 1fr 1fr' }}>
        <Stat k="结果行数" v={r ? r.rows.length : '--'} />
        <Stat k={`${col?.name || '指标'}·最大`} v={vals.length ? fmt(Math.max(...vals), Math.max(...vals) > 100 ? 0 : 3) : '--'} unit={col?.unit} />
        <Stat k={`${col?.name || '指标'}·最小`} v={vals.length ? fmt(Math.min(...vals), Math.min(...vals) > 100 ? 0 : 3) : '--'} unit={col?.unit} />
      </div>
    </Panel>
    <Panel title="数据明细" ext={r && <button className="btn ghost" onClick={() => exportCSV(r, m.q)}>导出 CSV</button>}>
      {r ? <>
        <div className="ai-q">“{m.q}”</div>
        <ResultTable result={r} limits={limits} />
      </> : <div className="empty">提问后在这里查看明细数据</div>}
    </Panel>
  </div>
}
