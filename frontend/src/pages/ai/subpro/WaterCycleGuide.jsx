import React, { useState } from 'react'
import { HudDeepLink, HudTag } from '../../../components/hud'
import { PLAYBOOKS, defaultRecord } from './dutyState'

const OPTIONS = [
  { value: 'verified', label: '已核实正常', index: 2 },
  { value: 'risk', label: '发现异常', index: 3 },
  { value: 'unknown', label: '缺测 / 待核实', index: 4 },
]

export default function WaterCycleGuide({ play, record, onSelect, onChange }) {
  const [step, setStep] = useState(0)
  const [resetting, setResetting] = useState(false)
  const current = play.steps[step]
  const selected = OPTIONS.find(x => x.value === record.answers[step])
  const answered = Object.keys(record.answers).length
  return <section className="subp-card subp-guide">
    <header className="subp-head"><div><span className="subp-kicker">WATER CYCLE · DUTY PLAYBOOK</span><h2>全水循环异常排查向导</h2></div><HudTag c="cyan">规则引导 · 人工核验</HudTag></header>
    <div className="subp-tabs" role="group" aria-label="异常剧本">{PLAYBOOKS.map(x => <button type="button" key={x.id} aria-pressed={play.id === x.id} className={play.id === x.id ? 'on' : ''} onClick={() => { onSelect(x.id); setStep(0); setResetting(false) }}>{x.name}</button>)}</div>
    <div className="subp-flow">{play.domain}</div>
    <div className="subp-signal"><span>触发线索</span><b>{play.signal}</b><span>核验依据：{play.evidence}</span></div>
    <div className="subp-field-grid">
      <label className="subp-field"><span>点位 / 事件编号</span><input value={record.location} onChange={e => onChange({ location: e.target.value })} placeholder="填写厂站、管段或事件编号" /></label>
      <label className="subp-field"><span>现场观测时间</span><input type="datetime-local" value={record.observedAt} onChange={e => onChange({ observedAt: e.target.value })} /></label>
    </div>
    <div className="subp-progress"><span>{answered} / {play.steps.length} 项已记录</span><span>核查完成不代表事件解除</span></div>
    <nav className="subp-step-nav" aria-label="排查步骤">{play.steps.map((s, i) => <button type="button" key={s[0]} aria-current={step === i ? 'step' : undefined} data-status={record.answers[i]} onClick={() => setStep(i)}><span>{i + 1}</span>{s[0]}</button>)}</nav>
    <div className="subp-question"><span className="subp-kicker">STEP 0{step + 1} · {current[0]}</span><h3>{current[1]}</h3>
      <div className="subp-options" role="group" aria-label={current[1]}>{OPTIONS.map(x => <button type="button" key={x.value} aria-pressed={selected?.value === x.value} data-status={x.value} onClick={() => onChange({ answers: { ...record.answers, [step]: x.value } })}>{x.label}</button>)}</div>
      <div className="subp-advice" role="status">{selected ? <><b>{selected.label} · 下一步建议</b><span>{current[selected.index]}</span></> : <span>请根据现场证据选择核验结果；缺测或未核实应明确记录。</span>}</div>
      <div className="subp-step-actions"><button type="button" disabled={step === 0} onClick={() => setStep(s => s - 1)}>上一步</button><button type="button" disabled={!selected || step === play.steps.length - 1} onClick={() => setStep(s => s + 1)}>下一步</button></div>
    </div>
    <label className="subp-field"><span>事实与证据索引（不填写推测结论）</span><textarea rows={3} value={record.evidence} onChange={e => onChange({ evidence: e.target.value })} placeholder="例如：巡查时间、照片或采样编号、已核实的观测事实" /></label>
    <div className="subp-stop"><b>人工确认边界</b><span>{play.boundary}</span></div>
    <div className="subp-foot"><HudDeepLink inline to={play.to}>{play.board} · 直达</HudDeepLink><button type="button" onClick={() => setResetting(true)}>新建本类排查</button></div>
    {resetting && <div className="subp-reset" role="group" aria-label="新建排查确认"><span>将清空本类排查及其交接措施；请先保存简报。</span><button type="button" onClick={() => { onChange(defaultRecord()); setStep(0); setResetting(false) }}>确认清空</button><button type="button" onClick={() => setResetting(false)}>取消</button></div>}
  </section>
}
