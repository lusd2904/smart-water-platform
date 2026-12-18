// 污水厂三维孪生世界：渲染器/灯光/天空/相机/控制器、模型动态加载与占位兜底、厂区总图装配、工艺管线流动、
// 拾取（悬停高亮/点击选中，单元与设备两级）、HTML 标签避让、视角预设、自动巡检漫游、状态光环/告警闪烁、性能与 dispose 清理
import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
import { RoomEnvironment } from 'three/examples/jsm/environments/RoomEnvironment.js'
import { makePlan, arrange, connections, ZONES, TYPE_NAME, DEFAULT_SIZE } from './layout.js'
import { M, applyWwtpTheme, applyWwtpModelPalette } from './core/materials.js'
import { buildSite, buildOffice, buildPowerRoom, applySitePresentation } from './site.js'
import { buildPlaceholder } from './placeholder.js'
import { FlowLines, routeOf } from './flow.js'
import { LabelLayer } from './labelLayer.js'
import { P, C, LOOK, rgba } from './core/palette.js'
import { buildCctv, aimCctv } from './core/cctv.js'
import { EffectComposer } from 'three/examples/jsm/postprocessing/EffectComposer.js'
import { RenderPass } from 'three/examples/jsm/postprocessing/RenderPass.js'
import { UnrealBloomPass } from 'three/examples/jsm/postprocessing/UnrealBloomPass.js'
import { OutputPass } from 'three/examples/jsm/postprocessing/OutputPass.js'
import { createWeatherAtmosphere } from '../../../components/twin3d/waterFx.js'

const MODS = import.meta.glob('./models/*.js')
const modCache = {}
export function loadModel(type) {
  const k = `./models/${type}.js`
  if (!MODS[k]) return Promise.resolve(null)
  return (modCache[type] ||= MODS[k]().then(m => (typeof m.build === 'function' ? m : null)).catch(e => { console.warn('[twin3d] 模型加载失败', type, e); delete modCache[type]; return null }))
}
export const availableModels = () => Object.keys(MODS).map(k => k.replace('./models/', '').replace('.js', '')).filter(t => !t.startsWith('_'))

export const ST_COLOR = { run: P.run, idle: P.idle, maint: P.maint, fault: P.fault, sel: P.sel }
export const VIEW_NAMES = { all: '全景', ...ZONES }
const ease = t => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2)
const DEV_ST = { running: 'run', stopped: 'idle', maintain: 'maint', fault: 'fault' }
const yieldFrame = () => new Promise(r => (typeof requestAnimationFrame === 'function' ? requestAnimationFrame(r) : setTimeout(r, 0)))

export class TwinWorld {
  constructor(host, { plant, units, presentationMode = 'operations', onEvent = () => {} }) {
    this.host = host; this.plant = plant; this.units = units; this.emit = onEvent
    this.items = []; this.byUnit = new Map(); this.unitStat = new Map(); this.labelsOn = true; this.flowOn = true
    this.hovered = null; this.selected = null; this.selEquip = null; this.t = 0; this.disposed = false
    this.tintCache = new Map(); this.panelInset = { unit: 350, equip: 470 }; this.unitLabels = new Map(); this.equipLabels = []; this.faultMarks = []
    this._breakdownFade = []; this._breakdownCameraState = null; this._breakdownTargetObject = null; this._breakdownActive = false; this._breakdownUnitId = null
    this.presentationMode = presentationMode === 'engineering' ? 'engineering' : 'operations'
    this.cams = []; this.camById = new Map(); this.camHits = []; this.camLayerOn = true; this.camHover = null; this.camActive = null; this.cameraList = null
    this.initRenderer()
    this.theme = this.readTheme()
    this.weatherState = { rainMmH: 0, durationH: 0, hydraulics: null }
    this.stormIntensity = 0
    this.applyTheme(this.theme, false)
    this._onTheme = event => this.setTheme(event.detail?.theme || event.detail?.mode || event.detail || this.readTheme(), false)
    window.addEventListener('sw:twin3d-theme', this._onTheme)
    this._tourHost = { goTourStep: step => this.goTourStep(step), clearTourHighlight: () => this.clearTourHighlight() }
    this._onTour = event => event.detail?.clear ? this._tourHost.clearTourHighlight() : this._tourHost.goTourStep(event.detail?.step ?? event.detail)
    window.addEventListener('sw:twin3d-tour', this._onTour)
    window.__tw3dActiveTourHost = this._tourHost
  }

  // ---------- 渲染器 / 场景 ----------
  readTheme() {
    try { return sessionStorage.getItem('sw-platform:twin3d-theme:v1') || 'day' } catch { return 'day' }
  }
  makeDaySky() {
    const canvas = document.createElement('canvas'); canvas.width = 8; canvas.height = 256
    const ctx = canvas.getContext('2d'), gradient = ctx.createLinearGradient(0, 0, 0, 256)
    gradient.addColorStop(0, '#051122'); gradient.addColorStop(0.46, '#0f2c52'); gradient.addColorStop(1, '#081a32')
    ctx.fillStyle = gradient; ctx.fillRect(0, 0, canvas.width, canvas.height)
    const texture = new THREE.CanvasTexture(canvas); texture.colorSpace = THREE.SRGBColorSpace; return texture
  }
  setTheme(theme, persist = true) {
    const next = theme === 'night' ? 'night' : 'day'
    this.theme = next
    if (persist) try { sessionStorage.setItem('sw-platform:twin3d-theme:v1', next) } catch { /* storage can be disabled */ }
    this.applyTheme(next, true)
    if (persist) window.dispatchEvent(new CustomEvent('sw:twin3d-theme', { detail: { theme: next } }))
  }
  setPresentationMode(mode, persist = true) {
    this.presentationMode = mode === 'engineering' ? 'engineering' : 'operations'
    if (persist) {
      try { sessionStorage.setItem('sw-platform:wwtp-presentation:v1', this.presentationMode) } catch { /* storage can be disabled */ }
    }
    this.applyTheme(this.theme, true)
  }
  applyTheme(theme, refresh = true) {
    if (!this.scene || !this.sun) return
    const night = theme === 'night'
    const engineering = this.presentationMode === 'engineering'
    const bg = engineering ? 0x071526 : night ? 0x040b16 : null
    this.scene.background = engineering || night ? new THREE.Color(bg) : this.skyTex
    this.scene.environmentIntensity = engineering ? 0.92 : night ? LOOK.envIntensity * 0.56 : LOOK.envIntensity
    this.renderer.toneMappingExposure = engineering ? 1.06 : night ? 1.05 : LOOK.exposure
    this.scene.traverse(object => {
      if (object.isHemisphereLight) object.intensity = engineering ? 1.05 : night ? LOOK.hemi * 0.58 : LOOK.hemi
      else if (object.isDirectionalLight && object !== this.sun) object.intensity = engineering ? 0.68 : night ? LOOK.fill * 0.62 : LOOK.fill
    })
    this.sun.color.set(engineering ? 0xeef6ff : night ? 0x86b9ee : 0xfff3d8); this.sun.intensity = engineering ? 1.65 : night ? LOOK.sun * 0.42 : LOOK.sun
    this.sun.castShadow = engineering || !night; this.renderer.shadowMap.enabled = engineering || !night || !this.lowGpu
    const fogColor = engineering ? 0x071526 : night ? 0x040b16 : 0x0b1f38
    this.scene.fog = this.L ? new THREE.Fog(fogColor, this.radius * LOOK.fogNear, this.radius * LOOK.fogFar) : null
    const materialMode = engineering ? 'engineering' : night ? 'night' : 'day'
    try {
      applyWwtpTheme(engineering ? 'day' : night ? 'night' : 'day')
      applyWwtpModelPalette(this.worldRoot, materialMode)
      applySitePresentation(this.site, this.presentationMode)
      this.labels?.el?.classList.toggle('is-engineering', engineering)
    } catch { /* optional site theme hook */ }
    if (refresh) { this.renderer.shadowMap.needsUpdate = true; this.markActive?.() }
  }
  setWeatherState({ rainMmH = 0, durationH = 0, hydraulics = null } = {}) {
    this.weatherState = { rainMmH: Math.max(0, Number(rainMmH) || 0), durationH: Math.max(0, Number(durationH) || 0), hydraulics }
    this.stormIntensity = THREE.MathUtils.clamp(Number(hydraulics?.rainIntensity ?? this.weatherState.rainMmH / 100) || 0, 0, 1)
    this.flow?.setStormIntensity?.(this.stormIntensity)
    if (this.scene && this.stormIntensity > 0 && !this.weather) {
      try { this.weather = createWeatherAtmosphere(this.scene, { area: [this.L?.bounds?.x1 - this.L?.bounds?.x0 || 180, this.L?.bounds?.z1 - this.L?.bounds?.z0 || 140], height: 46, count: this.lowGpu ? 100 : 420 }) } catch (e) { console.warn('[twin3d] 天气效果初始化失败', e) }
    }
    this.markActive?.()
  }
  goTourStep(step) {
    const source = step?.step ?? step
    const keys = Array.isArray(source) ? source : Array.isArray(source?.highlight) ? source.highlight : [source?.highlight, source?.title, source?.name, source].filter(Boolean)
    const text = keys.flat(Infinity).filter(v => typeof v === 'string').join(' ').toLowerCase()
    const aliases = { screen: ['格栅', '预处理', '进水', 'screen', 'grit'], bio: ['生化', '生物', '曝气', 'bio', 'aao', 'ifas', 'ags', 'mbr'], clarifier: ['沉淀', '二沉', 'clarifier', 'sediment'], filter: ['过滤', '深度处理', 'filter', 'disinfect', 'uv'], sludge: ['污泥', '脱水', 'sludge'] }
    const wanted = Object.entries(aliases).filter(([, words]) => words.some(word => text.includes(word))).map(([key]) => key)
    const item = this.items.find(it => wanted.some(key => it.type.toLowerCase().includes(key) || it.name.toLowerCase().includes(key)))
    const unitId = item?.unitId ?? this.items.find(it => wanted.some(key => it.type.toLowerCase().includes(key)))?.unitId
    if (unitId != null) this.selectUnit(unitId, { fly: true }); else if (item) { this.clearTourHighlight(); const box = item.box.clone(); const { pos, target } = this.camFor(box, { k: 1.05, dir: [0.42, 0.72, 1], minDist: 32 }); this.flyTo(pos, target, 1.5) }
    return unitId != null || !!item
  }
  clearTourHighlight() { this.selectUnit(null, { fly: false }) }
  initRenderer() {
    const r = this.renderer = new THREE.WebGLRenderer({ antialias: true, alpha: false, preserveDrawingBuffer: false, powerPreference: 'high-performance' })
    r.setClearColor(P.bg, 1)
    try {
      const gl = r.getContext(), ext = gl.getExtension('WEBGL_debug_renderer_info')
      const name = ext ? gl.getParameter(ext.UNMASKED_RENDERER_WEBGL) : ''
      this.lowGpu = /swiftshader|llvmpipe|software/i.test(name)
    } catch (e) { this.lowGpu = false }
    r.setPixelRatio(this.lowGpu ? 1 : Math.min(window.devicePixelRatio || 1, 1.5))
    r.outputColorSpace = THREE.SRGBColorSpace; r.toneMapping = THREE.ACESFilmicToneMapping; r.toneMappingExposure = LOOK.exposure
    r.shadowMap.enabled = true; r.shadowMap.type = this.lowGpu ? THREE.PCFShadowMap : THREE.PCFSoftShadowMap
    r.domElement.className = 't3-canvas'
    // 静态阴影：场景装配后只烘一次（build 末尾 needsUpdate），结构变化时再手动刷新；软件渲染另外降帧
    r.shadowMap.autoUpdate = false
    const scene = this.scene = new THREE.Scene()
    this.worldRoot = new THREE.Group()
    this.worldRoot.name = 'wwtp_world_root'
    scene.add(this.worldRoot)
    this.skyTex = this.makeDaySky(); scene.background = this.skyTex; scene.fog = null
    const pm = new THREE.PMREMGenerator(r); this.envTex = pm.fromScene(new RoomEnvironment(), 0.04).texture; pm.dispose()
    scene.environment = this.envTex; scene.environmentIntensity = LOOK.envIntensity
    this.camera = new THREE.PerspectiveCamera(40, 1, 0.5, 3000)
    scene.add(new THREE.HemisphereLight(P.hemiSky, P.hemiGround, LOOK.hemi))
    const sun = this.sun = new THREE.DirectionalLight(P.sun, LOOK.sun); sun.castShadow = true
    sun.shadow.mapSize.set(2048, 2048); sun.shadow.bias = -0.0005; sun.shadow.normalBias = 0.05
    scene.add(sun, sun.target)
    const fill = new THREE.DirectionalLight(P.fill, LOOK.fill); fill.position.set(-200, 160, -120); scene.add(fill)
    this.labels = new LabelLayer(() => this.markActive())
    this.host.appendChild(r.domElement); this.host.appendChild(this.labels.el)
    this.raycaster = new THREE.Raycaster()
    if (!this.lowGpu) this.initBloom()
  }
  // 辉光：仅非低端 GPU；高阈值低强度，只让状态灯/流向箭头/紫外灯等发光件微微泛光。
  // 画布保持透明叠加：自定义合成把辉光亮度写入 alpha，透明区域也能看到光晕而不会整体变黑。
  initBloom() {
    try {
      const gl2 = this.renderer.capabilities.isWebGL2 !== false   // 多重采样渲染缓冲需 WebGL2（新版 three 恒为 WebGL2）
      this._msaa = gl2
      const rt = new THREE.WebGLRenderTarget(1, 1, { type: THREE.HalfFloatType, samples: gl2 ? 4 : 0 })   // T24：默认档恢复 4×MSAA（composer 离屏不吃 antialias，靠 samples）
      const comp = this.composer = new EffectComposer(this.renderer, rt)
      comp.addPass(new RenderPass(this.scene, this.camera))
      const b = this.bloom = new UnrealBloomPass(new THREE.Vector2(256, 256), LOOK.bloom.strength, LOOK.bloom.radius, LOOK.bloom.threshold)
      const bm = b.blendMaterial
      bm.blending = THREE.CustomBlending; bm.blendSrc = bm.blendDst = bm.blendSrcAlpha = bm.blendDstAlpha = THREE.OneFactor
      bm.fragmentShader = 'uniform float opacity; uniform sampler2D tDiffuse; varying vec2 vUv; void main(){ vec3 c = texture2D(tDiffuse, vUv).rgb * opacity; gl_FragColor = vec4(c, clamp(max(c.r, max(c.g, c.b)), 0.0, 1.0)); }'
      bm.needsUpdate = true
      comp.addPass(b); comp.addPass(this.outPass = new OutputPass())
    } catch (e) { console.warn('[twin3d] 辉光初始化失败，降级为直接渲染', e); this.composer = null }
  }

