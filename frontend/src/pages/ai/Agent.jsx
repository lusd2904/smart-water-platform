import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../api'
import { Chart, Panel, Tag, fmt, statusTag } from '../../components/ui'
import { aiApi } from './api'
import { ConfBar, EngineBadge, LV, PageAbility, Seg, tm } from './common'
import './ai.css'

const EV = { metric: ['指标', 'blue'], model: ['模型', 'green'], doc: ['知识', 'yellow'], device: ['设备', 'orange'], case: ['案例', 'red'] }
const VERDICT = [['agree', '同意签发'], ['revise', '修改后签发'], ['reject', '驳回']]

export default function Agent() {
  const [alarms, setAlarms] = useState(null)
  const [flt, setFlt] = useState('active')
  const [cur, setCur] = useState(null)
  const [ana, setAna] = useState(null)
  const [step, setStep] = useState(0)
  const [err, setErr] = useState('')

  const load = () => api.alarms({ source: 'ai' }).then(r => { setAlarms(r.list); return r.list })
  useEffect(() => {
    load().then(l => {
      const first = l.find(a => a.status !== 'closed') || l[0]
      if (first) pick(first)
    }).catch(e => setErr(e.message))
    // eslint-disable-next-line
  }, [])
  const pick = async a => {
    setCur(a); setAna(null); setStep(0); setErr('')
    try { setAna(await aiApi.agentAnalyze(a.id)) } catch (e) { setErr(e.message) }
  }
  useEffect(() => {
    if (!ana) return
    let i = 0; const t = setInterval(() => { i++; setStep(i); if (i >= 4) clearInterval(t) }, 450)
    return () => clearInterval(t)
  }, [ana])

  const list = (alarms || []).filter(a => flt === 'all' || (flt === 'active' ? a.status !== 'closed' : a.status === flt))
  const nTrace = ana?.trace?.length || 0
  return <div className="grid" style={{ gridTemplateColumns: '340px 1fr 440px' }}>
    <Panel title="AI 预警" ext={<span>{list.length} 条</span>} bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      <div style={{ marginBottom: 8 }}><Seg sm value={flt} onChange={setFlt} items={[['active', '待处置'], ['open', '未处理'], ['ack', '已确认'], ['all', '全部']]} /></div>
      <div style={{ flex: 1, overflow: 'auto', minHeight: 0 }}>
        {!alarms ? <div className="loading">{err || '加载中…'}</div> : !list.length ? <div className="empty">没有符合条件的 AI 预警</div> : list.map(a =>
          <div key={a.id} className={'ai-alarm' + (cur?.id === a.id ? ' on' : '')} onClick={() => pick(a)}>
            <div className="h"><Tag c={LV[a.level]?.[0]}>{LV[a.level]?.[1]}</Tag><b title={a.title}>{a.title}</b>{statusTag(a.status)}</div>
            <div className="c">{a.content}</div>
            <div className="m"><span>{a.plantName}</span><span>{a.category}</span><span>{tm(a.createdAt)}</span></div>
          </div>)}
      </div>
    </Panel>

    <div className="grid" style={{ gridTemplateRows: '96px 1fr 236px', minHeight: 0 }}>
      <Panel title={<>智能体执行路径{ana && <EngineBadge suffix={ana.agent} />}</>} ext={ana ? <span>多步骤规划 · 工具调用 · 总耗时 <b className="num hl">{ana.elapsedMs}</b> ms</span> : <PageAbility nav2="智能体研判" />}>
        {ana ? <div className="ai-pipe">{ana.trace.map((t, i) => <div key={i} className={'pn' + (step >= Math.ceil((i + 1) * 4 / nTrace) ? ' on' : '')} title={`${t.args || ''}\n${t.summary}`}>
          <b>{t.name}</b><span>{t.ms} ms</span></div>)}</div> : <div className="muted">{err || (cur ? '智能体规划中…' : '请选择一条预警')}</div>}
      </Panel>
      <Panel title="研判过程" ext={ana && <span>{ana.alarm.plantName} · {ana.alarm.category} · 预警#{ana.alarm.id}</span>}>
        {!ana ? <div className="loading">{err || (cur ? '智能体研判中…' : '请选择一条预警')}</div> :
          <div className="ai-steps">
            <StepCard n={1} title="观察" sub="OBSERVE" on={step >= 1}>
              {ana.observe.map((o, i) => <p key={i} className={i === 2 ? 'hl' : ''}>{o}</p>)}
            </StepCard>
            <StepCard n={2} title="证据" sub="EVIDENCE" on={step >= 2}>
              {ana.evidence.map((e, i) => <div key={i} className="ev">
                <div className="eh"><Tag c={EV[e.type]?.[1] || 'gray'}>{EV[e.type]?.[0] || e.type}</Tag><b title={e.name || e.ref}>{e.name || e.ref}</b>
                  {e.score != null && <span className="num sc">{Math.round(e.score * 100)}{e.type === 'device' ? '分' : '%'}</span>}</div>
                <div className="ed">{e.type === 'model' || e.type === 'device' ? `${e.ref} · ` : ''}{e.detail || e.desc}</div>
              </div>)}
            </StepCard>
            <StepCard n={3} title="推理" sub="REASONING" on={step >= 3}>
              {ana.reasoning.map((r, i) => <p key={i}>{r}</p>)}
              <div className="ai-scores">{(ana.scores || []).map(s => <div key={s.name} className="ai-score">
                <div className="n">{s.name}<b>{s.score}</b></div><div className="bar"><i style={{ width: s.score + '%' }} /></div><div className="d" title={s.desc}>{s.desc}</div></div>)}</div>
              <ConfBar v={ana.confidence} label="结论置信度" />
            </StepCard>
            <StepCard n={4} title="建议" sub="ADVICE" on={step >= 4}>
              {ana.advice.map((a, i) => <p key={i} className="adv"><b className="num">{i + 1}</b><span>{a}</span></p>)}
            </StepCard>
          </div>}
      </Panel>
      <Panel title="相关指标曲线（近72小时）" ext={ana && <span>{ana.alarm.plantName} · 绿色虚线=30天日均基线 · 红色虚线=排放限值</span>}>
        {ana && (ana.metrics.length ? <div className="ai-curves" style={{ gridTemplateColumns: `repeat(${Math.min(4, ana.metrics.length)},minmax(0,1fr))` }}>{ana.metrics.slice(0, 4).map(m => <MetricCurve key={m.code} m={m} />)}</div> : <div className="empty">该预警无关联指标曲线</div>)}
      </Panel>
    </div>

    <Draft ana={ana} onSigned={() => load()} />
  </div>
}

function StepCard({ n, title, sub, on, children }) {
  return <div className={'ai-step' + (on ? ' on' : '')}>
    <div className="sh"><span className="no num">0{n}</span><b>{title}</b><i>{sub}</i></div>
    <div className="sb">{on ? children : <div className="muted">等待中…</div>}</div>
  </div>
}

function MetricCurve({ m }) {
  const opt = useMemo(() => ({
    grid: { left: 46, right: 40, top: 12, bottom: 22 },
    xAxis: { type: 'category', data: m.series.map(p => p[0].slice(6)), axisLabel: { color: '#7fb0dd', interval: 23 }, boundaryGap: false },
    yAxis: { type: 'value', scale: true, splitNumber: 3 },
    series: [{ type: 'line', smooth: true, showSymbol: false, data: m.series.map(p => p[1]), lineStyle: { width: 2, color: m.trend === 'flat' ? '#2fb4ff' : '#ffc53d' },
      areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: m.trend === 'flat' ? 'rgba(47,180,255,.3)' : 'rgba(255,197,61,.3)' }, { offset: 1, color: 'rgba(0,0,0,0)' }] } },
      markLine: { symbol: 'none', data: [{ yAxis: m.base, lineStyle: { color: '#2ee6a6', type: 'dashed' }, label: { color: '#2ee6a6', formatter: '基线', position: 'end' } },
        ...(m.limit ? [{ yAxis: m.limit, lineStyle: { color: '#ff4d4f', type: 'dashed' }, label: { color: '#ff7875', formatter: '限值', position: 'end' } }] : [])] } }],
  }), [m])
  return <div className="ai-curve">
    <div className="ch"><b>{m.name}</b><span className="muted">{m.unit}</span>
      <span className={'z ' + m.trend}>{m.z > 0 ? '+' : ''}{m.z}σ</span><span className="num">{fmt(m.latest, m.latest > 100 ? 0 : 2)}</span></div>
    <div style={{ flex: 1, minHeight: 0 }}><Chart option={opt} /></div>
  </div>
}

