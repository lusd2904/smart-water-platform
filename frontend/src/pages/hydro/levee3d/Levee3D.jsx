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
const LOW_GPU_FRAME_MS = 1000 / 12

const LOW_GPU_PROGRAM_BUDGET = 2
const yieldLowGpuTask = engine => engine.lowGpu ? new Promise(resolve => window.setTimeout(resolve, 0)) : Promise.resolve()

function lowGpuWhiteTexture(engine) {
  if (engine.__leveeLowGpuWhiteTexture) return engine.__leveeLowGpuWhiteTexture
  const texture = new THREE.DataTexture(new Uint8Array([255, 255, 255, 255]), 1, 1, THREE.RGBAFormat)
  texture.colorSpace = THREE.SRGBColorSpace; texture.needsUpdate = true; texture.userData.__lowGpuShared = true
  engine.__leveeLowGpuWhiteTexture = texture
  return texture
}

function lowGpuMaterial(source, engine, shell = false) {
  const map = source?.map || source?.emissiveMap || lowGpuWhiteTexture(engine)
  map.colorSpace = THREE.SRGBColorSpace
  const material = new THREE.MeshLambertMaterial({
    color: source?.color || 0xffffff, emissive: source?.emissive || 0x000000,
    emissiveIntensity: source?.emissiveIntensity ?? 1, map, vertexColors: true,
    transparent: true, opacity: shell ? 1 : source?.opacity ?? 1,
    depthWrite: shell ? true : source?.depthWrite ?? true, side: THREE.DoubleSide,
    alphaTest: 0, fog: false, toneMapped: true,
  })
  material.name = source?.name || 'low-gpu-shared-lambert'
  material.userData = { ...source?.userData, __lowGpuNormalized: true }
  return material
}

function lineGeometry(source, segments, isSegments, width = 0.025) {
  const input = source.attributes.position, positions = new Float32Array(segments * 12), indices = []
  for (let i = 0; i < segments; i++) indices.push(i * 4, i * 4 + 1, i * 4 + 2, i * 4 + 1, i * 4 + 3, i * 4 + 2)
  const output = new THREE.BufferGeometry(), attribute = new THREE.BufferAttribute(positions, 3).setUsage(THREE.DynamicDrawUsage)
  output.setAttribute('position', attribute); output.setIndex(indices)
  const sync = () => {
    const segmentCount = source.userData.__lowGpuSegmentCount ?? segments
    for (let i = 0; i < segmentCount; i++) {
      const a = isSegments ? i * 2 : i, b = isSegments ? a + 1 : (a + 1) % input.count
      const ax = input.getX(a), ay = input.getY(a), az = input.getZ(a), bx = input.getX(b), by = input.getY(b), bz = input.getZ(b)
      const dx = bx - ax, dy = by - ay, dz = bz - az
      let sx = -dz, sy = 0, sz = dx
      if (sx * sx + sz * sz < 1e-8) { sx = dy; sy = -dx; sz = 0 }
      const scale = width / Math.max(1e-6, Math.hypot(sx, sy, sz)) / 2; sx *= scale; sy *= scale; sz *= scale
      const offset = i * 12
      positions.set([ax + sx, ay + sy, az + sz, ax - sx, ay - sy, az - sz, bx + sx, by + sy, bz + sz, bx - sx, by - sy, bz - sz], offset)
    }
    attribute.needsUpdate = true
    output.setDrawRange(0, segmentCount * 6)
  }
  sync(); output.computeVertexNormals()
  return { geometry: output, sync }
}