  // ---------- 场景装配 ----------
  async build() {
    const plan = makePlan(this.units, this.plant)
    plan.push(
      { key: 'site-office', type: 'office', name: TYPE_NAME.office, zone: 'front', col: 'front', unitId: null, idx: 0, count: 1 },
      { key: 'site-power-room', type: 'power_room', name: TYPE_NAME.power_room, zone: 'front', col: 'front', unitId: null, idx: 0, count: 1 },
    )
    const types = [...new Set(plan.map(it => it.type).filter(t => t !== 'office' && t !== 'power_room'))]
    let done = 0
    const totalSteps = types.length + plan.length * 2
    this.emit('progress', { done, total: totalSteps })
    const mods = {}
    await Promise.all(types.map(t => loadModel(t).then(m => { mods[t] = m; this.emit('progress', { done: ++done, total: totalSteps }) })))
    if (this.disposed) return
    this.modelStat = { real: types.filter(t => mods[t]), placeholder: types.filter(t => !mods[t]) }
    // 辅助建筑归属：鼓风机房 → 生物池单元，加药间 → 高效沉淀/消毒单元（设备台账中鼓风机、加药装置挂在这些单元下）
    const firstOf = ts => plan.find(it => !it.aux && ts.includes(it.type))
    const bio = firstOf(['aao_tank', 'ifas_tank', 'ags_reactor', 'mbr_tank'])
    const dos = firstOf(['high_eff_sed', 'hypo_disinfect', 'deep_bed_filter', 'uv_channel'])
    for (const it of plan) {
      if (it.type === 'blower_house' && bio) { it.unitId = bio.unitId; it.unit = bio.unit; it.order = bio.order }
      if (it.type === 'dosing_house' && dos) { it.unitId = dos.unitId; it.unit = dos.unit; it.order = dos.order }
    }
    // 分帧异步构建模型（失败兜底占位，单帧预算 12ms 避免阻塞首屏交互）
    let tSlice = performance.now()
    for (const it of plan) {
      if (this.disposed) return
      // T29：模型 build 读取 opts.lowGpu 切换低显卡几何/实例预算（M10/M11b/M12/3D-01）
      const opts = { id: it.key, name: it.name, status: 'run', code: it.unit?.code || it.type, variant: it.variant, lowGpu: !!this.lowGpu }
      let obj = null
      try {
        if (it.type === 'office') obj = buildOffice(opts)
        else if (it.type === 'power_room') obj = buildPowerRoom(opts)
        else if (mods[it.type]) obj = mods[it.type].build(opts)
      } catch (e) { console.warn('[twin3d] 模型构建失败，使用占位', it.type, e); obj = null }
      if (!obj || !obj.isObject3D) obj = buildPlaceholder(it.type, opts)
      obj.traverse(o => { if (o.isMesh && o.castShadow === false && !o.material?.transparent) o.castShadow = true })
      obj.updateMatrixWorld(true)
      // T23：屋顶构件（对象或材质带 roof 标记），选中单元 / 分层展开时隐藏
      const roofs = [], enclosures = []
      const equipRoots = (Array.isArray(obj.userData.equip) ? obj.userData.equip : []).map(e => e?.object).filter(Boolean)
      const isInEquip = o => { let p = o; while (p && p !== obj) { if (equipRoots.includes(p) || p.userData?.__equip) return true; p = p.parent } return false }
      obj.traverse(o => {
        const mat = !Array.isArray(o.material) ? o.material : null
        if (o.userData.roof || (o.isMesh && mat?.userData?.roof)) roofs.push(o)
        let p = o, marked = false
        while (p && p !== obj) { if (p.userData?.enclosure === true || p.userData?.wall === true) { marked = true; break } p = p.parent }
        if (!isInEquip(o) && (marked || (o.isMesh && (mat?.userData?.enclosure === true || mat === M.wallPanel)))) enclosures.push(o)
      })
      const box = new THREE.Box3()
      obj.traverse(o => { if ((o.isMesh || o.isInstancedMesh) && !o.userData.noPick && o.geometry) { o.geometry.computeBoundingBox?.(); const b = o.geometry.boundingBox; if (b) box.union(b.clone().applyMatrix4(o.matrixWorld)) } })
      if (box.isEmpty()) box.setFromObject(obj)
      const sz = box.getSize(new THREE.Vector3()), c = box.getCenter(new THREE.Vector3())
      it.obj = obj; it.fp = { w: Math.max(4, sz.x), d: Math.max(4, sz.z) }; it.off = c; it.h = box.max.y
      it.status = 'run'; it.roofs = roofs; it.enclosures = [...new Set(enclosures)]
      obj.userData.__item = it
      obj.userData.modelKey = it.type
      obj.userData.unitType = it.type === 'office' || it.type === 'power_room' ? 'building' : it.type
      this.emit('progress', { done: ++done, total: totalSteps })
      if (performance.now() - tSlice >= 12) {
        await yieldFrame()
        if (this.disposed) return
        tSlice = performance.now()
      }
    }
    const L = this.L = arrange(plan, it => it.fp)
    this.items = L.items
    for (const it of this.items) {
      it.obj.position.set(it.x - it.off.x, 0, it.z - it.off.z)
      it.box = new THREE.Box3().setFromCenterAndSize(new THREE.Vector3(it.x, it.h / 2, it.z), new THREE.Vector3(it.w, it.h, it.d))
      if (it.unitId != null) { if (!this.byUnit.has(it.unitId)) this.byUnit.set(it.unitId, []); this.byUnit.get(it.unitId).push(it) }
      // 可点击设备
      const eq = Array.isArray(it.obj.userData.equip) ? it.obj.userData.equip : []
      it.equip = eq.filter(e => e && e.object && e.object.isObject3D).map((e, i) => ({ ...e, item: it, i }))
      it.equip.forEach(e => { e.object.userData.__equip = e })
    }
    // 出水口位置（东侧，最后一个水线单元）
    const waterItems = this.items.filter(it => it.water)
    const last = waterItems.sort((a, b) => b.x - a.x)[0]
    L.outfall = { z: last ? last.z : 0 }
    this.site = buildSite(L, this.plant?.name); this.scene.add(this.site)
    // 工艺管线
    this.flow = new FlowLines()
    for (const c of connections(this.items)) this.flow.add(c.kind, routeOf(c, L))
    const first = this.items.filter(it => it.water && !it.aux).sort((a, b) => a.order - b.order || a.x - b.x)[0]
    if (first) this.flow.add('water', [[L.bounds.x0, first.z], [first.x - first.w / 2, first.z]])
    if (last) this.flow.add('water', [[last.x + last.w / 2, last.z], [L.bounds.x1, last.z]])
    this.scene.add(this.flow.group)
    this.applyTheme(this.theme, false)
    this.fitShadow()
    this.buildViews()
    this.mount()
    this.setView('all', true)
    // 首批核心构筑物立即可见并触发首帧渲染，其余单元按 12ms 帧预算渐进挂载
    const mountItem = it => {
      (this.worldRoot || this.scene).add(it.obj)
      it.obj.updateMatrixWorld(true)
      this.addRing(it)
      this.emit('progress', { done: ++done, total: totalSteps })
    }
    let mSlice = performance.now()
    for (let idx = 0; idx < this.items.length; idx++) {
      mountItem(this.items[idx])
      if (idx === 3) {
        this.markActive()
        await yieldFrame()
        if (this.disposed) return
        mSlice = performance.now()
      } else if (idx > 3 && performance.now() - mSlice >= 12) {
        this.markActive()
        await yieldFrame()
        if (this.disposed) return
        mSlice = performance.now()
      }
    }
    this.buildLabels()
    if (this.cameraList) this.setCameras(this.cameraList)
    this.syncCut()
    this.renderer.shadowMap.needsUpdate = true
    this.markActive()
    if (typeof window !== 'undefined') window.__twin3d = this
    this.emit('progress', { done: totalSteps, total: totalSteps })
    this.emit('ready', { models: this.modelStat, items: this.items.length })
  }
  addRing(it) {
    const round = it.type === 'circular_clarifier'
    const mat = new THREE.MeshBasicMaterial({ color: ST_COLOR.run, transparent: true, opacity: 0.55, depthWrite: false, side: THREE.DoubleSide })
    let geo
    if (round) { const r = Math.max(it.w, it.d) / 2; geo = new THREE.RingGeometry(r + 0.9, r + 1.28, 72) }
    else {
      const hw = it.w / 2 + 1.45, hd = it.d / 2 + 1.45, s = rr(hw, hd, 1.9); s.holes.push(rr(hw - 0.38, hd - 0.38, 1.55)); geo = new THREE.ShapeGeometry(s, 8)
    }
    const ring = new THREE.Mesh(geo, mat); ring.rotation.x = -Math.PI / 2; ring.position.set(it.x, 0.06, it.z); ring.renderOrder = 3; ring.userData.noPick = true
    it.ring = ring; it.ringMat = mat; this.scene.add(ring)
    if (it.type === 'office' || it.type === 'power_room') ring.visible = false
  }
  fitShadow() {
    const B = this.L.bounds, cx = (B.x0 + B.x1) / 2, cz = (B.z0 + B.z1) / 2, R = Math.max(B.x1 - B.x0, B.z1 - B.z0) / 2 + 30
    const s = this.sun; s.position.set(cx + R * 0.55, R * 1.4, cz + R * 0.75); s.target.position.set(cx, 0, cz)
    Object.assign(s.shadow.camera, { left: -R * 1.05, right: R * 1.05, top: R * 0.9, bottom: -R * 0.9, near: 10, far: R * 4 })
    s.shadow.camera.updateProjectionMatrix()
    this.center = new THREE.Vector3(cx, 0, cz); this.radius = R
    // 轻量线性雾：远处构筑物向 HUD 深蓝底色收敛，与地台渐隐一起消除硬边
    const fog = this.presentationMode === 'engineering' ? 0x071526 : this.theme === 'night' ? 0x040b16 : 0x0b1f38
    this.scene.fog = new THREE.Fog(fog, R * LOOK.fogNear, R * LOOK.fogFar)
  }

