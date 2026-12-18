import React, { Profiler, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { TwinCanvas, ModelBreakdownTrigger } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { ReservoirDamWorld, RESERVOIR_VIEWS } from './ReservoirDamWorld.js'
import './dam3d.css'

const fmt = (value, digits = 2) => Number.isFinite(+value) ? (+value).toFixed(digits) : '--'
const num = (value, fallback = 0) => value != null && value !== '' && Number.isFinite(+value) ? +value : fallback
const clamp = (value, min, max) => Math.min(max, Math.max(min, num(value, min)))
const stateText = value => ({ 正常: '正常', 预警: '预警', 超汛限: '超汛限', 超设计: '超设计', 故障: '故障' }[value] || value || '状态未知')
const THEME_KEY = 'sw-platform:twin3d-theme:v1'

function recordReservoirStartup(type, time = performance.now(), details = {}, instance = null) {
  if (typeof window === 'undefined' || new URLSearchParams(window.location.search).get('debug3d') !== '1') return
  const engine = instance?._debugTimings
  if (engine) engine.events.push({ type, at: Math.round(time - engine.startedAt), ...details })
  else {
    window.__tw3dPendingStartupEvents ||= []
    window.__tw3dPendingStartupEvents.push({ type, time, ...details })
  }
}

function applyLowGpuRenderBudget(engine, maxPixels = 1_000_000) {
  if (!engine.lowGpu) return
  // Keep DPR at the engine's lowGpu value (1). Changing it here used to call
  // WebGLRenderer.setSize twice, then quality setup changed it back to 1.
  // Budget the drawing buffer dimensions instead and coalesce observer calls.
  let cancelResize = null
  engine.resize = () => {
    cancelResize?.()
    engine.pause('reservoir-buffer-resize')
    engine._recordTiming?.('fix13i-reservoir-resize-queued')
    const resize = () => {
      cancelResize = null
      if (engine.disposed) return
      const started = performance.now()
      engine._recordTiming?.('fix13i-reservoir-resize-start')
      try {
        const width = Math.max(1, engine.host.clientWidth), height = Math.max(1, engine.host.clientHeight)
        if (engine.host.clientWidth && engine.host.clientHeight) engine.resume('zero-size')
        else engine.pause('zero-size')
        const ratio = Math.min(1, Math.sqrt(maxPixels / (width * height)))
        const bufferWidth = Math.max(1, Math.floor(width * ratio)), bufferHeight = Math.max(1, Math.floor(height * ratio))
        engine.camera.aspect = width / height
        engine.camera.updateProjectionMatrix()
        const canvas = engine.renderer.domElement
        const reallocate = canvas.width !== bufferWidth || canvas.height !== bufferHeight
        engine._recordTiming?.('fix13i-reservoir-resize-buffer', { previousWidth: canvas.width, previousHeight: canvas.height, bufferWidth, bufferHeight, pixelRatio: engine.renderer.getPixelRatio?.(), reallocate })
        if (reallocate) engine.renderer.setSize(bufferWidth, bufferHeight, false)
        engine.labels.el.style.width = canvas.clientWidth + 'px'
        engine.labels.el.style.height = canvas.clientHeight + 'px'
        engine.markActive(100)
      } finally {
        engine._recordTiming?.('fix13i-reservoir-resize-end', { duration: Math.round(performance.now() - started) })
        engine.resume('reservoir-buffer-resize')
      }
    }
    if (typeof window.requestIdleCallback === 'function') {
      const id = window.requestIdleCallback(resize, { timeout: 250 })
      cancelResize = () => window.cancelIdleCallback(id)
    } else {
      const id = window.setTimeout(resize, 0)
      cancelResize = () => window.clearTimeout(id)
    }
  }
  const markActive = engine.markActive.bind(engine)
  engine.markActive = (ms = 1000) => markActive(Math.min(100, Number.isFinite(Number(ms)) ? Math.max(0, Number(ms)) : 1000))
  engine.activeUntil = Math.min(engine.activeUntil, performance.now() + 100)
  engine.resize()
  return () => { cancelResize?.(); cancelResize = null; engine.resume('reservoir-buffer-resize') }
}

export default function ReservoirDam3D({ reservoir = {}, feature = {}, gate = {}, series, safety = [], onClose }) {
  const componentRenderStarted = performance.now()
  const engineRef = useRef(null)
  const themeRef = useRef('day')
  recordReservoirStartup('fix13i-reservoir-component-render-start', componentRenderStarted, {}, engineRef.current)
  const worldRef = useRef(null)
  const cameraSnapshotRef = useRef(null)
  const tourHostRef = useRef(null)
  const tourStateRef = useRef(null)
  const worldReservoirIdRef = useRef(null)
  const worldGenerationRef = useRef(0)
  const worldPropsRef = useRef(null)
  const reservoirIdRef = useRef(reservoir.id)
  const cancelBudgetRef = useRef(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [view, setView] = useState('all')
  const [roofCut, setRoofCut] = useState(false)
  const [shellAlpha, setShellAlpha] = useState(1)
  const [clipValue, setClipValue] = useState(null)
  const [patrol, setPatrol] = useState(false)
  const [labelsOn, setLabelsOn] = useState(true)
  const [previewLevel, setPreviewLevel] = useState(null)
  const [previewOpening, setPreviewOpening] = useState(null)
  const [loadProgress, setLoadProgress] = useState(0)
  const [explodeOpen, setExplodeOpen] = useState(false)
  const [selectedPart, setSelectedPart] = useState(null)
  const [worldReadySeq, setWorldReadySeq] = useState(0)
  const selectPartRef = useRef(null)
  selectPartRef.current = data => setSelectedPart(data || null)
  const [theme, setTheme] = useState(() => { try { return sessionStorage.getItem(THEME_KEY) || 'day' } catch { return 'day' } })
  themeRef.current = theme
  tourStateRef.current = { view, roofCut, shellAlpha, clipValue, patrol, labelsOn, previewLevel, previewOpening }
  const stormStarted = performance.now()
  const storm = useStormSim()
  recordReservoirStartup('fix13i-reservoir-storm-hook', performance.now(), { durationMs: Math.round(performance.now() - stormStarted) }, engineRef.current)

  const levels = feature?.levels || {}
  const dead = num(levels.dead, num(reservoir.level) - 5)
  const previewMax = Math.max(dead + 0.1, num(levels.check, num(levels.design, num(levels.floodHigh, num(reservoir.design, dead + 10)))))
  const floodLimit = num(levels.floodLimit, num(reservoir.floodLimit, 0))
  const actualLevel = num(reservoir.level, dead)
  const safetyMetric = pattern => {
    const point = (Array.isArray(safety) ? safety : []).find(item => new RegExp(pattern, 'i').test(String(item.kind || item.metric || item.name || '')))
    const raw = point?.value ?? point?.current ?? point?.latest ?? point?.reading
    return raw == null || raw === '' || !Number.isFinite(Number(raw)) ? '--' : `${fmt(Number(raw), 2)}${point.unit ? ` ${point.unit}` : ''}`
  }
  const safetyStatus = pattern => {
    const point = (Array.isArray(safety) ? safety : []).find(item => new RegExp(pattern, 'i').test(String(item.kind || item.metric || item.name || '')))
    return point ? (point.status || point.state || (point.exceeded ? '超历史极值' : '已到报')) : '缺测'
  }
  const inflowMult = num(storm.hydraulics?.hydro?.reservoirInflowMult, 1)
  const stormRise = Math.min(3, Math.max(0, inflowMult - 1) * 0.7)
  const shownLevel = (previewLevel == null ? actualLevel : previewLevel) + stormRise
  const actualOpening = num(gate.actualPct, num(reservoir.outflow) / 12)
  const suggestedOpening = num(storm.hydraulics?.rainIntensity) > 0 ? num(storm.hydraulics?.hydro?.gateOpenSuggest) * 100 : 0
  const shownOpening = clamp(Math.max(previewOpening == null ? actualOpening : previewOpening, suggestedOpening), 0, 100)
  const currentCurveFlow = num(gate.flow, num(reservoir.outflow))
  const liveSeriesFlow = Array.isArray(series) ? num(series.at(-1)?.outflow, currentCurveFlow) : num(series?.series?.at?.(-1)?.outflow, currentCurveFlow)
  const maxGateFlow = actualOpening > 0 ? currentCurveFlow * 100 / actualOpening : Math.max(currentCurveFlow, num(reservoir.outflow), 1200)
  const shownOutflow = previewOpening == null && suggestedOpening <= actualOpening ? currentCurveFlow : maxGateFlow * shownOpening / 100
  const waterlineColor = shownLevel >= num(levels.floodHigh, previewMax) ? 'danger' : shownLevel > floodLimit ? 'warn' : 'ok'

  const worldProps = useMemo(() => ({
    reservoir: { ...reservoir, level: shownLevel, outflow: shownOutflow },
    feature,
    gate: { ...gate, actualPct: shownOpening, flow: shownOutflow },
    storm,
    onLoadProgress: progress => {
      setLoadProgress(progress)
      const pct = typeof progress === 'number' ? progress : (progress?.pct ?? 0)
      if (pct >= 0.2) setLoading(false)
      if (pct >= 1) setWorldReadySeq(v => v + 1)
    },
    onLoadError: cause => setError(cause?.message || '场景细节加载失败'),
  }), [reservoir, feature, gate, shownLevel, shownOpening, shownOutflow, storm])
  worldPropsRef.current = worldProps
  reservoirIdRef.current = reservoir.id

  useEffect(() => {
    const apply = value => {
      const next = value === 'night' ? 'night' : 'day'
      setTheme(next)
      try { sessionStorage.setItem(THEME_KEY, next) } catch {}
    }
    const onTheme = event => apply(event.detail?.theme || event.detail?.mode || event.detail)
    window.addEventListener('sw:twin3d-theme', onTheme)
    return () => window.removeEventListener('sw:twin3d-theme', onTheme)
  }, [])

  useEffect(() => {
    try { sessionStorage.setItem(THEME_KEY, theme) } catch {}
    worldRef.current?.applyTheme(theme)
  }, [theme])

  useEffect(() => {
    const previous = window.__tw3dActiveTourHost
    const keys = ['basin', 'sensors', 'spillway', 'stilling']
    let snapshot = null
    const capture = () => {
      const engine = engineRef.current
      if (snapshot || !engine || engine.disposed) return
      snapshot = { engine, reservoirId: reservoirIdRef.current, position: engine.camera.position.clone(), target: engine.controls.target.clone(), ...tourStateRef.current }
      engine.animations.length = 0; engine.stopPatrol(); setPatrol(false)
    }
    const host = {
      scene: 'reservoir', sceneId: 'reservoir', views: RESERVOIR_VIEWS, tour: keys,
      get engine() { return engineRef.current },
      get disposed() { return !engineRef.current || engineRef.current.disposed },
      clearTourHighlight: () => { engineRef.current?.clearTourHighlight(); engineRef.current?.markActive(0) },
      goTourStep: step => {
        capture()
        const engine = engineRef.current
        if (!engine || engine.disposed || !step) return false
        const highlights = [step.highlight].flat().filter(Boolean).join(' ')
        const key = RESERVOIR_VIEWS[step.camera?.anchorKey] ? step.camera.anchorKey
          : /downstream|spillway/.test(highlights) ? 'stilling' : /gate/.test(highlights) ? 'spillway' : /dam|sensor/.test(highlights) ? 'sensors' : 'basin'
        const selected = RESERVOIR_VIEWS[key]
        engine.animations.length = 0
        engine.runTourStep({ ...step, camera: { ...step.camera, pos: selected.position, target: selected.target } })
        if (step.instant || step.reducedMotion) { engine.animations.length = 0; engine.flyTo(selected.position, selected.target, 0) }
        return true
      },
      restore: () => {
        const saved = snapshot; snapshot = null
        const engine = engineRef.current
        host.clearTourHighlight()
        if (!saved || !engine || engine.disposed || saved.engine !== engine || saved.reservoirId !== reservoirIdRef.current) return
        engine.animations.length = 0; engine.stopPatrol()
        engine.setRoofCut(saved.roofCut); engine.setShellOpacity(saved.shellAlpha); engine.setClipY(saved.clipValue); engine.setLabelsVisible(saved.labelsOn)
        engine.flyTo(saved.position, saved.target, 0)
        setView(saved.view); setRoofCut(saved.roofCut); setShellAlpha(saved.shellAlpha); setClipValue(saved.clipValue); setLabelsOn(saved.labelsOn)
        setPreviewLevel(saved.previewLevel); setPreviewOpening(saved.previewOpening); setPatrol(saved.patrol)
        if (saved.patrol) worldRef.current?.startPatrol(setPatrol)
        engine.markActive(100)
      },
      goTo: key => { if (RESERVOIR_VIEWS[key]) { worldRef.current?.goView(key); return true } return false },
      goView: key => { if (RESERVOIR_VIEWS[key]) { worldRef.current?.goView(key); return true } return false },
      start: capture, stop: () => host.restore(),
    }
    const onTour = event => {
      const detail = event.detail || {}
      if (detail.scene && !['reservoir', 'dam', 'hydro'].includes(detail.scene)) return
      const action = typeof detail === 'string' ? detail : detail.action
      const key = typeof detail === 'string' ? detail : detail.view || detail.key || detail.target
      if (action === 'start' || action === 'play') host.start()
      else if (action === 'stop') host.restore()
      else if (action === 'pause') worldRef.current?.stopPatrol(setPatrol)
      else if (key) host.goTo(key)
    }
    tourHostRef.current = host
    window.__tw3dActiveTourHost = host
    window.addEventListener('sw:twin3d-tour', onTour)
    return () => {
      host.restore()
      window.removeEventListener('sw:twin3d-tour', onTour)
      if (window.__tw3dActiveTourHost === host) window.__tw3dActiveTourHost = previous
      tourHostRef.current = null
    }
  }, [])

  const mountWorld = useCallback((value, props, reservoirId) => {
    // ReservoirDamWorld owns the one-time mountProgressive(...) scene assembly.
    const normalizedId = reservoirId ?? null
    const changedReservoir = worldReservoirIdRef.current !== null && worldReservoirIdRef.current !== normalizedId
    const generation = ++worldGenerationRef.current
    worldRef.current?.dispose()
    if (changedReservoir) {
      cameraSnapshotRef.current = null
      setView('reset')
      setPatrol(false)
    }
    const savedView = !changedReservoir && cameraSnapshotRef.current?.reservoirId === normalizedId ? cameraSnapshotRef.current : null
    value._recordTiming?.('fix13g-reservoir-world-effect-enter')
    value._recordTiming?.('fix13i-reservoir-world-init-start', { reservoirId })
    const initStarted = performance.now()
    const world = new ReservoirDamWorld(value, { ...props, initialView: savedView, onViewSnapshot: snapshot => { cameraSnapshotRef.current = snapshot } })
    worldRef.current = world
    world.applyTheme(themeRef.current)
    worldReservoirIdRef.current = reservoirId
    value._recordTiming?.('fix13i-reservoir-world-init-end', { duration: Math.round(performance.now() - initStarted) })
    setLoading(true)
    setLoadProgress(0)
    setError('')
    const buildStarted = performance.now()
    const build = world.build()
    value._recordTiming?.('fix13i-reservoir-world-build-sync-end', { duration: Math.round(performance.now() - buildStarted) })
    build.then(() => {
      value._recordTiming?.('fix13g-reservoir-world-build-resolved', { duration: Math.round(performance.now() - buildStarted) })
    }).catch(err => {
      if (worldGenerationRef.current === generation) { setLoading(false); setError(err?.message || '场景构建失败') }
    })
  }, [])

  const onEngineReady = useCallback(value => {
    value._recordTiming?.('fix13g-reservoir-engine-ready', { lowGpu: value.lowGpu })
    value._recordTiming?.('fix13i-reservoir-ready-callback-start')
    if (value.lowGpu) value.pause('reservoir-scene-assembly')
    if (value.disposed) return
    engineRef.current = value
    if (tourHostRef.current) window.__tw3dActiveTourHost = tourHostRef.current
    cancelBudgetRef.current?.()
    const budgetStarted = performance.now()
    cancelBudgetRef.current = applyLowGpuRenderBudget(value)
    value._recordTiming?.('fix13i-reservoir-render-budget-end', { duration: Math.round(performance.now() - budgetStarted), environment: !!value.scene.environment, shadows: value.renderer.shadowMap.enabled })
    mountWorld(value, worldPropsRef.current, reservoirIdRef.current)
    value._recordTiming?.('fix13i-reservoir-ready-callback-end')
  }, [mountWorld])

  useLayoutEffect(() => {
    recordReservoirStartup('fix13i-reservoir-layout-commit', performance.now(), { elapsedSinceRenderMs: Math.round(performance.now() - componentRenderStarted) }, engineRef.current)
  })

  useEffect(() => {
    const value = engineRef.current
    if (!value || value.disposed) return
    if (worldReservoirIdRef.current !== reservoir.id) mountWorld(value, worldProps, reservoir.id)
    else worldRef.current?.setProps(worldProps)
  }, [worldProps, reservoir.id, mountWorld])

  useEffect(() => {
    if (new URLSearchParams(window.location.search).get('debug3d') !== '1') return undefined
    if (typeof PerformanceObserver !== 'function' || !PerformanceObserver.supportedEntryTypes?.includes('longtask')) return undefined
    const observer = new PerformanceObserver(list => {
      const value = engineRef.current
      for (const entry of list.getEntries()) {
        const details = { durationMs: Math.round(entry.duration), taskStartAt: value?._debugTimings ? Math.round(entry.startTime - value._debugTimings.startedAt) : null }
        const attribution = entry.attribution?.[0]
        if (attribution) Object.assign(details, { containerType: attribution.containerType, containerName: attribution.containerName, containerId: attribution.containerId })
        if (value && !value.disposed) value._recordTiming?.('fix13i-browser-longtask', details)
        else recordReservoirStartup('fix13i-browser-longtask', entry.startTime + entry.duration, details, value)
      }
    })
    observer.observe({ type: 'longtask', buffered: true })
    return () => observer.disconnect()
  }, [])

  useEffect(() => () => {
    worldGenerationRef.current++
    cancelBudgetRef.current?.(); cancelBudgetRef.current = null
    worldRef.current?.dispose()
    worldRef.current = null
    engineRef.current = null
  }, [])

  const recordUiRender = useCallback((id, phase, actualDuration, baseDuration, startTime) => {
    const value = engineRef.current
    if (!value || value.disposed) return
    value._recordTiming?.('fix13i-reservoir-ui-render', { phase, actualDurationMs: Math.round(actualDuration), baseDurationMs: Math.round(baseDuration), renderStartAt: value._debugTimings ? Math.round(startTime - value._debugTimings.startedAt) : null })
  }, [])

  const restorePreview = () => { setPreviewLevel(null); setPreviewOpening(null) }
  const explodeTarget = useMemo(() => (
    worldRef.current?.getExplodeTarget?.(selectedPart?.key || 'all') || { key: 'reservoir_dam', title: '水库大坝枢纽全场景' }
  ), [selectedPart, worldReadySeq])
  const engineOpts = useMemo(() => ({ background: 0x0b1f38, clipping: true, onSelect: data => selectPartRef.current?.(data) }), [])
  const extraTools = <div className="dam3-preview-tools">
    <div className="dam3-preview-title"><b>本地水位预演</b><span>本地只读预演 · 不下发控制</span></div>
    <label className="dam3-range-row"><span>水位</span><input aria-label="本地预演水位" type="range" min={dead} max={previewMax} step="0.1" value={clamp(shownLevel - stormRise, dead, previewMax)} onChange={event => setPreviewLevel(+event.target.value)} /><output>{fmt(shownLevel)} m</output></label>
    <label className="dam3-range-row"><span>闸门开度</span><input aria-label="本地预演闸门开度" type="range" min="0" max="100" step="1" value={clamp(shownOpening, 0, 100)} onChange={event => setPreviewOpening(+event.target.value)} /><output>{fmt(shownOpening, 0)}%</output></label>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
      <ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(v => !v)} />
      <button type="button" className="dam3-restore" onClick={restorePreview}>恢复真实水位与开度</button>
    </div>
    {stormRise > 0 && <small>暴雨入库 ×{fmt(inflowMult, 1)} · 附加水位 +{fmt(stormRise)} m · 建议开度 {fmt(suggestedOpening, 0)}%</small>}
  </div>

  const floatText = <div className="dam3-float" aria-live="polite">
    <div className="dam3-float-head"><span>水库特征水位</span>{onClose && <button type="button" aria-label="返回水库地图" onClick={onClose}>×</button>}</div>
    <div className="dam3-waterline"><span>当前水位</span><b className={'is-' + waterlineColor}>{Number.isFinite(Number(reservoir.level)) ? `${fmt(shownLevel)} m` : '--'}</b><i>汛限 {levels.floodLimit != null || reservoir.floodLimit != null ? `${fmt(floodLimit)} m` : '汛限 --'}</i></div>
    <div className="dam3-safety-lines" aria-label="大坝实测安全监测">
      {[['渗压', '渗压|seepage|pore'], ['扬压力', '扬压|uplift|pressure'], ['位移', '位移|displacement|deform']].map(([label, pattern]) =>
        <div key={label}><span>{label}</span><b>{safetyMetric(pattern)}</b><small>{safetyStatus(pattern)}</small></div>
      )}
    </div>
    <div className="dam3-float-grid">
      <div><span>可纳雨</span><b>{feature.rainCapAvailMm == null ? '--' : <>{fmt(feature.rainCapAvailMm, 1)} <small>mm</small></>}</b></div>
      <div><span>闸门指令差</span><b>{gate.diffPct == null ? '--' : <>{fmt(gate.diffPct, 1)} <small>%</small></>}</b></div>
      <div><span>闸门开度</span><b>{fmt(shownOpening, 1)} <small>%</small></b></div>
      <div><span>{previewOpening == null && !stormRise ? '下泄流量（实测）' : '预演泄量'}</span><b>{fmt(previewOpening == null && !stormRise ? liveSeriesFlow : shownOutflow, 1)} <small>m³/s</small></b></div>
    </div>
    <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, marginTop: 9, paddingTop: 8, borderTop: '1px solid rgba(89, 169, 211, 0.22)', flexWrap: 'wrap' }}>
      <span style={{ fontSize: 11, color: '#9fc5df' }}>
        {selectedPart ? `已选部位：${selectedPart.label || selectedPart.name || selectedPart.key}` : '点击大坝/闸门部位可定点拆解'}
      </span>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
        {selectedPart && <button type="button" className="dam3-restore" onClick={() => setSelectedPart(null)}>全枢纽</button>}
        <ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '模型组成 / 拆解'} onClick={() => setExplodeOpen(v => !v)} />
      </div>
    </div>
    {previewLevel != null || previewOpening != null ? <div className="dam3-preview-flag">预演数值 · 后端真实水位 {fmt(actualLevel)} m</div> : null}
  </div>

  const content = <section className="dam3-stage" aria-label={(reservoir.name || '水库') + '大坝三维孪生'}>
    <Profiler id="reservoir-dam-ui" onRender={recordUiRender}>
    <TwinCanvas introScene="reservoir"
      explodeScene="reservoir_dam"
      explodeTarget={explodeTarget}
      explodeOpen={explodeOpen}
      onExplodeOpenChange={setExplodeOpen}
      hideToolbarExplode
      hideViewBar
      className="dam3-canvas"
      engineOpts={engineOpts}
      views={RESERVOIR_VIEWS}
      activeView={view}
      onView={key => { setView(key); worldRef.current?.onViewSelected(key) }}
      roofCut={roofCut}
      onRoofCut={setRoofCut}
      shellAlpha={shellAlpha}
      onShellAlpha={setShellAlpha}
      clipRange={{ min: 0, max: 18, step: 0.5 }}
      clipValue={clipValue}
      onClipChange={setClipValue}
      clipLabel="坝体剖切"
      clipAxis="y"
      patrol={patrol}
      onPatrol={active => { setPatrol(active); if (active) worldRef.current?.startPatrol(setPatrol); else worldRef.current?.stopPatrol(setPatrol) }}
      labelsOn={labelsOn}
      onLabelsOn={value => { setLabelsOn(value); worldRef.current?.setLabelsVisible(value) }}
      legend={<div className="dam3-legend"><span><i className="dam3-swatch water" />库区水面</span><span><i className="dam3-swatch gate" />泄洪闸门</span><span><i className="dam3-swatch level" />特征水位</span><span className="dam3-legend-note">拖动外壳透视查看坝内廊道与监测仪器</span></div>}
      hoverText={(reservoir.name || '水库') + ' · ' + stateText(reservoir.state) + ' · 水位 ' + fmt(shownLevel) + ' m / 汛限 ' + fmt(floodLimit) + ' m'}
      loading={loading}
      loadProgress={loadProgress}
      error={error}
      onEngineReady={onEngineReady}
    >
      <div className="dam3-right-rail" data-blockers="">{extraTools}{floatText}</div>
      <div className="dam3-storm-controls" data-blockers="">
        <StormSimBar scope="hydro" compact />
      </div>
      <div className="dam3-name-tag"><b>{reservoir.name || '水库'}</b><span>{stateText(reservoir.state)}</span></div>
      {previewLevel != null || previewOpening != null ? <div className="dam3-readonly-tag">本地只读预演 · 不下发控制</div> : null}
    </TwinCanvas>
    </Profiler>
  </section>
  recordReservoirStartup('fix13i-reservoir-component-render-end', performance.now(), { durationMs: Math.round(performance.now() - componentRenderStarted) }, engineRef.current)
  return content
}
