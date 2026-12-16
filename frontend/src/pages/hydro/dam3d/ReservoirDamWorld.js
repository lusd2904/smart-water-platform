import * as THREE from 'three'
import { TwinEngine, WaterEffects } from '../../../components/twin3d'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader.js'
import { P, C, rgba } from '../../wwtp/twin3d/core/palette.js'

const reservoirModuleEvaluationStartedAt = performance.now()
function recordReservoirModulePhase(type, time = performance.now()) {
  if (typeof window === 'undefined' || new URLSearchParams(window.location.search).get('debug3d') !== '1') return
  window.__tw3dPendingStartupEvents ||= []
  window.__tw3dPendingStartupEvents.push({ type, time })
}
recordReservoirModulePhase('fix13h-reservoir-module-eval-start', reservoirModuleEvaluationStartedAt)

const modules = import.meta.glob('./models/*.js')
const releaseModel = group => {
  const geometries = new Set(), materials = new Set(), textures = new Set()
  group?.traverse(object => {
    if (object.geometry) geometries.add(object.geometry)
    if (object.userData.__lowGpuSourceGeometry) geometries.add(object.userData.__lowGpuSourceGeometry)
    for (const material of [object.material, object.userData.__lowGpuSourceMaterials].flat(2)) if (material && !material.userData?.__lowGpuSharedMaterial) materials.add(material)
  })
  for (const material of materials) { for (const value of Object.values(material)) if (value?.isTexture && !value.userData?.__lowGpuShared) textures.add(value); material.dispose() }
  geometries.forEach(geometry => geometry.dispose()); textures.forEach(texture => texture.dispose())
}
const MODEL_IDS = ['hyd_terrain_lake', 'hyd_dam_spillway', 'hyd_gate_discharge']
const clamp = (v, min, max) => Math.min(max, Math.max(min, Number.isFinite(+v) ? +v : min))
const n = (v, fallback = 0) => v != null && v !== '' && Number.isFinite(+v) ? +v : fallback
const esc = value => String(value ?? '').replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;').replaceAll("'", '&#39;')
const LOW_GPU_FRAME_MS = 1000 / 12

export const RESERVOIR_VIEWS = Object.freeze({
  all: { name: '枢纽全景', position: new THREE.Vector3(150, 105, 165), target: new THREE.Vector3(0, 5, 0) },
  reset: { name: '复位视角', position: new THREE.Vector3(150, 105, 165), target: new THREE.Vector3(0, 5, 0) },
  spillway: { name: '溢洪道闸门', position: new THREE.Vector3(54, 38, 42), target: new THREE.Vector3(0, 9, 0) },
  sensors: { name: '大坝测点', position: new THREE.Vector3(27, 21, 31), target: new THREE.Vector3(-2, 10, 0) },
  stilling: { name: '消力池泄洪', position: new THREE.Vector3(88, 28, 34), target: new THREE.Vector3(21, 3, 0) },
  corridor: { name: '大坝X光廊道', position: new THREE.Vector3(48, 19, 52), target: new THREE.Vector3(0, 8, 0) },
  basin: { name: '库区鸟瞰', position: new THREE.Vector3(-88, 96, 42), target: new THREE.Vector3(-27, 8, 0) },
})

function numberFor(mapping, name) {
  return Object.keys(mapping || {}).find(key => key.endsWith('/' + name + '.js'))
}

// 模型文件尚未生成或单个模型构建失败时，保留该工段的本地可视几何。
const LOW_GPU_PROGRAM_BUDGET = 1
const yieldLowGpuTask = engine => engine.lowGpu ? new Promise(resolve => window.setTimeout(resolve, 0)) : Promise.resolve()

