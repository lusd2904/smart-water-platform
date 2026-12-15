import React from 'react'
import './drainage-data-panels.css'

const SOURCE_LABEL = {
  measured: '实测',
  estimated: '估算',
  seed: '种子',
  missing: '缺测',
  iot: '实测',
  stale: '种子',
}

const RULES = [
  { key: 'quality_spike', label: '水质突变' },
  { key: 'cond_spike', label: '电导突变' },
  { key: 'flow_anomaly', label: '水量异常' },
]

function sourceLabel(source) {
  return SOURCE_LABEL[source] || '未接入'
}

function formatTime(value) {
  if (value == null || value === '') return '时间缺测'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '时间缺测'
  return date.toLocaleString('zh-CN', {
    month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
  })
}

function formatNumber(value, digits = 1) {
  if (value == null || !Number.isFinite(Number(value))) return '缺测'
  return Number(value).toLocaleString('zh-CN', { maximumFractionDigits: digits })
}

function SourceMeta({ meta }) {
  const source = meta?.source ?? 'missing'
  return <span className="t29-dtwin-meta">
    <span className={'t29-dtwin-source t29-dtwin-source-' + source}>{sourceLabel(source)}</span>
    {meta?.isDemo === true && <span className="t29-dtwin-demo">演示</span>}
    <time title={meta?.asOf || '时间缺测'}>截至 {formatTime(meta?.asOf)}</time>
  </span>
}

function ruleDisplay(state) {
  const source = state?.source ?? 'missing'
  const monitored = source === 'measured' && state?.status === '已监测'
  const result = monitored && typeof state?.hit === 'boolean'
    ? (state.hit ? '命中' : '未命中')
    : null
  return { source, monitored, result, meta: { source, isDemo: state?.isDemo === true, asOf: state?.asOf } }
}

export function DrainageRuleMonitor({ data, onSelect }) {
  const observations = Array.isArray(data?.observations) ? data.observations : null
  if (observations === null) return <div className="t29-dtwin-empty">缺测</div>
  if (observations.length === 0) return <div className="t29-dtwin-empty">暂无排水户观测</div>

  return <div className="t29-dtwin-monitor">
    {observations.map(observation => {
      const rootMeta = {
        source: observation?.source ?? 'missing',
        isDemo: observation?.isDemo === true,
        asOf: observation?.asOf,
      }
      const states = observation?.ruleStates
      return <button
        key={observation?.householdId ?? observation?.code ?? observation?.name}
        type="button"
        className="t29-dtwin-household"
        onClick={() => onSelect?.(observation)}
        aria-label={'查看排水户 ' + (observation?.name || '未知') + ' 的规则监测状态'}
      >
        <span className="t29-dtwin-household-head">
          <span className="t29-dtwin-household-name">{observation?.name || '未命名排水户'}</span>
          <span className="t29-dtwin-household-kind">{observation?.industry || observation?.level || '排水户'}</span>
        </span>
        <span className="t29-dtwin-row-meta"><SourceMeta meta={rootMeta} /></span>
        <span className="t29-dtwin-rule-grid">
          {RULES.map(rule => {
            const item = ruleDisplay(states?.[rule.key])
            return <span className={'t29-dtwin-rule ' + (item.monitored ? 'is-monitored' : 'is-unmonitored')} key={rule.key}>
              <span className="t29-dtwin-rule-name">{rule.label}</span>
              <span className="t29-dtwin-rule-status">{item.monitored ? '已监测' : '未监测'}{item.result ? ' · ' + item.result : ''}</span>
              <SourceMeta meta={item.meta} />
            </span>
          })}
        </span>
      </button>
    })}
  </div>
}

function waterlogSample(point) {
  const observation = point?.observation
  const value = observation?.depthCm !== undefined ? observation.depthCm : point?.depthCm
  const source = observation?.source ?? point?.measurementSource ?? point?.source ?? 'missing'
  const isDemo = observation?.isDemo === true || point?.isDemo === true
  const missing = value == null || source === 'missing'
  const seedFallback = !missing && source !== 'measured' && source !== 'iot' && isDemo && (
    point?.source === 'stale' || point?.source === 'seed' || source === 'stale' || source === 'seed' || point?.measurementSource === 'seed'
  )
  return {
    value: missing ? null : value,
    meta: {
      source: missing ? 'missing' : seedFallback ? 'seed' : source,
      isDemo,
      asOf: observation?.asOf ?? point?.asOf ?? point?.observedAt,
    },
    seedFallback: point?.source === 'stale' && !missing,
  }
}

export function DrainageSourcePanel({ infiltration, waterlog, loading }) {
  const infilMeta = {
    source: infiltration?.source ?? 'missing',
    isDemo: infiltration?.isDemo === true,
    asOf: infiltration?.asOf,
  }
  const infilValue = infiltration?.totalInfilM3d
  const points = Array.isArray(waterlog?.points) ? waterlog.points : null

  if (loading) return <div className="t29-dtwin-source-loading"><i /><i /><i /></div>

  return <div className="t29-dtwin-source-panel">
    <div className="t29-dtwin-source-metric">
      <div className="t29-dtwin-source-heading">
        <strong>入渗流量</strong>
        <SourceMeta meta={infilMeta} />
      </div>
      <div className="t29-dtwin-value">
        {infilValue == null || infilMeta.source === 'missing' ? '缺测' : formatNumber(infilValue, 1)}
        {infilValue != null && infilMeta.source !== 'missing' && <small> m³/d</small>}
      </div>
    </div>
    <div className="t29-dtwin-waterlog">
      <div className="t29-dtwin-source-heading">
        <strong>易涝点 MQTT 水深</strong>
        <SourceMeta meta={{ source: waterlog?.source ?? 'missing', isDemo: waterlog?.isDemo === true, asOf: waterlog?.asOf }} />
      </div>
      {points === null ? <div className="t29-dtwin-empty">缺测</div> : points.length === 0 ? <div className="t29-dtwin-empty">暂无易涝点</div> :
        <div className="t29-dtwin-waterlog-list">{points.slice(0, 3).map(point => {
          const sample = waterlogSample(point)
          return <div className="t29-dtwin-waterlog-row" key={point?.id ?? point?.code ?? point?.name}>
            <span className="t29-dtwin-waterlog-name">{point?.name || point?.code || '易涝点'}</span>
            <span className="t29-dtwin-waterlog-value">
              {sample.value == null ? '缺测' : formatNumber(sample.value, 1) + ' cm'}
            </span>
            <span className="t29-dtwin-waterlog-meta">
              <SourceMeta meta={sample.meta} />
              {sample.seedFallback && <span className="t29-dtwin-fallback-note">MQTT 过期，回退种子</span>}
            </span>
          </div>
        })}</div>}
    </div>
  </div>
}
