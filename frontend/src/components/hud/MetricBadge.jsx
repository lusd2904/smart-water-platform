import React from 'react'
import './hud-pro.css'

const METRIC_STATES = {
  real: { label: 'IoT 实测', detail: '物联网设备采集的实测数据' },
  estimated: { label: '水力推算', detail: '由水力模型推算的数据' },
  demo: { label: '演示仿真', detail: '演示或仿真数据' },
  offline: { label: '离线/陈旧', detail: '数据源离线或数据已陈旧' },
}

export default function MetricBadge({ status = 'real', label, detail, title, className = '', style }) {
  const known = METRIC_STATES[status]
  const state = known || METRIC_STATES.offline
  const accessibleLabel = label || state.label
  return <span className={('water-hud-metric water-hud-metric-' + (known ? status : 'offline') + ' ' + className).trim()}
    style={style} title={title || detail || state.detail} aria-label={'数据可信度：' + accessibleLabel}>
    <i className="water-hud-metric-dot" aria-hidden="true" />{accessibleLabel}
  </span>
}

export { METRIC_STATES }
