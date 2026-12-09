// 工艺管线：水线/空气线为架空管道（管内流向箭头贴图动画），污泥线/臭气线/加药线为埋地标识带（地面流动箭头）
import * as THREE from 'three'
import { P, C } from './core/palette.js'

export const LINE_STYLE = {
  water: { name: '水线', color: C.lineWater, arrow: C.lineWaterArrow, r: 0.42, y: 1.3, elevated: true, speed: 0.9 },
  air: { name: '空气线', color: C.lineAir, arrow: C.lineAirArrow, r: 0.3, y: 3.2, elevated: true, speed: 1.6 },
  sludge: { name: '污泥线', color: C.lineSludge, arrow: C.lineSludgeArrow, w: 1.1, speed: 0.5 },
  odor: { name: '臭气线', color: C.lineOdor, arrow: C.lineOdorArrow, w: 0.9, speed: 0.7 },
  chem: { name: '加药线', color: C.lineChem, arrow: C.lineChemArrow, w: 0.7, speed: 0.6 },
}

function arrowTexture(base, arrow, ribbon) {
  const c = document.createElement('canvas'); c.width = 256; c.height = 64; const g = c.getContext('2d')
  if (ribbon) { g.clearRect(0, 0, 256, 64); g.fillStyle = base; g.globalAlpha = 0.85; g.fillRect(0, 10, 256, 44); g.globalAlpha = 1 }
  else { g.fillStyle = base; g.fillRect(0, 0, 256, 64) }
  g.fillStyle = arrow
  for (let i = 0; i < 2; i++) { const x = 40 + i * 128; g.beginPath(); g.moveTo(x, 16); g.lineTo(x + 34, 32); g.lineTo(x, 48); g.lineTo(x + 12, 32); g.closePath(); g.fill() }
  const t = new THREE.CanvasTexture(c); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 4
  return t
}

export class FlowLines {
  constructor() {
    this.group = new THREE.Group(); this.group.name = 'flowLines'
    this.mats = {}; this.tex = {}
    for (const [k, s] of Object.entries(LINE_STYLE)) {
      const tex = this.tex[k] = arrowTexture(s.color, s.arrow, !s.elevated)
      this.mats[k] = s.elevated
        ? new THREE.MeshStandardMaterial({ map: tex, roughness: 0.35, metalness: 0.3, emissive: 0xffffff, emissiveMap: tex, emissiveIntensity: 0.45 })
        : new THREE.MeshBasicMaterial({ map: tex, transparent: true, opacity: 0.95, depthWrite: false, polygonOffset: true, polygonOffsetFactor: -2, polygonOffsetUnits: -2 })
    }
    this.support = new THREE.MeshStandardMaterial({ color: P.lineSupport, roughness: 0.5, metalness: 0.5 })
    this.on = true
  }
  // pts: [[x,z],...]（平面折线）
  add(kind, pts) {
    const s = LINE_STYLE[kind]; if (!s || pts.length < 2) return
    const clean = pts.filter((p, i) => i === 0 || Math.hypot(p[0] - pts[i - 1][0], p[1] - pts[i - 1][1]) > 0.05)
    if (clean.length < 2) return
    const mesh = s.elevated ? this.tube(clean, s) : this.ribbon(clean, s.w, 0.17 + Object.keys(LINE_STYLE).indexOf(kind) * 0.01)
    mesh.material = this.mats[kind]; mesh.userData.noPick = true; mesh.userData.kind = kind
    this.group.add(mesh)
    if (s.elevated) this.supports(clean, s)
    return mesh
  }
  tube(pts, s) {
    const path = new THREE.CurvePath()
    const v = pts.map(p => new THREE.Vector3(p[0], s.y, p[1]))
    let len = 0
    for (let i = 0; i < v.length - 1; i++) { path.add(new THREE.LineCurve3(v[i], v[i + 1])); len += v[i].distanceTo(v[i + 1]) }
    const geo = new THREE.TubeGeometry(path, Math.max(8, Math.ceil(len / 1.5)), s.r, 10, false)
    const uv = geo.attributes.uv; for (let i = 0; i < uv.count; i++) uv.setX(i, uv.getX(i) * len / 4)
    const m = new THREE.Mesh(geo); m.castShadow = true; m.receiveShadow = true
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
  supports(pts, s) {
    const geos = []
    for (let i = 0; i < pts.length - 1; i++) {
      const [x0, z0] = pts[i], [x1, z1] = pts[i + 1], L = Math.hypot(x1 - x0, z1 - z0)
      for (let k = 3; k < L - 1; k += 9) {
        const x = x0 + (x1 - x0) * k / L, z = z0 + (z1 - z0) * k / L
        const b = new THREE.BoxGeometry(0.25, s.y - s.r, 0.25); b.translate(x, (s.y - s.r) / 2, z); geos.push(b)
        const c = new THREE.BoxGeometry(Math.abs(x1 - x0) > 0.1 ? 0.25 : 1.2, 0.2, Math.abs(x1 - x0) > 0.1 ? 1.2 : 0.25); c.translate(x, s.y - s.r - 0.1, z); geos.push(c)
      }
    }
    if (!geos.length) return
    const merged = mergeBoxes(geos); const m = new THREE.Mesh(merged, this.support); m.castShadow = true; m.userData.noPick = true; this.group.add(m)
  }
  setVisible(on) { this.on = on; for (const k of ['sludge', 'odor', 'chem']) this.group.children.forEach(m => { if (m.userData.kind === k) m.visible = on }) }
  update(dt) {
    if (!this.on) return
    for (const [k, s] of Object.entries(LINE_STYLE)) this.tex[k].offset.x -= dt * s.speed * (s.elevated ? 0.6 : 0.5)
  }
  dispose() {
    this.group.traverse(o => { if (o.geometry) o.geometry.dispose() })
    Object.values(this.mats).forEach(m => m.dispose()); Object.values(this.tex).forEach(t => t.dispose()); this.support.dispose()
  }
}
function mergeBoxes(list) {
  let n = 0; list.forEach(g => { n += g.index.count })
  const pos = [], nor = [], idx = []
  let off = 0
  for (const g of list) {
    const p = g.attributes.position.array, q = g.attributes.normal.array
    for (let i = 0; i < p.length; i++) { pos.push(p[i]); nor.push(q[i]) }
    g.index.array.forEach(i => idx.push(i + off)); off += g.attributes.position.count; g.dispose()
  }
  const geo = new THREE.BufferGeometry(); geo.setAttribute('position', new THREE.Float32BufferAttribute(pos, 3)); geo.setAttribute('normal', new THREE.Float32BufferAttribute(nor, 3)); geo.setIndex(idx)
  return geo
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
