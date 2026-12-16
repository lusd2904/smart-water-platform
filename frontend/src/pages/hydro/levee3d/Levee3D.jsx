import React, { useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, TwinEngine, WaterEffects, ModelBreakdownTrigger } from '../../../components/twin3d'
import { useStormSim } from '../../../components/twin3d/stormSim'
import StormSimBar from '../../../components/twin3d/StormSimBar'
import { build as buildLevee } from './hyd_levee_section.js'
import { buildHazards } from './hyd_seepage_hazard.js'
import { seepageState } from './seepageState.js'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader.js'
import './levee3d.css'

const VIEWS = {
  all: { position: new THREE.Vector3(62, 34, 66), target: new THREE.Vector3(0, 3, 0), label: '堤防全景' },
  section: { position: new THREE.Vector3(58, 27, 42), target: new THREE.Vector3(0, 5, 1), label: '断面透视' },
  front: { position: new THREE.Vector3(0, 15, -48), target: new THREE.Vector3(0, 5, -4), label: '迎水防浪墙' },
  back: { position: new THREE.Vector3(0, 15, 45), target: new THREE.Vector3(0, 4, 8), label: '背水渗流与险情' },
}
const LOW_GPU_FRAME_MS = 1000 / 12

const LOW_GPU_PROGRAM_BUDGET = 1
const yieldLowGpuTask = engine => engine.lowGpu ? new Promise(resolve => window.setTimeout(resolve, 0)) : Promise.resolve()

function lowGpuWhiteTexture(engine) {
  if (engine.__leveeLowGpuWhiteTexture) return engine.__leveeLowGpuWhiteTexture
  const texture = new THREE.DataTexture(new Uint8Array([255, 255, 255, 255]), 1, 1, THREE.RGBAFormat)
  texture.colorSpace = THREE.SRGBColorSpace; texture.needsUpdate = true; texture.userData.__lowGpuShared = true
  engine.__leveeLowGpuWhiteTexture = texture
  return texture
}

function lowGpuMaterial(source, engine, shell = false, encodeColor = true) {
  const map = source?.map || source?.emissiveMap || lowGpuWhiteTexture(engine)
  map.colorSpace = THREE.SRGBColorSpace
  const sourceColor = source?.color?.isColor ? source.color : new THREE.Color(source?.color ?? 0xffffff)
  const color = encodeColor ? new THREE.Color(0xffffff) : sourceColor
  const emissive = source?.emissive?.isColor ? source.emissive : new THREE.Color(source?.emissive ?? 0x000000)
  const emissiveIntensity = source?.emissiveIntensity ?? 1
  const opacity = shell ? 1 : source?.opacity ?? 1
  const transparent = source?.transparent ?? false
  const depthWrite = shell ? true : source?.depthWrite ?? true
  const sideKey = source?.side ?? THREE.FrontSide, side = THREE.DoubleSide
  const key = [sourceColor.getHex(), emissive.getHex(), emissiveIntensity, opacity, transparent, depthWrite, sideKey, map.uuid].join('|')
  const variantKey = [encodeColor ? 'vertex-tint' : sourceColor.getHex(), emissive.getHex(), emissiveIntensity, opacity, transparent, depthWrite, shell, map.uuid].join('|')
  const cache = engine.__leveeLowGpuMaterials ||= new Map()
  const variants = engine.__leveeLowGpuVariants ||= new Map()
  if (!cache.has(key)) {
    let material = variants.get(variantKey)
    if (!material) {
      material = new THREE.MeshLambertMaterial({ color, emissive, emissiveIntensity, map, vertexColors: true, transparent, opacity, depthWrite, side, alphaTest: 0, fog: false, toneMapped: true })
      material.name = source?.name || 'low-gpu-shared-lambert'
      material.userData = { __lowGpuNormalized: true, __lowGpuSharedMaterial: true, __lowGpuKey: variantKey }
      variants.set(variantKey, material)
    }
    cache.set(key, material)
  }
  return cache.get(key)
}

