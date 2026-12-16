import React, { useEffect, useRef, useState } from 'react'
import './hud-pro.css'

/**
 * 业务口径与数据溯源折叠气泡：
 * 将原本占满大屏的公式口径、缺测规则、演示数据说明、数据库表名收纳至精巧的 `ⓘ 口径` 触发胶囊中，
 * 既保持指挥大屏第一眼极致清爽专业，又 100% 保留完整可查的业务口径与诚实溯源。
 */
export function CaliberPopover({
  label = '口径',
  title = '指标口径与数据来源',
  badge,
  tone = 'info',
  align = 'right',
  direction = 'down',
  width = 340,
  className = '',
  children,
}) {
  const [open, setOpen] = useState(false)
  const wrapRef = useRef(null)

  useEffect(() => {
    if (!open) return undefined
    const onDown = e => { if (!wrapRef.current?.contains(e.target)) setOpen(false) }
    const onKey = e => { if (e.key === 'Escape') setOpen(false) }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  return (
    <span ref={wrapRef} className={`sw-caliber-wrap ${className}`.trim()}>
      <button
        type="button"
        className={`sw-caliber-btn tone-${tone}${open ? ' is-open' : ''}`}
        onClick={e => { e.stopPropagation(); setOpen(v => !v) }}
        aria-expanded={open}
        aria-haspopup="dialog"
        title={title}
      >
        <span className="sw-caliber-ico" aria-hidden="true">i</span>
        <span>{label}</span>
        {badge ? <em className="sw-caliber-badge">{badge}</em> : null}
      </button>
      {open && (
        <div
          className={`sw-caliber-pop align-${align} dir-${direction}`}
          style={{ width: typeof width === 'number' ? `min(${width}px, calc(100vw - 32px))` : width }}
          role="dialog"
          aria-label={title}
          onClick={e => e.stopPropagation()}
        >
          <div className="sw-caliber-head">
            <span>{title}</span>
            <button type="button" className="sw-caliber-x" onClick={() => setOpen(false)} aria-label="关闭说明">×</button>
          </div>
          <div className="sw-caliber-body">{children}</div>
        </div>
      )}
    </span>
  )
}

/**
 * 紧凑空态条：替代大面积全黑空坐标轴，保持业务卡片节奏紧凑
 */
export function CompactEmpty({ title = '暂无在线实测数据', hint = '物联测点接入后自动展示曲线', className = '' }) {
  return (
    <div className={`sw-compact-empty ${className}`.trim()}>
      <span className="sw-compact-empty-dot" aria-hidden="true" />
      <span className="sw-compact-empty-title">{title}</span>
      {hint ? <span className="sw-compact-empty-hint">{hint}</span> : null}
    </div>
  )
}

export default CaliberPopover
