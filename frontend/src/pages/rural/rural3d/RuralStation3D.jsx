import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects, ModelBreakdownTrigger } from '../../../components/twin3d'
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
const THEME_KEY = 'sw:twin3d-theme'
const readTheme = () => { try { return localStorage.getItem(THEME_KEY) === 'night' ? 'night' : 'day' } catch { return 'day' } }

export default function RuralStation3D({ station = {}, detail, onClose }) {
  const engineRef = useRef(null), loaderRef = useRef(null), modelRef = useRef(null), fxRef = useRef([]), stormRef = useRef(null), currentRef = useRef(null), themeRef = useRef('day'), themeApplyRef = useRef(null)
  const [engine, setEngine] = useState(null), [error, setError] = useState(null)
  const [view, setView] = useState('all'), [shellOpacity, setShellOpacity] = useState(1), [cut, setCut] = useState(false), [loadProgress, setLoadProgress] = useState(0), [explodeOpen, setExplodeOpen] = useState(false)
  const [theme, setTheme] = useState(readTheme)
  themeRef.current = theme
  const storm = useStormSim({ scope: 'rural' })
  stormRef.current = storm
  const current = useMemo(() => ({ ...station, ...(detail?.station || {}) }), [station, detail?.station])
  currentRef.current = current
  const engineOpts = useMemo(() => ({ background: 0x0b1f38, shadowRadius: 28 }), [])
  const onEngineReady = useCallback(instance => setEngine(instance), [])
  useEffect(() => {
    if (!engine || engine.disposed) return undefined
    let active = true
    setError(null); setLoadProgress(0)
    engineRef.current = engine
    const model = modelRef.current = build({ ...currentRef.current, progressive: true, lowGpu: engine.lowGpu, shellAlpha: 1 })
    model.visible = false
    engine.root.add(model)
    let rain, weather, flow, radar
    const baseline = { background: engine.scene.background?.clone(), lights: [], fog: engine.scene.fog, environmentIntensity: engine.scene.environmentIntensity }
    engine.scene.traverse(node => { if (node.isLight) baseline.lights.push([node, node.intensity]) })
    const applyTheme = mode => {
      const day = mode === 'day'
      if (engine.scene.background?.isColor) engine.scene.background.setHex(day ? 0x0b1f38 : 0x040b16)
      engine.scene.fog = day ? new THREE.Fog(0x0b1f38, 48, 120) : null
      baseline.lights.forEach(([light, intensity]) => { light.intensity = intensity * (day ? 1.2 : 0.48) })
      engine.scene.environmentIntensity = day ? 1 : 0.42
    }
    themeApplyRef.current = applyTheme
    applyTheme(themeRef.current)
    const steps = model.userData.stages.map((stage, index) => ({ ...stage, name: stage.name || '站区设施 ' + (index + 1), build: () => { if (!active || engine.disposed) return null; const group = stage.build(); engine.markActive(); return group } }))
    steps.push({ name: '流光、降雨与预警雷达', build: () => {
      if (!active || engine.disposed) return null
      const stage = new THREE.Group()
      rain = WaterEffects.createRainField({ count: engine.lowGpu ? 64 : 360, area: [36, 24], height: 22, color: 0xa6d8f2 }); rain.points.visible = false; stage.add(rain.points)
      weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [78, 58], height: 28, count: engine.lowGpu ? 72 : 420 })
      weather?.group?.removeFromParent(); if (weather?.group) stage.add(weather.group)
      flow = WaterEffects.createFlowPipe([[-18, 0.35, 8], [-12, 0.4, 7], [-8, 0.45, 3], [-5.5, 1.45, 0]], { radius: 0.1, speed: 0.7 })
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
      frameState.stormRainMmH = rainMmH
      model.userData.updateState?.(frameState)
      model.userData.animate?.(t, dt)
      rain?.update(dt, rainfall); if (rain) rain.points.visible = rainMmH > 0
      weather?.update?.(t, dt, rainfall)
      const day = themeRef.current === 'day'
      if (engine.scene.background?.isColor) engine.scene.background.setHex(day ? 0x0b1f38 : 0x040b16)
      baseline.lights.forEach(([light, intensity]) => { light.intensity = intensity * (day ? 1.2 : 0.48) * (1 - rainfall * 0.3) })
      flow?.update(dt * (live?.hydraulics?.pipe?.flowSpeedMult || 1))
      const warning = currentRef.current.powerAnom || currentRef.current.compliant === false || runoff > 0.78
      if (radar) { radar.group.visible = !!warning; radar.update(t, warning) }
    })
    return () => {
      active = false; loader.cancel(); loader.dispose?.(); engine.setTick(null)
      fxRef.current.forEach(effect => { (effect.mesh || effect.points || effect.group)?.removeFromParent(); effect.dispose?.() }); fxRef.current = []
      model.userData.dispose(); model.removeFromParent(); if (modelRef.current === model) modelRef.current = null
      if (themeApplyRef.current === applyTheme) themeApplyRef.current = null
      baseline.lights.forEach(([light, intensity]) => { light.intensity = intensity }); if (baseline.background) engine.scene.background = baseline.background
      engine.scene.fog = baseline.fog; engine.scene.environmentIntensity = baseline.environmentIntensity
    }
  }, [engine, station.id, station.code])
  useEffect(() => {
    const sync = () => setTheme(readTheme())
    const syncTheme = event => { const value = event?.detail?.theme ?? event?.detail?.mode ?? event?.detail; setTheme(/night|dark|夜/i.test(String(value)) || value === true ? 'night' : 'day') }
    window.addEventListener('storage', sync)
    window.addEventListener('sw:twin3d-theme-change', sync)
    window.addEventListener('sw:twin3d-theme', syncTheme)
    return () => { window.removeEventListener('storage', sync); window.removeEventListener('sw:twin3d-theme-change', sync); window.removeEventListener('sw:twin3d-theme', syncTheme) }
  }, [])
  useEffect(() => {
    themeApplyRef.current?.(theme)
  }, [theme])
  useEffect(() => { if (modelRef.current) modelRef.current.userData.updateState?.(current) }, [current])
  useEffect(() => { engineRef.current?.goView(view) }, [view])
  useEffect(() => { engineRef.current?.setShellOpacity(shellOpacity); modelRef.current?.userData.setShellOpacity(shellOpacity) }, [shellOpacity])
  useEffect(() => { engineRef.current?.setRoofCut(cut); modelRef.current?.userData.setRoofCut(cut) }, [cut])
  const statusName = current.status === 'running' ? '运行' : current.status === 'fault' ? '故障' : '离线'
  const dataMeta = current.dataMeta
  const qualityName = { good: '正常', stale: '已过期', missing: '缺测' }[dataMeta?.quality] || '缺测'
  const timestamp = dataMeta?.timestamp ? new Date(dataMeta.timestamp).toLocaleString('zh-CN', { hour12: false }) : '--'
  const rainRunoff = Math.max(0, Math.min(1, ((storm.hydraulics?.pipe?.fillRatio || 0.32) - 0.32) / 0.73))
  const rainTier = rainRunoff < 0.08 ? 1 : rainRunoff < 0.2 ? 2 : rainRunoff < 0.38 ? 3 : rainRunoff < 0.58 ? 4 : rainRunoff < 0.8 ? 5 : 6
  const equalizationLevel = Math.min(99, 46 + rainRunoff * 52)
  const loaded = loadProgress >= 1
  const explodeTarget = useMemo(() => {
    const model = modelRef.current
    if (!loaded || !model) return null
    if (view === 'chambers') return { object: model.getObjectByName('five-chamber-platform') || model, key: 'rural_wwtp', title: '五室生物处理厢体' }
    if (view === 'blower') return { object: model.getObjectByName('blower-pv-and-telemetry') || model, key: 'rural_wwtp', title: '风机、光伏与控制单元' }
    if (view === 'wetland') return { object: model.getObjectByName('constructed-wetland') || model, key: 'rural_wwtp', title: '潜流生态人工湿地' }
    return { object: model, key: 'rural_wwtp', title: current.name || '农村污水一体化处理站' }
  }, [loaded, view, current.name])
  const data = [['负荷率', num(current.loadRate) + '%'], ['日耗电', num(current.dailyKwh) + ' kWh'], ['出水', current.compliant === false ? '超标' : current.compliant === true ? '达标' : '--'], ['连续零电量', num(current.zeroDays, 0) + ' 天']]
  return <section className="r3d-wrap" aria-label="农村污水处理站三维孪生">
    <TwinCanvas className="r3d-canvas" engineOpts={engineOpts} views={CAMERAS} activeView={view} onView={setView} hideToolbarExplode hideViewBar roofCut={cut}  shellAlpha={shellOpacity} explodeScene="rural_wwtp" explodeTarget={explodeTarget} explodeOpen={explodeOpen} onExplodeOpenChange={setExplodeOpen} loadProgress={loadProgress} error={error} loading={loadProgress === 0} onEngineReady={onEngineReady}>
      <div className="r3d-overlay">
        <div className="r3d-demo-badge" role="status">演示数据 · {dataMeta?.source || 'ext_seed'} · {qualityName}<small>数据时间 {timestamp} · 暴雨面板为本地推演</small></div>
        <header className="r3d-head"><div className="r3d-title"><span className={'r3d-status ' + (current.status || 'offline')} /><div><strong>{current.name || '农村污水一体化处理站'}</strong><small>{current.code || current.id || '--'} · {current.town || '--'} · {current.process || '五室生物处理'}</small></div></div><div className="r3d-head-meta"><span>{current.capacity ?? '--'} m³/d</span><span className={'r3d-state ' + (current.status || 'offline')}>{statusName}</span>{onClose && <button type="button" className="r3d-close" onClick={onClose} aria-label="关闭三维孪生">×</button>}</div></header>
        <nav className="r3d-views" aria-label="三维机位"><SceneIntroButton scene="ruralStation" />{Object.entries(CAMERAS).map(([key, camera]) => <button type="button" key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{camera.label}</button>)}<ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(v => !v)} /></nav>
        <aside className="r3d-controls"><label><span>厢体透明度</span><input aria-label="厢体透明度" type="range" min="0.15" max="1" step="0.02" value={shellOpacity} onChange={e => setShellOpacity(Number(e.target.value))} /></label><label><span>去顶剥离</span><input aria-label="去顶剥离" type="checkbox" checked={cut} onChange={e => setCut(e.target.checked)} /></label></aside>
        <aside className="r3d-data" aria-label="站点运行数据"><div className="r3d-data-title"><b>{current.code || '站点运行概览'}</b><span className={current.powerAnom ? 'warning' : ''}>{current.powerAnom ? '疑似停机 · ' + num(current.zeroDays, 0) + '日零电量' : '实时状态'}</span></div><div className="r3d-data-grid">{data.map(([label, value]) => <div key={label}><small>{label}</small><strong className={label === '出水' && current.compliant === false ? 'warning' : ''}>{value}</strong></div>)}</div><div className="r3d-storm-warning">雨情 {rainTier}/6 · 村落汇流 ×{(storm.hydraulics?.pipe?.flowSpeedMult || 1).toFixed(2)} · 调节池液位 {equalizationLevel.toFixed(0)}%</div>{rainTier >= 5 && <div className="r3d-storm-warning">调节池逼近溢流线 · 湿地高水位波动及尾水浑浊风险（推演）</div>}</aside>
        <div className="r3d-storm-bar"><StormSimBar scope="rural" compact /></div>
      </div>
    </TwinCanvas>
  </section>
}
