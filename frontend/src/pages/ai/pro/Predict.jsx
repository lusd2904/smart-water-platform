import React, { useMemo, useState } from 'react'
import { HudDeepLink, HudPanel, HudTag } from '../../../components/hud'
import { DOMAINS, compareScenario, contextParams } from './domain'
import './pro.css'

const PLANS = {
  supply: [{ key: 'a', name: '预案 A · 分区稳压', cut: 8, pressure: .025, energy: -4, chemical: 0 }, { key: 'b', name: '预案 B · 错峰补水', cut: 15, pressure: -.015, energy: -8, chemical: 0 }],
  drainage: [{ key: 'a', name: '预案 A · 调蓄优先', cut: 12, pressure: 0, energy: 3, chemical: 0 }, { key: 'b', name: '预案 B · 泵站联排', cut: 22, pressure: 0, energy: 12, chemical: 0 }],
  wwtp: [{ key: 'a', name: '预案 A · 调蓄削峰', cut: 10, pressure: 0, energy: -3, chemical: -2 }, { key: 'b', name: '预案 B · 强化工艺', cut: 18, pressure: 0, energy: 8, chemical: 12 }],
}
const BASE = { flow: 2500, pressure: .04, energy: .30, chemical: .08, limit: 30, effluent: 24 }
const FIELDS = [
  ['flow', '小时峰值来水 (m³/h)', 0, 1000000, 10], ['pressure', '末梢压力裕度 (MPa)', -.5, 1, .005],
  ['energy', '吨水电耗 (kWh/m³)', 0, 100, .01], ['chemical', '吨水药耗 (元/m³)', 0, 100, .01],
  ['limit', 'COD 复核限值 (mg/L)', 0, 1000, 1], ['effluent', 'COD 浓度上界 (mg/L)', 0, 1000, 1],
]
const display = (value, digits = 2) => value == null ? '待补充' : value.toFixed(digits)
const delta = (value, base, digits) => value == null || base == null ? '' : ' (' + (value - base > 0 ? '+' : '') + (value - base).toFixed(digits) + ')'

