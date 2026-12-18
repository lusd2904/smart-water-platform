import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { TwinCanvas, ModelBreakdownTrigger } from '../../../components/twin3d'
import SceneIntroButton from '../../../components/twin3d/intro/SceneIntroButton.jsx'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { PumpStationWorld, VIEWS } from './PumpStationWorld.js'
import { energyEligible, metaText, metricNumber } from '../pump/dr4'
import './pump3d.css'

const list = value => Array.isArray(value) ? value : []
const EMPTY_LIST = Object.freeze([])
const EMPTY_STATION = Object.freeze({})
const numberOrNull = value => value == null || value === '' || typeof value === 'boolean' || !Number.isFinite(Number(value)) ? null : Number(value)
const firstNumber = (...values) => values.map(numberOrNull).find(value => value != null) ?? null
const latest = points => {
  const item = list(points).at(-1)
  return typeof item === 'number' ? numberOrNull(item) : numberOrNull(item?.value ?? item?.level ?? item?.val)
}
const fmt = (value, unit = '') => numberOrNull(value) == null ? '--' : Number(value).toFixed(1) + unit

export default function PumpStation3D({ station = EMPTY_STATION, scada = EMPTY_LIST, devices = EMPTY_LIST, levelPts = EMPTY_LIST, gasPts = EMPTY_LIST, onClose }) {
  const worldRef = useRef(null)
  const [ready, setReady] = useState(false)
  const [loadProgress, setLoadProgress] = useState(0)
  const [loadError, setLoadError] = useState(null)
  const [view, setView] = useState('all')
  const [cut, setCut] = useState(false)
  const [labels, setLabels] = useState(true)
  const [shellAlpha, setShellAlpha] = useState(1.0)
  const [clipY, setClipY] = useState(-5)
  const [rainOn, setRainOn] = useState(false)
  const [flushOn, setFlushOn] = useState(false)
  const [demoLevel, setDemoLevel] = useState(null)
  const [device, setDevice] = useState(null)
  const [explodeOpen, setExplodeOpen] = useState(false)
  const [levelNow, setLevelNow] = useState(numberOrNull(station.level))
  const { hydraulics, state: stormState, setParams } = useStormSim()
  const isStorage = station.kind === 'storage'
  const measuredLevel = useMemo(() => latest(levelPts), [levelPts])
  const actualLevel = Number.isFinite(measuredLevel) ? measuredLevel : numberOrNull(station.level)
  const displayedLevel = demoLevel ?? (numberOrNull(levelNow) ?? actualLevel)
  const forebayAlert = firstNumber(scada?.forebay?.alertM, station.alertLevelM, station.alertLevel, station.warnLevel)
  const forebayMargin = displayedLevel == null || forebayAlert == null ? null : forebayAlert - displayedLevel
  const pumpUnits = list(scada?.pumps).length ? list(scada.pumps) : list(devices).filter(item => /泵|pump/i.test([item.category, item.name].filter(Boolean).join(' ')))
  const totalPumpCount = firstNumber(station.pumpCount, station.pumpsTotal, pumpUnits.length || null)
  const runningPumpCount = pumpUnits.length
    ? pumpUnits.filter(item => item.status === 'running').length
    : firstNumber(station.runningPumps, station.pumpsOn)
  const faultPumpCount = pumpUnits.length ? pumpUnits.filter(item => item.status === 'fault').length : null
  const energy = scada?.energy
  const energyMeasured = energyEligible(energy)
  const headUnitKwh = energyMeasured ? metricNumber(energy, 'headUnitKwh') : null
  const unitKwhPerKm3 = energyMeasured ? metricNumber(energy, 'unitKwhPerKm3') : null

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


  const levelMax = Math.max(1, firstNumber(station.stopLevel, station.alertLevelM, station.alertLevel) ?? 6)
  const gas = latest(gasPts)
  const gasAlarm = Number.isFinite(gas) && gas > 10
  const isStormScenario = hydraulics.rainIntensity > .02
  const displayedPumps = isStormScenario
    ? (totalPumpCount == null ? null : Math.round(hydraulics.pump.activePumpRatio * totalPumpCount))
    : runningPumpCount
  const pumpCombo = runningPumpCount == null && totalPumpCount == null
    ? '--'
    : (runningPumpCount == null ? '--' : runningPumpCount) + '/' + (totalPumpCount == null ? '--' : totalPumpCount) + ' 台'
  const loaded = loadProgress >= 1
  const explodeTarget = useMemo(() => {
    if (!ready || !worldRef.current) return null
    const selectedKey = device?.object || device?.name || device?.id || (view !== 'all' ? view : null)
    return worldRef.current.getExplodeTarget?.(selectedKey) || null
  }, [ready, loaded, device, view, station.id, station.kind])
  const card = device ? (
    <aside className="ps3d-device-card" style={{ maxHeight: 'calc(100% - 190px)', overflowY: 'auto', boxSizing: 'border-box' }}>
      <button className="ps3d-close" aria-label="关闭设备参数" onClick={() => setDevice(null)}>×</button>
      <b>{device.name}</b>
      <span>运行状态 <strong>{device.object?.userData?.status || (device.object?.userData?.fault ? '故障' : '运行')}</strong></span>
      <span>电流 <strong>{fmt(device.object?.userData?.current, ' A')}</strong></span>
      <span>频率 <strong>{fmt(device.object?.userData?.frequency, ' Hz')}</strong></span>
      <span>前池液位 <strong>{fmt(displayedLevel, ' m')}{demoLevel != null ? '（本地演示）' : ''}</strong></span>
      <span>前池安全裕度 <strong>{forebayMargin == null ? '--' : fmt(forebayMargin, ' m')}</strong></span>
      <span>泵组运行组合 <strong>{pumpCombo}</strong></span>
      <span>故障泵组 <strong>{faultPumpCount == null ? '--' : faultPumpCount + ' 台'}</strong></span>
      <span>流量 <strong>{fmt(station.flowM3h, ' m³/h')}</strong></span>
      <span>扬程单耗 <strong>{headUnitKwh == null ? '--' : fmt(headUnitKwh, ' kWh/(m³·m)')}</strong></span>
      <span>吨水电耗 <strong>{unitKwhPerKm3 == null ? '--' : fmt(unitKwhPerKm3, ' kWh/千m³')}</strong></span>
      <small style={{ color: '#8fb3d9' }}>{energyMeasured ? metaText(energy) + ' · 有效实测' : energy?.source === 'missing' ? '能耗缺测' : '能耗待核实；演示与估算不参与实测对标'}{explodeOpen ? ' · 构件拆解已展开，可使用工具栏复原' : ' · 模型未拆解，展开查看构件关系'}</small>
      <ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(value => !value)} />
    </aside>
  ) : null

  return <section className="ps3d-stage">
    <TwinCanvas engineOpts={{ background: 0x0b1f38 }} className="ps3d-canvas" explodeScene="pump_station" explodeTarget={explodeTarget} explodeOpen={explodeOpen} onExplodeOpenChange={setExplodeOpen} hideToolbarExplode hideViewBar onEngineReady={handleEngineReady} loadProgress={loadProgress} loading={loadProgress < 1 && !loadError} error={loadError} aria-label={`${station.name || '排水泵站'}三维孪生`} />
    <header className="ps3d-header"><div><b>{station.name || '排水泵站三维孪生'}</b><small>{station.code || station.id || ''} · {station.kind === 'storage' ? '调蓄池' : station.kind === 'integrated' ? '一体化泵站' : '提升泵站'}</small></div>{onClose && <button onClick={onClose}>关闭</button>}</header>
    <nav className="ps3d-toolbar" aria-label="三维场景工具"><SceneIntroButton scene="pump" />{Object.entries(VIEWS).map(([key, text]) => <button key={key} className={view === key ? 'active' : ''} disabled={!ready} onClick={() => { worldRef.current?.goView(key); setView(key) }}>{text}</button>)}<i /><button className={cut ? 'active' : ''} onClick={() => setCut(value => !value)}>屋顶去顶</button><button className={labels ? 'active' : ''} onClick={() => setLabels(value => !value)}>标牌</button><ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(value => !value)} /></nav>
    <aside className="ps3d-tools">
      <label>湿井透视 <input type="range" min="12" max="100" value={Math.round(shellAlpha * 100)} onChange={event => setShellAlpha(Number(event.target.value) / 100)} /></label>
      <label>剖切高度 <input type="range" min="-5" max="8" step=".1" value={clipY} onChange={event => setClipY(Number(event.target.value))} /></label>
      <div className="ps3d-sim"><b>本地演示</b><label><input type="checkbox" checked={rainOn} onChange={event => setRainOn(event.target.checked)} />模拟暴雨涨水</label><label>液位 {fmt(demoLevel ?? (Number.isFinite(measuredLevel) ? measuredLevel : levelNow), ' m')}<input type="range" min="0" max={levelMax} step=".05" value={demoLevel ?? Math.min(levelMax, Math.max(0, Number.isFinite(measuredLevel) ? measuredLevel : levelNow))} onChange={event => setDemoLevel(Number(event.target.value))} /></label>{isStorage && <label><input type="checkbox" checked={flushOn} onChange={event => setFlushOn(event.target.checked)} />自动冲洗演示</label>}<button onClick={() => { setRainOn(false); setDemoLevel(null); setFlushOn(false) }}>恢复实时值</button></div>
    </aside>
    <div className="ps3d-status"><span>前池液位 <b>{fmt(displayedLevel, ' m')}{demoLevel != null ? '（演示）' : ''}</b></span><span>{isStormScenario ? '情景建议启泵' : '运行泵组'} <b>{displayedPumps == null ? '--' : displayedPumps} / {totalPumpCount ?? '--'}</b></span><span>前池安全裕度 <b>{forebayMargin == null ? '--' : fmt(forebayMargin, ' m')}</b></span><span>流量 <b>{fmt(station.flowM3h, ' m³/h')}</b></span><span>功率 <b>{fmt(station.powerKw, ' kW')}</b></span>{gasAlarm && <strong className="ps3d-alarm">有毒气体超标 {fmt(gas, ' ppm')}</strong>}</div>
    <div className="ps3d-storm-bar"><StormSimBar scope="pump" /></div>
    {card}
  </section>
}