  // ---------- 视角 ----------
  buildViews() {
    const boxOf = list => { const b = new THREE.Box3(); list.forEach(it => b.union(it.box)); return b }
    // 全景：模型群实际包围盒 ∪ 工艺管线包围盒（不再用带边距的 bounds + 固定 k）
    const all = boxOf(this.items)
    if (this.flow?.group) { const fb = new THREE.Box3().setFromObject(this.flow.group); if (!fb.isEmpty()) all.union(fb) }
    this.views = { all: { box: all, fill: 0.97 } }
    for (const z of Object.keys(ZONES)) { const list = this.items.filter(it => it.zone === z); if (list.length) this.views[z] = { box: boxOf(list), fill: 0.86 } }
  }
  // 投影拟合：给定观察方向，求使包围盒 8 个角点全部落入可视区（扣除浮层边距）的最小距离，
  // 并平移目标点让投影外框居中于可视区；迭代 4 次收敛
  fitBox(box, { dir = [0.16, 0.86, 1], fill = 0.97, pad = { t: 58, b: 52, l: 18, r: 18 } } = {}) {
    const w = this.size?.w || 1600, h = this.size?.h || 1000
    const d = new THREE.Vector3(...dir).normalize()
    const right = new THREE.Vector3().crossVectors(new THREE.Vector3(0, 1, 0), d).normalize()
    const up = new THREE.Vector3().crossVectors(d, right).normalize()
    const tanV = Math.tan(THREE.MathUtils.degToRad(this.camera.fov) / 2), tanH = tanV * (w / h)
    // 可视区（NDC）
    const nx0 = -1 + 2 * pad.l / w, nx1 = 1 - 2 * pad.r / w, ny0 = -1 + 2 * pad.b / h, ny1 = 1 - 2 * pad.t / h
    const cxN = (nx0 + nx1) / 2, cyN = (ny0 + ny1) / 2, hx = (nx1 - nx0) / 2 * fill, hy = (ny1 - ny0) / 2 * fill
    const corners = []
    for (const x of [box.min.x, box.max.x]) for (const y of [box.min.y, box.max.y]) for (const z of [box.min.z, box.max.z]) corners.push(new THREE.Vector3(x, y, z))
    const c = box.getCenter(new THREE.Vector3())
    const target = new THREE.Vector3(c.x, Math.min(c.y, 2), c.z)
    let dist = 60
    for (let it = 0; it < 4; it++) {
      dist = 10
      for (const p of corners) {
        const v = p.clone().sub(target), px = v.dot(right), py = v.dot(up), pz = v.dot(d)
        const ex = px >= 0 ? cxN + hx : -(cxN - hx), ey = py >= 0 ? cyN + hy : -(cyN - hy)
        dist = Math.max(dist, pz + Math.abs(px) / (tanH * ex), pz + Math.abs(py) / (tanV * ey))
      }
      let mnx = Infinity, mxx = -Infinity, mny = Infinity, mxy = -Infinity
      for (const p of corners) {
        const v = p.clone().sub(target), dep = dist - v.dot(d)
        const sx = v.dot(right) / (dep * tanH), sy = v.dot(up) / (dep * tanV)
        mnx = Math.min(mnx, sx); mxx = Math.max(mxx, sx); mny = Math.min(mny, sy); mxy = Math.max(mxy, sy)
      }
      // 投影外框中心对齐可视区中心（屏幕偏移换算为目标点平移）
      target.addScaledVector(right, ((mnx + mxx) / 2 - cxN) * dist * tanH).addScaledVector(up, ((mny + mxy) / 2 - cyN) * dist * tanV)
    }
    // 目标点沿视线滑回地面附近（相机位置与画面不变），避免被 controls 的 y 限位截断
    const pos = target.clone().addScaledVector(d, dist)
    const s = (Math.min(c.y, 2) - target.y) / d.y
    target.addScaledVector(d, s)
    return { pos, target }
  }
  camFor(box, { dir = [0.28, 0.82, 1], k = 1, minDist = 40, inset = 0 } = {}) {
    const c = box.getCenter(new THREE.Vector3()), s = box.getSize(new THREE.Vector3())
    const aspect = this.size ? this.size.w / this.size.h : 1.6
    const fov = THREE.MathUtils.degToRad(this.camera.fov)
    const rx = s.x / 2 / aspect, rz = s.z / 2
    const r = Math.max(rx, rz * 0.85, s.y * 0.6, 6)
    const dist = Math.max(minDist, r / Math.tan(fov / 2) * k)
    const d = new THREE.Vector3(...dir).normalize()
    const target = new THREE.Vector3(c.x, Math.min(c.y, 2), c.z + s.z * 0.02)
    // 右侧浮动面板遮挡：把目标点向屏幕右侧平移，使对象落在可见区中部
    if (inset && this.size) {
      const right = new THREE.Vector3().crossVectors(new THREE.Vector3(0, 1, 0), d).normalize().negate()
      const viewW = 2 * dist * Math.tan(fov / 2) * aspect
      target.addScaledVector(right, -(inset / 2) / this.size.w * viewW)
    }
    return { pos: target.clone().addScaledVector(d, dist), target }
  }
  setView(name, instant = false) {
    const v = this.views?.[name]; if (!v) return
    this.stopPatrol(); this.currentView = name
    const { pos, target } = this.fitBox(v.box, { fill: v.fill, dir: name === 'all' ? [0.16, 0.86, 1] : [0.3, 0.85, 1] })
    if (name === 'all') this._allDist = pos.distanceTo(target)
    this.flyTo(pos, target, instant ? 0 : 1.6)
    this.emit('view', name)
  }
  flyTo(pos, target, dur = 1.5) {
    this.markActive()
    if (!this.controls || dur <= 0) { this.camera.position.copy(pos); this._target0 = target.clone(); if (this.controls) this.controls.target.copy(target); this.camera.lookAt(target); this.tween = null; return }
    this.tween = { t: 0, dur, p0: this.camera.position.clone(), p1: pos.clone(), t0: this.controls.target.clone(), t1: target.clone() }
  }
  unitBox(unitId) { const b = new THREE.Box3(); (this.byUnit.get(unitId) || []).forEach(it => b.union(it.box)); return b }
  flyToUnit(unitId, dur = 1.6) {
    const list = this.byUnit.get(unitId); if (!list) return
    const main = list.filter(it => !it.aux); const b = new THREE.Box3(); (main.length ? main : list).forEach(it => b.union(it.box))
    const { pos, target } = this.camFor(b, { k: 0.85, dir: [0.42, 0.72, 1], minDist: 34, inset: this.panelInset.unit })
    this.flyTo(pos, target, dur)
  }
  flyToEquip(e) {
    const b = new THREE.Box3().setFromObject(e.object); if (b.isEmpty()) return
    const sz = b.getSize(new THREE.Vector3()); if (Math.max(sz.x, sz.z) < 6) b.expandByVector(new THREE.Vector3(3, 1, 3))
    const { pos, target } = this.camFor(b, { k: 1.5, dir: [0.45, 0.62, 1], minDist: 14, inset: this.panelInset.equip })
    target.y = Math.min((b.min.y + b.max.y) / 2, 4); this.flyTo(pos, target, 1.3)
  }

