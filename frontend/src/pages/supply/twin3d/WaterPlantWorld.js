import * as THREE from 'three'
import { TwinEngine, WaterEffects } from '../../../components/twin3d'
import { buildBlueDosingTanks, buildIndustrialHall } from '../../../components/twin3d/realistic/siteKit.js'
import { P, C, rgba } from '../../wwtp/twin3d/core/palette.js'
import { t29supfState, t29supfValue } from '../t29supf.js'

const modelModules = import.meta.glob('./models/*.js')
export const MODEL_TYPES = ['intake_pump', 'coag_floc', 'adv_sediment', 'v_filter', 'ozone_bac', 'clear_water_tank', 'delivery_pump']
const VIEW_LABELS = { all: '全厂全景', pre: '取水絮凝沉淀', filter: 'V滤与深度处理', clear: '清水池与加药', pump: '送水泵房' }
export const VIEWS = {
  // The original overview was pos: [42, 140, 245]; this closer lens centers the plant structures.
  all: { label: VIEW_LABELS.all, pos: [24, 86, 146], position: new THREE.Vector3(24, 86, 146), target: new THREE.Vector3(0, 3, -2) },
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
function t293d06InstanceBatch(parent, name, geometry, material, transforms) {
  if (!transforms.length) { geometry.dispose(); return null }
  const mesh = new THREE.InstancedMesh(geometry, material, transforms.length), dummy = new THREE.Object3D()
  mesh.name = name; mesh.castShadow = true; mesh.receiveShadow = true
  transforms.forEach((t, i) => { dummy.position.set(t[0], t[1], t[2]); dummy.rotation.set(t[6] || 0, t[7] || 0, t[8] || 0); dummy.scale.set(t[3] ?? 1, t[4] ?? 1, t[5] ?? 1); dummy.updateMatrix(); mesh.setMatrixAt(i, dummy.matrix) })
  mesh.instanceMatrix.needsUpdate = true; parent.add(mesh); return mesh
}
function t293d06BoxBatch(parent, name, material, transforms) { return t293d06InstanceBatch(parent, name, new THREE.BoxGeometry(1, 1, 1), material, transforms) }
function t293d06PushBox(list, x, y, z, w, h, d, rx = 0, ry = 0, rz = 0) { list.push([x, y, z, w, h, d, rx, ry, rz]) }
function release(group) {
  const t293d06Geometries = new Set(), t293d06Materials = new Set(), t293d06Textures = new Set()
  group?.traverse(t293d06Object => {
    if (t293d06Object.geometry) t293d06Geometries.add(t293d06Object.geometry)
    t293d06Object.dispose?.()
    for (const t293d06Material of Array.isArray(t293d06Object.material) ? t293d06Object.material : [t293d06Object.material]) {
      if (!t293d06Material) continue
      t293d06Materials.add(t293d06Material)
      for (const t293d06Value of Object.values(t293d06Material)) if (t293d06Value?.isTexture) t293d06Textures.add(t293d06Value)
    }
  })
  for (const t293d06Geometry of t293d06Geometries) t293d06Geometry.dispose()
  for (const t293d06Texture of t293d06Textures) t293d06Texture.dispose()
  for (const t293d06Material of t293d06Materials) t293d06Material.dispose()
}

// Self-contained geometric stand-in for a missing or failed W03/W04 model.
export function buildFallback(type, name, { lowGpu = false } = {}) {
  const g = new THREE.Group(); g.name = type; g.userData.fallback = true
  g.userData.size = { w: 18, d: 12, h: 5 }; g.userData.labelAnchor = new THREE.Vector3(0, 5.4, 0)
  const seg = lowGpu ? 8 : 14
  const basin = new THREE.Mesh(new THREE.BoxGeometry(15, .55, 9), mat(P.concrete)); basin.position.y = .28; basin.receiveShadow = true; g.add(basin)
  const water = new THREE.Mesh(new THREE.BoxGeometry(14, .16, 8), mat(P.clarified, { transparent: true, opacity: .72, roughness: .16 })); water.name = type === 'intake_pump' ? 'raw-water-surface' : 'process-water-surface'; water.position.y = 2.45; g.add(water)
  if (type === 'clear_water_tank') water.visible = false
  for (const z of [-4.45, 4.45]) { const w = new THREE.Mesh(new THREE.BoxGeometry(15, 3.2, .4), mat(P.concreteLight)); w.position.set(0, 1.9, z); g.add(w) }
  for (const x of [-7.3, 7.3]) { const w = new THREE.Mesh(new THREE.BoxGeometry(.4, 3.2, 9), mat(P.concreteLight)); w.position.set(x, 1.9, 0); g.add(w) }
  if (type === 'intake_pump' || type === 'coag_floc') {
    g.userData.setTurbidity = t293d06Ntu => water.material.color.copy(new THREE.Color(P.clarified)).lerp(new THREE.Color(0xb18a35), Math.max(0, Math.min(1, (Number(t293d06Ntu) || 0) / 110)))
  }
  const railMat = mat(0xd9b849, { metalness: .45, roughness: .42 }), posts = [], rails = [], railStep = lowGpu ? 2.6 : 1.8
  for (const z of [-4.45, 4.45]) {
    for (let x = -6.4; x <= 6.41; x += railStep) t293d06PushBox(posts, x, 4.06, z, .075, 1.12, .075)
    t293d06PushBox(rails, 0, 4.58, z, 13.5, .08, .08); t293d06PushBox(rails, 0, 4.18, z, 13.5, .06, .06)
  }
  for (const x of [-7.3, 7.3]) {
    for (let z = -3.6; z <= 3.61; z += railStep) t293d06PushBox(posts, x, 4.06, z, .075, 1.12, .075)
    t293d06PushBox(rails, x, 4.58, 0, .08, .08, 7.6); t293d06PushBox(rails, x, 4.18, 0, .06, .06, 7.6)
  }
  t293d06BoxBatch(g, 'basin-safety-rail-posts', railMat, posts); t293d06BoxBatch(g, 'basin-safety-rails', railMat, rails)
  const steel = mat(P.stainless, { metalness: .68, roughness: .28 }), darkSteel = mat(P.navy, { metalness: .52, roughness: .34 })
  if (type.includes('pump')) {
    for (const x of [-3.5, 0, 3.5]) {
      const p = new THREE.Mesh(new THREE.CylinderGeometry(1.1, 1.3, 1.4, seg), darkSteel); p.rotation.z = Math.PI / 2; p.position.set(x, 2.05, 0); g.add(p)
      const m = new THREE.Mesh(new THREE.CylinderGeometry(.64, .64, 2, seg), mat(P.blue, { metalness: .55, roughness: .3 })); m.rotation.z = Math.PI / 2; m.position.set(x, 3.2, 0); g.add(m)
      const flange = new THREE.Mesh(new THREE.CylinderGeometry(.58, .58, .14, seg), steel); flange.rotation.z = Math.PI / 2; flange.position.set(x - .83, 2.05, 0); g.add(flange)
      const discharge = new THREE.Mesh(new THREE.CylinderGeometry(.2, .2, 1.15, lowGpu ? 6 : 10), steel); discharge.position.set(x, 3.85, 0); g.add(discharge)
    }
    const cabinet = new THREE.Mesh(new THREE.BoxGeometry(1.15, 1.65, .55), mat(0xd4dbd6)); cabinet.position.set(5.9, 1.35, 2.8); g.add(cabinet)
  } else if (type === 'v_filter') {
    for (let i = 0; i < (lowGpu ? 4 : 5); i++) { const c = new THREE.Mesh(new THREE.BoxGeometry(1.7, 1.4, 7.2), mat(i % 2 ? P.media : P.sand)); c.position.set(-5.3 + i * 2.65, 1.25, 0); g.add(c) }
    const trough = new THREE.Mesh(new THREE.BoxGeometry(13.8, .38, .55), steel); trough.position.set(0, 3.15, -3.75); g.add(trough)
    for (const x of [-6, -3, 0, 3, 6]) { const valve = new THREE.Mesh(new THREE.TorusGeometry(.22, .045, 5, lowGpu ? 8 : 12), mat(0xd4ab37, { metalness: .5 })); valve.position.set(x, 2.85, 4.05); valve.rotation.y = Math.PI / 2; g.add(valve) }
  } else if (type === 'adv_sediment') {
    const count = lowGpu ? 6 : 8
    for (let i = 0; i < count; i++) { const l = new THREE.Mesh(new THREE.BoxGeometry(.14, 1.8, 7.6), mat(P.lamella)); l.rotation.x = -.18; l.position.set(-6.2 + i * (12.4 / (count - 1)), 1.3, 0); g.add(l) }
    const bridge = new THREE.Mesh(new THREE.BoxGeometry(14, .24, .8), steel); bridge.position.set(0, 3.45, 0); g.add(bridge)
    const scraper = new THREE.Mesh(new THREE.BoxGeometry(.12, .12, 7.5), mat(0x87969a, { metalness: .6 })); scraper.position.set(0, .9, 0); g.add(scraper)
  } else if (type === 'coag_floc') {
    const count = lowGpu ? 4 : 6
    for (let i = 0; i < count; i++) {
      const x = -5.5 + i * (11 / (count - 1)), motor = new THREE.Mesh(new THREE.CylinderGeometry(.28, .28, .5, seg), darkSteel); motor.position.set(x, 3.45, 0); g.add(motor)
      const shaft = new THREE.Mesh(new THREE.CylinderGeometry(.08, .08, 3.2, lowGpu ? 6 : 8), steel); shaft.position.set(x, 2.2, 0); g.add(shaft)
      for (const y of [1.15, 2.2]) { const blade = new THREE.Mesh(new THREE.BoxGeometry(1.25, .08, .12), steel); blade.position.set(x, y, 0); blade.rotation.y = (i % 2) * Math.PI / 2; g.add(blade) }
    }
  } else if (type === 'ozone_bac') {
    for (let i = 0; i < (lowGpu ? 3 : 4); i++) { const b = new THREE.Mesh(new THREE.BoxGeometry(.3, 3, 8.2), mat(P.concrete)); b.position.set(-5.6 + i * 3.7, 1.8, 0); g.add(b) }
    const header = new THREE.Mesh(new THREE.CylinderGeometry(.12, .12, 13.5, lowGpu ? 6 : 10), mat(0xc6d5d5, { metalness: .5 })); header.rotation.z = Math.PI / 2; header.position.set(0, 3.95, 3.8); g.add(header)
    for (let i = 0; i < (lowGpu ? 5 : 9); i++) { const drop = new THREE.Mesh(new THREE.CylinderGeometry(.035, .035, 1.2, 6), steel); drop.position.set(-5.6 + i * 1.4, 3.35, 3.8); g.add(drop) }
  } else if (type === 'clear_water_tank') {
    water.material.color.setHex(P.effluent)
    g.userData.setTankLevel = pct => { const value = num(pct); water.visible = value != null; if (water.visible) water.position.y = .65 + Math.max(0, Math.min(100, value)) / 100 * 3.1 }
    const ladder = new THREE.Mesh(new THREE.BoxGeometry(.14, 3.5, .12), steel); ladder.position.set(6.9, 2.75, 4.25); g.add(ladder)
    for (let i = 0; i < (lowGpu ? 6 : 10); i++) { const rung = new THREE.Mesh(new THREE.BoxGeometry(.8, .065, .08), steel); rung.position.set(6.9, 1.2 + i * .34, 4.26); g.add(rung) }
    const outlet = new THREE.Mesh(new THREE.CylinderGeometry(.28, .28, 1.1, lowGpu ? 8 : 12), steel); outlet.rotation.z = Math.PI / 2; outlet.position.set(7.3, .9, 0); g.add(outlet)
  }
  const roof = new THREE.Mesh(new THREE.BoxGeometry(16.5, .3, 10.2), mat(P.roof, { transparent: true, opacity: .88 })); roof.position.y = 4.2; roof.userData.roof = true; roof.userData.shell = true; g.add(roof); g.userData.roof = roof
  const lamp = new THREE.Mesh(new THREE.SphereGeometry(.26, lowGpu ? 8 : 12, lowGpu ? 5 : 8), new THREE.MeshStandardMaterial({ color: P.offline, emissive: P.offline, emissiveIntensity: 0.5 })); lamp.position.set(6.2, 4.8, 3.6); g.add(lamp)
  const halo = new THREE.Mesh(new THREE.RingGeometry(8.2, 8.5, lowGpu ? 24 : 48), new THREE.MeshBasicMaterial({ color: P.offline, transparent: true, opacity: .42, side: THREE.DoubleSide })); halo.rotation.x = -Math.PI / 2; halo.position.y = .15; g.add(halo)
  g.userData.updateState = state => { const bad = state?.ok === false || state?.status === 'fault' || state?.alarm; const c = state?.status === 'missing' ? P.offline : bad ? P.fault : P.run; lamp.material.color.setHex(c); lamp.material.emissive.setHex(c); halo.material.color.setHex(bad ? P.fault : P.lineWater); halo.material.opacity = bad ? .95 : .42; if (state?.tankPct != null) g.userData.setTankLevel?.(state.tankPct) }
  g.userData.labelName = name
  if (type === 'v_filter') {
    const bubbles = new THREE.Group(), count = lowGpu ? 12 : 24
    for (let i = 0; i < count; i++) { const dot = new THREE.Mesh(new THREE.SphereGeometry(.08 + (i % 3) * .03, lowGpu ? 5 : 6, 4), new THREE.MeshBasicMaterial({ color: P.bubbleGlow, transparent: true, opacity: .8 })); dot.position.set(-6 + (i % 9) * 1.5, 1 + (i % 5) * .4, -3 + Math.floor(i / 9) * 1.5); bubbles.add(dot) }
    bubbles.visible = false; g.add(bubbles)
    g.userData.animate = (t, dt, state) => { bubbles.visible = !!state?.backwash; if (bubbles.visible) bubbles.children.forEach((b, i) => { b.position.y = 1 + ((t * 1.8 + i * .13) % 2.5) }) }
  }
  if (type === 'clear_water_tank') g.children.forEach(o => { if (o.isMesh && o !== water && o !== lamp && o !== halo) o.userData.shell = true })
  return g
}
async function loadModel(type, name, lowGpu = false) {
  const path = Object.keys(modelModules).find(k => k.endsWith('/' + type + '.js'))
  if (!path) return buildFallback(type, name, { lowGpu })
  try {
    const mod = await modelModules[path](); const build = mod.build || mod.default?.build || mod.default
    const g = typeof build === 'function' ? await build({ id: type, name, status: 'missing', lowGpu }) : null
    if (g?.isObject3D) { g.userData ||= {}; g.userData.fallback = false; return g }
  } catch (_) {}
  return buildFallback(type, name, { lowGpu })
}
function textTexture(text) {
  const c = document.createElement('canvas'); c.width = 768; c.height = 160; const x = c.getContext('2d')
  x.fillStyle = rgba(P.labelBg, .96); x.fillRect(0, 0, c.width, c.height); x.strokeStyle = C.labelGlow; x.lineWidth = 6; x.strokeRect(4, 4, c.width - 8, c.height - 8)
  x.fillStyle = '#e9f7ff'; x.font = 'bold 66px "PingFang SC","Microsoft YaHei",sans-serif'; x.textAlign = 'center'; x.textBaseline = 'middle'; x.fillText(text || '自来水厂', c.width / 2, c.height / 2)
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; return t
}
function t293d06CreateSiteGround(lowGpu = false) {
  const group = new THREE.Group(); group.name = 'water-plant-site-ground'
  const plinth = new THREE.Mesh(new THREE.BoxGeometry(320, 3.5, 120), mat(0x162b40, { roughness: .94 })); plinth.position.y = -2.05; plinth.receiveShadow = true; group.add(plinth)
  for (const [w, d, x, z] of [[320, .16, 0, -59.8], [320, .16, 0, 59.8], [.16, 120, -159.8, 0], [.16, 120, 159.8, 0]]) { const rail = new THREE.Mesh(new THREE.BoxGeometry(w, .11, d), new THREE.MeshBasicMaterial({ color: 0x35c7df })); rail.position.set(x, -.25, z); group.add(rail) }
  const ground = new THREE.Mesh(new THREE.PlaneGeometry(320, 120), mat(0x0f2840)); ground.rotation.x = -Math.PI / 2; ground.position.y = -.3; ground.receiveShadow = true; group.add(ground)
  // Low, varied lawn panels give the plant a finished campus edge.
  for (let i = 0; i < (lowGpu ? 8 : 16); i++) {
    const patch = new THREE.Mesh(new THREE.PlaneGeometry(15, 8), mat(i % 2 ? 0x15394f : 0x123045)); patch.rotation.x = -Math.PI / 2; patch.position.set(-135 + (i % 8) * 38, -.27, i < 8 ? -45 : 47); patch.receiveShadow = true; group.add(patch)
  }
  // Instanced shade trees along the perimeter and the visitor parking bay.
  const trunkGeo = new THREE.CylinderGeometry(.22, .34, 3.2, lowGpu ? 5 : 8), coneGeo = new THREE.ConeGeometry(1, 1, lowGpu ? 6 : 10), crownGeo = new THREE.IcosahedronGeometry(1, 0)
  const trunkMat = mat(0x364754), crownMat = mat(0x194854), trees = new THREE.Group(); trees.name = 'instanced-campus-trees'
  const positions = []
  for (let x = -136; x <= 136; x += lowGpu ? 26 : 17) { positions.push([x, -53], [x, 50]) }
  for (let z = -42; z <= 38; z += lowGpu ? 24 : 16) { positions.push([-143, z], [143, z]) }
  const trunks = new THREE.InstancedMesh(trunkGeo, trunkMat, positions.length), conifers = [], broadleaf = [], dummy = new THREE.Object3D()
  positions.forEach(([x, z], i) => { dummy.position.set(x, 1.3, z); dummy.updateMatrix(); trunks.setMatrixAt(i, dummy.matrix); (i % 3 === 0 ? conifers : broadleaf).push([x, z, .86 + (i % 4) * .08]) })
  const coniferCanopies = new THREE.InstancedMesh(coneGeo, crownMat, conifers.length * (lowGpu ? 2 : 3)), broadCanopies = new THREE.InstancedMesh(crownGeo, mat(0x215863), broadleaf.length * (lowGpu ? 2 : 3))
  let coniferIndex = 0, broadIndex = 0
  for (const [x, z, scale] of conifers) for (const [width, height, y] of (lowGpu ? [[1.8, 2.5, 2.8], [1.25, 1.8, 3.8]] : [[2, 2.45, 2.7], [1.6, 2, 3.6], [1.15, 1.65, 4.45]])) { dummy.position.set(x, y, z); dummy.scale.set(width * scale, height * scale, width * scale); dummy.updateMatrix(); coniferCanopies.setMatrixAt(coniferIndex++, dummy.matrix) }
  for (const [x, z, scale] of broadleaf) for (const [dx, dy, dz, size] of (lowGpu ? [[0, 3.5, 0, 1.15], [-.58, 3.3, 0, .78]] : [[0, 3.5, 0, 1.15], [-.62, 3.3, .04, .78], [.62, 3.34, -.04, .8]])) { dummy.position.set(x + dx * scale, dy * scale, z + dz * scale); dummy.scale.setScalar(size * scale); dummy.updateMatrix(); broadCanopies.setMatrixAt(broadIndex++, dummy.matrix) }
  trunks.castShadow = coniferCanopies.castShadow = broadCanopies.castShadow = true; trunks.instanceMatrix.needsUpdate = coniferCanopies.instanceMatrix.needsUpdate = broadCanopies.instanceMatrix.needsUpdate = true; trees.add(trunks, coniferCanopies, broadCanopies); group.add(trees)
  // Central laboratory and administration building with a visible rooftop PV array.
  const lab = buildIndustrialHall({ lowGpu, width: 31, depth: 13, height: 8, roof: 'flat', solar: true }); lab.name = '中心化验综合楼'; lab.position.set(24, 0, -41); group.add(lab)
  const glass = mat(0x8dc8da, { metalness: .25, roughness: .24, transparent: true, opacity: .78 })
  const mullion = mat(0x526d7c, { metalness: .62, roughness: .3 }), labWindows = [], labFrames = [], sunLouvers = []
  const windowBays = lowGpu ? 3 : 5
  for (let i = 0; i < windowBays; i++) {
    const x = -12 + i * 24 / Math.max(1, windowBays - 1)
    t293d06PushBox(labWindows, x, 4.9, 6.62, 3.2, 3.1, .12)
    for (const dx of [-1.65, 1.65]) t293d06PushBox(labFrames, x + dx, 4.9, 6.7, .11, 3.28, .16)
    t293d06PushBox(labFrames, x, 4.9, 6.7, 3.35, .1, .16)
    for (let slat = 0; slat < (lowGpu ? 3 : 5); slat++) t293d06PushBox(sunLouvers, x, 3.05 + slat * .18, 6.85, 3.5, .055, .16)
  }
  t293d06BoxBatch(lab, 'laboratory-front-window-glazing', glass, labWindows); t293d06BoxBatch(lab, 'laboratory-three-dimensional-window-frames', mullion, labFrames); t293d06BoxBatch(lab, 'laboratory-window-sunshades', mullion, sunLouvers)
  // Entrance canopy with visible columns, doors and glazed transom.
  const entry = new THREE.Group(); entry.name = 'laboratory-main-entry'; entry.position.set(0, 0, 6.8); lab.add(entry)
  const entryGlass = new THREE.Mesh(new THREE.BoxGeometry(5.8, 2.8, .08), glass); entryGlass.position.set(0, 1.55, -.05); entry.add(entryGlass)
  for (const x of [-.08, .08]) { const door = new THREE.Mesh(new THREE.BoxGeometry(.1, 2.55, .1), mullion); door.position.set(x, 1.35, .02); entry.add(door) }
  // Chemical dosing tank group beside the laboratory, with blue service valves and deck pipework.
  const dosing = buildBlueDosingTanks({ lowGpu, count: 3, radius: 1.55, height: 5.2, spacing: 5 }); dosing.name = '蓝色立式加药储罐组'; dosing.position.set(83, 0, -34); group.add(dosing)
  // Guard kiosk and marked parking bays beside the entrance road.
  const kiosk = new THREE.Group(); kiosk.name = '门卫岗亭'; kiosk.position.set(-22, 0, -43); group.add(kiosk)
  const booth = new THREE.Mesh(new THREE.BoxGeometry(6, 3.2, 5), mat(0xe7e5dc)); booth.position.y = 1.6; booth.castShadow = booth.receiveShadow = true; kiosk.add(booth)
  const boothGlass = mat(0x8bc8db, { transparent: true, opacity: .7, metalness: .22, roughness: .22 }), boothFrame = mat(0x435b68, { metalness: .52, roughness: .34 })
  const boothWindows = [], boothFrames = []
  for (const x of [-2.45, 2.45]) { t293d06PushBox(boothWindows, x < 0 ? -3.04 : 3.04, 2.1, 0, .1, 1.35, 2.8) }
  t293d06PushBox(boothWindows, 0, 2.1, 2.53, 4.3, 1.35, .1); t293d06PushBox(boothFrames, 0, 1.4, 2.62, 4.6, .12, .14); t293d06PushBox(boothFrames, 0, 2.8, 2.62, 4.6, .12, .14)
  t293d06BoxBatch(kiosk, 'guardhouse-observation-glazing', boothGlass, boothWindows); t293d06BoxBatch(kiosk, 'guardhouse-window-frames', boothFrame, boothFrames)
  const kioskDoor = new THREE.Mesh(new THREE.BoxGeometry(1.05, 2.2, .08), mat(0x82959a)); kioskDoor.position.set(-1.8, 1.1, 2.55); kiosk.add(kioskDoor)
  const kioskRoof = new THREE.Mesh(new THREE.BoxGeometry(6.6, .25, 5.6), mat(0x31556a)); kioskRoof.position.set(0, 3.3, 0); kioskRoof.userData.roof = true; kiosk.add(kioskRoof)
  const kioskAwning = new THREE.Mesh(new THREE.BoxGeometry(7, .2, 2.2), mat(0x31556a)); kioskAwning.position.set(0, 3.35, 3.1); kioskAwning.castShadow = true; kiosk.add(kioskAwning)
  for (const x of [-3, 3]) { const support = new THREE.Mesh(new THREE.BoxGeometry(.16, 1.45, .16), boothFrame); support.position.set(x, 2.45, 3.9); kiosk.add(support) }
  const parking = new THREE.Group(); parking.name = '访客停车区'; parking.position.set(-78, -.12, -42); group.add(parking)
  const parkingPad = new THREE.Mesh(new THREE.PlaneGeometry(38, 17), mat(0x182d44)); parkingPad.rotation.x = -Math.PI / 2; parking.add(parkingPad)
  for (let x = -16; x <= 16; x += 8) { const line = new THREE.Mesh(new THREE.PlaneGeometry(.18, 7), new THREE.MeshBasicMaterial({ color: 0x9bd6f5 })); line.rotation.x = -Math.PI / 2; line.position.set(x, .015, 0); parking.add(line) }
  const canopy = new THREE.Group(); canopy.name = 'photovoltaic-parking-canopy'; parking.add(canopy)
  const canopySteel = mat(0x59696e, { metalness: .58, roughness: .38 }), parkingFrames = []
  for (const x of [-16, 16]) for (const z of [-6.5, 6.5]) t293d06PushBox(parkingFrames, x, 1.7, z, .22, 3.4, .22)
  for (const z of [-6.5, 6.5]) t293d06PushBox(parkingFrames, 0, 3.45, z, 32.5, .22, .22)
  t293d06BoxBatch(canopy, 'parking-canopy-steel-frame', canopySteel, parkingFrames)
  const pvMat = mat(0x174a70, { metalness: .55, roughness: .24, emissive: 0x071a2a }), pvCount = lowGpu ? 8 : 16, pvPanels = new THREE.InstancedMesh(new THREE.BoxGeometry(3.7, .12, 3), pvMat, pvCount), pvSupports = []
  for (let i = 0; i < pvCount; i++) { const col = i % 4, row = Math.floor(i / 4), x = -12 + col * 8, z = -5.1 + row * 3.1; dummy.position.set(x, 3.95 + z * .075, z); dummy.rotation.x = -.075; dummy.updateMatrix(); pvPanels.setMatrixAt(i, dummy.matrix); t293d06PushBox(pvSupports, x - 1.65, 3.75 + z * .075, z, .08, .4, .08); t293d06PushBox(pvSupports, x + 1.65, 3.75 + z * .075, z, .08, .4, .08) }
  pvPanels.name = 'parking-solar-modules'; pvPanels.castShadow = true; pvPanels.instanceMatrix.needsUpdate = true; canopy.add(pvPanels); t293d06BoxBatch(canopy, 'parking-solar-module-brackets', canopySteel, pvSupports)
  const cars = lowGpu ? [-8, 8] : [-12, 0, 12], carBodies = [], carRoofs = [], wheelPoses = [], wheelGeo = new THREE.CylinderGeometry(.34, .34, .18, lowGpu ? 8 : 12), wheelMat = mat(0x20292d, { metalness: .12, roughness: .75 })
  for (let i = 0; i < cars.length; i++) { const x = cars[i], z = i % 2 ? 2.2 : -2.2; t293d06PushBox(carBodies, x, .72, z, 4.6, .9, 2.15); t293d06PushBox(carRoofs, x, 1.42, z, 2.5, .55, 1.75); for (const wx of [x - 1.4, x + 1.4]) for (const wz of [z - 1.04, z + 1.04]) wheelPoses.push([wx, .42, wz, 1, 1, 1, Math.PI / 2, 0, 0]) }
  t293d06BoxBatch(parking, 'visitor-car-bodies', mat(0x4b7583), carBodies); t293d06BoxBatch(parking, 'visitor-car-cabins', mat(0xc7d1d0), carRoofs); t293d06InstanceBatch(parking, 'visitor-car-wheels', wheelGeo, wheelMat, wheelPoses)
  const wheelStops = []; for (const x of cars) t293d06PushBox(wheelStops, x, .16, 4.9, 3.6, .28, .24); t293d06BoxBatch(parking, 'parking-wheel-stops', mat(0x5b768f), wheelStops)
  return group
}
function t293d06CreateSiteRoads(lowGpu = false) {
  const group = new THREE.Group(); group.name = 'water-plant-site-roads'
  // One instanced asphalt material covers the perimeter loop and cross aisles.
  const t293d06Roads = [[28, 2, 0, -55], [292, 8, 0, -50], [292, 8, 0, 46], [8, 104, -146, -2], [8, 104, 146, -2], [250, 5, 0, 0], [6, 46, -118, -25], [6, 46, 118, 20]]
  t293d06InstanceBatch(group, 'site-asphalt-road-network', new THREE.PlaneGeometry(1, 1), mat(0x182d44, { roughness: .95 }), t293d06Roads.map(([w, d, x, z]) => [x, -.18, z, w, d, 1, -Math.PI / 2, 0, 0]))
  const marking = new THREE.MeshBasicMaterial({ color: 0x9bd6f5 })
  for (const z of [-45.8, 41.8]) { const stripe = new THREE.Mesh(new THREE.PlaneGeometry(284, .18), marking); stripe.rotation.x = -Math.PI / 2; stripe.position.set(0, -.145, z); group.add(stripe) }
  const curbs = []
  for (const z of [-45.6, 41.6, 50.4]) t293d06PushBox(curbs, 0, -.02, z, 292, .36, .36)
  for (const x of [-87, 87]) t293d06PushBox(curbs, x, -.02, -54.4, 142, .36, .36)
  for (const x of [-150.4, -141.6, 141.6, 150.4]) t293d06PushBox(curbs, x, -.02, -2, .36, .36, 104)
  for (const z of [-2.8, 2.8]) t293d06PushBox(curbs, 0, -.02, z, 250, .36, .3)
  t293d06BoxBatch(group, 'site-road-curbstones', mat(0x5b768f, { roughness: .9 }), curbs)
  const crossingCount = lowGpu ? 9 : 15, crossings = new THREE.InstancedMesh(new THREE.BoxGeometry(1, .035, 2.7), marking, crossingCount), dummy = new THREE.Object3D()
  for (let i = 0; i < crossingCount; i++) { dummy.position.set(-6.3 + i * 12.6 / Math.max(1, crossingCount - 1), -.115, -52); dummy.updateMatrix(); crossings.setMatrixAt(i, dummy.matrix) }
  crossings.name = 'north-entry-zebra-crossing'; crossings.instanceMatrix.needsUpdate = true; group.add(crossings)
  const walk = new THREE.Mesh(new THREE.PlaneGeometry(28, 2.2), mat(0x2d4860, { roughness: .96 })); walk.rotation.x = -Math.PI / 2; walk.position.set(0, -.105, -45); walk.receiveShadow = true; group.add(walk)
  return group
}
function t293d06CreateSiteFence(lowGpu = false) {
  const group = new THREE.Group(); group.name = 'water-plant-site-fence'
  const piers = [], masonry = [], rails = [], bars = [], t293d06Piers = new Set()
  const t293d06FenceSide = (t293d06Start, t293d06End) => {
    const t293d06Dx = t293d06End[0] - t293d06Start[0], t293d06Dz = t293d06End[1] - t293d06Start[1]
    const t293d06Length = Math.hypot(t293d06Dx, t293d06Dz), t293d06Bays = Math.ceil(t293d06Length / (lowGpu ? 20 : 16)), t293d06Step = t293d06Length / t293d06Bays
    for (let t293d06Index = 0; t293d06Index <= t293d06Bays; t293d06Index++) {
      const t293d06X = t293d06Start[0] + t293d06Dx * t293d06Index / t293d06Bays, t293d06Z = t293d06Start[1] + t293d06Dz * t293d06Index / t293d06Bays
      const t293d06Key = t293d06X + ':' + t293d06Z
      if (!t293d06Piers.has(t293d06Key)) { piers.push([t293d06X, 1.35, t293d06Z, 1, 1, 1]); t293d06Piers.add(t293d06Key) }
      if (t293d06Index === t293d06Bays) continue
      const t293d06MidX = t293d06X + t293d06Dx / t293d06Bays / 2, t293d06MidZ = t293d06Z + t293d06Dz / t293d06Bays / 2, t293d06AlongX = t293d06Dx !== 0
      t293d06PushBox(masonry, t293d06MidX, .58, t293d06MidZ, t293d06AlongX ? t293d06Step - .8 : .48, 1.16, t293d06AlongX ? .48 : t293d06Step - .8)
      for (const t293d06Y of [1.35, 2.18]) t293d06PushBox(rails, t293d06MidX, t293d06Y, t293d06MidZ, t293d06AlongX ? t293d06Step - .8 : .11, .1, t293d06AlongX ? .11 : t293d06Step - .8)
      const t293d06Count = lowGpu ? 3 : 5
      for (let t293d06Bar = 1; t293d06Bar <= t293d06Count; t293d06Bar++) t293d06PushBox(bars, t293d06X + t293d06Dx / t293d06Bays * t293d06Bar / (t293d06Count + 1), 1.76, t293d06Z + t293d06Dz / t293d06Bays * t293d06Bar / (t293d06Count + 1), .09, 1.15, .09)
    }
  }
  t293d06FenceSide([-158, -56], [-16, -56]); t293d06FenceSide([16, -56], [158, -56]); t293d06FenceSide([-158, 54], [158, 54])
  t293d06FenceSide([-158, -56], [-158, 54]); t293d06FenceSide([158, -56], [158, 54])
  const dummy = new THREE.Object3D(), pierMesh = new THREE.InstancedMesh(new THREE.BoxGeometry(.8, 2.7, .8), mat(0x465d73, { roughness: .92 }), piers.length)
  piers.forEach(([x, y, z], i) => { dummy.position.set(x, y, z); dummy.updateMatrix(); pierMesh.setMatrixAt(i, dummy.matrix) }); pierMesh.name = 'site-masonry-fence-piers'; pierMesh.castShadow = true; pierMesh.instanceMatrix.needsUpdate = true; group.add(pierMesh)
  t293d06BoxBatch(group, 'site-masonry-wall-bays', mat(0x344a5f, { roughness: .94 }), masonry); t293d06BoxBatch(group, 'site-steel-fence-rails', mat(P.ivory, { metalness: .35 }), rails); t293d06BoxBatch(group, 'site-steel-fence-pickets', mat(P.steelBlue, { metalness: .45 }), bars)
  return group
}
function t293d06CreateSiteEntrance(plant, lowGpu = false) {
  const group = new THREE.Group(); group.name = 'water-plant-site-entrance'
  const beam = new THREE.Mesh(new THREE.BoxGeometry(32, 1.6, 1.3), mat(P.navy)); beam.position.set(0, 5.2, -56); group.add(beam)
  const tex = textTexture(plant?.name || '自来水厂'), sign = new THREE.Mesh(new THREE.PlaneGeometry(22, 1.4), new THREE.MeshBasicMaterial({ map: tex, transparent: true, side: THREE.DoubleSide }))
  sign.position.set(0, 5.2, -55.3); group.add(sign)
  for (const x of [-15, 15]) { const leg = new THREE.Mesh(new THREE.BoxGeometry(.85, 5.6, 1.1), mat(P.steelBlue)); leg.position.set(x, 2.8, -56); group.add(leg) }
  const gate = new THREE.Group(); gate.name = 'electric-sliding-gate'; gate.position.set(0, 0, -56.4); gate.userData.slidingGate = true; group.add(gate)
  const gateRail = new THREE.Mesh(new THREE.BoxGeometry(31, .18, .3), mat(0x6c777b, { metalness: .68 })); gateRail.position.y = .18; gate.add(gateRail)
  const gateBars = new THREE.InstancedMesh(new THREE.BoxGeometry(.11, 2.15, .1), mat(0x68777c, { metalness: .55 }), lowGpu ? 28 : 52), dummy = new THREE.Object3D()
  for (let i = 0; i < gateBars.count; i++) { dummy.position.set(-15 + i * 30 / Math.max(1, gateBars.count - 1), 1.35, 0); dummy.updateMatrix(); gateBars.setMatrixAt(i, dummy.matrix) } gateBars.name = 'entrance-electric-sliding-bars'; gateBars.instanceMatrix.needsUpdate = true; gate.add(gateBars)
  for (const y of [.55, 2.05]) { const crossbar = new THREE.Mesh(new THREE.BoxGeometry(30.5, .12, .12), mat(0x68777c, { metalness: .55 })); crossbar.position.set(0, y, 0); gate.add(crossbar) }
  const drive = new THREE.Mesh(new THREE.BoxGeometry(1.4, 1.1, .9), mat(0x59696e)); drive.position.set(14.7, .55, -56.4); group.add(drive)
  const booth = new THREE.Group(); booth.name = 'guardhouse-entry-barrier'; booth.position.set(-13, 0, -52); group.add(booth)
  const barrierBase = new THREE.Mesh(new THREE.BoxGeometry(.7, 1.25, .65), mat(0x4d5d63)); barrierBase.position.set(0, .625, 0); booth.add(barrierBase)
  const barrierArm = new THREE.Group(); barrierArm.name = 'entry-lifting-barrier-arm'; barrierArm.position.set(0, 1.35, 0); booth.add(barrierArm)
  const t293d06Arm = new THREE.Mesh(new THREE.BoxGeometry(12, .18, .18), mat(0xe9e4d1)); t293d06Arm.position.x = 6.1; barrierArm.add(t293d06Arm)
  const t293d06Stripes = []; for (let t293d06X = .5; t293d06X < 12; t293d06X += 1.3) t293d06PushBox(t293d06Stripes, t293d06X, 0, .02, .58, .2, .2)
  t293d06BoxBatch(barrierArm, 'barrier-red-reflectors', mat(0xe5483f), t293d06Stripes)
  group.userData.disposeTexture = () => tex.dispose()
  return group
}
function addPipe(root, points, color, radius = .25) { try { const fx = WaterEffects.createFlowPipe(points, { radius, color, arrowColor: P.lineWaterArrow, speed: .8 }); if (fx?.mesh) root.add(fx.mesh); return fx } catch (_) { return { update() {}, dispose() {} } } }
function addRibbon(root, points, color = P.lineWater, speed = .9) { try { const fx = WaterEffects.createFlowRibbon(points, { width: .9, color, arrowColor: P.lineWaterArrow, speed }); if (fx?.mesh) root.add(fx.mesh); return fx } catch (_) { return { mesh: null, update() {}, dispose() {} } } }

export default class WaterPlantWorld {
  constructor(host, { plant, processData, onSelect, onHover, onReady, onProgress, views, activeView = 'all', storm = null } = {}) {
    this.plant = plant; this.data = processData || {}; this.onSelect = onSelect; this.onHover = onHover; this.onReady = onReady; this.units = new Map(); this.effects = []; this.disposed = false
    this.onProgress = onProgress; this.activeView = activeView; this.storm = storm; this.weather = null; this.turbidity = 0; this.theme = 'day'; this._tourListener = event => this.handleTour(event.detail)
    this.ownsEngine = !host?.root
    this.engine = host?.root ? host : new TwinEngine(host, { fov: 40, near: .1, far: 900, background: P.bg, clipping: true, shadowRadius: 180, onSelect: x => this.select(x), onHover })
    this.root = new THREE.Group(); this.root.name = 'water-plant-world'; this.root.visible = false; this.engine.root.add(this.root); this.cleanSite = null
    this.views = views || { ...VIEWS }
    this.engine.setViews(this.views)
    let storedTheme = 'day'; try { storedTheme = sessionStorage.getItem('sw-platform:twin3d-theme:v1') || 'day' } catch {}
    this.setTheme(storedTheme, false)
    window.addEventListener('sw:twin3d-tour', this._tourListener)
    const tourHost = { goView: key => this.goView(key), startPatrol: () => this.startPatrol(), stopPatrol: () => this.stopPatrol(), dispose: () => this.dispose() }
    window.__tw3dActiveTourHost = tourHost; this.tourHost = tourHost
    this.engine.setLabelsVisible(true); this.build(); this.applyData(this.data)
    this.resizeObserver = new ResizeObserver(() => {
      if (this.disposed) return
      this.engine.resize()
      this.fitOverview()
    })
    this.resizeObserver.observe(this.engine.host)
  }
  build() {
    for (const d of FACILITIES) this.mountUnit(d, buildFallback(d.type, d.name, { lowGpu: this.engine.lowGpu }))
    this.applyData(this.data)
    this.fitOverview()
    const tasks = [
      { name: '场地地面', build: () => t293d06CreateSiteGround(this.engine.lowGpu) },
      { name: '场区道路', build: () => t293d06CreateSiteRoads(this.engine.lowGpu) },
      { name: '场区围栏', build: () => t293d06CreateSiteFence(this.engine.lowGpu) },
      { name: '入口标牌', build: () => { const entrance = t293d06CreateSiteEntrance(this.plant, this.engine.lowGpu); this.cleanSite = () => entrance.userData.disposeTexture?.(); return entrance } },
      ...FACILITIES.map(d => ({ name: d.name, build: async () => {
      const g = await loadModel(d.type, d.name, this.engine.lowGpu)
      if (this.disposed) { release(g); return }
      const previous = this.units.get(d.type)?.group
      previous?.removeFromParent(); release(previous)
      this.mountUnit(d, g)
      this.applyData(this.data)
      return g
      } })), { name: '工艺流线', build: () => this.buildProcessPipes() },
      { name: '天气与日照', build: () => { this.weather = WaterEffects.createWeatherAtmosphere?.(this.engine.scene, { area: [310, 118], height: 52, count: this.engine.lowGpu ? 72 : 420 }) || null; return this.weather?.group || null } }]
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
    this.updateLabels(); this.applyData(this.data); this.engine.setRoofCut?.(this.engine.roofCut); this.engine.setShellOpacity?.(this.engine.shellAlpha); this.engine.refreshShadow?.(); this.engine.setTick?.((t, dt) => {
      const storm = this.storm?.current || this.storm || {}, rain = Math.max(0, Math.min(1, (Number(storm.state?.rainMmH) || 0) / 100)), level = rain < .08 ? 0 : rain < .2 ? 1 : rain < .38 ? 2 : rain < .58 ? 3 : rain < .78 ? 4 : 5
      this.weather?.update?.(t, dt, rain); this.applyThemeLighting()
      if (this.theme === 'night') { this.engine.scene.background?.setHex(0x040b16); this.engine.renderer?.setClearColor?.(0x040b16, 1) }
      this.setStormState(level)
      if (!this.manualBackwash) { const onTime = [0, 0, 0, 7, 5, 3][level], period = [1, 1, 1, 12, 8, 5][level], automaticWash = level >= 2 && (t % period) < onTime; if (automaticWash !== this.backwash) this.setBackwash(automaticWash) }
      const t29supfRunning = [...this.units.values()].every(u => u.state.status === 'run')
      this.effects.forEach((effect, index) => { if (effect.mesh) effect.mesh.visible = t29supfRunning && (effect !== this.backwashRibbon || this.backwash); try { if (t29supfRunning) effect?.update?.(dt * (index === this.chemicalEffectIndex ? 1 + level * .2 : 1)) } catch (_) {} })
      this.units.forEach(u => { try { u.group.userData.animate?.(u.state.status === 'missing' ? 0 : t, u.state.status === 'missing' ? 0 : dt * (u.type === 'v_filter' ? 1 + level * .42 : 1), u.state) } catch (_) {} })
    }); this.onReady?.(this.engine)
  }
  setTheme(theme, broadcast = true) {
    this.theme = theme === 'night' ? 'night' : 'day'; const night = this.theme === 'night', scene = this.engine.scene
    scene.background?.setHex(night ? 0x040b16 : 0x0b1f38); this.engine.renderer?.setClearColor?.(night ? 0x040b16 : 0x0b1f38, 1)
    this.applyThemeLighting()
    this.engine.markActive?.(); this.engine.refreshShadow?.()
    if (broadcast) { try { sessionStorage.setItem('sw-platform:twin3d-theme:v1', this.theme) } catch {} window.dispatchEvent(new CustomEvent('sw:twin3d-theme', { detail: { theme: this.theme } })) }
  }
  applyThemeLighting() {
    const night = this.theme === 'night', scene = this.engine.scene
    scene.traverse(light => { if (light.isHemisphereLight) light.intensity = night ? .42 : 1.05; else if (light.isDirectionalLight) light.intensity = light === this.engine.sun ? (night ? .36 : 2.35) : (night ? .22 : 1.05) })
    this.engine.sun?.color.setHex(night ? 0x9bbce8 : 0xfff0cf)
  }
  setStormState(level) {
    if (level === this.stormLevel) return; this.stormLevel = level; const ntu = [2, 18, 36, 58, 82, 110][level]
    this.units.forEach(unit => {
      if (unit.type !== 'intake_pump' && unit.type !== 'coag_floc') return
      try { unit.group.userData.setTurbidity?.(ntu); unit.group.setTurbidity?.(ntu); unit.group.userData.updateState?.({ ...unit.state, turbidity: ntu }) } catch {}
      const muddy = new THREE.Color(0x6e8592).lerp(new THREE.Color(0xb18a35), level / 5)
      unit.group.traverse(node => { if (!node.isMesh || !node.material) return; const label = (node.name + ' ' + node.parent?.name).toLowerCase(); const surface = node.geometry?.type === 'PlaneGeometry' && node.material.transparent; if (/water|intake|raw|原水|进水/.test(label) || (surface && (unit.type === 'intake_pump' || unit.type === 'coag_floc'))) { const mats = Array.isArray(node.material) ? node.material : [node.material]; node.userData.turbidityOriginal ||= mats.map(m => m.color?.clone()); mats.forEach((m, index) => m.color?.copy(node.userData.turbidityOriginal[index]?.clone().lerp(muddy, level / 5) || muddy)) } })
    })
    this.applyData(this.data)
  }
  handleTour(detail = {}) {
    if (!detail) return
    if (typeof detail === 'string') return this.goView(detail)
    const key = detail.view || detail.stage || detail.key || detail.preset || detail.scene
    if (key && (this.views[key] || VIEWS[key])) this.goView(key)
    else if (detail.action === 'start' || detail.action === 'play') this.startPatrol()
    else if (detail.action === 'stop' || detail.action === 'close') this.stopPatrol()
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
    this.effects.push(addPipe(root, [[-64, 5.8, -20], [-52, 5.8, -20], [-44, 5.8, -20], [-28, 5.8, -20], [-18, 5.8, -20], [-18, 5.8, 18], [-8, 5.8, 18], [8, 5.8, 18], [36, 5.8, 18], [64, 5.8, 18], [80, 5.8, 18], [100, 5.8, 18]], P.lineWater, .32))
    this.effects.push(addPipe(root, [[-114, .72, -20], [-100, .72, -20], [-72, .72, -20], [-36, .72, -20], [-18, .72, -20], [-18, .72, 18], [18, .72, 18], [54, .72, 18], [90, .72, 18], [108, .72, 18]], P.lineWater, .2))
    this.backwashRibbon = addRibbon(root, [[5, 2.7, 18], [0, 2.7, 18], [-5, 2.7, 18]], P.airPipe, -1.25)
    if (this.backwashRibbon.mesh) this.backwashRibbon.mesh.visible = !!this.backwash
    this.effects.push(this.backwashRibbon)
    const chemical = addPipe(root, [[-72, 6, -28], [-72, 6, -39], [36, 6, -39], [36, 6, 9]], P.lineChem, .15); this.chemicalEffectIndex = this.effects.length; this.effects.push(chemical)
    return root
  }
  fitOverview() {
    const { camera, host } = this.engine
    const width = host.clientWidth, height = host.clientHeight
    if (!width || !height) return
    const box = new THREE.Box3()
    for (const unit of this.units.values()) box.expandByObject(unit.group)
    for (const site of this.root.children) if (/water-plant-site-(ground|roads|fence|entrance)/.test(site.name)) box.expandByObject(site)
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
    const halo = new THREE.Mesh(new THREE.RingGeometry(radius - .24, radius, this.engine.lowGpu ? 24 : 56), new THREE.MeshBasicMaterial({ color: P.lineWater, transparent: true, opacity: .42, side: THREE.DoubleSide }))
    halo.rotation.x = -Math.PI / 2; halo.position.y = .14; g.add(halo)
    this.root.add(g); this.units.set(d.type, { ...d, group: g, halo, state: {} })
  }
  select(hit, object) {
    let type = hit?.type || hit?.userData?.type || hit?.object?.userData?.type || hit
    for (let node = object; node; node = node.parent) if (node.userData?.__unit?.type) { type = node.userData.__unit.type; break }
    const u = this.units.get(type) || [...this.units.values()].find(x => x.name === hit?.name)
    this.onSelect?.(u ? { ...u, stageData: this.data?.stages?.[u.stage] || null } : null)
  }
  getUnitObject(typeOrKey) {
    if (!typeOrKey) return null
    const direct = this.units.get(typeOrKey)
    if (direct?.group) return direct.group
    const key = String(typeOrKey)
    for (const unit of this.units.values()) {
      if (unit.type === key || unit.id === key || unit.name === key) return unit.group || null
    }
    return null
  }
  applyData(data = {}) {
    this.data = data || {}; const stages = this.data.stages || []; const latest = this.data.proc || {}
    for (const u of this.units.values()) {
      const st = { ...(stages[u.stage] || {}) }; let value = st.value, metric = st.metric || u.metric, unit = st.unit || u.unit
      if (u.type === 'intake_pump') {
        const reading = this.data?.intakeTurbidity
        value = t29supfValue(reading); metric = u.metric; unit = u.unit
        st.readings = { turb: reading || { value: null, source: 'missing', isDemo: false, state: 'missing', q: null, asOf: null } }
        st.source = reading?.source || 'missing'; st.isDemo = reading?.isDemo === true; st.state = reading?.state || reading?.quality || 'missing'
      }
      if (u.type === 'coag_floc') st.turbidity = t29supfValue(st.readings?.coagTurb)
      if (u.type === 'clear_water_tank') { value = latest.tankPct ?? value; metric = '清水池液位'; unit = '%' }
      if (u.type === 'ozone_bac') { value = latest.contactMin ?? value; metric = '接触时间'; unit = 'min' }
      if (u.type === 'delivery_pump') { st.factoryOk = stages[5]?.ok; st.pumpFrequency = stages[4]?.value ?? latest.freqHz; st.pumpOk = stages[4]?.ok }
      const bad = st.ok === false || (u.type === 'delivery_pump' && st.pumpOk === false)
      const missing = value == null || st.source !== 'measured' || st.isDemo === true
      const sourceReading = Object.values(st.readings || {})[0]
      const missingReason = t29supfState(sourceReading || st)
      u.state = { ...st, value, metric, unit, ok: missing ? null : (bad ? false : st.ok), status: missing ? 'missing' : (bad ? 'fault' : 'run'), backwash: u.type === 'v_filter' && !missing ? !!this.backwash : false, running: u.type === 'delivery_pump' && !missing ? num(this.data?.plant?.pumpsOn) : null, cl: u.type === 'delivery_pump' ? this.data?.plant?.cl : undefined, tankPct: u.type === 'clear_water_tank' ? value : undefined, contactMin: u.type === 'ozone_bac' ? value : undefined }
      try { u.group.userData.updateState?.(u.state); u.group.updateState?.(u.state) } catch (_) {}
      u.halo.material.color.setHex(missing ? P.offline : bad ? P.fault : P.lineWater); u.halo.material.opacity = bad ? .95 : .42
      const running = missing ? '缺测（' + missingReason + '）' : u.type === 'v_filter' && u.state.backwash ? '反冲洗中' : bad ? '指标超限' : '运行正常'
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
      anchor: u.group.userData.labelAnchor?.clone?.().multiply(u.group.scale).add(u.group.position) || new THREE.Vector3(u.pos[0] + (this.activeView === 'all' ? (MODEL_TYPES.indexOf(u.type) % 2 ? 2 : -2) : 0), this.activeView === 'all' ? 6.5 : 5.0, u.pos[2]),
      // Priorities below 10 let the shared label layer hide a label when no free slot exists.
      priority: u.state?.ok === false ? 9 : this.hoveredType === u.type ? 1 : this.activeView === 'all' ? 3 : 8,
      cls: (u.state?.ok === false ? 'wp3-alarm ' : u.state?.ok == null ? 'wp3-missing ' : '') + (this.activeView === 'all' && this.hoveredType !== u.type ? 'wp3-overview' : ''), onClick: () => this.select(u.type),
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
  setBackwash(on, manual = false) { if (manual) this.manualBackwash = !!on; this.backwash = !!on; if (this.backwashRibbon?.mesh) this.backwashRibbon.mesh.visible = this.backwash && this.units.get('v_filter')?.state?.status === 'run'; const u = this.units.get('v_filter'); if (!u) return; u.state = { ...u.state, backwash: this.backwash }; try { u.group.userData.updateState?.(u.state); u.group.updateState?.(u.state) } catch (_) {}; u.halo.material.color.setHex(on ? P.airPipe : (u.state.ok === false ? P.fault : P.lineWater)); this.applyData(this.data); this.engine.markActive() }
  dispose() {
    if (this.disposed) return; this.disposed = true
    this.loader?.cancel()
    this.resizeObserver?.disconnect()
    window.removeEventListener('sw:twin3d-tour', this._tourListener)
    if (window.__tw3dActiveTourHost === this.tourHost) delete window.__tw3dActiveTourHost
    this.engine.setTick?.(null)
    for (const u of this.units.values()) { u.group?.removeFromParent(); release(u.group) }
    this.effects.forEach(e => e?.dispose?.())
    this.weather?.dispose?.(); this.weather = null
    this.cleanSite = null
    release(this.root)
    this.root?.removeFromParent()
    this.units.clear()
    if (this.ownsEngine) this.engine.dispose()
  }
}
