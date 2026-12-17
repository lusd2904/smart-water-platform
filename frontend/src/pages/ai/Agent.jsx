import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../api'
import { fmt, statusTag } from '../../components/ui'
import { HudChart, HudDeepLink, HudKpi, HudKpis, HudPanel, HudRankBar, HudTag, Icon } from '../../components/hud'
import { aiApi } from './api'
import { P5Agent, P5Overlay } from './P5Catalog'
import CausalChain from './pro/Agent'
import { useEntityContext } from './pro/Ask'
import { C, EngineBadge, PageAbility, Seg, Verdict, areaGrad, lvTag, tm } from './common'
import './ai.css'

// T23 · D AI 研判范式（样板 6）：顶部 KPI + 左栏研判队列 + 中央 4 步推理 / 证据曲线 / 结论卡（一键采纳）+ 右栏证据链 / 工单草稿与复核签发
// 写操作（均为原页面已有调用）：采纳→生成工单草稿（workorderCreate）、一键派单（workorderUpdate→pending）（研判报告复核签发 agentSign 已迁至业务系统「预警处置」详情，此处只读展示最近 3 条并深链跳转）
// 其余办理（预警处置、工单流转、模型管理）一律深链业务系统
const EV = { metric: ['指标', 'cyan'], model: ['模型', 'green'], doc: ['知识', 'amber'], device: ['设备', 'orange'], case: ['案例', 'red'] }
const VERDICT = [['agree', '同意签发'], ['revise', '修改后签发'], ['reject', '驳回']]
const STEPS = [['observe', '异常感知', 'PERCEPTION'], ['evidence', '证据诊断', 'DIAGNOSIS'], ['reasoning', '影响推演', 'SIMULATION'], ['advice', '指令草稿', 'DRAFT']]

