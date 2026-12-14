import React, { useEffect, useState } from 'react'
import { HudKpi, HudKpis, HudPanel, HudTag, HudDeepLink } from '../../components/hud'
import { aiApi } from './api'
import './p5c.css'

export function P5Overlay({ children, onClose }) {
  useEffect(() => {
    const onKey = e => { if (e.key === 'Escape') onClose() }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose])
  return <div className="p5c-overlay" role="dialog" aria-modal="true"
    onMouseDown={e => { if (e.target === e.currentTarget) onClose() }}>
    <button className="p5c-close" onClick={onClose}>关闭</button>
    {children}
  </div>
}

export function P5Vision() {
  const [d, setD] = useState(null)
  useEffect(() => {
    let alive = true
    aiApi.p5Vision().then(x => alive && setD(x)).catch(() => {})
    return () => { alive = false }
  }, [])
  const items = d?.items || []
  const n = items.length
  return <div className="p5c-page">
    <HudKpis>
      <HudKpi k="视觉场景" v={d ? n : null} unit="类" />
      <HudKpi k="复核通过率" v={n ? Math.round(items.reduce((a, x) => a + x.reviewRate, 0) / n * 100) : null} unit="%" />
      <HudKpi k="误报率" v={n ? Math.round(items.reduce((a, x) => a + x.falseRate, 0) / n * 100) : null} unit="%" />
    </HudKpis>
    <HudPanel ai title="视觉算法目录" ext={<HudDeepLink inline to="/biz/work/alarms">复核与转单</HudDeepLink>}>
      <div className="p5c-grid">
        {items.map(x => <div className="p5c-card" key={x.code}>
          <b>{x.name}</b>
          <HudTag c="cyan">{x.status}</HudTag>
          <span>复核通过率 {Math.round(x.reviewRate * 100)}%</span>
          <span>误报率 {Math.round(x.falseRate * 100)}%</span>
        </div>)}
      </div>
      <p className="p5c-note">{d?.caliber}</p>
    </HudPanel>
  </div>
}

export function P5Agent() {
  const [m, setM] = useState(null)
  const [c, setC] = useState(null)
  useEffect(() => {
    let alive = true
    Promise.all([aiApi.p5Models(), aiApi.p5Cases()]).then(([a, b]) => {
      if (!alive) return
      setM(a)
      setC(b)
    }).catch(() => {})
    return () => { alive = false }
  }, [])
  return <div className="p5c-page">
    <HudKpis>
      <HudKpi k="四级模型" v={m?.items?.length} unit="个" />
      <HudKpi k="已签发报告" v={c?.signedReports} unit="份" />
      <HudKpi k="案例引用" v={c?.citations ?? c?.items?.reduce((a, x) => a + x.citeCount, 0)} unit="次" />
    </HudKpis>
    <HudPanel ai title="L0–L3 模型与案例沉淀" ext={<HudDeepLink inline to="/biz/config">去配置</HudDeepLink>}>
      <div className="p5c-grid">
        {(m?.items || []).map(x => <div className="p5c-card" key={x.code}>
          <b>{x.level} · {x.name}</b>
          <span>{x.version} · 上线 {x.onlineAt}</span>
          <span>最近准确率 {Math.round(x.accuracy * 100)}%</span>
          <small>{x.scene}</small>
        </div>)}
      </div>
      <div className="p5c-list">
        {(c?.items || []).map(x => <div key={x.code}>
          <b>{x.title}</b>
          <span>{x.state} · 被引用 {x.citeCount} 次</span>
        </div>)}
      </div>
    </HudPanel>
  </div>
}
