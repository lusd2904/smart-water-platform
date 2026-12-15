import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { TwinCanvas } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { ReservoirDamWorld, RESERVOIR_VIEWS } from './ReservoirDamWorld.js'
import './dam3d.css'

const fmt = (value, digits = 2) => Number.isFinite(+value) ? (+value).toFixed(digits) : '--'
const num = (value, fallback = 0) => value != null && value !== '' && Number.isFinite(+value) ? +value : fallback
const clamp = (value, min, max) => Math.min(max, Math.max(min, num(value, min)))
const stateText = value => ({ 正常: '正常', 预警: '预警', 超汛限: '超汛限', 超设计: '超设计', 故障: '故障' }[value] || value || '状态未知')

function applyLowGpuRenderBudget(engine, maxPixels = 1_000_000) {
  if (!engine.lowGpu) return
  const resize = engine.resize.bind(engine)
  engine.resize = () => {
    const width = Math.max(1, engine.host.clientWidth), height = Math.max(1, engine.host.clientHeight)
    const ratio = Math.min(1, Math.sqrt(maxPixels / (width * height)))
    if (Math.abs((engine.renderer.getPixelRatio?.() || 1) - ratio) > 0.001) engine.renderer.setPixelRatio(ratio)
    resize()
  }
  const markActive = engine.markActive.bind(engine)
  engine.markActive = (ms = 1000) => markActive(Math.min(100, Number.isFinite(Number(ms)) ? Math.max(0, Number(ms)) : 1000))
  engine.activeUntil = Math.min(engine.activeUntil, performance.now() + 100)
  engine.resize()
}