  // ---------- 标签 ----------
  buildLabels() {
    for (const [unitId, list] of this.byUnit) {
      const main = list.filter(it => !it.aux); if (!main.length) continue
      const anchor = new THREE.Vector3(); main.forEach(it => anchor.add(new THREE.Vector3(it.x, 0, it.z))); anchor.multiplyScalar(1 / main.length)
      anchor.y = Math.max(...main.map(it => it.h)) + 0.9
      const it = this.labels.add({ id: 'u' + unitId, anchor, priority: 5, cls: 't3-lb-unit is-compact', onClick: () => this.selectUnit(unitId, { fly: true }) })
      this.unitLabels.set(unitId, it); this.refreshLabel(unitId)
    }
    this.auxLabels = this.items.filter(it => it.aux).map(it => {
      const lb = this.labels.add({ id: it.key, anchor: new THREE.Vector3(it.x, it.h + 0.6, it.z), priority: 1, cls: 't3-lb-aux', html: `<span>${TYPE_NAME[it.type] || it.name}</span>` })
      return lb
    })
  }
  setStats(stats = [], latest = {}) {
    this.latest = latest
    for (const s of stats) this.unitStat.set(s.unitId, s)
    for (const [unitId, list] of this.byUnit) {
      const s = this.unitStat.get(unitId), st = s?.status || {}
      const ust = st.fault > 0 ? 'fault' : st.maintain > 0 ? 'maint' : st.running > 0 ? 'run' : s ? 'idle' : 'run'
      const mst = st.running > 0 ? 'run' : st.fault > 0 ? 'fault' : st.maintain > 0 ? 'maint' : s ? 'idle' : 'run'
      for (const it of list) {
        it.status = ust
        if (it.modelStatus !== mst) { it.modelStatus = mst; try { it.obj.userData.setStatus?.(mst) } catch (e) { /* 模型状态接口异常时忽略 */ } }
      }
      this.refreshLabel(unitId)
    }
    this.refreshRings(); this.markActive()
  }
  keyValue(unitId) {
    const it = this.byUnit.get(unitId)?.[0]; if (!it) return ''
    const L = this.latest || {}, f = (v, n) => (v == null ? '--' : (+v).toFixed(n))
    const s = this.unitStat.get(unitId)
    switch (it.type) {
      case 'bar_screen': case 'membrane_screen': return `进水 <b>${f(L.inflow, 0)}</b> m³/h`
      case 'fine_screen_grit': return `进水COD <b>${f(L.cod_in, 0)}</b> mg/L`
      case 'aao_tank': case 'ifas_tank': case 'ags_reactor': return `DO <b>${f(L.do_avg, 2)}</b> · MLSS <b>${f(L.mlss, 0)}</b>`
      case 'mbr_tank': return `MLSS <b>${f(L.mlss, 0)}</b> mg/L`
      case 'circular_clarifier': return it.variant === 'primary' ? `进水TP <b>${f(L.tp_in, 2)}</b> mg/L` : `出水氨氮 <b>${f(L.nh3_out, 2)}</b> mg/L`
      case 'high_eff_sed': case 'buffer_tank': return `出水TP <b>${f(L.tp_out, 3)}</b> mg/L`
      case 'deep_bed_filter': return `出水TN <b>${f(L.tn_out, 2)}</b> mg/L`
      case 'uv_channel': case 'hypo_disinfect': return `出水COD <b>${f(L.cod_out, 1)}</b> mg/L`
      default: return ''   // 设备数/健康度统一由 l2 的 dv 段展示，避免铭牌重复
    }
  }
  refreshLabel(unitId) {
    const lb = this.unitLabels.get(unitId); if (!lb) return
    const list = this.byUnit.get(unitId), it = list[0], s = this.unitStat.get(unitId)
    const st = it.status || 'run', flt = s?.status?.fault || 0
    const name = it.unit?.name || it.name
    const dev = s ? `<span class="dv">设备 ${s.total} · 健康 ${(+s.avgHealth).toFixed(1)}</span>` : ''
    this.labels.setHtml(lb, `<div class="l1"><i class="dot st-${st}"></i><b>${name}</b><span class="flt${flt ? '' : ' is-clear'}">故障 ${flt}</span></div><div class="l2"><span>${this.keyValue(unitId)}</span>${dev}</div>`)
    lb.wrap.classList.toggle('is-sel', this.selected === unitId)
    lb.wrap.classList.toggle('is-alarm', st === 'fault')
    lb.wrap.classList.toggle('is-patrol', this.patrolUnit === unitId)
  }
  refreshRings() {
    for (const it of this.items) {
      if (!it.ringMat) continue
      const sel = this.selected != null && it.unitId === this.selected, hov = this.hovered?.unitId != null && it.unitId === this.hovered.unitId
      it.ringMat.color.setHex(sel ? ST_COLOR.sel : ST_COLOR[it.status] ?? ST_COLOR.run)
      it.ring.scale.setScalar(1); it.ringMat.opacity = sel || hov ? 0.95 : 0.55
    }
  }
  setLabels(on) { this.labelsOn = !!on; this.labels.visible = this._breakdownActive ? false : this.labelsOn; this.markActive() }
  setFlow(on) { this.flowOn = on; this.flow?.setVisible(on); this.markActive() }

  // ---------- 摄像头（T23-T） ----------
  // 布点：spot=unit 放所属单元包围盒外角（依次右前、左前、右后、左后，超过 4 台向外错开一圈），朝向单元中心；
  // perimeter_east / perimeter_west 沿东 / 西边界均布；其余（perimeter、external、未匹配到单元）沿南北边界交替均布，朝向厂内。
  // 列表 id 集合不变时只刷新在线 / 待处理状态，不重建。
  setCameras(list = []) {
    this.cameraList = Array.isArray(list) ? list : []
    if (!this.L || this.disposed) return
    list = this.cameraList
    const key = list.map(c => c.id).join(',')
    if (this.camGroup && key === this._camKey) {
      for (const cam of list) { const r = this.camById.get(cam.id); if (r) { r.cam = cam; r.obj.userData.setState({ online: !!cam.online, pending: cam.pending24h > 0 }) } }
      this.markActive(); return
    }
    const actId = this.camActive?.cam.id
    this.clearCameras(); this._camKey = key
    const g = this.camGroup = new THREE.Group(); g.name = 'cameras'; g.visible = this.camLayerOn; this.scene.add(g)
    const B = this.L.bounds, cx = (B.x0 + B.x1) / 2, cz = (B.z0 + B.z1) / 2, IN = 3
    const add = (cam, x, z, target, kind) => {
      const obj = buildCctv({ kind, online: !!cam.online, pending: cam.pending24h > 0 })
      obj.position.set(x, 0, z); aimCctv(obj, target); if (this._camS) obj.scale.setScalar(this._camS); g.add(obj)
      const rec = { cam, obj }
      obj.traverse(o => { if (o.userData.cctvHit) { o.userData.__cam = rec; this.camHits.push(o) } })
      this.cams.push(rec); this.camById.set(cam.id, rec)
    }
    const inward = (x, z, d = 28) => { const vx = cx - x, vz = cz - z, n = Math.hypot(vx, vz) || 1; return new THREE.Vector3(x + vx / n * d, 0, z + vz / n * d) }
    const units = new Map(), east = [], west = [], ns = []
    for (const cam of list) {
      if (cam.spot === 'unit' && this.byUnit.has(cam.unitId)) { if (!units.has(cam.unitId)) units.set(cam.unitId, []); units.get(cam.unitId).push(cam) }
      else if (cam.spot === 'perimeter_east') east.push(cam)
      else if (cam.spot === 'perimeter_west') west.push(cam)
      else ns.push(cam)
    }
    const CORNER = [[1, 1], [-1, 1], [1, -1], [-1, -1]]
    for (const [uid, cams] of units) {
      const all = this.byUnit.get(uid), main = all.filter(it => !it.aux)
      const b = new THREE.Box3(); (main.length ? main : all).forEach(it => b.union(it.box))
      const c = b.getCenter(new THREE.Vector3()); c.y = b.max.y * 0.35
      cams.forEach((cam, i) => {
        const [sx, sz] = CORNER[i % 4], k = Math.floor(i / 4), off = 2.4 + k * 3.2
        add(cam, (sx > 0 ? b.max.x : b.min.x) + sx * off - sx * k * 4, (sz > 0 ? b.max.z : b.min.z) + sz * off, c, 'dome')
      })
    }
    const spread = (n, i, a, b) => a + (b - a) * (i + 1) / (n + 1)
    east.forEach((cam, i) => { const x = B.x1 - IN, z = spread(east.length, i, B.z0, B.z1); add(cam, x, z, inward(x, z), 'bullet') })
    west.forEach((cam, i) => { const x = B.x0 + IN, z = spread(west.length, i, B.z0, B.z1); add(cam, x, z, inward(x, z), 'bullet') })
    const nN = Math.ceil(ns.length / 2), nS = ns.length - nN
    ns.forEach((cam, i) => {
      const north = i % 2 === 0, j = Math.floor(i / 2)
      const x = spread(north ? nN : nS, j, B.x0, B.x1), z = north ? B.z0 + IN : B.z1 - IN
      add(cam, x, z, inward(x, z), 'bullet')
    })
    if (actId != null) this.setActiveCamera(actId)
    this.renderer.shadowMap.needsUpdate = true; this.markActive()
  }
  clearCameras() {
    if (this.camHover) this.setCamHover(null)
    if (this.camActive) this.setActiveCamera(null)
    for (const r of this.cams) try { r.obj.userData.dispose?.() } catch (e) { /* ignore */ }
    if (this.camGroup) { this.scene.remove(this.camGroup); this.camGroup = null }
    this.cams = []; this.camById.clear(); this.camHits = []; this._camKey = null
  }
  setCameraLayer(on) {
    this.camLayerOn = !!on
    if (this.camGroup) { this.camGroup.visible = this.camLayerOn; this.renderer.shadowMap.needsUpdate = true }
    if (!on) this.setCamHover(null)
    this.markActive()
  }
  pickCam() {
    if (!this.camGroup?.visible || !this.camHits.length) return null
    const h = this.raycaster.intersectObjects(this.camHits, false)[0]
    return h ? { rec: h.object.userData.__cam, distance: h.distance } : null
  }
  setCamHover(rec) {
    const dom = this.renderer.domElement
    if (this.camHover === rec) { if (rec) dom.style.cursor = 'pointer'; return }
    this.camHover?.obj.userData.setState({ hover: false })
    this.camHover = rec
    if (rec) { rec.obj.userData.setState({ hover: true }); dom.style.cursor = 'pointer' }
    else if (!this.hovered || this.hovered.unitId == null) dom.style.cursor = ''
    this.markActive()
    this.emit('camHover', rec ? rec.cam : null)
  }
  // 弹窗打开时高亮对应摄像头并显示视场锥；传 null 取消
  setActiveCamera(id) {
    this.camActive?.obj.userData.setState({ active: false })
    this.camActive = id != null ? this.camById.get(id) || null : null
    this.camActive?.obj.userData.setState({ active: true })
    this.markActive()
  }
  // 模拟画面：复用本 renderer，用独立 PerspectiveCamera 从镜头位置渲染到离屏 RenderTarget（RenderPass + OutputPass，
  // 色调映射 / sRGB 与主画面一致），读回像素后画到弹窗的 2D canvas。不新开 WebGL 上下文；调用方自行限频（约 15fps）。
  renderCamView(id, canvas) {
    const rec = this.camById.get(id); if (!rec || this.disposed || !canvas) return false
    const w = canvas.width | 0, h = canvas.height | 0; if (w < 2 || h < 2) return false
    let cv = this._cv
    if (!cv || cv.w !== w || cv.h !== h) {
      this.disposeCamView()
      const rt = new THREE.WebGLRenderTarget(w, h, { type: THREE.UnsignedByteType })
      const comp = new EffectComposer(this.renderer, rt); comp.renderToScreen = false
      const cam = new THREE.PerspectiveCamera(56, w / h, 0.3, 1500)
      const out = new OutputPass()
      comp.addPass(new RenderPass(this.scene, cam, null, new THREE.Color(P.bg), 1)); comp.addPass(out)
      cv = this._cv = { w, h, comp, cam, out, buf: new Uint8Array(w * h * 4), img: new ImageData(w, h) }
    }
    const o = rec.obj, pv = o.userData.pivot
    const eye = o.userData.eyeWorld(cv.cam.position)
    const dir = new THREE.Vector3(0, 0, 1).applyQuaternion(pv.getWorldQuaternion(new THREE.Quaternion()))
    cv.cam.lookAt(eye.clone().add(dir))
    const vis = o.visible; o.visible = false
    try { cv.comp.render(0) } finally { o.visible = vis }
    const r = this.renderer
    r.readRenderTargetPixels(cv.comp.readBuffer, 0, 0, w, h, cv.buf)
    r.setRenderTarget(null)
    const d = cv.img.data, row = w * 4
    for (let y = 0; y < h; y++) d.set(cv.buf.subarray((h - 1 - y) * row, (h - y) * row), y * row)
    canvas.getContext('2d').putImageData(cv.img, 0, 0)
    return true
  }
  attachCamView(id, canvas) { this._camView = { id, canvas }; this._camViewT = 0; this.markActive() }
  detachCamView(canvas) { if (!canvas || this._camView?.canvas === canvas) { this._camView = null; this.disposeCamView(); this.markActive() } }
  disposeCamView() {
    const cv = this._cv; if (!cv) return
    try { cv.out.dispose?.(); cv.comp.dispose?.() } catch (e) { /* ignore */ }
    this._cv = null
  }

