// 工艺管线：水线/空气线为架空管道（工字钢+混凝土支墩，管内流向箭头与光点脉冲动画），污泥线/臭气线/加药线为地面标识带与混凝土管枕支墩
import * as THREE from 'three'
import { P, C } from './core/palette.js'

export const LINE_STYLE = {
  water: { name: '水线', color: C.lineWater, arrow: C.lineWaterArrow, r: 0.42, y: 1.3, elevated: true, speed: 0.9 },
  air: { name: '空气线', color: C.lineAir, arrow: C.lineAirArrow, r: 0.3, y: 3.2, elevated: true, speed: 1.6 },
  sludge: { name: '污泥线', color: C.lineSludge, arrow: C.lineSludgeArrow, w: 1.1, speed: 0.5 },
  odor: { name: '臭气线', color: C.lineOdor, arrow: C.lineOdorArrow, w: 0.9, speed: 0.7 },
  chem: { name: '加药线', color: C.lineChem, arrow: C.lineChemArrow, w: 0.7, speed: 0.6 },
}

const STORM_STORAGE_KEY = 'sw-platform:storm-sim:v1'
const STORM_LEGACY_KEY = 'sw_storm_sim'
const STORM_EVENTS = ['sw-platform:storm-sim-change', 'sw:storm-change']

const clamp = (v, min, max) => Math.min(max, Math.max(min, v))

function computeStormIntensity(data) {
  if (!data || typeof data !== 'object') return 0
  if (Number.isFinite(Number(data.stormIntensity))) {
    return clamp(Number(data.stormIntensity), 0, 1)
  }
  const rain = clamp(Number.isFinite(Number(data.rainMmH)) ? Number(data.rainMmH) : 0, 0, 100)
  const hours = clamp(Number.isFinite(Number(data.durationH)) ? Number(data.durationH) : 0, 0, 6)
  const rainIntensity = rain / 100
  if (rainIntensity <= 0) return 0
  const stormLoad = Math.pow(rainIntensity, 1.18)
  const lag = 1 - Math.exp(-hours / 1.35)
  const durationTail = clamp(hours / 4.5, 0, 1)
  const runoff = clamp(stormLoad * (0.28 + 0.72 * lag) * (0.88 + 0.12 * durationTail), 0, 1)
  return clamp(0.45 * rainIntensity + 0.55 * runoff, 0, 1)
}

function readStoredStormIntensity() {
  try {
    if (typeof sessionStorage === 'undefined') return 0
    const raw = sessionStorage.getItem(STORM_STORAGE_KEY) || sessionStorage.getItem(STORM_LEGACY_KEY)
    return raw ? computeStormIntensity(JSON.parse(raw)) : 0
  } catch {
    return 0
  }
}

function arrowTexture(base, arrow, ribbon) {
  const c = document.createElement('canvas'); c.width = 256; c.height = 64; const g = c.getContext('2d')
  if (ribbon) {
    g.clearRect(0, 0, 256, 64)
    g.fillStyle = base; g.globalAlpha = 0.86; g.fillRect(0, 10, 256, 44); g.globalAlpha = 1
    g.fillStyle = 'rgba(255,255,255,0.12)'; g.fillRect(0, 28, 256, 8)
  } else {
    g.fillStyle = base; g.fillRect(0, 0, 256, 64)
    g.fillStyle = 'rgba(255,255,255,0.10)'; g.fillRect(0, 26, 256, 12)
  }
  g.fillStyle = arrow
  for (let i = 0; i < 2; i++) {
    const x = 28 + i * 128
    g.beginPath(); g.moveTo(x, 16); g.lineTo(x + 34, 32); g.lineTo(x, 48); g.lineTo(x + 12, 32); g.closePath(); g.fill()
    // 流动光点脉冲核心（跟随箭头前方的高亮光斑）
    const px = 92 + i * 128
    const grad = g.createRadialGradient(px, 32, 1, px, 32, 13)
    grad.addColorStop(0, '#ffffff')
    grad.addColorStop(0.42, arrow)
    grad.addColorStop(1, 'rgba(255,255,255,0)')
    g.fillStyle = grad
    g.beginPath(); g.arc(px, 32, 13, 0, Math.PI * 2); g.fill()
    g.fillStyle = arrow
  }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 4
  return t
}

