import React, { useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, TwinEngine, WaterEffects } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { build as buildLevee } from './hyd_levee_section.js'
import { buildHazards } from './hyd_seepage_hazard.js'
import './levee3d.css'

const VIEWS = {
  all: { position: new THREE.Vector3(62, 34, 66), target: new THREE.Vector3(0, 3, 0), label: '堤防全景' },
  section: { position: new THREE.Vector3(58, 27, 42), target: new THREE.Vector3(0, 5, 1), label: '断面透视' },
  front: { position: new THREE.Vector3(0, 15, -48), target: new THREE.Vector3(0, 5, -4), label: '迎水防浪墙' },
  back: { position: new THREE.Vector3(0, 15, 45), target: new THREE.Vector3(0, 4, 8), label: '背水渗流与险情' },
}
function disposeLayer(layer) {
  layer.traverse(object => {
    object.geometry?.dispose()
    for (const material of Array.isArray(object.material) ? object.material : [object.material]) {
      if (!material) continue
      for (const value of Object.values(material)) if (value?.isTexture) value.dispose()
      material.dispose()
    }
  })
}

export default function Levee3D({ levee = {}, hazards = [], defense, onPickHazard }) {
  const engineRef = useRef(null), hazardLayerRef = useRef(null), ribbonRef = useRef(null), loaderRef = useRef(null), weatherRef = useRef(null), beaconRef = useRef(null), riverRef = useRef(null), loaderReadyRef = useRef(false), rainRef = useRef(0)
  const [sceneReady, setSceneReady] = useState(false)
  const [view, setView] = useState('all'), [shellAlpha, setShellAlpha] = useState(0.55)
  const [clip, setClip] = useState(28), [level, setLevel] = useState(Number(levee.level ?? levee.baseLv ?? 0))
  const [loadProgress, setLoadProgress] = useState(0)
  const [selectedHazard, setSelectedHazard] = useState('')
  const { state: stormState, hydraulics } = useStormSim()
  const rainIntensity = Number(hydraulics?.rainIntensity ?? stormState?.rainIntensity ?? 0)
  const riverBackwaterM = Number(hydraulics?.flood?.riverBackwaterM ?? stormState?.flood?.riverBackwaterM ?? 0)
  const reservoirInflowMult = Number(hydraulics?.hydro?.reservoirInflowMult ?? stormState?.hydro?.reservoirInflowMult ?? 1)
  const gateOpenSuggest = hydraulics?.hydro?.gateOpenSuggest ?? stormState?.hydro?.gateOpenSuggest
  const gateOpenText = gateOpenSuggest == null ? '' : ` · 建议闸开 ${Number(gateOpenSuggest) <= 1 ? Math.round(Number(gateOpenSuggest) * 100) : Math.round(Number(gateOpenSuggest))}%`
  rainRef.current = rainIntensity
  const levelMin = Number(levee.baseLv ?? Math.min(level, 0)), levelMax = Number(levee.crest ?? Math.max(level + 1, 10))
  const modeledLevel = THREE.MathUtils.clamp(level + rainIntensity * 3.2 + riverBackwaterM, levelMin, levelMax)
  const activeHazard = selectedHazard || (rainIntensity >= 0.6 ? (modeledLevel >= levelMax ? '漫溢' : '管涌') : hazards[0]?.kind || '')
  const visibleHazards = useMemo(() => hazards.filter(h => !h.status || !['closed', '已销号'].includes(h.status)), [hazards])
  const defenseText = typeof defense === 'string' || typeof defense === 'number' ? defense : defense?.status || defense?.name || ''
  const chooseHazard = hazard => { setSelectedHazard(hazard?.kind || ''); onPickHazard?.(hazard) }

  const syncEngine = engine => {
    if (!engine || engineRef.current === engine) return
    engineRef.current = engine
    const tasks = [
      { name: '堤防断面与护岸主体', build: () => buildLevee({ id: levee.id, shellAlpha }) },
      { name: '河面与天气效果', build: () => { const stage = new THREE.Group(); const riverFx = WaterEffects.createWaterSurface({ width: 64, depth: 28, color: 0x2585a5, opacity: 0.72, segX: 56, segZ: 18, waveAmp: 0.1 }); riverFx.mesh.position.set(0, modeledLevel, -23); stage.add(riverFx.mesh); riverRef.current = riverFx; weatherRef.current = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [100, 90], height: 36, count: engine.lowGpu ? 100 : 340 }); weatherRef.current?.group?.removeFromParent(); if (weatherRef.current?.group) stage.add(weatherRef.current.group); return stage } },
      { name: '险情标记与渗流流线', build: () => { const stage = new THREE.Group(); const layer = buildHazards({ levee, hazards: visibleHazards, activeKind: activeHazard, level: THREE.MathUtils.clamp(level + rainIntensity * 3.2, levelMin, levelMax), rainIntensity, riverBackwaterM }); hazardLayerRef.current = layer; stage.add(layer); const ribbon = WaterEffects.createFlowRibbon([[-32, modeledLevel, -9], [32, modeledLevel, -9]], { width: 0.2, color: 0x42d8ff, arrowColor: 0xe0f8ff, speed: 0.3 }); ribbonRef.current = ribbon; stage.add(ribbon.mesh); const beacon = WaterEffects.createBeaconRing({ radius: 2.6, height: 18, color: 0xff4b58 }); beacon.group.position.set(11, 0, 10.2); stage.add(beacon.group); beaconRef.current = beacon; return stage } },
    ]
    loaderReadyRef.current = false
    loaderRef.current = engine.mountProgressive(tasks, { onePerFrame: true, onProgress: setLoadProgress, onDone: () => { loaderReadyRef.current = true; setLoadProgress(1); setSceneReady(true) } })
    const clock = new THREE.Clock()
    engine.setTick((t, dt) => { riverRef.current?.update(t); weatherRef.current?.update?.(t, dt, rainRef.current); beaconRef.current?.update(t, rainRef.current >= 0.6); hazardLayerRef.current?.userData.animate?.(clock.getElapsedTime(), dt); ribbonRef.current?.update(dt) })
    engine.setShellOpacity(shellAlpha); engine.setClipX(clip >= 28 ? null : clip); engine.goView(view, true)
  }

  useEffect(() => {
    const engine = engineRef.current
    if (!engine || engine.disposed) return
    if (!sceneReady || !loaderReadyRef.current) return
    const old = hazardLayerRef.current
    if (old) { old.removeFromParent(); disposeLayer(old) }
    const layer = buildHazards({ levee, hazards: visibleHazards, activeKind: activeHazard, level })
    hazardLayerRef.current = layer; engine.root.add(layer)
    ribbonRef.current?.mesh.position.setY(0)
    layer.userData.setConditions?.({ rainIntensity, riverBackwaterM })
    layer.userData.updateLevel(THREE.MathUtils.clamp(level + rainIntensity * 3.2, levelMin, levelMax))
    return () => { if (hazardLayerRef.current === layer) { layer.removeFromParent(); disposeLayer(layer) } }
  }, [sceneReady, levee, visibleHazards, activeHazard, level])
  useEffect(() => { engineRef.current?.setShellOpacity(shellAlpha) }, [shellAlpha, sceneReady])
  useEffect(() => { engineRef.current?.setClipX(clip >= 28 ? null : clip) }, [clip, sceneReady])
  useEffect(() => { if (view) engineRef.current?.goView(view) }, [view])
  useEffect(() => {
    const layer = hazardLayerRef.current, engine = engineRef.current
    if (!layer || !engine || engine.disposed) return
    riverRef.current?.mesh.position.setY(THREE.MathUtils.clamp(level + rainIntensity * 3.2 + riverBackwaterM, levelMin, levelMax))
    layer.userData.setConditions?.({ rainIntensity, riverBackwaterM })
    layer.userData.updateLevel?.(THREE.MathUtils.clamp(level + rainIntensity * 3.2, levelMin, levelMax))
  }, [sceneReady, level, rainIntensity, riverBackwaterM, levelMin, levelMax])
  useEffect(() => () => {
    loaderRef.current?.cancel(); loaderRef.current = null
    weatherRef.current?.dispose?.(); weatherRef.current = null
    ribbonRef.current?.dispose?.(); ribbonRef.current = null
    riverRef.current?.dispose?.(); riverRef.current = null
    beaconRef.current?.dispose?.(); beaconRef.current = null
    loaderReadyRef.current = false
    const engine = engineRef.current; engineRef.current = null
    if (engine && !engine.disposed) engine.dispose()
  }, [])

  const extraTools = <div className="lv3-tools">
    <label><span>堤身透明度 <b>{Math.round(shellAlpha * 100)}%</b></span><input aria-label="堤身透明度" type="range" min="0.08" max="1" step="0.01" value={shellAlpha} onChange={e => setShellAlpha(+e.target.value)} /></label>
    <label><span>本地只读水位推演 <b>{level.toFixed(2)} m</b></span><input aria-label="本地只读水位推演" type="range" min={levelMin} max={levelMax} step="0.05" value={THREE.MathUtils.clamp(level, levelMin, levelMax)} onChange={e => setLevel(+e.target.value)} /></label>
    <div className="lv3-risk"><span>险情预览</span>{['管涌', '滑坡', '漫溢'].map(kind => {
      const hazard = visibleHazards.find(h => h.kind === kind)
      return <button type="button" key={kind} className={(activeHazard === kind ? 'active ' : '') + (hazard ? 'has-risk' : '')} onClick={() => chooseHazard(hazard || { kind, preview: true })}>{kind}<i>{hazard ? hazard.grade || '未销号' : '演示'}</i></button>
    })}</div>
  </div>
  const overlay = <div className="lv3-overlay">
    <header className="lv3-header"><div><span>水利堤防 · 三维孪生</span><strong>{levee.name || '复式断面堤防'}</strong><small>{levee.river || '外江河道'} · {levee.grade || '堤防'} · {levee.lengthKm ?? 0} km</small></div><span className="lv3-live"><i />实时态势</span></header>
    <div className="lv3-level"><span>外江推演水位</span><b>{modeledLevel.toFixed(2)} m</b><small>警戒 {Number(levee.warn ?? 0).toFixed(2)} · 保证 {Number(levee.guard ?? 0).toFixed(2)}</small></div>
    {defenseText && <div className="lv3-defense">{defenseText}</div>}
  </div>

  return <section className="lv3-shell" aria-label={levee.name || '堤防三维孪生'}>
    <TwinCanvas introScene="levee" className="lv3-stage" engineOpts={{ fov: 42, near: 0.2, far: 500, background: 0x071423, clipping: true }} views={VIEWS} activeView={view} onView={setView} shellAlpha={shellAlpha} clipRange={{ min: -28, max: 28, step: 1 }} clipValue={clip >= 28 ? null : clip} onClipChange={setClip} clipLabel="X 轴剖切" clipAxis="x" extraTools={extraTools} loadProgress={loadProgress} onEngineReady={syncEngine}>{overlay}</TwinCanvas>
    <div className="lv3-storm"><StormSimBar scope="hydro" /><span>入库 {reservoirInflowMult.toFixed(2)}×{gateOpenText}</span><span>本地暴雨溃堤渗流推演，不控制现场工程</span></div>
  </section>
}