  // ---------- 交互 ----------
  mount() {
    const c = this.controls = new OrbitControls(this.camera, this.renderer.domElement)
    c.enableDamping = true; c.dampingFactor = 0.08; c.maxPolarAngle = 1.36; c.minDistance = 10; c.maxDistance = this.radius * 3.2; c.screenSpacePanning = false
    // T23 性能：阻尼惯性收尾时 three 每帧都会发 change（位移判定阈值极小），若一律视为交互会让渲染一直停不下来。
    // 只把「拖动中 + 松手后 1.2s」算作交互（满帧），之后剩下的亚像素惯性按空闲帧率收尾；标签照常按相机矩阵变化重排
    c.addEventListener('start', () => { this._ctlOn = true; this._qualityInteractive(true); this.markActive() })
    c.addEventListener('end', () => { this._ctlOn = false; this._ctlEnd = performance.now(); this._qualityInteractive(false); this.markActive() })
    c.addEventListener('change', () => { if (this._ctlOn || performance.now() - (this._ctlEnd || 0) < 1200) this.markActive(); else { this._lbDirty = true; this._wake() } })
    c.zoomSpeed = 1.1; c.rotateSpeed = 0.6
    c.target.copy(this._target0 || this.center)
    c.addEventListener('start', () => { this.tween = null; if (this.patrol) { this.stopPatrol(); this.emit('patrol', null) } })
    this.ro = new ResizeObserver(() => this.resize()); this.ro.observe(this.host); this.resize()
    // T23 性能：窗口缩放只改 ScreenFit 的 transform，ResizeObserver 不触发，另听 window resize 重算像素比
    this._onWin = () => this.resize(); window.addEventListener('resize', this._onWin)
    // T23 性能：三维页关闭覆盖在画布上的毛玻璃（twin3d.css html.tw-noblur）
    document.documentElement.classList.add('tw-noblur')
    const dom = this.renderer.domElement
    this._h = {
      move: e => { this.markActive(); this.onMove(e) }, down: e => { this.markActive(); this._down = [e.clientX, e.clientY] },
      up: e => { if (this._down && Math.hypot(e.clientX - this._down[0], e.clientY - this._down[1]) < 5) this.onClick(e); this._down = null },
      leave: () => { this.setHover(null); this.setCamHover(null) },
    }
    dom.addEventListener('pointermove', this._h.move); dom.addEventListener('pointerdown', this._h.down); dom.addEventListener('pointerup', this._h.up); dom.addEventListener('pointerleave', this._h.leave)
    this.clock = new THREE.Clock(); this.running = true
    this.loop = this.loop.bind(this); this.markActive(); this._raf = requestAnimationFrame(this.loop)
    this._onVis = () => {
      if (document.hidden || !this._paused || !this.running) return
      this._paused = false; this.clock.getDelta(); this.markActive(); this._raf = requestAnimationFrame(this.loop)
    }
    document.addEventListener('visibilitychange', this._onVis)
  }
  resize() {
    const el = this.host; const w = el.clientWidth || 1, h = el.clientHeight || 1
    // T23 性能：舞台经 ScreenFit 缩放，像素比按「屏幕实际像素 / 舞台 CSS 像素」取并限制在 0.75~1.5，避免 Retina 上按 1920×1.5 超采样
    const sc = el.getBoundingClientRect().width / w || 1
    const base = Math.min(this.qMode === 'ultra' ? 2 : 1.75, Math.max(0.75, (window.devicePixelRatio || 1) * sc))
    const cap = this.qMode === 'smooth' || this._qualityDragging ? 1 : base
    const pr = this.lowGpu ? 1 : Math.min(cap, (this.qTier || 0) >= 3 ? 0.75 : cap)
    if (Math.abs(pr - this.renderer.getPixelRatio()) > 0.01) { this.renderer.setPixelRatio(pr); this.composer?.setPixelRatio(pr) }
    this.renderer.setSize(w, h, false); this.composer?.setSize(w, h); this.renderer.domElement.style.width = w + 'px'; this.renderer.domElement.style.height = h + 'px'
    this.camera.aspect = w / h; this.camera.updateProjectionMatrix(); this.size = { w, h }; this._lbDirty = true; this.markActive()
  }
  pick(e) {
    const rect = this.renderer.domElement.getBoundingClientRect()
    const v = new THREE.Vector2(((e.clientX - rect.left) / rect.width) * 2 - 1, -((e.clientY - rect.top) / rect.height) * 2 + 1)
    this.raycaster.setFromCamera(v, this.camera)
    const hits = this.raycaster.intersectObjects(this.items.map(it => it.obj), true)
    for (const h of hits) {
      if (h.object.userData.noPick || !h.object.visible) continue
      let o = h.object, equip = null
      let keepInCut = false
      while (o) { if (!equip && o.userData.__equip) equip = o.userData.__equip; if (o.userData?.keepInCut === true) keepInCut = true; if (o.userData.__item) break; o = o.parent }
      if (!o) continue
      const item = o.userData.__item
      if (item.cutOn && !equip && !keepInCut && h.point.y > item._cutY + 0.02) continue   // T23 去顶：剖切面以上已不可见的部分不参与拾取
      if (item.unitId == null) return { item, unitId: null, equip: null, distance: h.distance }
      return { item, unitId: item.unitId, equip, distance: h.distance }
    }
    return null
  }
  onMove(e) {
    if (this._down) return; const now = performance.now(); if (now - (this._lastPick || 0) < 50) return; this._lastPick = now
    const { p, c } = this.pickAll(e)
    if (c) { this.setHover(null); this.setCamHover(c.rec) } else { this.setCamHover(null); this.setHover(p) }
  }
  // 摄像头与工艺单元同时命中时取更近者（摄像头拾取盒略宽松，给 1m 余量）
  pickAll(e) {
    const p = this.pick(e), c = this.pickCam()
    return c && (!p || c.distance <= p.distance + 1) ? { p: null, c } : { p, c: null }
  }
  onClick(e) {
    const { p, c } = this.pickAll(e)
    if (c) { this.setActiveCamera(c.rec.cam.id); this.emit('camera', c.rec.cam); return }
    if (p && p.unitId == null && p.item.obj.userData.floors) { this.setExplode(this.exploded === p.item ? null : p.item); return }
    if (!p || p.unitId == null) { if (!p) { this.setExplode(null); this.emit('blank') } return }
    if (p.equip && this.selected === p.unitId) { this.selectEquip(p.equip); return }
    this.selectUnit(p.unitId, { fly: true })
    if (p.equip) this.selectEquip(p.equip, { fly: false })
  }
  setHover(p) {
    const key = p ? (p.equip ? 'e' + p.equip.item.key + p.equip.i : 'u' + (p.unitId ?? p.item.key)) : null
    if (this._hoverKey === key) return
    this._hoverKey = key; this.markActive()
    if (this.hovered) this.applyTint(this.hovered, 0)
    this.hovered = p
    if (p && p.unitId != null) this.applyTint(p, 1)
    for (const lb of this.equipLabels) this.labels.setClass(lb, 'is-hovered', !!p?.equip && lb.equip === p.equip)
    this.renderer.domElement.style.cursor = p && (p.unitId != null || p.item.obj.userData.floors) ? 'pointer' : ''
    this.refreshRings()
    this.emit('hover', p ? { unitId: p.unitId, equip: p.equip ? this.equipInfo(p.equip) : null, name: p.item.unit?.name || p.item.name || TYPE_NAME[p.item.type], building: p.unitId == null && !!p.item.obj.userData.floors, exploded: this.exploded === p.item } : null)
  }
  // 高亮：临时替换材质（缓存克隆），取消时只恢复我们替换过的材质，兼容模型自身的材质切换
  applyTint(p, on) {
    if (on && this._breakdownActive) return
    const roots = p.equip ? [p.equip.object] : (this.byUnit.get(p.unitId) || []).map(it => it.obj)
    const k = p.equip ? 0.55 : (this.selected === p.unitId ? 0 : 0.18)
    for (const root of roots) root.traverse(o => {
      if (!o.isMesh || o.userData.noPick) return
      if (on && k > 0) {
        if (o.userData.__tint) return
        const m0 = o.material; if (Array.isArray(m0) || !m0) return
        const ck = m0.uuid + ':' + k
        let m1 = this.tintCache.get(ck)
        if (!m1) {
          m1 = m0.clone()
          if (m1.emissive) { m1.emissive = new THREE.Color(p.equip ? P.hoverEquip : P.hoverUnit); m1.emissiveIntensity = k }
          else if (m1.color) m1.color = m1.color.clone().lerp(new THREE.Color(P.hoverTint), k * 0.6)
          this.tintCache.set(ck, m1)
        }
        o.userData.__tint = { m0, m1 }; o.material = m1
      } else if (o.userData.__tint) {
        if (o.material === o.userData.__tint.m1) o.material = o.userData.__tint.m0
        delete o.userData.__tint
      }
    })
  }
  selectUnit(unitId, { fly = true, silent = false } = {}) {
    if (this.patrol && unitId != null) { this.stopPatrol(); this.emit('patrol', null) }
    if (this.selEquip) this.selectEquip(null)
    const prev = this.selected; this.selected = unitId
    if (prev !== unitId) { if (prev != null) this.setRoof(prev, true); if (unitId != null) this.setRoof(unitId, false) }
    if (this.exploded && (this.exploded.unitId == null ? unitId != null : this.exploded.unitId !== unitId)) this.setExplode(null)
    if (prev != null) this.refreshLabel(prev)
    if (unitId != null) { this.refreshLabel(unitId); if (fly) this.flyToUnit(unitId) }
    this.clearEquipLabels()
    if (unitId != null) this.buildEquipLabels(unitId)
    this.syncCut()
    this._blk = null
    this.refreshRings(); this.markActive()
    if (!silent) this.emit('select', unitId)
  }
  // T23：选中单元去顶（隐藏屋面板与屋顶构件，露出内部设备），取消选中时恢复
  setRoof(unitId, on) {
    let n = 0
    for (const it of this.byUnit.get(unitId) || []) for (const o of it.roofs || []) if (o.visible !== on) { o.visible = on; n++ }
    if (n) { this.renderer.shadowMap.needsUpdate = true; this.markActive() }
  }
  // T23 去顶：带屋面的厂房在檐口下方按水平面剖切（材质局部裁剪面 + 阴影同步裁剪），屋面、檩条、屋架与上部墙体一并去掉，露出室内设备；
  // 设备本体（equip）不剖切。选中单元时该单元自动去顶，工具栏「去顶」对全厂生效；分层展开中的建筑不剖切（楼层会上抬）
  cutInfo(it) {
    if (it._cutY !== undefined) return it._cutY
    if ((!it.roofs || !it.roofs.length) && (!it.enclosures || !it.enclosures.length)) return (it._cutY = null)
    it.obj.updateMatrixWorld(true)
    let y = -Infinity
    for (const o of it.roofs || []) { const b = new THREE.Box3().setFromObject(o); if (!b.isEmpty()) y = Math.max(y, b.min.y) }
    if (!isFinite(y)) y = it.box?.max.y ?? 0
    return (it._cutY = Math.min(y - 0.35, (it.box ? it.box.min.y : 0) + 1.35))
  }
  matOwners() {
    if (this._mo) return this._mo
    const mo = this._mo = new Map()
    this.scene.traverse(o => {
      if (!o.isMesh || !o.material) return
      let p = o, it = null, eq = false
      while (p) { if (p.userData.__equip) eq = true; if (p.userData.__item) { it = p.userData.__item; break } p = p.parent }
      const k = it ? it.key + (eq ? '#e' : '#b') : '#scene'
      for (const m of Array.isArray(o.material) ? o.material : [o.material]) { const v = mo.get(m.uuid); mo.set(m.uuid, v === undefined || v === k ? k : '#multi') }
    })
    return mo
  }
  setCut(it, on, stale) {
    on = !!on
    const exploded = it === this.exploded || it.explodeK > 0
    const breakdownTarget = this._breakdownActive && (this._breakdownUnitId == null || it.unitId === this._breakdownUnitId)
    if (breakdownTarget) {
      for (const o of [...(it.roofs || []), ...(it.enclosures || [])]) o.visible = true
      on = false
    } else {
      for (const o of [...(it.roofs || []), ...(it.enclosures || [])]) o.visible = exploded ? false : !(on || ((it.unitId != null && it.unitId === this.selected)))
      if (exploded) on = false
    }
    if (!!it.cutOn === on) return false
    const y = this.cutInfo(it); if (y == null) return false
    it.cutOn = on; this.renderer.localClippingEnabled = true
    const planes = it._cutPlanes || (it._cutPlanes = [new THREE.Plane(new THREE.Vector3(0, -1, 0), y)])
    const ex = new Set(); for (const e of it.equip || []) e.object.traverse(o => ex.add(o))
    it.obj.traverse(o => { if (o.userData?.keepInCut === true) o.traverse(c => ex.add(c)) })
    const mo = this.matOwners()
    it.obj.traverse(o => {
      if (!o.isMesh || !o.material || ex.has(o) || o.userData?.keepInCut === true) return
      // 只被本单元建筑使用的材质原地加裁剪面（模型动画仍改得到它）；与其他单元/设备/场景共用的材质先克隆一份再改
      if (!o.userData.__cutOwn) {
        const own = m => mo.get(m.uuid) === it.key + '#b' ? m : m.clone()
        o.material = Array.isArray(o.material) ? o.material.map(own) : own(o.material); o.userData.__cutOwn = true
      }
      for (const m of Array.isArray(o.material) ? o.material : [o.material]) { m.clippingPlanes = on ? planes : null; m.clipShadows = true; m.needsUpdate = true; if (stale) stale.add(m.uuid) }
    })
    this.renderer.shadowMap.needsUpdate = true; this.markActive()
    return true
  }
  syncCut() {
    if (!this.items || !this.items.length || !this.renderer) return
    const hv = this.hovered; if (hv && hv.unitId != null) this.applyTint(hv, 0)
    const stale = new Set()
    for (const it of this.items) this.setCut(it, this.cutAll || (it.unitId != null && it.unitId === this.selected), stale)
    if (stale.size) for (const [k, m] of this.tintCache) if (stale.has(k.slice(0, k.lastIndexOf(':')))) { m.dispose(); this.tintCache.delete(k) }
    if (hv && hv.unitId != null) this.applyTint(hv, 1)
  }
  setCutAll(on) { this.cutAll = !!on; this.syncCut(); this.markActive() }
  getBreakdownTargets() {
    const targets = []
    for (const [id, list] of this.byUnit) {
      const item = list.find(entry => !entry.aux && entry.obj)
      if (!item) continue
      const unit = item.unit || this.units?.find(entry => entry.id === id)
      targets.push({
        id,
        label: unit?.name || item.name || TYPE_NAME[item.type] || '构筑物',
        category: unit?.stage || TYPE_NAME[item.type] || item.type,
        key: item.obj.userData?.modelKey || item.type,
      })
    }
    targets.sort((a, b) => {
      const aaoA = a.key === 'aao_tank' || /AAO|生物池/i.test(a.label) ? 0 : 1
      const aaoB = b.key === 'aao_tank' || /AAO|生物池/i.test(b.label) ? 0 : 1
      return aaoA - aaoB || (this.byUnit.get(a.id)?.[0]?.order ?? 0) - (this.byUnit.get(b.id)?.[0]?.order ?? 0)
    })
    return targets
  }
  getUnitBreakdownTarget(unitId) {
    const sceneRoot = this.worldRoot || this.scene
    const list = unitId == null ? [] : this.byUnit.get(unitId) || []
    const main = list.find(it => !it.aux && it.obj) || list.find(it => it.obj) || null
    const unitObj = main?.unit || this.units?.find(u => u.id === unitId) || null
    const key = main?.obj?.userData?.modelKey || main?.type || unitObj?.code || unitObj?.name || 'wwtp'
    const title = unitObj?.name || main?.name || TYPE_NAME[main?.type] || '构筑物'
    return {
      object: main?.obj || null,
      root: main?.obj || sceneRoot,
      id: unitId,
      key,
      title,
    }
  }
  requestRender() {
    if (this.disposed) return
    if (this.renderer?.shadowMap) this.renderer.shadowMap.needsUpdate = true
    this.markActive()
  }
  setBreakdownMode(active, unitId = null) {
    const on = !!active
    if (on) {
      const resolvedUnitId = unitId ?? this.getBreakdownTargets()[0]?.id ?? null
      const target = this.getUnitBreakdownTarget(resolvedUnitId)
      if (!this._breakdownActive) {
        this._breakdownCameraState = this.controls ? {
          position: this.camera.position.clone(),
          target: this.controls.target.clone(),
        } : null
      }
      if (this.hovered) { this.applyTint(this.hovered, 0); this.hovered = null; this._hoverKey = null }
      if (this.selEquip) this.applyTint({ equip: this.selEquip }, 0)
      if (this.exploded) this.setExplode(null, true)
      this._breakdownActive = true
      this._breakdownUnitId = resolvedUnitId
      this._breakdownTargetObject = target?.object || null
      this.clearBreakdownFade()
      this.applyBreakdownFade(this._breakdownTargetObject)
      if (this.labels) this.labels.visible = false
    } else {
      if (!this._breakdownActive && this._breakdownUnitId == null) return
      this.clearBreakdownFade()
      this._breakdownActive = false
      this._breakdownUnitId = null
      this._breakdownTargetObject = null
      if (this.labels) this.labels.visible = this.labelsOn
      const saved = this._breakdownCameraState
      this._breakdownCameraState = null
      if (saved && !this.disposed) this.flyTo(saved.position, saved.target, 1.15)
    }
    this.syncCut()
    if (this.renderer?.shadowMap) this.renderer.shadowMap.needsUpdate = true
    this.markActive()
  }
  clearBreakdownFade() {
    for (const entry of this._breakdownFade) {
      entry.object.material = entry.original
      for (const material of entry.clones) material.dispose()
    }
    this._breakdownFade = []
  }
  applyBreakdownFade(targetObject) {
    if (!targetObject) return
    const roots = new Set(this.items.map(item => item.obj).filter(object => object && object !== targetObject))
    for (const root of roots) root.traverse(object => {
      if (!object.isMesh || !object.material || object.userData?.noExplode) return
      const original = object.material
      const sources = Array.isArray(original) ? original : [original]
      const clones = sources.map(material => {
        const clone = material.clone()
        clone.transparent = true
        clone.opacity = Math.min(Number.isFinite(material.opacity) ? material.opacity : 1, 0.18)
        clone.depthWrite = false
        clone.needsUpdate = true
        return clone
      })
      object.material = Array.isArray(original) ? clones : clones[0]
      this._breakdownFade.push({ object, original, clones })
    })
  }
  flyToBreakdownBounds(bounds) {
    if (!bounds?.isBox3 || bounds.isEmpty()) return false
    const { pos, target } = this.camFor(bounds, { k: 0.95, dir: [0.42, 0.72, 1], minDist: 24 })
    const direction = pos.clone().sub(target).normalize()
    const right = new THREE.Vector3().crossVectors(new THREE.Vector3(0, 1, 0), direction).normalize()
    const distance = pos.distanceTo(target)
    const aspect = this.size ? this.size.w / this.size.h : 1.6
    const viewWidth = 2 * distance * Math.tan(THREE.MathUtils.degToRad(this.camera.fov) / 2) * aspect
    const inset = Math.min(320, (this.size?.w || 1280) * 0.25)
    const pan = inset / 2 / (this.size?.w || 1280) * viewWidth
    target.addScaledVector(right, -pan)
    pos.addScaledVector(right, -pan)
    this.flyTo(pos, target, 1.4)
    return true
  }
  // T23：多层建筑分层展开（模型 userData.floors 为各楼层组）：去顶 + 楼层按层号上抬，主循环里插值动画
  setExplode(it, instant = false) {
    const prev = this.exploded || null; it = it || null
    if (prev === it) return
    if (prev) {
      prev.explodeTo = 0; this.floorTags(prev, false)
      if (instant) {
        prev.explodeK = 0
        for (const fl of prev.obj.userData.floors || []) fl.position.y = 0
        for (const e of prev.equip || []) e._box = null
      }
      // 单元建筑仍处于选中时保持去顶
      for (const o of [...(prev.roofs || []), ...(prev.enclosures || [])]) o.visible = prev.unitId != null && prev.unitId === this.selected ? false : true
    }
    this.exploded = null; this._hoverKey = null
    if (it) {
      // 非单元建筑（综合楼）展开时取消单元选中；单元建筑（如污泥脱水机房）展开时保持/切换到该单元选中
      if (it.unitId == null) { if (this.selected != null) this.selectUnit(null) }
      else if (this.selected !== it.unitId) this.selectUnit(it.unitId, { fly: false })
      this.exploded = it
      it.explodeTo = 1; for (const o of [...(it.roofs || []), ...(it.enclosures || [])]) o.visible = false; this.floorTags(it, true)
      this.cutAll = true; this.emit('cut', true)
      const fl = it.obj.userData.floors, gap = it.obj.userData.floorGap || 3
      const b = it.box.clone(); b.max.y += fl.length * gap
      const { pos, target } = this.camFor(b, { k: 1.15, dir: [0.55, 0.5, 1], minDist: 46, inset: this.selected != null ? this.panelInset.unit : 0 })
      const dy = b.max.y * 0.45 - target.y; target.y += dy; pos.y += dy
      this.flyTo(pos, target, 1.4)
    }
    this.syncCut()
    this.renderer.shadowMap.needsUpdate = true; this.markActive()
    this.emit('explode', it ? { name: it.name || TYPE_NAME[it.type], floors: it.obj.userData.floors.length } : null)
  }
  floorTags(it, on) { for (const fl of it.obj.userData.floors || []) if (fl.userData.tag) fl.userData.tag.visible = on }
  selectEquip(e, { fly = true } = {}) {
    if (this.selEquip) this.applyTint({ equip: this.selEquip }, 0)
    this.selEquip = e
    if (e) { this.applyTint({ equip: e }, 1); if (fly) this.flyToEquip(e) }
    this.equipLabels.forEach(lb => this.labels.setClass(lb, 'is-sel', lb.equip === e))
    this._blk = null
    this.markActive()
    this.emit('equip', e ? this.equipInfo(e) : null)
  }
  focusEquipByDevice(devId) {
    const list = this.byUnit.get(this.selected) || []
    for (const it of list) for (const e of it.equip) if (e.device?.id === devId) { this.selectEquip(e); return true }
    return false
  }
  equipInfo(e) { return { key: e.key, category: e.category, item: e.item.name, unitId: e.item.unitId, device: e.device || null } }
  // 设备台账绑定：同类别按实例编号（n#）优先匹配，其余依次分配
  bindDevices(unitId, devices = []) {
    const list = this.byUnit.get(unitId) || []
    const used = new Set()
    const alias = { 刮泥机: ['刮泥机', '吸泥机'], 吸泥机: ['吸泥机', '刮泥机'], 脱水机: ['脱水机', '离心机'], 离心机: ['离心机', '脱水机'], 风机: ['风机', '鼓风机'], 加药装置: ['加药装置', '加药泵'] }
    for (const it of list) for (const e of it.equip) {
      const cats = alias[e.category] || [e.category]
      const cand = devices.filter(d => cats.includes(d.category))
      const num = `${it.idx + 1}#`
      e.device = cand.find(d => !used.has(d.id) && it.count > 1 && d.name.includes(num)) || cand.find(d => !used.has(d.id)) || cand[e.i % Math.max(1, cand.length)] || null
      if (e.device) used.add(e.device.id)
    }
    this.refreshEquipLabels(); this.refreshFaultMarks(unitId); this.markActive()
  }
  buildEquipLabels(unitId) {
    for (const it of this.byUnit.get(unitId) || []) for (const e of it.equip.slice(0, 16)) {
      const anchor = () => { const b = e._box || (e._box = new THREE.Box3().setFromObject(e.object)); return new THREE.Vector3((b.min.x + b.max.x) / 2, b.max.y + 0.25, (b.min.z + b.max.z) / 2) }
      const lb = this.labels.add({
        id: 'e' + it.key + e.i, anchor, priority: 5, keepClose: true, maxStem: 48, cls: 't3-lb-eq',
        onClick: () => this.selectEquip(e),
        onHover: active => this.setHover(active ? { item: it, unitId: it.unitId, equip: e } : null),
      })
      lb.equip = e; this.equipLabels.push(lb)
    }
    this.refreshEquipLabels()
  }
  refreshEquipLabels() {
    for (const lb of this.equipLabels) {
      const e = lb.equip, d = e.device, st = d ? DEV_ST[d.status] || 'idle' : 'none'
      this.labels.setHtml(lb, `<i class="dot st-${st}"></i>${d ? d.name.replace(/^.*?(?=\d+#)/, '') : e.category}`)
    }
  }
  clearEquipLabels() { this.equipLabels.forEach(lb => this.labels.remove(lb)); this.equipLabels = []; this.faultMarks.forEach(m => { m.parent?.remove(m); m.material.dispose() }); this.faultMarks = [] }
  refreshFaultMarks(unitId) {
    this.faultMarks.forEach(m => { m.parent?.remove(m); m.material.dispose() }); this.faultMarks = []
    if (!this.faultTex) this.faultTex = faultTexture()
    for (const it of this.byUnit.get(unitId) || []) for (const e of it.equip) {
      if (e.device?.status !== 'fault') continue
      const b = new THREE.Box3().setFromObject(e.object); if (b.isEmpty()) continue
      const sp = new THREE.Sprite(new THREE.SpriteMaterial({ map: this.faultTex, depthTest: false, transparent: true }))
      sp.position.set((b.min.x + b.max.x) / 2, b.max.y + 1.1, (b.min.z + b.max.z) / 2); sp.scale.set(2.2, 2.2, 1); sp.renderOrder = 20
      this.scene.add(sp); this.faultMarks.push(sp)
    }
    this.markActive()
  }

