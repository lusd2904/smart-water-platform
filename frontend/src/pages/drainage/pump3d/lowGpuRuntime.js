import * as THREE from 'three'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader.js'

// Scene-owned software raster budget. Hardware rendering keeps its original path.
export function applyLowGpuRenderBudget(engine, maxPixels = 650_000) {
  if (!engine.lowGpu || engine.__fix14aRenderBudget) return
  engine.__fix14aRenderBudget = true
  const resize = engine.resize.bind(engine), markActive = engine.markActive.bind(engine)
  engine.resize = () => {
    const pixels = Math.max(1, engine.host.clientWidth * engine.host.clientHeight)
    const ratio = Math.min(1, Math.sqrt(maxPixels / pixels))
    if (Math.abs(engine.renderer.getPixelRatio() - ratio) > .001) engine.renderer.setPixelRatio(ratio)
    resize()
  }
  engine.markActive = (ms = 1000) => markActive(Math.min(80, Number.isFinite(Number(ms)) ? Math.max(0, Number(ms)) : 80))
  engine.activeUntil = Math.min(engine.activeUntil, performance.now() + 80)
  engine.resize()
}

export async function prepareLowGpuProgramVariants(engine, root, alive = () => !engine.disposed, clipAxis = 'y') {
  if (!engine.lowGpu || !alive()) return
  const renderer = engine.renderer, variants = new Map()
  const warmed = engine.__fix14aPrograms ||= new Set()
  if (renderer.getRenderTarget() !== null) throw new Error('lowGpu prewarm requires the default render target')
  const plane = clipAxis === 'x' ? engine.clipPlaneX : engine.clipPlaneY
  root.traverse(object => {
    if (!object.geometry || !object.material || object.isInstancedMesh && !object.count) return
    for (const material of Array.isArray(object.material) ? object.material : [object.material]) {
      if (!material) continue
      const originalPlanes = material.clippingPlanes, originalClipShadows = material.clipShadows
      const originalTransparent = material.transparent
      const planeVariants = engine.options.clipping && !object.userData.noClip ? [null, [plane]] : [originalPlanes]
      const transparencies = object.userData.shell ? [false, true] : [originalTransparent]
      try {
        for (const planes of planeVariants) for (const transparent of transparencies) {
          material.clippingPlanes = planes; material.clipShadows = !!planes?.length; material.transparent = transparent
          const key = engine._programVariantKey(object, material)
          const current = variants.get(key), vertices = object.geometry.attributes.position?.count || Infinity
          if (!warmed.has(key) && (!current || vertices < current.vertices)) variants.set(key, { object, material, planes, transparent, key, vertices })
        }
      } finally { material.clippingPlanes = originalPlanes; material.clipShadows = originalClipShadows; material.transparent = originalTransparent }
    }
  })
  // Initialize renderer-owned background programs before measuring object variants.
  const viewport = renderer.getViewport(new THREE.Vector4()), scissor = renderer.getScissor(new THREE.Vector4())
  const scissorTest = renderer.getScissorTest(), rootVisible = root.visible
  try {
    root.visible = false
    renderer.setScissorTest(true); renderer.setScissor(0, 0, 1, 1); renderer.setViewport(0, 0, 1, 1)
    renderer.render(engine.scene, engine.camera)
    for (const program of renderer.info.programs || []) program.getUniforms()
    renderer.info.reset?.()
  } finally {
    root.visible = rootVisible
    renderer.setScissor(scissor.x, scissor.y, scissor.z, scissor.w)
    renderer.setViewport(viewport.x, viewport.y, viewport.z, viewport.w)
    renderer.setScissorTest(scissorTest)
  }
  for (const { object, material, planes, transparent, key } of variants.values()) {
    if (!alive()) return
    if (renderer.getRenderTarget() !== null) throw new Error('lowGpu prewarm requires the default render target')
    const visibility = new Map(), visiblePath = new Set()
    for (let node = object; node; node = node.parent) visiblePath.add(node)
    engine.scene.traverse(node => {
      visibility.set(node, node.visible)
      if (node.isLight) for (let parent = node; parent; parent = parent.parent) visiblePath.add(parent)
    })
    const viewport = renderer.getViewport(new THREE.Vector4()), scissor = renderer.getScissor(new THREE.Vector4())
    const scissorTest = renderer.getScissorTest(), originalMaterial = object.material, frustumCulled = object.frustumCulled
    const originalPlanes = material.clippingPlanes, originalClipShadows = material.clipShadows, originalTransparent = material.transparent
    const count = object.count, geometry = object.geometry, drawRange = { ...geometry.drawRange }
    const before = new Set(renderer.info.programs || []), started = performance.now()
    try {
      engine.scene.traverse(node => { node.visible = visiblePath.has(node) && (!node.isLight || visibility.get(node)) })
      object.material = material; object.frustumCulled = false
      material.clippingPlanes = planes; material.clipShadows = !!planes?.length; material.transparent = transparent
      material.needsUpdate = true
      if (object.isInstancedMesh) object.count = 1
      // Use the real geometry and shader attributes, but submit only one primitive.
      geometry.setDrawRange(drawRange.start, Math.min(drawRange.count, object.isPoints ? 1 : object.isLine ? 2 : 3))
      renderer.setScissorTest(true); renderer.setScissor(0, 0, 1, 1); renderer.setViewport(0, 0, 1, 1)
      renderer.render(engine.scene, engine.camera)
      const programs = (renderer.info.programs || []).filter(program => !before.has(program))
      if (programs.length > 1) engine._recordTiming?.('program-per-task-warn', { scene: root.name, programs: programs.length })
      for (const program of programs) program.getUniforms()
      warmed.add(key)
      engine._recordTiming?.('program-prewarm', { scene: root.name, duration: Math.round(performance.now() - started), programs: programs.length })
    } catch (error) {
      engine._recordTiming?.('program-prewarm-error', { scene: root.name, error: String(error?.message || error) })
      throw error
    } finally {
      object.material = originalMaterial; object.frustumCulled = frustumCulled
      if (object.isInstancedMesh) object.count = count
      geometry.setDrawRange(drawRange.start, drawRange.count)
      material.clippingPlanes = originalPlanes; material.clipShadows = originalClipShadows; material.transparent = originalTransparent; material.needsUpdate = true
      for (const [node, visible] of visibility) node.visible = visible
      renderer.setScissor(scissor.x, scissor.y, scissor.z, scissor.w)
      renderer.setViewport(viewport.x, viewport.y, viewport.z, viewport.w)
      renderer.setScissorTest(scissorTest)
    }
    await new Promise(resolve => setTimeout(resolve, 0))
  }
}