function lowGpuMaterial(source, engine, shell = false, encodeColor = true) {
  const map = source?.map || source?.emissiveMap || null
  if (map) map.colorSpace = THREE.SRGBColorSpace
  const sourceColor = source?.color?.isColor ? source.color : new THREE.Color(source?.color ?? 0xffffff)
  const color = encodeColor ? new THREE.Color(0xffffff) : sourceColor
  const emissive = source?.emissive?.isColor ? source.emissive : new THREE.Color(source?.emissive ?? 0x000000)
  const emissiveIntensity = source?.emissiveIntensity ?? 1
  const opacity = shell ? 1 : source?.opacity ?? 1
  const transparent = source?.transparent ?? false
  const depthWrite = shell ? true : source?.depthWrite ?? true
  const sideKey = source?.side ?? THREE.FrontSide, side = THREE.DoubleSide
  const key = [sourceColor.getHex(), emissive.getHex(), emissiveIntensity, opacity, transparent, depthWrite, sideKey, map?.uuid || ''].join('|')
  const variantKey = [encodeColor ? 'vertex-tint' : sourceColor.getHex(), emissive.getHex(), emissiveIntensity, opacity, transparent, depthWrite, shell, map?.uuid || ''].join('|')
  const cache = engine.__reservoirLowGpuMaterials ||= new Map()
  const variants = engine.__reservoirLowGpuVariants ||= new Map()
  if (!cache.has(key)) {
    let material = variants.get(variantKey)
    if (!material) {
      // Three r160 otherwise links back/front programs in one transparent draw,
      // violating the one-program slice budget (including each clipping variant).
      // Keep it set for opaque shells too: the opacity control can turn them transparent.
      material = new THREE.MeshLambertMaterial({ color, emissive, emissiveIntensity, map, vertexColors: true, transparent, opacity, depthWrite, side, forceSinglePass: side === THREE.DoubleSide, alphaTest: 0, fog: false, toneMapped: true })
      material.name = source?.name || 'low-gpu-shared-lambert'
      material.userData = { __lowGpuNormalized: true, __lowGpuSharedMaterial: true, __lowGpuKey: variantKey }
      variants.set(variantKey, material)
    }
    cache.set(key, material)
  }
  return cache.get(key)
}

function simplifyLowGpuPlaceholder(root) {
  const opaque = new THREE.MeshBasicMaterial({ color: 0xffffff, vertexColors: true, side: THREE.DoubleSide, forceSinglePass: true, fog: false, toneMapped: true })
  const transparent = new THREE.MeshBasicMaterial({ color: 0xffffff, vertexColors: true, side: THREE.DoubleSide, transparent: true, forceSinglePass: true, opacity: 0.72, depthWrite: false, fog: false, toneMapped: true })
  opaque.name = 'reservoir-placeholder-basic'
  transparent.name = 'reservoir-placeholder-basic-transparent'
  opaque.userData.__lowGpuSharedMaterial = true
  transparent.userData.__lowGpuSharedMaterial = true
  root.traverse(object => {
    if (!object.isMesh) return
    const materials = Array.isArray(object.material) ? object.material : [object.material]
    object.material = materials.some(material => material?.transparent) ? transparent : opaque
  })
  return [opaque, transparent]
}

