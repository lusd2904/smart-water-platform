import React from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { deepLink, Icon } from '../../../components/hud'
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

export function csvCell(value) {
  if (value == null) return '--'
  if (typeof value === 'number') return Number.isFinite(value) ? String(value) : '--'
  const text = String(value)
  if (!text.trim()) return '--'
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
}

export function csvNum(value, digits = 1) {
  if (value == null || value === '' || typeof value === 'boolean') return '--'
  const num = Number(value)
  if (!Number.isFinite(num)) return '--'
  return digits == null ? String(num) : num.toFixed(digits)
}

export function csvTime(value) {
  if (value == null || value === '') return '--'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '--'
  const pad = n => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export function exportDrainageCsv(filename, headers, rows) {
  if (!Array.isArray(rows) || rows.length === 0) return
  const lines = [headers, ...rows].map(row => row.map(csvCell).join(','))
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export { sourceLabel as drainageSourceLabel }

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

export function hasRuleAnomaly(observation) {
  if (!observation) return false
  const states = observation.ruleStates
  const hitByRule = RULES.some(rule => ruleDisplay(states?.[rule.key]).result === '命中')
  const hasRules = Array.isArray(observation.rules) && observation.rules.length > 0
  const hasScore = observation.score != null && Number.isFinite(Number(observation.score)) && Number(observation.score) > 0
  return hitByRule || hasRules || hasScore
}

export function DrainageRuleMonitor({ data, onSelect, onlyAnomaly = false, plantId = '', emptyText }) {
  const go = useNavigate()
  const { pathname } = useLocation()
  const observations = Array.isArray(data?.observations) ? data.observations : null
  if (observations === null) return <div className="t29-dtwin-empty">缺测</div>
  if (observations.length === 0) return <div className="t29-dtwin-empty">暂无排水户观测</div>

  const visibleObservations = observations.filter(observation => {
    if (plantId && observation?.plantId != null && String(observation.plantId) !== String(plantId)) return false
    if (onlyAnomaly && !hasRuleAnomaly(observation)) return false
    return true
  })

  if (visibleObservations.length === 0) {
    return <div className="t29-dtwin-empty">{emptyText || '当前筛选无异常排水户观测'}</div>
  }

  return <div className="t29-dtwin-monitor">
    {visibleObservations.map(observation => {
      const rootMeta = {
        source: observation?.source ?? 'missing',
        isDemo: observation?.isDemo === true,
        asOf: observation?.asOf,
      }
      const states = observation?.ruleStates
      const anomaly = hasRuleAnomaly(observation)
      const openBizWork = event => {
        event.stopPropagation()
        go(deepLink('/biz/work/alarms', {
          sector: 'drainage',
          plantId: observation?.plantId,
          kw: observation?.name || observation?.code,
        }, pathname))
      }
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
          <span className="t29-dtwin-household-kind">{observation?.industry || observation?.level || '排水户'}</span>
        </span>
        <span className="t29-dtwin-row-meta" style={{ justifyContent: 'space-between', alignItems: 'center', gap: 6 }}>
          <SourceMeta meta={rootMeta} />
          {anomaly && <button
            type="button"
            className="hud-btn ghost sm"
            style={{ height: 18, padding: '0 6px', fontSize: 10, borderColor: 'rgba(248,113,113,.45)', color: '#fca5a5' }}
            onClick={openBizWork}
            title="前往业务系统预警处置台账"
          >预警处置</button>}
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

export function DrainageSourcePanel({ infiltration, waterlog, loading, onlyAnomaly = false, plantId = '' }) {
  const go = useNavigate()
  const { pathname } = useLocation()
  const infilMeta = {
    source: infiltration?.source ?? 'missing',
    isDemo: infiltration?.isDemo === true,
    asOf: infiltration?.asOf,
  }
  const infilValue = infiltration?.totalInfilM3d
  const points = Array.isArray(waterlog?.points) ? waterlog.points : null

  if (loading) return <div className="t29-dtwin-source-loading"><i /><i /><i /></div>

  const visiblePoints = points === null ? null : points.filter(point => {
    if (plantId && point?.plantId != null && String(point.plantId) !== String(plantId)) return false
    if (onlyAnomaly) {
      const sample = waterlogSample(point)
      return sample.value != null && Number(sample.value) > 0
    }
    return true
  })

  const handleExportWaterlog = () => {
    if (!visiblePoints || visiblePoints.length === 0) return
    const headers = ['监测项', '编码', '实测值', '单位', '数据来源', '采集时间', '口径备注']
    const rows = [
      [
        '管网入渗估算流量',
        'INFIL-TOTAL',
        infilValue == null || infilMeta.source === 'missing' ? '--' : csvNum(infilValue, 1),
        'm³/d',
        sourceLabel(infilMeta.source),
        csvTime(infilMeta.asOf),
        infilMeta.isDemo ? '演示' : '常规',
      ],
      ...visiblePoints.map(point => {
        const sample = waterlogSample(point)
        return [
          point?.name || point?.code || '易涝点',
          point?.code,
          sample.value == null ? '--' : csvNum(sample.value, 1),
          'cm',
          sourceLabel(sample.meta.source),
          csvTime(sample.meta.asOf),
          sample.seedFallback ? 'MQTT 过期，回退种子' : sample.meta.isDemo ? '演示' : '实测/常规',
        ]
      }),
    ]
    exportDrainageCsv(`排水入渗与易涝点水深_${new Date().toISOString().slice(0, 10)}.csv`, headers, rows)
  }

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
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
          <SourceMeta meta={{ source: waterlog?.source ?? 'missing', isDemo: waterlog?.isDemo === true, asOf: waterlog?.asOf }} />
          {visiblePoints && visiblePoints.length > 0 && <button
            type="button"
            className="hud-btn ghost sm"
            style={{ height: 19, padding: '0 6px', fontSize: 10 }}
            onClick={handleExportWaterlog}
            title="导出入渗与易涝点水深 CSV（UTF-8 BOM）"
          ><Icon n="file" s={10} />导出</button>}
        </span>
      </div>
      {visiblePoints === null ? <div className="t29-dtwin-empty">缺测</div> : visiblePoints.length === 0 ? <div className="t29-dtwin-empty">{onlyAnomaly ? '当前筛选无积水易涝点' : '暂无易涝点'}</div> :
        <div className="t29-dtwin-waterlog-list">{visiblePoints.slice(0, 3).map(point => {
          const sample = waterlogSample(point)
          const hasWater = sample.value != null && Number(sample.value) > 0
          return <div className="t29-dtwin-waterlog-row" key={point?.id ?? point?.code ?? point?.name}>
            <span className="t29-dtwin-waterlog-name">{point?.name || point?.code || '易涝点'}</span>
            <span className="t29-dtwin-waterlog-value num" style={{ fontVariantNumeric: 'tabular-nums' }}>
              {sample.value == null ? '缺测' : formatNumber(sample.value, 1) + ' cm'}
            </span>
            <span className="t29-dtwin-waterlog-meta">
              <SourceMeta meta={sample.meta} />
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                {sample.seedFallback && <span className="t29-dtwin-fallback-note">MQTT 过期，回退种子</span>}
                {hasWater && <button
                  type="button"
                  className="hud-btn ghost sm"
                  style={{ height: 17, padding: '0 5px', fontSize: 9.5 }}
                  onClick={() => go(deepLink('/biz/work/alarms', { sector: 'drainage', plantId: point?.plantId, kw: point?.name || point?.code }, pathname))}
                >处置</button>}
              </span>
            </span>
          </div>
        })}</div>}
    </div>
  </div>
}
