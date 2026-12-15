import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import { build } from './rural_station_model.js'
import './rural3d.css'

const VIEWS = {
  all: { label: '水站全景', position: new THREE.Vector3(14, 10, 16), target: new THREE.Vector3(0, 1.8, 0) },
  filter: { label: '净水滤罐透视', position: new THREE.Vector3(-5, 6, 9), target: new THREE.Vector3(-0.5, 2, 0) },
  pump: { label: '变频供水与紫外', position: new THREE.Vector3(8, 5, 8), target: new THREE.Vector3(2.2, 1.3, 0) },
  panel: { label: 'PLC监测', position: new THREE.Vector3(5, 4, 9), target: new THREE.Vector3(0, 1.4, 1.8) },
}
const DETAILS = {
  filter: ['一体化絮凝过滤 / 超滤罐', '多介质分层过滤 · 超滤膜丝组件 · 透明压力罐'],
  uv: ['紫外线消毒器', '透明石英套管 · 在线紫蓝紫外灯管'],
  pump: ['双变频供水加压泵组', '两用轮换 · 恒压变频 · 压力表与电动阀'],
  plc: ['PLC 加药测控箱', '压力 / 余氯 / 浊度实时监测'],
}
const nfmt = (value, digits = 2) => Number.isFinite(Number(value)) ? Number(value).toFixed(digits) : '--'
const numericReading = reading => reading && ['good', 'stale'].includes(reading.quality) && typeof reading.value === 'number' ? reading.value : null
const readingText = (reading, digits, unit) => {
  if (!reading || reading.quality === 'missing' || reading.value == null) return '缺测'
  const value = typeof reading.value === 'number' ? nfmt(reading.value, digits) + unit : String(reading.value)
  return value + (reading.quality === 'stale' ? '（过期）' : '')
}
const readingQuality = reading => reading?.quality || (reading?.value == null ? 'missing' : 'good')

