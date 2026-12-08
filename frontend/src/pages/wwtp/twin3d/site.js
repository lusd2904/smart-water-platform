// 厂区环境：地面/草坪/道路标线、围墙与大门、绿化树木、综合楼/中控室、配电间、排放口
import * as THREE from 'three'
import { PartBuilder, textTexture } from './core/builder.js'

const std = (c, r = 0.85, m = 0, extra = {}) => new THREE.MeshStandardMaterial({ color: c, roughness: r, metalness: m, ...extra })
export function siteMaterials() {
  return {
    outer: std(0x7f9f78, 1), lawn: std(0x8fbf79, 1), lawn2: std(0x9fca86, 1), pave: std(0xd9dde2, 0.95), road: std(0x6d7681, 0.95), curb: std(0xe9edf1, 0.8),
    lineW: std(0xf8fafc, 0.6), lineY: std(0xf2c230, 0.6), wallBase: std(0xd8d3c8, 0.9), fence: std(0x4b5b6d, 0.5, 0.5), pillar: std(0xcfc8ba, 0.85),
    trunk: std(0x7a5a3c, 0.9), leaf: std(0x5fa552, 0.9), leaf2: std(0x7bbd62, 0.9), leaf3: std(0x4e8f4a, 0.9), hedge: std(0x5d9b4f, 0.95),
    bWall: std(0xeef1f4, 0.7), bWall2: std(0xd4dbe3, 0.75), bGlass: std(0x6fa2c9, 0.15, 0.5, { emissive: 0x173a5c, emissiveIntensity: 0.25 }),
    bFrame: std(0x9aa8b6, 0.4, 0.6), bRoof: std(0xb8c2cc, 0.8, 0.1), bBlue: std(0x2f6fc9, 0.5, 0.2), steel: std(0x8f9aa6, 0.4, 0.7),
    gate: std(0x9aa7b4, 0.35, 0.8), stone: std(0x8b8f94, 0.9), outfall: std(0x6b7c8c, 0.9),
  }
}

