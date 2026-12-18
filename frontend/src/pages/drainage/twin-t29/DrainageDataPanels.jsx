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

export const PT_KIND = {
  energy_total: '总能耗', head: '扬程', iot: '物联网实测', volume_total: '总水量',
  flow: '流量', level: '液位', pressure: '压力', conductivity: '电导率', cod: '化学需氧量',
  nh3: '氨氮', tn: '总氮', tp: '总磷', depth: '水深',
}

const pointKindLabel = value => PT_KIND[String(value || '').toLowerCase()] || (value ? String(value) : '测点')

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
  if (value == null || value === '' || typeof value === 'boolean') return '缺测'
  const num = Number(value)
  if (!Number.isFinite(num)) return '缺测'
  return num.toLocaleString('zh-CN', { maximumFractionDigits: digits })
}

function formatCellNum(value, digits = 1) {
  if (value == null || value === '' || typeof value === 'boolean') return '--'
  const num = Number(value)
  if (!Number.isFinite(num)) return '--'
  return num.toLocaleString('zh-CN', { maximumFractionDigits: digits })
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

export function DrainageRuleMonitor({ data, onSelect, emptyText }) {
  const observations = Array.isArray(data?.observations) ? data.observations : null
  const [page, setPage] = React.useState(1)
  const pageSize = 18
  if (observations === null) return <div className="t29-dtwin-empty">缺测</div>
  if (observations.length === 0) return <div className="t29-dtwin-empty">{emptyText || '暂无排水户观测'}</div>
  const pageCount = Math.max(1, Math.ceil(observations.length / pageSize))
  const currentPage = Math.min(page, pageCount)
  const pageRows = observations.slice((currentPage - 1) * pageSize, currentPage * pageSize)

  return <div className="t29-dtwin-monitor">
    <div className="t29-dtwin-monitor-summary">共 {observations.length} 户 · 当前显示 {pageRows.length} 户</div>
    {pageRows.map(observation => {
      const rootMeta = {
        source: observation?.source ?? 'missing',
        isDemo: observation?.isDemo === true,
        asOf: observation?.asOf,
      }
      const states = observation?.ruleStates
      return <div
        key={observation?.householdId ?? observation?.code ?? observation?.name}
        role="button"
        tabIndex={0}
        className="t29-dtwin-household"
        onClick={() => onSelect?.(observation)}
        onKeyDown={event => {
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault()
            onSelect?.(observation)
          }
        }}
        aria-label={'查看排水户 ' + (observation?.name || '未知') + ' 的规则监测状态'}
      >
        <span className="t29-dtwin-household-head">
          <span className="t29-dtwin-household-name">{observation?.name || '未命名排水户'}</span>
          <span className="t29-dtwin-household-kind">{pointKindLabel(observation?.pointType || observation?.kind || observation?.industry || observation?.level || '排水户')}</span>
        </span>
        <span className="t29-dtwin-row-meta">
          <SourceMeta meta={rootMeta} />
        </span>
        <span style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 4, fontSize: 10, color: 'var(--hud-t3)', fontVariantNumeric: 'tabular-nums' }}>
          <span className="num">COD <b style={{ color: '#dbeafe', fontVariantNumeric: 'tabular-nums' }}>{formatCellNum(observation?.cod, 0)}</b></span>
          <span className="num">电导 <b style={{ color: '#dbeafe', fontVariantNumeric: 'tabular-nums' }}>{formatCellNum(observation?.conductivity, 0)}</b></span>
          <span className="num">流量 <b style={{ color: '#dbeafe', fontVariantNumeric: 'tabular-nums' }}>{formatCellNum(observation?.flow, 1)}</b></span>
        </span>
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
      </div>
    })}
    {pageCount > 1 && <nav className="t29-dtwin-pagination" aria-label="排水户监视器分页">
      <button type="button" disabled={currentPage <= 1} onClick={() => setPage(value => Math.max(1, value - 1))}>上一页</button>
      <span>第 {currentPage} / {pageCount} 页</span>
      <button type="button" disabled={currentPage >= pageCount} onClick={() => setPage(value => Math.min(pageCount, value + 1))}>下一页</button>
    </nav>}
  </div>
}

export function waterlogSample(point) {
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

export function DrainageSourcePanel({ infiltration, waterlog, loading, onSelectPoint }) {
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
      <div className="t29-dtwin-value num" style={{ fontVariantNumeric: 'tabular-nums' }}>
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
          const clickable = Boolean(onSelectPoint && point?.lng != null && point?.lat != null)
          return <div
            className="t29-dtwin-waterlog-row"
            key={point?.id ?? point?.code ?? point?.name}
            role={clickable ? 'button' : undefined}
            tabIndex={clickable ? 0 : undefined}
            style={clickable ? { cursor: 'pointer' } : undefined}
            onClick={clickable ? () => onSelectPoint(point) : undefined}
            onKeyDown={clickable ? event => {
              if (event.key === 'Enter' || event.key === ' ') {
                event.preventDefault()
                onSelectPoint(point)
              }
            } : undefined}
          >
            <span className="t29-dtwin-waterlog-name">{point?.name || point?.code || '易涝点'}</span>
            <span className="t29-dtwin-waterlog-value num" style={{ fontVariantNumeric: 'tabular-nums' }}>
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
