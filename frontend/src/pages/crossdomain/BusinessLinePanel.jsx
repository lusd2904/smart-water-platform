import React, { useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { crossdomainApi } from './api'

const STATUS = {
  recent_samples: ['近期有读数', 'observed'],
  unverified_samples: ['有未核验时序', 'asset'],
  asset_only: ['仅有台账', 'asset'],
  no_records: ['暂无记录', 'muted'],
  unconnected: ['未接入', 'muted'],
  scope_empty: ['无授权厂站', 'muted'],
  has_active_records: ['有待处置记录', 'warning'],
  unknown: ['状态未知', 'muted'],
  rehearsal: ['演练上下文', 'muted'],
  associated_records: ['已找到业务记录', 'observed'],
}
const OPS_STAGES = new Set(['monitoring', 'alarm', 'analysis', 'dispatch', 'execution', 'review'])

function StageButton({ stage, line, index, onClick }) {
  const [status, tone] = STATUS[stage.status] || STATUS.unknown
  const records = Object.entries(stage.recordsByTable || {}).map(([table, count]) => `${table} ${count}`).join(' · ')
  const count = stage.recordCount != null ? `数据库记录 ${stage.recordCount} 条` : records || '—'
  const samples = stage.recentSampleCount != null ? ` · 近期实测 ${stage.recentSampleCount} 条` : ''
  const unverified = Number(stage.unverifiedSampleCount) > 0 ? ` · 未核验 ${stage.unverifiedSampleCount} 条` : ''
  const provenance = stage.source === 'measured' ? '实测' : Number(stage.unverifiedSampleCount) > 0 ? '仅未核验' : stage.recordCountMeta?.isDemo || records ? '台账记录待核验' : '缺测'
  return <button type="button" className="cdb-stage" onClick={() => onClick(stage, line)} title={`${stage.name}：${stage.dataNote || ''}`}>
    <span className="cdb-stage-num">{String(index + 1).padStart(2, '0')}</span>
    <b>{stage.name}</b>
    <span className={'cdb-stage-status ' + tone}>{status}</span>
    <small>{count}{samples}{unverified} · {provenance}</small>
  </button>
}

export default function BusinessLinePanel({ open, onClose, ver, initialScenario, initialStep }) {
  const navigate = useNavigate()
  const location = useLocation()
  const [overview, setOverview] = useState(null)
  const [scenarioData, setScenarioData] = useState(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [scenarioKey, setScenarioKey] = useState(initialScenario || 'storm')
  const [stepIndex, setStepIndex] = useState(Number.isInteger(initialStep) ? initialStep : 0)
  const [eventIndex, setEventIndex] = useState(0)

  useEffect(() => {
    if (!open) return undefined
    const controller = new AbortController()
    let alive = true
    setOverview(null)
    setScenarioData(null)
    setEventIndex(0)
    setLoading(true)
    setError('')
    Promise.all([
      crossdomainApi.bizlineOverview(controller.signal),
      crossdomainApi.bizlineScenarios(controller.signal),
    ]).then(([nextOverview, nextScenarios]) => {
      if (!alive) return
      setOverview(nextOverview)
      setScenarioData(nextScenarios)
      setError('')
    }).catch(e => {
      if (alive) setError(e?.message || '业务线数据暂不可用')
    }).finally(() => alive && setLoading(false))
    return () => { alive = false; controller.abort() }
  }, [open, ver])

  const scenarios = scenarioData?.scenarios || []
  const selected = scenarios.find(item => item.key === scenarioKey) || scenarios[0]
  const steps = selected?.steps || []
  const safeStepIndex = Math.min(Math.max(Number.isInteger(stepIndex) ? stepIndex : 0, 0), Math.max(steps.length - 1, 0))
  const currentStep = steps[safeStepIndex]
  const selectedEvent = selected?.events?.[eventIndex] || selected?.events?.[0] || null
  const sourceLine = useMemo(() => {
    const physical = overview?.physicalStages || []
    const ops = overview?.opsStages || []
    return [
      { key: 'physical', label: '水的流向 · 物理水循环', stages: physical },
      { key: 'ops', label: '事件处置 · 运营闭环', stages: ops },
    ]
  }, [overview])

  useEffect(() => {
    if (selected && !selected.events?.[eventIndex]) setEventIndex(0)
  }, [selected, eventIndex])

  useEffect(() => {
    const event = new URLSearchParams(location.search).get('event')
    const index = selected?.events?.findIndex(item => `${item.source}:${item.id}` === event) ?? -1
    setEventIndex(index >= 0 ? index : 0)
  }, [selected, location.search])

  useEffect(() => {
    if (initialScenario && initialScenario !== scenarioKey) setScenarioKey(initialScenario)
    if (Number.isInteger(initialStep) && initialStep !== stepIndex) setStepIndex(initialStep)
  }, [initialScenario, initialStep])

  const returnParams = new URLSearchParams({ bizline: '1', scenario: selected?.key || scenarioKey, step: String(safeStepIndex + 1) })
  if (selectedEvent) returnParams.set('event', `${selectedEvent.source}:${selectedEvent.id}`)
  const returnPath = `/cockpit/crossdomain?${returnParams}`
  const openRoute = (route, extra = {}) => {
    if (typeof route !== 'string' || !route.startsWith('/') || route.startsWith('//')) return
    const params = new URLSearchParams({ from: location.pathname + location.search, ...extra })
    navigate(route + '?' + params.toString())
  }
  const openStep = () => {
    if (!selected || !currentStep) return
    const event = selectedEvent ? `${selectedEvent.source}:${selectedEvent.id}` : selected.key
    openRoute(currentStep.route, {
      event,
      eventSource: selectedEvent?.source || 'scenario_replay',
      scenario: selected.key,
      step: String(safeStepIndex + 1),
      from: returnPath,
      line: OPS_STAGES.has(currentStep.stageKey) ? 'ops' : 'physical',
      stageKey: currentStep.stageKey || '',
    })
  }
  const setScenario = key => { setScenarioKey(key); setStepIndex(0); setEventIndex(0) }

  if (!open) return null
  return <section className="cdb-line-panel" role="dialog" aria-modal="true" aria-label="全平台业务线总览">
    <header className="cdb-panel-head">
      <div><small>GLOBAL BUSINESS CHAINS</small><h2>全平台业务线</h2><p>节点状态来自当前授权范围的只读接口；顺序表达业务关系，不代表实体连通已核验。</p></div>
      <button type="button" className="cdb-close" aria-label="关闭业务线总览" onClick={onClose}>×</button>
    </header>
    {loading && !overview && <p className="cdb-message" role="status">正在读取当前授权厂站范围…</p>}
    {error && <p className="cdb-message error" role="alert">业务线接口暂不可用：{error}</p>}
    {overview && <div className="cdb-chains">
      {sourceLine.map(line => <section className="cdb-chain" key={line.key}>
        <h3>{line.label}<span>{overview.scopePlantCount ?? 0} 个授权厂站</span></h3>
        <div className="cdb-chain-flow">{line.stages.map((stage, index) => <StageButton key={stage.key} stage={stage} line={line.key} index={index} onClick={(item, source) => openRoute(item.route, { line: source, stageKey: item.key })} />)}</div>
      </section>)}
      <p className="cdb-data-note">{overview.dataNote} 数据库记录数是范围内表行数，可能包含种子记录，不代表现场设施数量或实时运行状态。</p>
    </div>}
    {scenarioData && <section className="cdb-replay">
      <div className="cdb-replay-head"><div><small>READ ONLY · NO DISPATCH</small><h3>端到端场景回放</h3></div><span>{selected?.status === 'associated_records' ? '存在范围内业务记录' : '无关联记录时使用演练上下文'}</span></div>
      <div className="cdb-scenario-tabs" role="tablist" aria-label="选择回放场景">{scenarios.map(item => <button type="button" role="tab" aria-selected={item.key === selected?.key} className={item.key === selected?.key ? 'on' : ''} key={item.key} onClick={() => setScenario(item.key)}>{item.name}</button>)}</div>
      {selected && <div className="cdb-scenario-body">
        <p>{selected.description}</p>
        <div className="cdb-event-list">
          {(selected.events || []).length ? selected.events.map((item, index) => <button type="button" key={`${item.source}:${item.id}`} className={index === eventIndex ? 'on' : ''} onClick={() => setEventIndex(index)}><b>{item.title || item.source}</b><small>{item.source} · {item.status || '记录'} · {item.association}</small></button>) : <span>当前授权范围没有可关联事件；打开页面时只传场景演练标记。</span>}
        </div>
        <div className="cdb-step-list" aria-label="场景步骤">{steps.map((step, index) => <button type="button" key={`${selected.key}-${index}`} className={index === safeStepIndex ? 'on' : ''} aria-current={index === safeStepIndex ? 'step' : undefined} onClick={() => setStepIndex(index)}><i>{String(index + 1).padStart(2, '0')}</i><span>{step.name}</span></button>)}</div>
        <div className="cdb-step-actions"><span>第 {steps.length ? safeStepIndex + 1 : 0} / {steps.length} 步 · {currentStep?.name || '—'}</span><button type="button" onClick={() => setStepIndex(i => Math.max(0, i - 1))} disabled={safeStepIndex <= 0}>上一步</button><button type="button" onClick={() => setStepIndex(i => Math.min(steps.length - 1, i + 1))} disabled={safeStepIndex >= steps.length - 1}>下一步</button><button type="button" className="primary" onClick={openStep} disabled={!currentStep}>打开当前步骤 ↗</button></div>
        <p className="cdb-data-note">{selected.association} {scenarioData.dataNote}</p>
      </div>}
    </section>}
  </section>
}