  // ---------- 自动巡检 ----------
  startPatrol(route = 'all') {
    this.stopPatrol()
    const ids = [...this.byUnit.keys()].filter(id => this.byUnit.get(id).some(it => !it.aux))
    ids.sort((a, b) => this.byUnit.get(a)[0].order - this.byUnit.get(b)[0].order)
    if (!ids.length) return
    if (this.selected != null) this.selectUnit(null)
    const water = ids.filter(id => !/污泥|除臭|脱水/.test(this.byUnit.get(id)[0].unit?.name))
    const path = route === 'water' && water.length ? water : route === 'reverse' ? ids.reverse() : ids
    this.patrol = { ids: path, route, i: -1, paused: false, left: 0 }
    this.nextPatrol()
  }
  patrolStatus() {
    const p = this.patrol, id = this.patrolUnit
    this.emit('patrol', { unitId: id, i: p.i, n: p.ids.length, route: p.route, paused: p.paused, name: this.byUnit.get(id)[0].unit?.name })
  }
  pausePatrol() {
    if (!this.patrol) return
    this.patrol.paused = !this.patrol.paused
    this.patrolStatus()
  }
  nextPatrol(step = 1) {
    const p = this.patrol; if (!p) return
    p.i = (p.i + step + p.ids.length) % p.ids.length
    const id = p.ids[p.i], prev = this.patrolUnit; this.patrolUnit = id
    if (prev != null) this.refreshLabel(prev)
    this.refreshLabel(id)
    this.flyToUnit(id, p.paused ? 0 : 2.4)
    p.left = p.paused ? 5.5 : 7.9
    this.patrolStatus()
  }
  stopPatrol() { if (!this.patrol) return; this.tween = null; this.patrol = null; const u = this.patrolUnit; this.patrolUnit = null; if (u != null) this.refreshLabel(u) }

