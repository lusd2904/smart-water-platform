import * as THREE from 'three'
import { TwinEngine, WaterEffects } from '../../../components/twin3d'
import { P, C, rgba } from '../../wwtp/twin3d/core/palette.js'

const modelModules = import.meta.glob('./models/*.js')
export const MODEL_TYPES = ['intake_pump', 'coag_floc', 'adv_sediment', 'v_filter', 'ozone_bac', 'clear_water_tank', 'delivery_pump']
const VIEW_LABELS = { all: '全厂全景', pre: '取水絮凝沉淀', filter: 'V滤与深度处理', clear: '清水池与加药', pump: '送水泵房' }
export const VIEWS = {
  all: { label: VIEW_LABELS.all, pos: [42, 140, 245], position: new THREE.Vector3(42, 140, 245), target: new THREE.Vector3(0, 2, -2) },
  pre: { label: VIEW_LABELS.pre, pos: [-77, 75, 72], position: new THREE.Vector3(-77, 75, 72), target: new THREE.Vector3(-72, 2, -20) },
  filter: { label: VIEW_LABELS.filter, pos: [49, 72, 78], position: new THREE.Vector3(49, 72, 78), target: new THREE.Vector3(18, 2, 18) },
  clear: { label: VIEW_LABELS.clear, pos: [97, 65, 72], position: new THREE.Vector3(97, 65, 72), target: new THREE.Vector3(74, 2, 18) },
  pump: { label: VIEW_LABELS.pump, pos: [145, 55, 64], position: new THREE.Vector3(145, 55, 64), target: new THREE.Vector3(108, 2, 18) },
}
const FACILITIES = [
  { type: 'intake_pump', name: '取水泵房', pos: [-108, 0, -20], view: 'pre', stage: 0, metric: '原水浊度', unit: 'NTU' },
  { type: 'coag_floc', name: '混凝絮凝池', pos: [-72, 0, -20], view: 'pre', stage: 0, metric: '沉淀浊度', unit: 'NTU' },
  { type: 'adv_sediment', name: '平流沉淀池', pos: [-36, 0, -20], view: 'pre', stage: 0, metric: '沉淀浊度', unit: 'NTU' },
  { type: 'v_filter', name: 'V型滤池', pos: [0, 0, 18], view: 'filter', stage: 1, metric: '滤池水损', unit: 'm' },
  { type: 'ozone_bac', name: '臭氧活性炭池', pos: [36, 0, 18], view: 'filter', stage: 2, metric: '接触时间', unit: 'min' },
  { type: 'clear_water_tank', name: '清水池', pos: [72, 0, 18], view: 'clear', stage: 3, metric: '清水池液位', unit: '%' },
  { type: 'delivery_pump', name: '送水泵房', pos: [108, 0, 18], view: 'pump', stage: 5, metric: '出厂浊度/pH', unit: 'NTU' },
]
const OVERVIEW_LABELS = new Set(FACILITIES.map(unit => unit.type))
const mat = (color, opts = {}) => new THREE.MeshStandardMaterial({ color, roughness: opts.roughness ?? .8, metalness: opts.metalness ?? 0, transparent: !!opts.transparent, opacity: opts.opacity ?? 1, depthWrite: !opts.transparent })
const num = v => v != null && v !== '' && Number.isFinite(Number(v)) ? Number(v) : null
const fmt = (v, d = 2) => num(v) == null ? '--' : num(v).toFixed(d)
const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c])
function release(group) {
  group?.traverse(o => {
    o.geometry?.dispose()
    for (const m of Array.isArray(o.material) ? o.material : [o.material]) {
      if (!m) continue
      for (const value of Object.values(m)) if (value?.isTexture) value.dispose()
      m.dispose()
    }
  })
}

