import React, { useCallback, useEffect, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader.js'
import './dispatch3d.css'

const EMPTY = []
const MODES = [
  { id: 'dry', name: '晴天基准', flow: 0.6, fill: 0, river: -1.8 },
  { id: 'storm', name: '暴雨削峰', flow: 1.5, fill: 0.32, river: -1.1 },
  { id: 'transfer', name: '厂间转输', flow: 1, fill: 0.12, river: -1.8 },
  { id: 'backwater', name: '河道顶托', flow: -0.35, fill: 0.24, river: -0.25 },
]
const keyOf = p => String(p?.id ?? '')
const value = (v, unit = '') => v == null ? '暂无' : Number(v).toFixed(1) + unit
const escape = text => String(text ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[char]))
const loadColor = load => load == null ? P.offline : load >= 100 ? P.fault : load >= 90 ? P.orange : load >= 75 ? P.idle : P.run
const clamp = THREE.MathUtils.clamp
const rowX = (i, n) => n > 1 ? -8 + 16 * i / (n - 1) : 0
const LOW_GPU_FRAME_MS = 1000 / 12
const LOW_GPU_PROGRAM_BUDGET = 1
const yieldLowGpuTask = engine => engine.lowGpu ? new Promise(resolve => window.setTimeout(resolve, 0)) : Promise.resolve()

function lowGpuWhiteTexture(engine) {
  if (engine.__dispatchLowGpuWhiteTexture) return engine.__dispatchLowGpuWhiteTexture
  const texture = new THREE.DataTexture(new Uint8Array([255, 255, 255, 255]), 1, 1, THREE.RGBAFormat)
  texture.colorSpace = THREE.SRGBColorSpace; texture.needsUpdate = true; texture.userData.__lowGpuShared = true
  engine.__dispatchLowGpuWhiteTexture = texture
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
  const cache = engine.__dispatchLowGpuMaterials ||= new Map()
  const variants = engine.__dispatchLowGpuVariants ||= new Map()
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
    const additions = object?.isObject3D && object !== root ? [object] : []
    if (additions.length) engine._applyMountedState(additions)
    engine.markActive(100)
    return null
  } }))
  return createProgressiveLoader(root, staged, { onePerFrame: true, deferFirst: true, onProgress, onDone })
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