export function buildSite(L, plantName) {
  const g = new THREE.Group(); g.name = 'site'
  const MAT = siteMaterials()
  const { bounds: B, roads, ring, gate } = L
  // 远景大地
  const outer = new THREE.Mesh(new THREE.CircleGeometry(1600, 48), MAT.outer)
  outer.rotation.x = -Math.PI / 2; outer.position.y = -0.05; outer.receiveShadow = true; outer.userData.noPick = true; g.add(outer)
  const pb = new PartBuilder()
  // 厂内草坪与硬化
  pb.boxC(B.x1 - B.x0, 0.1, B.z1 - B.z0, (B.x0 + B.x1) / 2, 0.0, (B.z0 + B.z1) / 2, MAT.lawn)
  // 构筑物周边硬化地坪
  for (const it of L.items) pb.boxC(it.w + 8, 0.06, it.d + 8, it.x, 0.06, it.z, MAT.pave)
  // 道路 + 路缘 + 标线
  for (const r of roads) {
    const w = r.x1 - r.x0, d = r.z1 - r.z0
    pb.boxC(w, 0.06, d, (r.x0 + r.x1) / 2, 0.1, (r.z0 + r.z1) / 2, MAT.road)
    const horiz = w > d, len = horiz ? w : d
    for (let k = 2; k < len - 2; k += 6) {
      if (horiz) pb.boxC(2.6, 0.02, 0.16, r.x0 + k + 1.3, 0.14, (r.z0 + r.z1) / 2, MAT.lineW)
      else pb.boxC(0.16, 0.02, 2.6, (r.x0 + r.x1) / 2, 0.14, r.z0 + k + 1.3, MAT.lineW)
    }
    if (horiz) { pb.boxC(w, 0.16, 0.25, (r.x0 + r.x1) / 2, 0.12, r.z0, MAT.curb); pb.boxC(w, 0.16, 0.25, (r.x0 + r.x1) / 2, 0.12, r.z1, MAT.curb) }
    else { pb.boxC(0.25, 0.16, d, r.x0, 0.12, (r.z0 + r.z1) / 2, MAT.curb); pb.boxC(0.25, 0.16, d, r.x1, 0.12, (r.z0 + r.z1) / 2, MAT.curb) }
  }
  // 围墙：矮墙 + 铁艺栏杆 + 墙垛（大门处留口）
  const H = 2.4, gw = 16
  const seg = (x0, z0, x1, z1) => {
    const len = Math.hypot(x1 - x0, z1 - z0); if (len < 0.5) return
    const horiz = Math.abs(z1 - z0) < 0.01, cx = (x0 + x1) / 2, cz = (z0 + z1) / 2
    if (horiz) { pb.box(len, 0.6, 0.35, cx, 0, cz, MAT.wallBase); pb.boxC(len, 0.08, 0.08, cx, H - 0.1, cz, MAT.fence); pb.boxC(len, 0.06, 0.06, cx, 0.9, cz, MAT.fence) }
    else { pb.box(0.35, 0.6, len, cx, 0, cz, MAT.wallBase); pb.boxC(0.08, 0.08, len, cx, H - 0.1, cz, MAT.fence); pb.boxC(0.06, 0.06, len, cx, 0.9, cz, MAT.fence) }
    const n = Math.floor(len / 0.5)
    for (let i = 1; i < n; i++) { const k = i / n; const px = x0 + (x1 - x0) * k, pz = z0 + (z1 - z0) * k
      if (i % 12 === 0) pb.box(0.6, H + 0.2, 0.6, px, 0, pz, MAT.pillar)
      else pb.box(0.035, H - 0.6, 0.035, px, 0.6, pz, MAT.fence) }
  }
  seg(B.x0, B.z0, B.x1, B.z0); seg(B.x0, B.z0, B.x0, B.z1); seg(B.x1, B.z0, B.x1, B.z1)
  seg(B.x0, B.z1, gate.x - gw / 2, B.z1); seg(gate.x + gw / 2, B.z1, B.x1, B.z1)
  // 大门：门柱 + 伸缩门 + 门卫室
  for (const s of [-1, 1]) pb.box(1.4, 4.2, 1.4, gate.x + s * (gw / 2 + 0.7), 0, B.z1, MAT.pillar)
  for (let i = 0; i < 14; i++) pb.box(0.12, 1.6, 0.5, gate.x - gw / 2 + 0.6 + i * 0.32, 0.1, B.z1, MAT.gate)
  pb.boxC(4.6, 0.25, 0.4, gate.x - gw / 2 + 2.6, 1.75, B.z1, MAT.gate)
  pb.box(6, 3.2, 4.5, gate.x + gw / 2 + 5, 0, B.z1 - 4, MAT.bWall); pb.box(6.6, 0.3, 5.1, gate.x + gw / 2 + 5, 3.2, B.z1 - 4, MAT.bBlue)
  pb.boxC(4.2, 1.2, 0.05, gate.x + gw / 2 + 5, 1.9, B.z1 - 1.74, MAT.bGlass)
  // 大门外广场
  pb.boxC(gw + 20, 0.05, 16, gate.x, 0.06, B.z1 + 8, MAT.pave)
  // 厂名铭牌（门外景观石）
  pb.box(12, 2.2, 1.6, gate.x - gw / 2 - 12, 0, B.z1 + 6, MAT.stone)
  // 排放口（东侧围墙外）
  pb.box(10, 1.2, 8, B.x1 + 10, 0, L.outfall?.z ?? 0, MAT.outfall)
  // 绿篱：沿环路内侧
  const hedge = (x0, z0, x1, z1) => pb.box(Math.max(0.9, x1 - x0), 0.9, Math.max(0.9, z1 - z0), (x0 + x1) / 2, 0.08, (z0 + z1) / 2, MAT.hedge)
  hedge(ring.x0 + 6, ring.z1 + 5, gate.x - 8, ring.z1 + 6); hedge(gate.x + 8, ring.z1 + 5, ring.x1 - 6, ring.z1 + 6)
  const meshes = pb.build(g, { cloneMaterials: false })
  meshes.forEach(m => { m.userData.noPick = true })
  // 铭牌文字
  const sign = new THREE.Mesh(new THREE.PlaneGeometry(11, 1.3), new THREE.MeshBasicMaterial({ map: textTexture(plantName || '水质净化厂', { w: 1024, h: 128, font: 'bold 84px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif', color: '#f3d27a' }), transparent: true }))
  sign.position.set(gate.x - gw / 2 - 12, 1.15, B.z1 + 6.81); sign.userData.noPick = true; g.add(sign)
  g.add(trees(L, MAT))
  return g
}

