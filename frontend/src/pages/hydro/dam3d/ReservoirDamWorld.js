import * as THREE from 'three'
import { TwinEngine, WaterEffects } from '../../../components/twin3d'
import { P, C, rgba } from '../../wwtp/twin3d/core/palette.js'

const modules = import.meta.glob('./models/*.js')
const releaseModel = group => {
  const geometries = new Set(), materials = new Set(), textures = new Set()
  group?.traverse(object => { if (object.geometry) geometries.add(object.geometry); for (const material of [object.material].flat()) if (material) materials.add(material) })
  for (const material of materials) { for (const value of Object.values(material)) if (value?.isTexture) textures.add(value); material.dispose() }
  geometries.forEach(geometry => geometry.dispose()); textures.forEach(texture => texture.dispose())
}
const MODEL_IDS = ['hyd_terrain_lake', 'hyd_dam_spillway', 'hyd_gate_discharge']
const clamp = (v, min, max) => Math.min(max, Math.max(min, Number.isFinite(+v) ? +v : min))
const n = (v, fallback = 0) => v != null && v !== '' && Number.isFinite(+v) ? +v : fallback
const esc = value => String(value ?? '').replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;').replaceAll("'", '&#39;')
const LOW_GPU_FRAME_MS = 1000 / 12

export const RESERVOIR_VIEWS = Object.freeze({
  all: { name: '枢纽全景', position: new THREE.Vector3(150, 105, 165), target: new THREE.Vector3(0, 5, 0) },
  spillway: { name: '溢洪道闸门', position: new THREE.Vector3(54, 38, 42), target: new THREE.Vector3(0, 9, 0) },
  stilling: { name: '消力池泄洪', position: new THREE.Vector3(88, 28, 34), target: new THREE.Vector3(21, 3, 0) },
  corridor: { name: '大坝X光廊道', position: new THREE.Vector3(48, 19, 52), target: new THREE.Vector3(0, 8, 0) },
  basin: { name: '库区鸟瞰', position: new THREE.Vector3(-88, 96, 42), target: new THREE.Vector3(-27, 8, 0) },
})

function numberFor(mapping, name) {
  return Object.keys(mapping || {}).find(key => key.endsWith('/' + name + '.js'))
}

