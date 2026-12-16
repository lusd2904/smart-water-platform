import { T29supfMeta, T29supfRowMeta } from '../t29supf-ui'
import React, { useId, useState } from 'react'
import { Link } from 'react-router-dom'
import { fmt } from '../../../components/ui'
import { number, removal } from './engineering'
import './professional.css'

const value = (v, unit, digits = 2) => number(v) == null ? '未接入' : fmt(v, digits) + ' ' + unit
const percent = v => v == null ? '待补齐测点' : fmt(v, 1) + '%'
const stateName = ok => ok == null ? '待监测' : ok ? '正常' : '超限'

export default function PlantScada({ plant, process, rawData }) {
  const [selected, setSelected] = useState(3)
  const id = useId().replace(/:/g, '')
  const baseline = process?.proc || {}, live = baseline
  const stages = process?.stages || []
  const pipe = (rawData?.rawPipes || []).find(p => Number(p.supPlantId ?? p.plantId) === Number(plant?.id))
  const sourceId = process?.plant?.sourceId ?? plant?.sourceId ?? pipe?.sourceId
  const source = (rawData?.sources || []).find(s => Number(s.id) === Number(sourceId)) || ((rawData?.sources || []).length === 1 ? rawData.sources[0] : null)
  const rawTurb = number(source?.turb), sediment = number(live.coagTurb), finished = number(plant?.turb)
  const sodiumDose = number(baseline.nacloDoseMgL ?? baseline.sodiumHypochloriteDoseMgL)
  const coag = removal(rawTurb, sediment), filter = removal(sediment, finished)
  const steps = [
    { name: '原水进水', tag: '取水交接', metric: value(rawTurb, 'NTU'), removal: '去除率 · 原水基线', ok: rawTurb == null ? null : source?.issues?.length ? false : null, detail: source ? source.name + ' · 原水不套用出厂水浊度限值' : '尚未匹配水源与水厂关系，原水浊度待接入' },
    { name: '混合絮凝', tag: 'PAC 加矾', metric: value(baseline.pacDoseMgL, 'g/m³', 1), removal: '去除率 · 缺少独立浊度测点', ok: null, detail: '加矾单耗 ' + value(baseline.pacDoseMgL, 'g/m³', 1) + '（mg/L 等值换算）；絮凝后浊度未接入' },
    { name: '沉淀池', tag: '固液分离', metric: value(sediment, 'NTU'), removal: '浊度去除 ' + percent(coag), ok: stages.find(s => s.step === 1)?.ok, detail: '原水→沉淀段去除率 ' + percent(coag) + '；运行控制浊度 ≤2.0 NTU' },
    { name: 'V型滤池', tag: '过滤 / 反冲洗', metric: '水损 ' + value(live.headLoss, 'm'), removal: '浊度去除 ' + percent(filter) + '（代理）', ok: stages.find(s => s.step === 2)?.ok, detail: '滤池水头损失 ≤2.2 m；运行 ' + value(baseline.filterRunHours, 'h', 1) + '。去除率采用出厂浊度代理滤后测点，非滤池独立采样' },
    { name: '清水池', tag: '消毒 / 调蓄', metric: value(live.tankPct, '%', 1), removal: '去除率 · 本段以消毒为主', ok: stages.find(s => s.step === 3)?.ok == null || stages.find(s => s.step === 4)?.ok == null ? null : stages.find(s => s.step === 3).ok && stages.find(s => s.step === 4).ok, detail: '接触 ' + value(live.contactMin, 'min', 1) + '（≥30）；次氯酸钠单耗 ' + value(sodiumDose, 'g/m³', 1) + (sodiumDose == null ? ' · 未接入计量，不由余氯反推投药量' : '') },
    { name: '二级泵房送水', tag: '出厂交接', metric: value(plant?.press, 'MPa', 3), removal: '总浊度去除 ' + percent(removal(rawTurb, finished)), ok: stages.find(s => s.step === 6)?.ok, detail: '出厂余氯 ' + value(plant?.cl, 'mg/L') + '（≥0.3）；浊度 ' + value(finished, 'NTU') + '（≤1.0）。频率 ' + value(live.freqHz, 'Hz', 1) },
  ]
  const focus = steps[selected]
  return <section className="sup-pro sup-pro-scada" aria-label="净水厂2D SCADA高程工艺流图">
    <T29supfMeta data={process} /><T29supfRowMeta row={baseline} />
    <div className="sup-pro-heading"><b>净水厂高程工艺 · 2D SCADA</b><span className="sup-pro-note">相对高程示意 / 点击工艺段诊断</span></div>
    <div className="sup-pro-scada-scroll">
      <svg viewBox="0 0 1240 218" role="group" aria-label="原水经混合絮凝、沉淀、V型滤池、清水池，由二级泵房送水">
        <defs>
          <linearGradient id={id + 'water'} x1="0" y1="0" x2="0" y2="1"><stop stopColor="#38bdf8" stopOpacity=".65" /><stop offset="1" stopColor="#0b6a99" stopOpacity=".14" /></linearGradient>
          <marker id={id + 'arrow'} viewBox="0 0 10 10" refX="8" refY="5" markerWidth="5" markerHeight="5" orient="auto"><path d="M0 0 10 5 0 10Z" fill="#38bdf8" /></marker>
        </defs>
        <path d="M10 203H1225" stroke="#294057" strokeDasharray="4 5" /><text x="14" y="215" fill="#6f91ac" fontSize="10">工艺基准线（示意，非测绘高程）</text>
        {steps.map((step, i) => {
          const x = 18 + i * 205, y = 24 + i * 12, color = step.ok == null ? '#91a9be' : step.ok ? '#2dd4bf' : '#f87171'
          return <g key={step.name} role="button" tabIndex="0" aria-label={step.name + '，' + stateName(step.ok) + '，' + step.metric} aria-pressed={selected === i} className="sup-pro-scada-unit" onClick={() => setSelected(i)} onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); setSelected(i) } }}>
            <rect x={x - 4} y={y - 18} width="190" height="130" rx="8" fill={selected === i ? '#0b2940' : '#071626'} stroke={selected === i ? '#38bdf8' : '#21364c'} />
            <text x={x + 6} y={y - 3} fill="#e4f3ff" fontSize="13" fontWeight="600">{i + 1}. {step.name}</text>
            <path d={'M' + (x + 12) + ' ' + (y + 10) + 'v62h152v-62'} fill="none" stroke="#60849c" strokeWidth="2" />
            <rect x={x + 14} y={y + 31} width="148" height="39" fill={'url(#' + id + 'water)'} />
            <path d={'M' + (x + 14) + ' ' + (y + 31) + 'h148'} stroke="#7dd3fc" />
            {i === 1 && [45, 90, 135].map(dx => <path key={dx} d={'M' + (x + dx) + ' ' + (y + 13) + 'v37m-13-7 26 12m0-12-26 12'} stroke="#b8d4df" strokeWidth="2" />)}
            {i === 2 && [35, 73, 111].map(dx => <path key={dx} d={'M' + (x + dx) + ' ' + (y + 42) + 'l18 24 18-24'} stroke="#d7bd82" fill="none" />)}
            {i === 3 && <><path d={'M' + (x + 20) + ' ' + (y + 54) + 'h137m-137 7h137m-137 6h137'} stroke="#d5ad6e" strokeWidth="2" /><path d={'M' + (x + 70) + ' ' + (y + 31) + 'l18 16 18-16'} fill="none" stroke="#d4f2ff" /></>}
            {i === 4 && <text x={x + 26} y={y + 56} fill="#def7ff" fontSize="13">Cl · {value(plant?.cl, 'mg/L')}</text>}
            {i === 5 && [59, 113].map(dx => <g key={dx}><circle cx={x + dx} cy={y + 49} r="17" fill="#0b2034" stroke="#38bdf8" strokeWidth="2" /><path d={'M' + (x + dx - 8) + ' ' + (y + 41) + 'l18 8-18 8Z'} fill="#38bdf8" /></g>)}
            <circle cx={x + 19} cy={y + 93} r="4" fill={color} /><text x={x + 30} y={y + 97} fill={color} fontSize="11">{stateName(step.ok)} · {step.tag}</text>
            {i < 5 && <path d={'M' + (x + 165) + ' ' + (y + 40) + 'h33v12h15'} stroke="#38bdf8" strokeWidth="2" fill="none" markerEnd={'url(#' + id + 'arrow)'} />}
          </g>
        })}
      </svg>
    </div>
    <div className="sup-pro-scada-metrics">{steps.map((step, i) => <button key={step.name} type="button" className={selected === i ? 'on' : ''} onClick={() => setSelected(i)} aria-pressed={selected === i}><b>{step.metric}</b><span>{step.removal}</span></button>)}</div>
    <div className={'sup-pro-result ' + (focus.ok === false ? 'warn' : '')}><b>{focus.name} · {stateName(focus.ok)}</b><span>{focus.detail}</span></div>
    <div className="sup-pro-dose"><span>加矾 PAC <b>{value(baseline.pacDoseMgL, 'g/m³', 1)}</b></span><span>次氯酸钠 <b>{value(sodiumDose, 'g/m³', 1)}</b></span><span>数据口径：{process?.dataMeta?.note || '现有工艺遥测 / 未接入测点保留空值'}</span></div>
    <nav className="sup-pro-links" aria-label="制水上下游联动"><Link to="/supply/source?view=raw">↑ 原水交接</Link><Link to="/supply/quality">出厂水质 →</Link><Link to="/supply/dispatch">清水池调度 →</Link></nav>
  </section>
}
