import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { build } from './rural_wwtp_model.js'
import './rural3d.css'

const CAMERAS = {
  all: { label: '站区全景', position: new THREE.Vector3(19, 15, 22), target: new THREE.Vector3(0, 1.5, 0) },
  chambers: { label: '厢体五室透视', position: new THREE.Vector3(5, 7, 15), target: new THREE.Vector3(0, 1.6, 0) },
  blower: { label: '风机与光伏控制', position: new THREE.Vector3(10, 8, -11), target: new THREE.Vector3(1.4, 1.3, -2.5) },
  wetland: { label: '生态出水', position: new THREE.Vector3(12, 6, 10), target: new THREE.Vector3(4.8, 1.5, 0) },
}
const num = (v, digits = 1) => v != null && v !== '' && Number.isFinite(Number(v)) ? Number(v).toFixed(digits) : '--'

export default function RuralStation3D({ station = {}, detail, onClose }) {
  const engineRef = useRef(null), loaderRef = useRef(null), modelRef = useRef(null), fxRef = useRef([]), stormRef = useRef(null), currentRef = useRef(null)
  const [engine, setEngine] = useState(null), [error, setError] = useState(null)
  const [view, setView] = useState('all'), [shellOpacity, setShellOpacity] = useState(0.4), [cut, setCut] = useState(false), [loadProgress, setLoadProgress] = useState(0)
  const storm = useStormSim({ scope: 'network' })
  stormRef.current = storm
  const current = useMemo(() => ({ ...station, ...(detail?.station || {}) }), [station, detail?.station])
  currentRef.current = current
  const engineOpts = useMemo(() => ({ background: 0x06111e, shadowRadius: 28 }), [])
  const onEngineReady = useCallback(instance => setEngine(instance), [])
  useEffect(() => {
    if (!engine || engine.disposed) return undefined
    let active = true
    setError(null); setLoadProgress(0)
    engineRef.current = engine
    const model = modelRef.current = build({ ...currentRef.current, progressive: true, lowGpu: engine.lowGpu })
    model.visible = false
    engine.root.add(model)
    let rain, weather, flow, radar
    const baseline = { background: engine.scene.background?.clone(), lights: [] }
    engine.scene.traverse(node => { if (node.isLight) baseline.lights.push([node, node.intensity]) })
    const steps = model.userData.stages.map((stage, index) => ({ ...stage, name: stage.name || '站区设施 ' + (index + 1), build: () => { if (!active || engine.disposed) return null; const group = stage.build(); engine.markActive(); return group } }))
    steps.push({ name: '流光、降雨与预警雷达', build: () => {
      if (!active || engine.disposed) return null
      const stage = new THREE.Group()
      rain = WaterEffects.createRainField({ count: engine.lowGpu ? 64 : 360, area: [36, 24], height: 22, color: 0xa6d8f2 }); rain.points.visible = false; stage.add(rain.points)
      weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [36, 24], height: 22, count: engine.lowGpu ? 100 : 360 })
      weather?.group?.removeFromParent(); if (weather?.group) stage.add(weather.group)
      flow = WaterEffects.createFlowPipe([[-7.8, 1.5, 0], [-7, 1.5, 0], [-5.5, 1.5, 0]], { radius: 0.08, speed: 0.7 })
      radar = WaterEffects.createBeaconRing({ radius: 1, height: 5, color: 0xff9255 }); radar.group.position.set(6.7, 0.1, 3.5); radar.group.visible = false; stage.add(flow.mesh, radar.group)
      fxRef.current = [rain, flow, radar, weather].filter(Boolean); return stage
    } })
    const loader = loaderRef.current = engine.mountProgressive(steps, { root: model, batchMs: 1, onePerFrame: true, onProgress: info => { if (active) setLoadProgress(typeof info === 'number' ? info : (info?.pct ?? 0)) }, onError: cause => { if (active) setError(cause.message || '站点装配失败') }, onDone: () => { if (active) { model.visible = true; setLoadProgress(1); engine.refreshShadow() } } })
    engine.setViews(CAMERAS); engine.goView('all', true); model.userData.setShellOpacity(shellOpacity); model.userData.setRoofCut(cut)
    const frameState = { ...currentRef.current, stormRunoff: 0 }
    engine.setTick((t, dt) => {
      const live = stormRef.current, rainMmH = Number(live?.state?.rainMmH) || 0, rainfall = rainMmH / 100
      const hydraulics = live?.hydraulics, runoff = Math.max(0, Math.min(1, hydraulics?.pipe?.fillRatio ? (hydraulics.pipe.fillRatio - 0.32) / 0.73 : 0))
      Object.assign(frameState, currentRef.current)
      frameState.stormRunoff = runoff
      model.userData.updateState?.(frameState)
      model.userData.animate?.(t, dt)
      rain?.update(dt, rainfall); if (rain) rain.points.visible = rainMmH > 0
      weather?.update?.(t, dt, rainfall)
      flow?.update(dt * (live?.hydraulics?.pipe?.flowSpeedMult || 1))
      const warning = currentRef.current.powerAnom || currentRef.current.compliant === false || runoff > 0.6
      if (radar) { radar.group.visible = !!warning; radar.update(t, warning) }
      if (!weather) {
        if (baseline.background) engine.scene.background.copy(baseline.background).multiplyScalar(1 - rainfall * 0.55)
        baseline.lights.forEach(([light, intensity]) => { light.intensity = intensity * (1 - rainfall * 0.55) })
      }
    })
    return () => {
      active = false; loader.cancel(); loader.dispose?.(); engine.setTick(null)
      fxRef.current.forEach(effect => { (effect.mesh || effect.points || effect.group)?.removeFromParent(); effect.dispose?.() }); fxRef.current = []
      model.userData.dispose(); model.removeFromParent(); if (modelRef.current === model) modelRef.current = null
      baseline.lights.forEach(([light, intensity]) => { light.intensity = intensity }); if (baseline.background) engine.scene.background = baseline.background
    }
  }, [engine, station.id, station.code])
  useEffect(() => { if (modelRef.current) modelRef.current.userData.updateState?.(current) }, [current])
  useEffect(() => { engineRef.current?.goView(view) }, [view])
  useEffect(() => { engineRef.current?.setShellOpacity(shellOpacity); modelRef.current?.userData.setShellOpacity(shellOpacity) }, [shellOpacity])
  useEffect(() => { engineRef.current?.setRoofCut(cut); modelRef.current?.userData.setRoofCut(cut) }, [cut])
  const statusName = current.status === 'running' ? '运行' : current.status === 'fault' ? '故障' : '离线'
  const dataMeta = current.dataMeta
  const qualityName = { good: '正常', stale: '已过期', missing: '缺测' }[dataMeta?.quality] || '缺测'
  const timestamp = dataMeta?.timestamp ? new Date(dataMeta.timestamp).toLocaleString('zh-CN', { hour12: false }) : '--'
  const data = [['负荷率', num(current.loadRate) + '%'], ['日耗电', num(current.dailyKwh) + ' kWh'], ['出水', current.compliant === false ? '超标' : current.compliant === true ? '达标' : '--'], ['连续零电量', num(current.zeroDays, 0) + ' 天']]
  return <section className="r3d-wrap" aria-label="农村污水处理站三维孪生">
    <TwinCanvas className="r3d-canvas" engineOpts={engineOpts} views={CAMERAS} activeView={view} onView={setView} roofCut={cut}  shellAlpha={shellOpacity}  loadProgress={loadProgress} error={error} loading={loadProgress === 0} onEngineReady={onEngineReady}>
      <div className="r3d-overlay">
        <div className="r3d-demo-badge" role="status">演示数据 · {dataMeta?.source || 'ext_seed'} · {qualityName}<small>数据时间 {timestamp} · 暴雨面板为本地推演</small></div>
        <header className="r3d-head"><div className="r3d-title"><span className={'r3d-status ' + (current.status || 'offline')} /><div><strong>{current.name || '农村污水一体化处理站'}</strong><small>{current.code || current.id || '--'} · {current.town || '--'} · {current.process || '五室生物处理'}</small></div></div><div className="r3d-head-meta"><span>{current.capacity ?? '--'} m³/d</span><span className={'r3d-state ' + (current.status || 'offline')}>{statusName}</span>{onClose && <button type="button" className="r3d-close" onClick={onClose} aria-label="关闭三维孪生">×</button>}</div></header>
        <nav className="r3d-views" aria-label="三维机位"><SceneIntroButton scene="ruralStation" />{Object.entries(CAMERAS).map(([key, camera]) => <button type="button" key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{camera.label}</button>)}</nav>
        <aside className="r3d-controls"><label><span>厢体透明度</span><input aria-label="厢体透明度" type="range" min="0.15" max="1" step="0.02" value={shellOpacity} onChange={e => setShellOpacity(Number(e.target.value))} /></label><label><span>去顶剥离</span><input aria-label="去顶剥离" type="checkbox" checked={cut} onChange={e => setCut(e.target.checked)} /></label></aside>
        <aside className="r3d-data" aria-label="站点运行数据"><div className="r3d-data-title"><b>{current.code || '站点运行概览'}</b><span className={current.powerAnom ? 'warning' : ''}>{current.powerAnom ? '疑似停机 · ' + num(current.zeroDays, 0) + '日零电量' : '实时状态'}</span></div><div className="r3d-data-grid">{data.map(([label, value]) => <div key={label}><small>{label}</small><strong className={label === '出水' && current.compliant === false ? 'warning' : ''}>{value}</strong></div>)}</div><div className="r3d-storm-warning">管网来水 ×{(storm.hydraulics?.pipe?.flowSpeedMult || 1).toFixed(2)} · 调节池液位 {(54 + Math.min(1, Math.max(0, ((storm.hydraulics?.pipe?.fillRatio || 0.32) - 0.32) / 0.73)) * 32).toFixed(0)}%</div>{(storm.hydraulics?.pipe?.fillRatio || 0) > 0.76 && <div className="r3d-storm-warning">暴雨合流冲击 · 出水浑浊风险预警（推演）</div>}</aside>
        <div className="r3d-storm-bar"><StormSimBar scope="network" compact /></div>
      </div>
    </TwinCanvas>
  </section>
}