export default function Agent() {
  const context = useEntityContext()
  const [alarms, setAlarms] = useState(null)
  const [flt, setFlt] = useState('active')
  const [cur, setCur] = useState(null)
  const [ana, setAna] = useState(null)
  const [step, setStep] = useState(0)
  const [err, setErr] = useState('')
  // 工单草稿 / 签发（随研判结果重置）
  const [form, setForm] = useState(null)
  const [wo, setWo] = useState(null)
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)
  const [reports, setReports] = useState([])
  const [showCatalog,setShowCatalog]=useState(false)

  const load = () => api.alarms({ source: 'ai' }).then(r => { setAlarms(r.list); return r.list })
  useEffect(() => {
    load().then(l => {
      const first = l.find(a => a.status !== 'closed') || l[0]
      if (first) pick(first)
    }).catch(e => { setErr(e.message); setAlarms([]) })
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
  useEffect(() => {
    setForm(ana ? { ...ana.draft } : null); setWo(null); setMsg('')
    if (ana) aiApi.agentReports({ alarmId: ana.alarm.id }).then(setReports).catch(() => setReports([]))
    else setReports([])
  }, [ana])

  const set = (k, v) => setForm(f => ({ ...f, [k]: v }))
  // 采纳 AI 建议：生成工单草稿（失败时抛出，HudAiCard 不置为已采纳）
  const create = async () => {
    setBusy(true); setMsg('')
    try { setWo(await api.workorderCreate({ ...form, priority: Number(form.priority), status: 'draft' })) } catch (e) { setMsg(e.message); throw e } finally { setBusy(false) }
  }
  // 一键派单：草稿 → 待处理
  const confirm = async () => {
    setBusy(true)
    try { setWo(await api.workorderUpdate(wo.id, { status: 'pending', assignee: form.assignee })) } catch (e) { setMsg(e.message) } finally { setBusy(false) }
  }

  const all = alarms || []
  const list = all.filter(a => flt === 'all' || (flt === 'active' ? a.status !== 'closed' : a.status === flt))
  const nActive = all.filter(a => a.status !== 'closed').length
  const nOpen = all.filter(a => a.status === 'open').length
  const nAck = all.filter(a => a.status === 'ack').length
  const nTrace = ana?.trace?.length || 0
  const plantId = ana?.alarm?.plantId ?? cur?.plantId
  const stepTools = i => (ana?.trace || []).filter((_, j) => Math.ceil((j + 1) * 4 / Math.max(1, nTrace)) === i + 1)

  return <><div className="grid ai-stage" style={{ gridTemplateRows: 'auto minmax(0,1fr)' }}>
    <HudKpis>
      <HudKpi k="AI 预警" icon="alert" v={alarms ? all.length : null} n={0} unit="条" sub={`待处置 ${alarms ? nActive : '--'} 条`} />
      <HudKpi k="未处理" icon="bell" v={alarms ? nOpen : null} n={0} unit="条" glow={nOpen ? 'danger' : undefined} color={nOpen ? 'var(--hud-danger)' : undefined} sub="需尽快研判处置" />
      <HudKpi k="已确认" icon="checkSq" v={alarms ? nAck : null} n={0} unit="条" sub="已确认、处置中" />
      <HudKpi k="研判置信度" icon="spark" kind="gauge" v={ana ? Math.round(ana.confidence * 100) : null} n={0} unit="%"
        pct={ana ? ana.confidence * 100 : 0} ringColor="var(--hud-ai)" sub={ana ? ana.agent : '选择预警后研判'} />
      <HudKpi k="智能体执行" icon="bot" kind="dual" sv={[{ k: '工具调用', v: ana ? nTrace : null, unit: '步', n: 0 }, { k: '总耗时', v: ana?.elapsedMs, unit: 'ms', n: 0 }]} />
    </HudKpis>

    <div className="grid ai-fill" style={{ gridTemplateColumns: '300px minmax(0,1fr) 380px' }}>
      <HudPanel title="实时异常研判队列" icon="alert" ext={<HudTag c="cyan"><span className="num">{list.length}</span> 条</HudTag>}>
        <div style={{ marginBottom: 10 }}><Seg value={flt} onChange={setFlt} items={[['active', '待处置'], ['open', '未处理'], ['ack', '已确认'], ['all', '全部']]} /></div>
        <div className="ai-scroll">
          {!alarms ? <div className="hud-empty">{err || '加载中…'}</div> : !list.length ? <div className="hud-empty">没有符合条件的 AI 预警</div> :
            <div className="hud-alerts">{list.map(a =>
              <div key={a.id} className={`hud-alert-row click lv${a.level || 4} ai-qrow${cur?.id === a.id ? ' on' : ''}`} onClick={() => pick(a)} title={a.content}>
                <div className="ai-qrow-b">
                  <div className="h">{lvTag(a.level)}<span className="hud-alert-title">{a.title}</span>{statusTag(a.status)}</div>
                  <div className="m"><span>{a.plantName}</span><span>{a.category}</span><span className="num">{tm(a.createdAt)}</span></div>
                </div>
              </div>)}</div>}
        </div>
        <div className="ai-foot">
          <HudDeepLink to="/biz/work/alarms" params={{ id: cur?.id, plantId: cur?.plantId }}>预警处置 · 去业务系统办理</HudDeepLink>
          <button className="hud-btn ghost sm" onClick={()=>setShowCatalog(true)}>四级模型与案例</button><HudDeepLink inline to="/biz/config/ai-models" params={{ plantId: cur?.plantId }}>管理 AI 模型与知识</HudDeepLink>
        </div>
      </HudPanel>

      <div className="ai-col">
        <HudPanel ai title={<>AI 智能体推理轨迹{ana && <EngineBadge suffix={ana.agent} />}</>} style={{ flex: '0 1 186px', minHeight: 0, maxHeight: 186 }}
          ext={ana ? <span>工具调用 <b className="num t-ai">{nTrace}</b> 步 · 总耗时 <b className="num t-ai">{ana.elapsedMs}</b> ms · {Math.min(step, 4)}/4 完成</span> : <PageAbility nav2="智能体研判" />}>
          {!ana ? <div className="hud-empty">{err || (cur ? '智能体规划中…' : '请选择一条预警')}</div> :
            <div className="ai-steps" aria-label="感知、诊断、推演与指令草稿协同研判流程">{STEPS.map(([k, t, sub], i) => {
              const tools = stepTools(i), ms = tools.reduce((s, x) => s + (x.ms || 0), 0)
              const on = step >= i + 1
              const state = on ? '已完成' : step === i ? '进行中' : '待执行'
              return <div key={k} className={'ai-step' + (on ? ' on' : '')} title={tools.map(x => `${x.name}：${x.summary || ''}`).join('\n')}>
                <div className="sh"><span className="no num">{i + 1}</span><b>{t}</b><i>{sub}</i><HudTag c={on ? 'green' : step === i ? 'cyan' : 'gray'}>{state}</HudTag><span className="ms num">{on ? ms + ' ms' : '等待'}</span></div>
                <div className="sb">{!on ? <span className="t-muted">等待中…</span> : <StepBody k={k} ana={ana} />}</div>
              </div>
            })}</div>}
        </HudPanel>

        <CausalChain analysis={ana} alarm={cur} context={context} />

        <HudPanel title="多源关联证据 · 相关指标曲线（近72小时）" icon="activity" flex={1}
          ext={ana && <span>{ana.alarm.plantName} · <span className="t-ok">绿虚线</span>=30天日均基线 · <span className="t-danger">红虚线</span>=排放限值</span>}>
          {!ana ? <div className="hud-empty">{err || '研判完成后展示关联指标曲线'}</div> : ana.metrics.length ?
            <div className="ai-curves" style={{ gridTemplateColumns: `repeat(${Math.min(2, ana.metrics.length)},minmax(0,1fr))` }}>
              {ana.metrics.slice(0, 4).map(m => <MetricCurve key={m.code} m={m} />)}</div> : <div className="hud-empty">该预警无关联指标曲线</div>}
        </HudPanel>

        <HudPanel ai title={`${ana?.agent || '智能体'} · 综合研判结论`} icon="bot" style={{ flex: '1 1 0', minHeight: 0 }}
          ext={ana && <HudTag c="ai">预警 #{ana.alarm.id} · {ana.alarm.category}</HudTag>}>
          {!ana ? <div className="hud-empty">选择预警后自动生成研判结论与处置工单草稿</div> :
            <Verdict title={`AI 研判 · ${ana.agent}`} conclusion={ana.conclusion} confidence={ana.confidence}
              basis={(ana.reasoning || []).slice(0, 2)} advice={(ana.advice || []).slice(0, 3)}
              onAdopt={form ? create : undefined} adopted={!!wo} adoptText="采纳建议 · 生成处置工单草稿"
              extra={<>
                {wo?.status === 'draft' && <button className="hud-btn sm" disabled={busy} onClick={confirm}><Icon n="dispatch" s={13} />一键派单</button>}
                <HudDeepLink inline to="/biz/order/workorders" params={{ id: wo?.id, plantId }}>在业务系统查看工单流转</HudDeepLink>
              </>}><div className="ai-tip" role="note">安全复核：AI 结论与指令仅供研判参考；请核验现场、数据时效和影响范围。工单草稿须由值班人员复核后生成，派发前仍需人工确认。</div></Verdict>}
        </HudPanel>
      </div>

      <div className="ai-col">
        <HudPanel title="证据链与评分" icon="layers" flex={1} ext={ana && <span><b className="num">{ana.evidence.length}</b> 条证据</span>}>
          {!ana ? <div className="hud-empty">研判完成后展示证据链</div> : <>
            <div className="ai-evs">{ana.evidence.map((e, i) => <details key={i} className="ev">
              <summary className="eh"><HudTag c={EV[e.type]?.[1] || 'gray'}>{EV[e.type]?.[0] || e.type}</HudTag><b title={e.name || e.ref}>{e.name || e.ref}</b>
                {e.score != null && <span className="num sc">{Math.round(e.score * 100)}{e.type === 'device' ? '分' : '%'}</span>}</summary>
              <div className="ed">{e.type === 'model' || e.type === 'device' ? e.ref + ' · ' : ''}{e.detail || e.desc || '暂无摘要'}</div>
              <div className="ai-tip">溯源编号：{e.ref || '未提供'} · 来源类型：{EV[e.type]?.[0] || e.type} · {e.desc || e.detail || '未提供来源说明'}。请回到业务台账核验原始记录、时间和适用范围。</div>
            </details>)}</div>
            {ana.scores?.length > 0 && <><div className="ai-sub">研判评分</div>
              <HudRankBar items={ana.scores.map(s => ({ name: s.name, v: s.score }))} max={100} n={0} limit={6} /></>}
          </>}
        </HudPanel>

        <HudPanel ai title="处置工单草稿 · 复核签发" icon="clipboard" flex={1.25} ext={<HudTag c="ai">AI 生成 · 需人工确认</HudTag>}>
          {!form ? <div className="hud-empty">选择预警后自动生成研判报告与处置工单草稿</div> : <>
            <div className="ai-form">
              <label>工单标题</label><input className="ipt" value={form.title} disabled={!!wo} onChange={e => set('title', e.target.value)} />
              <label>类型/优先级</label><div className="ai-form-row">
                <select className="ipt" value={form.type} disabled={!!wo} onChange={e => set('type', e.target.value)}>
                  {['工艺调整', '维修', '巡检', '保养', '安全'].map(t => <option key={t}>{t}</option>)}</select>
                <select className="ipt" value={form.priority} disabled={!!wo} onChange={e => set('priority', e.target.value)}>
                  <option value={1}>紧急（4h）</option><option value={2}>重要（24h）</option><option value={3}>一般（72h）</option></select></div>
              <label>处理人</label><input className="ipt" value={form.assignee} disabled={wo?.status === 'pending'} onChange={e => set('assignee', e.target.value)} />
              <label>处置内容</label><textarea className="ipt" rows={4} value={form.content} disabled={!!wo} onChange={e => set('content', e.target.value)} />
            </div>
            {wo && <div className="ai-wo"><Icon n={wo.status === 'draft' ? 'file' : 'check'} s={14} c={wo.status === 'draft' ? 'var(--hud-warn)' : 'var(--hud-ok)'} />
              {wo.status === 'draft' ? '已生成工单草稿' : '已确认派发'} <b className="num">{wo.code}</b> {statusTag(wo.status)}
              <div className="ai-tip">{wo.status === 'draft' ? '草稿不会自动流转，请核对后点击「一键派单」。' : '工单已进入业务系统待办，由处理人接单。'}</div></div>}
            <div className="ai-sign">
              <div className="sh"><b>研判报告复核签发记录</b><span style={{ marginLeft: 'auto' }}><HudDeepLink inline to="/biz/work/alarms" params={{ status: 'all', id: ana?.alarm?.id ?? cur?.id, plantId }}>去业务系统复核签发</HudDeepLink></span></div>
              {!reports.length && <div className="t-muted">暂无签发记录</div>}
              {reports.slice(0, 3).map(r => <div key={r.id} className="rec"><Icon n="check" s={12} c="var(--hud-ok)" /><span className="num">{tm(r.createdAt)}</span> {r.reviewer}「{VERDICT.find(v => v[0] === r.verdict)?.[1]}」{r.opinion && `：${r.opinion}`}{r.woCode && ` · 工单 ${r.woCode}`}</div>)}
            </div>
            {msg && <div className="ai-err">{msg}</div>}
          </>}
        </HudPanel>
      </div>
    </div>
  </div>{showCatalog&&<P5Overlay onClose={()=>setShowCatalog(false)}><P5Agent /></P5Overlay>}</>
}

function StepBody({ k, ana }) {
  if (k === 'observe') return (ana.observe || []).map((o, i) => <p key={i} className={i === 2 ? 't-warn' : ''}>{o}</p>)
  if (k === 'evidence') return <><p>调取 <b className="num">{ana.evidence.length}</b> 条多源证据</p>
    {ana.evidence.slice(0, 3).map((e, i) => <p key={i} className="t-muted">· {e.name || e.ref}</p>)}</>
  if (k === 'reasoning') return (ana.reasoning || []).map((r, i) => <p key={i}>{r}</p>)
  return (ana.advice || []).map((a, i) => <p key={i}><b className="num t-ai">{i + 1}.</b> {a}</p>)
}

function MetricCurve({ m }) {
  const flat = m.trend === 'flat'
  const opt = useMemo(() => ({
    grid: { left: 46, right: 40, top: 12, bottom: 22 },
    tooltip: { trigger: 'axis' },
    xAxis: { type: 'category', data: m.series.map(p => p[0].slice(6)), axisLabel: { interval: 23 }, boundaryGap: false },
    yAxis: { type: 'value', scale: true, splitNumber: 3 },
    series: [{ type: 'line', smooth: true, showSymbol: false, data: m.series.map(p => p[1]), lineStyle: { width: 2, color: flat ? C.primary : C.warn },
      itemStyle: { color: flat ? C.primary : C.warn }, areaStyle: { color: flat ? areaGrad('56,189,248') : areaGrad('251,191,36') },
      markLine: { symbol: 'none', silent: true, data: [{ yAxis: m.base, lineStyle: { color: C.ok, type: 'dashed' }, label: { color: C.ok, formatter: '基线', position: 'end' } },
        ...(m.limit ? [{ yAxis: m.limit, lineStyle: { color: C.danger, type: 'dashed' }, label: { color: '#fca5a5', formatter: '限值', position: 'end' } }] : [])] } }],
  }), [m, flat])
  return <div className="ai-curve">
    <div className="ch"><b>{m.name}</b><span className="t-muted">{m.unit}</span>
      <HudTag c={flat ? 'cyan' : m.trend === 'down' ? 'green' : 'orange'}><span className="num">{m.z > 0 ? '+' : ''}{m.z}σ</span></HudTag>
      <span className="num v">{fmt(m.latest, m.latest > 100 ? 0 : 2)}</span></div>
    {m.series?.length ? <HudChart option={opt} /> : <div className="hud-empty">暂无曲线数据</div>}
  </div>
}
