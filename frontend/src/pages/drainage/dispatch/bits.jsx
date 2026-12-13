import React, { useState } from 'react'
import { HudTag } from '../../../components/hud'
import { isDemoNote } from './normalize'
import './dispatch.css'

// 接口 note 原样展示；口径里写了估算 / 演示 / 简化时，旁边标「演示口径，非考核」。
export function NoteLine({ note, error, label, compact }) {
  if (!error && !note) return null
  const demo = isDemoNote(note)
  const text = `${label ? `${label}：` : ''}${error || note}`
  if (compact) {
    return <div className="drh-note drh-note-compact" title={text}>
      {demo && <HudTag c="yellow">演示口径，非考核</HudTag>}
      <span className="drh-note-tx">{text}</span>
    </div>
  }
  return <div className="drh-note">
    {demo && <HudTag c="yellow">演示口径，非考核</HudTag>}
    {text}
  </div>
}

// 约束总览的长口径：默认单行省略，点「说明」看全文。悬停也能看到 title 全文。
export function CaliberLine({ note, error }) {
  const [open, setOpen] = useState(false)
  const text = error || note || ''
  if (!text) return null
  return <div className="drh-caliber">
    <div className="drh-caliber-row">
      {open
        ? <div className="drh-caliber-full">{text}</div>
        : <span className="drh-caliber-sum" title={text}>{text}</span>}
      <button type="button" className="drh-caliber-btn" aria-expanded={open} onClick={() => setOpen(v => !v)}>{open ? '收起' : '说明'}</button>
    </div>
  </div>
}
