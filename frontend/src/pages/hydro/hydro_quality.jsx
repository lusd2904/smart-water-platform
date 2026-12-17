import React from 'react'
import { createPortal } from 'react-dom'
import { HudTag } from '../../components/hud'
import { http, useApi } from '../../api'
import './f1.css'

const QUALITY_TEXT = { good: '正常', stale: '过期', missing: '缺测' }

function displayTime(value) {
  if (!value) return '未知'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '未知'
  return date.toLocaleString('zh-CN', { hour12: false })
}

export function HydroDataQuality({ value, compact = false }) {
  const meta = value?.dataQuality || value
  if (!meta?.source) return null
  const demo = meta.source !== 'measured'
  return <span className={'hyd-data-quality' + (compact ? ' compact' : '')}>
    {demo && <HudTag c="yellow">演示数据</HudTag>}
    <span className={'hyd-data-quality-state ' + (meta.quality || 'missing')}>质量 {QUALITY_TEXT[meta.quality] || '未知'}</span>
    <span>采集/生成时间 {displayTime(meta.collectedAt)}</span>
  </span>
}

// Keep provenance visible when a cockpit switches to an immersive view.
export function HydroQualityBoundary({ endpoint, children }) {
  const query = useApi(() => http.get(endpoint), [endpoint])
  const host = typeof document !== 'undefined' ? (document.querySelector('.screen-fit') || document.body) : null
  const overlay = <aside className="hyd-quality-overlay" aria-label="水利数据来源与质量">
    {query.error ? <span className="hyd-data-quality-state missing">数据质量未知：{query.error}</span> : <HydroDataQuality value={query.data} compact />}
  </aside>
  return <>{children}{host ? createPortal(overlay, host) : null}</>
}
