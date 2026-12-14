import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { TwinCanvas, WaterEffects } from '../../../components/twin3d'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { P } from '../../wwtp/twin3d/core/palette.js'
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

function buildNode(item, kind, x, z) {
  const group = new THREE.Group()
  group.position.set(x, 0, z)
  group.userData.__pickMeta = { ...item, kind }
  const pb = new PartBuilder(), ownedMaterials = []
  let liquid = null, ratio = null, bottom = -4, depth = 3.2
  if (kind === 'plant') {
    // 缺负荷只画灰色基座，不补造业务负荷。
    const height = item.load == null ? 0.16 : Math.max(0.03, clamp(item.load, 0, 200) / 100 * 3)
    const color = loadColor(item.load)
    const material = new THREE.MeshStandardMaterial({ color, emissive: color, emissiveIntensity: 0.16, roughness: 0.48 })
    ownedMaterials.push(material)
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
  pb.build(group)
  ownedMaterials.forEach(material => material.dispose())
  const halo = new THREE.Mesh(new THREE.RingGeometry(1.3, 1.42, 40), new THREE.MeshBasicMaterial({ color: P.sel, side: THREE.DoubleSide, depthTest: false }))
  halo.rotation.x = -Math.PI / 2; halo.position.y = kind === 'plant' || kind === 'pump' ? 0.2 : -0.65
  halo.userData.noPick = true; halo.visible = false; group.add(halo)
  return { item, kind, group, halo, liquid, ratio, bottom, depth }
}

export default function DispatchSandtable3D({ plants = EMPTY, pumps = EMPTY, storages = EMPTY, csos = EMPTY, selected = null, onSelect, onClose }) {
  const [modeId, setModeId] = useState('dry')
  const live = useRef(null), runtime = useRef(null)
  live.current = { selected, onSelect, mode: MODES.find(m => m.id === modeId) || MODES[0] }
  // 数据变化重建并释放上一场景；工况和选中状态仅更新现有场景。
  const sceneKey = useMemo(() => JSON.stringify([
    plants.map(item => [item.id, item.name, item.short, item.load]),
    pumps.map(item => [item.id, item.name, item.short, item.level, item.plantId]),
    storages.map(item => [item.id, item.name, item.short, item.rate, item.plantId]),
    csos.map(item => [item.id, item.name, item.short, item.overflowing]),
  ]), [plants, pumps, storages, csos])
  const onReady = useCallback(engine => {
    applyLowGpuRenderBudget(engine)
    const effects = [], pipes = [], nodes = [], transfers = []
    let river = null, loader = null
    const addEffect = (effect, parent = engine.root) => {
      const object = effect.mesh || effect.points || effect.group
      object.traverse(o => { o.userData.noPick = true })
      normalizeLowGpuMaterials(object, engine)
      parent.add(object); effects.push({ effect, object }); return effect
    }
    const addPipe = (points, opts = {}) => {
      const pipe = addEffect(WaterEffects.createFlowPipe(points, { radius: 0.12, color: P.lineWater, arrowColor: P.lineWaterArrow, ...opts }))
      pipes.push(pipe); return pipe
    }
    const records = [['plant', plants, -1.6], ['pump', pumps, 4.2], ['storage', storages, 1.15], ['cso', csos, -5.2]]
    const nodeTasks = records.flatMap(([kind, list, z]) => list.map((item, i) => ({ name: kind + '节点', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const node = buildNode(item, kind, rowX(i, list.length), z)
      const metric = kind === 'plant' ? '负荷 ' + value(item.load, '%') : kind === 'pump' ? '前池 ' + value(item.level, 'm') : kind === 'storage' ? '可用容积 ' + value(item.rate, '%') : item.overflowing == null ? '溢流状态暂无' : item.overflowing ? '实时溢流中' : '实时未溢流'
      node.label = { id: kind + ':' + keyOf(item), html: escape(item.short || item.name || kind) + '<br>' + escape(metric), anchor: node.group.position.clone().add(new THREE.Vector3(0, node.group.userData.labelY, 0)), priority: 2, onClick: () => live.current.onSelect?.({ ...item, kind }) }
      if (kind === 'cso') {
        const spray = addEffect(WaterEffects.createSprayJet({ count: engine.lowGpu ? 24 : 72, origin: [0, -0.7, -0.5], dir: [0, 0.12, -1], speed: 2.1, spread: 0.25, width: 0.8 }), node.group)
        const beacon = addEffect(WaterEffects.createBeaconRing({ radius: 0.8, height: 2.6, color: P.fault }), node.group)
        beacon.group.position.y = -0.5
        node.overflow = { spray, beacon }
      }
      normalizeLowGpuMaterials(node.group, engine)
      nodes.push(node)
      return node.group
    } })))
    const tasks = [{ name: '场景底座与河面', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const base = new THREE.Group(), pb = new PartBuilder()
      pb.box(21, 0.3, 18, 0, -4.5, 0, M.graphite)
      pb.box(20, 0.12, 2.2, 0, -0.12, -1.6, M.concreteDark)
      pb.box(20, 0.12, 1.8, 0, -0.12, 4.2, M.concreteDark)
      pb.box(20, 0.16, 2.8, 0, -2.5, -7.1, M.concreteDark)
      pb.build(base)
      river = WaterEffects.createWaterSurface({ width: 20, depth: 2.8, color: P.clarified, waveAmp: 0.06, segX: 24, segZ: 8 })
      river.mesh.position.set(0, -1.8, -7.1); addEffect(river, base)
      normalizeLowGpuMaterials(base, engine)
      return base
    } }, ...nodeTasks]
    const networkNodes = records.flatMap(([kind, list]) => list.map(item => ({ kind, id: keyOf(item) })))
    tasks.push({ name: '截流干管', build: async () => { await yieldLowGpuTask(engine); if (engine.disposed) return null; const pipe = addPipe([[-9, -3.6, 4.9], [-3, -3.45, 4.9], [3, -3.3, 4.9], [9, -3.15, 4.9]], { radius: 0.2 }); const group = pipe.mesh; group.removeFromParent(); normalizeLowGpuMaterials(group, engine); return group } })
    for (const item of networkNodes.filter(n => n.kind === 'pump' || n.kind === 'storage')) tasks.push({ name: '厂站连接支管', build: async () => {
      await yieldLowGpuTask(engine)
      if (engine.disposed) return null
      const node = nodes.find(value => value.kind === item.kind && keyOf(value.item) === item.id)
      const plant = node && nodes.find(value => value.kind === 'plant' && keyOf(value.item) === String(node.item.plantId ?? ''))
      if (!node || !plant) return null
      const pipe = addPipe([[node.group.position.x, -2.5, node.group.position.z], [node.group.position.x, -1.2, 0], [plant.group.position.x, 0.2, -1.6]])
      return pipe.mesh
    } })
    for (let index = 1; index < plants.length; index++) tasks.push({ name: '厂间转输流线', build: async () => {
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
    const refreshLabels = () => {
      const defaultLabels = [nodes.find(node => node.kind === 'plant'), ...nodes.filter(node => node.kind !== 'plant').slice(0, 4)].filter(node => node?.label).map(node => node.label)
      const picked = nodes.find(node => node.kind === live.current.selected?.kind && keyOf(node.item) === keyOf(live.current.selected))
      const labels = [...defaultLabels]
      if (picked?.label && !labels.some(label => label.id === picked.label.id)) labels.push(picked.label)
      engine.setLabels(labels)
      runtime.current.defaultLabels = defaultLabels
      if (picked) { const target = picked.group.position.clone(); engine.flyTo(target.clone().add(new THREE.Vector3(9, 8, 12)), target, 0.6) }
    }
    engine.camera.position.set(20, 16, 24); engine.controls.target.set(0, -0.5, -0.5); engine.controls.update()
    engine.controls.minDistance = 8; engine.controls.maxDistance = 70
    engine.options.onSelect = data => { if (data) live.current.onSelect?.(data) }
    runtime.current = { engine, nodes, defaultLabels: [], lowGpuFrame: null, lastTickAt: null }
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
    loader = engine.mountProgressive(tasks, { onePerFrame: true, onDone: refreshLabels })
    // TwinCanvas 管理引擎生命周期；独立水效先移除并释放，避免重复释放纹理。
    const dispose = engine.dispose.bind(engine)
    engine.dispose = () => {
      if (engine.disposed) return
      loader?.cancel()
      if (runtime.current?.lowGpuFrame != null) window.clearTimeout(runtime.current.lowGpuFrame)
      engine.setTick(null)
      effects.forEach(({ effect, object }) => {
        object.traverse(child => child.userData.__lowGpuSourceGeometry?.dispose())
        object.removeFromParent(); effect.dispose()
      })
      if (runtime.current?.engine === engine) runtime.current = null
      dispose()
      engine.renderer.forceContextLoss()
    }
    engine.refreshShadow()
  }, [plants, pumps, storages, csos])
  useEffect(() => {
    const current = runtime.current
    if (!current) return
    if (modeId === 'dry' && current.lowGpuFrame != null) { window.clearTimeout(current.lowGpuFrame); current.lowGpuFrame = null }
    current.engine.markActive(0)
  }, [modeId, sceneKey])
  useEffect(() => {
    const current = runtime.current
    if (!current) return
    const node = current.nodes.find(n => n.kind === selected?.kind && keyOf(n.item) === keyOf(selected))
    const labels = [...current.defaultLabels]
    if (node?.label && !labels.some(label => label.id === node.label.id)) labels.push(node.label)
    current.engine.setLabels(labels)
    if (!node) return
    const target = node.group.position.clone()
    current.engine.flyTo(target.clone().add(new THREE.Vector3(9, 8, 12)), target, 0.6)
  }, [selected, sceneKey])
  const total = plants.length + pumps.length + storages.length + csos.length
  return <div className="drh3d-stage">
    <TwinCanvas introScene="dispatch" key={sceneKey} className="drh3d-canvas" engineOpts={{ background: P.bg, clipping: false, shadowRadius: 24 }} onEngineReady={onReady}
      extraTools={<div className="drh3d-controls"><span>本地推演工况</span>{MODES.map(mode => <button key={mode.id} type="button" aria-pressed={modeId === mode.id} className={modeId === mode.id ? 'is-active' : ''} onClick={() => setModeId(mode.id)}>{mode.name}</button>)}{onClose && <button type="button" onClick={onClose}>返回 GIS</button>}</div>}
      legend={<><div>地面厂负荷 → 地下提升湿井 / 调蓄舱 → CSO → 受纳河道</div><div>高程为相对地面剖面示意，厂属连线为关系示意；缺测显示暂无</div><div>柱高 / 色阶：实时厂负荷；蓝舱：占用水量；空舱：可用容积</div><div>工况水位、倒流及 CSO 光效为本地推演；标牌保留实时值</div>{!total && <div>暂无厂站池口数据</div>}</>} />
    <div className="drh3d-readonly">本地只读高程联调推演，不直接下发自控</div>
    <div className="drh3d-selected">当前选中：{selected?.name || '无'} · {plants.length} 厂 / {pumps.length} 站 / {storages.length} 池 / {csos.length} 排口</div>
  </div>
}