function pointGeometry(source, size = 0.08) {
  const input = source.attributes.position, positions = new Float32Array(input.count * 18), indices = []
  const corners = [[0, 1, 0], [0, -1, 0], [-1, 0, 0], [1, 0, 0], [0, 0, 1], [0, 0, -1]]
  const faces = [0, 2, 4, 0, 4, 3, 0, 3, 5, 0, 5, 2, 1, 4, 2, 1, 3, 4, 1, 5, 3, 1, 2, 5]
  for (let i = 0; i < input.count; i++) for (const face of faces) indices.push(i * 6 + face)
  const output = new THREE.BufferGeometry(), attribute = new THREE.BufferAttribute(positions, 3).setUsage(THREE.DynamicDrawUsage)
  output.setAttribute('position', attribute); output.setIndex(indices)
  const sync = () => {
    for (let i = 0; i < input.count; i++) {
      const x = input.getX(i), y = input.getY(i), z = input.getZ(i)
      for (let j = 0; j < corners.length; j++) positions.set([x + corners[j][0] * size, y + corners[j][1] * size, z + corners[j][2] * size], (i * 6 + j) * 3)
    }
    attribute.needsUpdate = true
    const range = source.drawRange.count === Infinity ? input.count : Math.min(input.count, source.drawRange.count)
    output.setDrawRange(0, range * faces.length)
  }
  sync(); output.computeVertexNormals()
  return { geometry: output, sync }
}

function normalizeLowGpuMaterials(root, engine) {
  if (!engine.lowGpu || !root) return root
  root.traverse(object => {
    if (!object.isLine && !object.isPoints) return
    const sourceGeometry = object.geometry, sourceMaterial = object.material
    let converted
    if (object.isPoints) converted = pointGeometry(sourceGeometry, Math.max(0.025, Number(sourceMaterial?.size || 0.13) * 0.5))
    else {
      const count = sourceGeometry.attributes.position.count
      const segments = object.isLineSegments ? Math.floor(count / 2) : Math.max(0, count - 1 + (object.isLineLoop ? 1 : 0))
      sourceGeometry.userData.__lowGpuSegmentCount = segments
      converted = lineGeometry(sourceGeometry, segments, object.isLineSegments)
    }
    object.userData.__lowGpuSourceGeometry = sourceGeometry
    object.geometry = converted.geometry; object.isLine = false; object.isPoints = false; object.isMesh = true; object.type = 'Mesh'
    const prior = object.onBeforeRender
    object.onBeforeRender = function (...args) { prior?.apply(this, args); converted.sync() }
  })
  root.traverse(object => {
    if (!object.isMesh || !object.geometry?.attributes?.position) return
    const geometry = object.geometry, position = geometry.attributes.position
    if (!geometry.attributes.uv) geometry.setAttribute('uv', new THREE.Float32BufferAttribute(new Float32Array(position.count * 2), 2))
    if (!geometry.attributes.color) geometry.setAttribute('color', new THREE.Float32BufferAttribute(new Float32Array(position.count * 3).fill(1), 3))
    if (!geometry.attributes.normal) geometry.computeVertexNormals()
    const shell = !!object.userData?.shell
    const original = Array.isArray(object.material) ? object.material : [object.material]
    if (original.every(material => material?.userData?.__lowGpuNormalized)) return
    const rendered = original.map(material => lowGpuMaterial(material, engine, shell))
    object.material = rendered.length === 1 ? rendered[0] : rendered
    const beforeRender = object.onBeforeRender
    object.onBeforeRender = function (...args) {
      beforeRender?.apply(this, args)
      rendered.forEach((material, index) => {
        const source = original[index]
        if (source?.color) material.color.copy(source.color)
        if (source?.emissive) material.emissive.copy(source.emissive)
        if (Number.isFinite(source?.emissiveIntensity)) material.emissiveIntensity = source.emissiveIntensity
        if (!shell && Number.isFinite(source?.opacity)) material.opacity = source.opacity
      })
    }
  })
  return root
}

