import React from 'react'
import { HudTag } from '../../../components/hud'
import { isDemoNote } from './normalize'

// 接口 note 原样展示；口径里写了估算 / 演示 / 简化时，旁边标「演示口径，非考核」。
export function NoteLine({ note, error, label }) {
  if (!error && !note) return null
  const demo = isDemoNote(note)
  return <div className="drh-note">
    {demo && <HudTag c="yellow">演示口径，非考核</HudTag>}
    {label ? `${label}：` : ''}{error || note}
  </div>
}