  // ---------- 主循环 ----------
  // 帧调度：标签页隐藏时停帧（visibilitychange 恢复）；镜头静止 1.5s 后：有常驻动画降到约 10fps，无常驻动画则完全停绘（markActive 唤醒），
  // 交互、飞行、巡检时恢复 rAF 满帧；软件渲染固定 220ms
  // T23 性能：按实际帧间隔自动调画质（不猜显卡型号）。只统计交互态（rAF 满帧）的帧，每 45 帧取中位数：
  // 连续 3 窗 >30ms（低于约 33fps）降一档；连续 8 窗 <18ms 升一档（最多回升 2 次，防止来回跳）。
  // 档位（T24）：0 默认（抗锯齿 + 4×MSAA 泛光 + 像素比≤1.5 + 阴影 2048）→ 1 MSAA 降到 2× → 2 关泛光改直出 renderer.render（保留 antialias）、阴影 1024 → 3 像素比×0.75。交互、标签、摄像头、分层展开等功能各档都保留
  sampleFrame(gap) {
    const a = this._fs || (this._fs = [])
    a.push(gap); if (a.length < 45) return
    const m = a.sort((x, y) => x - y)[22]; a.length = 0
    if (m > 30) { this._fsGood = 0; this._fsBad = (this._fsBad || 0) + 1; if (this._fsBad >= 3) this.setQualityTier((this.qTier || 0) + 1) }
    else if (m < 18) {
      this._fsBad = 0; this._fsGood = (this._fsGood || 0) + 1
      if (this._fsGood >= 8 && (this.qTier || 0) > 0 && (this._fsUps || 0) < 2) { this._fsUps = (this._fsUps || 0) + 1; this.setQualityTier(this.qTier - 1) }
    } else { this._fsBad = 0; this._fsGood = 0 }
  }
  // T24：离屏缓冲 MSAA 采样数随档位变化（0 档 4 → 1 档 2 → 2 档起不走 composer，释放为 0）。
  // samples 改动后必须 dispose，three 在下一次渲染时按新采样数重建帧缓冲 / 渲染缓冲（同时释放旧显存）
  applyMsaa(n) {
    if (!this.composer || !this._msaa) return
    const s = n >= 2 ? 0 : n === 1 ? 2 : 4
    for (const rt of [this.composer.renderTarget1, this.composer.renderTarget2]) {
      if (rt && rt.samples !== s) { rt.samples = s; rt.dispose() }
    }
  }
  setQuality(mode) {
    if (!['ultra', 'balanced', 'smooth'].includes(mode)) return
    this.qMode = mode; this.qTier = 0
    if (this.bloom) this.bloom.enabled = true
    this.applyMsaa(0)
    if (this.sun?.shadow?.mapSize.x !== 2048) { this.sun.shadow.mapSize.set(2048, 2048); this.sun.shadow.map?.dispose(); this.sun.shadow.map = null; this.renderer.shadowMap.needsUpdate = true }
    this.resize(); this.markActive()
  }
  _qualityInteractive(on) {
    if (this.qMode !== 'balanced' || this.lowGpu) return
    clearTimeout(this._qualityTimer)
    if (on) { this._qualityDragging = true; this.resize() }
    else this._qualityTimer = setTimeout(() => { this._qualityDragging = false; this.resize() }, 180)
  }
  setQualityTier(n) {
    n = Math.max(0, Math.min(3, n | 0)); if (n === (this.qTier || 0)) return
    this.qTier = n; this._fs = []; this._fsBad = 0; this._fsGood = 0
    if (this.bloom) this.bloom.enabled = n < 2
    this.applyMsaa(n)
    const ms = n >= 2 ? 1024 : 2048, sh = this.sun && this.sun.shadow
    if (sh && sh.mapSize.x !== ms) { sh.mapSize.set(ms, ms); if (sh.map) { sh.map.dispose(); sh.map = null } this.renderer.shadowMap.needsUpdate = true }
    this.resize(); this.markActive()
  }
  // 场景是否有常驻动画（水流、故障闪烁、设备动画、选中呼吸、摄像头、监控画面）
  hasAnim() {
    if (this.flowOn || this.stormIntensity > 0 || this._camView || this.patrol || this.selected != null || this.faultMarks.length) return true
    if (this.camGroup && this.camGroup.visible && this.cams.length) return true
    for (const it of this.items) if (it.obj.userData.animate || (it.ringMat && it.status === 'fault')) return true
    return false
  }
  // T24：停绘后的唤醒（重新排一帧 rAF；loop 渲染完该帧后若仍静止会再次入睡）
  _wake() {
    if (!this._sleeping || !this.running || this.disposed) return
    this._sleeping = false; this.clock?.getDelta(); this._raf = requestAnimationFrame(this.loop)
  }
  markActive() { this._lastActive = performance.now(); this._lbDirty = true; this._wake() }
  schedule() {
    if (!this.running) return
    if (typeof document !== 'undefined' && document.hidden) { this._paused = true; return }
    const idle = !this.tween && !this.patrol && performance.now() - (this._lastActive || 0) > 1500
    // T23 性能：静止时有常驻动画约 10fps；连常驻动画都没有时停绘（T24）
    this.idle = idle
    // T24：镜头静止且无常驻动画时停止重绘（不再 250ms 空转）；markActive()/_wake() 在所有会改变画面的入口唤醒。lowGpu 路径保持 220ms 原样
    if (!this.lowGpu && idle && !this.hasAnim()) { this._sleeping = true; return }
    const iv = this.lowGpu ? 220 : idle ? 100 : 0
    if (iv) this._timer = setTimeout(() => { this._raf = requestAnimationFrame(this.loop) }, iv)
    else this._raf = requestAnimationFrame(this.loop)
  }
  loop() {
    if (!this.running) return
    // T23 性能：交互态封顶约 60fps（120Hz 屏不再翻倍渲染）
    const fn = performance.now()
    if (!this.lowGpu && this._lastFrame && fn - this._lastFrame < 10) { this._raf = requestAnimationFrame(this.loop); return }
    const gap = this._lastFrame ? fn - this._lastFrame : 0, wasIdle = this.idle
    this._lastFrame = fn
    this.schedule()
    if (!this.lowGpu && this.qMode === 'balanced' && !wasIdle && gap > 0 && gap < 500) this.sampleFrame(gap)
    const dt = Math.min(this.clock.getDelta(), 0.12); this.t += dt; const t = this.t
    this.weather?.update(t, dt, this.stormIntensity)
    if (this.tween && !this.patrol?.paused) {
      const tw = this.tween; tw.t += dt; const k = ease(Math.min(1, tw.t / tw.dur))
      this.camera.position.lerpVectors(tw.p0, tw.p1, k); this.controls.target.lerpVectors(tw.t0, tw.t1, k)
      if (k >= 1) this.tween = null
    }
    if (this.patrol && !this.patrol.paused) {
      const p = this.patrol; p.left -= dt
      if (!this.tween) { const c = this.controls; const off = this.camera.position.clone().sub(c.target); off.applyAxisAngle(new THREE.Vector3(0, 1, 0), dt * 0.07); this.camera.position.copy(c.target).add(off) }
      if (p.left <= 0) this.nextPatrol()
    }
    // 目标点限位在厂区内
    const B = this.L.bounds, tg = this.controls.target
    tg.x = THREE.MathUtils.clamp(tg.x, B.x0 - 20, B.x1 + 20); tg.z = THREE.MathUtils.clamp(tg.z, B.z0 - 20, B.z1 + 20); tg.y = THREE.MathUtils.clamp(tg.y, 0, 25)
    this.controls.update()
    for (const it of this.items) {
      if (this._breakdownActive && (this._breakdownUnitId == null || it.unitId === this._breakdownUnitId)) continue
      const f = it.obj.userData.animate
      if (f) try { f(t, dt, it.modelStatus || 'run', this.stormIntensity) } catch (e) { it.obj.userData.animate = null; console.warn('[twin3d] 动画异常已停用', it.type, e) }
    }
    // T23：分层展开插值（仅变化期间刷新阴影、保持满帧）
    for (const it of this.items) {
      const fl = it.obj.userData.floors; if (!fl || it.explodeTo == null) continue
      const k0 = it.explodeK || 0, to = it.explodeTo; if (k0 === to) continue
      let k = k0 + (to - k0) * Math.min(1, dt * 5); if (Math.abs(to - k) < 0.003) k = to
      it.explodeK = k; if (k === 0 && k0 !== 0) queueMicrotask(() => this.syncCut()); const gap = it.obj.userData.floorGap || 3
      fl.forEach((g, i) => { g.position.y = i * gap * k })
      for (const e of it.equip) e._box = null   // 设备标签锚点随楼层重算
      if (k === to && it.unitId != null && it.unitId === this.selected) this.refreshFaultMarks(it.unitId)
      this.renderer.shadowMap.needsUpdate = true; this.markActive()
    }
    const flowRate = 1 + this.stormIntensity * 1.8
    this.flow.update(this.flowOn ? dt * flowRate : 0)
    if (this.flow.mats.water) this.flow.mats.water.emissiveIntensity = 0.45 + (this.stormIntensity > 0.7 ? 0.42 * (0.5 + 0.5 * Math.sin(t * 8)) : this.stormIntensity * 0.18)
    // 光环：故障闪烁、选中呼吸
    const blink = 0.5 + 0.5 * Math.sin(t * 6)
    for (const it of this.items) {
      if (!it.ringMat) continue
      if (this.selected != null && it.unitId === this.selected) { it.ringMat.opacity = 0.68 + 0.3 * blink; const s = 1 + 0.015 * blink; it.ring.scale.set(s, s, 1) }
      else if (it.status === 'fault') it.ringMat.opacity = 0.28 + 0.48 * blink
    }
    for (const m of this.faultMarks) { const s = 2.2 + 0.6 * blink; m.scale.set(s, s, 1) }
    if (this.camGroup?.visible) {
      // T23-T 全景下摄像头随视距放大（近景 1×，全景约 2×），只在变化时更新
      const cd = this.camera.position.distanceTo(this.controls.target), ref = this._allDist || this.radius * 1.2
      const cs = Math.round(Math.min(2, Math.max(1, cd / ref * 2)) * 20) / 20
      if (cs !== this._camS) { this._camS = cs; for (const r of this.cams) r.obj.scale.setScalar(cs); this.renderer.shadowMap.needsUpdate = true }
      for (const r of this.cams) r.obj.userData.update(t)
    }
    const r0 = performance.now()
    if (this.composer && (!this.bloom || this.bloom.enabled)) this.composer.render(dt); else this.renderer.render(this.scene, this.camera)
    this.frameMs = performance.now() - r0
    // T23：监控模拟画面在主画面渲染后同帧离屏出图（约 10fps），不再由定时器单独驱动 WebGL，避免抢帧闪烁
    const cvw = this._camView
    if (cvw && fn - (this._camViewT || 0) >= 95) {
      this._camViewT = fn
      try { this.renderCamView(cvw.id, cvw.canvas) } catch (e) { if (!this._cvWarned) { this._cvWarned = true; console.warn('[twin3d] 模拟画面渲染失败', e) } }
    }
    // T23 性能：标签 DOM 投影只在相机移动 / 有交互或场景变化（markActive）/ 每 400ms 兜底时重排，静止时不再逐帧写样式
    const me = this.camera.matrixWorld.elements, lk = this._lbKey || (this._lbKey = new Float64Array(16))
    let lbGo = this._lbDirty || !this._lbT || fn - this._lbT > 400
    if (!lbGo) for (let i = 0; i < 16; i++) if (Math.abs(me[i] - lk[i]) > 1e-6) { lbGo = true; break }
    if (lbGo) {
      lk.set(me); this._lbT = fn; this._lbDirty = false
      this.updateLabelLod()
      if (this.size) this.labels.update(this.camera, this.size.w, this.size.h, this.getBlockers())
    }
  }
  // 远景只显示单元标签；拉近才显示辅助建筑与设备标签
  updateLabelLod() {
    const d = this.camera.position.distanceTo(this.controls.target)
    const far = d > this.radius * 1.1
    for (const lb of this.auxLabels || []) lb.hidden = far
    for (const lb of this.equipLabels) {
      const focusedEq = lb.hovered || lb.equip === this.hovered?.equip || lb.equip === this.selEquip
      lb.hidden = d > 135 && !focusedEq
      lb.boost = focusedEq ? 10 : lb.equip?.device?.status === 'fault' ? 4 : 0
    }
    // 单元铭牌：全景（距离接近全景镜头）只显示“名称 + 故障数”一行；拉近、悬停、选中、巡检时展开参数行
    const compact = d > (this._allDist || this.radius * 1.2) * 0.62
    const hov = this.hovered?.unitId
    for (const [uid, lb] of this.unitLabels) {
      const st = this.byUnit.get(uid)?.[0]?.status
      const focus = lb.hovered || uid === hov || uid === this.selected || uid === this.patrolUnit
      lb.priority = this.selected == null ? 5 : (uid === this.selected ? 9 : 2)
      this.labels.setClass(lb, 'is-compact', compact && !focus)
      lb.boost = focus ? 8 : st === 'fault' ? 2 : 0
    }
  }
  getBlockers() {
    const now = performance.now(); if (this._blk && now - this._blkT < 300) return this._blk
    const out = [], sel = this.host.dataset.blockers
    // 与 twin.css 的标签裁剪区一致，避免候选位置落到不可见的 HUD 区域。
    if (this.host.closest('.tw-bg') && this.size) {
      out.push({ x: 0, y: 0, w: this.size.w, h: 176 }, { x: 0, y: this.size.h - 140, w: this.size.w, h: 140 })
      if (!this.host.closest('.tw-bg.full')) {
        out.push({ x: 0, y: 0, w: 376, h: this.size.h }, { x: this.size.w - 376, y: 0, w: 376, h: this.size.h })
      }
    }
    if (sel) {
      const r0 = this.host.getBoundingClientRect(), sc = r0.width / (this.host.clientWidth || 1)
      const root = this.host.parentElement || this.host
      root.querySelectorAll(sel).forEach(e => { if (!e.offsetParent) return; const r = e.getBoundingClientRect(); out.push({ x: (r.left - r0.left) / sc, y: (r.top - r0.top) / sc, w: r.width / sc, h: r.height / sc }) })
    }
    this._blk = out; this._blkT = now; return out
  }

