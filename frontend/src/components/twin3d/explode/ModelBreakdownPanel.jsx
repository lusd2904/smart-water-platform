import React, { useEffect, useMemo } from 'react'
import './explode.css'

export function ModelBreakdownTrigger({ active = false, label, onClick, className = '', compact = false, disabled = false, title }) {
  const text = label || (active ? '收起模型拆解' : '模型组成 / 拆解')
  return (
    <button
      type="button"
      disabled={disabled}
      aria-pressed={!!active}
      title={title || '三维分层爆炸拆解并查看各工程部件组成'}
      className={'sw-exp-trigger' + (active ? ' is-on' : '') + (compact ? ' is-compact' : '') + (className ? ' ' + className : '')}
      onClick={onClick}
    >
      <span className="sw-exp-trigger__icon" aria-hidden="true">❖</span>
      <span>{text}</span>
    </button>
  )
}

export function ModelBreakdownPanel({
  open = false,
  snapshot,
  ratio = 0,
  onRatioChange,
  activePartId = null,
  isolate = false,
  onSelectPart,
  onToggleIsolate,
  onClose,
  modeBadge,
  placement = 'left',
  className = '',
  targets = [],
  activeTargetId = null,
  onSelectTarget,
}) {
  const parts = snapshot?.parts || []
  const targetList = Array.isArray(targets) ? targets : []
  const activePart = useMemo(() => parts.find(p => p.id === activePartId) || null, [parts, activePartId])
  useEffect(() => {
    if (open) document.documentElement.dataset.swExplodeOpen = '1'
    else delete document.documentElement.dataset.swExplodeOpen
    return () => { delete document.documentElement.dataset.swExplodeOpen }
  }, [open])
  if (!open || !snapshot) return null

  const pct = Math.round((Number(ratio) || 0) * 100)
  const badge = modeBadge || (snapshot.totalMeshes > 0 ? `三维拆解 · ${snapshot.totalMeshes} 构件` : '结构组成清单')

  return (
    <aside
      className={'sw-exp-panel sw-exp-panel--' + placement + (className ? ' ' + className : '')}
      data-blockers=""
      aria-label="三维模型组成与拆解"
    >
      <header className="sw-exp-head">
        <div className="sw-exp-head__title">
          <div className="sw-exp-eyebrow">
            <span>{snapshot.category || '三维模型拆解'}</span>
            <em className="sw-exp-badge">{badge}</em>
          </div>
          <h3>{snapshot.title}</h3>
        </div>
        <button type="button" className="sw-exp-close" aria-label="关闭模型拆解并合拢复位" onClick={onClose}>×</button>
      </header>

      {targetList.length > 0 && (
        <nav className="sw-exp-targets" aria-label="切换拆解构筑物">
          {targetList.map(target => (
            <button
              type="button"
              key={target.id}
              className={'sw-exp-target' + (target.id === activeTargetId ? ' is-active' : '')}
              aria-pressed={target.id === activeTargetId}
              title={target.category || target.label}
              onClick={() => onSelectTarget?.(target.id)}
            >
              {target.label}
            </button>
          ))}
        </nav>
      )}

      {snapshot.summary && <p className="sw-exp-summary">{snapshot.summary}</p>}

      <div className="sw-exp-controls">
        <div className="sw-exp-slider-row">
          <label htmlFor="sw-exp-ratio-range">拆解展开幅度</label>
          <output className="sw-exp-pct">{pct}%</output>
        </div>
        <input
          id="sw-exp-ratio-range"
          type="range"
          min="0"
          max="150"
          step="5"
          value={pct}
          aria-label="模型拆解展开幅度"
          onChange={e => onRatioChange?.(Number(e.target.value) / 100)}
        />
        <div className="sw-exp-actions">
          <button
            type="button"
            className={'sw-exp-btn' + (pct >= 80 ? ' is-active' : '')}
            onClick={() => onRatioChange?.(1)}
          >
            一键拆解 (100%)
          </button>
          <button
            type="button"
            className={'sw-exp-btn' + (pct === 0 ? ' is-active' : '')}
            onClick={() => { onRatioChange?.(0); onSelectPart?.(null) }}
          >
            合拢复位 (0%)
          </button>
        </div>
      </div>

      <div className="sw-exp-list-hd">
        <span>模型组成部件（{parts.length} 层）</span>
        {activePart && (
          <button
            type="button"
            className={'sw-exp-iso' + (isolate ? ' is-on' : '')}
            aria-pressed={!!isolate}
            onClick={() => onToggleIsolate?.(!isolate)}
          >
            {isolate ? '显示全部部件' : '独显此部件'}
          </button>
        )}
      </div>

      <div className="sw-exp-list" role="listbox" aria-label="模型组成部件列表">
        {parts.map((part, idx) => {
          const selected = part.id === activePartId
          return (
            <button
              type="button"
              key={part.id}
              role="option"
              aria-selected={selected}
              className={'sw-exp-item' + (selected ? ' is-selected' : '')}
              onClick={() => onSelectPart?.(selected ? null : part.id)}
            >
              <span className="sw-exp-item__idx" style={{ background: part.color || '#38bdf8' }}>{idx + 1}</span>
              <span className="sw-exp-item__body">
                <strong>{part.name}</strong>
                <small>{part.role}</small>
              </span>
              <span className="sw-exp-item__meta">
                {part.meshCount > 0 ? `${part.meshCount} 件` : '组成层'}
              </span>
            </button>
          )
        })}
      </div>

      {activePart && (
        <section className="sw-exp-detail" aria-live="polite">
          <div className="sw-exp-detail__hd">
            <i style={{ background: activePart.color || '#38bdf8' }} />
            <b>{activePart.name}</b>
          </div>
          <dl className="sw-exp-detail__dl">
            <div><dt>工艺作用</dt><dd>{activePart.role}</dd></div>
            <div><dt>典型规格</dt><dd>{activePart.spec}</dd></div>
            <div><dt>巡检要点</dt><dd>{activePart.inspect}</dd></div>
          </dl>
        </section>
      )}

      <footer className="sw-exp-foot">
        点击部件高亮透视 · 拖动滑块控制三维拆解幅度 · 关闭自动合拢复原
      </footer>
    </aside>
  )
}

export default ModelBreakdownPanel