let _boxTemplate = null
function getBoxTemplate() {
  if (_boxTemplate) return _boxTemplate
  const g = new THREE.BoxGeometry(1, 1, 1)
  _boxTemplate = {
    pos: Float32Array.from(g.attributes.position.array),
    nor: Float32Array.from(g.attributes.normal.array),
    idx: Uint16Array.from(g.index.array),
    vCount: g.attributes.position.count,
  }
  g.dispose()
  return _boxTemplate
}

const _p = new THREE.Vector3()
const _n = new THREE.Vector3()
const _e = new THREE.Euler(0, 0, 0, 'YXZ')
const _q = new THREE.Quaternion()
const _c = new THREE.Color()

function createBucket() {
  return { pos: [], nor: [], col: [], idx: [], off: 0 }
}

function addBoxToBucket(bucket, sx, sy, sz, wx, wy, wz, yaw, rz, colorHex) {
  const tpl = getBoxTemplate()
  const { pos, nor, idx, vCount } = tpl
  _e.set(0, yaw, rz, 'YXZ')
  _q.setFromEuler(_e)
  _c.setHex(colorHex)
  for (let i = 0; i < vCount; i++) {
    const k = i * 3
    _p.set(pos[k] * sx, pos[k + 1] * sy, pos[k + 2] * sz).applyQuaternion(_q)
    bucket.pos.push(_p.x + wx, _p.y + wy, _p.z + wz)
    _n.set(nor[k], nor[k + 1], nor[k + 2]).applyQuaternion(_q)
    bucket.nor.push(_n.x, _n.y, _n.z)
    bucket.col.push(_c.r, _c.g, _c.b)
  }
  for (let i = 0; i < idx.length; i++) bucket.idx.push(idx[i] + bucket.off)
  bucket.off += vCount
}

function buildBucketGeometry(bucket) {
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.Float32BufferAttribute(bucket.pos, 3))
  geo.setAttribute('normal', new THREE.Float32BufferAttribute(bucket.nor, 3))
  geo.setAttribute('color', new THREE.Float32BufferAttribute(bucket.col, 3))
  geo.setIndex(bucket.idx)
  return geo
}