function shareSceneMaterials(root) {
  const shared = new Map()
  const textureKey = material => ['map', 'alphaMap', 'emissiveMap', 'lightMap'].map(name => {
    const texture = material[name]
    return texture ? [texture.uuid, texture.channel, texture.mapping, texture.colorSpace].join('/') : ''
  }).join(',')
  root.traverse(object => {
    if (!object.material) return
    let mutable = false
    for (let node = object; node; node = node.parent) {
      const data = node.userData || {}
      if (data.materialMutable || data.shell || data.waterSurface || data.lampColor || data.beacon) { mutable = true; break }
      if (node === root) break
    }
    if (mutable) return
    const materials = Array.isArray(object.material) ? object.material : [object.material]
    let changed = false
    const next = materials.map(material => {
      if (!material || Object.keys(material.userData || {}).length || !(material.isMeshLambertMaterial || material.isMeshBasicMaterial)) return material
      const planes = (material.clippingPlanes || []).map(plane => plane.uuid || `${plane.normal?.x},${plane.normal?.y},${plane.normal?.z},${plane.constant}`).join(',')
      const key = [material.type, material.color?.getHex?.(), material.emissive?.getHex?.(), material.emissiveIntensity,
        material.opacity, material.transparent, material.side, material.vertexColors, material.depthWrite, material.depthTest, material.colorWrite,
        material.blending, material.premultipliedAlpha, material.alphaHash, material.alphaToCoverage, material.fog, material.toneMapped,
        material.alphaTest, material.forceSinglePass, material.clipIntersection, material.clipShadows, planes, material.customProgramCacheKey?.(), textureKey(material)].join(':')
      if (!shared.has(key)) { shared.set(key, material); return material }
      changed = true; return shared.get(key)
    })
    if (changed) object.material = Array.isArray(object.material) ? next : next[0]
  })
}

// Batch every arrival before a single variant pass; no per-layer engine prepares.
export function mountLowGpuScene(engine, tasks, options = {}) {
  if (!engine.lowGpu) return engine.mountProgressive(tasks, options)
  const { root = engine.root, beforePrepare, onProgress, onDone, onError, clipAxis = 'y' } = options
  const pauseReason = 'fix14a-assembly-' + root.uuid
  let cancelled = false
  const alive = () => !cancelled && !engine.disposed
  engine.pause(pauseReason); root.visible = false
  engine._startupReady = false; engine._startupFrameRecorded = false
  const staged = tasks.map(task => ({ ...task, build: async () => {
    if (!alive()) return null
    await new Promise(resolve => setTimeout(resolve, 0))
    if (!alive()) return null
    const started = performance.now(), object = await task.build()
    engine._recordTiming?.('task-build', { task: task.name, duration: Math.round(performance.now() - started) })
    if (!alive()) return null
    if (object?.isObject3D && !object.parent && object !== root) root.add(object)
    const additions = object?.isObject3D && object !== root ? [object] : []
    engine._applyMountedState(additions); beforePrepare?.(object, additions, task)
    return null
  } }))
  const finish = async () => {
    try {
      shareSceneMaterials(root)
      await prepareLowGpuProgramVariants(engine, root, alive, clipAxis)
      if (!alive()) return
      engine._startupReady = true
      onDone?.()
    } catch (error) { if (alive()) { onError?.(error); root.visible = true; onDone?.() } }
    finally { engine.resume(pauseReason) }
  }
  const loader = createProgressiveLoader(root, staged, { onePerFrame: true, deferFirst: true, onError, onProgress: info => onProgress?.({ ...info, pct: info.pct * .9 }), onDone: () => { void finish() } })
  const cancel = loader.cancel
  loader.cancel = () => { cancelled = true; cancel(); engine.resume(pauseReason) }
  loader.start(); return loader
}

export function startLowGpuAnimation(engine, active = () => true) {
  if (!engine.lowGpu) return () => {}
  const timer = setInterval(() => { if (!engine.disposed && active()) engine.markActive(0) }, 100)
  return () => clearInterval(timer)
}