// Self-contained geometric stand-in for a missing or failed W03/W04 model.
export function buildFallback(type, name) {
  const g = new THREE.Group(); g.name = type; g.userData.fallback = true
  g.userData.size = { w: 18, d: 12, h: 5 }
  const basin = new THREE.Mesh(new THREE.BoxGeometry(15, .55, 9), mat(P.concrete)); basin.position.y = .28; g.add(basin)
  const water = new THREE.Mesh(new THREE.BoxGeometry(14, .16, 8), mat(P.clarified, { transparent: true, opacity: .72, roughness: .16 })); water.position.y = 2.45; g.add(water)
  for (const z of [-4.45, 4.45]) { const w = new THREE.Mesh(new THREE.BoxGeometry(15, 3.2, .4), mat(P.concreteLight)); w.position.set(0, 1.9, z); g.add(w) }
  for (const x of [-7.3, 7.3]) { const w = new THREE.Mesh(new THREE.BoxGeometry(.4, 3.2, 9), mat(P.concreteLight)); w.position.set(x, 1.9, 0); g.add(w) }
  if (type.includes('pump')) for (const x of [-3.5, 0, 3.5]) {
    const p = new THREE.Mesh(new THREE.CylinderGeometry(1.1, 1.3, 1.4, 20), mat(P.navy, { metalness: .45, roughness: .35 })); p.rotation.z = Math.PI / 2; p.position.set(x, 2.05, 0); g.add(p)
    const m = new THREE.Mesh(new THREE.CylinderGeometry(.64, .64, 2, 16), mat(P.blue, { metalness: .55, roughness: .3 })); m.rotation.z = Math.PI / 2; m.position.set(x, 3.2, 0); g.add(m)
  } else if (type === 'v_filter') for (let i = 0; i < 5; i++) {
    const c = new THREE.Mesh(new THREE.BoxGeometry(1.7, 1.4, 7.2), mat(i % 2 ? P.media : P.sand)); c.position.set(-5.3 + i * 2.65, 1.25, 0); g.add(c)
  } else if (type === 'adv_sediment') for (let i = 0; i < 8; i++) {
    const l = new THREE.Mesh(new THREE.BoxGeometry(.14, 1.8, 7.6), mat(P.lamella)); l.position.set(-6.2 + i * 1.75, 1.3, 0); g.add(l)
  } else if (type === 'coag_floc') for (let i = 0; i < 6; i++) {
    const s = new THREE.Mesh(new THREE.CylinderGeometry(.08, .08, 3.2, 8), mat(P.stainless, { metalness: .7, roughness: .25 })); s.position.set(-5.5 + i * 2.2, 2.2, 0); g.add(s)
  } else if (type === 'ozone_bac') for (let i = 0; i < 4; i++) {
    const b = new THREE.Mesh(new THREE.BoxGeometry(.3, 3, 8.2), mat(P.concrete)); b.position.set(-5.6 + i * 3.7, 1.8, 0); g.add(b)
  } else if (type === 'clear_water_tank') {
    water.material.color.setHex(P.effluent)
    g.userData.setTankLevel = pct => { water.position.y = .65 + Math.max(0, Math.min(100, num(pct) ?? 72)) / 100 * 3.1 }
  }
  const roof = new THREE.Mesh(new THREE.BoxGeometry(16.5, .3, 10.2), mat(P.roof, { transparent: true, opacity: .88 })); roof.position.y = 4.2; roof.userData.roof = true; roof.userData.shell = true; g.add(roof)
  const lamp = new THREE.Mesh(new THREE.SphereGeometry(.26, 12, 8), new THREE.MeshStandardMaterial({ color: P.run, emissive: P.run, emissiveIntensity: 1.8 })); lamp.position.set(6.2, 4.8, 3.6); g.add(lamp)
  const halo = new THREE.Mesh(new THREE.RingGeometry(8.2, 8.5, 64), new THREE.MeshBasicMaterial({ color: P.lineWater, transparent: true, opacity: .42, side: THREE.DoubleSide })); halo.rotation.x = -Math.PI / 2; halo.position.y = .15; g.add(halo)
  g.userData.updateState = state => { const bad = state?.ok === false || state?.status === 'fault' || state?.alarm; const c = bad ? P.fault : P.run; lamp.material.color.setHex(c); lamp.material.emissive.setHex(c); halo.material.color.setHex(bad ? P.fault : P.lineWater); halo.material.opacity = bad ? .95 : .42; if (state?.tankPct != null) g.userData.setTankLevel?.(state.tankPct) }
  g.userData.labelName = name
  if (type === 'v_filter') {
    const bubbles = new THREE.Group()
    for (let i = 0; i < 45; i++) {
      const dot = new THREE.Mesh(new THREE.SphereGeometry(.08 + (i % 3) * .03, 6, 4), new THREE.MeshBasicMaterial({ color: P.bubbleGlow, transparent: true, opacity: .8 }))
      dot.position.set(-6 + (i % 9) * 1.5, 1 + (i % 5) * .4, -3 + Math.floor(i / 9) * 1.5); bubbles.add(dot)
    }
    bubbles.visible = false; g.add(bubbles)
    g.userData.animate = (t, dt, state) => {
      bubbles.visible = !!state?.backwash
      if (bubbles.visible) bubbles.children.forEach((b, i) => { b.position.y = 1 + ((t * 1.8 + i * .13) % 2.5) })
    }
  }
  if (type === 'clear_water_tank') g.children.forEach(o => { if (o.isMesh && o !== water && o !== lamp && o !== halo) o.userData.shell = true })
  return g
}
async function loadModel(type, name) {
  const path = Object.keys(modelModules).find(k => k.endsWith('/' + type + '.js'))
  if (!path) return buildFallback(type, name)
  try {
    const mod = await modelModules[path](); const build = mod.build || mod.default?.build || mod.default
    const g = typeof build === 'function' ? await build({ id: type, name, status: 'run' }) : null
    if (g?.isObject3D) { g.userData ||= {}; g.userData.fallback = false; return g }
  } catch (_) {}
  return buildFallback(type, name)
}
function textTexture(text) {
  const c = document.createElement('canvas'); c.width = 768; c.height = 160; const x = c.getContext('2d')
  x.fillStyle = rgba(P.labelBg, .96); x.fillRect(0, 0, c.width, c.height); x.strokeStyle = C.labelGlow; x.lineWidth = 6; x.strokeRect(4, 4, c.width - 8, c.height - 8)
  x.fillStyle = '#e9f7ff'; x.font = 'bold 66px "PingFang SC","Microsoft YaHei",sans-serif'; x.textAlign = 'center'; x.textBaseline = 'middle'; x.fillText(text || '自来水厂', c.width / 2, c.height / 2)
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; return t
}
function createSiteGround() {
  const group = new THREE.Group(); group.name = 'water-plant-site-ground'
  const ground = new THREE.Mesh(new THREE.PlaneGeometry(320, 120), mat(P.grass)); ground.rotation.x = -Math.PI / 2; ground.position.y = -.3; ground.receiveShadow = true; group.add(ground)
  return group
}
function createSiteRoads() {
  const group = new THREE.Group(); group.name = 'water-plant-site-roads'
  for (const [w, d, x, z] of [[292, 7, 0, -50], [292, 7, 0, 42], [7, 98, -149, -4], [7, 98, 149, -4]]) { const road = new THREE.Mesh(new THREE.PlaneGeometry(w, d), mat(P.asphalt)); road.rotation.x = -Math.PI / 2; road.position.set(x, -.15, z); group.add(road) }
  return group
}
function createSiteFence() {
  const group = new THREE.Group(); group.name = 'water-plant-site-fence'
  const postInstances = [], railInstances = []
  for (const z of [-56, 54]) for (let x = -148; x <= 148; x += 8) {
    if (z === -56 && Math.abs(x) <= 12) continue
    postInstances.push([x, 1.25, z])
    if (x < 145) railInstances.push([x + 4, 1.35, z, z === -56 && x === -20 ? 8 : 7.65])
  }
  const dummy = new THREE.Object3D(), posts = new THREE.InstancedMesh(new THREE.BoxGeometry(.35, 2.5, .35), mat(P.steelBlue), postInstances.length)
  postInstances.forEach(([x, y, z], i) => { dummy.position.set(x, y, z); dummy.updateMatrix(); posts.setMatrixAt(i, dummy.matrix) }); posts.instanceMatrix.needsUpdate = true; group.add(posts)
  const rails = new THREE.InstancedMesh(new THREE.BoxGeometry(1, .35, .35), mat(P.ivory), railInstances.length)
  railInstances.forEach(([x, y, z, length], i) => { dummy.position.set(x, y, z); dummy.scale.set(length, 1, 1); dummy.updateMatrix(); rails.setMatrixAt(i, dummy.matrix) }); rails.instanceMatrix.needsUpdate = true; group.add(rails)
  return group
}
function createSiteEntrance(plant) {
  const group = new THREE.Group(); group.name = 'water-plant-site-entrance'
  const beam = new THREE.Mesh(new THREE.BoxGeometry(22, .7, 1), mat(P.navy)); beam.position.set(0, 5.2, -56); group.add(beam)
  const tex = textTexture(plant?.name || '自来水厂'), sign = new THREE.Mesh(new THREE.PlaneGeometry(20, 4), new THREE.MeshBasicMaterial({ map: tex, transparent: true, side: THREE.DoubleSide }))
  sign.position.set(0, 5.2, -55.45); group.add(sign)
  for (const x of [-9.5, 9.5]) { const leg = new THREE.Mesh(new THREE.BoxGeometry(.65, 4.6, .8), mat(P.steelBlue)); leg.position.set(x, 2.3, -56); group.add(leg) }
  group.userData.disposeTexture = () => tex.dispose()
  return group
}
function addPipe(root, points, color, radius = .25) { try { const fx = WaterEffects.createFlowPipe(points, { radius, color, arrowColor: P.lineWaterArrow, speed: .8 }); if (fx?.mesh) root.add(fx.mesh); return fx } catch (_) { return { update() {}, dispose() {} } } }
function addRibbon(root, points, color = P.lineWater, speed = .9) { try { const fx = WaterEffects.createFlowRibbon(points, { width: .9, color, arrowColor: P.lineWaterArrow, speed }); if (fx?.mesh) root.add(fx.mesh); return fx } catch (_) { return { mesh: null, update() {}, dispose() {} } } }

