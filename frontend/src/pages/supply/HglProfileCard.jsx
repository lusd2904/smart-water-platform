import { t29supfNumber, t29supfScalar } from './t29supf'
import { T29supfChart as Chart, T29supfMeta } from './t29supf-ui'
import React, { useEffect, useMemo, useState } from 'react'
import { fmt } from '../../components/ui'
import { http } from '../../api'

const n = t29supfNumber

export default function HglProfileCard({ target, network, onClose }) {
  const [data, setData] = useState(null)
  const [loading, setLoading] = useState(true)
  const pipe = useMemo(() => (network?.pipes || []).find(p => String(p.id) === String(target?.pipeId)) || (network?.pipes || []).find(p => target?.dmaId != null && String(p.dmaId) === String(target.dmaId)) || null, [network, target?.pipeId, target?.dmaId])
  const pipeId = target?.pipeId ?? pipe?.id
  useEffect(() => {
    if (!target) return
    let live = true
    const controller = new AbortController()
    setLoading(true)
    if (pipeId == null) { setData(null); setLoading(false); return () => { live = false } }
    http.get('/t27/profile/supply', { params: { pipeId, ...(target.dmaId != null ? { dmaId: target.dmaId } : {}) }, signal: controller.signal })
      .then(d => { if (live) { setData(d) } })
      .catch(() => { if (live) setData(null) })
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
    const source = data?.source === 'hydraulic_est' ? 'estimated' : data?.source
    const rows = (Array.isArray(raw) ? raw : []).filter(row => ['measured', 'estimated'].includes(row.source || source) && row.isDemo !== true && data?.isDemo !== true)
    const x = rows.map(p => n(p.distanceM ?? p.distance ?? p.distM))
    const vals = keys => rows.map(p => { for (const key of keys) if (p[key] != null) { const rowSource = p.source || source; return rowSource === 'estimated' ? n(p[key]) : t29supfScalar({ ...p, source: rowSource }, key) } return null })
    const ground = vals(['groundElevation', 'groundM', 'ground', 'groundEl'])
    const hgl = vals(['hglM', 'hgl', 'pressureHeadM', 'headM', 'measuredHeadM', 'hglEl'])
    const free = vals(['freePressureMpa', 'pressureMpa', 'pressMPa', 'freePressMPa'])
    const cl = vals(['chlorineMgL', 'clMgL', 'residualChlorine'])
    return { hgl, free, cl, inferred: !rows.length, estimated: source === 'estimated', option: { animation: false, grid: { left: 48, right: 48, top: 42, bottom: 46 },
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
      {loading ? <div className="sup-mute">正在读取水力剖面…</div> : <><div className="sup-hgl-meta"><span>{option.inferred ? '缺测（未接入可溯源剖面）' : option.estimated ? '推算' : '实测'}</span><span>测压水头 <b>{fmt(end, 1)} m</b></span><span>自由水压 <b>{fmt(option.free.at(-1), 3)} MPa</b></span><span>末端余氯 <b>{fmt(option.cl.at(-1), 2)} mg/L</b></span><span><b>DN{fmt(pipe?.diameter, 0)}</b></span></div><Chart option={option.option} hasData={!option.inferred} style={{ flex: 1, minHeight: 0 }} /><div className="sup-mute">{option.inferred ? '缺少可校验来源的剖面；不以默认压力、地形或余氯补值。' : option.estimated ? '由接口水力模型推算；不代表现场实测。' : '剖面仅显示带来源的测点；未接入字段保留缺测。'}<T29supfMeta meta={{ ...data, source: option.estimated ? 'estimated' : data?.source, note: option.estimated ? '水力模型推算，不代表现场实测' : data?.dataMeta?.note }} /></div></>}
    </section>
  </div>
}