export default function ScenarioMatrix({ context, plantId, plantName, forecasts }) {
  const [domain, setDomain] = useState(PLANS[context.domain] ? context.domain : 'wwtp')
  const [overrides, setOverrides] = useState({})
  const [intensity, setIntensity] = useState(1)
  const [selected, setSelected] = useState('a')
  const inflow = forecasts.inflow, power = forecasts.power, cod = forecasts.cod_out
  const baseline = useMemo(() => {
    const base = { ...BASE }
    if (domain === 'wwtp') {
      const flows = (inflow?.forecast || []).map(p => p.yhat).filter(Number.isFinite)
      const watts = (power?.forecast || []).map(p => p.yhat).filter(Number.isFinite)
      const upper = (cod?.forecast || []).map(p => p.hi).filter(Number.isFinite)
      if (flows.length) base.flow = Math.max(...flows)
      const volume = flows.reduce((a, b) => a + b, 0)
      if (volume > 0 && watts.length === flows.length) base.energy = watts.reduce((a, b) => a + b, 0) / volume
      if (upper.length) base.effluent = Math.max(...upper)
      if (cod?.target?.limit > 0) base.limit = cod.target.limit
    }
    return { ...base, ...overrides }
  }, [domain, inflow, power, cod, overrides])
  const plans = PLANS[domain].map(p => ({ ...p, cut: p.cut * intensity, pressure: p.pressure * intensity, energy: p.energy * intensity, chemical: p.chemical * intensity }))
  const base = compareScenario(baseline, { cut: 0, pressure: 0, energy: 0, chemical: 0 })
  const values = plans.map(p => compareScenario(baseline, p))
  const choiceIndex = plans.findIndex(p => p.key === selected), choice = plans[choiceIndex], result = values[choiceIndex]
  const valid = FIELDS.filter(([key]) => (key !== 'pressure' || domain === 'supply') && (!['limit', 'effluent'].includes(key) || domain === 'wwtp'))
    .every(([key, , min, max]) => baseline[key] !== '' && Number.isFinite(Number(baseline[key])) && Number(baseline[key]) >= min && Number(baseline[key]) <= max)
  const boundaries = [!valid && '假设参数不完整或超出可接受范围', choice.cut > 30 && '削峰比例超过演示保护线 30%',
    domain === 'supply' && result.pressure != null && result.pressure < 0 && '末梢压力裕度为负',
    domain === 'wwtp' && result.margin != null && result.margin <= 0 && '出水 COD 达标余量不足'].filter(Boolean)
  const rows = [
    ['削峰量 (m³/h)', [base, ...values].map(v => display(v.peakCut, 0))],
    ['压力裕度 (MPa)', [base, ...values].map(v => domain === 'supply' ? display(v.pressure, 3) + delta(v.pressure, base.pressure, 3) : '不适用 · 另核水位裕度')],
    ['吨水电耗 (kWh/m³)', [base, ...values].map(v => display(v.energy, 3) + delta(v.energy, base.energy, 3))],
    ['吨水药耗 (元/m³)', [base, ...values].map(v => display(v.chemical, 3) + delta(v.chemical, base.chemical, 3))],
    ['出水 COD 达标余量 (mg/L)', [base, ...values].map(v => domain === 'wwtp' ? display(v.margin, 2) + ' · 未推定改善' : '不适用 · 另核业务约束')],
  ]
  const changeDomain = value => { setDomain(value); setOverrides({}); setIntensity(1); setSelected('a') }
  const fromForecast = domain === 'wwtp' && !!inflow?.forecast?.length
  return <HudPanel ai title="多方案调度 / 工艺预演对比矩阵" className="ai-pro-matrix-panel"
    ext={<HudTag c="amber">假设敏感性演算 · 非水力 / 工艺仿真</HudTag>}>
    <div className="ai-pro-heading">
      <label>预演专业 <select className="ipt" value={domain} onChange={e => changeDomain(e.target.value)}>
        {Object.keys(PLANS).map(key => <option key={key} value={key}>{DOMAINS[key].name}</option>)}</select></label>
      <label>预案强度 <input aria-label="预案强度" type="range" min="0.5" max="2" step="0.1" value={intensity} onChange={e => setIntensity(Number(e.target.value))} />{intensity.toFixed(1)} 倍</label>
      <span className="ai-pro-note">{domain === 'wwtp' ? plantName || '厂站待选择' : context.hasEntity && context.domain === domain ? context.entityType + ' · ' + context.entityId : '未绑定业务实体 · 演示场景'}</span>
    </div>
    <details className="ai-pro-assumptions"><summary>基准输入与计算口径（可调整）</summary>
      <div className="ai-pro-inputs">{FIELDS.filter(([key]) => (key !== 'pressure' || domain === 'supply') && (!['limit', 'effluent'].includes(key) || domain === 'wwtp')).map(([key, label, min, max, step]) =>
        <label key={key}>{label}<input className="ipt" type="number" min={min} max={max} step={step} value={baseline[key]}
          onChange={e => setOverrides(x => ({ ...x, [key]: e.target.value === '' ? '' : Number(e.target.value) }))} /></label>)}</div>
      <p className="ai-pro-note">{fromForecast ? '未手工覆盖的水量、电耗及 COD 输入优先引用当前厂站 24h 预测；不足项使用演示假设。' : '当前无匹配预测基线，数值采用可编辑的演示假设。'} 压力、药耗为人工假设；COD 取 80% 预测区间上界，达标余量 = 限值 − 浓度上界。吨水药耗以成本口径表达。</p>
      <p className="ai-pro-note">预案变化按上方强度线性缩放：削峰量 = 峰值来水 × 削峰比例；电药耗 = 基准 × (1 + 变化率)。未计算管网水力、反应动力学和设备联锁，不推定水质改善。</p>
    </details>
    <div className="ai-pro-table-scroll"><table className="ai-pro-matrix">
      <caption>括号内为相对基准的绝对差值；全部预案均需人工复核</caption>
      <thead><tr><th scope="col">对比指标</th><th scope="col">基准工况</th>{plans.map(p => <th scope="col" key={p.key} className={selected === p.key ? 'is-selected' : ''}>
        <button type="button" aria-pressed={selected === p.key} onClick={() => setSelected(p.key)}>{p.name}</button>
        <small>削峰 {p.cut.toFixed(0)}% · 电耗 {p.energy > 0 ? '+' : ''}{p.energy.toFixed(1)}% · 药耗 {p.chemical > 0 ? '+' : ''}{p.chemical.toFixed(1)}%</small>
      </th>)}</tr></thead>
      <tbody>{rows.map(([label, cells]) => <tr key={label}><th scope="row">{label}</th>{cells.map((cell, i) => <td key={i} className={i === choiceIndex + 1 ? 'is-selected' : ''}>{cell}</td>)}</tr>)}</tbody>
    </table></div>
    <div className={'ai-pro-boundary' + (boundaries.length ? ' is-risk' : '')} role="status">
      <strong>{boundaries.length ? '当前预案触及保护边界：' + boundaries.join('；') : '当前预案未触及以上输入保护线，仍需专业复核'}</strong>
      <p>风险保护边界：核验调蓄容量、外江 / 上下游水位、末梢最低压力、出水许可限值、设备运行范围与联锁；任何一项不满足即停止采用。AI 仅生成预演建议，不直写 PLC、不下发泵阀或加药指令。</p>
      <HudDeepLink inline to="/biz/work/alarms" params={contextParams(context, { plantId: domain === 'wwtp' ? plantId : undefined, scenario: choice.key, simulation: 'assumption', reviewRequired: true })}>携预案编号进入人工复核</HudDeepLink>
    </div>
  </HudPanel>
}