function scheduleReservoirIdle(callback) {
  let cancelIdle = null
  // The engine's already queued frame gets to show the cheap placeholder first.
  const frame = window.requestAnimationFrame(() => {
    if (typeof window.requestIdleCallback === 'function') {
      const id = window.requestIdleCallback(callback, { timeout: 400 })
      cancelIdle = () => window.cancelIdleCallback?.(id)
    } else {
      const id = window.setTimeout(callback, 180)
      cancelIdle = () => window.clearTimeout(id)
    }
  })
  return () => { window.cancelAnimationFrame(frame); cancelIdle?.() }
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

export async function prepareReservoirLowGpuPrograms(engine, root = engine.root, diagnostics = { prepareCalls: 0, inPlaceUpdates: 0, programLinks: [] }, sceneName = 'reservoir', maxVariants = Infinity) {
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
  const variantEntries = [...variants].sort((a, b) => a[1].cost - b[1].cost).slice(0, maxVariants)
  engine._recordTiming?.('fix13i-prewarm-selection', { scene: sceneName, availableVariants: variants.size, selectedVariants: variantEntries.length, representativeDrawCount: variantEntries[0]?.[1].cost ?? 0 })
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
function createSceneLoader(engine, root, tasks, { onProgress, onDone, onError, onMounted } = {}) {
  const staged = tasks.map(task => ({ ...task, build: async () => {
    const previous = new Set(root.children), started = performance.now(), pending = task.build(), synchronousMs = performance.now() - started
    const object = await pending
    engine._recordTiming?.('task-build', { task: task.name || 'unnamed', synchronousMs: Math.round(synchronousMs), elapsedMs: Math.round(performance.now() - started) })
    if (object?.isObject3D && !object.parent && object !== root) root.add(object)
    const additions = root.children.filter(child => !previous.has(child))
    if (object?.isObject3D && object !== root && !additions.includes(object)) additions.push(object)
    if (additions.length) engine._applyMountedState(additions)
    await onMounted?.(object, additions, task)
    engine.markActive(100)
    return null
  } }))
  return createProgressiveLoader(root, staged, { batchMs: 1, onePerFrame: true, deferFirst: true, onProgress, onDone, onError })
}

export function buildFallback(type) {
  const group = new THREE.Group()
  const stone = new THREE.MeshStandardMaterial({ color: P.concrete || P.gray || 0xa9b3be, roughness: 0.86 })
  const water = new THREE.MeshStandardMaterial({ color: P.clarified || 0x3a8ea6, transparent: true, opacity: 0.72, roughness: 0.28 })
  const addBox = (size, pos, material = stone) => {
    const mesh = new THREE.Mesh(new THREE.BoxGeometry(...size), material)
    mesh.position.set(...pos)
    group.add(mesh)
    return mesh
  }
  if (type === 'hyd_terrain_lake') {
    addBox([128, 2, 88], [-1, -1.8, 0], new THREE.MeshStandardMaterial({ color: P.grass || 0x4d735a, roughness: 1 }))
    const lake = new THREE.Mesh(new THREE.PlaneGeometry(70, 52), water)
    lake.rotation.x = -Math.PI / 2
    lake.position.set(-37, 1, 0)
    group.add(lake)
    addBox([55, 0.3, 2.4], [0, 2, 0], water)
  } else if (type === 'hyd_dam_spillway') {
    addBox([9, 15, 56], [0, 7, 0])
    addBox([11, 0.8, 60], [8, 0.4, 0], new THREE.MeshStandardMaterial({ color: P.asphalt || 0x2c3544, roughness: 0.9 }))
    addBox([4, 1.5, 40], [15, 1.2, 0], stone)
    const shell = group.children[0]
    shell.userData.shell = true
  } else {
    for (const z of [-12, -4, 4, 12]) addBox([4, 16, 1.2], [0, 8, z])
    const room = addBox([9, 5, 30], [-1, 18.2, 0], new THREE.MeshStandardMaterial({ color: P.roof || 0x4b6383, roughness: 0.76 }))
    room.userData.roof = true
    for (const z of [-8, 0, 8]) addBox([0.5, 4, 5], [0, 4, z], new THREE.MeshStandardMaterial({ color: P.steel || 0x8693a3, metalness: 0.72, roughness: 0.32 }))
  }
  group.userData.size = { w: 128, d: 88, h: 20 }
  group.userData.labelAnchor = new THREE.Vector3(0, 18, 0)
  group.userData.equip = []
  group.userData.updateState = state => { group.userData.state = state }
  group.userData.animate = () => {}
  return group
}

function levelState(reservoir, feature) {
  const levels = feature?.levels || {}
  const dead = n(levels.dead, n(reservoir?.level) - 6)
  const upper = n(levels.check, n(levels.design, n(reservoir?.design, n(reservoir?.level) + 8)))
  const level = n(reservoir?.level, dead)
  return {
    level, levelNorm: clamp((level - dead) / Math.max(0.01, upper - dead), 0, 1),
    levels: { ...levels, dead, floodLimit: n(levels.floodLimit, reservoir?.floodLimit), design: n(levels.design, reservoir?.design), check: upper },
  }
}

export class ReservoirDamWorld {
  constructor(engine, props = {}) {
    if (!(engine instanceof TwinEngine)) throw new Error('ReservoirDamWorld requires a TwinEngine instance')
    this.engine = engine
    this.props = props
    this.reservoirId = props.reservoir?.id ?? null
    this.initialView = props.initialView?.reservoirId === this.reservoirId ? props.initialView : null
    this.initialCamera = null
    this.resetCamera = null
    this.resetRequested = false
    this.userSelectedView = false
    this.boundsReady = false
    this.root = new THREE.Group()
    this.root.name = 'reservoir-dam-hub'
    this.root.visible = !engine.lowGpu
    this.engine.root.add(this.root)
    this.models = []
    this.modelGroups = {}
    this.spray = null
    this.clock = 0
    this.disposed = false
    this.loader = null
    this.weather = null
    this.lastFrame = engine.t || 0
    this.lastFrameAt = performance.now()
    this.weatherFadeUntil = 0
    this.theme = 'day'
    this.themeMaterials = new WeakMap()
    this.lowGpuFrame = null
    this.detailsReady = false
    this.labelsReady = false
    this.placeholderMaterials = []
    this.placeholderWarmupCancel = null
    this.diagnostics = { prepareCalls: 0, inPlaceUpdates: 0, programLinks: [], programWarmupMs: 0 }
    if (engine.lowGpu) {
      engine.pause('reservoir-scene-assembly')
      const originalPrepareMaterials = engine.prepareMaterials.bind(engine)
      engine.prepareMaterials = (...args) => { this.diagnostics.prepareCalls++; return originalPrepareMaterials(...args) }
    }
  }

  async build() {
    const buildStarted = performance.now()
    this.engine._recordTiming?.('fix13g-reservoir-build-enter', { modelCount: MODEL_IDS.length, lowGpu: this.engine.lowGpu })
    const loaded = []
    const placeholderTask = { name: '水库首屏占位', priority: 1, build: async () => {
      await yieldLowGpuTask(this.engine)
      if (this.disposed || this.engine.disposed) return null
      const started = performance.now(), placeholder = new THREE.Group()
      this.engine._recordTiming?.('fix13h-reservoir-placeholder-build-start', { modelCount: MODEL_IDS.slice(0, 2).length })
      for (const id of MODEL_IDS.slice(0, 2)) {
        const model = normalizeLowGpuMaterials(buildFallback(id), this.engine)
        this.applyTheme(this.theme, model)
        this.modelGroups[id] = model; this.models.push(model); placeholder.add(model)
      }
      if (this.engine.lowGpu) this.placeholderMaterials = simplifyLowGpuPlaceholder(placeholder)
      this.engine._recordTiming?.('reservoir-placeholder-build', { duration: Math.round(performance.now() - started), models: this.models.length })
      this.engine._recordTiming?.('fix13h-reservoir-placeholder-build-end', { duration: Math.round(performance.now() - started) })
      return placeholder
    } }
    const modelTasks = MODEL_IDS.map(id => ({ name: id, priority: 2, build: async () => {
      await yieldLowGpuTask(this.engine)
      if (this.disposed || this.engine.disposed) return null
      const path = numberFor(modules, id)
      let instance = null
      let importMs = 0, modelBuildMs = 0
      const slices = { count: 0, maxMs: 0 }
      let mod = null
      if (path) {
        const importStarted = performance.now()
        this.engine._recordTiming?.('fix13h-model-module-eval-start', { model: id })
        try { mod = await modules[path]() } catch { mod = null }
        importMs = performance.now() - importStarted
        this.engine._recordTiming?.('fix13h-model-module-eval-end', { model: id, duration: Math.round(importMs), loaded: !!mod })
        if (this.disposed || this.engine.disposed) return null
      }
      const geometryStarted = performance.now()
      this.engine._recordTiming?.('fix13h-model-geometry-build-start', { model: id })
      try {
        if (mod) {
          const api = mod.default || mod
          const buildOptions = { reservoir: this.props.reservoir, feature: this.props.feature, gate: this.props.gate, lowGpu: this.engine.lowGpu, onBuildSlice: duration => { slices.count++; slices.maxMs = Math.max(slices.maxMs, duration) } }
          const modelStarted = performance.now()
          if (typeof api.build === 'function') instance = await api.build(buildOptions)
          else if (typeof mod.build === 'function') instance = await mod.build(buildOptions)
          modelBuildMs = performance.now() - modelStarted
        }
        if (!instance?.isObject3D) instance = buildFallback(id)
      } catch { instance = buildFallback(id) }
      this.engine._recordTiming?.('fix13h-model-geometry-build-end', { model: id, duration: Math.round(performance.now() - geometryStarted), built: !!instance?.isObject3D })
      this.engine._recordTiming?.('fix13g-reservoir-model-stage', { model: id, importMs: Math.round(importMs), modelBuildMs: Math.round(modelBuildMs), sliceCount: slices.count, maxSliceMs: Math.round(slices.maxMs) })
      const normalizeStarted = performance.now()
      const model = normalizeLowGpuMaterials(instance || buildFallback(id), this.engine)
      this.applyTheme(this.theme, model)
      this.engine._recordTiming?.('fix13g-reservoir-normalize-stage', { model: id, duration: Math.round(performance.now() - normalizeStarted) })
      if (this.disposed || this.engine.disposed) { releaseModel(model); return null }
      model.name ||= id
      const previous = this.modelGroups[id]
      if (previous) { previous.removeFromParent(); this.models = this.models.filter(value => value !== previous); releaseModel(previous) }
      this._bindExplodePickTargets(id, model)
      this.modelGroups[id] = model
      this.models.push(model)
      loaded.push({ id, fallback: !instance })
      model.userData?.updateState?.(this.state)
      if (this.engine.lowGpu) model.visible = false
      return model
    } }))
    const detailTask = { name: '泄洪喷雾、天气与标签', priority: 3, build: async () => { await yieldLowGpuTask(this.engine); if (this.disposed || this.engine.disposed) return null; this.detailsReady = true; this.labelsReady = true; this.syncState(); this.installDischargeSpray(); this.installWeather(); return null } }
    const tasks = [placeholderTask, ...modelTasks, detailTask]
    const onProgress = (progress, start = 0, span = 1) => {
      if (this.disposed) return
      this.props.onLoadProgress?.({ ...progress, pct: start + span * (progress?.pct ?? 0) })
      this.engine.markActive?.()
    }
    if (this.engine.lowGpu) {
      const prewarmAdded = async (object, additions, task) => {
        if (!additions.length || this.disposed || this.engine.disposed) return
        const started = performance.now()
        this.engine._recordTiming?.('fix13g-reservoir-prewarm-start', { stage: task?.name || 'detail', objectCount: additions.length })
        this.engine.pause('reservoir-detail-prewarm')
        try {
          for (const addition of additions) {
            if (this.disposed || this.engine.disposed) break
            await prepareReservoirLowGpuPrograms(this.engine, addition, this.diagnostics)
          }
        } catch (error) { this.engine._recordTiming?.('program-prewarm-error', { scene: 'reservoir', message: String(error?.message || error) }) }
        finally {
          if (!this.disposed && !this.engine.disposed) {
            if (object?.isObject3D) object.visible = true
            this.engine.resume('reservoir-detail-prewarm')
            this.engine.markActive(100)
            this.engine._recordTiming?.('fix13g-reservoir-detail-ready', { stage: task?.name || 'detail', duration: Math.round(performance.now() - started) })
          }
        }
      }
      this.loader = createSceneLoader(this.engine, this.root, [placeholderTask], { onProgress: progress => onProgress(progress, 0, 0.2), onError: error => this.props.onLoadError?.(error), onDone: () => {
        if (this.disposed || this.engine.disposed) return
        this.root.visible = true
        this.engine._startupReady = true
        this.engine._startupFrameRecorded = false
        this.engine._recordTiming?.('fix13g-reservoir-before-first-frame', { stage: 'placeholder', objectCount: this.root.children.length, programCount: this.engine.renderer.info?.programs?.length || 0 })
        this.engine._recordTiming?.('fix13i-placeholder-visible', { objectCount: this.root.children.length, materialVariants: this.placeholderMaterials.length })
        this.engine.resume('reservoir-scene-assembly')
        this.engine.markActive(100)
        onProgress({ pct: 1 }, 0, 0.2)
        const startDetails = () => {
          if (this.disposed || this.engine.disposed) return
          this.engine._recordTiming?.('fix13i-placeholder-idle-prewarm-start')
          const pauseReason = 'reservoir-placeholder-idle-prewarm'
          this.engine.pause(pauseReason)
          const warmStarted = performance.now()
          void prepareReservoirLowGpuPrograms(this.engine, this.root, this.diagnostics, 'reservoir-placeholder', 1).catch(error => {
            this.engine._recordTiming?.('program-prewarm-error', { scene: 'reservoir-placeholder', message: String(error?.message || error) })
          }).finally(() => {
            if (this.disposed || this.engine.disposed) return
            this.engine._recordTiming?.('fix13i-placeholder-idle-prewarm-end', { duration: Math.round(performance.now() - warmStarted) })
            this.engine.resume(pauseReason)
            this.loader = createSceneLoader(this.engine, this.root, [...modelTasks, detailTask], { onProgress: progress => onProgress(progress, 0.2, 0.8), onError: error => this.props.onLoadError?.(error), onMounted: prewarmAdded, onDone: () => { if (!this.disposed && !this.engine.disposed) { this.updateDefaultView(); this.props.onLoadProgress?.(1) } } }).start()
          })
        }
        this.placeholderWarmupCancel = scheduleReservoirIdle(startDetails)
      } }).start()
    } else {
      this.loader = this.engine.mountProgressive(tasks, { root: this.root, batchMs: 1, onePerFrame: true, onProgress: progress => onProgress(progress), onError: error => this.props.onLoadError?.(error), onDone: () => {
        if (!this.disposed && !this.engine.disposed) this.updateDefaultView()
      } })
    }
    this.syncState()
    this.installTick()
    this.engine.setViews(RESERVOIR_VIEWS)
    this.engine.animations.length = 0
    if (this.initialView) {
      this.engine.camera.position.copy(this.initialView.position)
      this.engine.controls.target.copy(this.initialView.target)
      this.engine.controls.update()
    } else this.engine.goView('all', true)
    this.initialCamera = { position: this.engine.camera.position.clone(), target: this.engine.controls.target.clone() }
    this.engine.refreshShadow?.()
    this.engine.markActive?.()
    this.engine._recordTiming?.('fix13g-reservoir-build-return', { duration: Math.round(performance.now() - buildStarted), lowGpu: this.engine.lowGpu })
    return { models: loaded }
  }

  installWeather() {
    if (!this.detailsReady || this.weather || !WaterEffects.createWeatherAtmosphere) return
    try {
      this.weather = WaterEffects.createWeatherAtmosphere?.(this.engine.scene, { area: [130, 90], height: 38, count: this.engine.lowGpu ? 36 : 360 }) || null
      if (this.weather?.group) {
        this.weather.group.removeFromParent()
        normalizeLowGpuMaterials(this.weather.group, this.engine)
        if (this.weather.group.parent !== this.root) this.root.add(this.weather.group)
      }
    } catch { this.weather = null }
  }

  applyTheme(theme = 'day', root = this.engine.scene) {
    if (this.disposed) return
    this.theme = theme === 'night' ? 'night' : 'day'
    const night = this.theme === 'night'
    const scene = this.engine.scene
    if (root === scene) {
      scene.background?.setHex(night ? 0x040b16 : 0x0b1f38)
      this.engine.renderer.setClearColor(night ? 0x040b16 : 0x0b1f38, 1)
    }
    root.traverse(object => {
      if (object.isHemisphereLight) {
        object.color.setHex(night ? 0x7895c5 : 0xdaf2ff)
        object.groundColor.setHex(night ? 0x18243c : 0x64745f)
        object.intensity = night ? 0.48 : 1.45
      } else if (object.isDirectionalLight) {
        if (object === this.engine.sun) { object.color.setHex(night ? 0x7f9bc9 : 0xfff0cc); object.intensity = night ? 0.28 : 1.7 }
        else { object.color.setHex(night ? 0x536eaa : 0xd9efff); object.intensity = night ? 0.2 : 0.72 }
      }
      const materials = object.material ? (Array.isArray(object.material) ? object.material : [object.material]) : []
      for (const material of materials) {
        if (!material?.color?.isColor) continue
        let base = this.themeMaterials.get(material)
        if (!base) { base = { color: material.color.clone(), emissiveIntensity: material.emissiveIntensity }; this.themeMaterials.set(material, base) }
        material.color.copy(base.color).multiplyScalar(night ? 0.66 : 1.08)
        if (material.emissive?.isColor) material.emissiveIntensity = night ? Math.max(base.emissiveIntensity || 0, 0.42) : base.emissiveIntensity
      }
    })
    if (root === scene) this.engine.refreshShadow?.()
    this.engine.markActive?.(0)
  }

  installDischargeSpray() {
    if (this.spray || !WaterEffects?.createSprayJet) return
    try {
      this.spray = WaterEffects.createSprayJet({
        count: this.engine.lowGpu ? 48 : 130, origin: [11, 2.4, 0], dir: [0.86, 0.27, 0], spread: 0.44, speed: 5 + (this.state?.dischargeIntensity || 0) * 5,
        width: 7, color: P.effluentHi || P.bubble || 0xb3ecf5,
      })
      normalizeLowGpuMaterials(this.spray.points, this.engine)
      this.root.add(this.spray.points)
      this.spray.update(0, this.state?.dischargeIntensity || 0)
    } catch { this.spray = null }
  }

  installTick() {
    const scheduleLowGpuFrame = () => {
      if (!this.engine.lowGpu || this.lowGpuFrame != null || this.disposed) return
      this.lowGpuFrame = window.setTimeout(() => { this.lowGpuFrame = null; if (!this.disposed) this.engine.markActive?.(0) }, LOW_GPU_FRAME_MS)
    }
    this.engine.setTick(t => {
      const now = performance.now()
      const elapsed = this.engine.lowGpu ? Math.max(0, (now - this.lastFrameAt) / 1000) : t - this.lastFrame
      const moving = this.engine._controlsMoving || this.engine.animations?.length
      const active = this.state?.rainIntensity > 0.002 || this.state?.dischargeIntensity > 0.002 || now < this.weatherFadeUntil
      if (this.engine.lowGpu && elapsed < 1 / 12) { if (active) scheduleLowGpuFrame(); return false }
      if (!this.engine.lowGpu && elapsed < (moving ? 1 / 12 : 1 / 24)) return
      this.lastFrame = t
      this.lastFrameAt = now
      this.clock = this.engine.lowGpu ? now / 1000 : t
      for (const model of this.models) model.userData?.animate?.(this.clock, elapsed)
      this.spray?.update(elapsed, this.state?.dischargeIntensity || 0)
      this.weather?.update?.(this.clock, elapsed, this.state?.rainIntensity || 0)
      if (active) scheduleLowGpuFrame()
      return false
    }, { continuous: !this.engine.lowGpu })
  }

  setProps(props) {
    const wasRaining = this.state?.rainIntensity > 0.002
    this.props = { ...this.props, ...props }
    this.syncState()
    if (wasRaining && this.state?.rainIntensity <= 0.002) this.weatherFadeUntil = performance.now() + 900
    this.engine.markActive?.(0)
  }

  syncState() {
    const { reservoir = {}, feature = {}, gate = {} } = this.props
    if (this.disposed) return
    const hydro = levelState(reservoir, feature)
    const inferredOpening = reservoir.capacity > 0 ? n(reservoir.outflow) / Math.max(1, n(reservoir.outflow) + n(reservoir.inflow)) * 100 : n(reservoir.outflow) / 12
    const suggestRatio = n(this.props.storm?.hydraulics?.hydro?.gateOpenSuggest)
    const suggested = n(this.props.storm?.hydraulics?.rainIntensity) > 0 ? (suggestRatio <= 1 ? suggestRatio * 100 : suggestRatio) : 0
    const openingPct = clamp(Math.max(gate.actualPct == null ? inferredOpening : gate.actualPct, suggested), 0, 100)
    const outflow = n(gate.flow, n(reservoir.outflow))
    this.state = {
      ...hydro, state: reservoir.state, openingPct, actualPct: openingPct, cmdPct: gate.cmdPct,
      diffPct: gate.diffPct, outflow, flow: outflow,
      dischargeIntensity: clamp(Math.max(openingPct / 100, outflow / 1800), 0, 1.5),
      gate: { ...gate, openingPct, actualPct: openingPct, outflow },
      feature: { ...feature, remainToHighWan: feature.remainToHighWan, rainCapAvailMm: feature.rainCapAvailMm },
      rainIntensity: clamp(n(this.props.storm?.hydraulics?.rainIntensity), 0, 1),
      inflow: n(reservoir.inflow) * n(this.props.storm?.hydraulics?.hydro?.reservoirInflowMult, 1),
    }
    this.diagnostics.inPlaceUpdates++
    if (!this.diagnostics.initialStateRecorded) {
      this.diagnostics.initialStateRecorded = true
      this.engine._recordTiming?.('fix13d-diagnostic', { scene: 'reservoir', prepareCalls: this.diagnostics.prepareCalls, inPlaceUpdates: this.diagnostics.inPlaceUpdates })
    }
    for (const model of this.models) model.userData?.updateState?.(this.state)
    const { name, state: status } = reservoir
    if (this.labelsReady) this.engine.setLabels([
      { id: 'dam-name', priority: 12, anchor: new THREE.Vector3(-1, 23, -31), html: '<b>' + esc(name || '水库') + '</b><br/><span>' + esc(status || '运行状态未知') + '</span>' },
      { id: 'dam-water-level', priority: 10, anchor: new THREE.Vector3(-19, hydro.levelNorm * 14 + 4, 0), html: '<b>当前水位 ' + hydro.level.toFixed(2) + ' m</b><br/><span>汛限 ' + n(hydro.levels.floodLimit).toFixed(2) + ' m</span>' },
      { id: 'dam-gate-flow', priority: 9, anchor: new THREE.Vector3(4, 19, 0), html: '<b>闸门开度 ' + openingPct.toFixed(1) + '%</b><br/><span>曲线泄量 ' + outflow.toFixed(1) + ' m³/s</span>' },
    ])
    if (this.spray) this.spray.update(0, this.state.dischargeIntensity)
  }

  setRoofCut(value) { this.engine.setRoofCut(!!value) }
  setShellOpacity(value) { this.engine.setShellOpacity(clamp(value, 0.12, 1)) }
  setClip(value) { this.engine.setClipY(value == null ? null : n(value)) }
  _bindExplodePickTargets(id, model) {
    if (!model?.isObject3D) return
    const equip = Array.isArray(model.userData?.equip) ? model.userData.equip : []
    for (const entry of equip) {
      if (entry?.object?.userData && !entry.object.userData.__equip) entry.object.userData.__equip = entry
    }
    if (id === 'hyd_dam_spillway' && !model.userData.__equip) {
      model.userData.__equip = { key: 'dam_body', category: '大坝主体', label: '混凝土重力坝主体与溢洪道' }
    } else if (id === 'hyd_gate_discharge') {
      if (!model.userData.__equip) model.userData.__equip = { key: 'spillway_gates', category: '泄洪闸门', label: '溢洪道弧形闸门与启闭机' }
      const hoistRoof = model.getObjectByName('启闭机房屋顶')
      if (hoistRoof?.userData && !hoistRoof.userData.__equip) {
        hoistRoof.userData.__equip = { key: 'hoist_house', category: '启闭机房', label: '坝顶启闭机房与门机' }
      }
    }
  }
  getExplodeTarget(selectedKey) {
    const raw = String(selectedKey || '').trim().toLowerCase()
    const damGroup = this.modelGroups.hyd_dam_spillway || null
    const gateGroup = this.modelGroups.hyd_gate_discharge || null
    if (!raw || raw === 'all' || raw === 'hub' || raw === 'reservoir_dam' || raw === 'reservoir') {
      return { object: this.root, key: 'reservoir_dam', title: '水库大坝枢纽全场景' }
    }
    if (/hoist|crest|roof/.test(raw)) {
      return {
        object: gateGroup || damGroup || this.root,
        key: 'sluice_gate',
        title: '坝顶启闭机房与门机系统',
      }
    }
    if (/gate|spillway/.test(raw)) {
      return {
        object: gateGroup || damGroup || this.root,
        key: 'reservoir_dam',
        title: '溢洪道弧形闸门与泄洪系统',
      }
    }
    if (/dam|body|seepage|apron|gallery/.test(raw)) {
      return {
        object: damGroup || this.root,
        key: 'reservoir_dam',
        title: '混凝土重力坝主体与溢洪道',
      }
    }
    return { object: this.root, key: 'reservoir_dam', title: '水库大坝枢纽全场景' }
  }
  goView(key) { this.engine.goView(key) }
  onViewSelected(key) {
    if (key === 'all' || key === 'reset') this.resetView()
    else { this.resetRequested = false; this.resetCamera = null; this.userSelectedView = true }
  }
  resetView() {
    this.engine.goView('reset', true)
    if (this.boundsReady || this.disposed) return
    this.resetRequested = true
    this.resetCamera = { position: this.engine.camera.position.clone(), target: this.engine.controls.target.clone() }
  }
  updateDefaultView() {
    if (this.boundsReady || this.models.length < MODEL_IDS.length) return
    const box = new THREE.Box3()
    for (const model of this.models) box.expandByObject(model)
    if (box.isEmpty()) return
    const sphere = box.getBoundingSphere(new THREE.Sphere())
    const camera = this.engine.camera
    const verticalFov = THREE.MathUtils.degToRad(camera.fov || 45)
    const horizontalFov = 2 * Math.atan(Math.tan(verticalFov / 2) * Math.max(0.01, camera.aspect || 1))
    const halfFov = Math.max(0.01, Math.min(verticalFov, horizontalFov) / 2)
    const distance = Math.max(1, sphere.radius * 1.2 * 0.62 / Math.sin(halfFov))
    const direction = new THREE.Vector3(150, 100, 165).normalize()
    const position = sphere.center.clone().addScaledVector(direction, distance)
    const target = sphere.center.clone()
    const fittedView = { name: '枢纽全景', position, target }
    this.engine.setViews({ ...RESERVOIR_VIEWS, all: fittedView, reset: { ...fittedView, name: '复位视角' } })
    this.boundsReady = true
    const baseline = this.resetRequested ? this.resetCamera : this.initialCamera
    const shouldFit = (!this.initialView && !this.userSelectedView) || this.resetRequested
    if (shouldFit && baseline && camera.position.distanceToSquared(baseline.position) < 1e-6 && this.engine.controls.target.distanceToSquared(baseline.target) < 1e-6) this.engine.goView('reset', true)
  }
  startPatrol(onChange) {
    const keys = ['basin', 'sensors', 'spillway', 'stilling']
    const points = keys.map(key => {
      const view = RESERVOIR_VIEWS[key]
      return { position: view.position.clone(), target: view.target.clone(), key }
    })
    this.engine.startPatrol(points, 4200)
    onChange?.(true)
  }
  stopPatrol(onChange) { this.engine.stopPatrol(); onChange?.(false) }
  setLabelsVisible(visible) { this.engine.setLabelsVisible(visible) }
  dispose() {
    if (this.disposed) return
    if (this.engine.camera && this.engine.controls) this.props.onViewSnapshot?.({ reservoirId: this.reservoirId, position: this.engine.camera.position.clone(), target: this.engine.controls.target.clone() })
    this.disposed = true
    cancelAnimationFrame(this.startFrame)
    if (this.lowGpuFrame != null) window.clearTimeout(this.lowGpuFrame); this.lowGpuFrame = null
    this.loader?.cancel()
    this.engine.stopPatrol()
    this.placeholderWarmupCancel?.(); this.placeholderWarmupCancel = null
    this.engine.resume('reservoir-detail-prewarm')
    this.engine.resume('reservoir-placeholder-idle-prewarm')
    this.engine.resume('reservoir-scene-assembly')
    this.engine.setTick(null)
    this.spray?.dispose()
    this.diagnostics.warmupMaterials?.forEach(material => material.dispose())
    this.weather?.group?.traverse(object => object.userData.__lowGpuSourceGeometry?.dispose())
    this.weather?.dispose?.()
    this.spray?.points.removeFromParent()
    for (const model of this.models) releaseModel(model)
    for (const material of new Set(this.engine.__reservoirLowGpuVariants?.values?.() || [])) material.dispose()
    this.engine.__reservoirLowGpuMaterials?.clear?.()
    this.engine.__reservoirLowGpuVariants?.clear?.()
    this.placeholderMaterials.forEach(material => material.dispose())
    this.placeholderMaterials.length = 0
    this.root.removeFromParent()
    this.models.length = 0
    this.engine.markActive?.()
  }
}

export const formatReservoirState = state => ({
  level: state?.level,
  levelNorm: state?.levelNorm,
  openingPct: state?.openingPct,
  outflow: state?.outflow,
  waterColor: rgba(P.clarified || P.effluent || 0x3a8ea6, 0.82),
  accent: C.lineWater,
})
recordReservoirModulePhase('fix13h-reservoir-module-eval-end')
