import React, { useEffect, useMemo, useState } from 'react'
import { Chart, fmt } from '../../components/ui'
import { http } from '../../api'

const n = (v, fallback = 0) => v != null && v !== '' && Number.isFinite(Number(v)) ? Number(v) : fallback

export default function HglProfileCard({ target, network, onClose }) {
  const [data, setData] = useState(null)
  const [estimated, setEstimated] = useState(false)
  const [loading, setLoading] = useState(true)
  const pipe = useMemo(() => (network?.pipes || []).find(p => String(p.id) === String(target?.pipeId)) || (network?.pipes || []).find(p => target?.dmaId != null && String(p.dmaId) === String(target.dmaId)) || null, [network, target?.pipeId, target?.dmaId])
  const pipeId = target?.pipeId ?? pipe?.id
  useEffect(() => {
    if (!target) return
    let live = true
    const controller = new AbortController()
    setLoading(true)
    if (pipeId == null) { setData(null); setEstimated(true); setLoading(false); return () => { live = false } }
    http.get('/t27/profile/supply', { params: { pipeId, ...(target.dmaId != null ? { dmaId: target.dmaId } : {}) }, signal: controller.signal })
      .then(d => { if (live) { setData(d); setEstimated(false) } })
      .catch(() => { if (live) { setData(null); setEstimated(true) } })
      .finally(() => { if (live) setLoading(false) })
    return () => { live = false; controller.abort() }
  }, [pipeId, target?.dmaId])
  useEffect(() => {
    const close = e => { if (e.key === 'Escape') onClose() }
    document.addEventListener('keydown', close)
    return () => document.removeEventListener('keydown', close)
  }, [onClose])
  const option = useMemo(() => {
    const raw = data?.stations || data?.points || data?.profile
    let rows = Array.isArray(raw) && raw.length > 1 ? raw : []
    if (!rows.length) {
      const sourcePipe = pipe || {}
      const path = sourcePipe.path || []
      const length = Math.max(1, n(sourcePipe.lengthM ?? sourcePipe.length, path.length > 1 ? path.slice(1).reduce((a, c, i) => a + Math.hypot((c[0] - path[i][0]) * 85000, (c[1] - path[i][1]) * 111000), 0) : 1000))
      const pressureM = n(sourcePipe.pressMpa ?? sourcePipe.pressMPa, 0.42) * 101.97
      const flow = Math.abs(n(sourcePipe.flowM3h, 100)), diameter = Math.max(.15, n(sourcePipe.diameter, 400) / 1000)
      const velocity = flow / 3600 / (Math.PI * diameter * diameter / 4)
      const loss = .025 * length / diameter * velocity * velocity / (2 * 9.81)
      rows = Array.from({ length: 6 }, (_, i) => ({ distanceM: length * i / 5, groundM: 18 - i * 0.35,
        hglM: 18 + pressureM - loss * i / 5, clMgL: Math.max(0.08, 0.55 * Math.exp(-.00005 * length * i / 5 / Math.max(.1, velocity))) }))
    }
    const x = rows.map((p, i) => Math.round(n(p.distanceM ?? p.distance, i * 200)))
    const vals = (keys, fallback) => rows.map((p, i) => { for (const k of keys) if (p?.[k] != null) return n(p[k]); return fallback(i) })
    const ground = vals(['groundElevation', 'groundM', 'ground'], i => 18 - i * .3)
    const hgl = vals(['hglM', 'hgl', 'pressureHeadM', 'headM', 'measuredHeadM'], i => 42 - i * 2.5)
    const free = vals(['freePressureMpa', 'pressureMpa', 'pressMPa'], i => Math.max(0, (hgl[i] - ground[i]) / 101.97))
    const cl = vals(['chlorineMgL', 'clMgL', 'residualChlorine'], i => Math.max(.12, .55 - i * .07))
    return { hgl, free, cl, inferred: !(Array.isArray(raw) && raw.length > 1), option: { animation: false, grid: { left: 48, right: 48, top: 42, bottom: 46 },
      legend: { top: 4, textStyle: { color: '#b9c9da', fontSize: 10 } }, tooltip: { trigger: 'axis', formatter: items => {
        const i = items[0]?.dataIndex ?? 0
        return '沿程 ' + fmt(x[i], 0) + ' m<br/>地面高程 ' + fmt(ground[i], 2) + ' m<br/>测压水头 ' + fmt(hgl[i], 2) + ' m<br/>自由水压 ' + fmt(free[i], 3) + ' MPa<br/>余氯 ' + fmt(cl[i], 2) + ' mg/L'
      } },
      xAxis: { type: 'category', name: '沿程距离(m)', data: x, axisLabel: { color: '#8ba4be' } },
      yAxis: [{ type: 'value', name: '水头(m)', axisLabel: { color: '#8ba4be' }, splitLine: { lineStyle: { color: 'rgba(148,195,240,.12)' } } }, { type: 'value', name: '余氯(mg/L)', axisLabel: { color: '#8ba4be' } }],
      series: [
        { name: '地面高程', type: 'line', data: ground, symbol: 'none', lineStyle: { color: '#c5ad77', type: 'dashed' } },
        { name: '水力坡降线 HGL', type: 'line', data: hgl, symbol: 'circle', symbolSize: 5, lineStyle: { color: '#38bdf8', width: 2.5 }, areaStyle: { color: 'rgba(56,189,248,.13)' } },
        { name: '末端余氯(mg/L)', type: 'line', yAxisIndex: 1, data: cl, symbol: 'circle', symbolSize: 4, lineStyle: { color: '#fbbf24', width: 2 } },
      ] } }
  }, [data, pipe])
  const end = option.hgl.at(-1)
  return <div className="sup-hgl-backdrop" role="presentation" onClick={onClose}>
    <section className="sup-hgl-card" role="dialog" aria-modal="true" aria-label="供水水力剖面" onClick={e => e.stopPropagation()}>
      <header><div><b>{target?.name || (target?.pipeId ? '管段 ' + target.pipeId : 'DMA 分区')} · 水力剖面</b><small>沿程 HGL 与余氯衰减双轴分析</small></div><button aria-label="关闭" onClick={onClose}>×</button></header>
      {loading ? <div className="sup-mute">正在读取水力剖面…</div> : <><div className="sup-hgl-meta"><span>{estimated || option.inferred ? '水力推算' : '实测剖面'}</span><span>测压水头 <b>{fmt(end, 1)} m</b></span><span>自由水压 <b>{fmt(option.free.at(-1), 3)} MPa</b></span><span>末端余氯 <b>{fmt(option.cl.at(-1), 2)} mg/L</b></span><span><b>DN{fmt(pipe?.diameter, 0)}</b></span></div><Chart option={option.option} style={{ flex: 1, minHeight: 0 }} /><div className="sup-mute">{estimated || option.inferred ? '水力推算：由管径、压力与流量按沿程阻力计算；地形与余氯衰减采用示意边界。' : '剖面包含地面高程、测压水头、自由水压与末端余氯。'}</div></>}
    </section>
  </div>
}
