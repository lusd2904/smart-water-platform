// D1 规则版本只读摘要与 D4 指标来源展示。当前两项均不接入考核结论。
import React, { useEffect, useState } from 'react'
import { http } from '../../../api'
import { fmt } from '../../../components/ui'
import { HudDeepLink, HudPanel, HudTag } from '../../../components/hud'
import './dispatch-meta.css'

const METRIC_DEFS = [
  ['inlet_hourly', '进厂小时水量', 'm³/h'],
  ['load_rate', '负荷率', '%'],
  ['overflow_count', '溢流事件数', '次'],
  ['overflow_volume', '溢流量', 'm³'],
  ['intercept_multiple', '截流倍数', '无量纲'],
  ['intercept_rate', '截流率', '%'],
  ['pump_kwh_per_kt', '泵站千吨水电耗', 'kWh/千吨'],
  ['leak_rate_rwl', 'CJJ 92 RWL 漏损率', '%'],
  ['leak_rate_rbl', 'CJJ 92 RBL 漏损率', '%'],
  ['pressure_pass_rate', '压力点合格率', '%'],
  ['quality_pass_rate', '水质合格率', '%'],
]

const SOURCE_TEXT = { measured: '实测', estimated: '估算', seed: '种子', missing: '缺测' }
const validNumber = value => typeof value === 'number' && Number.isFinite(value)
const timeText = value => {
  if (!value) return '缺测'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '缺测' : date.toLocaleString('zh-CN', { hour12: false })
}

function metricValue(value, source, isDemo, asOf, origin = null) {
  if (value == null || source === 'missing') return { value: null, source: 'missing', isDemo, asOf, origin }
  return { value, source, isDemo, asOf, origin }
}

function overviewMetrics(plant) {
  const rows = Object.fromEntries(METRIC_DEFS.map(([key]) => [key, metricValue(null, 'missing', null, null)]))
  if (!plant) return rows

  const asOf = plant.dataTs || null
  rows.inlet_hourly = metricValue(null, 'missing', null, asOf)
  rows.load_rate = metricValue(null, 'missing', null, asOf)
  const hasMeasuredInflow = validNumber(plant.inflow) && plant.quality === 'measured' && Boolean(plant.source)
  if (hasMeasuredInflow) {
    rows.inlet_hourly = metricValue(plant.inflow, 'measured', null, asOf, plant.source)
  }

  // 当前总览负荷率用实测进水量除以设计能力；接口没有逐项 isDemo，故按估算展示且不作考核。
  if (validNumber(plant.load) && plant.quality !== 'missing' && plant.quality !== 'stale') {
    rows.load_rate = metricValue(plant.load, 'estimated', null, asOf, '进厂实测量 / 设计能力')
  }
  return rows
}

function sourceForCondition(item) {
  if (item.value == null || item.source === 'missing' || item.quality === 'missing') return 'missing'
  if (item.quality === 'measured' || item.quality === 'stale') return 'measured'
  if (item.quality === 'demo' || item.quality === 'seed') return 'seed'
  return 'estimated'
}

function conditionState(item) {
  const source = sourceForCondition(item)
  if (source === 'missing') return '缺测'
  if (item.quality === 'stale') return '过期，不计命中'
  if (!item.exceeded) return source === 'measured' ? '未触线' : SOURCE_TEXT[source] + '，未触线'
  return source === 'measured' ? '实测触线' : SOURCE_TEXT[source] + '触线，仅供研判'
}

function conditionValue(item) {
  const source = sourceForCondition(item)
  if (source === 'missing') return '缺测'
  if (!validNumber(item.value)) return '缺测'
  return fmt(item.value, 1) + (item.unit || '')
}

function conditionRule(item) {
  if (!validNumber(item.limit)) return ''
  return (item.key === 'storage' ? '≤ ' : '≥ ') + fmt(item.limit, 1) + (item.unit || '')
}

