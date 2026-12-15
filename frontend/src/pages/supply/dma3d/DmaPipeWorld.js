import * as THREE from 'three'
import { P } from '../../wwtp/twin3d/core/palette.js'
import { M } from '../../wwtp/twin3d/core/materials.js'
import { PartBuilder } from '../../wwtp/twin3d/core/builder.js'
import { WaterEffects } from '../../../components/twin3d/index.js'

const PIPE_LIMIT = 20 // 静态材质合并 + 20 管段 + HGL/特效：含透明面渲染仍不超过 60 draw calls。
const FALLBACK = [
  { id: 'demo-main-a', tier: 1, pressMPa: 0.45, path: [[-21, 0], [-8, 0]] },
  { id: 'demo-main-b', tier: 1, pressMPa: 0.4, path: [[-8, 0], [7, 0]] },
  { id: 'demo-main-c', tier: 1, pressMPa: 0.37, path: [[7, 0], [20, 0]] },
  { id: 'demo-branch-n', tier: 2, pressMPa: 0.33, path: [[-8, 0], [-8, 12], [4, 12]] },
  { id: 'demo-branch-s', tier: 2, pressMPa: 0.3, path: [[7, 0], [7, -12], [18, -12]] },
  { id: 'demo-house-n1', tier: 3, pressMPa: 0.26, path: [[-5, 12], [-5, 17]] },
  { id: 'demo-house-n2', tier: 3, pressMPa: 0.24, path: [[3, 12], [3, 17]] },
  { id: 'demo-house-s1', tier: 3, pressMPa: 0.22, path: [[11, -12], [11, -17]] },
  { id: 'demo-house-s2', tier: 3, pressMPa: 0.2, path: [[17, -12], [17, -17]] },
]
const clamp = (v, lo = 0.15, hi = 0.55) => THREE.MathUtils.clamp(v, lo, hi)
const number = (v, fallback) => v != null && v !== '' && Number.isFinite(Number(v)) ? Number(v) : fallback
const key = value => value == null ? '' : String(value)
const escape = value => String(value ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c])
const PRESSURE_STOPS = [new THREE.Color(0x2563eb), new THREE.Color(0x22d3ee), new THREE.Color(0xef4444)]
const PRESSURE_COLOR = new THREE.Color()
function pressureColor(p) {
  const scaled = clamp((p - 0.15) / 0.4, 0, 1) * 2, segment = Math.min(1, Math.floor(scaled))
  return PRESSURE_COLOR.copy(PRESSURE_STOPS[segment]).lerp(PRESSURE_STOPS[segment + 1], scaled - segment)
}
function setPipePressureGradient(fx, inlet, outlet) {
  const geometry = fx.mesh.geometry, segments = geometry.parameters?.tubularSegments || 32
  let colors = geometry.getAttribute('color')
  if (!colors) { colors = new THREE.Float32BufferAttribute(new Float32Array(geometry.attributes.position.count * 3), 3); geometry.setAttribute('color', colors) }
  const radialSegments = geometry.parameters?.radialSegments || 10
  for (let i = 0; i <= segments; i++) {
    const color = pressureColor(inlet + (outlet - inlet) * i / segments)
    for (let j = 0; j <= radialSegments; j++) colors.setXYZ(i * (radialSegments + 1) + j, color.r, color.g, color.b)
  }
  colors.needsUpdate = true; fx.mesh.material.vertexColors = true; fx.mesh.material.color.setHex(0xffffff); fx.mesh.material.needsUpdate = true
}
function createDmaSpray(count) {
  const particles = Array.from({ length: count }, () => ({ age: Math.random(), seed: Math.random() }))
  const origin = [0, 0.25, 0], direction = [0.12, 1, 0.08], directionLength = Math.hypot(...direction)
  direction[0] /= directionLength; direction[1] /= directionLength; direction[2] /= directionLength
  let side = [-direction[1], direction[0], 0], sideLength = Math.hypot(...side)
  if (sideLength < 0.01) { side = [1, 0, 0]; sideLength = 1 }
  side[0] /= sideLength; side[1] /= sideLength; side[2] /= sideLength
  const positions = new Float32Array(count * 3), geometry = new THREE.BufferGeometry()
  geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3))
  const material = new THREE.PointsMaterial({ color: P.effluentHi, size: 0.13, transparent: true, opacity: 0.9, depthWrite: false, sizeAttenuation: true })
  const points = new THREE.Points(geometry, material)
  const update = (dt = 0, intensity = 1) => {
    const power = Math.max(0, intensity), speed = 10 * (0.4 + power * 0.6)
    particles.forEach((particle, i) => {
      particle.age += dt * (0.35 + power * 0.85)
      if (particle.age > 1 || particle.age < 0) particle.age = Math.random() * 0.18
      const t = particle.age * (1.4 / Math.max(0.3, power)), spread = (particle.seed - 0.5) * 0.9 * (0.3 + t) + (particle.seed - 0.5) * 0.6
      const offset = i * 3
      positions[offset] = origin[0] + direction[0] * speed * t + side[0] * spread
      positions[offset + 1] = origin[1] + direction[1] * speed * t + side[1] * spread - 4.9 * t * t
      positions[offset + 2] = origin[2] + direction[2] * speed * t + side[2] * spread
    })
    geometry.attributes.position.needsUpdate = true
    geometry.setDrawRange(0, Math.floor(count * Math.min(1, power)))
  }
  update(0, 1)
  return { points, update, dispose() { geometry.dispose(); material.dispose() } }
}