// 树木：InstancedMesh（树干 + 两层树冠），沿围墙内侧、广场、厂外
function trees(L, MAT) {
  const { bounds: B, gate } = L
  const pts = []
  const rnd = mulberry(7)
  const line = (x0, z0, x1, z1, step, jitter = 0.8) => { const len = Math.hypot(x1 - x0, z1 - z0), n = Math.floor(len / step)
    for (let i = 0; i <= n; i++) { const k = n ? i / n : 0; pts.push([x0 + (x1 - x0) * k + (rnd() - 0.5) * jitter, z0 + (z1 - z0) * k + (rnd() - 0.5) * jitter, 0.85 + rnd() * 0.4]) } }
  const inn = 5
  line(B.x0 + inn, B.z0 + inn, B.x1 - inn, B.z0 + inn, 9)
  line(B.x0 + inn, B.z0 + inn + 9, B.x0 + inn, B.z1 - inn, 9)
  line(B.x1 - inn, B.z0 + inn + 9, B.x1 - inn, B.z1 - inn, 9)
  line(B.x0 + inn + 9, B.z1 - inn, gate.x - 14, B.z1 - inn, 9)
  line(gate.x + 18, B.z1 - inn, B.x1 - inn - 9, B.z1 - inn, 9)
  // 厂外林带
  const o = 14
  line(B.x0 - o, B.z0 - o, B.x1 + o, B.z0 - o, 11, 4); line(B.x0 - o, B.z0 - o, B.x0 - o, B.z1 + o, 11, 4)
  line(B.x0 - o, B.z1 + o + 6, gate.x - 26, B.z1 + o + 6, 11, 4); line(gate.x + 26, B.z1 + o + 6, B.x1 + o, B.z1 + o + 6, 11, 4)
  line(B.x1 + o + 10, B.z0 - o, B.x1 + o + 10, B.z1 + o, 11, 4)
  // 外圈零散
  for (let i = 0; i < 160; i++) { const a = rnd() * Math.PI * 2, r = 1.0 + rnd() * 0.9
    const x = (B.x0 + B.x1) / 2 + Math.cos(a) * (B.x1 - B.x0) / 2 * r * 1.15, z = (B.z0 + B.z1) / 2 + Math.sin(a) * (B.z1 - B.z0) / 2 * r * 1.15
    if (x > B.x0 - 30 && x < B.x1 + 40 && z > B.z0 - 30 && z < B.z1 + 40) continue
    pts.push([x, z, 0.9 + rnd() * 0.7]) }
  const grp = new THREE.Group(); grp.name = 'trees'
  const n = pts.length
  const trunk = new THREE.InstancedMesh(new THREE.CylinderGeometry(0.22, 0.32, 3.2, 6), MAT.trunk, n)
  const crowns = [MAT.leaf, MAT.leaf2, MAT.leaf3].map(m => new THREE.InstancedMesh(new THREE.IcosahedronGeometry(1, 1), m, n))
  const m4 = new THREE.Matrix4(), q = new THREE.Quaternion(), s = new THREE.Vector3(), p = new THREE.Vector3()
  const cnt = [0, 0, 0]
  pts.forEach(([x, z, k], i) => {
    m4.compose(p.set(x, 1.6 * k, z), q.identity(), s.set(k, k, k)); trunk.setMatrixAt(i, m4)
    const ci = Math.floor(rnd() * 3), sc = (2.3 + rnd() * 0.8) * k
    m4.compose(p.set(x, 3.2 * k + sc * 0.75, z), q.setFromAxisAngle(new THREE.Vector3(0, 1, 0), rnd() * 6), s.set(sc, sc * 1.15, sc)); crowns[ci].setMatrixAt(cnt[ci]++, m4)
  })
  crowns.forEach((c, i) => { c.count = cnt[i]; c.instanceMatrix.needsUpdate = true })
  ;[trunk, ...crowns].forEach(m => { m.castShadow = true; m.receiveShadow = true; m.userData.noPick = true; grp.add(m) })
  return grp
}
function mulberry(a) { return () => { a |= 0; a = a + 0x6D2B79F5 | 0; let t = Math.imul(a ^ a >>> 15, 1 | a); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296 } }