// 模型文件尚未生成或单个模型构建失败时，保留该工段的本地可视几何。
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
    this.root = new THREE.Group()
    this.root.name = 'reservoir-dam-hub'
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
    this.lowGpuFrame = null
    this.detailsReady = false
    this.labelsReady = false
  }

  async build() {
    const loaded = []
    // Minimal basin and dam provide an immediate frame while modules are fetched.
    const placeholderStarted = performance.now()
    for (const id of MODEL_IDS.slice(0, 2)) { const model = buildFallback(id); this.modelGroups[id] = model; this.models.push(model); this.root.add(model) }
    this.engine._recordTiming?.('reservoir-placeholder-build', { duration: Math.round(performance.now() - placeholderStarted), models: this.models.length })
    const tasks = MODEL_IDS.map(id => ({ name: id, priority: 2, build: async () => {
      const path = numberFor(modules, id)
      let instance = null
      if (path) {
        try {
          const mod = await modules[path]()
          if (this.disposed) return null
          const api = mod.default || mod
          if (typeof api.build === 'function') instance = api.build({ reservoir: this.props.reservoir, feature: this.props.feature, gate: this.props.gate })
          else if (typeof mod.build === 'function') instance = mod.build({ reservoir: this.props.reservoir, feature: this.props.feature, gate: this.props.gate })
          if (!instance?.isObject3D) instance = null
        } catch {
          instance = null
        }
      }
      const model = instance || buildFallback(id)
      if (this.disposed) { releaseModel(model); return null }
      model.name ||= id
      const previous = this.modelGroups[id]
      if (previous) { previous.removeFromParent(); this.models = this.models.filter(value => value !== previous); releaseModel(previous) }
      this.modelGroups[id] = model
      this.models.push(model)
      loaded.push({ id, fallback: !instance })
      model.userData?.updateState?.(this.state)
      return model
    } }))
    tasks.push({ name: '泄洪喷雾、天气与标签', priority: 3, build: () => { this.detailsReady = true; this.labelsReady = true; this.syncState(); this.installWeather(); return null } })
    this.loader = this.engine.mountProgressive(tasks, { root: this.root, batchMs: 1, onePerFrame: true, onProgress: progress => {
      if (this.disposed) return
      this.props.onLoadProgress?.(progress)
      this.engine.markActive?.()
    }, onError: error => this.props.onLoadError?.(error) })
    this.syncState()
    this.installTick()
    this.engine.setViews(RESERVOIR_VIEWS)
    this.engine.goView('all', true)
    this.engine.refreshShadow?.()
    this.engine.markActive?.()
    return { models: loaded }
  }

  installWeather() {
    if (!this.detailsReady || this.weather || !WaterEffects.createWeatherAtmosphere) return
    try {
      this.weather = WaterEffects.createWeatherAtmosphere?.(this.engine.scene, { area: [130, 90], height: 38, count: this.engine.lowGpu ? 36 : 360 }) || null
      if (this.weather?.group && this.weather.group.parent !== this.root) this.root.add(this.weather.group)
    } catch { this.weather = null }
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
    for (const model of this.models) model.userData?.updateState?.(this.state)
    const { name, state: status } = reservoir
    if (this.labelsReady) this.engine.setLabels([
      { id: 'dam-name', priority: 12, anchor: new THREE.Vector3(-1, 23, -31), html: '<b>' + esc(name || '水库') + '</b><br/><span>' + esc(status || '运行状态未知') + '</span>' },
      { id: 'dam-water-level', priority: 10, anchor: new THREE.Vector3(-19, hydro.levelNorm * 14 + 4, 0), html: '<b>当前水位 ' + hydro.level.toFixed(2) + ' m</b><br/><span>汛限 ' + n(hydro.levels.floodLimit).toFixed(2) + ' m</span>' },
      { id: 'dam-gate-flow', priority: 9, anchor: new THREE.Vector3(4, 19, 0), html: '<b>闸门开度 ' + openingPct.toFixed(1) + '%</b><br/><span>曲线泄量 ' + outflow.toFixed(1) + ' m³/s</span>' },
    ])
    if (this.detailsReady && !this.spray && this.state.dischargeIntensity > 0 && WaterEffects?.createSprayJet) {
      try {
        this.spray = WaterEffects.createSprayJet({
          count: this.engine.lowGpu ? 48 : 130, origin: [11, 2.4, 0], dir: [0.86, 0.27, 0], spread: 0.44, speed: 5 + this.state.dischargeIntensity * 5,
          width: 7, color: P.effluentHi || P.bubble || 0xb3ecf5,
        })
        this.root.add(this.spray.points)
      } catch {
        this.spray = null
      }
    }
    if (this.spray) this.spray.update(0, this.state.dischargeIntensity)
    this.installWeather()
  }

  setRoofCut(value) { this.engine.setRoofCut(!!value) }
  setShellOpacity(value) { this.engine.setShellOpacity(clamp(value, 0.12, 1)) }
  setClip(value) { this.engine.setClipY(value == null ? null : n(value)) }
  goView(key) { this.engine.goView(key) }
  startPatrol(onChange) {
    const keys = ['basin', 'spillway', 'stilling']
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
    this.disposed = true
    cancelAnimationFrame(this.startFrame)
    if (this.lowGpuFrame != null) window.clearTimeout(this.lowGpuFrame); this.lowGpuFrame = null
    this.loader?.cancel()
    this.engine.setTick(null)
    this.spray?.dispose()
    this.weather?.dispose?.()
    this.spray?.points.removeFromParent()
    for (const model of this.models) releaseModel(model)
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
