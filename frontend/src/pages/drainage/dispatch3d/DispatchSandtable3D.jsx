import React, { useCallback, useEffect, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { createProgressiveLoader } from '../../../components/twin3d/asyncLoader.js'
import { useStormSim } from '../../../components/twin3d/stormSim.js'
import StormSimBar from '../../../components/twin3d/StormSimBar.jsx'
import './dispatch3d.css'

const MODEL_MODS = import.meta.glob('./models/*.js', { eager: true })
const EMPTY = []
const MODES = [
  { id: 'dry', name: '晴天基准', flow: 0.6, fill: 0, river: -1.8 },
  { id: 'storm', name: '暴雨削峰', flow: 1.5, fill: 0.32, river: -1.1 },
  { id: 'transfer', name: '厂间转输', flow: 1, fill: 0.12, river: -1.8 },
  { id: 'backwater', name: '河道顶托', flow: -0.35, fill: 0.24, river: -0.25 },
]
const RAIN_LEVELS = [{ value: 0, label: '晴' }, { value: 8, label: '小雨' }, { value: 18, label: '中雨' }, { value: 35, label: '大雨' }, { value: 65, label: '暴雨' }, { value: 100, label: '极端' }]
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
    // 低面数污水厂：厂房、曝气池、二沉池与出水渠合并成少量材质网格。
    const height = plantHeight(item.load), tankWater = new THREE.MeshStandardMaterial({ color: P.bio, roughness: 0.28, metalness: 0.05 })
    ownedMaterials.push(tankWater)
    const color = loadColor(item.load)
    const material = new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: 0.16, roughness: 0.48 })
    ownedMaterials.push(material); metricMaterial = material
    pb.box(3.7, 0.18, 2.3, 0, 0, 0, M.concreteLight)
    pb.box(1.55, 1.05, 1.15, -0.65, 0.18, -0.15, M.wallPanel)
    pb.box(1.7, 0.12, 1.3, -0.65, 1.23, -0.15, M.roof)
    pb.box(0.12, 0.72, 0.07, -0.65, 0.35, 0.44, M.glassTint)
    pb.cyl(0.75, 0.55, 1.15, 0.4, -0.45, M.concrete, 24)
    pb.cyl(0.61, 0.035, 1.15, 0.69, -0.45, tankWater, 24)
    pb.cyl(0.43, 0.48, 1.15, 0.4, 0.8, M.concreteLight, 20)
    pb.cyl(0.33, 0.025, 1.15, 0.66, 0.8, M.waterClear, 20)
    pb.cyl(0.13, height, -1.45, 0.18, 0.75, material, 12)
    pb.cyl(0.2, 0.12, -1.45, 0.18 + height / 2, 0.75, M.stainless, 12)
    pb.box(0.08, 0.68, 0.08, 1.15, 0.72, -0.45, M.railing)
    group.userData.labelY = 1.55
  } else if (kind === 'pump' || kind === 'storage') {
    const width = kind === 'storage' ? 2.8 : 2.1
    pb.box(width, 0.18, 2, 0, bottom - 0.16, 0, M.concrete)
    // 半剖湿井/调蓄池，透明前壁保留水位可读性。
    pb.box(width, depth, 0.12, 0, bottom, -1, M.glassTint)
    for (const side of [-1, 1]) pb.box(0.14, depth, 2, side * width / 2, bottom, 0, M.concreteLight)
    pb.box(width, 0.12, 0.22, 0, bottom + depth, 0, M.railing)
    if (kind === 'pump') {
      pb.cyl(0.29, 0.42, -0.35, -0.25, 0.35, M.motorBlue, 16)
      pb.cyl(0.12, 0.78, -0.35, 0.34, 0.35, M.pipeBlue, 12)
      pb.cyl(0.29, 0.42, 0.4, -0.25, 0.35, M.motorBlue, 16)
      pb.cyl(0.12, 0.78, 0.4, 0.34, 0.35, M.pipeBlue, 12)
      // 接口液位按 m 展示；仅将湿井深度映射到剖面范围。
      ratio = item.level == null ? null : clamp(item.level / depth, 0, 1)
    } else {
      ratio = item.rate == null ? null : clamp(1 - item.rate / 100, 0, 1)
      pb.cyl(0.16, 0.55, 0, -0.1, 0.65, M.pipeBlue, 12)
    }
    liquid = new THREE.Mesh(new THREE.BoxGeometry(width - 0.28, 1, 1.55), new THREE.MeshStandardMaterial({ color: ratio == null ? P.offline : P.clarified, opacity: 0.72, transparent: true, depthWrite: false }))
    group.add(liquid)
    group.userData.labelY = kind === 'pump' ? 1.35 : -0.45
  } else {
    pb.box(1.6, 0.22, 1.2, 0, -0.9, 0, M.concrete)
    pb.cyl(0.42, 0.55, 0, -0.52, 0, M.pipeBlue, 20, Math.PI / 2)
    pb.cyl(0.3, 0.09, 0, -0.52, 0, M.stainless, 20, Math.PI / 2)
    pb.box(0.12, 0.8, 0.12, -0.55, -0.43, 0, M.railing)
    group.userData.labelY = 0.2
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
  const storm = useStormSim({ scope: 'network' })
  const rainMmH = Number(storm?.state?.rainMmH ?? 0)
  const [daylight, setDaylight] = useState(true)
  const live = useRef(null), runtime = useRef(null)
  live.current = { selected, onSelect, mode: MODES.find(m => m.id === modeId) || MODES[0], records: [['plant', plants, -1.6], ['pump', pumps, 4.2], ['storage', storages, 1.15], ['cso', csos, -5.2]], rainMmH, hydraulics: storm.hydraulics, daylight }
  useEffect(() => {
    const syncTheme = event => {
      const theme = String(event?.detail?.theme ?? event?.detail?.mode ?? event?.detail ?? '').toLowerCase()
      if (/night|dark|夜/.test(theme)) setDaylight(false)
      if (/day|light|sun|日/.test(theme)) setDaylight(true)
    }
    window.addEventListener('sw:twin3d-theme', syncTheme)
    return () => window.removeEventListener('sw:twin3d-theme', syncTheme)
  }, [])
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
    const effects = [], pipes = [], nodes = [], transfers = [], processFlows = []
    let river = null, loader = null, weather = null, outfallSpray = null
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
      pb.box(34, 0.35, 24, 0, -0.35, 0, M.grass)
      pb.box(33, 0.12, 7.2, 0, -0.25, 4.8, M.asphalt)
      for (let x = -15; x <= 15; x += 3) pb.box(1.2, 0.018, 0.08, x, -0.12, 4.8, M.floorLine)
      pb.box(11, 0.18, 0.25, -8, -0.12, -2.8, M.concreteLight)
      pb.box(10, 0.18, 0.25, 5, -0.12, -2.8, M.concreteLight)
      pb.box(11, 0.18, 0.25, -8, -0.12, 1.5, M.concreteLight)
      pb.box(10, 0.18, 0.25, 5, -0.12, 1.5, M.concreteLight)
      pb.build(base); normalizeLowGpuMaterials(base, engine); return base
    } }, { name: '厂区渠道', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const base = new THREE.Group(), pb = new PartBuilder()
      pb.box(19, 0.35, 0.35, 0, -0.2, -2.8, M.concreteDark)
      pb.box(19, 0.35, 0.35, 0, -0.2, 1.5, M.concreteDark)
      pb.box(17, 0.25, 2.3, 0, -2.5, -8.4, M.concreteDark)
      pb.box(16, 0.08, 1.75, 0, -2.34, -8.4, M.water)
      // 道路雨水口、检查井与厂内管廊。
      for (let x = -14; x <= 14; x += 4) { pb.cyl(0.34, 0.12, x, -4.12, 4.8, M.concreteLight, 16); pb.cyl(0.22, 0.025, x, -4.045, 4.8, M.grating, 16) }
      pb.cyl(0.2, 18, 0, -3.55, 4.8, M.pipeBlue, 16, 0, 0, Math.PI / 2)
      pb.build(base)
      normalizeLowGpuMaterials(base, engine); return base
    } }, { name: '河面', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const surface = new THREE.Group()
      river = WaterEffects.createWaterSurface({ width: 24, depth: 3.4, color: 0x3f9db6, waveAmp: 0.08, segX: 24, segZ: 8 })
      river.mesh.position.set(0, -2.2, -8.4); addEffect(river, surface)
      return surface
    } }, { name: '写实厂房与泵站工程模块', build: async () => {
      await yieldLowGpuTask(engine); if (engine.disposed) return null
      const campus = new THREE.Group(), pb = new PartBuilder()
      // 优先装配集成实景工程模块，按厂站网河高程与紧凑比例防重叠排布
      const modelModules = []
      const specs = [
        ['./models/disp_wwtp_campus.js', 'buildWwtpCampus', [-7.8, 0.05, -0.6], 0.46, 'wwtp'],
        ['./models/disp_pump_storage.js', 'buildPumpStorage', [6.2, -0.1, 2.3], 0.46, 'pump'],
        ['./models/disp_pipe_river.js', 'buildPipeRiver', [0.2, -1.6, -7.8], 0.56, 'river'],
      ]
      for (const [file, buildName, position, scale, kind] of specs) {
        const mod = MODEL_MODS[file], build = mod?.[buildName]
        if (!build) continue
        try {
          const model = await build({ engine, lowGpu: engine.lowGpu })
          const object = model?.isObject3D ? model : model?.group
          if (object?.isObject3D) {
            object.position.set(...position)
            object.scale.setScalar(scale)
            object.userData.dispatchModel = model
            object.userData.dispatchKind = kind
            normalizeLowGpuMaterials(object, engine)
            campus.add(object)
            modelModules.push({ kind, model, object })
          }
        } catch (error) { engine._recordTiming?.('dispatch-model-fallback', { file, message: String(error?.message || error) }) }
      }
      if (!modelModules.length) {
        pb.box(2.5, 1.25, 1.55, -5.8, -0.1, -1.2, M.wallPanel); pb.box(2.6, 0.14, 1.65, -5.8, 1.22, -1.2, M.roof)
        pb.box(2.1, 0.95, 1.25, -2.7, -0.1, -1.2, M.concreteLight); pb.box(2.2, 0.12, 1.35, -2.7, 0.91, -1.2, M.roofLight)
        for (const x of [2.8, 4.1]) { pb.cyl(0.48, 0.45, x, 0.09, -1.2, M.concreteLight, 20); pb.cyl(0.37, 0.03, x, 0.33, -1.2, M.water, 20) }
        pb.box(1.2, 0.1, 2.2, 0, 0.05, -3.7, M.stainless)
        pb.build(campus); normalizeLowGpuMaterials(campus, engine)
      }
      campus.userData.modelModules = modelModules
      sceneRoot.userData.dispatchModelModules = modelModules
      engine.root.userData.dispatchModelModules = modelModules
      return campus
    } }, ...nodeTasks]
    tasks.push({ name: '生化池至二沉池水流', build: async () => {
      await yieldLowGpuTask(engine); if (engine.disposed) return null
      const flow = addEffect(WaterEffects.createFlowRibbon([[-2.2, 0.2, -0.45], [-1.15, 0.2, -0.45], [0.05, 0.2, -0.45], [1.15, 0.2, -0.45]], { width: 0.16, speed: 0.7, color: P.clarified, arrowColor: P.effluentHi }))
      processFlows.push(flow); return flow.mesh
    } })
    const networkNodes = recordItems.filter(({ kind }) => kind === 'pump' || kind === 'storage')
    tasks.push({ name: '截流干管', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; const pipe = addPipe([[-9, -3.6, 4.9], [-3, -3.45, 4.9], [3, -3.3, 4.9], [9, -3.15, 4.9]], { radius: 0.2 }); const group = pipe.mesh; group.removeFromParent(); normalizeLowGpuMaterials(group, engine); return group } })
    tasks.push({ name: '雨水主干管与排口', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; const pipe = addPipe([[-14, -3.7, 4.8], [-8, -3.65, 4.8], [-2, -3.5, 4.8], [2, -3.4, 1.2], [2, -2.7, -8.4]], { radius: 0.15, color: 0x39a9d6, arrowColor: 0xd9f5ff }); const group = pipe.mesh; group.removeFromParent(); return group } })
    tasks.push({ name: '暴雨超越排口羽流', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; outfallSpray = addEffect(WaterEffects.createSprayJet({ count: engine.lowGpu ? 24 : 72, origin: [2, -2.45, -7.65], dir: [0, -0.05, -1], speed: 1.5, spread: 0.28, width: 0.72 })); outfallSpray.points.visible = false; return outfallSpray.points } })
    tasks.push({ name: '城市降雨氛围', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; weather = WaterEffects.createWeatherAtmosphere?.(engine.scene, { area: [34, 26], height: 20, count: engine.lowGpu ? 36 : 240 }) || null; weather?.group?.removeFromParent(); if (weather?.group) { sceneRoot.add(weather.group); weather.update?.(0, 0, live.current.rainMmH / 100) } return weather?.group || null } })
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
      const modules = sceneRoot.userData.dispatchModelModules || []
      const plantItem = currentRecords.find(([kind]) => kind === 'plant')?.[1]?.[0]
      const pumpItem = currentRecords.find(([kind]) => kind === 'pump')?.[1]?.[0]
      const storageItem = currentRecords.find(([kind]) => kind === 'storage')?.[1]?.[0]
      const rain = clamp((Number(live.current.rainMmH) || 0) / 100, 0, 1)
      const h = live.current.hydraulics
      modules.forEach(entry => {
        const kind = entry?.kind, model = entry?.model || entry
        try {
          if (kind === 'wwtp') model?.userData?.setLoad?.(plantItem?.load, rain)
          else if (kind === 'pump') model?.userData?.setState?.({ wetwellM: pumpItem?.level ?? (1.4 + (h?.pump?.wetwellRiseM || 0)), storagePct: storageItem?.rate != null ? (100 - Number(storageItem.rate)) : (h?.pump?.storageFillPct ?? 22), activePumps: Math.max(1, Math.round((h?.pump?.activePumpRatio ?? 0.5) * 4)), stormIntensity: rain })
          else if (kind === 'river') model?.userData?.setHydraulic?.({ fillRatio: h?.pipe?.fillRatio ?? (0.28 + rain * 0.65), riverLevelM: live.current.mode.river + (h?.flood?.riverBackwaterM || 0) * 0.22, backwater: live.current.mode.id === 'backwater' ? 0.8 : clamp((h?.flood?.riverBackwaterM || 0) / 2.4, 0, 1), plume: live.current.mode.id === 'storm' ? 1 : live.current.mode.id === 'backwater' ? 0.55 : rain, stormIntensity: rain })
          else { model?.userData?.setLoad?.(plantItem?.load, rain); model?.userData?.setState?.(pumpItem); model?.userData?.setHydraulic?.(h) }
        } catch (error) { engine._recordTiming?.('dispatch-model-update-error', { message: String(error?.message || error) }) }
      })
      refreshLabels(false)
      engine._recordTiming?.('fix13d-diagnostic', { scene: 'dispatch', prepareCalls: diagnostics.prepareCalls, inPlaceUpdates: diagnostics.inPlaceUpdates, nodeCount: nodes.length })
    }
    engine.scene.background = new THREE.Color(live.current.daylight ? 0xc6e5f4 : 0x071525)
    engine.camera.position.set(20, 16, 24); engine.controls.target.set(0, -1.3, -1.6); engine.controls.update()
    engine.controls.minDistance = 8; engine.controls.maxDistance = 70
    engine.options.onSelect = data => { if (data) live.current.onSelect?.(data) }
    runtime.current = { engine, nodes, nodeById, defaultLabels: [], lowGpuFrame: null, lastTickAt: null, syncData, diagnostics }
    engine.setTick((t, dt) => {
      const { mode, selected: picked } = live.current
      const now = performance.now(), time = engine.lowGpu ? now / 1000 : t
      const frameDt = engine.lowGpu ? Math.min(0.15, runtime.current.lastTickAt == null ? dt : Math.max(0, (now - runtime.current.lastTickAt) / 1000)) : dt
      runtime.current.lastTickAt = now
      const background = live.current.daylight ? 0xc6e5f4 : 0x071525
      if (engine.scene.background?.getHex?.() !== background) engine.scene.background = new THREE.Color(background)
      const rain = live.current.rainMmH / 100, hydraulics = live.current.hydraulics
      sceneRoot.traverse(object => { const model = object.userData?.dispatchModel; model?.userData?.animate?.(time, frameDt, Math.max(rain, mode.id === 'storm' ? 0.65 : mode.id === 'backwater' ? 0.45 : 0)) })
      river?.update(time)
      pipes.forEach((pipe, index) => pipe.update(frameDt * (index === 0 ? mode.flow : 0.65 + rain * 1.8)))
      processFlows.forEach(flow => flow.update(frameDt * (0.45 + rain * 1.35)))
      weather?.update?.(time, frameDt, rain)
      if (outfallSpray) { const plume = mode.id === 'storm' ? 1 : mode.id === 'backwater' ? 0.55 : rain; outfallSpray.points.visible = plume > 0.16; outfallSpray.update(frameDt, plume) }
      river?.setLevel(THREE.MathUtils.damp(river.mesh.position.y, mode.river + (hydraulics?.flood?.riverBackwaterM || 0) * 0.22, 3, frameDt))
      transfers.forEach(ribbon => { ribbon.mesh.visible = mode.id === 'transfer'; if (ribbon.mesh.visible) ribbon.update(frameDt) })
      nodes.forEach(node => {
        node.halo.visible = picked?.kind === node.kind && keyOf(picked) === keyOf(node.item)
        if (node.liquid) {
          const stormRise = node.kind === 'pump' ? (hydraulics?.pump?.wetwellRiseM || 0) / node.depth : node.kind === 'storage' ? (hydraulics?.pump?.storageFillPct || 0) / 130 : 0
          const ratio = node.ratio == null ? (rain > 0 ? stormRise : 0.01) : clamp(node.ratio + mode.fill + stormRise * 0.28, 0.01, 0.97)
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
      const evolving = mode.id !== 'dry' || live.current.rainMmH > 0.5 || nodes.some(node => node.item.overflowing === true)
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
      weather?.dispose?.()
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
  useEffect(() => {
    const current = runtime.current
    if (!current) return
    const modules = current.engine.root.userData.dispatchModelModules || []
    modules.forEach(model => { try { model.userData?.setHydraulic?.(storm.hydraulics) } catch {} })
    current.engine.markActive(0)
  }, [rainMmH, storm.state?.durationH, daylight, storm.hydraulics])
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
    <TwinCanvas introScene="dispatch" className="drh3d-canvas" engineOpts={{ background: 0xc6e5f4, clipping: false, shadowRadius: 24 }} onEngineReady={onReady}
      extraTools={<div className="drh3d-controls"><span>本地推演工况</span>{MODES.map(mode => <button key={mode.id} type="button" aria-pressed={modeId === mode.id} className={modeId === mode.id ? 'is-active' : ''} onClick={() => setModeId(mode.id)}>{mode.name}</button>)}<button type="button" onClick={() => setDaylight(value => !value)}>{daylight ? '切换夜景' : '切换日景'}</button>{onClose && <button type="button" onClick={onClose}>返回 GIS</button>}</div>}
      legend={<><div>街道雨污管网 → 提升泵站与调蓄池 → 污水厂处理 → 排口拍门入河</div><div>蓝色流带：雨水主干管 · 青色流带：厂间转输 · 入河羽流：暴雨超越</div><div>厂负荷、湿井液位、池容和排口状态绑定实时数据；缺测如实显示暂无</div><div>本地降雨与水力过程为联调推演，标牌显示实时值</div>{!total && <div>暂无厂站池口数据</div>}</>} />
    <div className="drh3d-readonly">本地只读高程联调推演，不直接下发自控</div>
    <div className="drh3d-storm" data-blockers=""><StormSimBar scope="network" compact /><div className="drh3d-rain-levels" aria-label="六档降雨情景">{RAIN_LEVELS.map(level => <button key={level.value} type="button" aria-pressed={rainMmH === level.value} className={rainMmH === level.value ? 'is-active' : ''} onClick={() => storm.setParams({ rainMmH: level.value })}>{level.label}</button>)}</div></div>
    <div className="drh3d-selected">当前选中：{selected?.name || '无'} · {plants.length} 厂 / {pumps.length} 站 / {storages.length} 池 / {csos.length} 排口</div>
  </div>
}
