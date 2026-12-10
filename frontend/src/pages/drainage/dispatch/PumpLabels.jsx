// 运行泵数标签。样式里没有字形服务，不能用 symbol 文字层，改投到地图容器上的 HTML。
import React, { useEffect, useState } from 'react'

export default function PumpLabels({ map, ready, pumps, visible }) {
  const [boxes, setBoxes] = useState([])
  useEffect(() => {
    if (!map || !ready || !visible) { setBoxes([]); return }
    let raf = 0
    const upd = () => {
      cancelAnimationFrame(raf)
      raf = requestAnimationFrame(() => {
        const z = map.getZoom()
        const b = map.getBounds()
        const rows = (pumps || []).filter(p => p.running != null && p.lng != null && p.lat != null && b.contains([p.lng, p.lat]))
        const picked = (z >= 12.5 ? rows : rows.filter(p => p.gap == null || p.gap <= 0.8))
          .sort((a, c) => (a.gap ?? 99) - (c.gap ?? 99))
          .slice(0, 28)
        setBoxes(picked.map(p => {
          const pt = map.project([p.lng, p.lat])
          return { id: p.id, n: p.running, x: pt.x, y: pt.y }
        }))
      })
    }
    upd()
    map.on('move', upd)
    map.on('resize', upd)
    return () => { cancelAnimationFrame(raf); map.off('move', upd); map.off('resize', upd) }
  }, [map, ready, pumps, visible])
  if (!visible || !boxes.length) return null
  return <div className="drh-plabs">{boxes.map(b => <span key={b.id} className="drh-plab" style={{ left: b.x, top: b.y }}>{b.n}</span>)}</div>
}
