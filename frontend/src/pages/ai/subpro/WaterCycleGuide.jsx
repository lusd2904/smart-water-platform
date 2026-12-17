import React, { useState } from 'react'
import { HudTag } from '../../../components/hud'
import { PLAYBOOKS } from './dutyState'

const GUIDANCE_LEVELS = [
  { key: 'verified', label: '若已核实正常', index: 2 },
  { key: 'risk', label: '若发现异常线索', index: 3 },
  { key: 'unknown', label: '若存在缺测 / 待核实', index: 4 },
]

export default function WaterCycleGuide({ play, onSelect }) {
  const [step, setStep] = useState(0)
  const current = play.steps[step] || play.steps[0]
  return <section className="subp-card subp-guide">
    <header className="subp-head"><div><span className="subp-kicker">WATER CYCLE · DUTY PLAYBOOK</span><h2>全水循环异常排查向导</h2></div><HudTag c="cyan">只读知识向导 · 人工核验</HudTag></header>
    <div className="subp-tabs" role="group" aria-label="异常剧本">{PLAYBOOKS.map(x => <button type="button" key={x.id} aria-pressed={play.id === x.id} className={play.id === x.id ? 'on' : ''} onClick={() => { onSelect(x.id); setStep(0) }}>{x.name}</button>)}</div>
    <div className="subp-flow">{play.domain}</div>
    <div className="subp-signal"><span>触发线索</span><b>{play.signal}</b><span>核验依据：{play.evidence}</span></div>
    <div className="subp-progress"><span>第 {step + 1} / {play.steps.length} 步：{current[0]}</span><span>核查指引不替代现场复核</span></div>
    <nav className="subp-step-nav" aria-label="排查步骤">{play.steps.map((s, i) => <button type="button" key={s[0]} aria-current={step === i ? 'step' : undefined} onClick={() => setStep(i)}><span>{i + 1}</span>{s[0]}</button>)}</nav>
    <div className="subp-question"><span className="subp-kicker">STEP 0{step + 1} · {current[0]}</span><h3>{current[1]}</h3>
      <div style={{ display: 'grid', gap: 8 }}>
        {GUIDANCE_LEVELS.map(g => (
          <div key={g.key} className="subp-advice" style={{ minHeight: 0, padding: '8px 10px', borderRadius: 6, background: 'rgba(5,20,37,.45)', border: '1px solid rgba(130,170,205,.16)' }}>
            <b>{g.label}</b>
            <span>{current[g.index]}</span>
          </div>
        ))}
      </div>
      <div className="subp-step-actions" style={{ marginTop: 12 }}><button type="button" disabled={step === 0} onClick={() => setStep(s => s - 1)}>上一步</button><button type="button" disabled={step === play.steps.length - 1} onClick={() => setStep(s => s + 1)}>下一步</button></div>
    </div>
    <div className="subp-stop"><b>人工确认边界</b><span>{play.boundary}</span></div>
    <div className="subp-foot"><span style={{ color: 'var(--hud-t3)', fontSize: 11 }}>对应专业板块：{play.board}（纯只读向导，不直接跳转后台办理）</span></div>
  </section>
}
