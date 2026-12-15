import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { TwinCanvas } from '../../../components/twin3d'
import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { PumpStationWorld, VIEWS } from './PumpStationWorld.js'
import './pump3d.css'

const list = value => Array.isArray(value) ? value : []
const EMPTY_LIST = Object.freeze([])
const EMPTY_STATION = Object.freeze({})
const latest = points => {
  const item = list(points).at(-1)
  return typeof item === 'number' ? item : Number(item?.value ?? item?.level ?? item?.val)
}
const fmt = (value, unit = '') => Number.isFinite(Number(value)) ? `${Number(value).toFixed(1)}${unit}` : '--'

export default function PumpStation3D({ station = EMPTY_STATION, scada = EMPTY_LIST, devices = EMPTY_LIST, levelPts = EMPTY_LIST, gasPts = EMPTY_LIST, onClose }) {
  const worldRef = useRef(null)
  const [ready, setReady] = useState(false)
  const [loadProgress, setLoadProgress] = useState(0)
  const [loadError, setLoadError] = useState(null)
  const [view, setView] = useState('all')
  const [cut, setCut] = useState(false)
  const [night, setNight] = useState(false)
  const [labels, setLabels] = useState(true)
  const [shellAlpha, setShellAlpha] = useState(0.58)
  const [clipY, setClipY] = useState(-5)
  const [rainOn, setRainOn] = useState(false)
  const [flushOn, setFlushOn] = useState(false)
  const [demoLevel, setDemoLevel] = useState(null)
  const [device, setDevice] = useState(null)
  const [levelNow, setLevelNow] = useState(Number(station.level) || 0)
  const { hydraulics, state: stormState, setParams } = useStormSim()
  const isStorage = station.kind === 'storage'
  const measuredLevel = useMemo(() => latest(levelPts), [levelPts])

  const handleEngineReady = useCallback(engine => {
    const host = engine?.renderer?.domElement?.parentElement
    if (!host || worldRef.current?.engine === engine) return
    // StrictMode can replace the child engine before this parent's cleanup runs.
    worldRef.current?.dispose()
    const world = new PumpStationWorld(host, { engine,
      station, scada: list(scada), devices: list(devices), levelPts: list(levelPts), gasPts: list(gasPts),
      onProgress: setLoadProgress,
      onError: setLoadError,
      onEvent: (type, value) => {
        if (type === 'device') setDevice(value)
        if (type === 'level') setLevelNow(value.level)
      },
    })
    worldRef.current = world
    setReady(true)
  }, [station.id, station.kind])
  useEffect(() => () => { worldRef.current?.dispose(); worldRef.current = null }, [station.id, station.kind])

  useEffect(() => {
    const world = worldRef.current
    if (!world) return
    world.station = station
    world.scada = list(scada)
    world.devices = list(devices)
    world.levelPts = list(levelPts)
    world.gasPts = list(gasPts)
    world.measuredLevel = Number.isFinite(measuredLevel) ? measuredLevel : station.level
    world.bindDeviceState()
    world.updateLevel(demoLevel ?? world.measuredLevel)
  }, [station, scada, devices, levelPts, gasPts, demoLevel, measuredLevel, ready])

  useEffect(() => { worldRef.current?.setSimulation({ rainOn, flushOn, level: demoLevel }) }, [rainOn, flushOn, demoLevel, ready])
  useEffect(() => { worldRef.current?.setHydraulics(hydraulics) }, [hydraulics, ready])
  useEffect(() => { worldRef.current?.setRoofCut(cut) }, [cut, ready])
  useEffect(() => { worldRef.current?.setShellOpacity(shellAlpha) }, [shellAlpha, ready])
  useEffect(() => { worldRef.current?.setClipY(clipY) }, [clipY, ready])
  useEffect(() => { worldRef.current?.setLabelsVisible(labels) }, [labels, ready])
  useEffect(() => {
    const syncTheme = event => { const value = event?.detail?.theme ?? event?.detail?.mode ?? event?.detail; if (value === 'night' || value === 'dark' || value === true) setNight(true); else if (value === 'day' || value === 'light' || value === false) setNight(false) }
    window.addEventListener('sw:twin3d-theme', syncTheme)
    return () => window.removeEventListener('sw:twin3d-theme', syncTheme)
  }, [])

  const levelMax = Math.max(1, Number(station.stopLevel) || 6)
  const gas = latest(gasPts)
  const gasAlarm = Number.isFinite(gas) && gas > 10
  const displayedPumps = hydraulics.rainIntensity > .02 ? Math.round(hydraulics.pump.activePumpRatio * 4) : station.pumpsOn
  const card = device ? (
    <aside className="ps3d-device-card">
      <button className="ps3d-close" aria-label="关闭设备参数" onClick={() => setDevice(null)}>×</button>
      <b>{device.name}</b>
      <span>运行状态 <strong>{device.object?.userData?.status || (device.object?.userData?.fault ? '故障' : '运行')}</strong></span>
      <span>电流 <strong>{fmt(device.object?.userData?.current, ' A')}</strong></span>
      <span>频率 <strong>{fmt(device.object?.userData?.frequency, ' Hz')}</strong></span>
      <span>警戒水位 <strong>{fmt(station.alertLevel, ' m')}</strong></span>
      <span>流量 <strong>{fmt(station.flowM3h, ' m³/h')}</strong></span>
    </aside>
  ) : null

  return <section className="ps3d-stage">
    <TwinCanvas className="ps3d-canvas" onEngineReady={handleEngineReady} loadProgress={loadProgress} loading={loadProgress < 1 && !loadError} error={loadError} aria-label={`${station.name || '排水泵站'}三维孪生`} />
    <header className="ps3d-header"><div><b>{station.name || '排水泵站三维孪生'}</b><small>{station.code || station.id || ''} · {station.kind === 'storage' ? '调蓄池' : station.kind === 'integrated' ? '一体化泵站' : '提升泵站'}</small></div>{onClose && <button onClick={onClose}>关闭</button>}</header>
    <nav className="ps3d-toolbar" aria-label="三维场景工具"><SceneIntroButton scene="pump" />{Object.entries(VIEWS).map(([key, text]) => <button key={key} className={view === key ? 'active' : ''} disabled={!ready} onClick={() => { worldRef.current?.goView(key); setView(key) }}>{text}</button>)}<i /><button className={night ? 'active' : ''} aria-pressed={night} onClick={() => { const next = !night; setNight(next); worldRef.current?.setTheme(next ? 'night' : 'day'); window.dispatchEvent(new CustomEvent('sw:twin3d-theme', { detail: { theme: next ? 'night' : 'day' } })) }}>{night ? '🌙 夜景' : '☀ 日景'}</button><button className={cut ? 'active' : ''} onClick={() => setCut(value => !value)}>屋顶去顶</button><button className={labels ? 'active' : ''} onClick={() => setLabels(value => !value)}>标牌</button></nav>
    <aside className="ps3d-tools">
      <label>湿井透视 <input type="range" min="12" max="100" value={Math.round(shellAlpha * 100)} onChange={event => setShellAlpha(Number(event.target.value) / 100)} /></label>
      <label>剖切高度 <input type="range" min="-5" max="8" step=".1" value={clipY} onChange={event => setClipY(Number(event.target.value))} /></label>
      <div className="ps3d-sim"><b>本地演示</b><label><input type="checkbox" checked={rainOn} onChange={event => setRainOn(event.target.checked)} />模拟暴雨涨水</label><label>液位 {fmt(demoLevel ?? (Number.isFinite(measuredLevel) ? measuredLevel : levelNow), ' m')}<input type="range" min="0" max={levelMax} step=".05" value={demoLevel ?? Math.min(levelMax, Math.max(0, Number.isFinite(measuredLevel) ? measuredLevel : levelNow))} onChange={event => setDemoLevel(Number(event.target.value))} /></label>{isStorage && <label><input type="checkbox" checked={flushOn} onChange={event => setFlushOn(event.target.checked)} />自动冲洗演示</label>}<button onClick={() => { setRainOn(false); setDemoLevel(null); setFlushOn(false) }}>恢复实时值</button></div>
    </aside>
    <div className="ps3d-status"><span>前池液位 <b>{fmt(levelNow, ' m')}</b></span><span>运行泵组 <b>{displayedPumps ?? '--'} / {station.pumpsTotal ?? '--'}</b></span><span>流量 <b>{fmt(station.flowM3h, ' m³/h')}</b></span><span>功率 <b>{fmt(station.powerKw, ' kW')}</b></span>{gasAlarm && <strong className="ps3d-alarm">有毒气体超标 {fmt(gas, ' ppm')}</strong>}</div>
    <div className="ps3d-storm-bar"><div className="ps3d-rain-steps" role="group" aria-label="六档降雨情景">{[['晴天',0],['小雨',8],['中雨',18],['大雨',35],['暴雨',60],['特大暴雨',100]].map(([label, rainMmH]) => <button key={label} type="button" className={Math.abs(stormState.rainMmH-rainMmH)<1 ? 'active' : ''} aria-pressed={Math.abs(stormState.rainMmH-rainMmH)<1} onClick={() => setParams({ rainMmH, durationH: rainMmH ? Math.max(.5, stormState.durationH) : 0 })}>{label}</button>)}</div><StormSimBar scope="pump" /></div>
    {card}
  </section>
}