export class FlowLines {
  constructor({ lowGpu = false } = {}) {
    this.group = new THREE.Group(); this.group.name = 'flowLines'
    this.lowGpu = !!lowGpu
    this.disposed = false
    this.mats = {}; this.tex = {}
    for (const [k, s] of Object.entries(LINE_STYLE)) {
      const tex = this.tex[k] = arrowTexture(s.color, s.arrow, !s.elevated)
      this.mats[k] = s.elevated
        ? (this.lowGpu
            ? new THREE.MeshLambertMaterial({ map: tex, emissive: 0xffffff, emissiveMap: tex, emissiveIntensity: 0.45 })
            : new THREE.MeshStandardMaterial({ map: tex, roughness: 0.35, metalness: 0.3, emissive: 0xffffff, emissiveMap: tex, emissiveIntensity: 0.45 }))
        : new THREE.MeshBasicMaterial({ map: tex, transparent: true, opacity: 0.95, depthWrite: false, polygonOffset: true, polygonOffsetFactor: -2, polygonOffsetUnits: -2 })
    }
    this.supportConcrete = this.lowGpu
      ? new THREE.MeshLambertMaterial({ color: 0xffffff, vertexColors: true })
      : new THREE.MeshStandardMaterial({ color: 0xffffff, vertexColors: true, roughness: 0.92, metalness: 0.04 })
    this.supportSteel = this.lowGpu
      ? new THREE.MeshLambertMaterial({ color: 0xffffff, vertexColors: true })
      : new THREE.MeshStandardMaterial({ color: 0xffffff, vertexColors: true, roughness: 0.42, metalness: 0.58 })
    this.support = this.supportSteel
    this._elevBuckets = { concrete: createBucket(), steel: createBucket() }
    this._elevMeshes = { concrete: null, steel: null }
    this._groundBuckets = {}
    this._groundMeshes = {}

    this.on = true
    this.speedMult = 1
    this._pulseTime = 0
    this._targetStormIntensity = readStoredStormIntensity()
    this._stormIntensity = this._targetStormIntensity
    this._onStorm = event => {
      if (this.disposed) return
      const next = event?.detail ? computeStormIntensity(event.detail) : readStoredStormIntensity()
      this._targetStormIntensity = next
    }
    if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
      for (const name of STORM_EVENTS) window.addEventListener(name, this._onStorm)
    }
  }

  setSpeedMult(mult = 1) {
    const v = Number(mult)
    this.speedMult = Number.isFinite(v) ? Math.max(0, v) : 1
  }

  setStormIntensity(intensity = 0) {
    const v = Number(intensity)
    this._targetStormIntensity = Number.isFinite(v) ? clamp(v, 0, 1) : 0
  }

  // pts: [[x,z],...]（平面折线）
  add(kind, pts) {
    const s = LINE_STYLE[kind]; if (!s || pts.length < 2) return
    const clean = pts.filter((p, i) => i === 0 || Math.hypot(p[0] - pts[i - 1][0], p[1] - pts[i - 1][1]) > 0.05)
    if (clean.length < 2) return
    const ribbonY = 0.17 + Object.keys(LINE_STYLE).indexOf(kind) * 0.01
    const mesh = s.elevated ? this.tube(clean, s) : this.ribbon(clean, s.w, ribbonY)
    mesh.material = this.mats[kind]; mesh.userData.noPick = true; mesh.userData.kind = kind
    this.group.add(mesh)
    if (s.elevated) this.supports(clean, s)
    else this.groundPiers(clean, kind, s.w)
    return mesh
  }

  tube(pts, s) {
    const path = new THREE.CurvePath()
    const v = pts.map(p => new THREE.Vector3(p[0], s.y, p[1]))
    let len = 0
    for (let i = 0; i < v.length - 1; i++) { path.add(new THREE.LineCurve3(v[i], v[i + 1])); len += v[i].distanceTo(v[i + 1]) }
    const geo = new THREE.TubeGeometry(path, Math.max(8, Math.ceil(len / 1.5)), s.r, 10, false)
    const uv = geo.attributes.uv; for (let i = 0; i < uv.count; i++) uv.setX(i, uv.getX(i) * len / 4)
    const m = new THREE.Mesh(geo); m.castShadow = !this.lowGpu; m.receiveShadow = true
    return m
  }

  ribbon(pts, w, y) {
    const pos = [], uv = [], idx = []
    let acc = 0
    for (let i = 0; i < pts.length - 1; i++) {
      const [x0, z0] = pts[i], [x1, z1] = pts[i + 1], L = Math.hypot(x1 - x0, z1 - z0)
      const nx = -(z1 - z0) / L * w / 2, nz = (x1 - x0) / L * w / 2
      const b = pos.length / 3
      pos.push(x0 + nx, y, z0 + nz, x0 - nx, y, z0 - nz, x1 + nx, y, z1 + nz, x1 - nx, y, z1 - nz)
      uv.push(acc / 2.4, 1, acc / 2.4, 0, (acc + L) / 2.4, 1, (acc + L) / 2.4, 0)
      idx.push(b, b + 2, b + 1, b + 1, b + 2, b + 3)
      acc += L
    }
    const geo = new THREE.BufferGeometry()
    geo.setAttribute('position', new THREE.Float32BufferAttribute(pos, 3)); geo.setAttribute('uv', new THREE.Float32BufferAttribute(uv, 2)); geo.setIndex(idx)
    geo.computeVertexNormals()
    const m = new THREE.Mesh(geo); m.renderOrder = 2
    return m
  }

  _flushElevatedSupports() {
    for (const [part, mat] of [['concrete', this.supportConcrete], ['steel', this.supportSteel]]) {
      const bucket = this._elevBuckets[part]
      if (!bucket.idx.length) continue
      let mesh = this._elevMeshes[part]
      if (!mesh) {
        mesh = new THREE.Mesh(buildBucketGeometry(bucket), mat)
        mesh.castShadow = !this.lowGpu; mesh.receiveShadow = true; mesh.userData.noPick = true
        this._elevMeshes[part] = mesh
        this.group.add(mesh)
      } else {
        const old = mesh.geometry
        mesh.geometry = buildBucketGeometry(bucket)
        old?.dispose?.()
      }
    }
  }

  _flushGroundPiers(kind) {
    const bucket = this._groundBuckets[kind]
    if (!bucket || !bucket.idx.length) return
    let mesh = this._groundMeshes[kind]
    if (!mesh) {
      mesh = new THREE.Mesh(buildBucketGeometry(bucket), this.supportConcrete)
      mesh.castShadow = false; mesh.receiveShadow = true
      mesh.userData.noPick = true; mesh.userData.kind = kind
      mesh.visible = this.on
      this._groundMeshes[kind] = mesh
      this.group.add(mesh)
    } else {
      const old = mesh.geometry
      mesh.geometry = buildBucketGeometry(bucket)
      old?.dispose?.()
    }
  }

  supports(pts, s) {
    const concrete = this._elevBuckets.concrete
    const steel = this._elevBuckets.steel
    const step = this.lowGpu ? 12 : 9
    const pipeBottom = s.y - s.r
    const colBaseY = 0.435
    const colTop = Math.max(colBaseY + 0.16, pipeBottom - 0.16)
    const colH = colTop - colBaseY
    const colY = colBaseY + colH / 2
    const beamY = pipeBottom - 0.09
    let added = false

    const place = (bx, bz, lx, ly, lz, sx, sy, sz, yaw, rz, bucket, color) => {
      const c = Math.cos(yaw), sn = Math.sin(yaw)
      addBoxToBucket(bucket, sx, sy, sz, bx + lx * c + lz * sn, ly, bz - lx * sn + lz * c, yaw, rz, color)
    }

    for (let i = 0; i < pts.length - 1; i++) {
      const [x0, z0] = pts[i], [x1, z1] = pts[i + 1], dx = x1 - x0, dz = z1 - z0, L = Math.hypot(dx, dz)
      if (L < 0.05) continue
      const ux = dx / L, uz = dz / L, yaw = Math.atan2(ux, uz)
      for (let k = 3; k < L - 1; k += step) {
        const x = x0 + ux * k, z = z0 + uz * k
        added = true
        // 混凝土基础支墩（台阶式底座 + 墩柱 + 顶帽）
        place(x, z, 0, 0.06, 0, 0.76, 0.12, 0.76, yaw, 0, concrete, P.concreteDark)
        place(x, z, 0, 0.24, 0, 0.54, 0.24, 0.54, yaw, 0, concrete, P.concrete)
        place(x, z, 0, 0.38, 0, 0.58, 0.04, 0.58, yaw, 0, concrete, P.concreteLight)
        // 钢柱底板
        place(x, z, 0, 0.4175, 0, 0.40, 0.035, 0.40, yaw, 0, steel, 0x4c5d73)
        // 工字钢立柱（前翼缘 + 后翼缘 + 中央腹板）
        place(x, z, 0, colY, 0.09, 0.24, colH, 0.04, yaw, 0, steel, 0x3b5472)
        place(x, z, 0, colY, -0.09, 0.24, colH, 0.04, yaw, 0, steel, 0x3b5472)
        place(x, z, 0, colY, 0, 0.04, colH, 0.14, yaw, 0, steel, 0x27384d)
        // 工字钢横梁（上翼缘 + 下翼缘 + 腹板）
        place(x, z, 0, beamY + 0.055, 0, 1.15, 0.03, 0.22, yaw, 0, steel, 0x446082)
        place(x, z, 0, beamY - 0.055, 0, 1.15, 0.03, 0.22, yaw, 0, steel, 0x3b5472)
        place(x, z, 0, beamY, 0, 1.12, 0.08, 0.04, yaw, 0, steel, 0x27384d)
        // 高架管架斜撑（空气线等高架段增加双向斜撑提升结构感）
        if (colH > 0.65) {
          place(x, z, -0.26, beamY - 0.23, 0, 0.06, 0.52, 0.06, yaw, -Math.PI / 4, steel, 0x2f435d)
          place(x, z, 0.26, beamY - 0.23, 0, 0.06, 0.52, 0.06, yaw, Math.PI / 4, steel, 0x2f435d)
        }
        // 管鞍托座与两侧限位卡箍
        const saddleW = s.r * 2 + 0.18
        place(x, z, 0, pipeBottom - 0.01, 0, saddleW, 0.06, 0.26, yaw, 0, steel, 0x5b6e84)
        place(x, z, -(s.r + 0.06), pipeBottom + 0.04, 0, 0.06, 0.12, 0.22, yaw, 0, steel, 0x6c8098)
        place(x, z, s.r + 0.06, pipeBottom + 0.04, 0, 0.06, 0.12, 0.22, yaw, 0, steel, 0x6c8098)
      }
    }
    if (added) this._flushElevatedSupports()
  }

  groundPiers(pts, kind, w) {
    const bucket = this._groundBuckets[kind] || (this._groundBuckets[kind] = createBucket())
    const step = this.lowGpu ? 16 : 12
    let added = false
    const place = (bx, bz, lx, ly, lz, sx, sy, sz, yaw, color) => {
      const c = Math.cos(yaw), sn = Math.sin(yaw)
      addBoxToBucket(bucket, sx, sy, sz, bx + lx * c + lz * sn, ly, bz - lx * sn + lz * c, yaw, 0, color)
    }
    for (let i = 0; i < pts.length - 1; i++) {
      const [x0, z0] = pts[i], [x1, z1] = pts[i + 1], dx = x1 - x0, dz = z1 - z0, L = Math.hypot(dx, dz)
      if (L < 0.05) continue
      const ux = dx / L, uz = dz / L, yaw = Math.atan2(ux, uz)
      for (let k = 4; k < L - 2; k += step) {
        const x = x0 + ux * k, z = z0 + uz * k
        added = true
        // 地面混凝土管廊支墩/管枕（位于彩带下方，两侧设限位护墩与钢压板）
        place(x, z, 0, 0.035, 0, w + 0.44, 0.07, 0.52, yaw, P.concreteDark)
        place(x, z, 0, 0.1075, 0, w + 0.26, 0.075, 0.36, yaw, P.concrete)
        place(x, z, -(w / 2 + 0.08), 0.165, 0, 0.12, 0.06, 0.34, yaw, P.concreteLight)
        place(x, z, w / 2 + 0.08, 0.165, 0, 0.12, 0.06, 0.34, yaw, P.concreteLight)
        place(x, z, -(w / 2 + 0.08), 0.205, 0, 0.08, 0.025, 0.18, yaw, P.steelDark)
        place(x, z, w / 2 + 0.08, 0.205, 0, 0.08, 0.025, 0.18, yaw, P.steelDark)
      }
    }
    if (added) this._flushGroundPiers(kind)
  }

  setVisible(on) {
    this.on = on
    for (const k of ['sludge', 'odor', 'chem']) {
      this.group.children.forEach(m => { if (m.userData.kind === k) m.visible = on })
    }
  }

  update(dt, mult) {
    if (!this.on || !dt || dt <= 0) return
    const safeDt = Math.min(dt, 0.25)
    const alpha = 1 - Math.exp(-safeDt * 4.5)
    this._stormIntensity += (this._targetStormIntensity - this._stormIntensity) * alpha
    if (Math.abs(this._targetStormIntensity - this._stormIntensity) < 1e-4) this._stormIntensity = this._targetStormIntensity
    const sInt = this._stormIntensity
    this._pulseTime += safeDt * (1 + sInt * 1.8)
    const baseMult = mult !== undefined
      ? (Number.isFinite(Number(mult)) ? Math.max(0, Number(mult)) : 1)
      : this.speedMult
    for (const [k, s] of Object.entries(LINE_STYLE)) {
      let stormBoost = 1
      if (sInt > 0) {
        if (k === 'water') stormBoost = 1 + 1.8 * Math.pow(sInt, 0.8)
        else if (k === 'chem') stormBoost = 1 + 1.65 * Math.pow(sInt, 0.85)
        else if (k === 'sludge') stormBoost = 1 + 1.55 * Math.pow(sInt, 0.85)
        else stormBoost = 1 + 0.35 * sInt
      }
      this.tex[k].offset.x -= dt * s.speed * (s.elevated ? 0.6 : 0.5) * baseMult * stormBoost
    }
    if (this.mats.water) {
      this.mats.water.emissiveIntensity = 0.45 + sInt * (0.34 + 0.22 * Math.sin(this._pulseTime * 5.2))
    }
    if (this.mats.sludge) {
      this.mats.sludge.opacity = sInt > 0.005 ? 0.90 + 0.10 * (0.5 + 0.5 * Math.sin(this._pulseTime * 4.6)) : 0.95
    }
    if (this.mats.chem) {
      this.mats.chem.opacity = sInt > 0.005 ? 0.90 + 0.10 * (0.5 + 0.5 * Math.sin(this._pulseTime * 5.0 + 1.2)) : 0.95
    }
  }

  dispose() {
    if (this.disposed) return
    this.disposed = true
    if (typeof window !== 'undefined' && typeof window.removeEventListener === 'function' && this._onStorm) {
      for (const name of STORM_EVENTS) window.removeEventListener(name, this._onStorm)
    }
    this._onStorm = null
    this.group.traverse(o => { if (o.geometry) o.geometry.dispose() })
    this.group.clear()
    Object.values(this.mats).forEach(m => m.dispose())
    Object.values(this.tex).forEach(t => t.dispose())
    this.supportConcrete?.dispose?.()
    this.supportSteel?.dispose?.()
    this._elevBuckets = null
    this._elevMeshes = null
    this._groundBuckets = null
    this._groundMeshes = null
  }
}

