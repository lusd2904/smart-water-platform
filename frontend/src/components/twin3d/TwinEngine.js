import * as THREE from 'three'
import { OrbitControls } from 'three/examples/jsm/controls/OrbitControls.js'
import { RoomEnvironment } from 'three/examples/jsm/environments/RoomEnvironment.js'
import { P, LOOK } from '../../pages/wwtp/twin3d/core/palette.js'
import { LabelLayer } from '../../pages/wwtp/twin3d/labelLayer.js'
import { createProgressiveLoader } from './asyncLoader.js'

const ease = t => t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2
const isMesh = o => o?.isMesh || o?.isInstancedMesh
const PREPARE_SLICE_MS = 150
const LOW_GPU_FALLBACK_SCAN_INTERVAL_MS = 500
const LOW_GPU_MATERIAL_CHURN_THRESHOLD = 3

export class TwinEngine {
  constructor(hostEl, options = {}) {
    if (!hostEl) throw new Error('TwinEngine requires a host element')
    this.host = hostEl; this.options = { fov: 40, near: 0.5, far: 4000, background: null, clipping: true, shadowRadius: 120, ...options }
    this._initDebugTimings()
    this._recordTiming('fix13h-engine-create-start')
    this.disposed = false; this.t = 0; this.tick = null; this.activeUntil = 0; this.animations = []; this.views = {}; this.roofCut = false; this.shellAlpha = 1; this.labelsOn = true; this._clipValues = { x: null, y: null }; this.qualityMode = 'balanced'; this._progressiveLoaders = new Set(); this._pauseReasons = new Set(); this._paused = false; this._frame = null
    const renderer = this.renderer = new THREE.WebGLRenderer({ antialias: true, alpha: this.options.background == null, powerPreference: 'high-performance' })
    try { const gl = renderer.getContext(), ext = gl.getExtension('WEBGL_debug_renderer_info'); const name = ext ? gl.getParameter(ext.UNMASKED_RENDERER_WEBGL) : ''; this.lowGpu = /swiftshader|llvmpipe|software/i.test(name) } catch { this.lowGpu = false }
    if (this._debugTimings) this._debugTimings.lowGpu = this.lowGpu
    if (this.lowGpu) {
      // SwiftShader stalls on synchronous shader diagnostics after a busy frame.
      // Keep program setup enabled while skipping Three's debug-only status/log queries.
      if (renderer.debug) renderer.debug.checkShaderErrors = false
      // Query the optional compile extension before page code builds a scene.
      try { renderer.extensions?.get?.('KHR_parallel_shader_compile') } catch {}
    }
    this._devicePixelRatio = window.devicePixelRatio || 1; renderer.outputColorSpace = THREE.SRGBColorSpace; renderer.toneMapping = THREE.ACESFilmicToneMapping; renderer.toneMappingExposure = LOOK.exposure
    renderer.shadowMap.enabled = !this.lowGpu; renderer.shadowMap.type = this.lowGpu ? THREE.PCFShadowMap : THREE.PCFSoftShadowMap; renderer.shadowMap.autoUpdate = false; renderer.localClippingEnabled = !!this.options.clipping
    if (this.options.background != null) renderer.setClearColor(this.options.background, 1)
    else renderer.setClearColor(0x0b1f38, 0)
    renderer.domElement.className = 'tw3-canvas'; this.scene = new THREE.Scene(); this.scene.background = this.options.background == null ? null : new THREE.Color(this.options.background)
    this.camera = new THREE.PerspectiveCamera(this.options.fov, 1, this.options.near, this.options.far); this.root = new THREE.Group(); this.root.name = 'TwinEngineRoot'; this.scene.add(this.root); this.scene.userData.lowGpu = this.lowGpu
    this.clipPlaneY = new THREE.Plane(new THREE.Vector3(0, -1, 0), 9999); this.clipPlaneX = new THREE.Plane(new THREE.Vector3(-1, 0, 0), 9999)
    this.hemi = new THREE.HemisphereLight(P.hemiSky, P.hemiGround, LOOK.hemi); this.scene.add(this.hemi)
    this.sun = new THREE.DirectionalLight(P.sun, LOOK.sun); this.sun.position.set(this.options.shadowRadius * 0.8, this.options.shadowRadius * 1.3, this.options.shadowRadius * 0.9); this.sun.castShadow = !this.lowGpu; this.sun.shadow.mapSize.set(1024, 1024); this.sun.shadow.camera.left = this.sun.shadow.camera.bottom = -this.options.shadowRadius; this.sun.shadow.camera.right = this.sun.shadow.camera.top = this.options.shadowRadius; this.sun.shadow.camera.updateProjectionMatrix(); this.scene.add(this.sun, this.sun.target)
    const fill = this.fill = new THREE.DirectionalLight(P.fill, LOOK.fill); fill.position.set(-80, 90, -65); this.scene.add(fill)
    this._originalLighting = { hemi: this.hemi.intensity, sun: this.sun.intensity, fill: this.fill.intensity }
    this._themeMode = this._readThemeMode(); this._applyThemeMode(this._themeMode)
    this._onThemeEvent = event => { if (event.detail?.mode === 'day' || event.detail?.mode === 'night') this._applyThemeMode(event.detail.mode) }
    window.addEventListener('sw:twin3d-theme', this._onThemeEvent)
    this._onTourEvent = event => { const detail = event.detail || {}; if (detail.action === 'stop' || detail.type === 'stop') this.clearTourHighlight(); else if (detail.action === 'step' || detail.type === 'step') this.runTourStep(detail.step || detail) }
    window.addEventListener('sw:twin3d-tour', this._onTourEvent)
    this._tourHost = { runTourStep: step => this.runTourStep(step), clearTourHighlight: () => this.clearTourHighlight() }
    window.__tw3dActiveTourHost = this._tourHost
    // Software renderers spend most of their frame budget on PMREM. Keep their
    // environment variant stable at null; the existing lights provide fill.
    // Hardware renderers bake before page code can add or warm scene materials.
    this._pendingCompiles = new Set(); this._warmMaterials = new Set(); this._warmCopies = new Map(); this._lowGpuSharedMaterials = new Map(); this._preparedProgramKeys = new Set(); this._lowGpuCompileBusy = false; this._startupReady = false; this._startupFrameRecorded = false; this._lastLowGpuFallbackScanAt = -Infinity; this._lowGpuFallbackDowngradeCounts = new WeakMap(); this._lowGpuFallbackChurnReported = new WeakSet()
    if (!this.lowGpu) this._createEnvironment()
    this.controls = new OrbitControls(this.camera, renderer.domElement); this.controls.enableDamping = true; this.controls.maxPolarAngle = Math.PI * 0.485; this.controls.addEventListener('change', this._wake); this.controls.addEventListener('start', this._qualityBusy); this.controls.addEventListener('end', this._qualityIdle)
    this.labels = new LabelLayer(); this.labels.el.classList.add('tw3-label-layer'); this.host.append(renderer.domElement, this.labels.el)
    this.raycaster = new THREE.Raycaster(); this.pointer = new THREE.Vector2(); this._pointerDown = null; this._onMove = e => this._pointer(e, false); this._onPointerDown = e => { if (e.button === 0) this._pointerDown = { x: e.clientX, y: e.clientY } }; this._onPointerCancel = () => { this._pointerDown = null }; this._onClick = e => { const down = this._pointerDown; this._pointerDown = null; if (e.detail > 0 && down && Math.hypot(e.clientX - down.x, e.clientY - down.y) >= 5) return; this._pointer(e, true) }
    renderer.domElement.addEventListener('pointermove', this._onMove); renderer.domElement.addEventListener('pointerdown', this._onPointerDown); renderer.domElement.addEventListener('pointercancel', this._onPointerCancel); renderer.domElement.addEventListener('click', this._onClick)
    this._visibility = () => { if (document.hidden) this.pause('document-hidden'); else this.resume('document-hidden') }; document.addEventListener('visibilitychange', this._visibility)
    if (typeof IntersectionObserver === 'function') { this.pause('offscreen'); this.intersectionObserver = new IntersectionObserver(entries => { const entry = entries[entries.length - 1]; if (entry?.isIntersecting && entry.intersectionRect.width > 0 && entry.intersectionRect.height > 0) this.resume('offscreen'); else this.pause('offscreen') }); this.intersectionObserver.observe(hostEl) }
    if (document.hidden) this.pause('document-hidden')
    this.resizeObserver = new ResizeObserver(() => { this.resize(); this.markActive() }); this.resizeObserver.observe(hostEl); this.resize()
    this.setQuality(this.options.quality || 'balanced'); this.markActive(1200); this._recordTiming('fix13h-engine-create-end', { lowGpu: this.lowGpu }); this.options.onReady?.(this)
  }
  _wake = () => this.markActive(1200)
  _readThemeMode() { try { return window.sessionStorage?.getItem('sw-platform:twin3d-theme:v1') === 'night' ? 'night' : 'day' } catch { return 'day' } }
  _applyThemeMode(mode) {
    this._themeMode = mode === 'night' ? 'night' : 'day'
    try { window.sessionStorage?.setItem('sw-platform:twin3d-theme:v1', this._themeMode) } catch {}
    const root = this.host?.closest?.('.tw3-root') || this.host?.parentElement
    if (root?.dataset) root.dataset.theme = this._themeMode
    const day = this._themeMode === 'day'
    if (this.options.background == null) {
      this.scene.background = null
    }
    this.hemi.intensity = this._originalLighting.hemi * (day ? 1.22 : 0.72)
    this.sun.intensity = this._originalLighting.sun * (day ? 1.3 : 0.78)
    this.fill.intensity = this._originalLighting.fill * (day ? 1.08 : 0.72)
    this.hemi.color.set(day ? P.hemiSky : 0x507397)
    this.hemi.groundColor.set(day ? P.hemiGround : 0x080e19)
    this.sun.color.set(day ? P.sun : 0x91baff)
    this.fill.color.set(day ? P.fill : 0x507bb2)
    this.refreshShadow?.(); this.markActive?.()
  }
  setThemeMode(mode) {
    if (mode !== 'day' && mode !== 'night') return this.getThemeMode()
    this._applyThemeMode(mode)
    window.dispatchEvent(new CustomEvent('sw:twin3d-theme', { detail: { mode } }))
    return this._themeMode
  }
  getThemeMode() { return this._themeMode || 'day' }
  _qualityBusy = () => { this._controlsMoving = true; if (this.qualityMode === 'balanced') this._setRenderDpr(Math.min(this._devicePixelRatio, 1.15)); this.markActive(1200) }
  _qualityIdle = () => { this._controlsMoving = false; this._scheduleQualityRestore() }
  _setRenderDpr(value) {
    const before = this.renderer.getPixelRatio?.() || 1, ratio = this.lowGpu ? 1 : value ?? this._qualityDpr()
    if (Math.abs(before - ratio) < 0.001) { this._recordTiming('fix13i-engine-dpr-unchanged', { pixelRatio: before, requestedPixelRatio: ratio }); return }
    const started = performance.now()
    this._recordTiming('fix13i-engine-dpr-change-start', { pixelRatio: before, requestedPixelRatio: ratio })
    try { this.renderer.setPixelRatio(ratio); this.resize(); this.markActive(100) }
    finally { this._recordTiming('fix13i-engine-dpr-change-end', { duration: Math.round(performance.now() - started), pixelRatio: this.renderer.getPixelRatio?.() || 1, requestedPixelRatio: ratio }) }
  }
  _qualityDpr() { if (this.qualityMode === 'smooth') return 1; if (this.qualityMode === 'ultra') return Math.min(this._devicePixelRatio, 1.75); return Math.min(this._devicePixelRatio, 1.25) }
  _scheduleQualityRestore() { clearTimeout(this._qualityTimer); if (this.qualityMode !== 'balanced' || this.lowGpu) return; this._qualityTimer = setTimeout(() => { this._qualityTimer = null; if (!this.disposed && !this._controlsMoving && !this.animations.length) { this._setRenderDpr(this._qualityDpr()); this.markActive(50) } }, 180) }
  setQuality(mode = 'balanced') {
    const started = performance.now()
    this._recordTiming('fix13i-engine-quality-start', { requestedMode: mode, pixelRatio: this.renderer.getPixelRatio?.() || 1 })
    try {
      this.qualityMode = ['ultra', 'balanced', 'smooth'].includes(mode) ? mode : 'balanced'
      this.renderer.shadowMap.enabled = !this.lowGpu && this.qualityMode !== 'smooth'
      this.sun.castShadow = this.renderer.shadowMap.enabled
      this._setRenderDpr(this.qualityMode === 'balanced' && this._controlsMoving ? Math.min(this._devicePixelRatio, 1.15) : this._qualityDpr())
      this.refreshShadow()
      return this.qualityMode
    } finally { this._recordTiming('fix13i-engine-quality-end', { mode: this.qualityMode, duration: Math.round(performance.now() - started), pixelRatio: this.renderer.getPixelRatio?.() || 1, shadows: this.renderer.shadowMap.enabled }) }
  }
  _initDebugTimings() {
    if (new URLSearchParams(window.location.search).get('debug3d') !== '1') return
    window.__tw3dTimings ||= { engines: [] }
    const startedAt = performance.now()
    const pendingStartupEvents = window.__tw3dPendingStartupEvents?.splice(0) || []
    this._debugTimings = { startedAt, lowGpu: this.lowGpu, events: pendingStartupEvents.map(({ type, time, ...details }) => ({ type, at: Math.round(time - startedAt), ...details })), firstFramePrograms: [], postFirstFramePrograms: [] }
    window.__tw3dTimings.engines.push(this._debugTimings)
  }
  _recordTiming(type, details = {}) {
    if (!this._debugTimings) return
    this._debugTimings.events.push({ type, at: Math.round(performance.now() - this._debugTimings.startedAt), ...details })
  }
  _programInfo(program) { return { cacheKey: String(program?.cacheKey || '').slice(0, 120), name: String(program?.name || '') } }
  _objectPath(object) {
    const path = []
    for (let node = object; node; node = node.parent) path.push((node.name || node.type || 'Object3D') + '#' + String(node.id ?? ''))
    return path.reverse().join('/').slice(0, 320)
  }
  _visibleProgramCandidates() {
    const candidates = []
    this.scene.traverse(object => {
      if (!object.geometry || !object.material) return
      for (let node = object; node; node = node.parent) if (!node.visible) return
      for (const material of Array.isArray(object.material) ? object.material : [object.material]) if (material) candidates.push({ object: object.name || object.type, objectPath: this._objectPath(object), material: material.name || material.type, materialType: material.type, programKey: this._programVariantKey(object, material).slice(0, 120) })
    })
    return candidates.slice(0, 512)
  }
  mountProgressive(tasks, opts = {}) {
    this._startupReady = false; this._startupFrameRecorded = false
    const root = opts.root || this.root, onDone = opts.onDone
    let cancelled = false, loader
    const staged = tasks.map(task => {
      const item = typeof task === 'function' ? { build: task } : task
      return { ...item, build: async () => {
        if (cancelled || this.disposed) return null
        const previous = new Set(root.children)
        const buildStarted = performance.now()
        const object = await item.build()
        this._recordTiming('task-build', { task: item.name || 'unnamed', duration: Math.round(performance.now() - buildStarted) })
        if (cancelled || this.disposed) return null
        if (object?.isObject3D && !object.parent && object !== root) root.add(object)
        const additions = root.children.filter(child => !previous.has(child))
        if (object?.isObject3D && object !== root && !additions.some(child => child === object || child.getObjectById(object.id))) additions.push(object)
        this._applyMountedState(additions)
        opts.beforePrepare?.(object, additions, item)
        for (const child of additions) { if (cancelled || this.disposed) break; await this.prepareMaterials(child, item.name) }
        if (cancelled || this.disposed) return null
        this.markActive(500)
        return object
      } }
    })
    loader = createProgressiveLoader(root, staged, { ...opts, deferFirst: true, onePerFrame: true, onDone: () => {
      this._progressiveLoaders.delete(loader)
      requestAnimationFrame(() => {
        if (cancelled || this.disposed) return
        this._startupReady = true
        onDone?.(); this.markActive()
        if (this.renderer.shadowMap.enabled) requestAnimationFrame(() => { if (!this.disposed) this.refreshShadow() })
      })
    } })
    const cancel = loader.cancel
    loader.cancel = () => { cancelled = true; cancel(); this._progressiveLoaders.delete(loader) }
    this._progressiveLoaders.add(loader); loader.start(); return loader
  }
  _applyMountedState(roots) {
    const activePlanes = []
    if (this.options.clipping && this._clipValues.x != null) activePlanes.push(this.clipPlaneX)
    if (this.options.clipping && this._clipValues.y != null) activePlanes.push(this.clipPlaneY)
    const seen = new Set()
    for (const root of roots) root.traverse(object => {
      if (seen.has(object)) return
      seen.add(object)
      const materials = Array.isArray(object.material) ? object.material : [object.material]
      if (object.userData?.roof || object.userData?.enclosure || materials.some(material => material?.userData?.roof || material?.userData?.enclosure)) object.visible = !this.roofCut
      if (isMesh(object) && object.userData?.shell) for (const material of materials) {
        if (!material) continue
        material.userData._tw3ShellOriginal ||= { opacity: material.opacity, transparent: material.transparent, depthWrite: material.depthWrite }
        const original = material.userData._tw3ShellOriginal
        const wasTransparent = material.transparent, wasDepthWrite = material.depthWrite
        if (this.shellAlpha < 0.99) { material.transparent = true; material.depthWrite = false; material.opacity = this.shellAlpha }
        else { material.opacity = original.opacity; material.transparent = original.transparent; material.depthWrite = original.depthWrite }
        if (wasTransparent !== material.transparent || wasDepthWrite !== material.depthWrite) material.needsUpdate = true
      }
      if (!isMesh(object) || object.userData?.noClip) return
      for (const material of materials) {
        if (!material) continue
        const changed = (material.clippingPlanes?.length || 0) !== activePlanes.length
        material.clippingPlanes = activePlanes.length ? activePlanes.slice() : null
        material.clipShadows = activePlanes.length > 0
        if (changed) material.needsUpdate = true
      }
    })
  }
  _simplifyLowGpuMaterials(root, reason = 'prepare', pbrOnly = false) {
    if (!this.lowGpu) return 0
    let downgraded = 0
    root.traverse(object => {
      if (!isMesh(object)) return
      const wasArray = Array.isArray(object.material), materials = wasArray ? object.material : [object.material]
      let changed = false, objectDowngraded = false
      const priorFallbackDowngrades = this._lowGpuFallbackDowngradeCounts.get(object) || 0
      const logFallbackDowngrade = reason !== 'pre-render-fallback' || priorFallbackDowngrades < LOW_GPU_MATERIAL_CHURN_THRESHOLD
      const simplified = materials.map(source => {
        if (!source) return source
        const mustRemovePbr = source.isMeshStandardMaterial || source.isMeshPhysicalMaterial
        if (pbrOnly && !mustRemovePbr) return source
        const supported = source.isMeshLambertMaterial || source.isMeshBasicMaterial || source.isMeshStandardMaterial || source.isMeshPhysicalMaterial || source.isMeshPhongMaterial
        if (!supported) return source
        const canSimplify = this._canSimplifyLowGpuMaterial(object, source)
        if (!canSimplify && !mustRemovePbr) return source
        const dropCustomShader = !canSimplify && mustRemovePbr
        if (source.isMeshBasicMaterial) {
          const material = source.clone()
          material.userData = { ...(source.userData || {}) }
          material.forceSinglePass = !!(material.transparent && material.side === THREE.DoubleSide)
          material.needsUpdate = true
          const shared = this._shareLowGpuMaterial(object, material)
          if (shared !== material) material.dispose()
          return shared
        }
        const material = new THREE.MeshLambertMaterial({
          color: source.color?.clone?.() || source.color,
          emissive: source.emissive?.clone?.() || 0,
          emissiveIntensity: source.emissiveIntensity ?? 1,
          map: source.map || null, alphaMap: source.alphaMap || null, emissiveMap: source.emissiveMap || null,
          opacity: source.opacity, transparent: source.transparent, side: source.side,
          vertexColors: source.vertexColors, flatShading: source.flatShading, wireframe: source.wireframe,
          clippingPlanes: source.clippingPlanes ? source.clippingPlanes.slice() : null,
          clipIntersection: source.clipIntersection, clipShadows: source.clipShadows,
          fog: source.fog, toneMapped: source.toneMapped, dithering: source.dithering,
          depthWrite: source.depthWrite, depthTest: source.depthTest,
          alphaTest: source.alphaTest, blending: source.blending,
          premultipliedAlpha: source.premultipliedAlpha,
          alphaHash: source.alphaHash, alphaToCoverage: source.alphaToCoverage,
          polygonOffset: source.polygonOffset, polygonOffsetFactor: source.polygonOffsetFactor, polygonOffsetUnits: source.polygonOffsetUnits,
        })
        material.userData = { ...(source.userData || {}) }
        if (!dropCustomShader && source.onBeforeCompile !== THREE.Material.prototype.onBeforeCompile) material.onBeforeCompile = source.onBeforeCompile
        if (!dropCustomShader && source.customProgramCacheKey !== THREE.Material.prototype.customProgramCacheKey) material.customProgramCacheKey = source.customProgramCacheKey.bind(source)
        material.forceSinglePass = !!(material.transparent && material.side === THREE.DoubleSide)
        material.needsUpdate = true
        const shared = this._shareLowGpuMaterial(object, material)
        if (shared !== material) material.dispose()
        if (mustRemovePbr) {
          downgraded += 1
          objectDowngraded = true
          if (logFallbackDowngrade) this._recordTiming('low-gpu-material-downgrade', { objectPath: this._objectPath(object), materialType: source.type, reason, droppedCustomShader: dropCustomShader })
        }
        return shared
      })
      changed = simplified.some((material, index) => material !== materials[index])
      if (changed) object.material = wasArray ? simplified : simplified[0]
      if (reason === 'pre-render-fallback' && objectDowngraded) {
        const count = (this._lowGpuFallbackDowngradeCounts.get(object) || 0) + 1
        this._lowGpuFallbackDowngradeCounts.set(object, count)
        if (count > LOW_GPU_MATERIAL_CHURN_THRESHOLD && !this._lowGpuFallbackChurnReported.has(object)) {
          this._lowGpuFallbackChurnReported.add(object)
          this._recordTiming('low-gpu-material-churn', { objectPath: this._objectPath(object), count })
        }
      }
    })
    return downgraded
  }
  _canSimplifyLowGpuMaterial(object, material) {
    if (!material) return false
    if (!(material.isMeshLambertMaterial || material.isMeshBasicMaterial || material.isMeshStandardMaterial || material.isMeshPhysicalMaterial || material.isMeshPhongMaterial)) return false
    if (material.onBeforeCompile !== THREE.Material.prototype.onBeforeCompile && material.customProgramCacheKey === THREE.Material.prototype.customProgramCacheKey) return false
    return true
  }
  _isMutableLowGpuMaterial(object, material) {
    if (Object.keys(material?.userData || {}).length) return true
    for (let node = object; node; node = node.parent) {
      const data = node.userData || {}
      if (data.shell || data.waterSurface || data.__pickMeta || data.deviceId || data.materialMutable || typeof data.animate === 'function' || typeof data.updateState === 'function' || typeof data.setState === 'function' || typeof data.setShellAlpha === 'function' || typeof data.setShellOpacity === 'function') return true
      if (node === this.root) break
    }
    return false
  }
  _shareLowGpuMaterial(object, material) {
    if (this._isMutableLowGpuMaterial(object, material)) return material
    const color = material.color?.getHex?.() ?? ''
    const emissive = material.emissive?.getHex?.() ?? ''
    const maps = ['map', 'alphaMap', 'emissiveMap', 'normalMap'].map(key => { const map = material[key]; return map ? [map.uuid, map.channel || 0, map.mapping || 0, map.colorSpace || ''].join('/') : '' }).join(',')
    const defines = Object.keys(material.defines || {}).sort().map(name => name + '=' + material.defines[name]).join(',')
    const key = [material.type, color, emissive, material.emissiveIntensity, material.opacity, material.transparent, material.visible, material.side,
      material.vertexColors, material.flatShading, material.wireframe, material.alphaTest, material.blending,
      material.depthWrite, material.depthTest, material.colorWrite, material.premultipliedAlpha, material.alphaHash,
      material.alphaToCoverage, material.polygonOffset, material.polygonOffsetFactor, material.polygonOffsetUnits,
      material.toneMapped, material.fog, material.dithering, material.customProgramCacheKey?.(), defines, maps].join(':')
    let shared = this._lowGpuSharedMaterials.get(key)
    if (!shared) { shared = material; this._lowGpuSharedMaterials.set(key, shared) }
    return shared
  }
  _programVariantKey(object, material, lightKey = '') {
    const geometry = object.geometry || {}
    const attrs = Object.keys(geometry.attributes || {}).sort().join(',')
    const morph = Object.keys(geometry.morphAttributes || {}).sort().join(',')
    const mapFlags = ['map', 'alphaMap', 'emissiveMap', 'normalMap', 'roughnessMap', 'metalnessMap'].map(key => {
      const map = material[key]
      return map ? key + ':' + (map.channel || 0) + ':' + (map.mapping || 0) + ':' + (map.colorSpace || '') : key + ':0'
    }).join('|')
    let customKey = ''
    try { customKey = material.customProgramCacheKey?.() || '' } catch {}
    const defines = Object.keys(material.defines || {}).sort().map(key => key + '=' + material.defines[key]).join(',')
    const clipping = this.options.clipping ? (material.clippingPlanes?.length || 0) : 0
    return [object.isPoints ? 'points' : object.isLine ? 'line' : 'mesh', material.type, attrs, morph,
      !!object.isInstancedMesh, !!object.instanceColor, !!object.isSkinnedMesh, !!object.morphTargetInfluences,
      material.side, material.vertexColors, material.flatShading, material.wireframe, material.alphaTest > 0,
      material.transparent, material.blending, material.premultipliedAlpha, material.alphaHash, material.alphaToCoverage,
      material.toneMapped, material.dithering, material.depthPacking,
      mapFlags, defines, customKey, clipping, !!material.clipShadows, !!material.forceSinglePass, material.fog, this.scene.fog?.constructor?.name || '',
      !!this.renderer.shadowMap.enabled, this.renderer.localClippingEnabled, this.renderer.shadowMap.enabled && !!object.castShadow,
      this.renderer.shadowMap.enabled && !!object.receiveShadow, !!object.customDepthMaterial, !!object.customDistanceMaterial,
      lightKey, this.scene.environment?.mapping || 0].join(':')
  }
  _createWarmScene(sample, includeLights = true) {
    const scene = new THREE.Scene()
    scene.name = 'TwinEngineWarmScene'
    scene.background = this.scene.background
    scene.environment = this.scene.environment
    scene.environmentIntensity = this.scene.environmentIntensity
    scene.fog = this.scene.fog?.clone?.() || null
    if (includeLights) for (const light of this.scene.children.filter(child => child.isLight)) {
      const copy = light.clone()
      scene.add(copy)
      if (copy.target && !copy.target.parent) scene.add(copy.target)
    }
    scene.add(sample)
    return scene
  }
  _getWarmCopy(material, key) {
    let copy = this._warmCopies.get(key)
    if (!copy) { copy = material.clone(); this._warmCopies.set(key, copy); this._warmMaterials.add(copy) }
    return copy
  }
  async _waitForLowGpuCompileSlot() {
    while (this._lowGpuCompileBusy && !this.disposed) await new Promise(resolve => setTimeout(resolve, 0))
    if (this.disposed) return false
    this._lowGpuCompileBusy = true
    return true
  }
  _forceWarmProgram(object, material) {
    if (!this.lowGpu) return { programs: [], linkMs: 0, cacheKeys: [] }
    // WebGLRenderer.compile() traverses the whole scene without honoring visible
    // and does not initialize clipping state. Use the normal render path so the
    // program key matches the first visible frame.
    if (this.renderer.getRenderTarget() !== null) return { programs: [], linkMs: 0, cacheKeys: [], skipped: 'non-default-render-target' }
    const before = new Set(this.renderer.info?.programs || []), started = performance.now()
    const visiblePath = new Set(), lightPath = new Set()
    for (let node = object; node; node = node.parent) { visiblePath.add(node); if (node === this.scene) break }
    this.scene.traverse(node => {
      if (!node.isLight) return
      for (let ancestor = node; ancestor; ancestor = ancestor.parent) { lightPath.add(ancestor); if (ancestor === this.scene) break }
    })
    const previousMaterial = object.material
    const previousFrustumCulled = object.frustumCulled
    const previousScissorTest = this.renderer.getScissorTest()
    const previousScissor = this.renderer.getScissor(new THREE.Vector4())
    const previousViewport = this.renderer.getViewport(new THREE.Vector4())
    const visibility = []
    try {
      this.scene.traverse(node => {
        if (node.isLight || node.visible === (visiblePath.has(node) || lightPath.has(node))) return
        visibility.push([node, node.visible]); node.visible = visiblePath.has(node) || lightPath.has(node)
      })
      object.material = material
      object.frustumCulled = false
      this.renderer.setScissorTest(true)
      this.renderer.setScissor(0, 0, 1, 1)
      this.renderer.setViewport(0, 0, 1, 1)
      this.renderer.render(this.scene, this.camera)
    }
    finally {
      object.material = previousMaterial
      object.frustumCulled = previousFrustumCulled
      for (let index = visibility.length - 1; index >= 0; index -= 1) visibility[index][0].visible = visibility[index][1]
      try { this.renderer.setScissor(previousScissor.x, previousScissor.y, previousScissor.z, previousScissor.w) }
      finally {
        try { this.renderer.setViewport(previousViewport.x, previousViewport.y, previousViewport.z, previousViewport.w) }
        finally { this.renderer.setScissorTest(previousScissorTest) }
      }
    }
    const programs = (this.renderer.info?.programs || []).filter(program => !before.has(program))
    const cacheKeys = []
    for (const program of programs) {
      program.getUniforms?.()
      cacheKeys.push(String(program.cacheKey || program.name || '').slice(0, 120))
    }
    return { programs, linkMs: Math.round(performance.now() - started), cacheKeys }
  }
  async prepareMaterials(root = this.root, taskName = 'manual', { skipMaterialSimplify = false } = {}) {
    if (this.disposed || (!this.renderer.compileAsync && !this.renderer.compile)) return
    const started = performance.now(), programsBefore = this.renderer.info?.programs?.length ?? 0
    const pauseReason = 'low-gpu-program-prepare'
    if (this.lowGpu) this.pause(pauseReason)
    try {
    if (!skipMaterialSimplify) this._simplifyLowGpuMaterials(root)
    this._preparedMaterials ||= new WeakMap()
    const lightCounts = new Map(), shadowTypes = []
    this.scene.traverse(object => { if (object.isLight) { lightCounts.set(object.type, (lightCounts.get(object.type) || 0) + 1); if (object.castShadow && this.renderer.shadowMap.enabled) shadowTypes.push(object.type) } })
    const lightKey = [...lightCounts].sort(([a], [b]) => a.localeCompare(b)).map(([type, count]) => type + '=' + count).join(',') + '/shadow:' + shadowTypes.sort().join(',')
    const samples = [], programKeys = new Set()
    const makeSample = (object, copy) => {
      let sample
      if (object.isInstancedMesh) {
        sample = new THREE.InstancedMesh(object.geometry, copy, 1)
        if (object.instanceColor) sample.instanceColor = new THREE.InstancedBufferAttribute(object.instanceColor.array.slice(0, 3), 3)
      } else if (object.isSkinnedMesh) {
        sample = new THREE.SkinnedMesh(object.geometry, copy); sample.skeleton = object.skeleton
        sample.bindMatrix.copy(object.bindMatrix); sample.bindMatrixInverse.copy(object.bindMatrixInverse)
      } else sample = object.isPoints ? new THREE.Points(object.geometry, copy) : object.isLine ? new THREE.Line(object.geometry, copy) : new THREE.Mesh(object.geometry, copy)
      sample.castShadow = object.castShadow; sample.receiveShadow = object.receiveShadow
      sample.morphTargetInfluences = object.morphTargetInfluences
      sample.customDepthMaterial = object.customDepthMaterial; sample.customDistanceMaterial = object.customDistanceMaterial
      sample.frustumCulled = false; sample.visible = true
      return sample
    }
    root.traverse(object => {
      if (!object.material || !object.geometry) return
      const materials = Array.isArray(object.material) ? object.material : [object.material]
      for (const material of materials) {
        if (!material) continue
        const key = this._programVariantKey(object, material, lightKey)
        let known = this._preparedMaterials.get(material)
        if (!known) this._preparedMaterials.set(material, known = new Set())
        const wasKnown = known.has(key)
        if (!wasKnown && !programKeys.has(key) && !this._preparedProgramKeys.has(key)) {
          programKeys.add(key)
          if (this.lowGpu) samples.push({ object, material, key })
          else { const copy = this._getWarmCopy(material, key); samples.push({ sample: makeSample(object, copy), copy, key }) }
        }
      }
    })
    if (!samples.length) return
    let sliceStarted = started
    try {
      for (let offset = 0; offset < samples.length; offset += 1) {
        if (this.disposed) return
        if (this.lowGpu && !await this._waitForLowGpuCompileSlot()) return
        const { sample, object, material, copy, key } = samples[offset]
        const warmScene = this.lowGpu ? null : this._createWarmScene(sample, true)
        const before = this.renderer.info?.programs?.length ?? 0, compileStarted = performance.now()
        const compilation = Promise.resolve().then(() => this.lowGpu ? this._forceWarmProgram(object, material) : (this.renderer.compileAsync ? this.renderer.compileAsync(warmScene, this.camera) : this.renderer.compile(warmScene, this.camera, this.scene)))
        this._pendingCompiles.add(compilation)
        let warmInfo = { programs: [], linkMs: 0, cacheKeys: [] }
        try {
          warmInfo = await compilation
          if (warmInfo?.skipped) this._recordTiming('warmup-error', { task: taskName, programKey: key.slice(0, 96), error: warmInfo.skipped })
          else {
            this._preparedProgramKeys.add(key)
            this._preparedMaterials.get(material)?.add(key)
          }
        }
        catch (error) {
          this._recordTiming('warmup-error', { task: taskName, programKey: key.slice(0, 96), error: String(error?.message || error).slice(0, 240) })
        }
        finally { this._pendingCompiles.delete(compilation); this._lowGpuCompileBusy = false; warmScene?.clear() }
        this._recordTiming('prepare-program', { task: taskName, duration: Math.round(performance.now() - compileStarted), programsBefore: before, programsAfter: this.renderer.info?.programs?.length ?? before, programKey: key.slice(0, 96), threeCacheKey: warmInfo?.cacheKeys?.[0] || '', threeCacheKeys: warmInfo?.cacheKeys || [], linkMs: warmInfo?.linkMs || 0 })
        if (this.lowGpu && (warmInfo?.linkMs || 0) > PREPARE_SLICE_MS) this._recordTiming('warmup-error', { task: taskName, programKey: key.slice(0, 96), error: 'single-program-link-budget-exceeded', linkMs: warmInfo.linkMs, budgetMs: PREPARE_SLICE_MS })
        if (offset + 1 < samples.length && (this.lowGpu || performance.now() - sliceStarted >= PREPARE_SLICE_MS)) {
          await new Promise(resolve => this.lowGpu ? setTimeout(resolve, 0) : requestAnimationFrame(resolve))
          sliceStarted = performance.now()
        }
      }
    } finally { this._lowGpuCompileBusy = false }
    } catch (error) {
      this._recordTiming('warmup-error', { task: taskName, error: String(error?.message || error).slice(0, 240) })
    } finally {
      this._lowGpuCompileBusy = false
      this._recordTiming('task-prepare', { task: taskName, programs: this.renderer.info?.programs?.length - programsBefore || 0, duration: Math.round(performance.now() - started), programsBefore, programsAfter: this.renderer.info?.programs?.length ?? programsBefore, programDelta: (this.renderer.info?.programs?.length ?? programsBefore) - programsBefore })
      if (this.lowGpu) this.resume(pauseReason)
      if (!this.disposed) this.markActive(500)
    }
  }
  _createEnvironment() {
    if (this.disposed || this.lowGpu || this.scene.environment) return
    const started = performance.now()
    const room = new RoomEnvironment(), cube = new THREE.WebGLCubeRenderTarget(128, { type: THREE.HalfFloatType })
    this.pmrem = new THREE.PMREMGenerator(this.renderer)
    try {
      new THREE.CubeCamera(0.1, 100, cube).update(this.renderer, room)
      this.environmentTarget = this.pmrem.fromCubemap(cube.texture)
      this.environment = this.environmentTarget.texture; this.scene.environment = this.environment; this.scene.environmentIntensity = LOOK.envIntensity
    } finally { room.dispose(); cube.dispose() }
    this._recordTiming('environment-bake', { duration: Math.round(performance.now() - started), programs: this.renderer.info?.programs?.length ?? 0 })
  }
  resize() { if (this.host.clientWidth && this.host.clientHeight) this.resume('zero-size'); else this.pause('zero-size'); const w = Math.max(1, this.host.clientWidth), h = Math.max(1, this.host.clientHeight); this.camera.aspect = w / h; this.camera.updateProjectionMatrix(); this.renderer.setSize(w, h, false); this.labels.el.style.width = `${this.renderer.domElement.clientWidth}px`; this.labels.el.style.height = `${this.renderer.domElement.clientHeight}px` }
  pause(reason = 'manual') { if (this.disposed) return; const added = !this._pauseReasons.has(reason); if (!this._pauseReasons.size) this._pausedAt = performance.now(); this._pauseReasons.add(reason); this._paused = true; this._cancelFrame(); if (added) this._recordTiming('fix13i-engine-pause', { reason, pauseReasons: [...this._pauseReasons] }) }
  resume(reason = 'manual') { if (this.disposed) return; const removed = this._pauseReasons.delete(reason); if (removed) this._recordTiming('fix13i-engine-resume', { reason, pauseReasons: [...this._pauseReasons] }); if (this._pauseReasons.size || !this._paused) return; const gap = performance.now() - this._pausedAt; this.animations.forEach(a => { a.start += gap }); this._paused = false; this.lastFrame = 0; this.markActive() }
  markActive(ms = 1000) { if (this.disposed) return; const duration = Number.isFinite(Number(ms)) ? Math.max(0, Number(ms)) : 1000; this.activeUntil = Math.max(this.activeUntil, performance.now() + duration); if (this._frame == null && !document.hidden && !this._paused) this._frame = requestAnimationFrame(this._animate) }
  _cancelFrame() { if (this._frame != null) cancelAnimationFrame(this._frame); this._frame = null }
  _animate = now => {
    this._frame = null; if (this.disposed || document.hidden || this._paused) return
    if (this.lowGpu && now - (this.lastRenderAt || 0) < 1000 / 30) { this._frame = requestAnimationFrame(this._animate); return }
    const firstFrameStarted = !this._fix13iFirstFrameRecorded ? performance.now() : 0
    if (firstFrameStarted) this._recordTiming('fix13i-engine-first-frame-start')
    this.lastRenderAt = now
    const dt = Math.min(0.05, Math.max(0, (now - (this.lastFrame || now)) / 1000)); this.lastFrame = now; this.t += dt
    let animating = false
    this.animations = this.animations.filter(a => { const p = Math.min(1, (now - a.start) / a.duration), k = ease(p); this.camera.position.lerpVectors(a.fromPos, a.toPos, k); this.controls.target.lerpVectors(a.fromTarget, a.toTarget, k); if (p >= 1) return false; animating = true; return true })
    if (this._tourHighlight?.length) {
      const pulse = 0.45 + (Math.sin(now / 170) + 1) * 0.275
      for (const item of this._tourHighlight) {
        const tint = item.emissive ? item.originalEmissive.clone().lerp(item.highlightColor, pulse) : item.originalColor.clone().lerp(item.highlightColor, pulse * 0.45)
        if (item.emissive) item.material.emissive.copy(tint); else item.material.color.copy(tint)
        if (item.emissive) item.material.emissiveIntensity = item.originalIntensity + pulse * 0.8
      }
      animating = true
    }
    if (this._wasAnimating && !animating && !this._controlsMoving) this._scheduleQualityRestore()
    this._wasAnimating = animating
    this.controls.update(); const tickActive = this.tick?.(this.t, dt)
    if (firstFrameStarted) this._recordTiming('fix13i-engine-first-frame-tick-end', { duration: Math.round(performance.now() - firstFrameStarted) })
    const rect = this.renderer.domElement.getBoundingClientRect(), scaleX = rect.width / Math.max(1, this.renderer.domElement.clientWidth), scaleY = rect.height / Math.max(1, this.renderer.domElement.clientHeight)
    const blockerRoot = this.host.closest?.('.tw3-root') || this.host.parentElement || this.host
    const blockers = [...blockerRoot.querySelectorAll('[data-blockers]')].map(el => { const r = el.getBoundingClientRect(); return { x: (r.left - rect.left) / (scaleX || 1), y: (r.top - rect.top) / (scaleY || 1), w: r.width / (scaleX || 1), h: r.height / (scaleY || 1) } }).filter(b => b.w > 0 && b.h > 0)
    this.labels.update(this.camera, this.renderer.domElement.clientWidth, this.renderer.domElement.clientHeight, blockers)
    if (firstFrameStarted) this._recordTiming('fix13i-engine-first-frame-labels-end', { duration: Math.round(performance.now() - firstFrameStarted) })
    // Keep a full-scene safety scan while limiting its traversal to twice per second.
    // New dynamic PBR materials are downgraded within 500 ms plus at most one 30 Hz frame.
    const fallbackScanDue = this.lowGpu && now - this._lastLowGpuFallbackScanAt >= LOW_GPU_FALLBACK_SCAN_INTERVAL_MS
    if (fallbackScanDue) {
      this._lastLowGpuFallbackScanAt = now
    }
    if (fallbackScanDue && this._simplifyLowGpuMaterials(this.scene, 'pre-render-fallback', true)) {
      const pauseReason = 'low-gpu-late-material-prepare'
      this.pause(pauseReason)
      requestAnimationFrame(() => {
        if (this.disposed) return
        void this.prepareMaterials(this.scene, 'late-low-gpu-materials', { skipMaterialSimplify: true }).finally(() => this.resume(pauseReason))
      })
      return
    }
    const programsBefore = this.renderer.info?.programs?.length ?? 0, isStartupFrame = this._startupReady && !this._startupFrameRecorded, renderStarted = performance.now()
    if (isStartupFrame) this._recordTiming('fix13h-first-frame-render-start', { programsBefore })
    if (firstFrameStarted) this._recordTiming('fix13i-engine-first-render-start', { programsBefore, preRenderMs: Math.round(renderStarted - firstFrameStarted) })
    let renderDuration, programsAfter
    try { this.renderer.render(this.scene, this.camera) }
    finally {
      renderDuration = performance.now() - renderStarted; programsAfter = this.renderer.info?.programs?.length ?? 0
      if (isStartupFrame) this._recordTiming('fix13h-first-frame-render-end', { duration: Math.round(renderDuration), programsAfter })
      if (firstFrameStarted) this._recordTiming('fix13i-engine-first-render-end', { duration: Math.round(renderDuration), programsAfter })
    }
    if (firstFrameStarted) { this._fix13iFirstFrameRecorded = true; this._recordTiming('fix13i-engine-first-frame-end', { duration: Math.round(performance.now() - firstFrameStarted), renderDuration: Math.round(renderDuration) }) }
    if (this._startupReady && !this._startupFrameRecorded) {
      const programInfo = (this.renderer.info?.programs || []).map(program => this._programInfo(program))
      this._startupProgramSnapshot = new Set(this.renderer.info?.programs || []); this._startupFrameAt = performance.now(); this._lateProgramWindowClosed = false
      if (this._debugTimings) this._debugTimings.firstFramePrograms = programInfo
      this._recordTiming('first-frame', { duration: Math.round(renderDuration), programsBefore, programsAfter, programDelta: programsAfter - programsBefore, programCacheKeys: programInfo.map(item => item.cacheKey), programNames: programInfo.map(item => item.name) })
      this._startupFrameRecorded = true
    } else if (renderDuration > 50) this._recordTiming('slow-frame', { phase: this._startupReady ? 'steady' : 'progressive-load', duration: Math.round(renderDuration), programsBefore, programsAfter, programDelta: programsAfter - programsBefore })
    if (this._startupFrameRecorded && !this._lateProgramWindowClosed && this._startupFrameAt != null) {
      const sinceFirstFrame = performance.now() - this._startupFrameAt
      if (sinceFirstFrame <= 3000) {
        const latePrograms = (this.renderer.info?.programs || []).filter(program => !this._startupProgramSnapshot?.has(program))
        if (latePrograms.length) {
          const info = latePrograms.map(program => this._programInfo(program))
          latePrograms.forEach(program => this._startupProgramSnapshot.add(program))
          if (this._debugTimings) this._debugTimings.postFirstFramePrograms.push(...info)
          this._recordTiming('post-first-frame-programs', { sinceFirstFrameMs: Math.round(sinceFirstFrame), programCacheKeys: info.map(item => item.cacheKey), programNames: info.map(item => item.name), candidates: this._visibleProgramCandidates() })
        }
      } else this._lateProgramWindowClosed = true
    }
    if (this._startupReady && this._startupFrameRecorded) {
      this._warmMaterials?.forEach(material => material.dispose()); this._warmMaterials?.clear(); this._warmCopies?.clear()
    }
    // controls.update() and tick() may already have queued the next frame via markActive().
    // Keep that handle: overwriting it here forks an uncancellable animation loop every frame.
    if ((this.tick && (this.tickContinuous !== false || tickActive === true)) || animating || now < this.activeUntil || this.controls.enabled && this.controls.enableDamping && this._controlsMoving) {
      if (!this._paused) { if (this._frame == null && !this.disposed && !document.hidden) this._frame = requestAnimationFrame(this._animate) }
    } else this.lastFrame = 0
  }
  _findData(hit) { for (let o = hit?.object; o; o = o.parent) if (o.userData?.__equip || o.userData?.__unit || o.userData?.__pickMeta) return o.userData.__equip || o.userData.__unit || o.userData.__pickMeta; return null }
  _pointer(event, select) {
    const target = event.target; if (target?.closest?.('[data-blockers]')) return
    const rect = this.renderer.domElement.getBoundingClientRect(); if (!rect.width || !rect.height) return
    this.pointer.set(((event.clientX - rect.left) / rect.width) * 2 - 1, -((event.clientY - rect.top) / rect.height) * 2 + 1); this.raycaster.setFromCamera(this.pointer, this.camera)
    const hit = this.raycaster.intersectObjects(this.root.children, true).find(h => !h.object.userData?.noPick && this._findData(h) != null), data = this._findData(hit)
    if (select) this.options.onSelect?.(data, hit?.object || null, event); else this.options.onHover?.(data, hit?.object || null, event)
    this.markActive()
  }
  setViews(viewsMap = {}) { this.views = viewsMap || {}; this.markActive() }
  goView(key, instant = false) { const view = this.views?.[key]; if (!view) return; const position = view.pos || view.position; if (position && view.target) this.flyTo(position, view.target, instant ? 0 : 0.8); else if (view.box?.isBox3) { const box = view.box; this.fitObject({ ...view, isObject3D: false, box }, view.padFactor || 1.28) } else if (position) this.flyTo(position, view.lookAt || view.target || new THREE.Vector3(), instant ? 0 : 0.8) }
  goTo(position, target, duration = 0.9) { this.flyTo(position, target, duration) }
  runTourStep(step) {
    if (this.disposed || !step) return false
    if (step.camera?.pos && step.camera?.target) this.goTo(step.camera.pos, step.camera.target)
    this.clearTourHighlight()
    const wanted = (Array.isArray(step.highlight) ? step.highlight : [step.highlight]).filter(value => value != null).map(value => String(value).toLowerCase())
    if (!wanted.length) return true
    const matches = object => {
      const data = object.userData || {}
      return [object.name, data.name, data.introId, data.id, data.intro_id].some(value => value != null && wanted.some(key => String(value).toLowerCase().includes(key)))
    }
    const targets = []
    this.root.traverse(object => { if (matches(object)) targets.push(object) })
    const snapshots = [], seenMaterials = new Set()
    for (const target of targets) target.traverse(object => { for (const material of (Array.isArray(object.material) ? object.material : [object.material])) {
      if (!material || seenMaterials.has(material)) continue
      seenMaterials.add(material)
      if (material.emissive?.isColor) snapshots.push({ material, emissive: true, originalEmissive: material.emissive.clone(), originalIntensity: material.emissiveIntensity ?? 1, highlightColor: new THREE.Color(0x5eead4) })
      else if (material.color?.isColor) snapshots.push({ material, emissive: false, originalColor: material.color.clone(), highlightColor: new THREE.Color(0x5eead4) })
    } })
    this._tourHighlight = snapshots; this.markActive(1300)
    return targets.length > 0
  }
  clearTourHighlight() {
    for (const item of this._tourHighlight || []) {
      if (item.emissive) { item.material.emissive.copy(item.originalEmissive); item.material.emissiveIntensity = item.originalIntensity }
      else item.material.color.copy(item.originalColor)
    }
    this._tourHighlight = null
  }
  _toVector3(value) { if (value?.isVector3) return value.clone(); if (Array.isArray(value)) return new THREE.Vector3(value[0] || 0, value[1] || 0, value[2] || 0); return new THREE.Vector3(value?.x || 0, value?.y || 0, value?.z || 0) }
  flyTo(posVec, targetVec, dur = 0.7) { const pos = this._toVector3(posVec), target = this._toVector3(targetVec); if (dur <= 0) { this.camera.position.copy(pos); this.controls.target.copy(target); this.controls.update() } else { this.animations.push({ fromPos: this.camera.position.clone(), toPos: pos, fromTarget: this.controls.target.clone(), toTarget: target, start: performance.now(), duration: dur * 1000 }); if (this.qualityMode === 'balanced') this._setRenderDpr(Math.min(this._devicePixelRatio, 1.15)) }; this.markActive(Math.max(1000, dur * 1000 + 100)) }
  fitObject(obj, padFactor = 1.28) { const box = obj?.isObject3D ? new THREE.Box3().setFromObject(obj) : obj?.box?.isBox3 ? obj.box : null; if (!box || box.isEmpty()) return; const sphere = box.getBoundingSphere(new THREE.Sphere()), dir = this.camera.position.clone().sub(this.controls.target); if (dir.lengthSq() < 1e-5) dir.set(1, 0.7, 1); dir.normalize(); const dist = Math.max(sphere.radius * padFactor / Math.sin(THREE.MathUtils.degToRad(this.camera.fov / 2)), 1); this.flyTo(sphere.center.clone().addScaledVector(dir, dist), sphere.center, 0.75) }
  setRoofCut(cut, root = this.root) { this.roofCut = !!cut; let changed = false; root.traverse(o => { const mats = Array.isArray(o.material) ? o.material : [o.material]; if (o.userData?.roof || o.userData?.enclosure || mats.some(m => m?.userData?.roof || m?.userData?.enclosure)) { const visible = !this.roofCut; if (o.visible !== visible) changed = true; o.visible = visible } }); if (changed) this.refreshShadow(); this.markActive() }
  setShellOpacity(alpha, root = this.root) { this.shellAlpha = THREE.MathUtils.clamp(alpha, 0, 1); root.traverse(o => { if (!isMesh(o) || !o.userData?.shell) return; for (const m of Array.isArray(o.material) ? o.material : [o.material]) { if (!m) continue; m.userData._tw3ShellOriginal ||= { opacity: m.opacity, transparent: m.transparent, depthWrite: m.depthWrite }; const original = m.userData._tw3ShellOriginal, wasTransparent = m.transparent, wasDepthWrite = m.depthWrite; if (this.shellAlpha < 0.99) { m.transparent = true; m.depthWrite = false; m.opacity = this.shellAlpha } else { m.opacity = original.opacity; m.transparent = original.transparent; m.depthWrite = original.depthWrite } if (wasTransparent !== m.transparent || wasDepthWrite !== m.depthWrite) m.needsUpdate = true } }); this.markActive() }
  _setClip(axis, value, root = this.root) { this._clipValues[axis] = value; const plane = axis === 'y' ? this.clipPlaneY : this.clipPlaneX; plane.constant = value == null ? 9999 : value; const active = []; if (this.options.clipping && this._clipValues.x != null) active.push(this.clipPlaneX); if (this.options.clipping && this._clipValues.y != null) active.push(this.clipPlaneY); root.traverse(o => { if (!isMesh(o) || o.userData?.noClip) return; for (const m of Array.isArray(o.material) ? o.material : [o.material]) { if (!m) continue; const changed = (m.clippingPlanes?.length || 0) !== active.length; m.clippingPlanes = active.length ? active.slice() : null; m.clipShadows = active.length > 0; if (changed) m.needsUpdate = true } }); this.markActive() }
  setClipY(y) { this._setClip('y', y) }
  setClipX(x) { this._setClip('x', x) }
  startPatrol(waypoints, intervalMs = 4200) { this.stopPatrol(); if (!Array.isArray(waypoints) || !waypoints.length) return; let i = 0; this.patrolTimer = window.setInterval(() => { if (this._paused) return; const p = waypoints[i++ % waypoints.length]; if (p?.position && p?.target) this.flyTo(p.position, p.target, Math.min(1.4, intervalMs / 1000 * 0.65)); else if (p?.key) this.goView(p.key) }, intervalMs); this.markActive(intervalMs + 1000) }
  stopPatrol() { if (this.patrolTimer) window.clearInterval(this.patrolTimer); this.patrolTimer = null }
  setLabels(items = []) { this.labels.clear(); for (const item of items) this.labels.add(item); this.markActive() }
  setLabelsVisible(vis) { this.labelsOn = !!vis; this.labels.visible = this.labelsOn; this.markActive() }
  // Existing callers remain continuous. On-demand callbacks return true while animation is needed.
  setTick(fn, { continuous = true } = {}) { this.tick = typeof fn === 'function' ? fn : null; this.tickContinuous = continuous; this.markActive(this.tick && continuous ? 1e9 : 400) }
  refreshShadow() { if (this.lowGpu) return; this.renderer.shadowMap.needsUpdate = true; this.markActive() }
  dispose() {
    if (this.disposed) return; this.clearTourHighlight(); if (window.__tw3dActiveTourHost === this._tourHost) delete window.__tw3dActiveTourHost; window.removeEventListener('sw:twin3d-theme', this._onThemeEvent); window.removeEventListener('sw:twin3d-tour', this._onTourEvent); this.disposed = true; this.stopPatrol(); this._cancelFrame(); clearTimeout(this._qualityTimer); for (const loader of this._progressiveLoaders) loader.cancel(); this._progressiveLoaders.clear(); this.resizeObserver?.disconnect(); this.intersectionObserver?.disconnect(); document.removeEventListener('visibilitychange', this._visibility)
    this.controls.removeEventListener('change', this._wake); this.controls.removeEventListener('start', this._qualityBusy); this.controls.removeEventListener('end', this._qualityIdle); this.controls.dispose(); this.renderer.domElement.removeEventListener('pointermove', this._onMove); this.renderer.domElement.removeEventListener('pointerdown', this._onPointerDown); this.renderer.domElement.removeEventListener('pointercancel', this._onPointerCancel); this.renderer.domElement.removeEventListener('click', this._onClick); this._pointerDown = null; this.labels.clear(); this.labels.el.remove()
    const release = () => {
    const geometries = new Set(), materials = new Set(), textures = new Set()
    this.scene.traverse(o => { if (o.geometry) geometries.add(o.geometry); for (const m of Array.isArray(o.material) ? o.material : [o.material]) if (m) materials.add(m) })
    for (const m of materials) { for (const value of Object.values(m)) if (value?.isTexture) textures.add(value); m.dispose() }
    geometries.forEach(geometry => geometry.dispose()); textures.forEach(texture => texture.dispose())
    this._warmMaterials?.forEach(material => material.dispose()); this._warmMaterials?.clear(); this._warmCopies?.clear(); this._lowGpuSharedMaterials?.clear(); this._preparedProgramKeys?.clear(); this.scene.environment = null; this.environmentTarget?.dispose(); this.pmrem?.dispose(); this.renderer.dispose(); this.renderer.domElement.remove(); this.scene.clear()
    }
    if (this._pendingCompiles?.size) void Promise.allSettled([...this._pendingCompiles]).then(release); else release()
  }
}
