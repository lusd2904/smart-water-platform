import React, { useEffect, useMemo, useState } from 'react'
import { TwinCanvas } from '../../../components/twin3d'
import { build } from './rural_wwtp_model.js'
import './rural3d.css'

const CAMERAS = {
  all: { label: '站区全景', position: [19, 15, 22], target: [0, 1.5, 0] },
  chambers: { label: '厢体五室透视', position: [5, 7, 15], target: [0, 1.6, 0] },
  blower: { label: '风机与光伏控制', position: [10, 8, -11], target: [1.4, 1.3, -2.5] },
  wetland: { label: '生态出水', position: [12, 6, 10], target: [4.8, 1.5, 0] },
}
const num = (v, digits = 1) => Number.isFinite(Number(v)) ? Number(v).toFixed(digits) : '--'

export default function RuralStation3D({ station = {}, detail, onClose }) {
  const [view, setView] = useState('all')
  const [shellOpacity, setShellOpacity] = useState(0.4)
  const [cut, setCut] = useState(0)
  const model = useMemo(() => build({ ...station, ...(detail?.station || {}) }), [station.id, station.code])
  const current = { ...station, ...(detail?.station || {}) }
  useEffect(() => { model.userData.updateState(current) }, [model, current.status, current.compliant, current.loadRate, current.dailyKwh, current.powerAnom, current.zeroDays, current.code])
  useEffect(() => { model.userData.setShellOpacity?.(shellOpacity) }, [model, shellOpacity])
  useEffect(() => { model.userData.setCutProgress?.(cut) }, [model, cut])
  const statusName = current.status === 'running' ? '运行' : current.status === 'fault' ? '故障' : '离线'
  const data = [
    ['负荷率', num(current.loadRate) + '%'],
    ['日耗电', num(current.dailyKwh) + ' kWh'],
    ['出水', current.compliant === false ? '超标' : current.compliant === true ? '达标' : '--'],
    ['连续零电量', num(current.zeroDays, 0) + ' 天'],
  ]
  return <section className="r3d-wrap" aria-label="农村污水处理站三维孪生">
    <TwinCanvas className="r3d-canvas" model={model} view={view} camera={CAMERAS[view]} onViewChange={setView} />
    <header className="r3d-head">
      <div className="r3d-title"><span className={'r3d-status ' + (current.status || 'offline')} />
        <div><strong>{current.name || '农村污水一体化处理站'}</strong><small>{current.code || current.id || '--'} · {current.town || '--'} · {current.process || '五室生物处理'}</small></div>
      </div>
      <div className="r3d-head-meta"><span>{current.capacity ?? '--'} m³/d</span><span className={'r3d-state ' + (current.status || 'offline')}>{statusName}</span>{onClose && <button type="button" className="r3d-close" onClick={onClose} aria-label="关闭三维孪生">×</button>}</div>
    </header>
    <nav className="r3d-views" aria-label="三维机位">{Object.entries(CAMERAS).map(([key, camera]) => <button type="button" key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{camera.label}</button>)}</nav>
    <aside className="r3d-controls">
      <label><span>厢体透明度</span><input aria-label="厢体透明度" type="range" min="0.08" max="0.9" step="0.02" value={shellOpacity} onChange={e => setShellOpacity(Number(e.target.value))} /></label>
      <label><span>剖切</span><input aria-label="剖切" type="range" min="0" max="1" step="0.01" value={cut} onChange={e => setCut(Number(e.target.value))} /></label>
    </aside>
    <aside className="r3d-data" aria-label="站点运行数据">
      <div className="r3d-data-title"><b>{current.code || '站点运行概览'}</b><span className={current.powerAnom ? 'warning' : ''}>{current.powerAnom ? '疑似停机 · ' + num(current.zeroDays, 0) + '日零电量' : '实时状态'}</span></div>
      <div className="r3d-data-grid">{data.map(([label, value]) => <div key={label}><small>{label}</small><strong className={label === '出水' && current.compliant === false ? 'warning' : ''}>{value}</strong></div>)}</div>
    </aside>
  </section>
}