  // ---------- 清理 ----------
  dispose() {
    this.disposed = true; this.running = false; this._camView = null; window.removeEventListener('resize', this._onWin); document.documentElement.classList.remove('tw-noblur')
    window.removeEventListener('sw:twin3d-theme', this._onTheme); window.removeEventListener('sw:twin3d-tour', this._onTour)
    if (window.__tw3dActiveTourHost === this._tourHost) delete window.__tw3dActiveTourHost
    cancelAnimationFrame(this._raf); clearTimeout(this._timer)
    if (this._onVis) document.removeEventListener('visibilitychange', this._onVis)
    this.ro?.disconnect(); this.controls?.dispose()
    const dom = this.renderer.domElement
    if (this._h) { dom.removeEventListener('pointermove', this._h.move); dom.removeEventListener('pointerdown', this._h.down); dom.removeEventListener('pointerup', this._h.up); dom.removeEventListener('pointerleave', this._h.leave) }
    for (const it of this.items) try { it.obj.userData.dispose?.() } catch (e) { /* ignore */ }
    // 摄像头：私有材质先释放，组留在场景里让下面的遍历一并回收共享几何体 / 材质；再释放模拟画面离屏目标
    for (const r of this.cams) try { r.obj.userData.dispose?.() } catch (e) { /* ignore */ }
    this.disposeCamView()
    this.clearBreakdownFade()
    const mats = new Set(), geos = new Set(), texs = new Set()
    this.scene.traverse(o => {
      if (o.geometry) geos.add(o.geometry)
      const ms = Array.isArray(o.material) ? o.material : o.material ? [o.material] : []
      ms.forEach(m => { mats.add(m); for (const k of ['map', 'emissiveMap', 'alphaMap', 'normalMap', 'roughnessMap', 'aoMap']) if (m[k]) texs.add(m[k]) })
      if (o.userData?.__tint) mats.add(o.userData.__tint.m0)
    })
    this.tintCache.forEach(m => mats.add(m))
    geos.forEach(g => g.dispose()); mats.forEach(m => m.dispose()); texs.forEach(t => t.dispose())
    this.weather?.dispose?.(); this.weather = null
    this.flow?.dispose(); this.faultTex?.dispose(); this.bloom?.dispose(); this.outPass?.dispose?.(); this.composer?.dispose?.(); this.skyTex?.dispose(); this.envTex?.dispose()
    this.labels.clear(); this.labels.el.remove()
    this.renderer.dispose(); this.renderer.forceContextLoss(); dom.remove()
    this._breakdownCameraState = null
    this.scene.clear(); this.worldRoot = null; this._breakdownActive = false; this._breakdownUnitId = null; this._breakdownTargetObject = null; this.items = []; this.byUnit.clear(); this.tintCache.clear(); this.cams = []; this.camById.clear(); this.camHits = []
  }
}

function rr(hw, hd, r) {
  const s = new THREE.Shape()
  s.moveTo(-hw + r, -hd); s.lineTo(hw - r, -hd); s.quadraticCurveTo(hw, -hd, hw, -hd + r); s.lineTo(hw, hd - r); s.quadraticCurveTo(hw, hd, hw - r, hd)
  s.lineTo(-hw + r, hd); s.quadraticCurveTo(-hw, hd, -hw, hd - r); s.lineTo(-hw, -hd + r); s.quadraticCurveTo(-hw, -hd, -hw + r, -hd); return s
}
function faultTexture() {
  const c = document.createElement('canvas'); c.width = c.height = 128; const g = c.getContext('2d')
  g.fillStyle = rgba(P.fault, 0.25); g.beginPath(); g.arc(64, 64, 62, 0, Math.PI * 2); g.fill()
  g.fillStyle = C.fault; g.beginPath(); g.arc(64, 64, 40, 0, Math.PI * 2); g.fill()
  g.fillStyle = C.labelText; g.font = 'bold 64px sans-serif'; g.textAlign = 'center'; g.textBaseline = 'middle'; g.fillText('!', 64, 68)
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; return t
}