export default class WaterPlantWorld {
  constructor(host, { plant, processData, onSelect, onHover, onReady, onProgress, views, activeView = 'all' } = {}) {
    this.plant = plant; this.data = processData || {}; this.onSelect = onSelect; this.onHover = onHover; this.onReady = onReady; this.units = new Map(); this.effects = []; this.disposed = false
    this.onProgress = onProgress; this.activeView = activeView
    this.ownsEngine = !host?.root
    this.engine = host?.root ? host : new TwinEngine(host, { fov: 40, near: .1, far: 900, background: P.bg, clipping: true, shadowRadius: 180, onSelect: x => this.select(x), onHover })
    this.root = new THREE.Group(); this.root.name = 'water-plant-world'; this.root.visible = false; this.engine.root.add(this.root); this.cleanSite = null
    this.views = views || { ...VIEWS }
    this.engine.setViews(this.views)
    this.engine.setLabelsVisible(true); this.build(); this.applyData(this.data)
    this.resizeObserver = new ResizeObserver(() => {
      if (this.disposed) return
      this.engine.resize()
      this.fitOverview()
    })
    this.resizeObserver.observe(this.engine.host)
  }
  build() {
    for (const d of FACILITIES) this.mountUnit(d, this.engine.lowGpu ? new THREE.Group() : buildFallback(d.type, d.name))
    this.applyData(this.data)
    this.fitOverview()
    const tasks = [
      { name: '场地地面', build: () => createSiteGround() },
      { name: '场区道路', build: () => createSiteRoads() },
      { name: '场区围栏', build: () => createSiteFence() },
      { name: '入口标牌', build: () => { const entrance = createSiteEntrance(this.plant); this.cleanSite = () => entrance.userData.disposeTexture?.(); return entrance } },
      ...FACILITIES.map(d => ({ name: d.name, build: async () => {
      const g = await loadModel(d.type, d.name)
      if (this.disposed) { release(g); return }
      const previous = this.units.get(d.type)?.group
      previous?.removeFromParent(); release(previous)
      this.mountUnit(d, g)
      this.applyData(this.data)
      return g
      } })), { name: '工艺流线', build: () => this.buildProcessPipes() }]
    this.loader = this.engine.mountProgressive(tasks, { root: this.root, onePerFrame: true,
      onProgress: progress => {
        if (this.disposed) return
        this.onProgress?.(progress.pct)
      },
      onDone: () => { if (!this.disposed) { this.root.visible = true; this.finishBuild() } },
    })
  }
  finishBuild() {
    if (this.disposed) return
    this.fitOverview()
    this.updateLabels(); this.applyData(this.data); this.engine.setRoofCut?.(this.engine.roofCut); this.engine.setShellOpacity?.(this.engine.shellAlpha); this.engine.refreshShadow?.(); this.engine.setTick?.((t, dt) => { this.effects.forEach(e => { try { e?.update?.(dt) } catch (_) {} }); this.units.forEach(u => { try { u.group.userData.animate?.(t, dt, u.state) } catch (_) {} }) }); this.onReady?.(this.engine)
  }
  buildProcessPipes() {
    const root = new THREE.Group(); root.name = 'water-plant-process-lines'
    this.effects.push(addPipe(root, [[-158, 1.2, -20], [-135, 1.2, -20], [-114, 1.2, -20]], P.lineWater, .46))
    const processRoutes = [
      [[-64, 2.4, -20], [-44, 2.4, -20]],
      [[-28, 2.4, -20], [-18, 2.4, -20], [-18, 2.4, 18], [-8, 2.4, 18]],
      [[8, 2.4, 18], [64, 2.4, 18]],
      [[80, 2.4, 18], [100, 2.4, 18]],
    ]
    processRoutes.forEach(points => this.effects.push(addRibbon(root, points)))
    this.backwashRibbon = addRibbon(root, [[5, 2.7, 18], [0, 2.7, 18], [-5, 2.7, 18]], P.airPipe, -1.25)
    if (this.backwashRibbon.mesh) this.backwashRibbon.mesh.visible = !!this.backwash
    this.effects.push(this.backwashRibbon)
    this.effects.push(addPipe(root, [[-72, 6, -28], [-72, 6, -39], [36, 6, -39], [36, 6, 9]], P.lineChem, .15))
    return root
  }
  fitOverview() {
    const { camera, host } = this.engine
    const width = host.clientWidth, height = host.clientHeight
    if (!width || !height) return
    const box = new THREE.Box3()
    for (const unit of this.units.values()) box.expandByObject(unit.group)
    if (box.isEmpty()) return
    const center = box.getCenter(new THREE.Vector3())
    const direction = VIEWS.all.position.clone().sub(VIEWS.all.target).normalize()
    const right = new THREE.Vector3().crossVectors(camera.up, direction).normalize()
    const up = new THREE.Vector3().crossVectors(direction, right).normalize()
    const tanY = Math.tan(THREE.MathUtils.degToRad(camera.fov / 2))
    // Reserve space for the toolbar, process direction and legend on both layouts.
    const usableX = Math.max(.25, 1 - 40 / width)
    const usableY = Math.max(.25, 1 - 160 / height)
    const tanX = tanY * width / height
    let distance = 1
    for (const x of [box.min.x, box.max.x]) for (const y of [box.min.y, box.max.y]) for (const z of [box.min.z, box.max.z]) {
      const corner = new THREE.Vector3(x, y, z).sub(center)
      const depth = corner.dot(direction)
      distance = Math.max(distance, depth + Math.abs(corner.dot(right)) / (tanX * usableX), depth + Math.abs(corner.dot(up)) / (tanY * usableY))
    }
    distance *= 1.06
    camera.far = Math.max(900, distance + box.getSize(new THREE.Vector3()).length() * 2)
    camera.updateProjectionMatrix()
    const position = center.clone().addScaledVector(direction, distance)
    this.views.all = { label: VIEW_LABELS.all, pos: position.toArray(), position, target: center }
    if (this.activeView === 'all' && !this.patrolling) {
      this.engine.animations.length = 0
      this.engine.goView('all', true)
    }
  }
  mountUnit(d, g) {
    g.position.set(...d.pos)
    g.userData.type = d.type; g.userData.name = d.name; g.userData.stage = d.stage
    g.userData.__unit = { type: d.type, id: d.type, name: d.name }
    const size = g.userData.size || { w: 18, d: 12 }
    const scale = Math.min(1, 32 / size.w, 26 / size.d)
    g.scale.setScalar(scale)
    const radius = Math.max(size.w, size.d) / 2 + 1
    const halo = new THREE.Mesh(new THREE.RingGeometry(radius - .24, radius, 56), new THREE.MeshBasicMaterial({ color: P.lineWater, transparent: true, opacity: .42, side: THREE.DoubleSide }))
    halo.rotation.x = -Math.PI / 2; halo.position.y = .14; g.add(halo)
    this.root.add(g); this.units.set(d.type, { ...d, group: g, halo, state: {} })
  }
  select(hit, object) {
    let type = hit?.type || hit?.userData?.type || hit?.object?.userData?.type || hit
    for (let node = object; node; node = node.parent) if (node.userData?.__unit?.type) { type = node.userData.__unit.type; break }
    const u = this.units.get(type) || [...this.units.values()].find(x => x.name === hit?.name)
    this.onSelect?.(u ? { ...u, stageData: this.data?.stages?.[u.stage] || null } : null)
  }
  applyData(data = {}) {
    this.data = data || {}; const stages = this.data.stages || []; const latest = (this.data.series || []).at(-1) || {}
    for (const u of this.units.values()) {
      const st = { ...(stages[u.stage] || {}) }; let value = st.value, metric = st.metric || u.metric, unit = st.unit || u.unit
      if (u.type === 'clear_water_tank') { value = latest.tankPct ?? value; metric = '清水池液位'; unit = '%' }
      if (u.type === 'ozone_bac') { value = this.data?.gb5749?.contactMin ?? latest.contactMin ?? value; metric = '接触时间'; unit = 'min' }
      if (u.type === 'delivery_pump') { st.factoryOk = stages[5]?.ok; st.pumpFrequency = stages[4]?.value ?? latest.freqHz; st.pumpOk = stages[4]?.ok }
      const bad = st.ok === false || (u.type === 'delivery_pump' && st.pumpOk === false)
      u.state = { ...st, value, metric, unit, ok: bad ? false : st.ok, status: bad ? 'fault' : 'run', backwash: u.type === 'v_filter' ? !!this.backwash : false, running: u.type === 'delivery_pump' ? (this.plant?.load > 0 ? 4 : 0) : undefined, cl: u.type === 'delivery_pump' ? ((this.data?.gb5749?.items || []).find(x => /余氯/.test(x.itemName || x.name || ''))?.value ?? this.plant?.cl) : undefined, tankPct: u.type === 'clear_water_tank' ? value : undefined, contactMin: u.type === 'ozone_bac' ? value : undefined }
      try { u.group.userData.updateState?.(u.state); u.group.updateState?.(u.state) } catch (_) {}
      u.halo.material.color.setHex(bad ? P.fault : P.lineWater); u.halo.material.opacity = bad ? .95 : .42
      const running = u.type === 'v_filter' && u.state.backwash ? '反冲洗中' : bad ? '指标超限' : '运行正常'
      const overview = this.activeView === 'all' && this.hoveredType !== u.type
      u.label = overview
        ? '<b>' + esc(u.name) + '</b><span>· ' + running + '</span>'
        : '<b>' + esc(u.name) + (u.state.backwash && u.type === 'v_filter' ? ' · 反冲洗中' : '') + '</b><span>' + esc(metric) + ' ' + fmt(value) + ' ' + esc(unit) + '</span>'
    }
    this.updateLabels(); this.engine.markActive?.()
  }
  updateLabels() {
    const units = [...this.units.values()].filter(u => u.state?.ok === false || (this.activeView === 'all' ? OVERVIEW_LABELS.has(u.type) : u.view === this.activeView))
    this.engine.setLabels?.(units.map(u => ({
      id: u.type, html: u.label || '<b>' + String(MODEL_TYPES.indexOf(u.type) + 1).padStart(2, '0') + ' · ' + esc(u.name) + '</b><span>' + esc(u.metric) + ' -- ' + u.unit + '</span>',
      anchor: u.group.userData.labelAnchor?.clone?.().multiply(u.group.scale).add(u.group.position) || new THREE.Vector3(u.pos[0] + (this.activeView === 'all' ? (MODEL_TYPES.indexOf(u.type) % 2 ? 2 : -2) : 0), this.activeView === 'all' ? 12 : 9, u.pos[2]),
      // Priorities below 10 let the shared label layer hide a label when no free slot exists.
      priority: u.state?.ok === false ? 9 : this.hoveredType === u.type ? 1 : this.activeView === 'all' ? 3 : 8,
      cls: (u.state?.ok === false || u.state?.pumpOk === false ? 'wp3-alarm ' : '') + (this.activeView === 'all' && this.hoveredType !== u.type ? 'wp3-overview' : ''), onClick: () => this.select(u.type),
    })))
  }
  setHover(hit) {
    let type = hit?.type || hit?.userData?.type || hit?.object?.userData?.type
    for (let node = hit?.object; node; node = node.parent) if (node.userData?.__unit?.type) { type = node.userData.__unit.type; break }
    const next = this.units.has(type) ? type : null
    if (next === this.hoveredType) return
    this.hoveredType = next
    this.units.forEach(u => {
      const metric = u.state?.metric || u.metric, value = u.state?.value, unit = u.state?.unit || u.unit
      const bad = u.state?.ok === false
      const running = u.type === 'v_filter' && u.state?.backwash ? '反冲洗中' : bad ? '指标超限' : '运行正常'
      const overview = this.activeView === 'all' && this.hoveredType !== u.type
      u.label = overview ? '<b>' + esc(u.name) + '</b><span>· ' + running + '</span>' : '<b>' + esc(u.name) + (u.state?.backwash && u.type === 'v_filter' ? ' · 反冲洗中' : '') + '</b><span>' + esc(metric) + ' ' + fmt(value) + ' ' + esc(unit) + '</span>'
    })
    this.updateLabels()
  }
  setActiveView(k) { this.activeView = k; this.updateLabels() }
  goView(k, instant = false) { this.setActiveView(k); if (k === 'all') this.fitOverview(); this.engine.goView(k, instant) }
  setRoofCut(v) { this.engine.setRoofCut(!!v) }
  setShellOpacity(v) { this.engine.setShellOpacity(v) }
  setClipY(v) { this.engine.setClipY(v) }
  setLabelsVisible(v) { this.engine.setLabelsVisible(!!v) }
  startPatrol() { this.patrolling = true; this.engine.startPatrol([{ key: 'pre', position: new THREE.Vector3(-135, 20, 28), target: new THREE.Vector3(-72, 2, -20), title: '原水取水', note: '取水泵房→絮凝沉淀' }, { key: 'filter', position: new THREE.Vector3(5, 16, 32), target: new THREE.Vector3(0, 2, -20), title: '絮凝滤池', note: 'V滤与深度处理' }, { key: 'clear', position: new THREE.Vector3(135, 15, 30), target: new THREE.Vector3(90, 2, -20), title: '清水送水', note: '清水池→送水泵房' }]) }
  stopPatrol() { this.patrolling = false; this.engine.stopPatrol() }
  setBackwash(on) { this.backwash = !!on; if (this.backwashRibbon?.mesh) this.backwashRibbon.mesh.visible = this.backwash; const u = this.units.get('v_filter'); if (!u) return; u.state = { ...u.state, backwash: this.backwash }; try { u.group.userData.updateState?.(u.state); u.group.updateState?.(u.state) } catch (_) {}; u.halo.material.color.setHex(on ? P.airPipe : (u.state.ok === false ? P.fault : P.lineWater)); this.applyData(this.data); this.engine.markActive() }
  dispose() {
    if (this.disposed) return; this.disposed = true
    this.loader?.cancel()
    this.resizeObserver?.disconnect()
    this.engine.setTick?.(null)
    for (const u of this.units.values()) { u.group?.removeFromParent(); release(u.group) }
    this.effects.forEach(e => e?.dispose?.())
    this.cleanSite?.()
    this.root?.removeFromParent()
    this.units.clear()
    if (this.ownsEngine) this.engine.dispose()
  }
}
