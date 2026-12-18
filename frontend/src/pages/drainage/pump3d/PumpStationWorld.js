import * as THREE from 'three'
import { WaterEffects } from '../../../components/twin3d'
import { P, C } from '../../wwtp/twin3d/core/palette.js'
import { applyLowGpuRenderBudget, mountLowGpuScene, startLowGpuAnimation } from './lowGpuRuntime.js'

const MODEL_LOADERS = import.meta.glob('./models/*.js')
const MODEL_NAMES = ['ps_wetwell', 'ps_pumps_crane', 'ps_storage_tank', 'ps_prefab']
const VIEWS = { all: '站区全景', wetwell: '前池湿井', pumps: '泵组机组', control: '电气控制' }
const CAMERAS = { all: { position: [54, 49, 66], target: [0, 0, 0] }, wetwell: { position: [-1, 27, 40], target: [-17, 1, -2] }, pumps: { position: [28, 23, 37], target: [8, 2, -2] }, control: { position: [37, 19, 31], target: [19, 2, 5] } }
const clamp = (v, lo, hi) => Math.max(lo, Math.min(hi, Number.isFinite(Number(v)) ? Number(v) : lo))
const statusFault = s => /fault|alarm|故障|报警/i.test(String(s || ''))

function createLowGpuFlowPipe(points, color = C.lineWater) {
  const curve = new THREE.CatmullRomCurve3(points.map(point => new THREE.Vector3(...point)))
  const geometry = new THREE.TubeGeometry(curve, Math.max(16, points.length * 8), .25, 6, false)
  const material = new THREE.MeshLambertMaterial({ color, emissive: color, emissiveIntensity: .35 })
  const mesh = new THREE.Mesh(geometry, material); mesh.userData.materialMutable = true
  return { mesh, update() {}, dispose() { geometry.dispose(); material.dispose() } }
}

export function buildFallback(type, opts = {}) {
  const g = new THREE.Group(); g.name = opts.name || type
  const mat = (color, extra = {}) => opts.lowGpu ? new THREE.MeshLambertMaterial({ color, ...extra }) : new THREE.MeshStandardMaterial({ color, roughness: 0.72, ...extra })
  const concrete = mat(P.concrete), steel = mat(P.steel), blue = mat(P.blue), water = mat(P.influent, { transparent: true, opacity: 0.78, depthWrite: false }), glass = mat(P.glass, { transparent: true, opacity: 0.3, depthWrite: false })
  const box = (w, h, d, x, y, z, m, name) => { const o = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), m); o.position.set(x, y + h / 2, z); o.castShadow = true; o.receiveShadow = true; if (name) o.name = name; g.add(o); return o }
  const cylinder = (r, h, x, y, z, m, name, radial = 20) => { const o = new THREE.Mesh(new THREE.CylinderGeometry(r, r, h, radial), m); o.position.set(x, y + h / 2, z); o.castShadow = true; if (name) o.name = name; g.add(o); return o }
  const pipe = (a, b, r, m) => { const va = new THREE.Vector3(...a), vb = new THREE.Vector3(...b), d = vb.clone().sub(va); const o = new THREE.Mesh(new THREE.CylinderGeometry(r, r, d.length(), 12), m); o.position.copy(va.add(vb).multiplyScalar(0.5)); o.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), d.normalize()); g.add(o); return o }
  if (type === 'ps_wetwell') {
    box(17, 0.45, 13, 0, -0.45, 0, concrete, 'wetwell-base')
    for (const [x, z, w, d] of [[0, -6.2, 17, .45], [0, 6.2, 17, .45], [-8.2, 0, .45, 12], [8.2, 0, .45, 12]]) box(w, 4.8, d, x, 0, z, concrete).userData.shell = true
    const surface = new THREE.Mesh(new THREE.PlaneGeometry(15.8, 11.2), water); surface.rotation.x = -Math.PI / 2; surface.position.y = 1.15; surface.name = 'wetwell-water'; surface.userData.waterSurface = true; g.add(surface)
    for (let i = 0; i < 3; i++) { const z = -3.5 + i * 3.5; cylinder(.58, 1.3, 5.3, .25, z, blue, `pump-${i + 1}`); cylinder(.18, 2.7, 5.3, 1.5, z, steel); pipe([5.3, 3.9, z], [7.4, 3.9, z], .16, steel) }
    box(1.2, .3, 10, -7.1, 4.45, 0, steel, 'screen-grating')
  } else if (type === 'ps_pumps_crane') {
    box(15, .45, 11, 0, 0, 0, concrete); box(14, 4.8, .25, 0, 0, -5.2, concrete); box(14, 4.8, .25, 0, 0, 5.2, concrete)
    box(15, .22, 11, 0, 5, 0, concrete, 'roof').userData.roof = true
    for (let i = 0; i < 3; i++) { const x = -4 + i * 4; cylinder(.78, 1.6, x, .45, 0, blue, `motor-${i + 1}`); cylinder(.28, 1.25, x, 2, 0, steel); box(1.2, .18, 8.5, x, 3.7, 0, steel) }
    for (const x of [-6.8, 6.8]) { box(.24, 5.2, .24, x, 0, -4.3, steel); box(.24, 5.2, .24, x, 0, 4.3, steel) }
    box(14, .24, .24, 0, 5.05, 0, P.yellow ? mat(P.yellow) : steel)
  } else if (type === 'ps_storage_tank') {
    box(25, .45, 19, 0, -.45, 0, concrete); box(24, 6.5, .45, 0, 0, -9.25, concrete); box(24, 6.5, .45, 0, 0, 9.25, concrete); box(.45, 6.5, 18, -11.8, 0, 0, concrete); box(.45, 6.5, 18, 11.8, 0, 0, concrete)
    const surface = new THREE.Mesh(new THREE.PlaneGeometry(22.8, 17.5), water); surface.rotation.x = -Math.PI / 2; surface.position.y = 2.1; surface.name = 'storage-water'; surface.userData.waterSurface = true; g.add(surface)
    for (const x of [-7.5, -2.5, 2.5, 7.5]) box(.35, 6.2, 17.5, x, 0, 0, concrete)
    for (let i = 0; i < 2; i++) cylinder(.75, 1.45, -14 + i * 2.1, 0, 0, blue, `drain-pump-${i + 1}`)
  } else {
    cylinder(5.2, 8.5, 0, 0, 0, glass, 'prefab-vessel', 32); cylinder(4.8, .3, 0, 8.5, 0, steel, 'prefab-rim', 32); cylinder(.38, 1.5, 0, 0, 0, blue, 'prefab-pump')
    for (const a of [0, Math.PI / 2, Math.PI, Math.PI * 1.5]) { const x = Math.cos(a) * 7.2, z = Math.sin(a) * 7.2; box(.16, 1.2, .16, x, 0, z, steel) }
    pipe([-5.2, 1.2, 0], [-8.3, 1.2, 0], .3, steel); box(4, 2.6, 3, 8, 0, 0, concrete, 'control-kiosk')
  }
  g.userData.modelType = type
  return g
}