function applyLowGpuRenderBudget(engine, maxPixels = 850_000) {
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

function createLowGpuClipProbe(engine, plane) {
  const geometry = new THREE.BoxGeometry(1, 1, 1)
  geometry.setAttribute('color', new THREE.Float32BufferAttribute(new Float32Array(geometry.attributes.position.count * 3).fill(1), 3))
  const material = lowGpuMaterial(new THREE.MeshStandardMaterial({ color: 0xffffff }), engine)
  material.clippingPlanes = [plane]; material.clipShadows = true
  const probe = new THREE.Mesh(geometry, material)
  probe.visible = false; probe.userData.noClip = true; probe.name = 'low-gpu-clipping-program-warmup'
  return probe
}

function disposeLayer(layer) {
  layer.traverse(object => {
    object.geometry?.dispose()
    object.userData.__lowGpuSourceGeometry?.dispose()
    for (const material of Array.isArray(object.material) ? object.material : [object.material]) {
      if (!material) continue
      for (const value of Object.values(material)) if (value?.isTexture && !value.userData?.__lowGpuShared) value.dispose()
      material.dispose()
    }
  })
}

export default function Levee3D({ levee = {}, hazards = [], defense, onPickHazard }) {
  const engineRef = useRef(null), hazardLayerRef = useRef(null), hazardBuildRef = useRef(null), ribbonRef = useRef(null), loaderRef = useRef(null), weatherRef = useRef(null), beaconRef = useRef(null), loaderReadyRef = useRef(false), rainRef = useRef(0), rainFadeUntilRef = useRef(0), lowGpuFrameRef = useRef(null), previousRainRef = useRef(0)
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
    applyLowGpuRenderBudget(engine)
    const tasks = [
      { name: '堤防断面与护岸主体', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; return normalizeLowGpuMaterials(buildLevee({ id: levee.id, shellAlpha }), engine) } },
      { name: '天气效果', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; const stage = new THREE.Group(); weatherRef.current = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [100, 90], height: 36, count: engine.lowGpu ? 36 : 340 }); weatherRef.current?.group?.removeFromParent(); if (weatherRef.current?.group) stage.add(weatherRef.current.group); weatherRef.current?.update?.(performance.now() / 1000, 0, rainRef.current); return normalizeLowGpuMaterials(stage, engine) } },
      { name: '险情标记与渗流流线', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; const stage = new THREE.Group(); const layer = buildHazards({ levee, hazards: visibleHazards, activeKind: activeHazard, level: THREE.MathUtils.clamp(level + rainIntensity * 3.2, levelMin, levelMax), rainIntensity, riverBackwaterM, lowGpu: engine.lowGpu }); hazardLayerRef.current = layer; hazardBuildRef.current = { levee, visibleHazards, activeHazard }; stage.add(layer); const ribbon = WaterEffects.createFlowRibbon([[-32, modeledLevel, -9], [32, modeledLevel, -9]], { width: 0.2, color: 0x42d8ff, arrowColor: 0xe0f8ff, speed: 0.3 }); ribbonRef.current = ribbon; stage.add(ribbon.mesh); const beacon = WaterEffects.createBeaconRing({ radius: 2.6, height: 18, color: 0xff4b58 }); beacon.group.position.set(11, 0, 10.2); stage.add(beacon.group); beaconRef.current = beacon; return normalizeLowGpuMaterials(stage, engine) } },
    ]
    if (engine.lowGpu && engine.options.clipping) tasks.unshift({ name: '低显卡剖切程序预热', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; return createLowGpuClipProbe(engine, engine.clipPlaneX) } })
    loaderReadyRef.current = false
    loaderRef.current = engine.mountProgressive(tasks, { onePerFrame: true, onProgress: setLoadProgress, onDone: () => { loaderReadyRef.current = true; setLoadProgress(1); setSceneReady(true) } })
    const tickState = { lastAt: null }
    engine.setTick((t, dt) => {
      const now = performance.now(), time = engine.lowGpu ? now / 1000 : t
      const frameDt = engine.lowGpu ? Math.min(0.15, tickState.lastAt == null ? dt : Math.max(0, (now - tickState.lastAt) / 1000)) : dt
      tickState.lastAt = now
      const rain = rainRef.current
      const active = !engine.lowGpu || rain > 0.002 || now < rainFadeUntilRef.current
      if (active) {
        weatherRef.current?.update?.(time, frameDt, rain)
        beaconRef.current?.update(time, rain >= 0.6)
        hazardLayerRef.current?.userData.animate?.(time, frameDt)
        ribbonRef.current?.update(frameDt)
      } else beaconRef.current?.update(time, false)
      if (engine.lowGpu && (rain > 0.002 || now < rainFadeUntilRef.current) && lowGpuFrameRef.current == null) {
        lowGpuFrameRef.current = window.setTimeout(() => { lowGpuFrameRef.current = null; engine.markActive(0) }, LOW_GPU_FRAME_MS)
      }
      return false
    }, { continuous: !engine.lowGpu })
    engine.setShellOpacity(shellAlpha); engine.setClipX(clip >= 28 ? null : clip); engine.goView(view, true)
  }

  useEffect(() => {
    const engine = engineRef.current
    if (!engine || engine.disposed) return
    if (!sceneReady || !loaderReadyRef.current) return
    let layer = hazardLayerRef.current
    const built = hazardBuildRef.current
    if (!layer || built?.levee !== levee || built?.visibleHazards !== visibleHazards || built?.activeHazard !== activeHazard) {
      if (layer) { layer.removeFromParent(); disposeLayer(layer) }
      layer = normalizeLowGpuMaterials(buildHazards({ levee, hazards: visibleHazards, activeKind: activeHazard, level, lowGpu: engine.lowGpu }), engine)
      hazardLayerRef.current = layer; hazardBuildRef.current = { levee, visibleHazards, activeHazard }
      loaderRef.current?.cancel()
      loaderRef.current = engine.mountProgressive([{ name: '险情状态更新', build: () => layer }], { onePerFrame: true })
    }
    layer.userData.setConditions?.({ rainIntensity, riverBackwaterM })
    layer.userData.updateLevel(THREE.MathUtils.clamp(level + rainIntensity * 3.2, levelMin, levelMax))
    engine.markActive(0)
  }, [sceneReady, levee, visibleHazards, activeHazard, level])
  useEffect(() => { engineRef.current?.setShellOpacity(shellAlpha) }, [shellAlpha, sceneReady])
  useEffect(() => { engineRef.current?.setClipX(clip >= 28 ? null : clip) }, [clip, sceneReady])
  useEffect(() => { if (view) engineRef.current?.goView(view) }, [view])
  useEffect(() => {
    const layer = hazardLayerRef.current, engine = engineRef.current
    if (!layer || !engine || engine.disposed) return
    layer.userData.setConditions?.({ rainIntensity, riverBackwaterM })
    layer.userData.updateLevel?.(THREE.MathUtils.clamp(level + rainIntensity * 3.2, levelMin, levelMax))
    engine.markActive(0)
  }, [sceneReady, level, rainIntensity, riverBackwaterM, levelMin, levelMax])
  useEffect(() => {
    if (previousRainRef.current > 0.002 && rainIntensity <= 0.002) rainFadeUntilRef.current = performance.now() + 900
    previousRainRef.current = rainIntensity
    engineRef.current?.markActive(0)
  }, [rainIntensity])
  useEffect(() => () => {
    loaderRef.current?.cancel(); loaderRef.current = null
    weatherRef.current?.group?.traverse(object => object.userData.__lowGpuSourceGeometry?.dispose())
    weatherRef.current?.dispose?.(); weatherRef.current = null
    ribbonRef.current?.dispose?.(); ribbonRef.current = null
    beaconRef.current?.dispose?.(); beaconRef.current = null
    if (lowGpuFrameRef.current != null) window.clearTimeout(lowGpuFrameRef.current); lowGpuFrameRef.current = null
    hazardBuildRef.current = null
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