export default function RuralSupply3D({ station = {}, series = [], onClose }) {
  const engineRef = useRef(null), loaderRef = useRef(null), modelRef = useRef(null), fxRef = useRef([]), stateRef = useRef(null)
  const [engine, setEngine] = useState(null), [error, setError] = useState(null)
  const [view, setView] = useState('all'), [shellAlpha, setShellAlpha] = useState(0.45), [hideRoof, setHideRoof] = useState(false), [picked, setPicked] = useState('filter'), [loadProgress, setLoadProgress] = useState(0)
  const state = useMemo(() => {
    const readings = station.readings || {}
    const chlorine = station.disinfection?.residualMgL || readings.cl
    return {
      powerAnom: station.powerAnom, status: station.status || 'running',
      pressMPa: numericReading(readings.pressMPa), pressQuality: readingQuality(readings.pressMPa),
      cl: numericReading(chlorine), clQuality: readingQuality(chlorine),
      turb: numericReading(readings.turb), turbQuality: readingQuality(readings.turb),
      flowM3h: numericReading(readings.flowM3h), isMulti: station.kind === '联村水站',
    }
  }, [station])
  stateRef.current = state
  useEffect(() => {
    if (loadProgress >= 1) return undefined
    const timer = setTimeout(() => {
      setError(current => current || '场景加载超时，请返回后重试')
      setLoadProgress(1)
    }, 15000)
    return () => clearTimeout(timer)
  }, [loadProgress])
  const engineOpts = useMemo(() => ({ background: 0x071827, shadowRadius: 25 }), [])
  const onEngineReady = useCallback(instance => setEngine(instance), [])
  useEffect(() => {
    if (!engine || engine.disposed) return undefined
    let active = true
    let model = null, flow, bubbles, radar, loader = null
    setError(null); setLoadProgress(0)
    engineRef.current = engine
    const finishLoading = () => { if (active) setLoadProgress(1) }
    try {
      model = modelRef.current = build({ id: station.id, station, state: stateRef.current, progressive: true })
      if (!model?.isObject3D || !Array.isArray(model.userData?.stages)) throw new Error('水站模型结构无效')
      model.visible = false
      engine.root.add(model)
      const tasks = model.userData.stages.filter(stage => typeof stage?.build === 'function').map(stage => ({ name: stage.name, build: async () => {
        if (!active || engine.disposed) return null
        await stage.build(); engine.markActive(); return null
      } }))
      tasks.push({ name: '工艺流光、气泡与预警雷达', build: async () => {
        if (!active || engine.disposed) return null
        fxRef.current = []
        flow = WaterEffects.createFlowPipe([[-5.6, 1.1, 0], [-4.9, 1.1, 0], [-3.2, 2.9, 0], [-1.8, 2.9, 0], [1.4, 1.6, 0], [3.1, 1.6, 0]], { radius: 0.065, color: 0x1585ba, arrowColor: 0x92e6ff, speed: 0.75 }); fxRef.current.push(flow)
        bubbles = WaterEffects.createBubbleField({ count: engine.lowGpu ? 18 : 42, area: [-4.5, -3.6, -0.6, 0.6], yMin: 0.6, yMax: 1.85, color: 0xb9f5ff, size: 0.09 }); fxRef.current.push(bubbles)
        radar = WaterEffects.createBeaconRing({ radius: 0.85, height: 5.6, color: 0xff9255 }); fxRef.current.push(radar); radar.group.position.set(5.15, 0.04, -2.65); radar.group.visible = false
        model.add(flow.mesh, bubbles.points, radar.group); return null
      } })
      loader = loaderRef.current = engine.mountProgressive(tasks, { root: model, batchMs: 1, onePerFrame: true, onProgress: info => {
        if (!active) return
        const value = typeof info === 'number' ? info : (info?.pct ?? 0)
        const progress = Number.isFinite(Number(value)) ? Number(value) : 0
        setLoadProgress(current => Math.max(current, Math.max(0, Math.min(1, progress > 1 ? progress / 100 : progress))))
      }, onError: cause => { if (active) { setError(cause?.message || '水站装配失败'); finishLoading() } }, onDone: () => { if (active) { model.visible = true; finishLoading(); try { engine.refreshShadow() } catch (_) {} } } })
      engine.setViews(VIEWS); engine.goView('all', true); model.userData.setShellAlpha(shellAlpha); model.userData.setRoofCut(hideRoof)
      engine.setTick((t, dt) => {
        const live = stateRef.current, fault = !!live.powerAnom || ['fault', 'offline', 'stopped', '停机'].includes(live.status)
        model.userData.setState?.(live); model.userData.animate?.(t, dt)
        if (!fault) flow?.update(dt); bubbles?.update(dt, !fault); if (bubbles) bubbles.points.visible = !fault; radar?.update(t, fault); if (radar) radar.group.visible = fault
      })
    } catch (cause) {
      setError(cause?.message || '水站场景初始化失败'); finishLoading()
      loader?.cancel?.()
      fxRef.current.forEach(effect => { try { effect?.dispose?.() } catch (_) {} }); fxRef.current = []
      try { model?.userData?.dispose?.() } catch (_) {}
      if (modelRef.current === model) modelRef.current = null
    }
    return () => {
      active = false; loader?.cancel?.(); loader?.dispose?.(); engine.setTick(null)
      fxRef.current.forEach(effect => { (effect.mesh || effect.points || effect.group)?.removeFromParent(); effect.dispose?.() }); fxRef.current = []
      model?.userData?.dispose?.(); model?.removeFromParent?.(); if (modelRef.current === model) modelRef.current = null
    }
  }, [engine, station.id, station.kind])
  useEffect(() => { modelRef.current?.userData.setState?.(state) }, [state])
  useEffect(() => { engineRef.current?.goView(view) }, [view])
  useEffect(() => { engineRef.current?.setShellOpacity(shellAlpha); modelRef.current?.userData.setShellAlpha(shellAlpha) }, [shellAlpha])
  useEffect(() => { engineRef.current?.setRoofCut(hideRoof); modelRef.current?.userData.setRoofCut(hideRoof) }, [hideRoof])
  const readings = station.readings || {}
  const chlorine = station.disinfection?.residualMgL || readings.cl
  const turbidity = readings.turb
  const values = [
    ['当前水压', readingText(readings.pressMPa, 3, ' MPa')],
    ['供水流量', readingText(readings.flowM3h, 1, ' m³/h')],
    ['余氯反馈', readingText(chlorine, 2, ' mg/L')],
    ['浊度', readingText(turbidity, 2, ' NTU')],
    ['消毒设备', readingText(station.disinfection?.equipmentStatus, 0, '')],
    ['投加量', readingText(station.disinfection?.doseMgL, 2, ' mg/L')],
  ]
  const rows = Array.isArray(series) ? series : series?.rows || [], selected = DETAILS[picked] || DETAILS.filter
  const qualityAlert = readingQuality(chlorine) !== 'good' || readingQuality(turbidity) !== 'good' || Number(chlorine?.value) < 0.05 || Number(turbidity?.value) > 1
  return <div className="rural3d-shell">
    <TwinCanvas className="rural3d-canvas" engineOpts={engineOpts} views={VIEWS} activeView={view} onView={setView} shellAlpha={shellAlpha}  roofCut={hideRoof}  loadProgress={loadProgress} error={error} loading={!error && loadProgress < 1} onEngineReady={onEngineReady}>
      <div className="rural3d-overlay">
        <div className="rural3d-float-label rural3d-label-main"><b>{station.name || '农村供水水站'}</b><span>{station.kind || '单村水站'} · {station.town || '--'}</span></div>
        <div className="rural3d-float-label rural3d-label-quality"><span>出水水质 · 演示数据</span><b className={qualityAlert ? 'warning' : ''}>Cl {readingText(chlorine, 2, '')} · NTU {readingText(turbidity, 2, '')}</b></div>
      </div>
    </TwinCanvas>
    <header className="rural3d-header"><div><small>农村供水一体化三维孪生 · 演示数据</small><h2>{station.name || '水站设备舱'}</h2></div><button className="rural3d-close" type="button" onClick={onClose} aria-label="关闭">×</button></header>
    <nav className="rural3d-toolbar" aria-label="场景视角"><SceneIntroButton scene="ruralSupply" />{Object.entries(VIEWS).map(([key, item]) => <button type="button" key={key} className={view === key ? 'active' : ''} onClick={() => setView(key)}>{item.label}</button>)}<label className="rural3d-toggle"><input type="checkbox" checked={hideRoof} onChange={e => setHideRoof(e.target.checked)} />去顶剥离</label><label className="rural3d-alpha">外壳透视 <input type="range" min="0.15" max="1" step="0.05" value={shellAlpha} onChange={e => setShellAlpha(Number(e.target.value))} /><b>{Math.round(shellAlpha * 100)}%</b></label></nav>
    <section className="rural3d-data" aria-label="水站实时数据">{values.map(([label, value]) => <div key={label}><span>{label}</span><b>{value}</b></div>)}<small>{station.sourceType || '水源方式 --'} · {station.villages ?? '--'} 村 · {station.households ?? '--'} 户 · 设计 {station.designM3d ?? '--'} m³/d</small></section>
    <aside className="rural3d-device-card"><div className="rural3d-card-head"><div><small>设备参数</small><b>{selected[0]}</b></div><select aria-label="选择设备" value={picked} onChange={e => setPicked(e.target.value)}><option value="filter">净水罐</option><option value="uv">紫外消毒</option><option value="pump">加压泵组</option><option value="plc">PLC测控箱</option></select></div><p>{selected[1]}</p><dl>{values.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>{rows.length > 0 && <div className="rural3d-series"><span>监测序列</span><b>{rows.length} 个采样点</b></div>}</aside>
  </div>
}