export default function ReservoirDam3D({ reservoir = {}, feature = {}, gate = {}, series, onClose }) {
  const [engine, setEngine] = useState(null)
  const worldRef = useRef(null)
  const cameraSnapshotRef = useRef(null)
  const sceneReservoirIdRef = useRef(reservoir.id ?? null)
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
  const storm = useStormSim()
  const onEngineReady = useCallback(value => {
    value._recordTiming?.('fix13g-reservoir-engine-ready', { lowGpu: value.lowGpu })
    if (value.lowGpu) value.pause('reservoir-scene-assembly')
    applyLowGpuRenderBudget(value)
    // The world shows and prepares its placeholder before loading detail models.
    if (!value.disposed) setEngine(value)
  }, [])

  const levels = feature?.levels || {}
  const dead = num(levels.dead, num(reservoir.level) - 5)
  const previewMax = Math.max(dead + 0.1, num(levels.check, num(levels.design, num(levels.floodHigh, num(reservoir.design, dead + 10)))))
  const floodLimit = num(levels.floodLimit, num(reservoir.floodLimit, 0))
  const actualLevel = num(reservoir.level, dead)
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
    storm, onLoadProgress: setLoadProgress, onLoadError: cause => setError(cause?.message || '场景细节加载失败'),
  }), [reservoir, feature, gate, shownLevel, shownOpening, shownOutflow, storm])

  useEffect(() => {
    if (!engine) return undefined
    const reservoirId = reservoir.id ?? null
    const changedReservoir = sceneReservoirIdRef.current !== reservoirId
    if (changedReservoir) {
      sceneReservoirIdRef.current = reservoirId
      cameraSnapshotRef.current = null
      setView('reset')
      setPatrol(false)
    }
    const savedView = !changedReservoir && cameraSnapshotRef.current?.reservoirId === reservoirId ? cameraSnapshotRef.current : null
    let alive = true
    engine._recordTiming?.('fix13g-reservoir-world-effect-enter')
    const world = new ReservoirDamWorld(engine, { ...worldProps, initialView: savedView, onViewSnapshot: snapshot => { cameraSnapshotRef.current = snapshot } })
    worldRef.current = world
    setLoading(true)
    setLoadProgress(0)
    setError('')
    const buildStarted = performance.now()
    world.build().then(() => {
      engine._recordTiming?.('fix13g-reservoir-world-build-resolved', { duration: Math.round(performance.now() - buildStarted) })
      if (alive) setLoading(false)
    }).catch(err => {
      if (alive) { setLoading(false); setError(err?.message || '场景构建失败') }
    })
    return () => {
      alive = false
      world.dispose()
      if (worldRef.current === world) worldRef.current = null
    }
  // Scene geometry belongs to one reservoir; the world receives subsequent telemetry through setProps.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [engine, reservoir.id])

  useEffect(() => {
    worldRef.current?.setProps(worldProps)
  }, [worldProps])

  const restorePreview = () => { setPreviewLevel(null); setPreviewOpening(null) }
  const extraTools = <div className="dam3-preview-tools">
    <div className="dam3-preview-title"><b>本地水位预演</b><span>本地只读预演 · 不下发控制</span></div>
    <label className="dam3-range-row"><span>水位</span><input aria-label="本地预演水位" type="range" min={dead} max={previewMax} step="0.1" value={clamp(shownLevel - stormRise, dead, previewMax)} onChange={event => setPreviewLevel(+event.target.value)} /><output>{fmt(shownLevel)} m</output></label>
    <label className="dam3-range-row"><span>闸门开度</span><input aria-label="本地预演闸门开度" type="range" min="0" max="100" step="1" value={clamp(shownOpening, 0, 100)} onChange={event => setPreviewOpening(+event.target.value)} /><output>{fmt(shownOpening, 0)}%</output></label>
    <button type="button" className="dam3-restore" onClick={restorePreview}>恢复真实水位与开度</button>
    {stormRise > 0 && <small>暴雨入库 ×{fmt(inflowMult, 1)} · 附加水位 +{fmt(stormRise)} m · 建议开度 {fmt(suggestedOpening, 0)}%</small>}
  </div>

  const floatText = <div className="dam3-float" aria-live="polite">
    <div className="dam3-float-head"><span>水库特征水位</span>{onClose && <button type="button" aria-label="关闭三维场景" onClick={onClose}>×</button>}</div>
    <div className="dam3-waterline"><span>当前水位</span><b className={'is-' + waterlineColor}>{fmt(shownLevel)} m</b><i>汛限 {fmt(floodLimit)} m</i></div>
    <div className="dam3-float-grid">
      <div><span>可纳雨</span><b>{fmt(feature.rainCapAvailMm, 1)} <small>mm</small></b></div>
      <div><span>闸门指令差</span><b>{fmt(gate.diffPct, 1)} <small>%</small></b></div>
      <div><span>闸门开度</span><b>{fmt(shownOpening, 1)} <small>%</small></b></div>
      <div><span>{previewOpening == null && !stormRise ? '曲线泄量' : '预演泄量'}</span><b>{fmt(previewOpening == null && !stormRise ? liveSeriesFlow : shownOutflow, 1)} <small>m³/s</small></b></div>
    </div>
    {previewLevel != null || previewOpening != null ? <div className="dam3-preview-flag">预演数值 · 后端真实水位 {fmt(actualLevel)} m</div> : null}
  </div>

  return <section className="dam3-stage" aria-label={(reservoir.name || '水库') + '大坝三维孪生'}>
    <TwinCanvas introScene="reservoir"
      className="dam3-canvas"
      engineOpts={{ background: P.bg, clipping: true }}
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
      <div data-blockers="" style={{ position: 'absolute', left: 0, right: 0, bottom: 52 }}><StormSimBar scope="hydro" compact /></div>
      <div className="dam3-name-tag"><b>{reservoir.name || '水库'}</b><span>{stateText(reservoir.state)}</span></div>
      {previewLevel != null || previewOpening != null ? <div className="dam3-readonly-tag">本地只读预演 · 不下发控制</div> : null}
    </TwinCanvas>
  </section>
}
