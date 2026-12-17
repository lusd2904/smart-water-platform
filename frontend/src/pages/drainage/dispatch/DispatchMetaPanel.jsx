// 调度规则版本只读摘要与运行指标溯源（不接入考核结论，缺测保持空值）。
import React, { useEffect, useState } from 'react'
import { http } from '../../../api'
import { fmt } from '../../../components/ui'
import { CaliberPopover, HudDeepLink, HudPanel, HudTag } from '../../../components/hud'
import './dispatch-meta.css'

const METRIC_DEFS = [
  ['inlet_hourly', '进厂小时水量', 'm³/h'],
  ['load_rate', '负荷率', '%'],
  ['overflow_count', '溢流事件数', '次'],
  ['overflow_volume', '溢流量', 'm³'],
  ['intercept_multiple', '截流倍数', '倍'],
  ['intercept_rate', '截流率', '%'],
  ['pump_kwh_per_kt', '泵站千吨水电耗', 'kWh/千吨'],
  ['leak_rate_rwl', 'CJJ 92 RWL 漏损率', '%'],
  ['leak_rate_rbl', 'CJJ 92 RBL 漏损率', '%'],
  ['pressure_pass_rate', '压力点合格率', '%'],
  ['quality_pass_rate', '水质合格率', '%'],
]

const SOURCE_TEXT = { measured: '实测', estimated: '估算', seed: '演示', missing: '缺测' }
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