// 综合楼/中控室：主楼 4 层 + 玻璃幕墙 + 中控大厅裙楼 + 屋顶设备
export function buildOffice(opts = {}) {
  const g = new THREE.Group(); g.name = opts.id || 'office'
  const MAT = siteMaterials(), pb = new PartBuilder()
  const W = 34, D = 16, F = 4, FH = 3.8
  pb.box(W, 0.4, D, 0, 0, 0, MAT.bWall2)
  pb.box(22, F * FH, D, -6, 0.4, 0, MAT.bWall)
  for (let f = 0; f < F; f++) {
    const y = 0.4 + f * FH + 1.0
    pb.boxC(20.6, 2.0, 0.08, -6, y + 1.0, D / 2 + 0.02, MAT.bGlass)
    pb.boxC(20.6, 2.0, 0.08, -6, y + 1.0, -D / 2 - 0.02, MAT.bGlass)
    for (let k = 0; k <= 10; k++) pb.boxC(0.14, 2.1, 0.2, -16.3 + k * 2.06, y + 1.0, D / 2 + 0.06, MAT.bFrame)
    pb.boxC(22.2, 0.25, 0.4, -6, 0.4 + (f + 1) * FH, D / 2 + 0.1, MAT.bWall2)
  }
  pb.box(22.6, 0.5, D + 0.6, -6, 0.4 + F * FH, 0, MAT.bBlue)
  // 楼梯间竖向玻璃
  pb.boxC(3, F * FH - 1, 0.1, 6.2 - 6.3, 0.4 + (F * FH) / 2, D / 2 + 0.05, MAT.bGlass)
  // 中控裙楼（大面玻璃）
  pb.box(12, 6, D - 2, 11, 0.4, 0, MAT.bWall)
  pb.boxC(11.4, 4.2, 0.08, 11, 3.4, (D - 2) / 2 + 0.02, MAT.bGlass)
  pb.box(12.6, 0.4, D - 1.4, 11, 6.4, 0, MAT.bBlue)
  // 屋顶设备
  for (let k = 0; k < 3; k++) pb.box(2.4, 1.4, 1.8, -13 + k * 4, 0.9 + F * FH, -3, MAT.steel)
  pb.cyl(0.08, 4, -1, 0.9 + F * FH + 2, 3, MAT.steel, 8)
  // 门廊
  pb.box(6, 0.3, 3, -6, 3.6, D / 2 + 1.5, MAT.bWall2); pb.box(0.4, 3.6, 0.4, -8.7, 0, D / 2 + 2.8, MAT.bFrame); pb.box(0.4, 3.6, 0.4, -3.3, 0, D / 2 + 2.8, MAT.bFrame)
  pb.build(g)
  const sign = new THREE.Mesh(new THREE.PlaneGeometry(12, 1.6), new THREE.MeshBasicMaterial({ map: textTexture('综合楼 · 中控室', { w: 1024, h: 136, color: '#1f4f8f' }), transparent: true }))
  sign.position.set(-6, 0.4 + F * FH - 0.9, D / 2 + 0.12); g.add(sign)
  g.userData.size = { w: W, d: D, h: F * FH + 1 }
  g.userData.labelAnchor = new THREE.Vector3(-6, F * FH + 3, 0)
  return g
}
// 配电间（10kV 变配电）：砖混房 + 百叶 + 室外变压器
export function buildPowerRoom(opts = {}) {
  const g = new THREE.Group(); g.name = opts.id || 'power_room'
  const MAT = siteMaterials(), pb = new PartBuilder()
  pb.box(16, 5.2, 9, 0, 0, 0, MAT.bWall); pb.box(16.6, 0.4, 9.6, 0, 5.2, 0, MAT.bBlue)
  for (let k = 0; k < 5; k++) for (let j = 0; j < 5; j++) pb.boxC(1.6, 0.06, 0.06, -6 + k * 3, 1.8 + j * 0.3, 4.53, MAT.bFrame)
  pb.boxC(2, 2.6, 0.06, 6.4, 1.3, 4.52, MAT.bFrame)
  for (let k = 0; k < 2; k++) { pb.box(2.2, 2.2, 1.6, -4 + k * 5, 0, -6.4, MAT.steel); for (let f = 0; f < 6; f++) pb.boxC(0.06, 1.8, 1.7, -4.9 + k * 5 + f * 0.35, 1.1, -6.4, MAT.bFrame) }
  pb.box(12, 2.2, 0.1, 0, 0, -8.2, MAT.bFrame)
  pb.build(g)
  const sign = new THREE.Mesh(new THREE.PlaneGeometry(5, 0.9), new THREE.MeshBasicMaterial({ map: textTexture('10kV 配电间', { w: 512, h: 92, color: '#1f4f8f', font: 'bold 56px "PingFang SC","Microsoft YaHei","Noto Sans CJK SC",sans-serif' }), transparent: true }))
  sign.position.set(-1, 4.2, 4.56); g.add(sign)
  g.userData.size = { w: 16, d: 9, h: 5.6 }
  g.userData.labelAnchor = new THREE.Vector3(0, 7, 0)
  return g
}
