import React, { useEffect, useMemo, useState } from 'react'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { build } from './rural_station_model.js'
import './rural3d.css'

const VIEWS = { all: '水站全景', filter: '净水滤罐透视', pump: '变频供水与紫外', panel: 'PLC监测' }
const DETAILS = {
  filter: ['一体化絮凝过滤 / 超滤罐', '折板絮凝 · 过滤滤料 · 超滤膜丝'],
  uv: ['紫外线消毒器', '不锈钢套管 · 在线紫外灯管'],
  pump: ['双变频供水加压泵组', '两用轮换 · 恒压变频 · 故障联锁'],
  plc: ['PLC 加药测控箱', '压力 / 余氯 / 浊度实时监测'],
}
const nfmt = (value, digits = 2) => Number.isFinite(Number(value)) ? Number(value).toFixed(digits) : '--'

export default function RuralSupply3D({ station = {}, series = [], onClose }) {
  const [view, setView] = useState('all')
  const [shellAlpha, setShellAlpha] = useState(0.45)
  const [hideRoof, setHideRoof] = useState(false)
  const [picked, setPicked] = useState('filter')
  const state = useMemo(() => ({
    status: station.status || 'running', pressMPa: station.pressMPa, cl: station.cl,
    turb: station.turb, flowM3h: station.flowM3h, isMulti: station.kind === '联村水站',
  }), [station])
  const model = useMemo(() => build({ id: station.id, station, state, shellAlpha }), [station.id, station.kind])
  useEffect(() => { model.userData.setState?.(state); model.userData.setShellAlpha?.(shellAlpha) }, [model, state, shellAlpha])
  const values = [
    ['当前水压', nfmt(station.pressMPa, 3) + ' MPa'],
    ['供水流量', nfmt(station.flowM3h, 1) + ' m³/h'],
    ['余氯', nfmt(station.cl, 2) + ' mg/L'],
    ['浊度', nfmt(station.turb, 2) + ' NTU'],
  ]
  const rows = Array.isArray(series) ? series : series?.rows || []
  const selected = DETAILS[picked] || DETAILS.filter

  return <div className="rural3d-shell">
    <TwinCanvas
      model={model}
      views={VIEWS}
      view={view}
      onViewChange={setView}
      shellAlpha={shellAlpha}
      hideRoof={hideRoof}
      state={state}
      onSelect={item => setPicked(item?.key || item?.id || 'filter')}
      className="rural3d-canvas"
    >
      <WaterEffects flow={state.status !== 'fault' && state.status !== 'offline'} />
      <div className="rural3d-float-label rural3d-label-main">
        <b>{station.name || '农村供水水站'}</b><span>{station.kind || '单村水站'} · {station.town || '--'}</span>
      </div>
      <div className="rural3d-float-label rural3d-label-quality">
        <span>出水水质</span><b className={Number(station.cl) < 0.05 || Number(station.turb) > 1 ? 'warning' : ''}>Cl {nfmt(station.cl)} · NTU {nfmt(station.turb)}</b>
      </div>
    </TwinCanvas>

    <header className="rural3d-header">
      <div><small>农村供水一体化三维孪生</small><h2>{station.name || '水站设备舱'}</h2></div>
      <button className="rural3d-close" type="button" onClick={onClose} aria-label="关闭">×</button>
    </header>

    <nav className="rural3d-toolbar" aria-label="场景视角">
      {Object.entries(VIEWS).map(([key, label]) => <button type="button" key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{label}</button>)}
      <label className="rural3d-toggle"><input type="checkbox" checked={hideRoof} onChange={e => setHideRoof(e.target.checked)} />屋顶遮棚</label>
      <label className="rural3d-alpha">外壳透视 <input type="range" min="0.15" max="1" step="0.05" value={shellAlpha} onChange={e => setShellAlpha(Number(e.target.value))} /><b>{Math.round(shellAlpha * 100)}%</b></label>
    </nav>

    <section className="rural3d-data" aria-label="水站实时数据">
      {values.map(([label, value]) => <div key={label}><span>{label}</span><b>{value}</b></div>)}
      <small>{station.sourceType || '水源方式 --'} · {station.villages ?? '--'} 村 · {station.households ?? '--'} 户 · 设计 {station.designM3d ?? '--'} m³/d</small>
    </section>

    <aside className="rural3d-device-card">
      <div className="rural3d-card-head"><div><small>设备参数</small><b>{selected[0]}</b></div><select aria-label="选择设备" value={picked} onChange={e => setPicked(e.target.value)}><option value="filter">净水罐</option><option value="uv">紫外消毒</option><option value="pump">加压泵组</option><option value="plc">PLC测控箱</option></select></div>
      <p>{selected[1]}</p>
      <dl>{values.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
      {rows.length > 0 && <div className="rural3d-series"><span>监测序列</span><b>{rows.length} 个采样点</b></div>}
    </aside>
  </div>
}