function lineGeometry(source, segments, isSegments, width = 0.025) {
  const input = source.attributes.position, positions = new Float32Array(segments * 12), indices = []
  for (let i = 0; i < segments; i++) indices.push(i * 4, i * 4 + 1, i * 4 + 2, i * 4 + 1, i * 4 + 3, i * 4 + 2)
  const output = new THREE.BufferGeometry(), attribute = new THREE.BufferAttribute(positions, 3).setUsage(THREE.DynamicDrawUsage)
  output.setAttribute('position', attribute); output.setIndex(indices)
  let lastVersion = -1, lastSegmentCount = -1
  const sync = () => {
    const segmentCount = source.userData.__lowGpuSegmentCount ?? segments
    if (input.version === lastVersion && segmentCount === lastSegmentCount) return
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
    output.computeVertexNormals()
    lastVersion = input.version; lastSegmentCount = segmentCount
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
  let lastVersion = -1, lastDrawCount = -1
  const sync = () => {
    const drawCount = source.drawRange.count
    if (input.version === lastVersion && drawCount === lastDrawCount) return
    for (let i = 0; i < input.count; i++) {
      const x = input.getX(i), y = input.getY(i), z = input.getZ(i)
      for (let j = 0; j < corners.length; j++) positions.set([x + corners[j][0] * size, y + corners[j][1] * size, z + corners[j][2] * size], (i * 6 + j) * 3)
    }
    attribute.needsUpdate = true
    const range = drawCount === Infinity ? input.count : Math.min(input.count, drawCount)
    output.setDrawRange(0, range * faces.length)
    lastVersion = input.version; lastDrawCount = drawCount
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
    const rendered = original.map(material => lowGpuMaterial(material, engine, shell, original.length === 1))
    object.material = rendered.length === 1 ? rendered[0] : rendered
    object.userData.__lowGpuSourceMaterials = original
    let previousColor = null
    const colorAttribute = geometry.attributes.color
    const baseColors = Float32Array.from(colorAttribute.array)
    const syncVertexColor = source => {
      if (!source?.color || previousColor?.equals(source.color)) return
      for (let i = 0; i < colorAttribute.count; i++) colorAttribute.setXYZ(i, baseColors[i * 3] * source.color.r, baseColors[i * 3 + 1] * source.color.g, baseColors[i * 3 + 2] * source.color.b)
      colorAttribute.needsUpdate = true
      previousColor ||= new THREE.Color(); previousColor.copy(source.color)
    }
    if (original.length === 1) syncVertexColor(original[0])
    const beforeRender = object.onBeforeRender
    object.onBeforeRender = function (...args) {
      beforeRender?.apply(this, args)
      if (original.length === 1) syncVertexColor(original[0])
      rendered.forEach((material, index) => {
        const source = original[index]
        if (original.length !== 1 && source?.color) material.color.copy(source.color)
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

function programVariantKey(engine, object, material, clippingPlanes = material.clippingPlanes, clipShadows = material.clipShadows) {
  const originalPlanes = material.clippingPlanes, originalClipShadows = material.clipShadows
  material.clippingPlanes = clippingPlanes; material.clipShadows = clipShadows
  try {
    const geometry = object.geometry || {}, colorItemSize = material.vertexColors ? geometry.attributes?.color?.itemSize || 0 : 0
    const morph = Object.keys(geometry.morphAttributes || {}).sort().map(name => name + ':' + (geometry.morphAttributes[name]?.length || 0)).join(',')
    return [engine._programVariantKey(object, material), colorItemSize, morph, !!geometry.morphTargetsRelative, !!object.isBatchedMesh, !!material.clipIntersection].join(':')
  }
  finally { material.clippingPlanes = originalPlanes; material.clipShadows = originalClipShadows }
}

function programRepresentativeCost(object) {
  const geometry = object.geometry, position = geometry?.attributes?.position
  const drawCount = Number.isFinite(geometry?.drawRange?.count) ? geometry.drawRange.count : geometry?.index?.count ?? position?.count ?? 0
  return Math.max(1, drawCount) * Math.max(1, geometry?.groups?.length || 1) * (object.isInstancedMesh ? Math.max(1, object.count) : 1)
}

async function prepareLowGpuProgramVariants(engine, root, diagnostics, sceneName) {
  if (!engine.lowGpu || engine.disposed) return
  const renderer = engine.renderer, renderScene = engine.scene, variants = new Map()
  const warmed = engine.__lowGpuProgramVariants ||= new Set()
  const recordError = (error, variant = '') => {
    const message = String(error?.message || error)
    diagnostics.programWarmupErrors ||= []; diagnostics.programWarmupErrors.push({ variant, message })
    engine._recordTiming?.('program-prewarm-error', { scene: sceneName, variant, message })
  }
  if (renderer.getRenderTarget?.() !== null) {
    diagnostics.programWarmupSkipped = 'non-default-render-target'
    engine._recordTiming?.('program-prewarm-skipped', { scene: sceneName, reason: diagnostics.programWarmupSkipped })
    return
  }
  const addVariant = (object, material, planes, clipShadows) => {
    const key = programVariantKey(engine, object, material, planes, clipShadows)
    if (warmed.has(key)) return
    const cost = programRepresentativeCost(object), current = variants.get(key)
    if (!current || cost < current.cost) variants.set(key, { object, material, planes, clipShadows, cost })
  }
  root.traverse(object => {
    if (!object.geometry || !object.material || (object.isInstancedMesh && object.count === 0)) return
    for (const material of Array.isArray(object.material) ? object.material : [object.material]) {
      if (!material) continue
      const planes = material.clippingPlanes, clipShadows = material.clipShadows
      addVariant(object, material, planes, clipShadows)
      if (engine.options.clipping && sceneName !== 'dispatch' && !object.userData?.noClip) {
        const plane = sceneName === 'levee' ? engine.clipPlaneX : engine.clipPlaneY
        if (planes?.length) addVariant(object, material, null, false)
        else addVariant(object, material, [plane], true)
      }
    }
  })
  diagnostics.programVariantCount = variants.size
  const target = renderer.getRenderTarget?.()
  const started = performance.now(), linked = new Set()
  const variantEntries = [...variants]
  try {
    for (let variantIndex = 0; variantIndex < variantEntries.length; variantIndex++) {
      const [variant, entry] = variantEntries[variantIndex]
      if (engine.disposed) break
      if (renderer.getRenderTarget?.() !== null) {
        diagnostics.programWarmupSkipped = 'non-default-render-target'
        engine._recordTiming?.('program-prewarm-skipped', { scene: sceneName, reason: diagnostics.programWarmupSkipped })
        break
      }
      const { object, material, planes, clipShadows } = entry
      // Snapshot live state per variant so UI changes during the previous yield survive.
      const visibility = new Map()
      renderScene.traverse(item => visibility.set(item, item.visible))
      const sceneObjects = [...visibility.keys()].filter(item => item !== renderScene)
      const viewport = renderer.getViewport(new THREE.Vector4()), scissor = renderer.getScissor(new THREE.Vector4())
      const scissorTest = renderer.getScissorTest()
      const objectMaterial = object.material, frustumCulled = object.frustumCulled
      const originalPlanes = material.clippingPlanes, originalClipShadows = material.clipShadows
      try {
        renderer.setScissorTest(true); renderer.setScissor(0, 0, 1, 1); renderer.setViewport(0, 0, 1, 1)
        for (const item of sceneObjects) item.visible = item.isLight && visibility.get(item)
        for (let item = object; item; item = item.parent) { item.visible = true; if (item === renderScene) break }
        object.frustumCulled = false
        if (Array.isArray(objectMaterial)) object.material = material
        material.clippingPlanes = planes; material.clipShadows = clipShadows
        if ((originalPlanes?.length || 0) !== (planes?.length || 0)) material.needsUpdate = true
        const before = new Set(renderer.info.programs || []), renderStarted = performance.now()
        engine.renderer.render(engine.scene, engine.camera)
        const renderDurationMs = performance.now() - renderStarted
        const added = [...(renderer.info.programs || [])].filter(program => !before.has(program))
        if (added.length > LOW_GPU_PROGRAM_BUDGET) recordError(new Error('program-per-task budget exceeded: ' + added.length), variant)
        const programs = []
        for (const program of added) {
          const linkStarted = performance.now()
          try {
            program.getUniforms()
            const result = { cacheKey: program.cacheKey ?? null, linkDurationMs: performance.now() - linkStarted }
            linked.add(program); programs.push(result); diagnostics.programLinks.push(result)
          } catch (error) { recordError(error, variant) }
        }
        warmed.add(variant)
        engine._recordTiming?.('program-prewarm', { scene: sceneName, variant, representativeDrawCount: entry.cost, renderDurationMs, programs })
      } catch (error) { recordError(error, variant) }
      finally {
        object.material = objectMaterial; object.frustumCulled = frustumCulled
        material.clippingPlanes = originalPlanes; material.clipShadows = originalClipShadows
        if ((planes?.length || 0) !== (originalPlanes?.length || 0)) material.needsUpdate = true
        for (const [item, visible] of visibility) item.visible = visible
        renderer.setScissor(scissor.x, scissor.y, scissor.z, scissor.w)
        renderer.setScissorTest(scissorTest)
        renderer.setViewport(viewport.x, viewport.y, viewport.z, viewport.w)
      }
      if (variantIndex + 1 < variantEntries.length) await new Promise(resolve => window.setTimeout(resolve, 0))
    }
  } catch (error) { recordError(error) }
  diagnostics.programWarmupMs = performance.now() - started
  diagnostics.prepareCalls = diagnostics.prepareCalls || 0
  engine._recordTiming?.('fix13e-diagnostic', { scene: sceneName, prepareCalls: diagnostics.prepareCalls, inPlaceUpdates: diagnostics.inPlaceUpdates, programVariantCount: diagnostics.programVariantCount, programCount: linked.size, programWarmupMs: diagnostics.programWarmupMs, programWarmupErrors: diagnostics.programWarmupErrors?.length || 0, targetPreserved: renderer.getRenderTarget?.() === target })
}
function createSceneLoader(engine, root, tasks, { onProgress, onDone } = {}) {
  const staged = tasks.map(task => ({ ...task, build: async () => {
    const started = performance.now(), pending = task.build(), synchronousMs = performance.now() - started
    const object = await pending
    engine._recordTiming?.('task-build', { task: task.name || 'unnamed', duration: Math.round(synchronousMs), elapsedMs: Math.round(performance.now() - started) })
    if (object?.isObject3D && !object.parent && object !== root) root.add(object)
    if (object?.isObject3D && object !== root) engine._applyMountedState([object])
    engine.markActive(100)
    return null
  } }))
  return createProgressiveLoader(root, staged, { onePerFrame: true, deferFirst: true, onProgress, onDone })
}

export default function Levee3D({ levee = {}, hazards = [], defense, onPickHazard }) {
  const engineRef = useRef(null), sceneRootRef = useRef(null), leveeGroupRef = useRef(null), diagnosticsRef = useRef(null), hazardLayerRef = useRef(null), ribbonRef = useRef(null), loaderRef = useRef(null), weatherRef = useRef(null), beaconRef = useRef(null), loaderReadyRef = useRef(false), rainRef = useRef(0), rainFadeUntilRef = useRef(0), lowGpuFrameRef = useRef(null), previousRainRef = useRef(0), themeCleanupRef = useRef(null), tourHostRef = useRef(null)
  const [sceneReady, setSceneReady] = useState(false)
  const [explodeOpen, setExplodeOpen] = useState(false)
  const [view, setView] = useState('all'), [shellAlpha, setShellAlpha] = useState(0.55)
  const [clip, setClip] = useState(28), [level, setLevel] = useState(Number(levee.level ?? levee.baseLv ?? 0))
  const [loadProgress, setLoadProgress] = useState(0)
  const [selectedHazard, setSelectedHazard] = useState('')
  useEffect(() => { setLevel(Number(levee.level ?? levee.baseLv ?? 0)) }, [levee.id, levee.level, levee.baseLv])
  const { state: stormState, hydraulics } = useStormSim()
  const rainIntensity = Number(hydraulics?.rainIntensity ?? stormState?.rainIntensity ?? 0)
  const riverBackwaterM = Number(hydraulics?.flood?.riverBackwaterM ?? stormState?.flood?.riverBackwaterM ?? 0)
  const reservoirInflowMult = Number(hydraulics?.hydro?.reservoirInflowMult ?? stormState?.hydro?.reservoirInflowMult ?? 1)
  const gateOpenSuggest = hydraulics?.hydro?.gateOpenSuggest ?? stormState?.hydro?.gateOpenSuggest
  const gateOpenText = gateOpenSuggest == null ? '' : ` · 建议闸开 ${Number(gateOpenSuggest) <= 1 ? Math.round(Number(gateOpenSuggest) * 100) : Math.round(Number(gateOpenSuggest))}%`
  const beaconVisible = rainIntensity >= 0.4 || !!selectedHazard || ['超警戒', '超保证'].includes(levee.state)
  const beaconVisibleRef = useRef(beaconVisible); beaconVisibleRef.current = beaconVisible
  rainRef.current = rainIntensity
  const levelMin = Number(levee.baseLv ?? Math.min(level, 0)), levelMax = Number(levee.crest ?? Math.max(level + 1, 10))
  const localFloodLevel = THREE.MathUtils.clamp(level + rainIntensity * 3.2, levelMin, levelMax)
  const seepage = useMemo(() => seepageState(levee, localFloodLevel, rainIntensity, riverBackwaterM), [levee, localFloodLevel, rainIntensity, riverBackwaterM])
  const modeledLevel = seepage.riverLevel
  const activeHazard = selectedHazard || (rainIntensity >= 0.6 ? (modeledLevel >= levelMax ? '漫溢' : '管涌') : hazards[0]?.kind || '')
  const visibleHazards = useMemo(() => hazards.filter(h => !h.status || !['closed', '已销号'].includes(h.status)), [hazards])
  const defenseText = typeof defense === 'string' || typeof defense === 'number' ? defense : defense?.status || defense?.name || ''
  const chooseHazard = hazard => { setSelectedHazard(hazard?.kind || ''); onPickHazard?.(hazard) }

  const syncEngine = engine => {
    if (!engine || engineRef.current === engine) return
    engineRef.current = engine
    if (engine.lowGpu) {
      engine.pause('levee-scene-assembly')
    }
    applyLowGpuRenderBudget(engine)
    const sceneRoot = new THREE.Group(), diagnostics = { prepareCalls: 0, inPlaceUpdates: 0, programLinks: [], programWarmupMs: 0 }
    sceneRoot.name = 'levee-scene'; sceneRoot.visible = !engine.lowGpu; engine.root.add(sceneRoot)
    sceneRootRef.current = sceneRoot; diagnosticsRef.current = diagnostics
    const previousHost = window.__tw3dActiveTourHost
    const tourHost = { scene: 'levee', engine, root: sceneRoot, camera: engine.camera, views: VIEWS, goView: key => { if (VIEWS[key]) engine.goView(key) }, getState: () => ({ level: modeledLevel, rainIntensity: rainRef.current, hazards: hazardLayerRef.current }) }
    window.__tw3dActiveTourHost = tourHost; tourHostRef.current = { host: tourHost, previous: previousHost }
    let themeNight = false
    const applyTheme = (event, target = sceneRoot) => {
      const theme = event?.detail?.theme ?? event?.detail?.mode ?? event?.detail ?? engine.getThemeMode?.() ?? document.documentElement.dataset.theme ?? 'day'
      const night = String(theme).toLowerCase().includes('night') || String(theme).toLowerCase().includes('dark')
      themeNight = night
      target.traverse(object => { if (object.name === '堤防日照灯光') { object.children[0].intensity = night ? 0.35 : 2.1; object.children[1].intensity = night ? 0.5 : 1.15 } })
      engine.scene.background?.set?.(night ? 0x040b16 : 0x0b1f38)
      engine.markActive(0)
    }
    sceneRoot.userData.applyLeveeTheme = (target = sceneRoot) => applyTheme(themeNight ? { detail: 'night' } : { detail: 'day' }, target)
    window.addEventListener('sw:twin3d-theme', applyTheme); themeCleanupRef.current = () => window.removeEventListener('sw:twin3d-theme', applyTheme); applyTheme()
    if (engine.lowGpu) {
      const originalPrepareMaterials = engine.prepareMaterials.bind(engine)
      engine.prepareMaterials = (...args) => { diagnostics.prepareCalls++; return originalPrepareMaterials(...args) }
    }
    const tasks = [
      { name: '堤防断面与护岸主体', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; const group = await buildLevee({ id: levee.id, shellAlpha, lowGpu: engine.lowGpu, onBuildSlice: duration => engine._recordTiming?.('task-build', { task: '堤防断面与护岸主体', duration: Math.round(duration) }) }); sceneRoot.userData.applyLeveeTheme?.(group); const normalized = normalizeLowGpuMaterials(group, engine); leveeGroupRef.current = normalized; return normalized } },
      { name: '天气效果', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; const stage = new THREE.Group(); weatherRef.current = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [100, 90], height: 36, count: engine.lowGpu ? 36 : 340 }); weatherRef.current?.group?.removeFromParent(); if (weatherRef.current?.group) stage.add(weatherRef.current.group); weatherRef.current?.update?.(performance.now() / 1000, 0, rainRef.current); return normalizeLowGpuMaterials(stage, engine) } },
      { name: '险情标记与渗流流线', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; const stage = new THREE.Group(); const layer = buildHazards({ levee, hazards: visibleHazards, activeKind: activeHazard, level: localFloodLevel, rainIntensity, riverBackwaterM, lowGpu: engine.lowGpu }); hazardLayerRef.current = layer; stage.add(layer); const ribbon = WaterEffects.createFlowRibbon([[-32, modeledLevel, -9], [32, modeledLevel, -9]], { width: 0.2, color: 0x42d8ff, arrowColor: 0xe0f8ff, speed: 0.3 }); ribbonRef.current = ribbon; stage.add(ribbon.mesh); const beacon = WaterEffects.createBeaconRing({ radius: 2.6, height: 18, color: 0xff4b58 }); beacon.group.position.set(11, 0, 10.2); stage.add(beacon.group); beacon.group.visible = beaconVisibleRef.current; beaconRef.current = beacon; return normalizeLowGpuMaterials(stage, engine) } },
    ]
    loaderReadyRef.current = false
    if (engine.lowGpu) {
      loaderRef.current = createSceneLoader(engine, sceneRoot, tasks, { onProgress: setLoadProgress, onDone: () => {
        void (async () => {
          if (engine.disposed) return
          try {
            await prepareLowGpuProgramVariants(engine, sceneRoot, diagnostics, 'levee')
          } catch (error) { engine._recordTiming?.('program-prewarm-error', { scene: 'levee', message: String(error?.message || error) }) }
          finally { if (!engine.disposed) { sceneRoot.visible = true; engine.resume('levee-scene-assembly'); engine.markActive(100); loaderReadyRef.current = true; setLoadProgress(1); setSceneReady(true); engine._recordTiming?.('fix13g-levee-before-first-frame', { objectCount: sceneRoot.children.length, programCount: engine.renderer.info?.programs?.length || 0 }) } }
        })()
      } }).start()
    } else {
      loaderRef.current = engine.mountProgressive(tasks, { root: sceneRoot, onePerFrame: true, onProgress: setLoadProgress, onDone: () => { loaderReadyRef.current = true; setLoadProgress(1); setSceneReady(true) } })
    }
    const tickState = { lastAt: null }
    engine.setTick((t, dt) => {
      const now = performance.now(), time = engine.lowGpu ? now / 1000 : t
      const frameDt = engine.lowGpu ? Math.min(0.15, tickState.lastAt == null ? dt : Math.max(0, (now - tickState.lastAt) / 1000)) : dt
      tickState.lastAt = now
      const rain = rainRef.current
      if (beaconRef.current) beaconRef.current.group.visible = beaconVisibleRef.current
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
    if (!layer) return
    layer.userData.updateState?.({ levee, hazards: visibleHazards, activeKind: activeHazard, level: localFloodLevel, rainIntensity, riverBackwaterM })
    const diagnostics = diagnosticsRef.current
    if (diagnostics) diagnostics.inPlaceUpdates++
    engine._recordTiming?.('fix13d-diagnostic', { scene: 'levee', prepareCalls: diagnostics?.prepareCalls ?? 0, inPlaceUpdates: diagnostics?.inPlaceUpdates ?? 0 })
    engine.markActive(0)
  }, [sceneReady, levee, visibleHazards, activeHazard, level, rainIntensity, riverBackwaterM, levelMin, levelMax])
  useEffect(() => {
    if (beaconRef.current) beaconRef.current.group.visible = beaconVisible
    engineRef.current?.markActive(0)
  }, [beaconVisible, sceneReady, loadProgress])
  useEffect(() => { engineRef.current?.setShellOpacity(shellAlpha) }, [shellAlpha, sceneReady])
  useEffect(() => { engineRef.current?.setClipX(clip >= 28 ? null : clip) }, [clip, sceneReady])
  useEffect(() => { if (view) engineRef.current?.goView(view) }, [view])
  useEffect(() => {
    if (previousRainRef.current > 0.002 && rainIntensity <= 0.002) rainFadeUntilRef.current = performance.now() + 900
    previousRainRef.current = rainIntensity
    engineRef.current?.markActive(0)
  }, [rainIntensity])
  useEffect(() => () => {
    loaderRef.current?.cancel(); loaderRef.current = null
    themeCleanupRef.current?.(); themeCleanupRef.current = null
    if (window.__tw3dActiveTourHost === tourHostRef.current?.host) window.__tw3dActiveTourHost = tourHostRef.current.previous
    tourHostRef.current = null
    weatherRef.current?.group?.traverse(object => object.userData.__lowGpuSourceGeometry?.dispose())
    weatherRef.current?.dispose?.(); weatherRef.current = null
    ribbonRef.current?.dispose?.(); ribbonRef.current = null
    beaconRef.current?.dispose?.(); beaconRef.current = null
    if (lowGpuFrameRef.current != null) window.clearTimeout(lowGpuFrameRef.current); lowGpuFrameRef.current = null
    loaderReadyRef.current = false
    const engine = engineRef.current; engineRef.current = null
    diagnosticsRef.current?.warmupMaterials?.forEach(material => material.dispose())
    sceneRootRef.current?.removeFromParent(); sceneRootRef.current = null; leveeGroupRef.current = null; diagnosticsRef.current = null; hazardLayerRef.current = null
    engine?.root?.traverse(object => object.userData.__lowGpuSourceMaterials?.forEach(material => material.dispose()))
    for (const material of new Set(engine?.__leveeLowGpuVariants?.values?.() || [])) material.dispose()
    engine?.__leveeLowGpuMaterials?.clear?.()
    engine?.__leveeLowGpuVariants?.clear?.()
    engine?.__leveeLowGpuWhiteTexture?.dispose?.()
    if (engine && !engine.disposed) engine.dispose()
  }, [])

  const explodeTarget = useMemo(() => (
    sceneReady && leveeGroupRef.current
      ? { object: leveeGroupRef.current, key: 'levee', title: (levee.name || '复式防洪堤防') + '断面结构' }
      : { key: 'levee', title: (levee.name || '复式防洪堤防') + '断面结构' }
  ), [sceneReady, levee.name])

  const extraTools = <div className="lv3-tools">
    <label><span>堤身透明度 <b>{Math.round(shellAlpha * 100)}%</b></span><input aria-label="堤身透明度" type="range" min="0.08" max="1" step="0.01" value={shellAlpha} onChange={e => setShellAlpha(+e.target.value)} /></label>
    <label><span>本地只读水位推演 <b>{level.toFixed(2)} m</b></span><input aria-label="本地只读水位推演" type="range" min={levelMin} max={levelMax} step="0.05" value={THREE.MathUtils.clamp(level, levelMin, levelMax)} onChange={e => setLevel(+e.target.value)} /></label>
    <div className="lv3-risk"><span>险情预览</span>{['管涌', '滑坡', '漫溢'].map(kind => {
      const hazard = visibleHazards.find(h => h.kind === kind)
      return <button type="button" key={kind} className={(activeHazard === kind ? 'active ' : '') + (hazard ? 'has-risk' : '')} onClick={() => chooseHazard(hazard || { kind, preview: true })}>{kind}<i>{hazard ? hazard.grade || '未销号' : '演示'}</i></button>
    })}<ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '堤身断面拆解'} onClick={() => setExplodeOpen(v => !v)} /></div>
  </div>
  const overlay = <div className="lv3-overlay">
    <header className="lv3-header"><div><span>水利堤防 · 三维孪生</span><strong>{levee.name || '复式断面堤防'}</strong><small>{levee.river || '外江河道'} · {levee.grade || '堤防'} · {levee.lengthKm ?? 0} km</small></div><span className="lv3-live"><i />实时态势</span></header>
    <div className="lv3-level"><span>外江推演水位</span><b>{modeledLevel.toFixed(2)} m</b><small>警戒 {Number(levee.warn ?? 0).toFixed(2)} · 保证 {Number(levee.guard ?? 0).toFixed(2)}</small></div>
    <div className="lv3-seepage-readings" data-blockers="" aria-live="polite" style={{ '--seepage-hue': 194 * (1 - seepage.risk) }}>
      <b>浸润线 · 渗压管水头</b><small>蓝 → 黄 → 红 · 外河涨水同步抬升</small>
      <div>{seepage.readings.map(reading => <span key={reading.id}><i style={{ height: Math.max(2, reading.height / 6.3 * 40) }} /><strong>{reading.id}</strong><em>{reading.head.toFixed(2)} m</em></span>)}</div>
      <footer style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6, marginTop: 4 }}>
        <small>断面与读数为本地渗流推演值</small>
        <ModelBreakdownTrigger compact active={explodeOpen} label={explodeOpen ? '收起拆解' : '堤身断面拆解'} onClick={() => setExplodeOpen(v => !v)} />
      </footer>
    </div>
    {defenseText && <div className="lv3-defense">{defenseText}</div>}
  </div>

  return <section className="lv3-shell" aria-label={levee.name || '堤防三维孪生'}>
    <TwinCanvas introScene="levee" explodeScene="levee" explodeTarget={explodeTarget} explodeOpen={explodeOpen} onExplodeOpenChange={setExplodeOpen} className="lv3-stage" engineOpts={{ fov: 42, near: 0.2, far: 500, background: 0x0b1f38, clipping: true }} views={VIEWS} activeView={view} onView={setView} shellAlpha={shellAlpha} clipRange={{ min: -28, max: 28, step: 1 }} clipValue={clip >= 28 ? null : clip} onClipChange={setClip} clipLabel="X 轴剖切" clipAxis="x" extraTools={extraTools} loadProgress={loadProgress} onEngineReady={syncEngine}>{overlay}</TwinCanvas>
    <div className="lv3-storm"><StormSimBar scope="levee" compact /><span>外河顶托 {riverBackwaterM.toFixed(2)} m · 入库 {reservoirInflowMult.toFixed(2)}×{gateOpenText}</span><span>本地暴雨溃堤渗流推演，不控制现场工程</span></div>
  </section>
}