// 平面正交路由
export function routeOf(c, L) {
  const { a, b, kind, lane = 0 } = c
  if (kind === 'water') {
    const ax = a.x + a.w / 2, bx = b.x - b.w / 2
    if (bx > ax + 6) { const mx = (ax + bx) / 2 + lane * 1.4; return [[ax, a.z], [mx, a.z], [mx, b.z], [bx, b.z]] }
    // 同列上下相邻：经两者之间的空隙绕行
    const gz = a.z < b.z ? (a.z + a.d / 2 + b.z - b.d / 2) / 2 : (a.z - a.d / 2 + b.z + b.d / 2) / 2
    const ex = Math.max(ax, b.x + b.w / 2) + 4 + lane, wx = Math.min(a.x - a.w / 2, bx) - 4 + lane
    return [[ax, a.z], [ex, a.z], [ex, gz], [wx, gz], [wx, b.z], [bx, b.z]]
  }
  if (kind === 'air') {
    // 鼓风机房与生物池同列：沿列西侧通道
    const wx = Math.min(a.x - a.w / 2, b.x - b.w / 2) - 5 - lane * 1.0
    return [[a.x - a.w / 2, a.z], [wx, a.z], [wx, b.z], [b.x - b.w / 2, b.z]]
  }
  // 地面管廊一律走厂区边界内：加药线贴主行南缘（无前排后 ezS 已落在边界外）；
  // 污泥线/臭气线走主行与后排之间的通道，分列通道中线两侧避免重叠
  const B = L.bounds
  let zr
  if (kind === 'chem') zr = Math.min((L.mainZ1 ?? L.ezS) + 2.5 + lane * 1.3, B.z1 - 1.5)
  else if (kind === 'odor') zr = L.ezN + 1.5 + lane * 1.3
  else zr = L.ezN - 1.5 - lane * 1.3
  zr = Math.max(B.z0 + 1.5, Math.min(B.z1 - 1.5, zr))
  const side = it => (zr < it.z ? it.z - it.d / 2 : it.z + it.d / 2)
  const ax = a.x + (kind === 'chem' ? 0 : lane * 1.5 - 3), bx = b.x + lane * 1.6 - 4
  return [[ax, side(a)], [ax, zr], [bx, zr], [bx, side(b)]]
}