export default function DispatchMetaPanel({ plants = [], constraints = [] }) {
  const [selectedPlantId, setSelectedPlantId] = useState('')
  const [ruleState, setRuleState] = useState({ data: null, loading: false })
  const availablePlants = plants.filter(item => item?.id != null)
  const plantId = availablePlants.some(item => String(item.id) === selectedPlantId)
    ? selectedPlantId
    : String(availablePlants[0]?.id ?? '')
  const plant = availablePlants.find(item => String(item.id) === plantId)
  const check = constraints.find(item => String(item.plantId) === plantId)
  const metrics = overviewMetrics(plant)
  const items = Array.isArray(check?.items) ? check.items : []
  const allMeasured = items.length > 0 && items.every(item => sourceForCondition(item) === 'measured' && item.quality !== 'stale')
  const conjunctionHit = check?.qualified === true && check?.estimated !== true && allMeasured && items.every(item => item.exceeded === true)

  useEffect(() => {
    if (!plantId) {
      setRuleState({ data: null, loading: false })
      return undefined
    }
    let alive = true
    setRuleState({ data: null, loading: true })
    http.get('/biz/config/dispatch-rules/active', { params: { plantId } })
      .then(data => { if (alive) setRuleState({ data, loading: false }) })
      .catch(() => { if (alive) setRuleState({ data: null, loading: false, error: true }) })
    return () => { alive = false }
  }, [plantId])

  const active = ruleState.data?.active
  const calcUnwired = ruleState.data?.appliedToCalc === false

  return <HudPanel
    title="规则版本与调度指标"
    icon="gauge"
    className="drh-meta-panel"
    style={{ flex: 'none', minHeight: 0, maxHeight: 246 }}
    bodyStyle={{ minHeight: 0, overflow: 'hidden' }}
    ext={<HudDeepLink to="/biz/config/dispatch-rules" inline>调度规则配置</HudDeepLink>}
  >
    <div className="drh-meta-scroll">
      <div className="drh-meta-rule">
        <div className="drh-meta-heading">
          <b>当前生效规则</b>
          {availablePlants.length > 1 && <label className="drh-meta-select">
            <span className="drh-meta-sr">规则厂站</span>
            <select value={plantId} onChange={event => setSelectedPlantId(event.target.value)} aria-label="选择规则厂站">
              {availablePlants.map(item => <option key={item.id} value={String(item.id)}>{item.short || item.name || '厂站 ' + item.id}</option>)}
            </select>
          </label>}
        </div>
        <div className="drh-meta-facts">
          <span>版本 <b>{ruleState.loading ? '读取中' : active?.version != null ? 'v' + active.version : '缺测'}</b></span>
          <span>生效 <b>{timeText(active?.effectiveFrom)}</b></span>
          <span>维护人 <b>{active?.updater || '缺测'}</b></span>
        </div>
        <div className="drh-meta-origin">source：{active?.source || 'missing'} · isDemo：{active ? (active.isDemo ? '是' : '否') : '未提供'} · asOf：{timeText(active?.asOf)}</div>
        <div className="drh-meta-caveat">
          {ruleState.error ? '规则版本接口暂不可读，按缺测展示。' : calcUnwired ? 'D1 版本尚未接入调度计算；下列命中按现行代码口径。' : '命中项来自当前工况检查。'}
        </div>
        <div className="drh-meta-hits" aria-label="当前工况命中规则">
          <span className="drh-meta-label">当前工况命中</span>
          {conjunctionHit && <HudTag c="cyan">D01 四项实测命中</HudTag>}
          {!items.length ? <span className="drh-meta-muted">工况缺测</span> : items.map(item => {
            const source = sourceForCondition(item)
            return <span key={item.key || item.name} className={source === 'measured' ? 'drh-meta-hit' : source === 'missing' ? 'drh-meta-muted' : 'drh-meta-est'}>
              {item.name}：{conditionValue(item)} {conditionRule(item)} · {conditionState(item)}；source：{source}（{item.source || 'missing'}） · isDemo：{item.isDemo == null ? '未提供' : item.isDemo ? '是' : '否'} · asOf：{timeText(item.dataTs)}
            </span>
          })}
        </div>
      </div>

      <div className="drh-meta-metrics">
        <div className="drh-meta-heading"><b>D4 调度指标</b><HudTag c="yellow">不作考核结论</HudTag></div>
        <div className="drh-meta-note">D4 当前没有读取接口；进厂量与负荷率取自现有总览，其余缺测。</div>
        <div className="drh-meta-list">
          {METRIC_DEFS.map(([key, label, unit]) => {
            const item = metrics[key]
            const missing = item.value == null || item.source === 'missing'
            const value = missing ? '缺测' : fmt(item.value, 2) + ' ' + unit
            return <div className="drh-meta-row" key={key}>
              <span className="drh-meta-name">{label}</span>
              <span className="drh-meta-value">{value}</span>
              <span className="drh-meta-source">source：{item.source}（{SOURCE_TEXT[item.source] || '缺测'}）{item.origin ? ' · 来源：' + item.origin : ''} · isDemo：{item.isDemo == null ? '未提供' : item.isDemo ? '是' : '否'} · asOf：{timeText(item.asOf)}</span>
            </div>
          })}
        </div>
      </div>
    </div>
  </HudPanel>
}