function dispatchMetrics(rows) {
  const byCode = Object.fromEntries((Array.isArray(rows) ? rows : []).map(item => [item.code, item]))
  return Object.fromEntries(METRIC_DEFS.map(([code]) => {
    const item = byCode[code]
    return [code, item
      ? metricValue(item.value, item.source, item.isDemo, item.asOf, item.origin)
      : metricValue(null, 'missing', false, null)]
  }))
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
  if (item.quality === 'stale') return '过期'
  if (!item.exceeded) return '未触线'
  return source === 'measured' ? '实测触线' : SOURCE_TEXT[source] + '触线'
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

export default function DispatchMetaPanel({ plants = [], constraints = [], overview }) {
  const [selectedPlantId, setSelectedPlantId] = useState('')
  const [ruleState, setRuleState] = useState({ data: null, loading: false })
  const availablePlants = Array.isArray(ruleState.data?.plants) ? ruleState.data.plants : plants.filter(item => item?.id != null)
  const responsePlantId = ruleState.data?.plantId == null ? '' : String(ruleState.data.plantId)
  const plantId = availablePlants.some(item => String(item.id) === selectedPlantId)
    ? selectedPlantId
    : responsePlantId || String(availablePlants[0]?.id ?? '')
  const check = constraints.find(item => String(item.plantId) === plantId)
  const metrics = dispatchMetrics(ruleState.data?.metrics)
  const headlineMetrics = [
    ['调蓄可用容积率', overview?.storageRate, '%'],
    ['进厂小时水量', metrics.inlet_hourly.value, 'm³/h'],
    ['负荷率', metrics.load_rate.value, '%'],
  ].filter(([, value]) => validNumber(value))
  const visibleMetrics = METRIC_DEFS.filter(([key]) => validNumber(metrics[key].value))
  const missingMetrics = METRIC_DEFS.filter(([key]) => !validNumber(metrics[key].value))
  const items = Array.isArray(check?.items) ? check.items : []
  const allMeasured = items.length > 0 && items.every(item => sourceForCondition(item) === 'measured' && item.quality !== 'stale')
  const conjunctionHit = check?.qualified === true && check?.estimated !== true && allMeasured && items.every(item => item.exceeded === true)
  const anyExceeded = items.some(item => item.exceeded === true && sourceForCondition(item) !== 'missing' && item.quality !== 'stale')
  const conditionStable = items.length > 0 && items.every(item => sourceForCondition(item) !== 'missing' && item.quality !== 'stale' && item.exceeded !== true)

  useEffect(() => {
    let alive = true
    setRuleState({ data: null, loading: true })
    http.get('/drainage/dispatch/meta', { params: selectedPlantId ? { plantId: selectedPlantId } : {} })
      .then(data => { if (alive) setRuleState({ data, loading: false }) })
      .catch(() => { if (alive) setRuleState({ data: null, loading: false, error: true }) })
    return () => { alive = false }
  }, [selectedPlantId])

  const active = ruleState.data?.rule
  const calcUnwired = active?.appliedToCalc === false
  const hitTag = conjunctionHit
    ? <HudTag c="red">四项联调命中</HudTag>
    : anyExceeded
      ? <HudTag c="amber">单项触线 · 关注研判</HudTag>
      : !conditionStable
        ? <HudTag c="gray">工况待接入</HudTag>
        : <HudTag c="green">工况平稳</HudTag>

  return <HudPanel
    title="规则版本与调度指标"
    icon="gauge"
    className="drh-meta-panel"
    style={{ flex: 'none', minHeight: 0, maxHeight: 248 }}
    bodyStyle={{ minHeight: 0, overflow: 'hidden' }}
    ext={<span className="drh-meta-ext">
      <CaliberPopover label="数据溯源" title="规则版本与指标数据溯源" width={400}>
        <div className="drh-meta-pop-sec">
          <b>调度规则版本溯源</b>
          <p>
            {ruleState.error
              ? '规则版本接口暂不可读，按缺测展示。'
              : calcUnwired
                ? '当前规则版本尚未接入调度计算引擎，工况命中按现行线上规则执行。'
                : '命中结果来自当前实时工况自动核查。'}
          </p>
          <p className="drh-meta-pop-tech">
            source：{active?.source || 'missing'} · isDemo：{active ? (active.isDemo ? '是' : '否') : '未提供'} · asOf：{timeText(active?.asOf)}
          </p>
        </div>
        <div className="drh-meta-pop-sec">
          <b>工况约束技术明细</b>
          {!items.length
            ? <p>当前厂站暂无在线工况约束项。</p>
            : items.map(item => {
              const source = sourceForCondition(item)
              return <p key={item.key || item.name} className="drh-meta-pop-tech">
                {item.name}：{conditionValue(item)} {conditionRule(item)} · {conditionState(item)}；source：{source}（{item.source || 'missing'}） · isDemo：{item.isDemo == null ? '未提供' : item.isDemo ? '是' : '否'} · asOf：{timeText(item.dataTs)}
              </p>
            })}
        </div>
        <div className="drh-meta-pop-sec">
          <b>调度指标口径说明</b>
          <p>指标聚合值按真实采集来源展示，不作考核结论；未接入或缺测项保持「缺测」，不作 0 值填充。点击任意指标行可展开单条技术溯源。</p>
        </div>
      </CaliberPopover>
      <HudDeepLink to="/biz/config/dispatch-rules" inline>规则配置</HudDeepLink>
    </span>}
  >
    <div className="drh-meta-scroll">
      <div className="drh-meta-rule">
        <div className="drh-meta-summary">
          {availablePlants.length > 1 && <label className="drh-meta-select">
            <span className="drh-meta-sr">规则厂站</span>
            <select value={plantId} onChange={event => setSelectedPlantId(event.target.value)} aria-label="选择规则厂站">
              {availablePlants.map(item => <option key={item.id} value={String(item.id)}>{item.short || item.name || '厂站 ' + item.id}</option>)}
            </select>
          </label>}
          <HudTag c={conditionStable ? 'green' : anyExceeded ? 'amber' : 'cyan'}>
            当前工况 · {conditionStable ? '运行平稳' : anyExceeded ? '关注研判' : '待接入'}
          </HudTag>
          <span className={`drh-meta-pill${active?.version == null ? ' is-muted' : ''}`}
            title={`生效时间：${timeText(active?.effectiveFrom)} · 维护人：${active?.updater || '未提供'}`}>
            规则版本 <b>{ruleState.loading ? '读取中' : active?.version != null ? 'v' + active.version : '待接入'}</b>
          </span>
          {headlineMetrics.length ? headlineMetrics.map(([label, value, unit]) => <span className="drh-meta-pill is-live" key={label}>
            {label} <b>{fmt(value, 1)}{unit}</b>
          </span>) : <span className="drh-meta-pill is-muted">核心指标待接入</span>}
        </div>

        <div className="drh-meta-strategy" aria-label="当前工况命中规则">
          <div className="drh-meta-strategy-head">
            <span className="drh-meta-label">当前工况命中</span>
            {hitTag}
          </div>
          {!!items.length && <div className="drh-meta-conds">
            {items.map(item => {
              const source = sourceForCondition(item)
              const hit = item.exceeded === true && source !== 'missing' && item.quality !== 'stale'
              return <span
                key={item.key || item.name}
                className={`drh-meta-cond${hit ? ' is-hit' : ''}${source === 'missing' ? ' is-miss' : ''}`}
                title={`${item.name} ${conditionRule(item)} · ${conditionState(item)}`}
              >
                <i className={`drh-meta-dot is-${source}`} aria-hidden="true" />
                <span className="drh-meta-cond-k">{item.name}</span>
                <b className="num">{conditionValue(item)}</b>
              </span>
            })}
          </div>}
        </div>
      </div>

      <div className="drh-meta-metrics">
        <div className="drh-meta-heading">
          <b>运行调度指标</b>
          <span className="drh-meta-legend">
            <i className="drh-meta-dot is-measured" />实测
            <i className="drh-meta-dot is-estimated" />估算
            <i className="drh-meta-dot is-missing" />缺测
          </span>
        </div>
        <div className="drh-meta-list">
          {visibleMetrics.map(([key, label, unit]) => {
            const item = metrics[key]
            const srcKey = item.source || 'missing'
            return <details className="drh-meta-row" key={key}>
              <summary className="drh-meta-row-sum">
                <span className="drh-meta-name-wrap">
                  <i className={`drh-meta-dot is-${srcKey}`} title={SOURCE_TEXT[srcKey] || '缺测'} aria-hidden="true" />
                  <span className="drh-meta-name" title={label}>{label}</span>
                </span>
                <span className="drh-meta-value num">{fmt(item.value, 2)}<small>{unit}</small></span>
              </summary>
              <div className="drh-meta-source">
                source：{item.source}（{SOURCE_TEXT[item.source] || '缺测'}）{item.origin ? ' · 来源：' + item.origin : ''} · isDemo：{item.isDemo == null ? '未提供' : item.isDemo ? '是' : '否'} · asOf：{timeText(item.asOf)}
              </div>
            </details>
          })}
          {!!missingMetrics.length && <details className="drh-meta-row drh-meta-missing-group">
            <summary className="drh-meta-row-sum">
              <span className="drh-meta-name-wrap"><i className="drh-meta-dot is-missing" aria-hidden="true" />
                <span className="drh-meta-name">未接入 / 缺测指标</span></span>
              <span className="drh-meta-miss">{missingMetrics.length} 项</span>
            </summary>
            <div className="drh-meta-source">{missingMetrics.map(([key, label]) => {
              const item = metrics[key]
              return <span key={key} className="drh-meta-missing-item">{label}：缺测 · source：{item.source} · asOf：{timeText(item.asOf)}</span>
            })}</div>
          </details>}
        </div>
      </div>
    </div>
  </HudPanel>
}