function topology(pipes, burst) {
  const valid = (Array.isArray(pipes) ? pipes : []).filter(p => p && Array.isArray(p.path)).map(p => ({ ...p,
    path: p.path.filter(c => Array.isArray(c) && c.length >= 2 && Number.isFinite(Number(c[0])) && Number.isFinite(Number(c[1]))),
  })).filter(p => p.path.length > 1 && p.path.some(c => c[0] !== p.path[0][0] || c[1] !== p.path[0][1]))
  const isDemo = !valid.length, source = isDemo ? FALLBACK : valid
  const affected = new Set((burst?.affectedPipeIds || []).map(key)), selected = key(burst?.pipe?.id)
  // 优先保留选中管段与影响管段，再补充同分区相邻管段；大管网保持固定渲染预算。
  const ranked = source.map((p, i) => ({ p, i, priority: key(p.id) === selected ? 0 : affected.has(key(p.id)) ? 1 : 2 }))
  ranked.sort((a, b) => a.priority - b.priority || a.i - b.i)
  const chosen = ranked.slice(0, PIPE_LIMIT).map(x => x.p)
  const xs = chosen.flatMap(p => p.path.map(c => Number(c[0]))), zs = chosen.flatMap(p => p.path.map(c => Number(c[1])) )
  const minX = Math.min(...xs), maxX = Math.max(...xs), minZ = Math.min(...zs), maxZ = Math.max(...zs)
  const longitudeScale = isDemo ? 1 : Math.max(0.1, Math.cos((minZ + maxZ) / 2 * Math.PI / 180))
  const scale = isDemo ? 1 : 38 / Math.max((maxX - minX) * longitudeScale, maxZ - minZ, 0.000001)
  return { isDemo, total: source.length, pipes: chosen.map((p, i) => ({ ...p,
    id: p.id ?? 'local-' + i, pickable: !isDemo && p.id != null,
    name: p.name || ['DMA 干管', '分区支管', '入户监测管'][(p.tier || 2) - 1] || '监测管段',
    tier: p.tier || (number(p.diameter, 200) >= 400 ? 1 : number(p.diameter, 200) >= 150 ? 2 : 3),
    pressure: clamp(number(p.pressMPa, [0.42, 0.34, 0.26][i % 3])),
    points: p.path.map(c => new THREE.Vector3(isDemo ? Number(c[0]) : (Number(c[0]) - (minX + maxX) / 2) * longitudeScale * scale, -0.38, isDemo ? Number(c[1]) : ((minZ + maxZ) / 2 - Number(c[1])) * scale)),
  })) }
}