function applyLowGpuRenderBudget(engine, maxPixels = 900_000) {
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

function plantHeight(load) { return load == null ? 0.16 : Math.max(0.03, clamp(load, 0, 200) / 100 * 3) }
function buildNode(item, kind, x, z) {
  const group = new THREE.Group()
  group.position.set(x, 0, z)
  group.userData.__pickMeta = { ...item, kind }
  const pb = new PartBuilder(), ownedMaterials = []
  let liquid = null, ratio = null, bottom = -4, depth = 3.2
  let metricMaterial = null, metricMesh = null
  if (kind === 'plant') {
    // 缺负荷只画灰色基座，不补造业务负荷。
    const height = plantHeight(item.load)
    const color = loadColor(item.load)
    const material = new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: 0.16, roughness: 0.48 })
    ownedMaterials.push(material); metricMaterial = material
    pb.box(2, 0.18, 1.6, 0, 0, 0, M.concrete)
    pb.box(1.45, height, 1.05, 0, 0.18, 0, material)
    pb.box(0.35, 0.6, 0.4, -0.8, 0.18, 0.5, M.blue)
    group.userData.labelY = height + 0.45
  } else if (kind === 'pump' || kind === 'storage') {
    const width = kind === 'storage' ? 2.4 : 1.7
    pb.box(width, 0.16, 1.5, 0, bottom - 0.16, 0, M.concrete)
    // 开口透视舱：后壁与侧壁可见，前壁透视，以看清地下水位。
    pb.box(width, depth, 0.12, 0, bottom, -0.75, M.glassTint)
    for (const side of [-1, 1]) pb.box(0.12, depth, 1.5, side * width / 2, bottom, 0, M.glass)
    if (kind === 'pump') {
      pb.box(0.7, 0.45, 0.8, 0, 0, -0.4, M.graphite)
      pb.cyl(0.23, 0.65, 0, 0.65, -0.4, M.blue)
      // 接口液位按 m 展示；仅将湿井深度映射到剖面范围。
      ratio = item.level == null ? null : clamp(item.level / depth, 0, 1)
    } else {
      ratio = item.rate == null ? null : clamp(1 - item.rate / 100, 0, 1)
    }
    liquid = new THREE.Mesh(new THREE.BoxGeometry(width - 0.25, 1, 1.18), new THREE.MeshStandardMaterial({ color: ratio == null ? P.offline : P.clarified, opacity: 0.72, transparent: true, depthWrite: false }))
    group.add(liquid)
    group.userData.labelY = kind === 'pump' ? 1.25 : -0.5
  } else {
    pb.box(1.2, 0.2, 1, 0, -0.9, 0, M.concrete)
    pb.cyl(0.26, 0.9, 0, -0.65, 0, M.orange, 16, Math.PI / 2)
    group.userData.labelY = 0.25
  }
  const metricPartIndex = metricMaterial ? [...pb.parts.keys()].indexOf(metricMaterial) : -1
  const builtMeshes = pb.build(group)
  if (metricPartIndex >= 0) metricMesh = builtMeshes[metricPartIndex]
  ownedMaterials.forEach(material => material.dispose())
  const halo = new THREE.Mesh(new THREE.RingGeometry(1.3, 1.42, 40), new THREE.MeshBasicMaterial({ color: P.sel, side: THREE.DoubleSide, depthTest: false }))
  halo.rotation.x = -Math.PI / 2; halo.position.y = kind === 'plant' || kind === 'pump' ? 0.2 : -0.65
  halo.userData.noPick = true; halo.visible = false; group.add(halo)
  const initialPlantHeight = kind === 'plant' ? plantHeight(item.load) : null
  return { item, kind, group, halo, liquid, ratio, bottom, depth, metricMesh, metricSourceMaterial: metricMesh?.material, plantHeight: initialPlantHeight, plantBaseHeight: initialPlantHeight, plantPositions: metricMesh ? Float32Array.from(metricMesh.geometry.attributes.position.array) : null, liquidSourceMaterial: liquid?.material }
}

