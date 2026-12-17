import { T29supfChart as Chart } from '../t29supf-ui'
import React, { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { fmt } from '../../../components/ui'
import { number, planReservoir } from './engineering'
import './professional.css'

const asNumber = value => number(value) ?? number(value?.value)
const asTimestamp = value => {
  const numeric = asNumber(value)
  if (numeric != null) return numeric
  const parsed = Date.parse(value)
  return Number.isFinite(parsed) ? parsed : null
}

export function DispatchNavigator() {
  return <nav className="sup-pro-links sup-pro-routebar" aria-label="供水调度上下游快速直达"><span>全链调度</span><Link to="/supply/source?view=raw">↑ 上游原水</Link><Link to="/supply/leak">↓ 下游漏损</Link><Link to="/drainage/dispatch">↔ 联动排水</Link><Link to="/biz/order/dispatch">调度工单 →</Link></nav>
}

export default function DemandDispatch({ plant, timestamps }) {
  const [scenario, setScenario] = useState({ plantId: null })
  const defaults = { volume: asNumber(plant?.tankM3) ?? '', depth: 6, low: 1.8, high: 5.4, strength: 0.6 }
  const cfg = scenario.plantId === plant?.id ? scenario : defaults
  const update = (key, val) => setScenario({ ...cfg, plantId: plant.id, [key]: val === '' ? '' : Number(val) })
  const hours = (timestamps || []).map(asTimestamp)
  const demand = (plant?.forecast || []).map(asNumber)
  const capacity = asNumber(plant?.capH)
  const initialPct = asNumber(plant?.tank)
  const validHours = hours.length === 24 && hours.every((ts, i) => ts != null && (i === 0 || ts - hours[i - 1] === 3600000))
  const plan = validHours ? planReservoir({ demand, capacity, volume: asNumber(cfg.volume), depth: asNumber(cfg.depth), initialPct, low: asNumber(cfg.low), high: asNumber(cfg.high), strength: asNumber(cfg.strength) }) : null
  const option = useMemo(() => {
    if (!plan) return null
    const stamps = [hours[0] - 3600000, ...hours]
    const xy = values => values.map((v, i) => [stamps[i], v])
    const limit = (name, color, value) => ({ name, type: 'line', xAxisIndex: 1, yAxisIndex: 1, data: xy(stamps.map(() => value)), symbol: 'none', lineStyle: { color, type: 'dashed', width: 1.5 }, itemStyle: { color } })
    return {
      animation: false, legend: { top: 0, left: 'center', itemWidth: 11, itemGap: 10, textStyle: { color: '#9cbbd7', fontSize: 10 }, data: ['需水预测', '调蓄后制水', '清水池液位', '高液位', '死水位'] },
      grid: [{ left: 51, right: 16, top: 35, height: '37%' }, { left: 51, right: 16, top: '66%', bottom: 27 }],
      tooltip: { trigger: 'axis', valueFormatter: v => number(v) == null ? '--' : fmt(v, 2) }, axisPointer: { link: [{ xAxisIndex: 'all' }] },
      xAxis: [{ type: 'time', gridIndex: 0, min: hours[0], max: hours[23], axisLabel: { formatter: '{HH}:00', fontSize: 10 } }, { type: 'time', gridIndex: 1, min: stamps[0], max: stamps[24], axisLabel: { formatter: '{HH}:00', fontSize: 10 } }],
      yAxis: [{ type: 'value', name: '制水 / 需水 m³/h', gridIndex: 0, min: 0, nameTextStyle: { fontSize: 10 } }, { type: 'value', name: '清水池液位 m（深度假设）', gridIndex: 1, nameTextStyle: { fontSize: 10 }, min: Math.min(0, ...plan.levels), max: Math.max(Number(cfg.depth), ...plan.levels) * 1.05 }],
      series: [
        { name: '需水预测', type: 'line', data: plan.rows.map((r, i) => [hours[i], r.demand]), symbol: 'none', lineStyle: { color: '#fbbf24', type: 'dashed', width: 2 }, itemStyle: { color: '#fbbf24' } },
        { name: '调蓄后制水', type: 'line', data: plan.rows.map((r, i) => [hours[i], r.supply]), symbol: 'none', lineStyle: { color: '#38bdf8', width: 2.5 }, itemStyle: { color: '#38bdf8' }, markLine: { symbol: 'none', label: { formatter: '设计能力', position: 'insideEndTop', fontSize: 10 }, lineStyle: { color: '#f87171', type: 'dashed' }, data: [{ yAxis: capacity }] } },
        { name: '窗口基线', type: 'line', xAxisIndex: 1, yAxisIndex: 1, data: xy(stamps.map(() => Number(cfg.low))), stack: 'window', symbol: 'none', lineStyle: { opacity: 0 }, tooltip: { show: false } },
        { name: '安全蓄水窗口', type: 'line', xAxisIndex: 1, yAxisIndex: 1, data: xy(stamps.map(() => Number(cfg.high) - Number(cfg.low))), stack: 'window', symbol: 'none', lineStyle: { opacity: 0 }, areaStyle: { color: 'rgba(45,212,191,.12)' }, tooltip: { show: false } },
        limit('高液位', '#fb923c', Number(cfg.high)), limit('死水位', '#f87171', Number(cfg.low)),
        { name: '清水池液位', type: 'line', xAxisIndex: 1, yAxisIndex: 1, data: xy(plan.levels), symbol: 'none', lineStyle: { color: plan.violations ? '#f87171' : '#2dd4bf', width: 2.5 }, itemStyle: { color: '#2dd4bf' } },
      ],
    }
  }, [plan, cfg.depth, cfg.low, cfg.high, capacity, timestamps])
  return <section className="sup-pro sup-pro-dispatch" aria-label="24小时需水预测削峰填谷与清水池安全调度窗">
    <div className="sup-pro-heading"><b>{plant?.name || '水厂'} · 24h 削峰填谷</b><span className="sup-pro-badge warn">只读调蓄推演</span></div>
    {plant && <div className="sup-pro-inputs sup-pro-dispatch-inputs">{[['volume', '有效容积', 'm³'], ['depth', '总水深', 'm'], ['low', '死水位', 'm'], ['high', '高液位', 'm']].map(([key, label, unit]) => <label key={key}>{label}<input aria-label={label} type="number" min={key === 'low' ? 0 : 0.1} step={key === 'volume' ? 100 : 0.1} value={cfg[key]} onChange={e => update(key, e.target.value)} />{unit}</label>)}<label>平滑 {fmt(cfg.strength * 100, 0)}%<input aria-label="削峰平滑强度" type="range" min="0" max="1" step="0.1" value={cfg.strength} onChange={e => update('strength', e.target.value)} /></label></div>}
    <div className="sup-pro-chart">{option ? <Chart option={option} /> : <div className="sup-pro-empty">{!plant ? '请选择水厂' : !validHours ? '需完整24个连续小时预测，当前时序不完整' : '请核验容积、水深、当前液位及上下限（0≤死水位＜高液位≤总水深）'}</div>}</div>
    {plan && <div className={'sup-pro-result ' + (plan.violations || plan.final < plan.initial - 1 ? 'warn' : '')}><b>{plan.violations ? '安全窗越限 ' + plan.violations + ' 个时点 · 需调整供需约束' : plan.final < plan.initial - 1 ? '液位在窗内 · 期末蓄水需回补' : '24h 液位位于调度窗内'}</b><span>削峰 {fmt(plan.peakReduction, 0)} m³/h · 期末蓄水变化 {fmt(plan.final - plan.initial, 0)} m³ · 首小时{plan.rows[0].delta >= 0 ? '蓄水 ' : '放水 '}{fmt(Math.abs(plan.rows[0].delta), 0)} m³</span></div>}
    <p className="sup-pro-note">预测取当前水厂未来24h；初始液位取在线百分比。{asNumber(plant?.tankM3) == null ? '容积暂按2h设计出水量估算；' : ''}总水深6m、死水位30%、高液位90%为可编辑假设，非现场控制定值。逐时按 V(t+1)=V(t)+制水−需水核算；不含消防与事故储备校核。</p>
  </section>
}
