import React, { useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../../api'
import { useApp } from '../../ctx'
import { HudChart, HudDeepLink, HudKpi, HudKpis, HudKv, HudPanel, HudTag, Icon } from '../../components/hud'
import { aiApi } from './api'
import { AskContext, KnowledgeReferences, useEntityContext } from './pro/Ask'
import { contextualQuestion } from './pro/domain'
import { chartOption, ChatRow, ConfBar, DslView, EngineBadge, PageAbility, ResultTable, ThinkSteps, Verdict, dslRows, exportCSV, focusKey, isAdmin, limitMap, rangeText, useEngine } from './common'
import './ai.css'
import './p5c.css'

// T23 · D AI 研判范式：顶部 KPI + 左（推荐问题 / 可问指标）+ 中（问数会话）+ 右（AI 结论卡 / 明细）
// 写操作：原「保存为报表」改为深链到 业务系统 › 基础配置 › AI 智能报表 办理
const GLOBAL_SUGGEST = [
  { tag: '供水', q: '今日供水量与压力合格率' },
  { tag: '供水', q: '本月漏损率' },
  { tag: '排水', q: '当前积水点与超警戒液位' },
  { tag: '水利', q: '当前超汛限水库有哪些' },
  { tag: '集团', q: '最近未关闭告警有几条' },
]
const SUGGEST = [
  ...GLOBAL_SUGGEST,
  { tag: '排名', q: '上周各厂处理水量排名' },
  { tag: '趋势', q: '金湖厂近7天出水总氮趋势' },
  { tag: '能耗', q: '本月吨水电耗最高的厂' },
  { tag: '水质', q: '昨天各厂出水COD平均值' },
  { tag: '药耗', q: '近30天哪个厂PAC用量最多' },
  { tag: '实时', q: '今天平江厂进水氨氮变化' },
  { tag: '对比', q: '近14天各厂药耗对比' },
  { tag: '汇总', q: '东湖厂昨天出水氨氮' },
  { tag: '漏损', q: '按 CJJ 92 口径计算近30天各 DMA 漏损率，并溯源高危 DMA 的夜间最小流量、压力突降与疑似漏点' },
  { tag: '达标', q: '按 GB 18918 对标近30天各污水厂进出水水质、达标率与吨水电耗，列出偏离项' },
  { tag: '联排', q: '预演未来暴雨情景下厂站网河联排，比较泵站启停、调蓄与河道水位约束' },
  { tag: '二供', q: '排查二次供水泵房清洗消毒是否逾期，并关联低余氯点位、采样时间与末梢压力' },
]
const THINK = ['理解问题语义', '匹配指标语义层与厂站', '生成查询口径并做权限校验', '取数计算', '生成结论与图表']
const REPORT = '/biz/config/ai-report'

let seq = 0
const onePlant = dsl => dsl?.plantIds?.length === 1 ? dsl.plantIds[0] : undefined

export default function Ask() {
  const { me } = useApp()
  const context = useEntityContext()
  const [msgs, setMsgs] = useState([{ id: ++seq, role: 'ai', welcome: true }])
  const [input, setInput] = useState('')
  const [busy, setBusy] = useState(false)
  const [think, setThink] = useState(0)
  const [sel, setSel] = useState(null)
  const [defs, setDefs] = useState([])
  const [plants, setPlants] = useState([])
  const [catalog, setCatalog] = useState([])
  const [spatial, setSpatial] = useState(null)
  const engine = useEngine().name
  const listRef = useRef()
  const limits = useMemo(() => limitMap(defs), [defs])
  useEffect(() => { if (context.prompt) setInput(context.prompt) }, [context.prompt])

  useEffect(() => {
    api.metricDefs().then(setDefs).catch(() => {})
    api.plants().then(setPlants).catch(() => {})
    aiApi.askCatalog().then(r=>setCatalog(r.items||[])).catch(()=>{})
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
      const actualQuestion = contextualQuestion(q, context, plants)
      const r = await aiApi.query(actualQuestion)
      if (/地图|空间|附近|管段|排口|排水户|高风险/.test(q)) aiApi.p5Spatial(q).then(setSpatial).catch(()=>setSpatial({items:[],note:"空间检索暂不可用。",caliber:"演示口径，非考核"}))
      await new Promise(ok => setTimeout(ok, Math.max(0, 1300 - (Date.now() - t0))))
      const m = { id: ++seq, role: 'ai', q, knowledgeQuery: actualQuestion, answer: r.answer, dsl: r.dsl, result: r.result, ms: Date.now() - t0, denied: r.denied, confidence: r.confidence, followUps: r.followUps, advice: r.advice }
      setMsgs(x => [...x, m]); if (r.result) setSel(m)
    } catch (e) {
      setMsgs(x => [...x, { id: ++seq, role: 'ai', q, answer: '查询失败：' + e.message }])
    } finally { setBusy(false) }
  }

  const asked = msgs.filter(m => m.role === 'user')
  const answered = msgs.filter(m => m.role === 'ai' && m.result).length
  const history = asked.slice(-6).reverse()
  return <div className="grid ai-stage ai-pro-page" style={{ gridTemplateRows: 'auto auto minmax(0,1fr)' }}>
    <HudKpis>
      <HudKpi k="语义层指标" icon="db" v={catalog.length || defs.length} unit="项" sub="全板块扩展指标目录" />
      <HudKpi k="可问厂站" icon="factory" v={plants.length} unit="座" sub="按当前组织视角的数据权限" />
      <HudKpi k="本次会话提问" icon="search" v={asked.length} unit="次" sub={`取数成功 ${answered} 次`} />
      <HudKpi k="口径置信度" icon="spark" kind="gauge" v={sel?.confidence != null ? Math.round(sel.confidence * 100) : null} unit="%"
        pct={sel?.confidence != null ? sel.confidence * 100 : 0} ringColor="var(--hud-ai)" sub={sel ? '当前选中回答' : '提问后显示'} />
      <HudKpi k="当前结果" icon="list" kind="dual" sv={[{ k: '结果行数', v: sel?.result ? sel.result.rows.length : null, n: 0 }, { k: '耗时', v: sel ? sel.ms / 1000 : null, unit: 's', n: 1 }]} />
    </HudKpis>

    <AskContext context={context} busy={busy} onAsk={ask} />

    <div className="grid ai-fill" style={{ gridTemplateColumns: '300px minmax(0,1fr) 440px' }}>
      <div className="ai-col">
        <HudPanel title="推荐问题" icon="compass" ext="点击即问" flex={1}>
          <div className="ai-sugg">{SUGGEST.map(s => <div key={s.q} className="it" onClick={() => ask(s.q)}>
            <HudTag c="cyan">{s.tag}</HudTag><span className="t">{s.q}</span><Icon n="chevRight" s={14} /></div>)}</div>
        </HudPanel>
        <HudPanel title="可问指标" icon="db" ext={<span>语义层 <b className="num">{catalog.length || defs.length}</b> 项</span>} flex={1}>
          {!(catalog.length||defs.length) ? <div className="hud-empty">暂无已登记指标</div> :
            <div className="hud-chips">{(catalog.length?catalog:defs).map(d => <span key={d.code} className="hud-chip" title={d.synonyms ? '也可说：' + d.synonyms : ''}
              onClick={() => setInput(v => v + d.name)}>{d.name}</span>)}</div>}
          {spatial && <div className="p5c-list"><b>空间 / 业务检索 · {spatial.total ?? spatial.items?.length ?? 0} 条</b>{spatial.note&&<small>{spatial.note}</small>}{spatial.items?.slice(0,12).map(x=><div key={x.type+"-"+x.id}><b>{x.type} · {x.name}</b><span>{x.location||"--"}</span></div>)}<small>{spatial.caliber}</small></div>}
          {history.length > 0 && <><div className="ai-sub">最近提问</div>
            {history.map(h => <div key={h.id} className="ai-hist" onClick={() => ask(h.text)}><Icon n="refresh" s={12} />{h.text}</div>)}</>}
        </HudPanel>
      </div>

      <HudPanel ai title={<>智能问数<EngineBadge /></>} ext={<PageAbility nav2="智能问数" />} noPad bodyStyle={{ overflow: 'hidden' }}>
        <div className="ai-chat" ref={listRef}>
          {msgs.map(m => m.role === 'user'
            ? <ChatRow key={m.id} me>{m.text}</ChatRow>
            : m.welcome ? <ChatRow key={m.id}><Welcome name={engine} onAsk={ask} busy={busy} /></ChatRow>
              : <Answer key={m.id} m={m} active={sel?.id === m.id} onSelect={() => setSel(m)} defs={defs} plants={plants} limits={limits} admin={isAdmin(me)} onAsk={ask} />)}
          {busy && <ChatRow busy><ThinkSteps steps={THINK} cur={think} /></ChatRow>}
        </div>
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6, padding: '8px 16px 0', borderTop: '1px solid rgba(0,170,255,.15)' }}>
          <span style={{ fontSize: 11, color: 'var(--hud-t3)', flexShrink: 0 }}>全域快捷问句：</span>
          <div className="hud-chips" style={{ flex: 1, minWidth: 0 }}>
            {GLOBAL_SUGGEST.map(s => (
              <button key={s.q} type="button" className="hud-chip" disabled={busy}
                style={{ cursor: busy ? 'not-allowed' : 'pointer', opacity: busy ? 0.55 : 1 }}
                onClick={() => ask(s.q)} title={`点击即查：${s.q}`}>
                <b style={{ color: 'var(--hud-primary)', marginRight: 4 }}>{s.tag}</b>{s.q}
              </button>
            ))}
          </div>
        </div>
        <div className="ai-input">
          <input className="ipt" value={input} placeholder="输入你的问题，例如：今日供水量与压力合格率" disabled={busy}
            onChange={e => setInput(e.target.value)} onKeyDown={e => e.key === 'Enter' && ask()} />
          <button className="hud-btn" disabled={busy || !input.trim()} onClick={() => ask()}><Icon n="send" s={14} />{busy ? '分析中…' : '发送'}</button>
        </div>
      </HudPanel>

      <Detail m={sel} limits={limits} defs={defs} plants={plants} />
    </div>
  </div>
}

