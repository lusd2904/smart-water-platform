import React, { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { http } from '../../../api'
import { Drawer } from '../../../components/ui'
import { HudChart, HudPanel, HudTag, Icon } from '../../../components/hud'
import './p5a.css'

// 页面在统一缩放舞台内。挂到所在 page，避开顶部条裁剪，保留舞台坐标。
export function Detail({ label, title = label, children, disabled, width = 990 }) {
  const [host, setHost] = useState(null)
  useEffect(() => {
    if (!host) return
    const close = e => { if (e.key === 'Escape') setHost(null) }
    document.addEventListener('keydown', close)
    return () => document.removeEventListener('keydown', close)
  }, [host])
  return <>
    <button type="button" className="p5a-action" disabled={disabled} onClick={e => setHost(e.currentTarget.closest('.page') || document.body)}>
      <Icon n="chart" s={14} />{label}
    </button>
    {host && createPortal(<Drawer width={width} title={title} onClose={() => setHost(null)}>
      <div className="p5a-stack">{children}</div>
    </Drawer>, host)}
  </>
}

export function useP5(path, plantId, preset, refresh = 0) {
  const [state, set] = useState({})
  const key = `${path}/${plantId}/${preset}`
  useEffect(() => {
    if (plantId === null) return
    let alive = true, timer
    const read = () => http.get(`/p5/${path}`, { params: { plantId, preset } })
      .then(data => { if (alive) set({ key, data }) })
      .catch(e => { if (alive) set({ key, error: e.message || '读取失败' }) })
      .finally(() => { if (alive && refresh) timer = setTimeout(read, refresh) })
    read()
    return () => { alive = false; clearTimeout(timer) }
  }, [key, refresh])
  return state.key === key ? state : {}
}

export function Readout({ state: { data, error }, children, note }) {
  if (error || !data?.rows?.length) return <div className="p5a-note">{error || (data ? '当前范围暂无数据' : '正在读取…')}</div>
  return <>
    <div className="p5a-note"><HudTag c="amber">{data.caliber}</HudTag>　只读 · {data.asOf}　{note}</div>
    {children(data.rows)}
  </>
}

export function Grid({ heads, rows }) {
  return <div className="p5a-grid"><table>
    <thead><tr>{heads.map(h => <th key={h}>{h}</th>)}</tr></thead>
    <tbody>{rows.map((row, i) => <tr key={i}>{row.map((cell, j) => <td key={j}>{cell ?? '—'}</td>)}</tr>)}</tbody>
  </table>{!rows.length && <div className="p5a-note">暂无记录</div>}</div>
}

export function Plot({ title, labels, series, line = false }) {
  const axisLabel = { hideOverlap: true, color: '#9fbcd9' }
  return <HudPanel title={title} icon="chart"><HudChart height={228} option={{
    grid: { containLabel: true, top: 36, bottom: 4, left: 4, right: 12 },
    legend: { top: 0, itemWidth: 12, itemHeight: 7, textStyle: { color: '#accce7' } },
    tooltip: { trigger: 'axis', confine: true },
    xAxis: { type: 'category', data: labels, axisLabel },
    yAxis: { type: 'value', splitNumber: 4, axisLabel },
    series: series.map(([name, data]) => ({ name, data, type: line ? 'line' : 'bar',
      stack: line ? undefined : 'sum', showSymbol: false, barMaxWidth: 42 })),
  }} /></HudPanel>
}
