import React, { useEffect, useMemo, useState } from 'react'
import { Chart, fmt } from '../../../components/ui'
import { http } from '../../../api'
import './PipeProfileDrawer.css'

const num = (v, d) => v != null && v !== '' && Number.isFinite(Number(v)) ? Number(v) : d
const point = (p, names, fallback) => { for (const n of names) if (p?.[n] != null && Number.isFinite(Number(p[n]))) return Number(p[n]); return fallback }

export default function PipeProfileDrawer({ segment, manholes = [], onClose }) {
  const [direction, setDirection] = useState('downstream')
  const [profile, setProfile] = useState(null)
  const [derived, setDerived] = useState(false)
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    if (!segment?.id) return
    let live = true
    const controller = new AbortController()
    setLoading(true)
    http.get('/t27/profile/drainage', { params: { segId: segment.id, direction }, signal: controller.signal })
      .then(d => { if (live) { setProfile(d); setDerived(false) } })
      .catch(() => { if (live) { setProfile(null); setDerived(true) } })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false; controller.abort() }
  }, [segment?.id, direction])
  useEffect(() => {
    const close = e => { if (e.key === 'Escape') onClose() }
    document.addEventListener('keydown', close)
    return () => document.removeEventListener('keydown', close)
  }, [onClose])

  const result = useMemo(() => {
    const raw = profile?.stations || profile?.points || profile?.profile
    let stations = Array.isArray(raw) && raw.length > 1 ? raw.map((p, i) => ({
      name: p.name || p.manholeCode || ('井' + (i + 1)), distance: num(p.distanceM ?? p.distance, i * 35),
      ground: point(p, ['groundElevation', 'groundEl', 'groundM', 'ground'], null),
      invert: point(p, ['invertElevation', 'invertM', 'pipeBottom', 'bottom'], null),
      crown: point(p, ['crownElevation', 'crownM', 'pipeTop', 'top'], null),
      water: point(p, ['waterElevation', 'waterM', 'waterLevel'], null), depth: point(p, ['depthM', 'depth'], null),
    })) : []
    if (!stations.length) {
      const p = segment || {}, coords = p.path || p.coordinates || (p.lng1 != null && p.lng2 != null ? [[p.lng1, p.lat1], [p.lng2, p.lat2]] : [])
      const lngLatLen = coords.length > 1 ? coords.slice(1).reduce((a, c, i) => a + Math.hypot((c[0] - coords[i][0]) * 85000, (c[1] - coords[i][1]) * 111000), 0) : 0
      const length = Math.max(1, num(p.lengthM ?? p.length ?? p.len, lngLatLen || 180))
      const wellDepth = [p.upId, p.downId].map(id => manholes.find(m => String(m[0]) === String(id))?.[6]).filter(v => v != null && Number.isFinite(Number(v)))
      const inferredDepth = wellDepth.length ? wellDepth.reduce((a, b) => a + Number(b), 0) / wellDepth.length : 2.2
      const depth = Math.max(0.8, num(p.depthM ?? p.depth ?? p.startDepth, inferredDepth))
      const dia = Math.max(50, num(p.diameter, 600)) / 1000
      const slope = num(p.slopePermille ?? p.slope, 2.5), ground0 = num(p.groundElevation ?? p.groundEl ?? p.groundM ?? p.ground ?? p.upManhole?.groundEl, 12)
      stations = Array.from({ length: 7 }, (_, i) => {
        const distance = length * i / 6, ground = ground0 - distance * 0.0012
        const invert = ground0 - depth - distance * slope / 1000
        return { name: '井' + (i + 1), distance, ground, invert, crown: invert + dia, water: invert + dia * 0.55, depth }
      })
    }
    if (direction === 'upstream' && !(Array.isArray(raw) && raw.length > 1)) stations = [...stations].reverse()
    const fullnessRatio = Math.max(0, Math.min(1, num(profile?.fullnessPct ?? segment?.fullnessPct, 55) / 100))
    stations = stations.map(p => ({ ...p, water: p.water ?? p.invert + (p.crown - p.invert) * fullnessRatio }))
    const x = stations.map(p => Math.round(p.distance))
    const series = [
      { name: '管廊填充', type: 'custom', silent: true, tooltip: { show: false }, z: 1, clip: true, encode: { x: [0, 3], y: [1, 2, 4, 5] },
        data: stations.slice(0, -1).map((p, i) => [x[i], p.invert, p.crown, x[i + 1], stations[i + 1].invert, stations[i + 1].crown]),
        renderItem: (_, api) => ({ type: 'polygon', shape: { points: [api.coord([api.value(0), api.value(1)]), api.coord([api.value(0), api.value(2)]), api.coord([api.value(3), api.value(5)]), api.coord([api.value(3), api.value(4)])] }, style: { fill: 'rgba(56,189,248,.22)' } }) },
      { name: '检查井', type: 'custom', data: stations.map((p, i) => [x[i], p.invert, p.ground]), z: 8, encode: { x: 0, y: [1, 2] },
        tooltip: { show: false },
        renderItem: (params, api) => {
          const a = api.coord([api.value(0), api.value(1)]), b = api.coord([api.value(0), api.value(2)])
          return { type: 'group', children: [
            { type: 'line', shape: { x1: a[0], y1: a[1], x2: b[0], y2: b[1] }, style: { stroke: '#d2deeb', lineWidth: 2 } },
            { type: 'line', shape: { x1: b[0] - 5, y1: b[1], x2: b[0] + 5, y2: b[1] }, style: { stroke: '#d2deeb', lineWidth: 2 } },
            { type: 'text', style: { x: b[0], y: b[1] - 6, text: stations[params.dataIndex]?.name || '', textAlign: 'center', textVerticalAlign: 'bottom', fill: '#aebfd0', fontSize: 10 } },
          ] }
        } },
      { name: '地面高程', type: 'line', data: stations.map(p => p.ground), symbol: 'none', lineStyle: { color: '#c5ad77', width: 2 } },
      { name: '管底高程', type: 'line', data: stations.map(p => p.invert), symbol: 'none', lineStyle: { color: '#38bdf8', width: 1.8 } },
      { name: '管顶高程', type: 'line', data: stations.map(p => p.crown), symbol: 'none', lineStyle: { color: '#60a5fa', width: 1.8, type: 'dashed' } },
      { name: '实时水面', type: 'line', data: stations.map(p => p.water), symbol: 'circle', symbolSize: 4, lineStyle: { color: '#2ee6a6', width: 2, type: 'dashed' } },
    ]
    return { stations, inferred: !(Array.isArray(raw) && raw.length > 1), option: { animation: false, grid: { left: 54, right: 26, top: 38, bottom: 58, containLabel: true },
      legend: { top: 2, left: 'center', itemWidth: 12, itemHeight: 8, textStyle: { color: '#b9c9da', fontSize: 10 }, data: ['地面高程', '管顶高程', '管底高程', '实时水面', '检查井'] },
      tooltip: { trigger: 'axis', backgroundColor: 'rgba(5,18,37,.97)', borderColor: '#38bdf8', textStyle: { color: '#e2e8f0' }, formatter: params => { const i = params?.[0]?.dataIndex ?? 0, p = stations[i]; if (!p) return ''; const water = p.water == null ? p.invert + (p.crown - p.invert) * fullnessRatio : p.water; return '<b>' + p.name + ' · ' + fmt(p.distance, 0) + 'm</b><br/>地面高程：' + fmt(p.ground, 2) + 'm<br/>管顶埋深：' + fmt(p.ground - p.crown, 2) + 'm<br/>管底埋深：' + fmt(p.ground - p.invert, 2) + 'm<br/>当前水位：' + fmt(water, 2) + 'm<br/>充满度：' + fmt((water - p.invert) / Math.max(.01, p.crown - p.invert) * 100, 0) + '%' } },
      xAxis: { type: 'category', name: '沿程距离(m)', nameLocation: 'middle', nameGap: 28, data: x, axisLabel: { color: '#8ba4be' }, axisLine: { lineStyle: { color: '#52677f' } } },
      yAxis: { type: 'value', name: '高程(m)', scale: true, axisLabel: { color: '#8ba4be' }, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } }, series } }
  }, [profile, segment, manholes, direction])
  const slope = num(profile?.slopePermille ?? segment?.slopePermille ?? segment?.slope, 2.5)
  const fullness = num(profile?.fullnessPct ?? segment?.fullnessPct, 55)
  const velocity = num(profile?.velocityMs ?? segment?.velocityMs, 0.8)
  return <div className="dr-profile-backdrop" role="presentation" onClick={onClose}>
    <section className="dr-profile" role="dialog" aria-modal="true" aria-label="排水管段纵断面" onClick={e => e.stopPropagation()}>
      <header><div><b>{segment?.code || segment?.name || ('管段 ' + segment?.id)}</b><small>DN{segment?.diameter || '--'} · 工程纵断面</small></div><div className="dr-profile-actions">
        <button className={direction === 'downstream' ? 'on' : ''} onClick={() => setDirection('downstream')}>顺流追踪下游</button><button className={direction === 'upstream' ? 'on' : ''} onClick={() => setDirection('upstream')}>逆流溯源上游</button><button aria-label="关闭" onClick={onClose}>×</button></div></header>
      {loading ? <div className="dr-profile-empty">正在读取纵断面…</div> : <><div className="dr-profile-meta"><span>{derived || result.inferred ? '拓扑推算' : '实测纵断面'}</span><span>坡度 <b>{fmt(slope, 2)}‰</b></span><span className="dr-profile-fill">当前充满度 <b>{fmt(fullness, 0)}%</b></span><span>流速 <b>{fmt(velocity, 2)} m/s</b></span><span>检查井 {result.stations.length} 座</span></div><div className="dr-profile-chart"><Chart option={result.option} style={{ flex: 1, minHeight: 0 }} /><div className="dr-profile-legend"><span><i className="ground" />地面</span><span><i className="crown" />管顶</span><span><i className="invert" />管底</span><span><i className="water" />水位</span></div></div>{(derived || result.inferred) && <small className="dr-profile-note">拓扑推算 · 连续 6 节井段；缺测的地面高程、水位及流速采用示意边界。</small>}</>}
    </section>
  </div>
}