function Welcome({ name, onAsk, busy }) {
  return <>
    <div>你好，我是 <b className="t-ai">{name}</b>。用一句话描述你想看的指标，我会自动理解问题、生成查询口径、在你的数据权限范围内取数，并给出结论和图表。</div>
    <div className="ai-sub">全域快捷问句（点击即查）：</div>
    <div className="hud-chips">{GLOBAL_SUGGEST.map(s => <span key={s.q} className="hud-chip" onClick={() => !busy && onAsk(s.q)}><b style={{ color: 'var(--hud-primary)', marginRight: 4 }}>{s.tag}</b>{s.q}</span>)}</div>
  </>
}

function Answer({ m, active, onSelect, defs, plants, limits, admin, onAsk }) {
  const [open, setOpen] = useState(false)
  const [raw, setRaw] = useState(false)
  const [references, setReferences] = useState([])
  const [knowledgeError, setKnowledgeError] = useState('')
  useEffect(() => {
    let alive = true
    setReferences([]); setKnowledgeError('')
    aiApi.knowledge({ q: m.knowledgeQuery || m.q }).then(r => {
      if (alive) setReferences(r.list || [])
    }).catch(e => { if (alive) setKnowledgeError(e.message || '知识检索失败') })
    return () => { alive = false }
  }, [m.id, m.knowledgeQuery, m.q])
  const stop = e => e.stopPropagation()
  return <ChatRow wide className={(m.result ? 'click' : '') + (active ? ' act' : '') + (m.denied ? ' deny' : '')} onClick={onSelect}>
    <div>{m.denied && <HudTag c="red" icon="lock" style={{ marginRight: 6 }}>数据权限拦截</HudTag>}{m.answer}</div>
    <KnowledgeReferences references={references} error={knowledgeError} question={m.q} />
    {m.result && <>
      <div className="ai-meta"><HudTag c="cyan" icon="calendar">{rangeText(m.dsl?.timeRange)}</HudTag>
        <span><b className="num">{m.result.rows.length}</b> 条结果</span><span>耗时 <b className="num">{(m.ms / 1000).toFixed(1)}</b>s</span>
        {m.confidence != null && <ConfBar v={m.confidence} label="口径置信度" w={200} />}</div>
      <div className="ai-chartbox"><AskChart result={m.result} limits={limits} height={230} /></div>
      <div className="ai-acts" onClick={stop}>
        <button className="hud-btn ghost sm" onClick={() => setOpen(!open)}><Icon n={open ? 'chevDown' : 'chevRight'} s={13} />查询口径</button>
        {admin && open && <button className="hud-btn ghost sm" onClick={() => setRaw(!raw)}><Icon n="file" s={13} />{raw ? '隐藏' : '查看'} DSL 原文</button>}
        <button type="button" className="hud-btn ghost sm" disabled={!m.result?.rows?.length}
          title={m.result?.rows?.length ? '导出本条问答数据明细 CSV' : '当前回答无明细数据，不可导出'}
          onClick={() => m.result?.rows?.length && exportCSV(m.result, m.q)}><Icon n="file" s={13} />导出 CSV</button>
        <span style={{ flex: 1 }} />
        <HudDeepLink inline to={REPORT} params={{ plantId: onePlant(m.dsl), prompt: m.q }}>保存为报表 · 去业务系统办理</HudDeepLink>
      </div>
      {m.followUps?.length > 0 && <div className="ai-follow" onClick={stop}><span>继续追问：</span>
        <div className="hud-chips">{m.followUps.map(f => <span key={f} className="hud-chip" onClick={() => onAsk(f)}>{f}</span>)}</div></div>}
      {open && <div onClick={stop}><DslView q={m.dsl} defs={defs} plants={plants} scopeCount={plants.length} />
        {raw && <pre className="ai-raw">{JSON.stringify(m.dsl, null, 2)}</pre>}
        <div className="ai-tip">依据说明：模型只生成结构化查询口径，指标须在语义层登记、厂站经数据权限校验后才执行取数，不直接生成 SQL。</div></div>}
    </>}
    {!m.result && m.dsl && <div className="ai-tip">（已识别口径，但未通过校验）</div>}
  </ChatRow>
}

