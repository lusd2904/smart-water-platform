import React, { useEffect, useState } from 'react'
import './hud-pro.css'

const LEGEND_GROUPS = {
  supply: {
    id: 'supply', title: '供水管网 · GB 50013',
    items: [
      { id: 'raw', label: '原水管', kind: 'line', tone: 'raw' },
      { id: 'high-pressure', label: '高压管', kind: 'line', tone: 'high' },
      { id: 'medium-pressure', label: '中压管', kind: 'line', tone: 'medium' },
      { id: 'low-pressure', label: '低压管', kind: 'line', tone: 'low' },
      { id: 'valve', label: '阀门', kind: 'point', tone: 'valve' },
      { id: 'dma', label: 'DMA 分区', kind: 'area', tone: 'dma' },
    ],
  },
  drainage: {
    id: 'drainage', title: '排水管网 · GB 50014',
    items: [
      { id: 'wastewater', label: '污水管 WS', kind: 'line', tone: 'wastewater' },
      { id: 'rainwater', label: '雨水管 YS', kind: 'line', tone: 'rainwater' },
      { id: 'combined', label: '合流管 HL', kind: 'line', tone: 'combined' },
      { id: 'cross-connection', label: '混接点', kind: 'point', tone: 'cross' },
      { id: 'waterlogging', label: '易涝点', kind: 'point', tone: 'waterlogging' },
      { id: 'outfall', label: '排口', kind: 'point', tone: 'outfall' },
    ],
  },
}

const groupsFor = groups => {
  if (groups == null || groups === 'all') return Object.values(LEGEND_GROUPS)
  const requested = Array.isArray(groups) ? groups : [groups]
  return requested.map(group => LEGEND_GROUPS[group]).filter(Boolean)
}

function useTimelineOffset(enabled, explicitOffset) {
  const [offset, setOffset] = useState(explicitOffset ?? 76)

  useEffect(() => {
    if (explicitOffset != null) { setOffset(explicitOffset); return undefined }
    if (!enabled || typeof window === 'undefined') { setOffset(16); return undefined }

    const selectors = '[data-water-hud-timeline], .water-hud-timeline, .hud-timeline, .flood3d-controls'
    let frame = 0
    const measure = () => {
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(() => {
        const timeline = Array.from(document.querySelectorAll(selectors)).find(element => {
          const rect = element.getBoundingClientRect()
          const position = window.getComputedStyle(element).position
          return rect.height > 0 && rect.bottom >= window.innerHeight - 4 && (position === 'fixed' || position === 'absolute')
        })
        if (!timeline) { setOffset(76); return }
        setOffset(Math.max(16, Math.ceil(window.innerHeight - timeline.getBoundingClientRect().top + 12)))
      })
    }

    measure()
    window.addEventListener('resize', measure)
    const observer = typeof MutationObserver === 'undefined' ? null : new MutationObserver(measure)
    observer?.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['class', 'data-water-hud-timeline'] })
    return () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('resize', measure)
      observer?.disconnect()
    }
  }, [enabled, explicitOffset])

  return offset
}

export default function WaterLegend({ groups = 'all', collapsed = false, timeline = true, timelineOffset, className = '', style, title = '管网图例' }) {
  const visibleGroups = groupsFor(groups)
  const [closed, setClosed] = useState(() => new Set(collapsed ? visibleGroups.map(group => group.id) : []))
  const bottom = useTimelineOffset(timeline, timelineOffset)
  const toggle = id => setClosed(current => {
    const next = new Set(current)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    return next
  })

  return <aside className={('water-hud-legend ' + className).trim()} style={{ bottom: 'calc(' + bottom + 'px + env(safe-area-inset-bottom, 0px))', ...style }} aria-label={title}>
    <div className="water-hud-legend-head">
      <span className="water-hud-legend-title"><i aria-hidden="true" />{title}</span>
      <span className="water-hud-legend-count">{visibleGroups.length} 组</span>
    </div>
    {visibleGroups.map(group => {
      const isClosed = closed.has(group.id)
      return <section className="water-hud-legend-group" key={group.id}>
        <button type="button" className="water-hud-legend-toggle" aria-expanded={!isClosed}
          aria-controls={'water-hud-legend-' + group.id} onClick={() => toggle(group.id)}>
          <span>{group.title}</span><span className="water-hud-legend-chevron" aria-hidden="true">{isClosed ? '+' : '−'}</span>
        </button>
        {!isClosed && <ul className="water-hud-legend-items" id={'water-hud-legend-' + group.id}>
          {group.items.map(item => <li key={item.id}>
            <span className={'water-hud-symbol ' + item.kind + ' ' + item.tone} aria-hidden="true" />
            <span>{item.label}</span>
          </li>)}
        </ul>}
      </section>
    })}
  </aside>
}

export { LEGEND_GROUPS }
