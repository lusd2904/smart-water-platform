import React, { useState } from 'react'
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

export function HydroEmergencyExercise({ compact = false, overview }) {
  const canExercise = overview?.view?.canExercise
  const canHigh = overview?.view?.canHigh
  const [level, setLevel] = useState(4)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const note = overview?.view?.launchBlockReason || '真实响应确认已禁用：触发条件来自演示或推算数据。'
  const confirmExercise = async () => {
    if (!canExercise) return
    setBusy(true)
    setMessage('')
    try {
      const result = await http.post('/hydro/flood/responses', { level: Number(level), mode: 'exercise' })
      setMessage('演练已确认 · ' + (result?.code || '不写入台账'))
    } catch (error) {
      setMessage(error?.message || '演练确认失败')
    } finally {
      setBusy(false)
    }
  }
  return <div className={'hyd-exercise' + (compact ? ' compact' : '')}>
    <div className="hyd-exercise-note" title={note}>{note}</div>
    <div className="hyd-exercise-action">
      <label>演练级别 <select className="hyd-in" value={level} onChange={event => setLevel(event.target.value)} disabled={!canExercise || busy}>{(canHigh ? [4, 3, 2, 1] : [4, 3]).map(item => <option key={item} value={item}>{['', 'Ⅰ级', 'Ⅱ级', 'Ⅲ级', 'Ⅳ级'][item]}</option>)}</select></label>
      <button type="button" className="hud-btn sm" disabled={busy || !canExercise} title={canExercise ? '仅演练，不写入响应台账' : '演练确认须区域级及以上，并具有应急审批权限'} onClick={confirmExercise}>{busy ? '提交中…' : '演练确认'}</button>
    </div>
    {message && <div className="hyd-exercise-result" role="status">{message}</div>}
  </div>
}

// Keep provenance visible when a cockpit switches to an immersive view.
export function HydroQualityBoundary({ endpoint, children, emergency = false }) {
  const query = useApi(() => http.get(endpoint), [endpoint])
  const host = typeof document !== 'undefined' ? (document.querySelector('.screen-fit') || document.body) : null
  const overlay = <aside className={'hyd-quality-overlay' + (emergency ? ' has-emergency' : '')} aria-label="水利数据来源与质量">
    {query.error ? <span className="hyd-data-quality-state missing">数据质量未知：{query.error}</span> : <HydroDataQuality value={query.data} compact />}
    {emergency && <HydroEmergencyExercise key={endpoint} compact overview={query.data} />}
  </aside>
  return <>{children}{host ? createPortal(overlay, host) : null}</>
}