// PartBuilder 克隆源几何后即可释放临时原件，材质库 M 保持只读。
class OwnedBuilder extends PartBuilder {
  add(geometry, ...args) { try { return super.add(geometry, ...args) } finally { geometry.dispose() } }
}
function releaseTree(root) {
  const geometries = new Set(), materials = new Set(), textures = new Set()
  root.traverse(o => {
    if (o.geometry) geometries.add(o.geometry)
    for (const m of Array.isArray(o.material) ? o.material : [o.material]) if (m) materials.add(m)
  })
  for (const m of materials) { Object.values(m).forEach(v => { if (v?.isTexture) textures.add(v) }); m.dispose() }
  geometries.forEach(g => g.dispose()); textures.forEach(t => t.dispose()); root.clear()
}
function buildStations(root, locations, startIndex = 0) {
  const b = new OwnedBuilder(), y = -0.38
  locations.forEach((p, index) => {
    const i = index + startIndex, { x, z } = p
    b.cyl(1.35, 0.22, x, -0.75, z, M.concreteDark, 24)
    // 四周井壁留出开口；地下阀体、法兰与仪表可见。
    for (const dz of [-0.9, 0.9]) b.box(2.3, 0.85, 0.16, x, -0.65, z + dz, M.concreteLight)
    for (const dx of [-0.58, 0.58]) {
      b.cyl(0.39, 0.13, x + dx, y, z, M.steel, 20, 0, 0, Math.PI / 2)
      for (let j = 0; j < 6; j++) {
        const a = j * Math.PI / 3
        b.cyl(0.045, 0.17, x + dx, y + Math.cos(a) * 0.3, z + Math.sin(a) * 0.3, M.chrome, 6, 0, 0, Math.PI / 2)
      }
    }
    b.cyl(0.29, 1.05, x, y, z, M.blue, 20, 0, 0, Math.PI / 2)
    if (i < 2) {
      b.cyl(0.15, 0.7, x, 0, z, M.steel, 16)
      b.cyl(0.34, 0.08, x, 0.38, z, i === 0 ? M.red : M.cyan, 24)
      b.box(0.46, 0.24, 0.22, x + 0.65, 0.16, z, M.graphite)
      b.box(0.37, 0.015, 0.16, x + 0.65, 0.405, z, M.screen)
    } else {
      b.box(0.55, 0.52, 0.42, x, -0.18, z, M.graphite)
      b.box(0.34, 0.02, 0.24, x, 0.35, z, M.screen)
      b.cyl(0.035, 0.65, x + 0.2, 0.55, z, M.chrome, 8)
    }
  })
  b.build(root, { shadow: false })
}
const HGL_STOPS = PRESSURE_STOPS
const HGL_COLOR = new THREE.Color()
function setHglColor(value) {
  const t = clamp((value - 0.15) / 0.4, 0, 1), segment = Math.min(2, Math.floor(t * 3))
  return HGL_COLOR.copy(HGL_STOPS[segment]).lerp(HGL_STOPS[segment + 1], t * 3 - segment)
}
function makeHgl(root, pipes) {
  const segmentsX = 28, segmentsZ = 22
  const geometry = new THREE.PlaneGeometry(43, 35, segmentsX, segmentsZ); geometry.rotateX(-Math.PI / 2)
  const positions = geometry.attributes.position, colors = new THREE.Float32BufferAttribute(new Float32Array(positions.count * 3), 3)
  geometry.setAttribute('color', colors)
  const samples = pipes.flatMap(pipe => pipe.points.map(point => ({ point, pipe })))
  const material = new THREE.MeshBasicMaterial({ vertexColors: true, transparent: true, opacity: 0.26, side: THREE.DoubleSide, depthWrite: false, forceSinglePass: true })
  const mesh = new THREE.Mesh(geometry, material); mesh.userData.noPick = true; mesh.name = 'HGL pressure head'; root.add(mesh)
  const initial = pipes.length ? pipes.reduce((sum, pipe) => sum + pipe.pressure, 0) / pipes.length : 0.3, initialColor = setHglColor(initial)
  for (let i = 0; i < positions.count; i++) { positions.setY(i, 0.5 + initial * 1e6 / (1000 * 9.81) * 0.16); colors.setXYZ(i, initialColor.r, initialColor.g, initialColor.b) }
  let frame = 0, generation = 0
  const update = pressureOf => {
    cancelAnimationFrame(frame); const run = ++generation; let row = 0
    const updateRow = () => {
      if (run !== generation) return
      const stop = Math.min(segmentsZ + 1, row + 1)
      for (; row < stop; row++) for (let column = 0; column <= segmentsX; column++) {
        const i = row * (segmentsX + 1) + column, x = positions.getX(i), z = positions.getZ(i)
        let weights = 0, pressure = 0
        for (const sample of samples) { const w = 1 / (0.3 + (sample.point.x - x) ** 2 + (sample.point.z - z) ** 2); pressure += pressureOf(sample.pipe) * w; weights += w }
        const value = clamp(pressure / weights), color = setHglColor(value)
        // p/(rho*g) 转水头米，再按沙盘竖向比例 0.16 展示。
        positions.setY(i, 0.5 + value * 1e6 / (1000 * 9.81) * 0.16); colors.setXYZ(i, color.r, color.g, color.b)
      }
      positions.needsUpdate = true; colors.needsUpdate = true
      if (row <= segmentsZ) frame = requestAnimationFrame(updateRow)
      else { geometry.computeBoundingSphere(); frame = 0 }
    }
    updateRow()
  }
  update.cancel = () => { generation++; cancelAnimationFrame(frame); frame = 0 }
  return update
}