function Draft({ ana, onSigned }) {
  const [form, setForm] = useState(null)
  const [wo, setWo] = useState(null)
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)
  const [verdict, setVerdict] = useState('agree')
  const [opinion, setOpinion] = useState('')
  const [reports, setReports] = useState([])
  useEffect(() => {
    setForm(ana ? { ...ana.draft } : null); setWo(null); setMsg(''); setOpinion(''); setVerdict('agree')
    if (ana) aiApi.agentReports({ alarmId: ana.alarm.id }).then(setReports).catch(() => setReports([]))
  }, [ana])
  const set = (k, v) => setForm(f => ({ ...f, [k]: v }))
  const create = async () => {
    setBusy(true); setMsg('')
    try { setWo(await api.workorderCreate({ ...form, priority: Number(form.priority), status: 'draft' })) } catch (e) { setMsg(e.message) } finally { setBusy(false) }
  }
  const confirm = async () => {
    setBusy(true)
    try { setWo(await api.workorderUpdate(wo.id, { status: 'pending', assignee: form.assignee })) } catch (e) { setMsg(e.message) } finally { setBusy(false) }
  }
  const sign = async () => {
    setBusy(true); setMsg('')
    try {
      const r = await aiApi.agentSign(ana.alarm.id, { agent: ana.agent, conclusion: ana.conclusion, confidence: ana.confidence, opinion, verdict, woCode: wo?.code || '' })
      setReports(x => [r, ...x]); onSigned?.()
    } catch (e) { setMsg(e.message) } finally { setBusy(false) }
  }
  return <Panel title="研判报告 · 工单草稿" ext={<Tag c="yellow">AI 生成 · 需人工确认</Tag>} bodyStyle={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
    {!form ? <div className="empty">选择预警后自动生成研判报告与处置工单草稿</div> : <>
      <div className="ai-conc"><div className="k">研判结论 · {ana.agent}</div><div>{ana.conclusion}</div>
        <ConfBar v={ana.confidence} label="置信度" /></div>
      <div className="ai-form">
        <label>工单标题</label><input className="ipt" value={form.title} disabled={!!wo} onChange={e => set('title', e.target.value)} />
        <label>类型/优先级</label><div className="flex" style={{ gap: 8 }}>
          <select className="ipt" value={form.type} disabled={!!wo} onChange={e => set('type', e.target.value)}>
            {['工艺调整', '维修', '巡检', '保养', '安全'].map(t => <option key={t}>{t}</option>)}</select>
          <select className="ipt" value={form.priority} disabled={!!wo} onChange={e => set('priority', e.target.value)}>
            <option value={1}>紧急（4h）</option><option value={2}>重要（24h）</option><option value={3}>一般（72h）</option></select></div>
        <label>建议处理人</label><input className="ipt" value={form.assignee} disabled={wo?.status === 'pending'} onChange={e => set('assignee', e.target.value)} />
        <label>处置内容</label><textarea className="ipt" rows={7} value={form.content} disabled={!!wo} onChange={e => set('content', e.target.value)} />
      </div>
      {wo && <div className="ai-wo">{wo.status === 'draft' ? '📝 已生成工单草稿' : '✓ 已确认派发'} <b className="num">{wo.code}</b> {statusTag(wo.status)}
        <div className="muted" style={{ fontSize: 12 }}>{wo.status === 'draft' ? '草稿不会自动流转，请核对后点击“人工确认并派发”。' : '工单已进入业务系统「我的工作」待办，由处理人接单。'}</div></div>}
      <div className="flex" style={{ justifyContent: 'flex-end' }}>
        {!wo && <button className="btn" disabled={busy} onClick={create}>生成工单草稿</button>}
        {wo?.status === 'draft' && <button className="btn" disabled={busy} onClick={confirm}>人工确认并派发</button>}
      </div>
      <div className="ai-sign">
        <div className="sh"><b>研判报告复核签发</b><span style={{ marginLeft: 'auto' }}><Seg sm value={verdict} onChange={setVerdict} items={VERDICT} /></span></div>
        <div className="flex" style={{ gap: 8 }}><input className="ipt" style={{ flex: 1 }} placeholder="复核意见（可选）" value={opinion} onChange={e => setOpinion(e.target.value)} />
          <button className="btn" disabled={busy} onClick={sign}>签发</button></div>
        {reports.slice(0, 3).map(r => <div key={r.id} className="rec">✓ {tm(r.createdAt)} {r.reviewer}「{VERDICT.find(v => v[0] === r.verdict)?.[1]}」{r.opinion && `：${r.opinion}`}{r.woCode && ` · 工单 ${r.woCode}`}</div>)}
      </div>
      {msg && <div style={{ color: 'var(--red)' }}>{msg}</div>}
    </>}
  </Panel>
}