function AskChart({ result, limits, height }) {
  const option = useMemo(() => {
    const base = chartOption(result, limits)
    return base ? { ...base, animation: false, animationDuration: 0, animationDurationUpdate: 0 } : null
  }, [result, limits])
  if (!result?.rows?.length) return <div className="hud-empty">该时间范围内没有数据</div>
  if (result.query?.chart === 'kpi' || !option) return <HudKv cols={Math.min(3, result.columns.length)} items={result.columns.map(c => ({ k: c.name, v: result.rows[0]?.[c.key], unit: c.unit, n: 2 }))} />
  return <HudChart option={option} height={height} />
}

function Detail({ m, limits, defs, plants }) {
  const r = m?.result
  const fk = focusKey(r)
  const vals = (r?.rows || []).map(x => x[fk]).filter(v => v != null)
  const col = r?.columns.find(c => c.key === fk)
  const mx = vals.length ? Math.max(...vals) : null, mn = vals.length ? Math.min(...vals) : null
  const rows = dslRows(m?.dsl, defs, plants, plants.length)
  const canExport = Boolean(r?.rows?.length && r?.columns?.length)
  const exportTip = !m
    ? '请先在左侧或对话栏发起提问后再导出 CSV'
    : !r
      ? '当前选中回答没有明细数据，暂不可导出'
      : !r.rows?.length
        ? '当前结果为空（0 行），暂不可导出'
        : '导出当前数据明细（UTF-8 CSV）'
  return <div className="ai-col">
    <HudPanel ai title="问数研判结论" ext={m && <span title={m.q}>“{m.q.slice(0, 14)}”</span>} flex={1.15}>
      {!m ? <div className="hud-empty">提问后，这里给出结论、口径依据与建议</div> : <>
        <Verdict conclusion={m.answer} confidence={m.confidence} advice={m.advice || []}
          basis={rows.slice(0, 3).map(([k, v]) => `${k}：${v}`)}
          extra={<HudDeepLink inline to={REPORT} params={{ plantId: onePlant(m.dsl), prompt: m.q }}>存为报表模板</HudDeepLink>} />
        {r && <div style={{ marginTop: 12 }}><HudKv cols={3} items={[
          { k: '结果行数', v: r.rows.length, n: 0 },
          { k: `${col?.name || '指标'} · 最大`, v: mx, unit: col?.unit, n: mx > 100 ? 0 : 3 },
          { k: `${col?.name || '指标'} · 最小`, v: mn, unit: col?.unit, n: mn > 100 ? 0 : 3 },
        ]} /></div>}
      </>}
    </HudPanel>
    <HudPanel title="数据明细" icon="list" flex={1} ext={
      <button type="button" className="hud-btn ghost sm" disabled={!canExport} title={exportTip}
        onClick={() => canExport && exportCSV(r, m.q)}>
        <Icon n="file" s={13} />{canExport ? '导出 CSV' : '导出 CSV（无数据）'}
      </button>
    }>
      {r ? (r.rows?.length ? <ResultTable result={r} limits={limits} /> : <div className="hud-empty">当前查询无明细数据行，暂不可导出</div>)
        : <div className="hud-empty">{m ? '当前回答未返回结构化表格数据，暂不可导出' : '提问后在这里查看明细数据'}</div>}
    </HudPanel>
  </div>
}