export default function DispatchSandtable3D({ plants = EMPTY, pumps = EMPTY, storages = EMPTY, csos = EMPTY, selected = null, onSelect, onClose }) {
  const [modeId, setModeId] = useState('dry')
  const live = useRef(null), runtime = useRef(null)
  live.current = { selected, onSelect, mode: MODES.find(m => m.id === modeId) || MODES[0], records: [['plant', plants, -1.6], ['pump', pumps, 4.2], ['storage', storages, 1.15], ['cso', csos, -5.2]] }
  const onReady = useCallback(engine => {
    if (engine.lowGpu) {
      engine.pause('dispatch-scene-assembly')
    }
    applyLowGpuRenderBudget(engine)
    const sceneRoot = new THREE.Group(), diagnostics = { prepareCalls: 0, inPlaceUpdates: 0, programLinks: [], programWarmupMs: 0 }
    sceneRoot.name = 'dispatch-sandtable-scene'; sceneRoot.visible = !engine.lowGpu; engine.root.add(sceneRoot)
    if (engine.lowGpu) {
      const originalPrepareMaterials = engine.prepareMaterials.bind(engine)
      engine.prepareMaterials = (...args) => { diagnostics.prepareCalls++; return originalPrepareMaterials(...args) }
    }
    const effects = [], pipes = [], nodes = [], transfers = []
    let river = null, loader = null
    const addEffect = (effect, parent = sceneRoot) => {
      const object = effect.mesh || effect.points || effect.group
      object.traverse(o => { o.userData.noPick = true })
      normalizeLowGpuMaterials(object, engine)
      parent.add(object); effects.push({ effect, object }); return effect
    }
    const addPipe = (points, opts = {}) => {
      const pipe = addEffect(WaterEffects.createFlowPipe(points, { radius: 0.12, color: P.lineWater, arrowColor: P.lineWaterArrow, ...opts }))
      pipes.push(pipe); return pipe
    }
    const records = live.current.records
    const recordItems = records.flatMap(([kind, list, z]) => list.map((item, i) => ({ kind, item, x: rowX(i, list.length), z })))
    const nodeById = new Map()
    const metricText = node => node.kind === 'plant' ? '负荷 ' + value(node.item.load, '%') : node.kind === 'pump' ? '前池 ' + value(node.item.level, 'm') : node.kind === 'storage' ? '可用容积 ' + value(node.item.rate, '%') : node.item.overflowing == null ? '溢流状态暂无' : node.item.overflowing ? '实时溢流中' : '实时未溢流'
    const updateNode = (node, item) => {
      node.item = item
      node.group.visible = true
      node.group.userData.__pickMeta = { ...item, kind: node.kind }
      if (node.kind === 'plant' && node.metricMesh && node.plantPositions) {
        const nextHeight = plantHeight(item.load)
        if (nextHeight !== node.plantHeight) {
          const positions = node.metricMesh.geometry.attributes.position, ratio = nextHeight / Math.max(0.03, node.plantBaseHeight)
          for (let i = 0; i < positions.count; i++) positions.setY(i, 0.18 + (node.plantPositions[i * 3 + 1] - 0.18) * ratio)
          positions.needsUpdate = true; node.metricMesh.geometry.computeBoundingBox(); node.metricMesh.geometry.computeBoundingSphere()
          node.plantHeight = nextHeight
          node.group.userData.labelY = nextHeight + 0.45
        }
        const color = loadColor(item.load)
        if (node.metricColor !== color) { node.metricSourceMaterial.color.set(color); node.metricSourceMaterial.emissive.set(color); node.metricColor = color }
      }
      const nextRatio = node.kind === 'pump' ? (item.level == null ? null : clamp(item.level / node.depth, 0, 1)) : node.kind === 'storage' ? (item.rate == null ? null : clamp(1 - item.rate / 100, 0, 1)) : node.ratio
      if (nextRatio !== node.ratio) {
        node.ratio = nextRatio
        if (node.liquidSourceMaterial) node.liquidSourceMaterial.color.set(nextRatio == null ? P.offline : P.clarified)
      }
      const labelHtml = escape(item.short || item.name || node.kind) + '<br>' + escape(metricText(node))
      if (node.label.html !== labelHtml) node.label.html = labelHtml
      if (node.label.anchor.y !== node.group.userData.labelY) node.label.anchor.y = node.group.userData.labelY
    }
    const nodeTasks = records.flatMap(([kind, list, z]) => list.map((item, i) => ({ name: kind + '节点', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const node = buildNode(item, kind, rowX(i, list.length), z)
      node.label = { id: kind + ':' + keyOf(item), html: escape(item.short || item.name || kind) + '<br>' + escape(metricText(node)), anchor: node.group.position.clone().add(new THREE.Vector3(0, node.group.userData.labelY, 0)), priority: 2, onClick: () => live.current.onSelect?.({ ...node.item, kind }) }
      if (kind === 'cso') {
        const spray = addEffect(WaterEffects.createSprayJet({ count: engine.lowGpu ? 24 : 72, origin: [0, -0.7, -0.5], dir: [0, 0.12, -1], speed: 2.1, spread: 0.25, width: 0.8 }), node.group)
        const beacon = addEffect(WaterEffects.createBeaconRing({ radius: 0.8, height: 2.6, color: P.fault }), node.group)
        beacon.group.position.y = -0.5
        node.overflow = { spray, beacon }
      }
      normalizeLowGpuMaterials(node.group, engine)
      nodes.push(node); nodeById.set(kind + ':' + keyOf(item), node)
      return node.group
    } })))
    const tasks = [{ name: '场景底座', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const base = new THREE.Group(), pb = new PartBuilder()
      pb.box(21, 0.3, 18, 0, -4.5, 0, M.graphite)
      pb.build(base); normalizeLowGpuMaterials(base, engine); return base
    } }, { name: '厂区渠道', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const base = new THREE.Group(), pb = new PartBuilder()
      pb.box(20, 0.12, 2.2, 0, -0.12, -1.6, M.concreteDark)
      pb.box(20, 0.12, 1.8, 0, -0.12, 4.2, M.concreteDark)
      pb.box(20, 0.16, 2.8, 0, -2.5, -7.1, M.concreteDark)
      pb.build(base)
      normalizeLowGpuMaterials(base, engine); return base
    } }, { name: '河面', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const surface = new THREE.Group()
      river = WaterEffects.createWaterSurface({ width: 20, depth: 2.8, color: P.clarified, waveAmp: 0.06, segX: 24, segZ: 8 })
      river.mesh.position.set(0, -1.8, -7.1); addEffect(river, surface)
      return surface
    } }, ...nodeTasks]
    const networkNodes = recordItems.filter(({ kind }) => kind === 'pump' || kind === 'storage')
    tasks.push({ name: '截流干管', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; const pipe = addPipe([[-9, -3.6, 4.9], [-3, -3.45, 4.9], [3, -3.3, 4.9], [9, -3.15, 4.9]], { radius: 0.2 }); const group = pipe.mesh; group.removeFromParent(); normalizeLowGpuMaterials(group, engine); return group } })
    for (const item of networkNodes) tasks.push({ name: '厂站连接支管', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const node = nodeById.get(item.kind + ':' + keyOf(item.item))
      const plant = node && nodeById.get('plant:' + String(node.item.plantId ?? ''))
      if (!node || !plant) return null
      const pipe = addPipe([[node.group.position.x, -2.5, node.group.position.z], [node.group.position.x, -1.2, 0], [plant.group.position.x, 0.2, -1.6]])
      node.linkPipe = pipe
      return pipe.mesh
    } })
    const initialPlants = records.find(([kind]) => kind === 'plant')?.[1] || EMPTY
    for (let index = 1; index < initialPlants.length; index++) tasks.push({ name: '厂间转输流线', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const plantNodes = nodes.filter(node => node.kind === 'plant'), a = plantNodes[index - 1]?.group.position, b = plantNodes[index]?.group.position
      if (!a || !b) return null
      const ribbon = addEffect(WaterEffects.createFlowRibbon([[a.x, 3.4, a.z], [(a.x + b.x) / 2, 5, -2.3], [b.x, 3.4, b.z]], { width: 0.28, speed: 1 }))
      transfers.push(ribbon)
      return ribbon.mesh
    } })
    tasks.push({ name: '标签与相机', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      engine.camera.position.set(20, 16, 24); engine.controls.target.set(0, -0.5, -0.5); engine.controls.update()
      engine.controls.minDistance = 8; engine.controls.maxDistance = 70
      return null
    } })
    const refreshLabels = (flyToPicked = false) => {
      const visible = nodes.filter(node => node.group.visible)
      const defaultLabels = [visible.find(node => node.kind === 'plant'), ...visible.filter(node => node.kind !== 'plant').slice(0, 4)].filter(node => node?.label).map(node => node.label)
      const picked = nodes.find(node => node.kind === live.current.selected?.kind && keyOf(node.item) === keyOf(live.current.selected))
      const labels = [...defaultLabels]
      if (picked?.group.visible && picked?.label && !labels.some(label => label.id === picked.label.id)) labels.push(picked.label)
      engine.setLabels(labels)
      if (runtime.current) runtime.current.defaultLabels = defaultLabels
      if (flyToPicked && picked?.group.visible) { const target = picked.group.position.clone(); engine.flyTo(target.clone().add(new THREE.Vector3(9, 8, 12)), target, 0.6) }
    }
    const syncData = currentRecords => {
      diagnostics.inPlaceUpdates++
      const present = new Set()
      for (const [kind, list] of currentRecords) for (const item of list) {
        const id = kind + ':' + keyOf(item), node = nodeById.get(id)
        if (!node) continue
        present.add(id); updateNode(node, item)
      }
      for (const node of nodes) node.group.visible = present.has(node.kind + ':' + keyOf(node.item))
      for (const node of nodes) if (node.linkPipe) {
        const plant = nodeById.get('plant:' + String(node.item.plantId ?? ''))
        node.linkPipe.mesh.visible = node.group.visible && !!plant?.group.visible
      }
      refreshLabels(false)
      engine._recordTiming?.('fix13d-diagnostic', { scene: 'dispatch', prepareCalls: diagnostics.prepareCalls, inPlaceUpdates: diagnostics.inPlaceUpdates, nodeCount: nodes.length })
    }
    engine.camera.position.set(20, 16, 24); engine.controls.target.set(0, -0.5, -0.5); engine.controls.update()
    engine.controls.minDistance = 8; engine.controls.maxDistance = 70
    engine.options.onSelect = data => { if (data) live.current.onSelect?.(data) }
    runtime.current = { engine, nodes, nodeById, defaultLabels: [], lowGpuFrame: null, lastTickAt: null, syncData, diagnostics }
    engine.setTick((t, dt) => {
      const { mode, selected: picked } = live.current
      const now = performance.now(), time = engine.lowGpu ? now / 1000 : t
      const frameDt = engine.lowGpu ? Math.min(0.15, runtime.current.lastTickAt == null ? dt : Math.max(0, (now - runtime.current.lastTickAt) / 1000)) : dt
      runtime.current.lastTickAt = now
      river?.update(time); if (river) river.setLevel(THREE.MathUtils.damp(river.mesh.position.y, mode.river, 3, frameDt))
      pipes.forEach(pipe => pipe.update(frameDt * mode.flow))
      transfers.forEach(ribbon => { ribbon.mesh.visible = mode.id === 'transfer'; if (ribbon.mesh.visible) ribbon.update(frameDt) })
      nodes.forEach(node => {
        node.halo.visible = picked?.kind === node.kind && keyOf(picked) === keyOf(node.item)
        if (node.liquid) {
          const ratio = node.ratio == null ? 0.01 : clamp(node.ratio + mode.fill, 0.01, 0.97)
          const height = node.depth * ratio
          node.liquid.scale.y = THREE.MathUtils.damp(node.liquid.scale.y, height, 3, frameDt)
          node.liquid.position.y = node.bottom + node.liquid.scale.y / 2
        }
        if (node.overflow) {
          const active = node.item.overflowing === true || mode.id === 'storm' || mode.id === 'backwater'
          node.overflow.spray.points.visible = active; node.overflow.beacon.group.visible = active
          node.overflow.spray.update(frameDt, active ? 1 : 0); node.overflow.beacon.update(time, active)
        }
      })
      const evolving = mode.id !== 'dry' || nodes.some(node => node.item.overflowing === true)
      if (engine.lowGpu && evolving && runtime.current.lowGpuFrame == null) {
        runtime.current.lowGpuFrame = window.setTimeout(() => {
          if (runtime.current?.engine === engine) runtime.current.lowGpuFrame = null
          engine.markActive(0)
        }, LOW_GPU_FRAME_MS)
      }
      return false
    }, { continuous: !engine.lowGpu })
    if (engine.lowGpu) {
      loader = createSceneLoader(engine, sceneRoot, tasks, { onDone: async () => {
        if (engine.disposed) return
        syncData(live.current.records)
        try {
          await prepareLowGpuProgramVariants(engine, sceneRoot, diagnostics, 'dispatch')
        } catch (error) { engine._recordTiming?.('program-prewarm-error', { scene: 'dispatch', message: String(error?.message || error) }) }
        finally { if (!engine.disposed) { sceneRoot.visible = true; engine.resume('dispatch-scene-assembly'); engine.markActive(100); engine._recordTiming?.('fix13g-dispatch-before-first-frame', { nodeCount: nodes.length, programCount: engine.renderer.info?.programs?.length || 0 }) } }
      } }).start()
    } else {
      loader = engine.mountProgressive(tasks, { onePerFrame: true, root: sceneRoot, onDone: () => syncData(live.current.records) })
    }
    // TwinCanvas 管理引擎生命周期；独立水效先移除并释放，避免重复释放纹理。
    const dispose = engine.dispose.bind(engine)
    engine.dispose = () => {
      if (engine.disposed) return
      loader?.cancel()
      if (runtime.current?.lowGpuFrame != null) window.clearTimeout(runtime.current.lowGpuFrame)
      engine.setTick(null)
      effects.forEach(({ effect, object }) => {
        object.traverse(child => {
          child.userData.__lowGpuSourceGeometry?.dispose()
          child.userData.__lowGpuSourceMaterials?.forEach(material => material.dispose())
        })
        object.removeFromParent(); effect.dispose()
      })
      engine.root.traverse(child => child.userData.__lowGpuSourceMaterials?.forEach(material => material.dispose()))
      for (const material of new Set(engine.__dispatchLowGpuVariants?.values?.() || [])) material.dispose()
      engine.__dispatchLowGpuMaterials?.clear?.(); engine.__dispatchLowGpuVariants?.clear?.()
      engine.__dispatchLowGpuWhiteTexture?.dispose?.()
      if (runtime.current?.engine === engine) runtime.current = null
      dispose()
      engine.renderer.forceContextLoss()
    }
    engine.refreshShadow()
  }, [])
  useEffect(() => {
    const current = runtime.current
    if (!current) return
    if (modeId === 'dry' && current.lowGpuFrame != null) { window.clearTimeout(current.lowGpuFrame); current.lowGpuFrame = null }
    current.engine.markActive(0)
  }, [modeId])
  useEffect(() => { runtime.current?.syncData(live.current.records) }, [plants, pumps, storages, csos])
  useEffect(() => {
    const current = runtime.current
    if (!current) return
    current.syncData(live.current.records)
    const node = current.nodes.find(n => n.kind === selected?.kind && n.group.visible && keyOf(n.item) === keyOf(selected))
    const labels = [...current.defaultLabels]
    if (node?.label && !labels.some(label => label.id === node.label.id)) labels.push(node.label)
    current.engine.setLabels(labels)
    if (!node) return
    const target = node.group.position.clone()
    current.engine.flyTo(target.clone().add(new THREE.Vector3(9, 8, 12)), target, 0.6)
  }, [selected])
  const total = plants.length + pumps.length + storages.length + csos.length
  return <div className="drh3d-stage">
    <TwinCanvas introScene="dispatch" className="drh3d-canvas" engineOpts={{ background: P.bg, clipping: false, shadowRadius: 24 }} onEngineReady={onReady}
      extraTools={<div className="drh3d-controls"><span>本地推演工况</span>{MODES.map(mode => <button key={mode.id} type="button" aria-pressed={modeId === mode.id} className={modeId === mode.id ? 'is-active' : ''} onClick={() => setModeId(mode.id)}>{mode.name}</button>)}{onClose && <button type="button" onClick={onClose}>返回 GIS</button>}</div>}
      legend={<><div>地面厂负荷 → 地下提升湿井 / 调蓄舱 → CSO → 受纳河道</div><div>高程为相对地面剖面示意，厂属连线为关系示意；缺测显示暂无</div><div>柱高 / 色阶：实时厂负荷；蓝舱：占用水量；空舱：可用容积</div><div>工况水位、倒流及 CSO 光效为本地推演；标牌保留实时值</div>{!total && <div>暂无厂站池口数据</div>}</>} />
    <div className="drh3d-readonly">本地只读高程联调推演，不直接下发自控</div>
    <div className="drh3d-selected">当前选中：{selected?.name || '无'} · {plants.length} 厂 / {pumps.length} 站 / {storages.length} 池 / {csos.length} 排口</div>
  </div>
}