export function createDmaPipeWorld(engine, { pipes = [], burst = null, mode = 'normal', inletPressure = 0.42, onPickPipe } = {}) {
  const world = new THREE.Group(); world.name = 'DMA Hydraulic World'; engine.root.add(world)
  const effects = [], labels = [], flows = [], tasks = [], valveWarnings = []; let loader, updateHgl, spray, beacon, alarmLabel
  let disposed = false, state = { burst, mode, inletPressure }, incident, affected = new Set()
  const dispose = () => {
    if (disposed) return
    disposed = true; loader?.cancel(); updateHgl?.cancel?.(); engine.setTick(null)
    labels.forEach(label => engine.labels.remove(label))
    effects.forEach(fx => { (fx.mesh || fx.points || fx.group)?.removeFromParent(); fx.dispose() })
    releaseTree(world); world.removeFromParent()
  }
  try {
    const topologyData = topology(pipes, burst), data = topologyData.pipes
    // 阴影额外渲染会放大 draw calls；此沙盘通过实体材质与环境光呈现。
    engine.renderer.shadowMap.enabled = false
    const ground = new OwnedBuilder()
    ground.box(49, 0.45, 41, 0, -1.55, 0, M.concreteDark)
    ground.box(48, 0.06, 40, 0, -1.07, 0, M.asphalt)
    for (const [x, z] of [[-19, -14], [20, 14], [-19, 14]]) {
      ground.box(5, 0.18, 5, x, -0.95, z, M.grass)
      ground.box(2.5, 1.5, 2.5, x, -0.77, z, M.concreteLight)
      ground.box(2.7, 0.12, 2.7, x, 0.73, z, M.navy)
    }
    ground.build(world, { shadow: false })
    const trenchMat = M.glass.clone(); trenchMat.opacity = 0.1; trenchMat.forceSinglePass = true
    const trench = new THREE.Mesh(new THREE.BoxGeometry(46, 0.9, 38), trenchMat)
    trench.position.y = -0.5; trench.userData.noPick = true; world.add(trench)
    const grid = new THREE.GridHelper(48, 16, P.steelBlue, P.graphite); grid.position.y = -1.02; world.add(grid)
    const locations = [data[0].points[0], data[Math.min(1, data.length - 1)].points[0], data[data.length - 1].points.at(-1)]
    locations.forEach((point, index) => tasks.push({ name: ['减压阀井', '流量计井', '声学监测井'][index], build: () => { const stage = new THREE.Group(); buildStations(stage, [point], index); world.add(stage); return stage } }))
    locations.forEach((point, i) => labels.push(engine.labels.add({ id: 'dma-station-' + i, anchor: point.clone().setY(1), priority: 8,
      html: '<b>' + ['PRV 减压阀井', '电磁流量计井', '声学漏损监测'][i] + '</b>', cls: 'dma3d-station' })))
    tasks.push({ name: '水力水头曲面', build: () => { updateHgl = makeHgl(world, data); return null } })
    data.forEach(pipe => tasks.push({ name: '分区管道 ' + pipe.name, build: () => {
      const fx = WaterEffects.createFlowPipe(pipe.points.map(p => p.toArray()), { radius: pipe.tier === 1 ? 0.3 : pipe.tier === 2 ? 0.2 : 0.12, color: 0xffffff, arrowColor: P.lineWaterArrow, speed: 1 })
      setPipePressureGradient(fx, pipe.pressure, Math.max(0.15, pipe.pressure - 0.05))
      fx.mesh.userData.__pickMeta = pipe
      world.add(fx.mesh); effects.push(fx)
      const label = labels.length < 13 ? engine.labels.add({ id: 'dma-pipe-' + key(pipe.id), anchor: new THREE.LineCurve3(pipe.points[0], pipe.points.at(-1)).getPoint(0.5).setY(0.2), priority: 3,
        html: '<b>' + escape(pipe.name) + '</b>', cls: 'dma3d-pipe-label', onClick: () => { if (pipe.pickable) onPickPipe?.(pipe.id) } }) : null
      if (label) labels.push(label)
      flows.push({ fx, pipe, label }); return fx.mesh
    } }))
    tasks.push({ name: '爆管喷流与预警雷达', build: () => {
    spray = createDmaSpray(engine.lowGpu ? 100 : 300)
    beacon = WaterEffects.createBeaconRing({ radius: 1.4, height: 14, color: P.fault })
    beacon.group.children.forEach(o => { if (o.material) o.material.forceSinglePass = true })
    world.add(spray.points, beacon.group); effects.push(spray, beacon)
    alarmLabel = engine.labels.add({ id: 'dma-incident', anchor: new THREE.Vector3(), priority: 12, html: '爆管推演', cls: 'dma3d-alarm-label' }); labels.push(alarmLabel); return null
    } })
    tasks.push({ name: '必关阀门警示', build: () => {
      ;(burst?.primaryValves || []).slice(0, engine.lowGpu ? 2 : 4).forEach((valve, index) => {
        const pipe = data.find(item => key(item.id) === key(valve.pipeId)) || data.find(item => key(item.id) === key(burst?.pipe?.id))
        if (!pipe) return
        const valveLng = Number(valve.lng), valveLat = Number(valve.lat)
        let nearest = 0, distance = Infinity
        if (Number.isFinite(valveLng) && Number.isFinite(valveLat)) pipe.path.forEach((coord, i) => {
          const d = (Number(coord[0]) - valveLng) ** 2 + (Number(coord[1]) - valveLat) ** 2
          if (d < distance) { distance = d; nearest = i }
        })
        const point = pipe.points[nearest].clone()
        const ring = new THREE.Mesh(new THREE.RingGeometry(0.78, 1.02, 32), new THREE.MeshBasicMaterial({ color: P.fault, transparent: true, opacity: 0.9, side: THREE.DoubleSide, depthWrite: false }))
        ring.rotation.x = -Math.PI / 2; ring.position.copy(point).setY(-0.02); ring.userData.noPick = true; ring.visible = false; world.add(ring)
        const label = engine.labels.add({ id: 'dma-must-close-' + key(valve.id ?? index), anchor: point.clone().setY(1.15), priority: 11, html: '<b>必关阀 ' + escape(valve.code || valve.name || '') + '</b>', cls: 'dma3d-valve-alert' })
        label.hidden = true; labels.push(label); valveWarnings.push({ ring, label })
      })
      return null
    } })
    const pressureOf = pipe => {
      const loss = state.mode === 'burst' ? (affected.has(key(pipe.id)) ? 0.13 : 0.04) : state.mode === 'isolate' && affected.has(key(pipe.id)) ? 0.25 : 0
      return clamp(pipe.pressure + number(state.inletPressure, 0.42) - 0.42 - loss)
    }
    const applyScenario = () => {
      if (!spray || !beacon || !alarmLabel || !updateHgl) return
      incident = data.find(p => key(p.id) === key(state.burst?.pipe?.id)) || data.find(p => p.tier === 2) || data[0]
      affected = new Set((state.burst?.affectedPipeIds || []).map(key))
      // 空数据演示隔离支管及下游入户；有分析数据则严格采用分析返回的影响集。
      if (!state.burst?.affectedPipeIds?.length) data.filter(p => topologyData.isDemo ? p.tier > 1 && Math.sign(p.points.at(-1).z) === Math.sign(incident.points.at(-1).z) : p.id === incident.id).forEach(p => affected.add(key(p.id)))
      affected.add(key(incident.id))
      const point = new THREE.CatmullRomCurve3(incident.points).getPoint(0.5)
      spray.points.position.copy(point); beacon.group.position.copy(point).setY(-0.05)
      alarmLabel.anchor.copy(point).setY(2)
      alarmLabel.hidden = state.mode === 'normal'
      engine.labels.setHtml(alarmLabel, '<b>' + (state.mode === 'isolate' ? '关阀隔离 · 影响片区' : '爆管点 · 高速喷水') + '</b>')
      spray.points.visible = state.mode === 'burst'; beacon.group.visible = state.mode !== 'normal'
      valveWarnings.forEach(({ ring, label }) => { const active = state.mode !== 'normal'; ring.visible = active; label.hidden = !active })
      flows.forEach(({ fx, pipe, label }) => {
        const pressure = pressureOf(pipe), flow = Number(pipe.flowM3h)
        const drop = Number.isFinite(flow) ? Math.min(0.08, Math.max(0.025, flow / 10000)) : 0.05
        setPipePressureGradient(fx, pressure, Math.max(0.15, pressure - drop))
        if (label) {
          engine.labels.setHtml(label, '<b>' + escape(pipe.name) + '</b><span> ' + pressure.toFixed(3) + ' MPa · ' + (Number.isFinite(flow) ? flow.toFixed(1) : '--') + ' m³/h</span>')
          engine.labels.setClass(label, 'dma3d-isolated', state.mode === 'isolate' && affected.has(key(pipe.id)))
        }
      })
      updateHgl(pressureOf); engine.markActive()
    }
    loader = engine.mountProgressive(tasks, { root: world, onePerFrame: true, onDone: applyScenario })
    engine.options.onSelect = meta => { if (meta?.pickable) onPickPipe?.(meta.id) }
    engine.flyTo(new THREE.Vector3(44, 35, 44), new THREE.Vector3(0, 1, 0), 0)
    engine.controls.maxDistance = 140; engine.controls.minDistance = 16
    engine.setTick((t, dt) => {
      const flash = 0.5 + 0.5 * Math.sin(t * 6)
      flows.forEach(({ fx, pipe }) => {
        const closed = state.mode === 'isolate' && affected.has(key(pipe.id))
        fx.update(closed ? 0 : dt)
        fx.mesh.material.emissive.setHex(closed ? P.fault : P.lineWaterArrow)
        fx.mesh.material.emissiveIntensity = closed ? 0.25 + flash * 0.8 : 0.48
      })
      valveWarnings.forEach(({ ring }, index) => { if (ring.visible) ring.material.opacity = 0.45 + 0.45 * (0.5 + 0.5 * Math.sin(t * 4 + index)) })
      if (spray?.points.visible) spray.update(dt, clamp(state.inletPressure / 0.42, 0.4, 1.3))
      if (beacon?.group.visible) beacon.update(t, true)
    })
    return { total: topologyData.total, rendered: data.length, isDemo: topologyData.isDemo,
      setScenario(next) { if (!disposed) { state = { ...state, ...next }; applyScenario() } },
      dispose() { engine.options.onSelect = undefined; dispose() },
    }
  } catch (error) { dispose(); throw error }
}