export class PumpStationWorld {
  constructor(hostEl, { engine, station = {}, scada = [], devices = [], levelPts = [], gasPts = [], onEvent = () => {}, onProgress = () => {}, onError } = {}) {
    this.engine = engine
    this.host = hostEl; this.station = station; this.scada = scada; this.devices = devices; this.levelPts = levelPts; this.gasPts = gasPts; this.emit = onEvent; this.onError = onError
    this.kind = ['sewage', 'rain', 'storage', 'integrated'].includes(station.kind) ? station.kind : 'sewage'
    this.items = []; this.waterSurfaces = []; this.labelsOn = true; this.selected = null; this.time = 0; this.disposed = false; this.levelOverride = null; this.rainOn = false; this.flushOn = false; this.shellAlpha = 1; this.clip = null; this.cut = false; this.onProgress = onProgress; this.hydraulics = null; this.weather = null; this.weatherIntensity = 0; this.localRainRise = 0; this.lastLevelEmitAt = -Infinity; this.animationState = {}; this.runningCount = 0; this.faultCount = 0; this.fallbackModels = []; this.night = false
    this.measuredLevel = station.level
    this.init(); this.build()
  }
  init() {
    if (typeof applyLowGpuRenderBudget === 'function') applyLowGpuRenderBudget(this.engine)
    this.root = new THREE.Group(); this.root.name = 'pump-station-root'; this.root.visible = false; this.engine.root.add(this.root)
    this.engine.setClipY?.(null)
    this.camera = this.engine.camera || this.engine.views?.camera
    this.renderer = this.engine.renderer
    this.originalBackground = this.engine.scene.background?.clone?.() || this.engine.scene.background
    this.originalFog = this.engine.scene.fog
    this.canvas = this.host.querySelector('canvas') || this.renderer?.domElement
    this.raycaster = new THREE.Raycaster(); this.pointer = new THREE.Vector2(); this.onClick = e => this.pick(e); this.canvas?.addEventListener('click', this.onClick)
    this.setTheme('day')
    this.onThemeEvent = event => { const value = event?.detail?.theme ?? event?.detail?.mode ?? event?.detail; if (value === 'night' || value === 'dark' || value === true) this.setTheme('night'); else if (value === 'day' || value === 'light' || value === false) this.setTheme('day') }
    if (typeof window !== 'undefined') window.addEventListener('sw:twin3d-theme', this.onThemeEvent)
    this.registerTourHost()
    // TwinEngine owns the host ResizeObserver and the only render loop.
    this.engine.setTick?.((time, dt) => this.tick(time, dt), { continuous: false })
    this.stopLowGpuAnimation = typeof startLowGpuAnimation === 'function' ? startLowGpuAnimation(this.engine, () => !this.disposed && this.root?.visible) : null
  }
  build() {
    const base = new THREE.Group(); base.name = 'pump-station-base'
    const lowGpu = !!this.engine.lowGpu
    const groundMat = lowGpu ? new THREE.MeshLambertMaterial({ color: 0x0f2840 }) : new THREE.MeshStandardMaterial({ color: 0x0f2840, roughness: .94 }), ground = new THREE.Mesh(new THREE.PlaneGeometry(84, 68), groundMat); ground.rotation.x = -Math.PI / 2; ground.position.y = -.08; ground.receiveShadow = true; base.add(ground)
    const roadMat = lowGpu ? new THREE.MeshLambertMaterial({ color: 0x172b40 }) : new THREE.MeshStandardMaterial({ color: 0x172b40, roughness: .95 })
    const skirt = new THREE.Mesh(new THREE.BoxGeometry(84, 2.6, 68), lowGpu ? new THREE.MeshLambertMaterial({ color: 0x162b40 }) : new THREE.MeshStandardMaterial({ color: 0x162b40, roughness: .98 })); skirt.position.set(0, -1.42, 0); skirt.receiveShadow = true; base.add(skirt)
    const road = new THREE.Mesh(new THREE.PlaneGeometry(65, 24), roadMat); road.rotation.x = -Math.PI / 2; road.position.set(0, -.035, 18); base.add(road)
    const types = this.kind === 'storage' ? ['ps_wetwell', 'ps_storage_tank'] : this.kind === 'integrated' ? ['ps_prefab'] : ['ps_wetwell', 'ps_pumps_crane']
    const positions = this.kind === 'storage' ? [[-17, 0, -2], [9, 0, -1]] : this.kind === 'integrated' ? [[-1, 0, -2]] : [[-17, 0, -2], [7, 0, -2]]
    types.forEach((type, i) => this.items.push({ type, obj: null, position: positions[i] }))
    const previousRoot = this.root; this.root = base; this.addInfrastructure(); this.root = previousRoot
    this.addLabels(); this.setViews(VIEWS); this.updateLevel(this.station.level)
    const tasks = [{ name: '泵站基础与管线', build: () => base }, ...this.items.map(item => ({
      name: item.type,
      build: async () => {
        const loader = MODEL_LOADERS['./models/' + item.type + '.js']
        let obj
        try {
          if (!loader) throw new Error('model loader unavailable')
          const mod = await loader()
          if (typeof mod.build !== 'function') throw new Error('model build unavailable')
          obj = mod.build({ station: this.station, type: item.type, lowGpu: this.engine.lowGpu })
        } catch (cause) { this._recordFallbackModel(item.type, cause); obj = buildFallback(item.type, { name: item.type, lowGpu: this.engine.lowGpu }) }
        if (this.disposed) return null
        if (!obj?.isObject3D) { this._recordFallbackModel(item.type, new Error('model build returned no Object3D')); obj = buildFallback(item.type, { name: item.type, lowGpu: this.engine.lowGpu }) }
        if (item.type === 'ps_storage_tank') obj.traverse(object => { if (object.userData.waterSurface) object.userData.storageWaterSurface = true })
        obj.position.set(...item.position); item.obj = obj
        this.engine.markActive?.(); return obj
      },
    }))]
    const progressive = this.engine.lowGpu ? mountLowGpuScene(this.engine, tasks, { root: this.root, clipAxis: 'y',
      onProgress: info => { if (!this.disposed) this.onProgress(info.pct) },
      beforePrepare: (_, additions) => this._applyPumpMountedState(additions),
      onError: error => { if (!this.disposed) this.onError?.(error) },
      onDone: () => {
        if (this.disposed) return
        this.root.visible = true; this.cacheWaterSurfaces(); this.bindDeviceState()
        this.updateLevel(this.levelOverride ?? this.measuredLevel ?? this.station.level); this.tick(this.time, 0)
        this.refreshShadow(); this.onProgress(1)
      },
    }) : this.engine.mountProgressive(tasks, { root: this.root, onePerFrame: true,
      onProgress: info => { if (!this.disposed) this.onProgress(info.pct) },
      beforePrepare: (_, additions) => this._applyPumpMountedState(additions),
      onError: error => { if (!this.disposed) this.onError?.(error) },
      onDone: () => {
        if (this.disposed) return
        this.root.visible = true; this.cacheWaterSurfaces(); this.bindDeviceState()
        this.updateLevel(this.levelOverride ?? this.measuredLevel ?? this.station.level); this.tick(this.time, 0)
        this.refreshShadow(); this.onProgress(1)
      },
    })
    this.progressive = progressive
  }
  _recordFallbackModel(type, cause) {
    if (!this.fallbackModels.includes(type)) this.fallbackModels.push(type)
    if (this.engine._debugTimings) {
      this.engine._debugTimings.fallbackModels ||= []
      if (!this.engine._debugTimings.fallbackModels.includes(type)) this.engine._debugTimings.fallbackModels.push(type)
    }
    this.engine._recordTiming?.('fallback-model', { model: type, reason: cause?.message || String(cause || 'unknown') })
    console.warn('[PumpStationWorld] model fallback:', type, cause?.message || cause || 'unknown')
  }
  setHydraulics(hydraulics) { this.hydraulics = hydraulics || null; this.rainOn = Number(hydraulics?.rainIntensity) > 0; this.flushOn = Number(hydraulics?.rainIntensity) > .55; this.engine.markActive?.(400) }
  setWeather(intensity) {
    const rain = clamp(intensity, 0, 1)
    if (rain === this.weatherIntensity) return
    this.weatherIntensity = rain
    if (rain > .02 && !this.weather && WaterEffects.createWeatherAtmosphere) {
      try {
        const layers = this.engine.lowGpu ? [WaterEffects.createWeatherAtmosphere(this.engine.scene, { area: [74, 62], height: 30, count: 96 })] : [
          WaterEffects.createWeatherAtmosphere(this.engine.scene, { area: [78, 66], height: 34, count: 180 }),
          WaterEffects.createWeatherAtmosphere(this.engine.scene, { area: [58, 48], height: 25, count: 120 }),
        ].filter(Boolean)
        this.weather = { update: (time, dt, amount) => layers.forEach(layer => layer?.update?.(time, dt, amount)), dispose: () => layers.forEach(layer => layer?.dispose?.()) }
      } catch { this.weather = null }
    }
    if (rain <= .02 && this.weather) { this.weather.dispose?.(); this.weather = null }
  }
  setTheme(theme) {
    this.night = theme === 'night'
    this.engine.scene.background = new THREE.Color(this.night ? 0x040b16 : 0x0b1f38)
    if (!this.ambientLight) {
      this.ambientLight = new THREE.HemisphereLight(0xd8edff, 0x1b374e, 1.25); this.ambientLight.name = 'pump-daylight'; this.root.add(this.ambientLight)
      this.sunLight = new THREE.DirectionalLight(0xfff2d5, 2.2); this.sunLight.position.set(-28, 46, 24); this.sunLight.name = 'pump-sunlight'; this.sunLight.castShadow = !this.engine.lowGpu; this.root.add(this.sunLight)
    }
    this.ambientLight.intensity = this.night ? .36 : 1.25; this.sunLight.intensity = this.night ? .18 : 2.2; this.sunLight.color.setHex(this.night ? 0x7296c7 : 0xfff2d5)
    this.engine.markActive?.(400)
  }
  registerTourHost() {
    if (typeof window === 'undefined') return
    this.previousTourHost = window.__tw3dActiveTourHost
    const steps = Object.entries(VIEWS).map(([key, title]) => ({ key, title }))
    this.tourIndex = 0
    const moveTour = offset => { this.tourIndex = clamp(this.tourIndex + offset, 0, steps.length - 1); this.goView(steps[this.tourIndex].key); return steps[this.tourIndex] }
    this.tourHost = { scene: 'pump', views: VIEWS, steps, goToView: key => this.goView(key), goToStep: key => { const index = steps.findIndex(step => step.key === key); if (index < 0) return null; this.tourIndex = index; this.goView(key); return steps[index] }, getSteps: () => steps, start: () => { this.tourIndex = 0; return moveTour(0) }, stop: () => {}, next: () => moveTour(1), previous: () => moveTour(-1) }
    window.__tw3dActiveTourHost = this.tourHost
    this.onTourEvent = event => { const detail = event?.detail || {}; const key = detail.view || detail.key || detail.step; if (this.views[key]) this.goView(key) }
    window.addEventListener('sw:twin3d-tour', this.onTourEvent)
  }
  addInfrastructure() {
    const pipeOptions = { color: P.lineWater, emissive: P.lineWater, emissiveIntensity: .5 }
    const pipeMat = this.engine.lowGpu ? new THREE.MeshLambertMaterial(pipeOptions) : new THREE.MeshStandardMaterial({ ...pipeOptions, metalness: .45, roughness: .32 })
    const lines = this.kind === 'integrated' ? [[[-10, 1, 11], [16, 1, 11]]] : [[[-28, 1, -2], [-25, 1, -2], [-25, 2.5, -2], [-20, 2.5, -2]], [[12, 5.5, -6], [20, 5.5, -6], [20, 2, -6], [29, 2, -6]], [[-3, 4.5, -10], [13, 4.5, -10], [13, 4.5, 0]]]
    for (const pts of lines) for (let i = 0; i < pts.length - 1; i++) { const a = new THREE.Vector3(...pts[i]), b = new THREE.Vector3(...pts[i + 1]), d = b.clone().sub(a); const mesh = new THREE.Mesh(new THREE.CylinderGeometry(.22, .22, d.length(), 12), pipeMat); mesh.position.copy(a.add(b).multiplyScalar(.5)); mesh.quaternion.setFromUnitVectors(new THREE.Vector3(0, 1, 0), d.normalize()); this.root.add(mesh) }
    if (this.kind === 'integrated') {
      const postGeometry = new THREE.BoxGeometry(.18, 1.5, .18)
      const postMaterial = this.engine.lowGpu ? new THREE.MeshLambertMaterial({ color: P.steel }) : new THREE.MeshStandardMaterial({ color: P.steel })
      if (this.engine.lowGpu) {
        const posts = new THREE.InstancedMesh(postGeometry, postMaterial, 11), transform = new THREE.Object3D()
        for (let index = 0; index < 11; index++) { transform.position.set(-25 + index * 5, .75, 14); transform.updateMatrix(); posts.setMatrixAt(index, transform.matrix) }
        posts.instanceMatrix.needsUpdate = true; this.root.add(posts)
      } else for (let x = -25; x <= 25; x += 5) { const post = new THREE.Mesh(postGeometry, postMaterial); post.position.set(x, .75, 14); this.root.add(post) }
    }
    this.flow = []
    for (const points of lines) {
      try { const effect = this.engine.lowGpu ? createLowGpuFlowPipe(points) : WaterEffects.createFlowPipe(points, { color: C.lineWater, arrowColor: C.lineWaterArrow, speed: 1.2 }); this.root.add(effect.mesh); this.flow.push(effect) } catch { /* Keep any effects already created so disposal can release them. */ }
    }
    const low = !!this.engine.lowGpu
    const material = (color, roughness = .9) => low ? new THREE.MeshLambertMaterial({ color }) : new THREE.MeshStandardMaterial({ color, roughness })
    const asphalt = material(0x172b40), stripe = material(0x8ecdf0), fence = material(0x62727b), turf = material(0x123047), trunk = material(0x364754), leaf = material(0x1b4e5a), wall = material(0xb8cadb), roof = material(0x677987), sign = material(0x173e55)
    const block = (w, h, d, x, y, z, mat, name) => { const mesh = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), mat); mesh.position.set(x, y + h / 2, z); mesh.castShadow = !low; mesh.receiveShadow = true; if (name) mesh.name = name; this.root.add(mesh); return mesh }
    // Asphalt approach, painted parking bays, and the gated station entrance.
    const approach = new THREE.Mesh(new THREE.PlaneGeometry(7, 24), asphalt); approach.rotation.x = -Math.PI / 2; approach.position.set(0, -.015, 18); approach.receiveShadow = true; this.root.add(approach)
    for (let i = -2; i <= 2; i++) block(.1, .025, 5.4, i * 1.35, .01, 19.3, stripe, 'parking-line')
    block(6.8, .12, .16, 0, .05, 25.2, fence, 'gate-beam')
    block(.12, 1.5, .12, -3.2, 0, 25.2, sign, 'gate-post-left'); block(.12, 1.5, .12, 3.2, 0, 25.2, sign, 'gate-post-right')
    block(3.1, .09, .09, 0, .55, 25.2, stripe, 'telescopic-gate-rail'); block(3.1, .09, .09, 0, .88, 25.2, stripe, 'telescopic-gate-rail')
    const cabin = new THREE.Group(); cabin.name = 'security-gatehouse'; this.root.add(cabin)
    const cabinMat = material(0xd7e0df), cabinGlass = material(0x85c6dc), cabinRoof = material(0x294860)
    for (const [w,h,d,x,y,z,mat] of [[3.4,2.25,2.8,-7,0,22,cabinMat],[3.65,.2,3.05,-7,2.25,22,cabinRoof],[1.05,1.25,.06,-7,.75,23.43,cabinGlass],[.08,1.35,.08,-8.6,.7,22,cabinRoof],[.08,1.35,.08,-5.4,.7,22,cabinRoof]]) block(w,h,d,x,y,z,mat)
    const roofFan = new THREE.Mesh(new THREE.CylinderGeometry(.42,.42,.16,16), fence); roofFan.position.set(-7,2.55,22); roofFan.name='gatehouse-roof-extractor'; cabin.add(roofFan)
    for (let blade=0;blade<4;blade++){const fin=block(.62,.045,.09,-7,2.65,22,trunk,'extractor-blade');fin.rotation.y=blade*Math.PI/4}
    // Perimeter railing shares one geometry and material to keep the scene inexpensive.
    const postGeometry = new THREE.BoxGeometry(.16, 1.25, .16), posts = new THREE.InstancedMesh(postGeometry, fence, 80), transform = new THREE.Object3D(); let index = 0
    for (let x = -34; x <= 34; x += 3.1) for (const z of [-27, 27]) { if (z === 27 && Math.abs(x) < 5) continue; transform.position.set(x, .625, z); transform.updateMatrix(); posts.setMatrixAt(index++, transform.matrix) }
    for (let z = -24; z <= 24; z += 3.1) for (const x of [-34, 34]) { transform.position.set(x, .625, z); transform.updateMatrix(); posts.setMatrixAt(index++, transform.matrix) }
    posts.count = index; posts.instanceMatrix.needsUpdate = true; this.root.add(posts)
    // Lawn islands and instance based trees.
    for (const [x, z, w, d] of [[-27, -17, 10, 11], [28, -16, 10, 12], [-26, 9, 11, 8], [27, 9, 10, 8]]) { const lawn = new THREE.Mesh(new THREE.PlaneGeometry(w, d), turf); lawn.rotation.x = -Math.PI / 2; lawn.position.set(x, .002, z); lawn.receiveShadow = true; this.root.add(lawn) }
    const trunkGeo = new THREE.CylinderGeometry(.22, .32, 2.2, low ? 5 : 8), crownGeo = new THREE.IcosahedronGeometry(1.25, low ? 0 : 1), trunks = new THREE.InstancedMesh(trunkGeo, trunk, 12), crowns = new THREE.InstancedMesh(crownGeo, leaf, 36), treeLocations = [[-30,-19],[-24,-19],[25,-20],[31,-16],[-30,8],[-24,11],[24,8],[30,11],[-29,19],[29,19],[-19,18],[19,18]]
    treeLocations.forEach(([x,z], i) => { transform.position.set(x, 1.1, z); transform.scale.set(1, 1, 1); transform.updateMatrix(); trunks.setMatrixAt(i, transform.matrix); transform.position.set(x, 3.1, z); transform.scale.setScalar(.82 + (i % 3) * .1); transform.updateMatrix(); crowns.setMatrixAt(i * 3, transform.matrix); transform.position.set(x - .72, 2.85, z + .18); transform.scale.set(.62, .72, .68); transform.updateMatrix(); crowns.setMatrixAt(i * 3 + 1, transform.matrix); transform.position.set(x + .68, 2.92, z - .16); transform.scale.set(.67, .76, .64); transform.updateMatrix(); crowns.setMatrixAt(i * 3 + 2, transform.matrix) }); trunks.instanceMatrix.needsUpdate = true; crowns.instanceMatrix.needsUpdate = true; this.root.add(trunks, crowns)
    // Outdoor electrical room and a legible entrance monument.
    block(8, 3.8, 6, 25, 0, -2, wall, 'outdoor-electrical-room'); block(8.2, .25, 6.2, 25, 3.8, -2, roof, 'electrical-room-roof'); block(.12, 1.9, 1.15, 25, .15, .9, sign, 'electrical-room-door')
    block(3.4, 2.3, .45, -8.3, 0, 24.4, sign, 'station-name-monument'); block(3.15, 1.7, .08, -8.3, .3, 24.63, stripe, 'station-name-plaque')
    this.root.userData.infrastructureMaterials = [asphalt, stripe, fence, turf, trunk, leaf, wall, roof, sign, cabinMat, cabinGlass, cabinRoof]
  }
  addLabels() {
    const names = this.kind === 'storage' ? [['前池湿井', -17, 5.2, -2], ['地下调蓄池', 9, 5.2, -1], ['放空泵站', -17, 3.0, 7]] : this.kind === 'integrated' ? [['一体化预制泵站', -1, 7.8, -2], ['电气控制区', 8, 3.0, 1]] : [['进水格栅湿井', -17, 5.2, -2], ['提升泵机间', 7, 5.2, -2], ['电气控制区', 19, 3.0, 6]]
    this.labels = names.map(([text, x, y, z], index) => ({ id: `pump-label-${index}`, html: `<b>${text}</b>`, anchor: new THREE.Vector3(x, y, z), priority: 5 }))
    this.engine.setLabels?.(this.labels)
  }
  setViews(views = VIEWS) {
    const center = new THREE.Vector3(0, 0, 0); this.views = views
    const viewBoxes = { all: [center, 75], wetwell: [new THREE.Vector3(-17, 1, -2), 31], pumps: [new THREE.Vector3(8, 2, -2), 29], control: [new THREE.Vector3(19, 2, 5), 26] }
    this.viewBoxes = viewBoxes; this.engine.setViews?.(CAMERAS); this.goView('all')
  }
  goView(key) { const [target, distance] = this.viewBoxes?.[key] || [new THREE.Vector3(0, 0, 0), 75]; const preset = CAMERAS[key]; if (this.camera && preset) { this.camera.position.fromArray(preset.position); this.camera.lookAt(...preset.target) } else if (this.camera) { this.camera.position.copy(target).add(new THREE.Vector3(.72, .66, 1).normalize().multiplyScalar(distance)); this.camera.lookAt(target) } this.engine.goView?.(key, true); this.activeView = key }
  _applyPumpMountedState(roots) {
    for (const root of roots) root.traverse(object => {
      if (object.userData.roof || /roof/i.test(object.name)) object.visible = !this.cut
      if (!object.isMesh || !(object.userData.shell || /wetwell|prefab|shell|wall/i.test(object.name))) return
      for (const material of Array.isArray(object.material) ? object.material : [object.material]) {
        if (!material) continue
        const transparent = this.shellAlpha < .98
        if (material.transparent !== transparent) material.needsUpdate = true
        material.transparent = transparent; material.opacity = this.shellAlpha; material.depthWrite = !transparent
      }
    })
  }
  setRoofCut(on) { this.cut = !!on; this.engine.setRoofCut?.(this.cut, this.root); this._applyPumpMountedState([this.root]) }
  setShellOpacity(value) { this.shellAlpha = clamp(value, .12, 1); this.engine.setShellOpacity?.(this.shellAlpha, this.root); this._applyPumpMountedState([this.root]) }
  setClipY(value) { this.clip = value == null || Number(value) <= -5 ? null : clamp(value, -5, 8); this.engine.setClipY?.(this.clip, this.root) }
  setLabels(value) { this.engine.setLabels?.(this.labels || []); this.setLabelsVisible(value) }
  setLabelsVisible(value) { this.labelsOn = !!value; this.engine.setLabelsVisible?.(this.labelsOn) }
  setTick(t) { this.time = t }
  refreshShadow() { this.engine.refreshShadow?.(); if (this.renderer?.shadowMap) this.renderer.shadowMap.needsUpdate = true }
  cacheWaterSurfaces() {
    this.waterSurfaces = []
    this.root.traverse(object => { if (object.userData.waterSurface) this.waterSurfaces.push(object) })
  }
  markActive(device, fault = false) { this.root.traverse(o => { if (o.userData.deviceId === device?.id) { o.userData.fault = fault; o.material?.emissive?.setHex(fault ? P.fault : P.run) } }); this.engine.markActive?.(400) }
  bindDeviceState() {
    const all = [...this.devices, ...this.scada]
    this.faultCount = all.filter(device => statusFault(device.status || device.state || device.alarm)).length
    this.reportedRunningCount = Number.isFinite(Number(this.station.pumpsOn)) ? Math.max(0, Number(this.station.pumpsOn)) : all.filter(device => /running|运行/i.test(String(device.status || device.state)) && !statusFault(device.status || device.state || device.alarm)).length
    this.runningCount = this.reportedRunningCount
    let index = 0
    this.root.traverse(o => {
      if (!/pump|motor/i.test(o.name) && !o.userData.deviceId) return
      const device = o.userData.deviceId ? all.find(item => item.id === o.userData.deviceId) : all[index++]
      if (!device) return
      const fault = statusFault(device.status || device.state || device.alarm)
      o.userData.deviceId = device.id
      o.userData.device = device
      o.userData.status = device.status || device.state || (fault ? '故障' : '运行')
      o.userData.current = device.current ?? device.currentA ?? device.telemetry?.current
      o.userData.frequency = device.frequency ?? device.freq ?? device.telemetry?.frequency
      o.userData.fault = fault
      if (fault) o.material?.emissive?.setHex(P.fault)
    })
    const gas = this.gasPts.at(-1); const gasValue = Number(typeof gas === 'number' ? gas : gas?.value ?? gas?.val)
    this.gasAlarm = Number.isFinite(gasValue) && gasValue > Number(gas?.alarmLevel ?? gas?.threshold ?? 10)
    if (this.gasAlarm) this.root.traverse(o => { if (/pump|motor/i.test(o.name)) o.userData.fault = true })
    this.engine.markActive?.(400)
  }
  setLevel(value) { this.levelOverride = clamp(value, 0, 100); this.updateLevel(this.levelOverride); this.engine.markActive?.(400) }
  updateLevel(value) {
    const raw = Number(value); const stop = Number(this.station.stopLevel) || 5; const current = Number.isFinite(raw) ? raw : 0; this.levelRatio = clamp(current / stop, 0, 1.2)
    const flushWave = this.flushOn ? Math.abs(Math.sin(this.time * 2.8)) * .45 : 0
    this.waterSurfaces.forEach((o, i) => {
      const range = o.userData.levelRange || {}
      const base = range.base ?? .35
      const height = range.height ?? (i ? 4.4 : 2.7)
      const level = clamp(o.userData.storageWaterSurface ? (this.storageFillRatio ?? this.levelRatio) : this.levelRatio, 0, 1)
      if (range.scaleDepth) {
        const depth = Math.max(.2, level * height)
        if (Math.abs(o.scale.y - depth) > .0001) o.scale.y = depth
        const y = base + depth / 2 + flushWave
        if (Math.abs(o.position.y - y) > .0001) o.position.y = y
      } else {
        const y = base + level * height + flushWave
        if (Math.abs(o.position.y - y) > .0001) o.position.y = y
      }
    })
    const now = performance.now()
    if (this.lastEmittedLevel == null || (now - this.lastLevelEmitAt >= 200 && Math.abs(current - this.lastEmittedLevel) >= .03)) {
      this.lastEmittedLevel = current; this.lastLevelEmitAt = now
      this.emit('level', { level: current, ratio: this.levelRatio })
    }
  }
  setSimulation({ rainOn = this.rainOn, flushOn = this.flushOn, level = this.levelOverride } = {}) { this.rainOn = rainOn; this.flushOn = flushOn; this.levelOverride = level; if (!rainOn) this.localRainRise = 0; this.engine.markActive?.(400) }
  pick(event) { const rect = this.renderer.domElement.getBoundingClientRect(); this.pointer.set((event.clientX - rect.left) / rect.width * 2 - 1, -(event.clientY - rect.top) / rect.height * 2 + 1); this.raycaster.setFromCamera(this.pointer, this.camera); const hits = this.raycaster.intersectObjects(this.root.children, true); const hit = hits.find(x => x.object.userData.deviceId || x.object.userData.device || /pump|motor|control/i.test(x.object.name)); if (hit) { const o = hit.object; this.selected = o; this.emit('device', { id: o.userData.deviceId || o.userData.device?.id, name: o.name || o.userData.device?.name || '泵组设备', object: o }) } }
  getExplodeTarget(selectedKey) {
    if (this.disposed) return null
    const loadedItems = this.items.filter(item => item.obj?.isObject3D)
    const findItemByType = type => loadedItems.find(item => item.type === type)
    let matched = null
    if (selectedKey && typeof selectedKey === 'object') {
      const obj = selectedKey.isObject3D ? selectedKey : selectedKey.object
      if (obj?.isObject3D) {
        for (let cur = obj; cur && cur !== this.root; cur = cur.parent) {
          matched = loadedItems.find(item => item.obj === cur)
          if (matched) break
        }
      }
    }
    if (!matched) {
      const keyStr = String(
        typeof selectedKey === 'object' && selectedKey !== null
          ? (selectedKey.key || selectedKey.type || selectedKey.name || selectedKey.id || '')
          : (selectedKey || '')
      ).trim().toLowerCase()
      if (keyStr && keyStr !== 'all') {
        matched = loadedItems.find(item => item.type === keyStr)
        if (!matched) {
          if (/wetwell|湿井|前池|screen|grate/.test(keyStr)) matched = findItemByType('ps_wetwell')
          else if (/storage|调蓄|tank|drain-pump/.test(keyStr)) matched = findItemByType('ps_storage_tank')
          else if (/prefab|预制|integrated/.test(keyStr)) matched = findItemByType('ps_prefab')
          else if (/pump|motor|crane|泵房|泵组|机组/.test(keyStr)) {
            matched = findItemByType('ps_pumps_crane') || findItemByType('ps_prefab') || findItemByType('ps_wetwell')
          }
        }
      }
    }
    if (!matched) {
      matched = findItemByType('ps_pumps_crane')
        || findItemByType('ps_storage_tank')
        || findItemByType('ps_prefab')
        || findItemByType('ps_wetwell')
    }
    const metaByType = {
      ps_wetwell: { key: 'pump_station', title: '前池湿井与格栅构筑物' },
      ps_pumps_crane: { key: 'pump_station', title: '主泵房与起重机组' },
      ps_storage_tank: { key: 'buffer_tank', title: '地下初雨调蓄池' },
      ps_prefab: { key: 'pump_station', title: '一体化预制泵站' },
    }
    if (matched?.obj) {
      const meta = metaByType[matched.type] || { key: 'pump_station', title: this.station?.name || '排水泵站构筑物' }
      return { object: matched.obj, key: meta.key, title: meta.title }
    }
    return {
      object: this.root,
      key: this.kind === 'storage' ? 'buffer_tank' : 'pump_station',
      title: this.station?.name || '市政排水泵站与调蓄池',
    }
  }
  tick(time, dt = .016) {
    if (this.disposed) return false
    this.time = time
    const h = this.hydraulics, pump = h?.pump || {}
    const rain = Math.max(Number(h?.rainIntensity) || 0, this.rainOn ? 1 : 0)
    const flushing = this.flushOn || rain > .6
    this.setWeather(rain)
    this.weather?.update?.(time, dt, rain)
    this.engine.scene.background?.setHex?.(this.night ? 0x040b16 : 0x0b1f38)
    const measured = Number(this.levelOverride ?? this.measuredLevel) || 0
    const hydraulicRise = Number(h?.rainIntensity) > .02 ? Number(pump.wetwellRiseM) : NaN
    this.storageFillRatio = Number.isFinite(Number(pump.storageFillPct)) && rain > .02 ? clamp(Number(pump.storageFillPct) / 100, 0, 1) : this.levelRatio
    const stop = Number(this.station.stopLevel) || 5
    this.localRainRise = Number.isFinite(hydraulicRise) || !rain ? 0 : Math.min(Math.max(0, stop - measured), this.localRainRise + rain * dt * .16)
    const stormLevel = measured + (Number.isFinite(hydraulicRise) ? hydraulicRise : this.localRainRise)
    this.updateLevel(this.levelOverride == null ? Math.min(stop, stormLevel) : this.levelOverride)
    const state = this.animationState
    state.levelRatio = clamp(this.levelRatio, 0, 1)
    state.storageFillPct = pump.storageFillPct == null ? state.levelRatio : clamp(Number(pump.storageFillPct) / 100, 0, 1)
    state.runningCount = rain > .02 && Number.isFinite(Number(pump.activePumpRatio)) ? Math.round(clamp(pump.activePumpRatio, 0, 1) * 4) : this.reportedRunningCount
    state.faultCount = this.faultCount
    state.gasLevel = this.gasAlarm ? 100 : 0
    state.flowSpeedMult = Number(h?.pipe?.flowSpeedMult) || 1
    state.overflowRisk = !!pump.overflowRisk
    state.flushing = flushing
    const dynamic = rain > .02 || flushing || state.runningCount > 0 || this.faultCount > 0 || this.gasAlarm || state.overflowRisk
    state.animating = !!dynamic
    // Model closures cache their moving parts; none of these updates scans the scene.
    for (const { obj } of this.items) obj?.userData?.animate?.(time, dt, state)
    if (dynamic) for (const effect of this.flow) effect.update?.(dt * state.flowSpeedMult)
    return !!dynamic
  }
  disposeObject(object) {
    const geometries = new Set(), materials = new Set(), textures = new Set()
    object.traverse(o => { if (o.geometry) geometries.add(o.geometry); for (const material of Array.isArray(o.material) ? o.material : [o.material]) if (material) materials.add(material) })
    for (const material of materials) { for (const value of Object.values(material)) if (value?.isTexture) textures.add(value); material.dispose() }
    for (const geometry of geometries) geometry.dispose()
    for (const texture of textures) texture.dispose()
  }
  dispose() {
    if (this.disposed) return
    this.disposed = true; this.progressive?.cancel?.(); this.stopLowGpuAnimation?.(); this.weather?.dispose?.()
    if (!this.engine.disposed) { this.engine.setTick?.(null); this.engine.setLabels?.([]); this.disposeObject(this.root); this.root.clear() }
    this.canvas?.removeEventListener('click', this.onClick)
    for (const effect of this.flow) effect.dispose?.()
    this.items = []; this.waterSurfaces = []; this.flow = []; this.emit = () => {}
  }
}

export { VIEWS, MODEL_NAMES }
